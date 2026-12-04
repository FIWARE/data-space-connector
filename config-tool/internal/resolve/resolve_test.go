package resolve

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	shippedChart   = "data-space-connector"
	shippedVersion = "10.16.0"
	// determinismRuns repeats a resolution often enough that Go's random map order would show.
	determinismRuns = 50
)

// graphOf returns the graph of chart's bundle (10.16.0 for the shipped chart), failing on a load error.
func graphOf(t *testing.T, bs []model.Bundle, err error, chart string) *Graph {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bs {
		if b.Chart == chart && (chart != shippedChart || b.Version == shippedVersion) {
			return NewGraph(b.Features)
		}
	}
	t.Fatalf("no bundle of %s", chart)
	return nil
}

func fixtureGraph(t *testing.T) *Graph {
	t.Helper()
	bs, err := model.Versions(os.DirFS("testdata"))
	return graphOf(t, bs, err, "resolve-fixture")
}

func shippedGraph(t *testing.T) *Graph {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	return graphOf(t, bs, err, shippedChart)
}

// on returns a state with ids on.
func on(ids ...string) map[string]bool {
	s := map[string]bool{}
	for _, id := range ids {
		s[id] = true
	}
	return s
}

func pull(id, because string) Change {
	return Change{Feature: id, On: true, Because: because, Relation: Requires}
}

func pushed(id, because string) Change {
	return Change{Feature: id, On: false, Because: because, Relation: RequiredBy}
}

func beaten(id, because string) Change {
	return Change{Feature: id, On: false, Because: because, Relation: Conflicts}
}

func TestToggle(t *testing.T) {
	tests := []struct {
		name     string
		shipped  bool
		state    map[string]bool
		excluded map[string]string
		id       string
		on       bool
		want     []Change
	}{
		{"market.local pulls contract.tmforum", true, nil, nil, "market.local", true,
			[]Change{pull("contract.tmforum", "market.local")}},
		{"contract.management pulls both requirements", true, nil, nil, "contract.management", true,
			[]Change{pull("access.policies", "contract.management"), pull("contract.tmforum", "contract.management")}},
		{"identity.wallets pulls identity.issuer", true, nil, nil, "identity.wallets", true,
			[]Change{pull("identity.issuer", "identity.wallets")}},
		{"identity.eidas pulls identity.issuer", true, nil, nil, "identity.eidas", true,
			[]Change{pull("identity.issuer", "identity.eidas")}},
		{"data.external pulls access.policies", true, nil, nil, "data.external", true,
			[]Change{pull("access.policies", "data.external")}},
		{"market.central pulls contract.tmforum", true, nil, nil, "market.central", true,
			[]Change{pull("contract.tmforum", "market.central")}},
		{"consent.provider pulls access.policies", true, nil, nil, "consent.provider", true,
			[]Change{pull("access.policies", "consent.provider")}},
		{"access.policies off pushes out its three requirers", true,
			on("access.policies", "contract.tmforum", "contract.management", "data.external", "consent.provider"), nil, "access.policies", false,
			[]Change{pushed("data.external", "access.policies"), pushed("contract.management", "access.policies"), pushed("consent.provider", "access.policies")}},
		{"contract.tmforum off pushes out management and both markets", true,
			on("access.policies", "contract.tmforum", "contract.management", "market.local", "market.central"), nil, "contract.tmforum", false,
			[]Change{pushed("contract.management", "contract.tmforum"), pushed("market.local", "contract.tmforum"), pushed("market.central", "contract.tmforum")}},
		{"identity.issuer off pushes out wallets and eIDAS", true,
			on("identity.issuer", "identity.wallets", "identity.eidas"), nil, "identity.issuer", false,
			[]Change{pushed("identity.wallets", "identity.issuer"), pushed("identity.eidas", "identity.issuer")}},
		{"chain on is transitive", false, nil, nil, "top", true, []Change{pull("mid", "top"), pull("base", "mid")}},
		{"chain off is transitive", false, on("top", "mid", "base"), nil, "base", false,
			[]Change{pushed("top", "mid"), pushed("mid", "base")}},
		{"cycle on", false, nil, nil, "cyc.a", true, []Change{pull("cyc.b", "cyc.a"), pull("cyc.c", "cyc.b")}},
		{"cycle off", false, on("cyc.a", "cyc.b", "cyc.c"), nil, "cyc.b", false,
			[]Change{pushed("cyc.a", "cyc.b"), pushed("cyc.c", "cyc.a")}},
		{"conflict through a pulled-in requirement takes the loser's dependants", false, on("rival", "fan", "fan2"), nil, "top", true,
			[]Change{pull("mid", "top"), pull("base", "mid"), beaten("rival", "mid"), pushed("fan", "rival"), pushed("fan2", "fan")}},
		{"conflict declared by the toggled feature", false, on("mid", "base"), nil, "rival", true, []Change{beaten("mid", "rival")}},
		{"excluded requirement stays off", false, nil, map[string]string{"base": "excluded"}, "top", true, []Change{pull("mid", "top")}},
		{"on again is idempotent", false, on("top", "mid", "base"), nil, "top", true, nil},
		{"off again is idempotent", false, on("base"), nil, "top", false, nil},
		{"off stops at an intermediate that was already off", false, on("top", "base"), nil, "base", false, nil},
		{"off of an already-off feature leaves its unsatisfied dependants", false, on("top"), nil, "mid", false, nil},
		{"conflict loser's dependants behind an off intermediate stay", false, on("rival", "fan2"), nil, "top", true,
			[]Change{pull("mid", "top"), pull("base", "mid"), beaten("rival", "mid")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := fixtureGraph(t)
			if tc.shipped {
				g = shippedGraph(t)
			}
			before := maps.Clone(tc.state)
			got := g.Toggle(tc.state, tc.excluded, tc.id, tc.on)
			if !reflect.DeepEqual(got.Changes, tc.want) {
				t.Errorf("changes = %+v, want %+v", got.Changes, tc.want)
			}
			if !maps.Equal(tc.state, before) {
				t.Errorf("Toggle modified its input: %v, was %v", tc.state, before)
			}
			if got.State[tc.id] != tc.on {
				t.Errorf("state[%s] = %v, want %v", tc.id, got.State[tc.id], tc.on)
			}
			for _, c := range got.Changes {
				if got.State[c.Feature] != c.On {
					t.Errorf("state[%s] = %v, but change %+v", c.Feature, got.State[c.Feature], c)
				}
			}
		})
	}
}

// TestToggleEveryShippedChain walks every requires edge of the shipped catalogue, so a chain added later is covered too.
func TestToggleEveryShippedChain(t *testing.T) {
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	var features []model.Feature
	for _, b := range bs {
		if b.Chart == shippedChart && b.Version == shippedVersion {
			features = b.Features
		}
	}
	if len(features) == 0 {
		t.Fatalf("no features in %s %s", shippedChart, shippedVersion)
	}
	g := NewGraph(features)
	requires := map[string][]string{}
	for _, f := range features {
		requires[f.ID] = f.Requires
	}
	for _, f := range features {
		if len(f.Requires) == 0 {
			continue
		}
		t.Run(f.ID, func(t *testing.T) {
			wantPulled := map[string]bool{}
			for queue := slices.Clone(f.Requires); len(queue) > 0; queue = queue[1:] {
				if r := queue[0]; r != f.ID && !wantPulled[r] {
					wantPulled[r] = true
					queue = append(queue, requires[r]...)
				}
			}
			res := g.Toggle(nil, nil, f.ID, true)
			gotPulled := map[string]bool{}
			for _, c := range res.Changes {
				if !c.On || c.Relation != Requires {
					t.Errorf("enabling %s: unexpected change %+v", f.ID, c)
				}
				gotPulled[c.Feature] = true
			}
			if !maps.Equal(gotPulled, wantPulled) {
				t.Errorf("enabling %s pulled %v, want its closure %v", f.ID, gotPulled, wantPulled)
			}
			for _, r := range f.Requires {
				off := g.Toggle(res.State, nil, r, false)
				if !slices.ContainsFunc(off.Changes, func(c Change) bool {
					return c.Feature == f.ID && !c.On && c.Relation == RequiredBy
				}) {
					t.Errorf("turning %s off did not push %s out: %+v", r, f.ID, off.Changes)
				}
			}
		})
	}
}

func TestSettle(t *testing.T) {
	tests := []struct {
		name           string
		shipped        bool
		state, fixed   map[string]bool
		want           []Change
		wantUnresolved []Unresolved
	}{
		{"nothing fixed pulls requirements in", false, on("top"), nil, []Change{pull("mid", "top"), pull("base", "mid")}, nil},
		{"fixed-off requirement pushes out non-fixed requirers", false, on("top", "mid"), map[string]bool{"base": false},
			[]Change{pushed("top", "mid"), pushed("mid", "base")}, nil},
		{"fixed-on requirer of a fixed-off feature stays as recorded", false, nil, map[string]bool{"mid": true, "base": false},
			nil, []Unresolved{{Feature: "mid", Other: "base", Relation: Requires}}},
		{"non-fixed link between fixed-on and fixed-off stays on", false, on("mid"), map[string]bool{"top": true, "base": false},
			nil, []Unresolved{{Feature: "mid", Other: "base", Relation: Requires}}},
		{"Because skips a fixed-on intermediate", false, on("top"), map[string]bool{"mid": true, "base": false},
			[]Change{pushed("top", "base")}, []Unresolved{{Feature: "mid", Other: "base", Relation: Requires}}},
		{"Because skips an intermediate pulled back on", false, on("top", "mid"), map[string]bool{"side": true, "base": false},
			[]Change{pushed("top", "base")}, []Unresolved{{Feature: "mid", Other: "base", Relation: Requires}}},
		{"fixed-on side beats a conflicting feature and its dependants", false, on("rival", "fan", "fan2"), map[string]bool{"top": true},
			[]Change{pull("mid", "top"), pull("base", "mid"), beaten("rival", "mid"), pushed("fan", "rival"), pushed("fan2", "fan")}, nil},
		{"two fixed-on conflicting features stay on", false, nil, map[string]bool{"rival": true, "mid": true},
			[]Change{pull("base", "mid")}, []Unresolved{{Feature: "mid", Other: "rival", Relation: Conflicts}}},
		{"conflict loser's pulled requirement goes off again", false, on("mid"), map[string]bool{"rival": true},
			[]Change{beaten("mid", "rival")}, nil},
		{"undecided conflict keeps the pull out", false, on("fan", "mid"), nil,
			[]Change{pull("base", "mid")}, []Unresolved{{Feature: "fan", Other: "rival", Relation: Requires}}},
		{"undecided conflict keeps the pulls above it out", false, on("fan2", "mid"), nil,
			[]Change{pull("base", "mid")}, []Unresolved{{Feature: "fan2", Other: "fan", Relation: Requires}}},
		{"undecided conflict between two pulled chains keeps both out", false, on("fan2", "top"), nil,
			nil, []Unresolved{{Feature: "top", Other: "mid", Relation: Requires}, {Feature: "fan2", Other: "fan", Relation: Requires}}},
		{"pulled conflict loser names its winner", false, on("fan2"), map[string]bool{"mid": true},
			[]Change{pull("base", "mid"), beaten("fan2", "mid")}, nil},
		{"user-on management next to a loaded-off tmforum", true, nil, map[string]bool{"contract.management": true, "contract.tmforum": false},
			[]Change{pull("access.policies", "contract.management")},
			[]Unresolved{{Feature: "contract.management", Other: "contract.tmforum", Relation: Requires}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := fixtureGraph(t)
			if tc.shipped {
				g = shippedGraph(t)
			}
			got := g.Settle(tc.state, tc.fixed, nil)
			if !reflect.DeepEqual(got.Changes, tc.want) {
				t.Errorf("changes = %+v, want %+v", got.Changes, tc.want)
			}
			if !reflect.DeepEqual(got.Unresolved, tc.wantUnresolved) {
				t.Errorf("unresolved = %+v, want %+v", got.Unresolved, tc.wantUnresolved)
			}
			for id, v := range tc.fixed {
				if got.State[id] != v {
					t.Errorf("fixed %s = %v, now %v", id, v, got.State[id])
				}
			}
		})
	}
}

func TestSettleExcludedRequirement(t *testing.T) {
	got := fixtureGraph(t).Settle(on("fan2"), nil, map[string]string{"rival": "excluded by a mode"})
	if got.Changes != nil || got.State["fan"] {
		t.Errorf("changes = %+v, fan on = %v; want no pull of fan, whose requirement is excluded", got.Changes, got.State["fan"])
	}
	if want := []Unresolved{{Feature: "fan2", Other: "fan", Relation: Requires}}; !reflect.DeepEqual(got.Unresolved, want) {
		t.Errorf("unresolved = %+v, want %+v", got.Unresolved, want)
	}
}

func TestDeterministic(t *testing.T) {
	g := fixtureGraph(t)
	wantToggle := g.Toggle(on("rival", "fan", "fan2"), nil, "top", true)
	wantSettle := g.Settle(on("rival", "fan", "fan2", "cyc.a"), map[string]bool{"top": true, "base": true}, nil)
	for range determinismRuns {
		if got := g.Toggle(on("fan2", "fan", "rival"), nil, "top", true); !reflect.DeepEqual(got, wantToggle) {
			t.Fatalf("Toggle = %+v, then %+v", wantToggle, got)
		}
		if got := g.Settle(on("cyc.a", "fan2", "fan", "rival"), map[string]bool{"base": true, "top": true}, nil); !reflect.DeepEqual(got, wantSettle) {
			t.Fatalf("Settle = %+v, then %+v", wantSettle, got)
		}
	}
}

func TestConsent(t *testing.T) {
	res := Resolution{Changes: []Change{pull("mid", "top"), pull("base", "mid"), beaten("rival", "mid"), pushed("fan", "rival")}}
	tests := []struct {
		name string
		kept map[string]bool
		want []Change
	}{
		{"turning off needs consent, pulling in does not", nil, []Change{beaten("rival", "mid"), pushed("fan", "rival")}},
		{"overriding a kept off needs consent", map[string]bool{"base": false}, []Change{pull("base", "mid"), beaten("rival", "mid"), pushed("fan", "rival")}},
		{"matching a kept on needs none", map[string]bool{"mid": true}, []Change{beaten("rival", "mid"), pushed("fan", "rival")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := res.Consent(tc.kept); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Consent = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDependants(t *testing.T) {
	tests := []struct {
		name    string
		shipped bool
		id      string
		want    []string
	}{
		{"access.policies", true, "access.policies", []string{"data.external", "contract.management", "consent.provider"}},
		{"contract.tmforum", true, "contract.tmforum", []string{"contract.management", "market.local", "market.central"}},
		{"transitive", false, "base", []string{"top", "mid", "side"}},
		{"cycle leaves out the feature itself", false, "cyc.a", []string{"cyc.b", "cyc.c"}},
		{"none", false, "top", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := fixtureGraph(t)
			if tc.shipped {
				g = shippedGraph(t)
			}
			if got := g.Dependants(tc.id); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Dependants(%s) = %v, want %v", tc.id, got, tc.want)
			}
		})
	}
}

func TestRequiredBy(t *testing.T) {
	g := shippedGraph(t)
	tests := []struct {
		name  string
		state map[string]bool
		id    string
		want  []string
	}{
		{"only on direct requirers", on("contract.management", "market.local"), "contract.tmforum", []string{"contract.management", "market.local"}},
		{"off requirers are left out", on("market.central"), "contract.tmforum", []string{"market.central"}},
		{"none on", nil, "access.policies", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := g.RequiredBy(tc.state, tc.id); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("RequiredBy(%s) = %v, want %v", tc.id, got, tc.want)
			}
		})
	}
}

func TestOrder(t *testing.T) {
	fixture := fixtureGraph(t)
	// diamond: top needs left and right, which both need base; declared dependants first.
	diamond := NewGraph([]model.Feature{
		{ID: "top", Requires: []string{"left", "right"}},
		{ID: "right", Requires: []string{"base"}},
		{ID: "left", Requires: []string{"base"}},
		{ID: "base"},
		{ID: "loner"},
	})
	cases := []struct {
		name string
		g    *Graph
		ids  []string
		want []string
	}{
		{name: "chain", g: fixture, ids: []string{"top", "mid", "base"}, want: []string{"base", "mid", "top"}},
		{name: "chain through an absent feature", g: fixture, ids: []string{"top", "base"}, want: []string{"base", "top"}},
		{name: "second requirer", g: fixture, ids: []string{"side", "top", "mid", "base"}, want: []string{"base", "mid", "top", "side"}},
		{name: "unrelated keeps catalogue order", g: fixture, ids: []string{"rival", "base", "top"}, want: []string{"base", "top", "rival"}},
		{name: "cycle in catalogue order", g: fixture, ids: []string{"cyc.c", "cyc.b", "cyc.a"}, want: []string{"cyc.a", "cyc.b", "cyc.c"}},
		{name: "diamond", g: diamond, ids: []string{"top", "left", "right", "base"}, want: []string{"base", "right", "left", "top"}},
		{name: "diamond with unrelated", g: diamond, ids: []string{"loner", "top", "base"}, want: []string{"base", "top", "loner"}},
		{name: "duplicates and unknown ids", g: diamond, ids: []string{"zeta", "base", "alpha", "base"}, want: []string{"base", "alpha", "zeta"}},
		{name: "empty", g: diamond},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.g.Order(tc.ids); !slices.Equal(got, tc.want) {
				t.Errorf("Order(%v) = %v, want %v", tc.ids, got, tc.want)
			}
		})
	}
}
