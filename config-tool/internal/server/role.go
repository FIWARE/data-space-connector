package server

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	queryChart   = "chart"
	queryVersion = "version"
)

// rolesResponse is the role catalogue of GET /api/roles, in bundle order.
type rolesResponse struct {
	Roles    []roleBody    `json:"roles"`
	Features []featureBody `json:"features"`
	// Groups are the feature group ids in display order; their titles are UI copy (ADR 0018).
	Groups []model.Group `json:"groups"`
}

type roleBody struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Chart   string `json:"chart"`
	// Floor is null when the footprint depends on the selection.
	Floor    *floorBody             `json:"floor"`
	Docs     string                 `json:"docs"`
	Features map[string]model.Offer `json:"features"`
}

type floorBody struct {
	Memory       string `json:"memory"`
	CPU          string `json:"cpu"`
	MeasuredWith string `json:"measuredWith"`
}

type featureBody struct {
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Summary string      `json:"summary"`
	Group   model.Group `json:"group"`
	// Consequence is empty when the bundle names none; the UI then shows Summary.
	Consequence string `json:"consequence"`
	Chart       string `json:"chart"`
	// Keys are the owned subtrees, Renders the leaves the feature writes (ADR 0032).
	Keys    []string            `json:"keys"`
	Renders []featureRenderBody `json:"renders"`
	Needs   []string            `json:"needs"`
	Docs    string              `json:"docs"`
	// Questions counts the feature's own questions; 0 until US-5.3.
	Questions int `json:"questions"`
}

// featureRenderBody is one leaf a feature writes; WhenDisabled is never empty, and Off is null unless it is render.
type featureRenderBody struct {
	Path         string             `json:"path"`
	Value        any                `json:"value"`
	WhenDisabled model.WhenDisabled `json:"whenDisabled"`
	Off          any                `json:"off"`
}

// presetRequest is the body of POST /api/preset; SourceSHA256 names the loaded slot as on save.
type presetRequest struct {
	Profile      profile.Profile `json:"profile"`
	Role         string          `json:"role"`
	SourceSHA256 string          `json:"sourceSha256"`
}

// presetResponse carries the profile with the preset applied; ChartSwitch is null without a switch,
// Change is null on the first pick (the request profile has no role).
type presetResponse struct {
	Profile     profile.Profile      `json:"profile"`
	ChartSwitch *profile.ChartSwitch `json:"chartSwitch"`
	Change      *profile.RoleChange  `json:"change"`
}

// featuresRequest is the body of POST /api/features; Toggle is null to only read the choices.
type featuresRequest struct {
	Profile      profile.Profile `json:"profile"`
	SourceSHA256 string          `json:"sourceSha256"`
	Toggle       *featureToggle  `json:"toggle"`
}

type featureToggle struct {
	Feature string `json:"feature"`
	Enabled bool   `json:"enabled"`
}

// featuresResponse carries the profile after the toggle and every feature of the role's chart.
type featuresResponse struct {
	Profile profile.Profile         `json:"profile"`
	Choices []profile.FeatureChoice `json:"choices"`
}

// handleRoles lists the roles and features offered for chart@version; an empty version means the latest.
func (s *Server) handleRoles(w http.ResponseWriter, r *http.Request) {
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	chart, version := r.URL.Query().Get(queryChart), r.URL.Query().Get(queryVersion)
	if !slices.ContainsFunc(bundles, func(b model.Bundle) bool {
		return b.Chart == chart && (b.Version == version || version == "" && b.Latest)
	}) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("no bundle for chart %q version %q", chart, version), "")
		return
	}
	cat, err := model.RoleCatalogue(bundles, chart, version)
	switch {
	case errors.Is(err, model.ErrNoRoles):
		writeError(w, http.StatusNotFound, err.Error(), "")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	writeJSON(w, catalogueBody(cat))
}

func catalogueBody(b model.Bundle) rolesResponse {
	body := rolesResponse{Roles: make([]roleBody, 0, len(b.Roles)), Features: make([]featureBody, 0, len(b.Features)), Groups: model.Groups()}
	for _, r := range b.Roles {
		rb := roleBody{ID: r.ID, Title: r.Title, Summary: r.Summary, Chart: r.Chart, Docs: r.Docs, Features: r.Features}
		if r.Floor != nil {
			rb.Floor = &floorBody{Memory: r.Floor.Memory, CPU: r.Floor.CPU, MeasuredWith: r.Floor.MeasuredWith}
		}
		body.Roles = append(body.Roles, rb)
	}
	for _, f := range b.Features {
		body.Features = append(body.Features, featureBodyOf(f))
	}
	return body
}

func featureBodyOf(f model.Feature) featureBody {
	renders := make([]featureRenderBody, 0, len(f.Renders))
	for _, r := range f.Renders {
		body := featureRenderBody{Path: r.Path, Value: r.Value, WhenDisabled: model.WhenDisabledOmit}
		if r.RendersOff() {
			body.WhenDisabled, body.Off = model.WhenDisabledRender, r.Off
		}
		renders = append(renders, body)
	}
	return featureBody{
		ID: f.ID, Title: f.Title, Summary: f.Summary, Group: f.Group, Consequence: f.Consequence, Chart: f.Chart,
		Keys: nonNil(f.Keys), Renders: renders, Needs: nonNil(f.Needs), Docs: f.Docs, Questions: len(f.Questions),
	}
}

// handlePreset applies a role preset to the profile after the same preparation a save does (ADR 0015 §7).
// It writes no server state, so the UI uses the same call as the preview of a role change (ADR 0019).
func (s *Server) handlePreset(w http.ResponseWriter, r *http.Request) {
	var req presetRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid request: "+err.Error(), "")
		return
	}
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	p := req.Profile
	res, ok := s.prepareProfile(w, bundles, &p, req.SourceSHA256)
	if !ok {
		return
	}
	out, sw, settled, err := p.ApplyPreset(bundles, req.Role, loadedToggles(res))
	var change *profile.RoleChange
	if err == nil && p.Role != "" {
		var rc profile.RoleChange
		rc, err = p.RoleChangeTo(bundles, out, settled)
		change = &rc
	}
	switch {
	case errors.Is(err, profile.ErrUnknownRole), errors.Is(err, profile.ErrChartSwitchLoaded),
		errors.Is(err, profile.ErrFeatureOfOtherChart):
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error(), "")
	default:
		writeJSON(w, presetResponse{Profile: out, ChartSwitch: sw, Change: change})
	}
}

// handleFeatures records an optional user toggle and lists the feature choices of the profile's role (ADR 0018).
func (s *Server) handleFeatures(w http.ResponseWriter, r *http.Request) {
	var req featuresRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid request: "+err.Error(), "")
		return
	}
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	p := req.Profile
	if _, ok := s.prepareProfile(w, bundles, &p, req.SourceSHA256); !ok {
		return
	}
	if req.Toggle != nil {
		// The API offers no preview yet, so every toggle is confirmed and the loaded toggles do not matter.
		p, _, err = p.ToggleFeature(bundles, req.Toggle.Feature, req.Toggle.Enabled, true, nil)
	}
	var choices []profile.FeatureChoice
	if err == nil {
		choices, err = p.FeatureChoices(bundles)
	}
	switch {
	case errors.Is(err, profile.ErrNoRole), errors.Is(err, profile.ErrUnknownFeature),
		errors.Is(err, profile.ErrFeatureOfOtherChart):
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
	case errors.Is(err, profile.ErrFeatureExcluded):
		// The request is well formed; the profile's Stage 4 choice conflicts with it.
		writeError(w, http.StatusConflict, err.Error(), "")
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error(), "")
	default:
		writeJSON(w, featuresResponse{Profile: p, Choices: choices})
	}
}

// loadedToggles maps feature id to the toggle the loaded values file back-derived; nil without a slot.
func loadedToggles(res *load.Result) map[string]bool {
	if res == nil {
		return nil
	}
	toggles := map[string]bool{}
	for _, a := range res.Report.Answers {
		id, isToggle := strings.CutSuffix(a.ID, model.ToggleSuffix)
		if v, isBool := a.Value.(bool); a.Stage == string(model.StageFeatures) && isToggle && isBool {
			toggles[id] = v
		}
	}
	return toggles
}
