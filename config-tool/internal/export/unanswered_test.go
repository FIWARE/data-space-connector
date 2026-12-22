package export

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// Tests that an unanswered question writes nothing (ADR 0051 § 7): every leaf comes from a given answer, an active
// derived default, a const target or a feature renders switch.

func TestGenerateUnanswered(t *testing.T) {
	answers := map[string]any{"domain.base": "example.org", "org.displayName": "Example"}
	tests := []struct {
		name    string
		p       func(t *testing.T, e env) profile.Profile
		derived []string // answers that must be derived (not given) and write a leaf
		given   []string // answers that must be given and write a leaf
		// features are enabled and render their switch; none means no feature leaf at all.
		features []string
	}{
		{name: "target only", p: func(t *testing.T, e env) profile.Profile { return e.targetProfile() },
			derived: []string{"resources.profile"}},
		{name: "target and provider role", p: func(t *testing.T, e env) profile.Profile {
			return e.withRole(t, e.targetProfile(), model.RoleProvider)
		}, derived: []string{"resources.profile"}, features: []string{"identity.did", "data.scorpio", "access.verification"}},
		{name: "provider role and a few answers", p: func(t *testing.T, e env) profile.Profile {
			p := e.withRole(t, e.targetProfile(), model.RoleProvider)
			p.Answers = maps.Clone(answers)
			return p
		}, derived: []string{"resources.profile", "host.keycloak"}, given: []string{"org.displayName"},
			features: []string{"identity.did", "data.scorpio", "access.verification"}},
	}
	e := providerEnv(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := tt.p(t, e)
			in := e.input(t, p, nil)
			resolved, err := render.Answers(e.b, p)
			if err != nil {
				t.Fatal(err)
			}
			given := p.InfraAnswers()
			maps.Copy(given, p.Answers)
			on := p.FeatureOn(in.Catalogue, e.b)
			written := map[string]bool{}
			for _, l := range in.Tree.Leaves {
				pv := l.Provenance
				// An off feature may write its whenDisabled: render switch, so any feature leaf is allowed here.
				if pv.Fn == render.FnFeature {
					written[strings.TrimPrefix(pv.Foundation, render.FeaturePrefix)] = true
					continue
				}
				if _, ok := resolved[pv.Foundation]; !ok {
					t.Errorf("%s: written by %s, which is neither given nor derived", l.Path, pv.Foundation)
				}
				for _, id := range pv.Answers {
					if _, ok := resolved[id]; !ok && !strings.HasPrefix(id, profile.TargetFieldPrefix) {
						t.Errorf("%s: reads %s, which is neither given nor derived", l.Path, id)
					}
					written[id] = true
				}
				written[pv.Foundation] = true
			}
			for _, id := range tt.derived {
				if _, ok := given[id]; ok || resolved[id] == nil || !written[id] {
					t.Errorf("%s: want a derived answer that writes a leaf (given %v, resolved %v, written %v)",
						id, ok, resolved[id], written[id])
				}
			}
			for _, id := range tt.given {
				if _, ok := given[id]; !ok || !written[id] {
					t.Errorf("%s: want a given answer that writes a leaf", id)
				}
			}
			for _, id := range tt.features {
				if !on(id) || !written[id] {
					t.Errorf("feature %s: want enabled and rendering its switch (on %v)", id, on(id))
				}
			}
			if len(tt.features) == 0 && slices.ContainsFunc(in.Tree.Leaves, func(l render.Leaf) bool {
				return l.Provenance.Fn == render.FnFeature
			}) {
				t.Error("a feature switch is written without a role")
			}
		})
	}
}
