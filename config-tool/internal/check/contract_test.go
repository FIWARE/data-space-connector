package check

import (
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// evaluate is Evaluate for the tests of this package, which also holds every finding to ADR 0050: its field matches
// its rule's field (exact or pattern), names one field, and the finding carries a consequence.
func evaluate(t *testing.T, b model.Bundle, p profile.Profile, opts render.Options, env ownership.Env) ([]Finding, error) {
	t.Helper()
	findings, err := Evaluate(b, p, opts, env)
	if err != nil {
		return findings, err
	}
	AssertContract(t, b, findings)
	return findings, nil
}

// AssertContract fails t for a finding whose field its rule's field does not cover, that holds a pattern, or that has
// no consequence.
func AssertContract(t *testing.T, b model.Bundle, findings []Finding) {
	t.Helper()
	rules := map[string]model.CheckRule{}
	for _, r := range b.CheckRules() {
		rules[r.ID] = r
	}
	for _, f := range findings {
		r, ok := rules[f.Rule]
		if !ok {
			t.Errorf("finding %+v: no rule %q in the bundle", f, f.Rule)
			continue
		}
		if !model.FieldMatches(r.Field, f.Field) || strings.Contains(f.Field, model.FieldWildcard) {
			t.Errorf("rule %s: finding field %q, want one field that %q covers", r.ID, f.Field, r.Field)
		}
		if f.Consequence == "" {
			t.Errorf("rule %s: finding has no consequence", r.ID)
		}
	}
}
