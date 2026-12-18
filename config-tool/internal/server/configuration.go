package server

import (
	"errors"
	"net/http"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/configuration"
	"github.com/FIWARE/data-space-connector/config-tool/internal/dataspace"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// questionsResponse is GET /api/configuration: every feature of the bundle's chart, in catalogue order (ADR 0044).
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
// null without a bound; InheritsFrom is the foundation whose answer the field follows until overridden, "" for none.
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
	// InheritsFrom names its source with the source's label and stage, so the UI can link it.
	InheritsFrom *answerLabel `json:"inheritsFrom"`
	// Services is what a serviceTable field offers (ADR 0046); null for any other type.
	Services *servicesBody `json:"services,omitempty"`
}

// servicesBody is the bundle side of the services table: the public hosts rows may use, the seeds, and the choices of
// a credential. OwnFeature gates own rows; CredentialTypes is the answer whose types are the only ones offered.
type servicesBody struct {
	OwnFeature      string            `json:"ownFeature"`
	CredentialTypes answerLabel       `json:"credentialTypes"`
	Hosts           []serviceHostBody `json:"hosts"`
	Seeds           []serviceSeedBody `json:"seeds"`
	Formats         []string          `json:"formats"`
	Issuers         []string          `json:"issuers"`
}

// serviceHostBody is an allowed public host; Seed is the id of the seed that reserves it, "" when none does.
type serviceHostBody struct {
	answerLabel
	Seed string `json:"seed"`
}

// serviceSeedBody is a bundle seed in its stored answer form, so the UI edits it like a stored row.
type serviceSeedBody struct {
	Feature string         `json:"feature"`
	Row     map[string]any `json:"row"`
}

// pagesRequest is the body of POST /api/configuration; SourceSHA256 names the loaded slot as on save.
type pagesRequest struct {
	Profile      profile.Profile `json:"profile"`
	SourceSHA256 string          `json:"sourceSha256"`
}

// pagesResponse is the Stage 6 pages in dependency order and the Stage 5 counter of pages that need configuration.
// ServiceHosts resolves each allowed public host of the services table over the profile's answers; "" when unresolved.
type pagesResponse struct {
	Pages             []configuration.Page `json:"pages"`
	NeedConfiguration int                  `json:"needConfiguration"`
	ServiceHosts      map[string]string    `json:"serviceHosts"`
}

// handleQuestions lists the question definitions of chart@version; an empty version means the latest. Titles,
// summaries and docs come from the role catalogue, since a bundle without roles declares feature bodies only.
func (s *Server) handleQuestions(w http.ResponseWriter, r *http.Request) {
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	b, ok := queriedBundleIn(w, r, bundles)
	if !ok {
		return
	}
	cat, err := model.RoleCatalogue(bundles, b.Chart, b.Version)
	switch {
	case errors.Is(err, model.ErrNoRoles):
		cat = b
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	body := questionsResponse{Features: []featureQuestionsBody{}}
	for _, f := range cat.Features {
		if f.Chart != b.Chart {
			continue
		}
		fb := featureQuestionsBody{Feature: f.ID, Title: f.Title, Summary: f.Summary, Docs: f.Docs, Keys: nonNil(f.Keys), Questions: make([]featureQuestionBody, 0, len(f.Questions))}
		for _, q := range f.Questions {
			id := model.QuestionID(f.ID, q.ID)
			fb.Questions = append(fb.Questions, featureQuestionBody{
				AnswerID: id, ID: q.ID, Label: q.Label, Help: q.Help, Type: q.Type, Options: nonNil(q.Options),
				Default: q.Default, Minimum: q.Minimum, Required: q.Required, Docs: q.Docs, Renders: nonNil(render.Targets(b, id)),
				InheritsFrom: inheritsFromBody(b, q.InheritsFrom), Services: servicesBodyOf(b, q.Type),
			})
		}
		body.Features = append(body.Features, fb)
	}
	writeJSON(w, body)
}

// servicesBodyOf is the services table's offer for a question of type t; nil for another type or without a table.
func servicesBodyOf(b model.Bundle, t model.QuestionType) *servicesBody {
	c, ok := b.Services()
	if t != model.QuestionServiceTable || !ok {
		return nil
	}
	body := &servicesBody{
		OwnFeature: c.OwnFeature, CredentialTypes: newAnswerLabel(b, dataspace.CredentialTypesID),
		Hosts: make([]serviceHostBody, 0, len(c.Hosts)), Seeds: make([]serviceSeedBody, 0, len(c.Seeds)),
		Formats: model.ServiceFormats(), Issuers: model.ServiceIssuerChoices(),
	}
	for _, h := range c.Hosts {
		hb := serviceHostBody{answerLabel: newAnswerLabel(b, h)}
		if i := slices.IndexFunc(c.Seeds, func(r model.ServiceRow) bool { return r.PublicHost == h }); i >= 0 {
			hb.Seed = c.Seeds[i].ID
		}
		body.Hosts = append(body.Hosts, hb)
	}
	for _, seed := range c.Seeds {
		body.Seeds = append(body.Seeds, serviceSeedBody{Feature: seed.Feature, Row: seed.Answer()})
	}
	return body
}

// serviceHostsOf resolves b's allowed public hosts over p's answers; nil without a table.
func serviceHostsOf(b model.Bundle, p profile.Profile) map[string]string {
	c, ok := b.Services()
	if !ok {
		return nil
	}
	answers, _ := render.Answers(b, p)
	out := make(map[string]string, len(c.Hosts))
	for _, h := range c.Hosts {
		v, _ := answers[h].(string)
		out[h] = v
	}
	return out
}

// inheritsFromBody labels source; nil when the question inherits nothing.
func inheritsFromBody(b model.Bundle, source string) *answerLabel {
	if source == "" {
		return nil
	}
	l := newAnswerLabel(b, source)
	return &l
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
		pg.Inherited, pg.Overridden = nonNil(pg.Inherited), nonNil(pg.Overridden)
	}
	writeJSON(w, pagesResponse{
		Pages: nonNil(pages), NeedConfiguration: configuration.NeedConfiguration(pages), ServiceHosts: nonNilMap(serviceHostsOf(*b, p)),
	})
}

// loadedFor is what a render with opts tells the pages: the services table's rows and, with loaded overrides, the
// paths kept as loaded and the answer ids the markers could not derive.
func loadedFor(b model.Bundle, p profile.Profile, opts render.Options) (configuration.Loaded, error) {
	tree, err := render.Render(b, p, opts)
	if err != nil {
		return configuration.Loaded{}, err
	}
	res := opts.Overrides
	if res == nil {
		return configuration.Loaded{Services: tree.Services}, nil
	}
	return configuration.Loaded{
		Pinned: render.PinnedPaths(tree, res), Underived: underivedOf(res.Report.Markers), Services: tree.Services,
	}, nil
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
