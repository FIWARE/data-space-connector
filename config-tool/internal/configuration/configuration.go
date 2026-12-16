// Package configuration lays out Stage 6: one page per feature whose questions render, in dependency order, each with
// its status (US-5.3, ADR 0044).
package configuration

import (
	"fmt"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/resolve"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Status says how far a page is configured.
type Status string

// Page statuses (ADR 0044, Decision 5).
const (
	// StatusDefaults: no question answered or kept, or no questions at all; the chart defaults apply.
	StatusDefaults Status = "defaults"
	// StatusIncomplete: a required question is neither answered nor kept.
	StatusIncomplete Status = "incomplete"
	// StatusConfigured: at least one question answered or kept, and no required one missing.
	StatusConfigured Status = "configured"
)

// Page is the Stage 6 page of one feature. Every list holds answer ids in declared question order; Answered, Kept,
// Underived and Inherited are disjoint, and a kept question is not answered because the loaded value renders over an answer.
type Page struct {
	Feature   string   `json:"feature"`
	Questions []string `json:"questions"`
	Answered  []string `json:"answered"`
	// Kept are the questions a pinned leaf of the loaded file renders; they count as answered.
	Kept []string `json:"kept"`
	// Underived are the questions a loaded marker lists but no leaf derived; they count as unanswered.
	Underived []string `json:"underived"`
	// Inherited are the unanswered inherited questions whose source resolves; they satisfy Required but do not
	// configure the page (ADR 0045).
	Inherited []string `json:"inherited"`
	// Overridden are the answered inherited questions, a subset of Answered.
	Overridden []string `json:"overridden"`
	// Missing are the required questions neither answered, kept nor inherited, and a services table with a seed
	// that has no credential (ADR 0046).
	Missing []string `json:"missing"`
	Status  Status   `json:"status"`
	// Services are the effective rows of the services table the page declares, as the render handled them.
	Services []ServiceRow `json:"services,omitempty"`
}

// Row states of the services table on a page (ADR 0046, Decision 4).
const (
	// RowKept: the loaded file holds a hand-written version of the row's route or registration, written verbatim.
	RowKept = "kept"
	// RowGatedOff: a feature the row needs is off; ServiceRow.Off names them.
	RowGatedOff = "gatedOff"
)

// ServiceRow is one effective row of the services table. State is render.ServiceSeeded, ServiceEdited or ServiceOwn,
// RowKept or RowGatedOff. Incomplete marks a seed the data space defines no credential type for; it renders nothing.
type ServiceRow struct {
	ID         string   `json:"id"`
	Feature    string   `json:"feature"`
	State      string   `json:"state"`
	Off        []string `json:"off,omitempty"`
	Incomplete bool     `json:"incomplete,omitempty"`
}

// Loaded is what a loaded values file tells the pages; the zero value when nothing is loaded.
type Loaded struct {
	// Pinned are the chart paths, in roundtrip.ParsePath syntax, the loaded file keeps: the render leaves with
	// Provenance.Pinned and the unknown or skipped leaves nothing renders.
	Pinned []string
	// Underived is the union of the load report markers' Underived answer ids.
	Underived []string
	// Services is what the render did with each row of the services table (render.Tree.Services), loaded file or not.
	Services []render.ServiceResult
}

// Pages returns the pages of p's target chart in dependency order, catalogue order breaking ties. With a role in
// catalogue cat a page is an on feature (profile.Profile.FeatureOn); without one, where nothing is gated, it is also
// a feature not excluded by a mode whose question is answered or kept. Questions come from p's model bundle b.
func Pages(cat, b model.Bundle, p profile.Profile, loaded Loaded) ([]Page, error) {
	answers, err := render.Answers(b, p)
	if err != nil {
		return nil, err
	}
	pinned, err := parsePaths(loaded.Pinned)
	if err != nil {
		return nil, fmt.Errorf("configuration: pinned %w", err)
	}
	features, gated := cat.Features, p.Role != "" && cat.Chart != ""
	if cat.Chart == "" {
		features = b.Features
	}
	on := p.FeatureOn(cat, b)
	excluded := p.Exclusion(b).Features
	pages := map[string]Page{}
	var ids []string
	for _, f := range features {
		if f.Chart != p.Target.Chart {
			continue
		}
		pg, err := page(b, f.ID, p.Answers, answers, pinned, loaded.Underived)
		if err != nil {
			return nil, err
		}
		pg, err = withServices(b, p, pg, loaded.Services)
		if err != nil {
			return nil, err
		}
		_, out := excluded[f.ID]
		if on(f.ID) || !gated && !out && len(pg.Answered)+len(pg.Kept) > 0 {
			pages[f.ID] = pg
			ids = append(ids, f.ID)
		}
	}
	out := make([]Page, 0, len(ids))
	for _, id := range resolve.NewGraph(features).Order(ids) {
		out = append(out, pages[id])
	}
	return out, nil
}

// NeedConfiguration counts the pages that have questions and are not configured: the Stage 5 counter.
func NeedConfiguration(pages []Page) int {
	n := 0
	for _, pg := range pages {
		if len(pg.Questions) > 0 && pg.Status != StatusConfigured {
			n++
		}
	}
	return n
}

// page classifies the questions b declares on feature against the given and resolved answers and the loaded file.
func page(b model.Bundle, feature string, given, answers map[string]any, pinned []roundtrip.Path, underived []string) (Page, error) {
	pg := Page{Feature: feature}
	i := slices.IndexFunc(b.Features, func(f model.Feature) bool { return f.ID == feature })
	if i >= 0 {
		for _, q := range b.Features[i].Questions {
			id := model.QuestionID(feature, q.ID)
			kept, err := keptBy(q.Renders, pinned)
			if err != nil {
				return Page{}, fmt.Errorf("configuration: %s: %w", id, err)
			}
			_, answered := answers[id]
			inherited := false
			// An inherited question resolves from its source; only a given answer overrides it.
			if q.InheritsFrom != "" {
				_, isGiven := given[id]
				inherited, answered = answered && !isGiven, isGiven
			}
			pg.Questions = append(pg.Questions, id)
			switch {
			case kept:
				pg.Kept = append(pg.Kept, id)
			case answered:
				pg.Answered = append(pg.Answered, id)
				if q.InheritsFrom != "" {
					pg.Overridden = append(pg.Overridden, id)
				}
			case inherited:
				pg.Inherited = append(pg.Inherited, id)
			case slices.Contains(underived, id):
				pg.Underived = append(pg.Underived, id)
			}
			if q.Required && !kept && !answered && !inherited {
				pg.Missing = append(pg.Missing, id)
			}
		}
	}
	pg.Status = status(pg)
	return pg, nil
}

// withServices classifies pg's serviceTable question, if it has one: answered while a stored row exists, kept while
// a row is kept, missing while a seed has no credential, with the effective rows the render handled as pg.Services.
func withServices(b model.Bundle, p profile.Profile, pg Page, results []render.ServiceResult) (Page, error) {
	c, ok := b.Services()
	if !ok || !slices.Contains(pg.Questions, c.Answer) {
		return pg, nil
	}
	services, err := render.EffectiveServices(b, p)
	if err != nil {
		return Page{}, fmt.Errorf("configuration: %w", err)
	}
	kept, incomplete := false, false
	for _, s := range services {
		i := slices.IndexFunc(results, func(r render.ServiceResult) bool { return r.ID == s.Row.ID })
		if i < 0 {
			continue
		}
		row := ServiceRow{ID: s.Row.ID, Feature: s.Row.Feature, State: s.Kind}
		switch res := results[i]; res.Status {
		case render.ServiceGatedOff:
			row.State, row.Off = RowGatedOff, res.Off
		case render.ServiceKept:
			row.State, kept = RowKept, true
		case render.ServiceIncomplete:
			row.Incomplete, incomplete = true, true
		}
		pg.Services = append(pg.Services, row)
	}
	// A removed seed is a stored row too, though it is not effective.
	rows, _ := p.Answers[c.Answer].([]any)
	stored := len(rows) > 0
	pg.Answered = slices.DeleteFunc(pg.Answered, func(id string) bool { return id == c.Answer })
	pg.Kept = slices.DeleteFunc(pg.Kept, func(id string) bool { return id == c.Answer })
	switch {
	case kept:
		pg.Kept = inOrder(pg.Questions, append(pg.Kept, c.Answer))
	case stored:
		pg.Answered = inOrder(pg.Questions, append(pg.Answered, c.Answer))
	}
	if incomplete && !slices.Contains(pg.Missing, c.Answer) {
		pg.Missing = inOrder(pg.Questions, append(pg.Missing, c.Answer))
	}
	pg.Status = status(pg)
	return pg, nil
}

// inOrder returns ids in the order of questions.
func inOrder(questions, ids []string) []string {
	return slices.DeleteFunc(slices.Clone(questions), func(q string) bool { return !slices.Contains(ids, q) })
}

// status ranks a missing required question above everything else, so an untouched page with one is incomplete.
func status(pg Page) Status {
	switch {
	case len(pg.Missing) > 0:
		return StatusIncomplete
	case len(pg.Answered)+len(pg.Kept) == 0:
		return StatusDefaults
	}
	return StatusConfigured
}

// keptBy reports whether one of renders, or a path under it, is pinned.
func keptBy(renders []string, pinned []roundtrip.Path) (bool, error) {
	paths, err := parsePaths(renders)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(pinned, func(pin roundtrip.Path) bool {
		return slices.ContainsFunc(paths, func(r roundtrip.Path) bool {
			return len(pin) >= len(r) && slices.Equal(pin[:len(r)], r)
		})
	}), nil
}

func parsePaths(ss []string) ([]roundtrip.Path, error) {
	out := make([]roundtrip.Path, len(ss))
	for i, s := range ss {
		p, err := roundtrip.ParsePath(s)
		if err != nil {
			return nil, fmt.Errorf("path %q: %w", s, err)
		}
		out[i] = p
	}
	return out, nil
}
