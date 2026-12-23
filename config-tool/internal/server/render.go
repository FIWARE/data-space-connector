package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/export"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/requirements"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
)

// renderRequest is the body of POST /api/render; SourceSHA256 names the loaded slot as on save, and
// empty renders without overrides whatever the server holds. Scan is the UI's last cluster.Result, absent or null
// when there was none (ADR 0038); Reconfigure confirms the target's same-named release is the one reopened (ADR 0041).
type renderRequest struct {
	Profile      profile.Profile `json:"profile"`
	SourceSHA256 string          `json:"sourceSha256"`
	Scan         json.RawMessage `json:"scan,omitempty"`
	Reconfigure  bool            `json:"reconfigure,omitempty"`
	// ProfilePath is where the profile is saved, "" while unsaved; the generated header names its base name.
	ProfilePath string `json:"profilePath,omitempty"`
}

// renderResponse is the tree of POST /api/render, its change against the previous render, the pins (ADR 0045),
// the L2 findings, which never fail the request, and the Secrets the values reference but the tool never creates.
type renderResponse struct {
	Tree render.Tree     `json:"tree"`
	Diff render.TreeDiff `json:"diff"`
	// Derived is what the answer change did to the derived answers since the previous render.
	Derived  answerDiffBody        `json:"derived"`
	Pins     []pinBody             `json:"pins"`
	Findings []check.Finding       `json:"findings"`
	Secrets  []requirements.Secret `json:"secrets"`
	// Values is the file POST /api/generate writes to a new output or the loaded source (ADR 0051); ValuesDiff is
	// its diff against the loaded file, every line inserted without one, and Owned its marker-run lines.
	Values     string             `json:"values"`
	ValuesDiff []export.DiffLine  `json:"valuesDiff"`
	Owned      []export.LineRange `json:"owned"`
	// BundleNames are the files POST /api/generate {dir} writes for this profile (ADR 0052 § 1).
	BundleNames bundleNamesBody `json:"bundleNames"`
}

// answerLabel names an answer id for the UI with its bundle label and stage; Label is "" for an id the bundle
// does not know.
type answerLabel struct {
	ID    string      `json:"id"`
	Label string      `json:"label"`
	Stage model.Stage `json:"stage"`
}

// newAnswerLabel labels id from b.
func newAnswerLabel(b model.Bundle, id string) answerLabel {
	label, stage, _ := b.AnswerLabel(id)
	return answerLabel{ID: id, Label: label, Stage: stage}
}

// pinBody is a render.Pin whose sources carry their labels, so the UI needs no lookup.
type pinBody struct {
	render.Pin
	Sources []answerLabel `json:"sources"`
}

// answerDiffBody is render.AnswerDiff with each entry's label and stage.
type answerDiffBody struct {
	Rederived []rederivedBody `json:"rederived"`
	Pinned    []pinnedBody    `json:"pinned"`
}

// rederivedBody is a render.DerivedChange with its answer's label and stage.
type rederivedBody struct {
	render.DerivedChange
	Label string      `json:"label"`
	Stage model.Stage `json:"stage"`
}

// pinnedBody is a render.PinnedAnswer with its answer's label and stage.
type pinnedBody struct {
	render.PinnedAnswer
	Label string      `json:"label"`
	Stage model.Stage `json:"stage"`
}

// newPinBodies labels the sources of pins.
func newPinBodies(b model.Bundle, pins []render.Pin) []pinBody {
	bodies := make([]pinBody, 0, len(pins))
	for _, p := range pins {
		sources := make([]answerLabel, 0, len(p.Sources))
		for _, id := range p.Sources {
			sources = append(sources, newAnswerLabel(b, id))
		}
		bodies = append(bodies, pinBody{Pin: p, Sources: sources})
	}
	return bodies
}

// newAnswerDiffBody labels every entry of d.
func newAnswerDiffBody(b model.Bundle, d render.AnswerDiff) answerDiffBody {
	body := answerDiffBody{Rederived: make([]rederivedBody, 0, len(d.Rederived)), Pinned: make([]pinnedBody, 0, len(d.Pinned))}
	for _, c := range d.Rederived {
		l := newAnswerLabel(b, c.ID)
		body.Rederived = append(body.Rederived, rederivedBody{DerivedChange: c, Label: l.Label, Stage: l.Stage})
	}
	for _, c := range d.Pinned {
		l := newAnswerLabel(b, c.ID)
		body.Pinned = append(body.Pinned, pinnedBody{PinnedAnswer: c, Label: l.Label, Stage: l.Stage})
	}
	return body
}

// foundationsResponse lists a bundle's foundations in declaration order with their fan-out.
type foundationsResponse struct {
	Foundations []foundationBody `json:"foundations"`
	// Resources is the figures each resource profile renders; null for a bundle that sizes nothing.
	Resources *resourcesBody `json:"resources"`
}

// resourcesBody is the bundle's resources table as the Stage 3 preview shows it; unsized components are a rule
// input only and stay out.
type resourcesBody struct {
	Answer     string                  `json:"answer"`
	MeasuredOn string                  `json:"measuredOn"`
	Doc        string                  `json:"doc"`
	Components []resourceComponentBody `json:"components"`
	// Profiles maps a choice value to the spec of every component, by component id.
	Profiles map[string]map[string]model.ResourceSpec `json:"profiles"`
}

type resourceComponentBody struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"path"`
}

// newResourcesBody is the preview of t; nil when t is.
func newResourcesBody(t *model.ResourceTable) *resourcesBody {
	if t == nil {
		return nil
	}
	body := &resourcesBody{Answer: t.Answer, MeasuredOn: t.MeasuredOn, Doc: t.Doc, Components: make([]resourceComponentBody, 0, len(t.Components)), Profiles: t.Profiles}
	for _, c := range t.Components {
		body.Components = append(body.Components, resourceComponentBody{ID: c.ID, Label: c.Label, Path: c.Path})
	}
	return body
}

type foundationBody struct {
	ID    string               `json:"id"`
	Stage model.Stage          `json:"stage"`
	Type  model.FoundationType `json:"type"`
	// Group is the Stage 3 panel, never empty.
	Group model.FoundationGroup `json:"group"`
	// Default is the template a derived answer comes from; empty when there is none.
	Default string `json:"default"`
	// DefaultWhen gates Default on another answer; null when Default always applies.
	DefaultWhen *model.Condition `json:"defaultWhen"`
	// Prefix is the template the answer must start with; empty when there is none.
	Prefix string `json:"prefix"`
	// Options are the values a choice offers; empty for every other type.
	Options []model.Option     `json:"options"`
	Label   string             `json:"label"`
	Help    string             `json:"help"`
	Doc     string             `json:"doc"`
	Targets []render.TargetRef `json:"targets"`
	Count   int                `json:"count"`
	// Components are the distinct top-level keys of Targets, sorted.
	Components []string `json:"components"`
	// Features hide the foundation in Stage 3 while any is off; empty when it is always shown.
	Features []string `json:"features"`
}

// handleRender renders the profile's answers against the bundle it names, pinning the hand edits of the
// load sourceSha256 names, and diffs the tree against the previous render of that same source.
func (s *Server) handleRender(w http.ResponseWriter, r *http.Request) {
	var req renderRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid render request: "+err.Error(), "")
		return
	}
	scan, err := decodeScan(req.Scan)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid scan: "+err.Error(), "")
		return
	}
	pr, ok := s.prepareRender(w, req)
	if !ok {
		return
	}
	// Held across the render, so a concurrent load cannot reset lastRender to a tree it did not pin.
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	st, ok := s.settleLocked(w, req.SourceSHA256, pr)
	if !ok {
		return
	}
	b, cat, p, tree, layer, chart := st.b, st.cat, st.p, st.tree, st.layer, st.chart
	pins, err := render.Pins(*b, p, tree, cat)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	findings, err := check.Evaluate(*b, p, st.opts, ownership.Env{Scan: scan, Reconfigure: req.Reconfigure})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	composed, schema, err := overrides.Check(layer, tree, *b, chart)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	values, err := validate.Coalesced(chart, composed.Bytes, layer.Root())
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	valueFindings, err := check.Values(*b, cat, p, values)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	findings = overrides.Locate(append(append(findings, schema...), valueFindings...), composed)
	check.Sort(findings)
	secrets, err := requirements.Secrets(*b, cat, p, values)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	if secrets == nil {
		secrets = []requirements.Secret{}
	}
	out, err := st.generate(req.ProfilePath)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	// A render of another source (e.g. a new configuration after a load) or of another chart or version (a
	// Stage 1 switch keeps the source) starts a new baseline.
	if s.lastRenderSHA != req.SourceSHA256 || s.lastProfile.Model != p.Model {
		s.resetRender()
	}
	derived, err := render.DerivedDiff(*b, s.lastProfile, p, cat)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	diff := render.Diff(*b, s.lastRender, tree)
	s.lastRender, s.lastRenderSHA, s.lastProfile = tree, req.SourceSHA256, p
	writeJSON(w, renderResponse{Tree: tree, Diff: diff, Derived: newAnswerDiffBody(*b, derived), Pins: newPinBodies(*b, pins),
		Findings: findings, Secrets: secrets, Values: string(out.Bytes),
		ValuesDiff: nonNil(export.Diff(layer.Loaded(), out.Bytes)), Owned: nonNil(export.OwnedRanges(out.Bytes)),
		BundleNames: newBundleNames(req.ProfilePath, pr.p)})
}

// preparedRender is a render request's profile, prepared as a save prepares it, and its bundles.
type preparedRender struct {
	bundles []model.Bundle
	p       profile.Profile
	// b is the bundle p names; prepareProfile validated p, so it is shipped.
	b *model.Bundle
}

// prepareRender prepares req's profile; false after writing the refusal. It takes loadMu itself.
func (s *Server) prepareRender(w http.ResponseWriter, req renderRequest) (preparedRender, bool) {
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return preparedRender{}, false
	}
	p := req.Profile
	if _, ok := s.prepareProfile(w, bundles, &p, req.SourceSHA256); !ok {
		return preparedRender{}, false
	}
	return preparedRender{bundles: bundles, p: p, b: findBundle(bundles, p.Model.Chart, p.Model.Version)}, true
}

// settledRender is a prepared profile settled and rendered over the overrides layer sha names.
type settledRender struct {
	b   *model.Bundle
	cat model.Bundle
	p   profile.Profile
	// saved is p as a save stores it: prepared, not settled, so the header hashes the profile file (ADR 0051 § 6).
	saved profile.Profile
	opts  render.Options
	tree  render.Tree
	layer overrides.Layer
	// foreignLayer is set when the loaded file is of another chart, so layer is empty rather than that file.
	foreignLayer bool
	// chart is b's embedded chart copy, which L1 validates against.
	chart fs.FS
}

// settleLocked settles and renders pr over the layer sha names; false after writing the refusal. The caller holds
// loadMu, so the render sees the layer a concurrent edit left.
func (s *Server) settleLocked(w http.ResponseWriter, sha string, pr preparedRender) (settledRender, bool) {
	sl, err := s.slotLocked(sha)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return settledRender{}, false
	}
	b, p := pr.b, pr.p
	cat, err := p.FeatureCatalogue(pr.bundles)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return settledRender{}, false
	}
	opts := render.Options{Overrides: overridesFor(sl.res, b.Chart), Catalogue: cat}
	p = ownership.Settle(*b, p, opts.Overrides)
	tree, err := render.Render(*b, p, opts)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return settledRender{}, false
	}
	layer, err := s.layerLocked(sha, *b)
	foreign := err != nil
	if foreign {
		// slotLocked accepted the sha, so the file is of another chart, which the render ignored too.
		layer = overrides.Empty(b.Guard())
	}
	chart, err := model.ChartCopy(s.models, b.Version)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return settledRender{}, false
	}
	return settledRender{b: b, cat: cat, p: p, saved: pr.p, opts: opts, tree: tree, layer: layer,
		foreignLayer: foreign, chart: chart}, true
}

// generate is the file st writes for the profile saved at profilePath ("" while unsaved), as the CLI generates it.
func (st settledRender) generate(profilePath string) (export.Output, error) {
	return export.Generate(export.NewInput(*st.b, st.cat, st.saved, profilePath, st.tree, st.layer))
}

// overridesFor is the loaded slot when it holds values of chart; paths of another chart would pin nonsense.
func overridesFor(res *load.Result, chart string) *load.Result {
	if res == nil || res.Report.Chart != chart {
		return nil
	}
	return res
}

// resetRender makes the next render diff against an empty tree and no previous answers; the caller holds loadMu.
func (s *Server) resetRender() {
	s.lastRender = render.Tree{}
	s.lastProfile = profile.Profile{}
}

// queriedBundle is the bundle of the chart and version query parameters, an empty version meaning the latest;
// false after writing the error.
func (s *Server) queriedBundle(w http.ResponseWriter, r *http.Request) (model.Bundle, bool) {
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return model.Bundle{}, false
	}
	return queriedBundleIn(w, r, bundles)
}

// queriedBundleIn is queriedBundle over bundles the caller already loaded.
func queriedBundleIn(w http.ResponseWriter, r *http.Request, bundles []model.Bundle) (model.Bundle, bool) {
	chart, version := r.URL.Query().Get(queryChart), r.URL.Query().Get(queryVersion)
	i := slices.IndexFunc(bundles, func(b model.Bundle) bool {
		return b.Chart == chart && (b.Version == version || version == "" && b.Latest)
	})
	if i < 0 {
		writeError(w, http.StatusNotFound, fmt.Sprintf("no bundle for chart %q version %q", chart, version), "")
		return model.Bundle{}, false
	}
	return bundles[i], true
}

// handleFoundations lists the foundations of chart@version; an empty version means the latest.
func (s *Server) handleFoundations(w http.ResponseWriter, r *http.Request) {
	b, ok := s.queriedBundle(w, r)
	if !ok {
		return
	}
	body := foundationsResponse{Foundations: make([]foundationBody, 0, len(b.Foundations)), Resources: newResourcesBody(b.Resources)}
	for _, f := range b.Foundations {
		targets := render.Targets(b, f.ID)
		components := []string{}
		for _, t := range targets {
			if !slices.Contains(components, t.Component) {
				components = append(components, t.Component)
			}
		}
		slices.Sort(components)
		// Declared foundations compile, so the compiled one exists.
		c, _ := b.Foundation(f.ID)
		body.Foundations = append(body.Foundations, foundationBody{
			ID: f.ID, Stage: f.Stage, Type: f.Type, Group: c.Group, Default: f.Default, DefaultWhen: f.DefaultWhen, Prefix: f.Prefix, Options: append([]model.Option{}, f.Options...),
			Label: f.Label, Help: f.Help, Doc: f.Doc,
			Targets: targets, Count: len(targets), Components: components, Features: append([]string{}, f.Features...),
		})
	}
	writeJSON(w, body)
}
