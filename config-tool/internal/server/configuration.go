package server

import (
	"net/http"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/configuration"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// questionsResponse is GET /api/configuration: every feature of the bundle's chart, in catalogue order (ADR 0034).
type questionsResponse struct {
	Features []featureQuestionsBody `json:"features"`
}

// featureQuestionsBody is one feature's page definition; Questions is empty for a feature with nothing to configure yet.
type featureQuestionsBody struct {
	Feature   string                `json:"feature"`
	Title     string                `json:"title"`
	Summary   string                `json:"summary"`
	Docs      string                `json:"docs"`
	Keys      []string              `json:"keys"`
	Questions []featureQuestionBody `json:"questions"`
}

// featureQuestionBody is one Stage 6 field. Default is the chart default the field shows and never an answer; Minimum is
// null without a bound.
type featureQuestionBody struct {
	AnswerID string             `json:"answerId"`
	ID       string             `json:"id"`
	Label    string             `json:"label"`
	Help     string             `json:"help"`
	Type     model.QuestionType `json:"type"`
	Options  []model.Option     `json:"options"`
	Default  any                `json:"default"`
	Minimum  *float64           `json:"minimum"`
	Required bool               `json:"required"`
	Docs     string             `json:"docs"`
	Renders  []render.TargetRef `json:"renders"`
}

// pagesRequest is the body of POST /api/configuration; SourceSHA256 names the loaded slot as on save.
type pagesRequest struct {
	Profile      profile.Profile `json:"profile"`
	SourceSHA256 string          `json:"sourceSha256"`
}

// pagesResponse is the Stage 6 pages in dependency order and the Stage 5 counter of pages that need configuration.
type pagesResponse struct {
	Pages             []configuration.Page `json:"pages"`
	NeedConfiguration int                  `json:"needConfiguration"`
}

// handleQuestions lists the question definitions of chart@version; an empty version means the latest.
func (s *Server) handleQuestions(w http.ResponseWriter, r *http.Request) {
	b, ok := s.queriedBundle(w, r)
	if !ok {
		return
	}
	body := questionsResponse{Features: []featureQuestionsBody{}}
	for _, f := range b.Features {
		if f.Chart != b.Chart {
			continue
		}
		fb := featureQuestionsBody{Feature: f.ID, Title: f.Title, Summary: f.Summary, Docs: f.Docs, Keys: nonNil(f.Keys), Questions: make([]featureQuestionBody, 0, len(f.Questions))}
		for _, q := range f.Questions {
			id := model.QuestionID(f.ID, q.ID)
			fb.Questions = append(fb.Questions, featureQuestionBody{
				AnswerID: id, ID: q.ID, Label: q.Label, Help: q.Help, Type: q.Type, Options: nonNil(q.Options),
				Default: q.Default, Minimum: q.Minimum, Required: q.Required, Docs: q.Docs, Renders: nonNil(render.Targets(b, id)),
			})
		}
		body.Features = append(body.Features, fb)
	}
	writeJSON(w, body)
}

// handlePages lays out the Stage 6 pages of the profile. It has no side effects: unlike POST /api/render it keeps no
// baseline, and it reads the loaded slot only through the pinned leaves and underived answers it reports.
func (s *Server) handlePages(w http.ResponseWriter, r *http.Request) {
	var req pagesRequest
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
	// prepareProfile validated p, so its bundle is shipped.
	b := findBundle(bundles, p.Model.Chart, p.Model.Version)
	cat, err := p.FeatureCatalogue(bundles)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	opts := render.Options{Overrides: overridesFor(res, b.Chart), Catalogue: cat}
	p = ownership.Settle(*b, p, opts.Overrides)
	loaded, err := loadedFor(*b, p, opts)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	pages, err := configuration.Pages(cat, *b, p, loaded)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	for i := range pages {
		pg := &pages[i]
		pg.Questions, pg.Answered, pg.Kept = nonNil(pg.Questions), nonNil(pg.Answered), nonNil(pg.Kept)
		pg.Underived, pg.Missing = nonNil(pg.Underived), nonNil(pg.Missing)
	}
	writeJSON(w, pagesResponse{Pages: nonNil(pages), NeedConfiguration: configuration.NeedConfiguration(pages)})
}

// loadedFor is what the loaded overrides of opts tell the pages: the leaves a render with them pins, the hand-written
// leaves the file keeps though nothing renders them, and the answer ids the markers could not derive. Zero without
// overrides.
func loadedFor(b model.Bundle, p profile.Profile, opts render.Options) (configuration.Loaded, error) {
	res := opts.Overrides
	if res == nil {
		return configuration.Loaded{}, nil
	}
	tree, err := render.Render(b, p, opts)
	if err != nil {
		return configuration.Loaded{}, err
	}
	var loaded configuration.Loaded
	for _, l := range tree.Leaves {
		if l.Provenance.Pinned {
			loaded.Pinned = append(loaded.Pinned, l.Path.String())
		}
	}
	// render.pin keeps exactly these entries; their paths carry the file's root, the pages want chart paths.
	for _, e := range slices.Concat(res.Report.Unknown, res.Report.Skipped) {
		path, err := roundtrip.ParsePath(e.Path)
		if err != nil || len(path) < len(res.Root) || !slices.Equal(path[:len(res.Root)], res.Root) {
			continue
		}
		loaded.Pinned = append(loaded.Pinned, path[len(res.Root):].String())
	}
	loaded.Underived = underivedOf(res.Report.Markers)
	return loaded, nil
}

// underivedOf is the union of the markers' underived answer ids, sorted.
func underivedOf(markers []load.Marker) []string {
	var ids []string
	for _, m := range markers {
		ids = append(ids, m.Underived...)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}
