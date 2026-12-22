package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/advanced"
	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
)

const (
	// queryPath names the override DELETE /api/overrides removes, a file path as GET /api/overrides lists it.
	queryPath = "path"
	// reasonReplacesLayer marks the 409 of an edit that would drop the session layer until replaceLoaded confirms it.
	reasonReplacesLayer = "replaces-layer"
)

var (
	errLayerChart   = errors.New("the loaded values file belongs to another chart than the profile")
	errNoLayer      = errors.New("the session has no overrides")
	errOutsideRoot  = errors.New("the path is not under the values root of the loaded file")
	errValueAndYAML = errors.New("set exactly one of value and yaml")
	errNotScalar    = errors.New("value must be a string, number, boolean or null; send lists and maps as yaml")
	errStaleEditor  = errors.New("the generated file changed since the editor opened it")
	errNotOverride  = errors.New("not an override")
	errDropsLayer   = errors.New("the edit names no loaded file and would drop the session's overrides; " +
		"set replaceLoaded to confirm")
)

// sessionRequest is the session a request works on: the profile and the loaded file it names, as on render.
type sessionRequest struct {
	Profile      profile.Profile `json:"profile"`
	SourceSHA256 string          `json:"sourceSha256"`
}

// editRequest is a session request that stores a layer. ReplaceLoaded confirms that an edit naming no loaded file
// drops the session's loaded file or another chart's hand edits (ADR 0047, Decision 10).
type editRequest struct {
	sessionRequest
	ReplaceLoaded bool `json:"replaceLoaded"`
}

// advancedRequest is the body of POST /api/advanced.
type advancedRequest struct {
	sessionRequest
	Feature string `json:"feature"`
}

// advancedResponse is a Stage 6 page's Advanced section.
type advancedResponse struct {
	Fields []advanced.Field `json:"fields"`
	Count  int              `json:"count"`
}

// overrideRequest is the body of POST /api/overrides: Value for a typed row, YAML for text kept as typed. Feature is
// the Advanced page the edit comes from; empty skips the outside-feature check.
type overrideRequest struct {
	editRequest
	Feature string          `json:"feature"`
	Path    string          `json:"path"`
	Value   json.RawMessage `json:"value,omitempty"`
	YAML    *string         `json:"yaml,omitempty"`
}

// overridesResponse lists the session layer's overrides.
type overridesResponse struct {
	Overrides []overrides.Override `json:"overrides"`
	Count     int                  `json:"count"`
}

// expertSaveRequest is the body of PUT /api/expert; BaseSHA256 is the sha256 of the text the editor opened.
type expertSaveRequest struct {
	editRequest
	Text       string `json:"text"`
	BaseSHA256 string `json:"baseSha256"`
}

// ownedLine is a unit the render wrote, which the editor marks; Path is a file path, Line its key line.
type ownedLine struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// expertResponse is the composed file the Expert editor shows, and its schema findings with their lines.
type expertResponse struct {
	Text     string          `json:"text"`
	SHA256   string          `json:"sha256"`
	Owned    []ownedLine     `json:"owned"`
	Findings []check.Finding `json:"findings"`
}

// expertSaveResponse is what an editor save changed, and the file composed from the new layer.
type expertSaveResponse struct {
	overrides.ReplaceReport
	expertResponse
}

// staleBody answers a stale editor save with the fresh text to rebase on.
type staleBody struct {
	Error  string `json:"error"`
	Text   string `json:"text"`
	SHA256 string `json:"sha256"`
}

// dropBody refuses an edit that would drop the session layer without replaceLoaded.
type dropBody struct {
	Error  string `json:"error"`
	Reason string `json:"reason"`
}

// refusalBody is a refused override edit (ADR 0047, Decision 9); the UI words it by Reason.
type refusalBody struct {
	Path    string           `json:"path"`
	Reason  overrides.Reason `json:"reason"`
	Message string           `json:"message"`
}

// validateError is a validate.Error as POST /api/validate returns it.
type validateError struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// validateResponse names the chart version validated against; Errors is empty for a valid file.
type validateResponse struct {
	SchemaVersion string          `json:"schemaVersion"`
	Errors        []validateError `json:"errors"`
}

// session is a request's settled profile rendered over the layer its sha names.
type session struct {
	b, cat model.Bundle
	// raw is the profile before Settle, which a re-render over another layer settles afresh.
	raw   profile.Profile
	p     profile.Profile
	layer overrides.Layer
	res   *load.Result
	tree  render.Tree
	chart fs.FS
}

// openSession prepares p and renders it over the session layer; the caller holds loadMu. False after writing the error.
func (s *Server) openSession(w http.ResponseWriter, bundles []model.Bundle, p profile.Profile, sha string) (session, bool) {
	// prepareProfile validated p, so its bundle is shipped.
	b := findBundle(bundles, p.Model.Chart, p.Model.Version)
	layer, err := s.layerLocked(sha, *b)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return session{}, false
	}
	cat, err := p.FeatureCatalogue(bundles)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return session{}, false
	}
	chart, err := model.ChartCopy(s.models, b.Version)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return session{}, false
	}
	ss := session{b: *b, cat: cat, raw: p, chart: chart}
	if err := ss.renderOver(layer); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return session{}, false
	}
	return ss, true
}

// renderOver settles the profile and renders it over l, so the tree pins l's hand paths; it replaces the session's
// layer, overrides, profile and tree.
func (ss *session) renderOver(l overrides.Layer) error {
	res := renderedOverrides(l, ss.b.Chart)
	p := ownership.Settle(ss.b, ss.raw, res)
	tree, err := render.Render(ss.b, p, render.Options{Overrides: res, Catalogue: ss.cat})
	if err != nil {
		return err
	}
	ss.layer, ss.res, ss.p, ss.tree = l, res, p, tree
	return nil
}

// prepareSession decodes a request embedding sessionRequest, settles its profile and locks loadMu, which the caller
// releases when it returns true.
func (s *Server) prepareSession(w http.ResponseWriter, r *http.Request, req any, sr *sessionRequest) (session, bool) {
	if err := decodeJSON(w, r, req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid request: "+err.Error(), "")
		return session{}, false
	}
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return session{}, false
	}
	p := sr.Profile
	if _, ok := s.prepareProfile(w, bundles, &p, sr.SourceSHA256); !ok {
		return session{}, false
	}
	s.loadMu.Lock()
	ss, ok := s.openSession(w, bundles, p, sr.SourceSHA256)
	if !ok {
		s.loadMu.Unlock()
	}
	return ss, ok
}

// layerLocked is the layer a request for b's chart works on; the caller holds loadMu. sha names the loaded file; an
// empty sha names the session's hand edits, a fresh empty layer when there are none for b's chart.
func (s *Server) layerLocked(sha string, b model.Bundle) (overrides.Layer, error) {
	switch {
	case sha != "" && s.loadedSHA() != sha:
		return overrides.Layer{}, errSourceMismatch
	case sha != "" && s.layer.Report().Chart != b.Chart:
		return overrides.Layer{}, errLayerChart
	case sha != "":
		return *s.layer, nil
	case s.layer != nil && s.layer.Report() == nil && s.handChart == b.Chart:
		return *s.layer, nil
	}
	return overrides.Empty(b.Guard()), nil
}

// keepsLayerLocked is false, after answering 409, when an edit naming sha would drop a loaded file or another chart's
// hand edits that req has not confirmed replacing; the caller holds loadMu. Those edits live only in the session.
func (s *Server) keepsLayerLocked(w http.ResponseWriter, req editRequest, b model.Bundle) bool {
	drops := req.SourceSHA256 == "" && s.layer != nil &&
		(s.layer.Report() != nil || (s.handChart != b.Chart && len(s.layer.Hand()) > 0))
	if !drops || req.ReplaceLoaded {
		return true
	}
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(dropBody{Error: errDropsLayer.Error(), Reason: reasonReplacesLayer})
	return false
}

// storeLocked makes l the session layer; the caller holds loadMu. An empty-based l belongs to b's chart and replaces
// a loaded file, which the request named no longer.
func (s *Server) storeLocked(l overrides.Layer, b model.Bundle) {
	if l.Report() == nil {
		if s.loadedSHA() != "" {
			s.written, s.generated = nil, nil
		}
		s.handChart = b.Chart
	}
	s.layer = &l
}

// renderedOverrides is what a render of chart reads from l, as slotLocked gives it: nil for an empty layer without
// hand edits.
func renderedOverrides(l overrides.Layer, chart string) *load.Result {
	if l.Report() == nil && len(l.Hand()) == 0 {
		return nil
	}
	res := l.Result()
	if l.Report() == nil {
		res.Report.Chart = chart
	}
	return overridesFor(res, chart)
}

// handleAdvanced lists the Advanced rows of one feature's Stage 6 page. It has no side effects.
func (s *Server) handleAdvanced(w http.ResponseWriter, r *http.Request) {
	var req advancedRequest
	ss, ok := s.prepareSession(w, r, &req, &req.sessionRequest)
	if !ok {
		return
	}
	defer s.loadMu.Unlock()
	answers, err := render.Answers(ss.b, ss.p)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	fields, err := advanced.Fields(ss.b, ss.cat, ss.chart, req.Feature, answers, render.NewValues(ss.tree, ss.res), ss.layer)
	switch {
	case errors.Is(err, advanced.ErrUnknownFeature):
		writeError(w, http.StatusNotFound, err.Error(), "")
		return
	case err != nil:
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	if fields == nil {
		fields = []advanced.Field{}
	}
	writeJSON(w, advancedResponse{Fields: fields, Count: len(fields)})
}

// handleSetOverride sets one hand override from an Advanced row: checked against the feature's keys, the written
// paths and the schema first, then kept in the layer. The value is never logged.
func (s *Server) handleSetOverride(w http.ResponseWriter, r *http.Request) {
	var req overrideRequest
	ss, ok := s.prepareSession(w, r, &req, &req.sessionRequest)
	if !ok {
		return
	}
	defer s.loadMu.Unlock()
	if !s.keepsLayerLocked(w, req.editRequest, ss.b) {
		return
	}
	p, err := roundtrip.ParsePath(req.Path)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	if (req.YAML == nil) == (len(req.Value) == 0) {
		writeError(w, http.StatusUnprocessableEntity, errValueAndYAML.Error(), "")
		return
	}
	var value any
	if req.YAML != nil {
		if value, err = validate.Decode([]byte(*req.YAML)); err != nil {
			writeEditError(w, &overrides.RefusalError{Path: req.Path, Reason: overrides.ReasonInvalidYAML, Err: err})
			return
		}
	} else if value, err = scalar(req.Value); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	answers, err := render.Answers(ss.b, ss.p)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	if err := advanced.CheckEdit(ss.b, ss.cat, ss.chart, req.Feature, answers, p, value); err != nil {
		writeEditError(w, err)
		return
	}
	var next overrides.Layer
	if req.YAML != nil {
		next, err = ss.layer.SetText(p, []byte(*req.YAML))
	} else {
		next, err = ss.layer.Set(p, value)
	}
	if err != nil {
		writeEditError(w, err)
		return
	}
	if err := ss.renderOver(next); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	s.storeLocked(next, ss.b)
	writeJSON(w, listing(next, ss.tree))
}

// handleRemoveOverride takes one listed override out of the session layer; the render or the chart default applies
// again. Any other path is 404, so no value the layer merely holds is deleted.
func (s *Server) handleRemoveOverride(w http.ResponseWriter, r *http.Request) {
	file, err := roundtrip.ParsePath(r.URL.Query().Get(queryPath))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	if s.layer == nil {
		writeError(w, http.StatusNotFound, errNoLayer.Error(), "")
		return
	}
	root := s.layer.Root()
	if len(file) < len(root) || !slices.Equal(file[:len(root)], root) {
		writeError(w, http.StatusUnprocessableEntity, errOutsideRoot.Error(), "")
		return
	}
	if !slices.ContainsFunc(s.layer.List(s.lastRender), func(o overrides.Override) bool { return o.Path == file.String() }) {
		writeError(w, http.StatusNotFound, errNotOverride.Error(), "")
		return
	}
	next, err := s.layer.Remove(file[len(root):])
	if err != nil {
		writeEditError(w, err)
		return
	}
	s.layer = &next
	writeJSON(w, listing(next, s.lastRender))
}

// handleListOverrides lists the session layer's overrides with their origins; a conflict is judged against the last
// render.
func (s *Server) handleListOverrides(w http.ResponseWriter, _ *http.Request) {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	if s.layer == nil {
		writeJSON(w, overridesResponse{Overrides: []overrides.Override{}})
		return
	}
	writeJSON(w, listing(*s.layer, s.lastRender))
}

// handleExpert composes the file the Expert editor shows: the render over the layer, the units it wrote, and the
// schema findings with their lines. It has no side effects.
func (s *Server) handleExpert(w http.ResponseWriter, r *http.Request) {
	var req sessionRequest
	ss, ok := s.prepareSession(w, r, &req, &req)
	if !ok {
		return
	}
	defer s.loadMu.Unlock()
	c, findings, err := overrides.Check(ss.layer, ss.tree, ss.b, ss.chart)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	writeJSON(w, newExpertResponse(c, findings))
}

// handleSaveExpert makes the editor's text the new layer (overrides.Replace). A text based on another composition
// than the current one is refused with 409 and the fresh text, so a concurrent change is never overwritten.
func (s *Server) handleSaveExpert(w http.ResponseWriter, r *http.Request) {
	var req expertSaveRequest
	ss, ok := s.prepareSession(w, r, &req, &req.sessionRequest)
	if !ok {
		return
	}
	defer s.loadMu.Unlock()
	if !s.keepsLayerLocked(w, req.editRequest, ss.b) {
		return
	}
	c, err := overrides.Compose(ss.layer, ss.tree)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	if sum := digest(c.Bytes); sum != req.BaseSHA256 {
		w.Header().Set(headerContentType, contentTypeJSON)
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(staleBody{Error: errStaleEditor.Error(), Text: string(c.Bytes), SHA256: sum})
		return
	}
	next, report, err := overrides.Replace(ss.layer, []byte(req.Text), c)
	if err != nil {
		writeEditError(w, err)
		return
	}
	// The tree rendered over the old layer does not pin the hand paths Replace just added, so composing with it would
	// write the rendered value back over an edited owned key.
	if err := ss.renderOver(next); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	nc, findings, err := overrides.Check(next, ss.tree, ss.b, ss.chart)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	s.storeLocked(next, ss.b)
	report.Hand, report.Removed, report.Rerendered = nonNil(report.Hand), nonNil(report.Removed), nonNil(report.Rerendered)
	writeJSON(w, expertSaveResponse{ReplaceReport: report, expertResponse: newExpertResponse(nc, findings)})
}

// handleValidate validates the posted values file against the embedded chart copy of the chart and version queried;
// the optional root query names where the chart's values sit. It reports errors and leaves severity to the caller.
func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	text, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, bodyErrorStatus(err), err.Error(), "")
		return
	}
	b, ok := s.queriedBundle(w, r)
	if !ok {
		return
	}
	var root roundtrip.Path
	if q := r.URL.Query(); q.Has(queryRoot) {
		if root, err = roundtrip.ParsePath(q.Get(queryRoot)); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
			return
		}
	}
	chart, err := model.ChartCopy(s.models, b.Version)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	res, err := validate.Values(chart, text, root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, fmt.Sprintf("no chart copy for bundle %s %s", b.Chart, b.Version), "")
		return
	case err != nil:
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	body := validateResponse{SchemaVersion: res.SchemaVersion, Errors: make([]validateError, 0, len(res.Errors))}
	for _, e := range res.Errors {
		body.Errors = append(body.Errors, validateError{Path: e.Path, Line: e.Line, Message: e.Message})
	}
	writeJSON(w, body)
}

// listing is l's overrides, conflicts judged against tree.
func listing(l overrides.Layer, tree render.Tree) overridesResponse {
	list := l.List(tree)
	if list == nil {
		list = []overrides.Override{}
	}
	return overridesResponse{Overrides: list, Count: len(list)}
}

func newExpertResponse(c overrides.Composed, findings []check.Finding) expertResponse {
	owned := make([]ownedLine, 0, len(c.Rendered))
	for _, u := range c.Rendered {
		owned = append(owned, ownedLine{Path: u.Path.String(), Line: u.Line})
	}
	if findings == nil {
		findings = []check.Finding{}
	}
	return expertResponse{Text: string(c.Bytes), SHA256: digest(c.Bytes), Owned: owned, Findings: findings}
}

// scalar decodes a typed row's JSON value; integers stay integers so the file gets 8080, not 8080.0.
func scalar(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	switch v := v.(type) {
	case nil, string, bool:
		return v, nil
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, nil
		}
		return v.Float64()
	}
	return nil, errNotScalar
}

// writeEditError answers a RefusalError with 422 and its code (ADR 0047, Decision 9), any other error with 422 too.
func writeEditError(w http.ResponseWriter, err error) {
	var ref *overrides.RefusalError
	if !errors.As(err, &ref) {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(refusalBody{Path: ref.Path, Reason: ref.Reason, Message: ref.Error()})
}
