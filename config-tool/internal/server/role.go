package server

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/resolve"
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
	// Confirm consents to the changes a previous call listed under the resolution's consent (ADR 0033).
	Confirm bool `json:"confirm"`
}

// featuresResponse carries the profile after the toggle and every feature of the role's chart. Resolution is null
// without a toggle; with needsConsent set the profile is the request's as prepared, so a cancel changes nothing.
type featuresResponse struct {
	Profile    profile.Profile     `json:"profile"`
	Choices    []featureChoiceBody `json:"choices"`
	Resolution *resolutionBody     `json:"resolution"`
}

// resolutionBody is what a toggle changes beyond the toggled feature, and which of those changes need consent.
type resolutionBody struct {
	Changes      []resolve.Change `json:"changes"`
	Consent      []resolve.Change `json:"consent"`
	NeedsConsent bool             `json:"needsConsent"`
}

// featureChoiceBody is a choice plus how its infrastructure needs stand (ADR 0033).
type featureChoiceBody struct {
	profile.FeatureChoice
	Needs []needBody `json:"needs"`
}

// needBody is one dependency a feature needs. Mode is check.NeedMode, which ignores a loaded owner switch (Stage 4 may
// still show that as bundled), so an empty Mode on an on feature always comes with Reason off. Reason is empty while
// Met. An off feature's needs are met, except for a deliberately-on feature a chosen mode excludes: that one reports
// Reason excluded.
type needBody struct {
	Dependency string           `json:"dependency"`
	Mode       string           `json:"mode"`
	Met        bool             `json:"met"`
	Reason     model.NeedReason `json:"reason"`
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
	res, ok := s.prepareProfile(w, bundles, &p, req.SourceSHA256)
	if !ok {
		return
	}
	var resolution *resolutionBody
	if req.Toggle != nil {
		var t profile.Toggle
		p, t, err = p.ToggleFeature(bundles, req.Toggle.Feature, req.Toggle.Enabled, req.Toggle.Confirm, loadedToggles(res))
		resolution = &resolutionBody{Changes: nonNil(t.Changes), Consent: nonNil(t.Consent), NeedsConsent: t.Pending}
	}
	var choices []featureChoiceBody
	if err == nil {
		choices, err = featureChoices(bundles, p, overridesFor(res, p.Model.Chart))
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
		writeJSON(w, featuresResponse{Profile: p, Choices: choices, Resolution: resolution})
	}
}

// featureChoices lists p's feature choices with their needs, judged as check.Unmet does over the tree rendered with
// the loaded overrides, so Stage 5 and the needs findings agree. Answers the render refuses (reported by POST
// /api/render) fall back to the overrides alone, so they never keep Stage 5 from opening.
func featureChoices(bundles []model.Bundle, p profile.Profile, overrides *load.Result) ([]featureChoiceBody, error) {
	choices, err := p.FeatureChoices(bundles)
	if err != nil {
		return nil, err
	}
	// prepareProfile validated p, so its bundle is shipped.
	b := findBundle(bundles, p.Model.Chart, p.Model.Version)
	cat, err := p.FeatureCatalogue(bundles)
	if err != nil {
		return nil, err
	}
	opts := render.Options{Overrides: overrides, Catalogue: cat}
	settled := ownership.Settle(*b, p, opts.Overrides)
	tree, err := render.Render(*b, settled, opts)
	if err != nil {
		tree = render.Tree{}
	}
	v := render.NewValues(tree, opts.Overrides)
	unmet := map[[2]string]model.NeedReason{}
	for _, n := range check.Unmet(*b, cat, settled, v) {
		unmet[[2]string{n.Feature, n.Dependency}] = n.Reason
	}
	on := settled.FeatureOn(cat, *b)
	needed := map[string][]string{}
	for _, f := range cat.Features {
		needed[f.ID] = f.Needs
	}
	out := make([]featureChoiceBody, 0, len(choices))
	for _, c := range choices {
		body := featureChoiceBody{FeatureChoice: c, Needs: []needBody{}}
		deps := slices.Clone(needed[c.ID])
		// An excluded need names a dependency whose mode turns the feature off, which it need not list in needs.
		for k := range unmet {
			if k[0] == c.ID && !slices.Contains(deps, k[1]) {
				deps = append(deps, k[1])
			}
		}
		slices.Sort(deps)
		for _, id := range deps {
			n := needBody{Dependency: id, Met: true}
			if d, ok := b.Dependency(id); ok {
				n.Mode = check.NeedMode(d, settled, on, v)
			}
			if r, ok := unmet[[2]string{c.ID, id}]; ok {
				n.Met, n.Reason = false, r
			}
			body.Needs = append(body.Needs, n)
		}
		out = append(out, body)
	}
	return out, nil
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
