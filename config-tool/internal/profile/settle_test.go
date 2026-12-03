package profile

import (
	"maps"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/resolve"
)

// effective is the on state of every catalogue feature of p's role.
func effective(t *testing.T, shipped []model.Bundle, p Profile) map[string]bool {
	t.Helper()
	cat, r, err := p.roleCatalogue(shipped)
	if err != nil {
		t.Fatal(err)
	}
	return onStates(cat, r, p.Features, p.excludedFeatures(shipped))
}

// reapply applies p's own role again with loaded.
func reapply(t *testing.T, shipped []model.Bundle, p Profile, loaded map[string]bool) (Profile, resolve.Resolution) {
	t.Helper()
	out, _, res, err := p.ApplyPreset(shipped, p.Role, loaded)
	if err != nil {
		t.Fatal(err)
	}
	return out, res
}

// fixedEntries are the user and loaded entries of p, which no settle may move.
func fixedEntries(p Profile) map[string]FeatureState {
	out := map[string]FeatureState{}
	for id, f := range p.Features {
		if f.Source == SourceUser || f.Source == SourceLoaded {
			out[id] = f
		}
	}
	return out
}

func TestApplyPresetSettles(t *testing.T) {
	shipped := shippedBundles(t)
	userSets := []map[string]bool{
		{},
		{featManagement: true},
		{featTMForum: false, featManagement: true},
		{featPolicies: false, featExternal: true},
		{featIssuer: false, featWallets: true},
		{featMarketLocal: true, featConsent: true},
		{featRegistry: true},
	}
	loadedSets := []map[string]bool{nil, {featTMForum: false}, {featPolicies: false, featMarketLocal: true}}
	for _, role := range model.KnownRoles {
		base, _, _, err := dscProfile().ApplyPreset(shipped, role, nil)
		if err != nil {
			t.Fatal(err)
		}
		cat, _, err := base.roleCatalogue(shipped)
		if err != nil {
			t.Fatal(err)
		}
		inScope := map[string]bool{}
		choices, err := base.FeatureChoices(shipped)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range choices {
			inScope[c.ID] = true
		}
		for _, loaded := range loadedSets {
			if loaded != nil && base.Model.Chart != dscChart {
				continue
			}
			for _, users := range userSets {
				// Entries are set by hand like an edited profile, so they may contradict each other.
				p := base
				p.Features = maps.Clone(base.Features)
				for id, on := range users {
					if inScope[id] {
						p.Features[id] = userState(on)
					}
				}
				first, _ := reapply(t, shipped, p, loaded)
				for id, f := range fixedEntries(p) {
					if first.Features[id] != f {
						t.Errorf("%s %v %v: %s = %+v, want %+v", role, loaded, users, id, first.Features[id], f)
					}
				}
				second, res := reapply(t, shipped, first, loaded)
				if !maps.Equal(second.Features, first.Features) {
					t.Errorf("%s %v %v: a second re-apply moved %v to %v", role, loaded, users, first.Features, second.Features)
				}
				state := effective(t, shipped, second)
				unresolved := func(a, b string, rel resolve.Relation) bool {
					return slices.Contains(res.Unresolved, resolve.Unresolved{Feature: a, Other: b, Relation: rel}) ||
						slices.Contains(res.Unresolved, resolve.Unresolved{Feature: b, Other: a, Relation: rel})
				}
				for _, f := range cat.Features {
					if !state[f.ID] {
						continue
					}
					for _, req := range f.Requires {
						if !state[req] && !unresolved(f.ID, req, resolve.Requires) {
							t.Errorf("%s %v %v: %s is on without %s", role, loaded, users, f.ID, req)
						}
					}
					for _, c := range f.Conflicts {
						if state[c] && !unresolved(f.ID, c, resolve.Conflicts) {
							t.Errorf("%s %v %v: %s and %s are both on", role, loaded, users, f.ID, c)
						}
					}
				}
			}
		}
	}
}

// TestToggleThenApplyPresetKeepsOverride: a confirmed toggle that moved a file-set toggle survives every re-apply.
func TestToggleThenApplyPresetKeepsOverride(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		name     string
		role     string
		loaded   map[string]bool
		id       string
		on       bool
		override string
		switchTo string
	}{
		{name: "pulled in over a loaded off", role: model.RoleProvider, loaded: map[string]bool{featTMForum: false},
			id: featManagement, on: true, override: featTMForum, switchTo: model.RoleConsumerProvider},
		{name: "pushed out over a loaded on", role: model.RoleProvider, loaded: map[string]bool{featTMForum: true, featMarketLocal: true},
			id: featTMForum, override: featMarketLocal, switchTo: model.RoleConsumerProvider},
		// The loaded off of a not-offered feature is never recorded; only the loaded map tells.
		{name: "pulled in over an unrecorded loaded off", role: model.RoleConsumer, loaded: map[string]bool{featPolicies: false},
			id: featExternal, on: true, override: featPolicies, switchTo: model.RoleConsumerProvider},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			toggled, _, err := preset(t, shipped, tc.role, tc.loaded, nil).ToggleFeature(shipped, tc.id, tc.on, true, tc.loaded)
			if err != nil {
				t.Fatal(err)
			}
			want := toggled.Features[tc.override]
			if want.Source != SourceDependency || want.Enabled == tc.loaded[tc.override] {
				t.Fatalf("%s after the toggle = %+v, want a dependency override of the file", tc.override, want)
			}
			wantState := effective(t, shipped, toggled)
			p := toggled
			for i := range 2 {
				var res resolve.Resolution
				p, res = reapply(t, shipped, p, tc.loaded)
				if got := effective(t, shipped, p); !maps.Equal(got, wantState) {
					t.Errorf("re-apply %d: state = %v, want %v", i+1, got, wantState)
				}
				if len(res.Unresolved) != 0 {
					t.Errorf("re-apply %d: unresolved = %v, want none", i+1, res.Unresolved)
				}
			}
			switched, _, _, err := p.ApplyPreset(shipped, tc.switchTo, tc.loaded)
			if err != nil {
				t.Fatal(err)
			}
			if got := switched.Features[tc.override]; got != want {
				t.Errorf("after switching to %s: %s = %+v, want %+v", tc.switchTo, tc.override, got, want)
			}
		})
	}
}

// TestApplyPresetLeavesFileContradictions: settling never moves a user or loaded entry, so a contradiction among
// them stays recorded and is reported.
func TestApplyPresetLeavesFileContradictions(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		name           string
		role           string
		loaded         map[string]bool
		users          map[string]bool
		want           map[string]FeatureState
		wantUnrecorded string
		wantUnresolved resolve.Unresolved
	}{
		// The real loader cannot produce this pair: neither feature has a kind: toggle recognize rule.
		{name: "loaded external data without loaded policies", role: model.RoleConsumer,
			loaded:         map[string]bool{featExternal: true, featPolicies: false},
			want:           map[string]FeatureState{featExternal: {Enabled: true, Source: SourceLoaded}},
			wantUnrecorded: featPolicies,
			wantUnresolved: resolve.Unresolved{Feature: featExternal, Other: featPolicies, Relation: resolve.Requires}},
		{name: "user contract management over a loaded TM Forum off", role: model.RoleProvider,
			loaded: map[string]bool{featTMForum: false}, users: map[string]bool{featManagement: true},
			want:           map[string]FeatureState{featTMForum: {Enabled: false, Source: SourceLoaded}, featManagement: userState(true)},
			wantUnresolved: resolve.Unresolved{Feature: featManagement, Other: featTMForum, Relation: resolve.Requires}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := preset(t, shipped, tc.role, nil, nil)
			for id, on := range tc.users {
				p.Features[id] = userState(on)
			}
			for i := range 2 {
				var res resolve.Resolution
				p, res = reapply(t, shipped, p, tc.loaded)
				for id, w := range tc.want {
					if got := p.Features[id]; got != w {
						t.Errorf("re-apply %d: %s = %+v, want %+v", i+1, id, got, w)
					}
				}
				if f, ok := p.Features[tc.wantUnrecorded]; tc.wantUnrecorded != "" && ok {
					t.Errorf("re-apply %d: %s = %+v, want no entry", i+1, tc.wantUnrecorded, f)
				}
				if !slices.Contains(res.Unresolved, tc.wantUnresolved) {
					t.Errorf("re-apply %d: unresolved = %v, want %+v", i+1, res.Unresolved, tc.wantUnresolved)
				}
			}
		})
	}
}
