package server

import (
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// infrastructureResponse lists a bundle's Stage 4 dependencies in bundle order; every string is bundle data.
type infrastructureResponse struct {
	Dependencies []dependencyBody `json:"dependencies"`
}

type dependencyBody struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Help        string `json:"help"`
	Doc         string `json:"doc"`
	ClusterWide bool   `json:"clusterWide"`
	// Features hide the dependency on Stage 4 while any is off; display only.
	Features []string `json:"features"`
	// DetectAnswers are the questions a cluster scan fills; resetting a detected choice removes them (ADR 0028).
	DetectAnswers []string `json:"detectAnswers"`
	// SwitchNote is what else leaves with the operator when a bundled is switched to cluster; empty for nothing.
	SwitchNote string     `json:"switchNote"`
	Modes      []modeBody `json:"modes"`
}

type modeBody struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	Note          string `json:"note"`
	Warning       string `json:"warning"`
	Doc           string `json:"doc"`
	Development   bool   `json:"development"`
	ProductionDoc string `json:"productionDoc"`
	// Keys are the chart keys the mode may write, per-ingress ones included.
	Keys []render.TargetRef `json:"keys"`
	// Elements are the keyed list elements among Keys, so a withheld element is shown on its own mode's card only.
	Elements  []render.ElementRef `json:"elements"`
	Questions []questionBody      `json:"questions"`
	// Excludes are the features the chosen mode forces off, already closed over requires (ADR 0030).
	Excludes []string `json:"excludes"`
	// Omits are the Stage 3 foundations the chosen mode drops.
	Omits []string `json:"omits"`
}

// questionBody is one question of a mode; a per-ingress or perComponent question appears once per row, its id expanded.
type questionBody struct {
	// ID is local to the dependency; the answer sits in profile.infrastructure.<dependency>.answers.<id>.
	ID    string               `json:"id"`
	Type  model.FoundationType `json:"type"`
	Label string               `json:"label"`
	Help  string               `json:"help"`
	Doc   string               `json:"doc"`
	// Options are the values a choice offers; empty for every other type.
	Options []model.Option `json:"options"`
	// Defaults are tried in order: the first whose when holds and whose references resolve derives the answer.
	Defaults []defaultBody `json:"defaults"`
	// Features hide the question while any is off; they include its dependency's and its row's. Display only.
	Features []string `json:"features"`
	// When names another question of the same mode that must equal a value; null when always asked.
	When     *questionWhenBody `json:"when"`
	ReadOnly bool              `json:"readOnly"`
	// Ingress is the row a per-ingress question was expanded for; null for a plain question.
	Ingress *ingressBody `json:"ingress"`
	// Component is the row a perComponent question was expanded for; null otherwise.
	Component *componentBody `json:"component"`
	// Requirement is the Secret the answer names; null when no requirement names this question.
	Requirement *requirementBody `json:"requirement"`
}

// requirementBody is what the Secret a question names must hold; Purpose is bundle data.
type requirementBody struct {
	Keys    []requirementKeyBody `json:"keys"`
	Purpose string               `json:"purpose"`
}

// requirementKeyBody is one data key: Source is the literal key or its template source.
type requirementKeyBody struct {
	Source string `json:"source"`
	// Answer is the answer id a key of the form {{ .id }} reads; empty for a literal.
	Answer string `json:"answer"`
}

// defaultBody is one entry of a question's defaults, a template in Stage 3's syntax or a constant.
type defaultBody struct {
	Value string `json:"value"`
	// When names the answer, by its infra id, that must equal a value; null when the entry always applies.
	When *model.Condition `json:"when"`
}

type componentBody struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Note     string   `json:"note"`
	Features []string `json:"features"`
}

type questionWhenBody struct {
	Question string `json:"question"`
	Equals   string `json:"equals"`
}

type ingressBody struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Owner string `json:"owner"`
}

// handleInfrastructure lists the dependencies of chart@version with their modes and questions; an empty version
// means the latest.
func (s *Server) handleInfrastructure(w http.ResponseWriter, r *http.Request) {
	b, ok := s.queriedBundle(w, r)
	if !ok {
		return
	}
	deps := b.Dependencies()
	body := infrastructureResponse{Dependencies: make([]dependencyBody, 0, len(deps))}
	for _, d := range deps {
		dep := dependencyBody{
			ID: d.ID, Title: d.Title, Help: d.Help, Doc: d.Doc, ClusterWide: d.ClusterWide,
			SwitchNote: d.SwitchNote, Features: orEmpty(d.Features), DetectAnswers: []string{}, Modes: make([]modeBody, 0, len(d.Modes)),
		}
		if d.Detect != nil && len(d.Detect.Answers) > 0 {
			dep.DetectAnswers = slices.Sorted(maps.Keys(d.Detect.Answers))
		}
		for _, m := range d.Modes {
			dep.Modes = append(dep.Modes, newModeBody(b, d, m))
		}
		body.Dependencies = append(body.Dependencies, dep)
	}
	writeJSON(w, body)
}

// newModeBody describes mode m of dependency d; the bundle compiled, so every question's foundation exists.
func newModeBody(b model.Bundle, d model.Dependency, m model.Mode) modeBody {
	body := modeBody{
		ID: m.ID, Label: m.Label, Note: m.Note, Warning: m.Warning, Doc: m.Doc,
		Development: m.Development, ProductionDoc: m.ProductionDoc,
		Keys: render.ModeTargets(b, d.ID, m.ID), Elements: render.ModeElements(b, d.ID, m.ID), Questions: []questionBody{},
		Excludes: orEmpty(m.Excluded), Omits: orEmpty(m.Omits),
	}
	// question describes q under its local id; defaults and features come from the compiled foundation, which knows
	// a replaced target's default and a row's gated defaults.
	question := func(id string, q model.Question) questionBody {
		c, _ := b.Foundation(model.InfraQuestionID(d.ID, id))
		qb := questionBody{
			ID: id, Type: q.Type, Label: q.Label, Help: q.Help, Doc: q.Doc,
			Options: append([]model.Option{}, q.Options...), Defaults: defaultBodies(c),
			Features: orEmpty(c.Features), ReadOnly: q.ReadOnly,
		}
		if q.When != nil {
			qb.When = &questionWhenBody{Question: q.When.Question, Equals: q.When.Equals}
		}
		qb.Requirement = namedRequirement(m.Requirements, model.InfraQuestionID(d.ID, q.ID))
		return qb
	}
	for _, q := range m.Questions {
		body.Questions = append(body.Questions, question(q.ID, q))
	}
	if q := m.PerIngressQuestion; q != nil {
		for _, row := range b.Ingresses {
			qb := question(model.IngressQuestionID(q.ID, row.ID), model.Question{ID: q.ID, Type: q.Type, Label: q.Label, Help: q.Help, Doc: q.Doc})
			qb.Ingress = &ingressBody{ID: row.ID, Label: row.Label, Owner: row.Owner}
			if r := q.Requirement; r != nil {
				qb.Requirement = newRequirementBody(requirementKeys(*r), r.Purpose)
			}
			body.Questions = append(body.Questions, qb)
		}
	}
	for _, row := range d.Components {
		for _, q := range m.PerComponent {
			if !slices.Contains(row.Questions, q.ID) {
				continue
			}
			qb := question(model.IngressQuestionID(q.ID, row.ID), q)
			qb.Component = &componentBody{ID: row.ID, Label: row.Label, Note: row.Note, Features: orEmpty(row.Features)}
			if q.Requirement != nil {
				qb.Requirement = newRequirementBody(row.SecretKeys, row.Purpose)
			}
			body.Questions = append(body.Questions, qb)
		}
	}
	return body
}

// namedRequirement describes the first of a mode's requirements whose name is exactly the answer id; nil when none is.
func namedRequirement(rs []model.Requirement, id string) *requirementBody {
	for _, r := range rs {
		if ref, ok := model.SingleRef(r.Name); ok && ref == id {
			return newRequirementBody(requirementKeys(r), r.Purpose)
		}
	}
	return nil
}

// requirementKeys lists r's data keys, Key or Keys, in declaration order.
func requirementKeys(r model.Requirement) []string {
	if r.Key != "" {
		return []string{r.Key}
	}
	return r.Keys
}

func newRequirementBody(keys []string, purpose string) *requirementBody {
	body := &requirementBody{Keys: make([]requirementKeyBody, 0, len(keys)), Purpose: strings.TrimSpace(purpose)}
	for _, k := range keys {
		ref, _ := model.SingleRef(k)
		body.Keys = append(body.Keys, requirementKeyBody{Source: k, Answer: ref})
	}
	return body
}

// defaultBodies lists c's defaults in the order they are tried; never nil.
func defaultBodies(c model.CompiledFoundation) []defaultBody {
	out := []defaultBody{}
	for _, d := range c.Defaults() {
		out = append(out, defaultBody{Value: d.Source(), When: d.When})
	}
	return out
}

// orEmpty is ids, or an empty list for nil, so the JSON never holds null.
func orEmpty(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}
