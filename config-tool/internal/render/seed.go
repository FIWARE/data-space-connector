package render

import (
	"maps"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// InheritedAnswers lists the ids of r's answers to inheritsFrom questions that p does not answer and whose loaded
// value equals the value they inherit, so seeding them would pin nothing (ADR 0035). The inherited value is derived
// over p with r's answers seeded as load.SeedAnswers merges them, given answers winning; an unresolved source is
// never equal, so its answer is seeded as a pin.
func InheritedAnswers(b model.Bundle, p profile.Profile, r load.Report) ([]string, error) {
	seeded := load.SeedAnswers(r, p.Answers)
	ids := []string{}
	for _, a := range r.Answers {
		f, ok := b.Foundation(a.ID)
		if !ok || f.InheritsFrom() == "" {
			continue
		}
		if _, given := p.Answers[a.ID]; given {
			continue
		}
		v, ok := a.Value.(string)
		if !ok {
			continue
		}
		q := p
		q.Answers = maps.Clone(seeded)
		delete(q.Answers, a.ID)
		res, err := resolve(b, q)
		if err != nil {
			return nil, err
		}
		if d, ok := res.answers[a.ID].(string); ok && d == v {
			ids = append(ids, a.ID)
		}
	}
	return ids, nil
}
