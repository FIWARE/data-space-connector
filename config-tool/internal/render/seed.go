package render

import (
	"maps"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// DerivedAnswers lists the ids of r's answers with a derived default (a host, an inheritsFrom question) that p does
// not answer and whose loaded value equals that default, so seeding them would pin nothing (ADR 0033, 0045). The
// default is derived over p with r's answers seeded as load.SeedAnswers merges them, given answers winning; an
// unresolved source is never equal, so its answer is seeded as a pin.
func DerivedAnswers(b model.Bundle, p profile.Profile, r load.Report) ([]string, error) {
	seeded := load.SeedAnswers(r, p.Answers)
	ids := []string{}
	for _, a := range r.Answers {
		f, ok := b.Foundation(a.ID)
		if !ok || !f.HasDefault() || len(f.DefaultRefs()) == 0 {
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
