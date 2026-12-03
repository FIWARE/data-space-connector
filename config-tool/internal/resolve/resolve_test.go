package resolve

import (
	"maps"
	"os"
	"reflect"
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

// graphOf builds the graph of the only or the named bundle in fsys.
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
	bs, err := model.Versions(os.DirFS("testdata"))
	return graphOf(t, bs, err, "resolve-fixture")
}

func shippedGraph(t *testing.T) *Graph {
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
		{"access.policies off pushes out its three requirers", true,
			on("access.policies", "contract.tmforum", "contract.management", "data.external", "consent.provider"), nil, "access.policies", false,
			[]Change{pushed("data.external", "access.policies"), pushed("contract.management", "access.policies"), pushed("consent.provider", "access.policies")}},
		{"contract.tmforum off pushes out management and local market", true,
			on("access.policies", "contract.tmforum", "contract.management", "market.local"), nil, "contract.tmforum", false,
			[]Change{pushed("contract.management", "contract.tmforum"), pushed("market.local", "contract.tmforum")}},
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
		{"fixed-on side beats a conflicting feature and its dependants", false, on("rival", "fan", "fan2"), map[string]bool{"top": true},
			[]Change{pull("mid", "top"), pull("base", "mid"), beaten("rival", "mid"), pushed("fan", "rival"), pushed("fan2", "fan")}, nil},
		{"two fixed-on conflicting features stay on", false, nil, map[string]bool{"rival": true, "mid": true},
			[]Change{pull("base", "mid")}, []Unresolved{{Feature: "mid", Other: "rival", Relation: Conflicts}}},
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
		{"transitive", false, "base", []string{"top", "mid"}},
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
