package model

import (
	"slices"
	"strings"
	"testing"
)

// switchSuffix ends the path of a subchart's on/off switch.
const switchSuffix = ".enabled"

// externalDeps are the dependencies US-4.5 adds.
var externalDeps = []string{"vault", "otlp", "keycloak"}

// TestDependencySwitchOwnership pins ADR 0030's ownership rule: a dependency never writes the switch of a top-level
// key a catalogue feature owns, except an external switch to false whose mode excludes that feature or whose
// dependency is gated on it, a state in which the feature cannot switch the subchart on.
func TestDependencySwitchOwnership(t *testing.T) {
	b := latestRolesBundle(t)
	owners := map[string][]string{}
	for _, f := range b.Features {
		for _, k := range f.Keys {
			owners[k] = append(owners[k], f.ID)
		}
	}
	for _, id := range externalDeps {
		dep, ok := b.Dependency(id)
		if !ok {
			t.Fatalf("no dependency %s", id)
		}
		for _, m := range dep.Modes {
			var targets []Target
			for _, mt := range m.Targets {
				targets = append(targets, mt.Target)
			}
			for _, q := range slices.Concat(m.Questions, m.PerComponent) {
				targets = append(targets, q.Targets...)
			}
			for _, tg := range targets {
				top, ok := strings.CutSuffix(tg.Path, switchSuffix)
				if !ok || strings.Contains(top, ".") {
					continue
				}
				for _, f := range owners[top] {
					allowed := m.ID == ModeExternal && tg.Fn == FnConst && slices.Equal(tg.Args, []any{false}) &&
						(slices.Contains(m.Excludes, f) || slices.Contains(dep.Features, f))
					if !allowed {
						t.Errorf("%s/%s writes %s = %v, the switch of %s's key %s", id, m.ID, tg.Path, tg.Args, f, top)
					}
				}
			}
		}
	}
}
