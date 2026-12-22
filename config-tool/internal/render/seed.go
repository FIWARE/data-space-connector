package render

import (
	"maps"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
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

// Opened is a profile's answers as an open seeds them from its source (ADR 0051 § 8).
type Opened struct {
	Answers map[string]any
	// HeldAnswers are the seedable ids p lacks, with no active default, whose leaves all sit in recorded runs and at
	// least one in an unverified run: the file keeps them until the user removes them. Sorted.
	HeldAnswers []string
}

// OpenAnswers seeds p's answers from res, the load of p's source (nil without one), as an open does: SeedAnswers
// minus DerivedAnswers, skipping every answer whose leaves all lie in runs p.Source.Generated records, as the profile
// is authoritative for them. p is not mutated.
func OpenAnswers(b model.Bundle, p profile.Profile, res *load.Result) Opened {
	if res == nil {
		return Opened{Answers: maps.Clone(p.Answers)}
	}
	var records []profile.GeneratedRun
	if p.Source != nil {
		records = p.Source.Generated
	}
	runs := RecordedRuns(res, records)
	r := res.Report
	r.Answers = nil
	var recorded []load.Answer
	for _, a := range res.Report.Answers {
		if inRuns(runs, a.Paths, false) {
			recorded = append(recorded, a)
			continue
		}
		r.Answers = append(r.Answers, a)
	}
	// An unresolvable profile seeds its derived answers as pins; the render reports why.
	derived, _ := DerivedAnswers(b, p, r)
	answers := load.SeedAnswers(r, p.Answers)
	for _, id := range derived {
		delete(answers, id)
	}
	out := Opened{Answers: answers}
	q := p
	q.Answers = answers
	// An unresolvable profile has no active default, so its recorded answers count as held.
	defaults, _ := resolve(b, q)
	for _, a := range recorded {
		if _, given := answers[a.ID]; given || !a.Seedable() || !inRuns(runs, a.Paths, true) {
			continue
		}
		if _, ok := defaults.answers[a.ID]; ok {
			continue
		}
		out.HeldAnswers = append(out.HeldAnswers, a.ID)
	}
	slices.Sort(out.HeldAnswers)
	return out
}

// inRuns reports, for paths that are file paths, whether every path lies in one of runs (and one in an unverified
// run, when unverified is set); false for no paths or a path that does not parse.
func inRuns(runs []RecordedRun, paths []string, unverified bool) bool {
	if len(paths) == 0 || len(runs) == 0 {
		return false
	}
	seen := false
	for _, s := range paths {
		p, err := roundtrip.ParsePath(s)
		if err != nil {
			return false
		}
		i := slices.IndexFunc(runs, func(r RecordedRun) bool { return r.InRun(p) })
		if i < 0 {
			return false
		}
		seen = seen || !runs[i].Verified
	}
	return !unverified || seen
}
