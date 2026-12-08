package render

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	roleProvider = "provider"
	roleConsumer = "consumer"
	roleOperator = "operator"
	postgresDep  = "postgres"
	modeBundled  = "bundled"
	modeExternal = "external"
	mongoDep     = "mongo"
	marketLocal  = "market.local"
	marketHostID = "host.marketplace"
	marketHost   = "market.example.org"

	keycloakEnabled   = "keycloak.enabled"
	scorpioEnabled    = "scorpio.enabled"
	edcEnabled        = "fdsc-edc.enabled"
	contractEnabled   = "contract-management.enabled"
	collectorEnabled  = "opentelemetry-collector.enabled"
	operatorEnabled   = "opentelemetry-operator.enabled"
	vcCredentials     = "vcCredentials.enabled"
	vcOperator        = "vc-operator.enabled"
	tilEnabled        = "trusted-issuers-list.enabled"
	vcAuthentication  = "decentralizedIam.vcAuthentication"
	vcAuthPostgres    = vcAuthentication + ".managedPostgres."
	verifierEnabled   = vcAuthentication + ".vcverifier.enabled"
	vcAuthTILEnabled  = vcAuthentication + ".trusted-issuers-list.enabled"
	vcAuthEnabled     = vcAuthentication + ".enabled"
	papEnabled        = "decentralizedIam.odrlAuthorization.odrl-pap.enabled"
	apisixEnabled     = "decentralizedIam.odrlAuthorization.apisix.enabled"
	rainbowEnabled    = "rainbow.enabled"
	didEnabled        = "did.enabled"
	identityhubSwitch = "identityhub.enabled"
)

// absent marks a path a feature row expects no leaf at.
var absent = struct{ name string }{"absent"}

// shippedBundles returns every embedded bundle.
func shippedBundles(t *testing.T) []model.Bundle {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	return bs
}

// presetProfile applies role to an empty data-space-connector profile; the operator role switches it to trust-anchor.
func presetProfile(t *testing.T, bs []model.Bundle, role string) profile.Profile {
	t.Helper()
	p := profile.Profile{
		Model:  profile.ModelRef{Chart: providerChart, Version: providerVersion},
		Target: profile.Target{Chart: providerChart, ReleaseName: release, Namespace: namespace},
	}
	out, _, _, err := p.ApplyPreset(bs, role, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// toggled sets every feature of set on p as a user toggle.
func toggled(t *testing.T, bs []model.Bundle, p profile.Profile, set map[string]bool) profile.Profile {
	t.Helper()
	for id, on := range set {
		var err error
		if p, _, err = p.ToggleFeature(bs, id, on, true, nil); err != nil {
			t.Fatalf("ToggleFeature(%s, %t): %v", id, on, err)
		}
	}
	return p
}

// renderRole renders p against the bundle its model names, with its role catalogue and the loaded src when not empty.
func renderRole(t *testing.T, bs []model.Bundle, p profile.Profile, src string) Tree {
	t.Helper()
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == p.Model.Chart && b.Version == p.Model.Version })
	if i < 0 {
		t.Fatalf("no bundle %s@%s", p.Model.Chart, p.Model.Version)
	}
	b := bs[i]
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Catalogue: cat}
	if src != "" {
		root := roundtrip.Path{}
		if opts.Overrides, err = load.Load([]byte(src), "values.yaml", []model.Bundle{b}, load.Options{Root: &root, Bundle: &b}); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := Render(b, p, opts)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// leafAt returns the leaf tree writes at path.
func leafAt(tree Tree, path string) (Leaf, bool) {
	i := slices.IndexFunc(tree.Leaves, func(l Leaf) bool { return l.Path.String() == path })
	if i < 0 {
		return Leaf{}, false
	}
	return tree.Leaves[i], true
}

// featureWritten reports whether a feature, not a foundation, wrote l.
func featureWritten(l Leaf) bool {
	return strings.HasPrefix(l.Provenance.Foundation, FeaturePrefix)
}

// TestFeatureRender covers ADR 0042 Decision 2: enabling a feature renders its paths, disabling removes them or
// writes off.
func TestFeatureRender(t *testing.T) {
	bs := shippedBundles(t)
	tests := []struct {
		name  string
		role  string
		set   map[string]bool
		infra map[string]string
		// want maps a path to its value, or to absent.
		want map[string]any
		// fromMode lists paths a mode target writes, never a feature.
		fromMode []string
		// prefixes lists path prefixes that must still have a leaf.
		prefixes []string
	}{
		{name: "enabling renders its paths", role: roleProvider, set: map[string]bool{"dsp.rainbow": true, "identity.vcoperator": true},
			want: map[string]any{rainbowEnabled: true, vcCredentials: true, vcOperator: true}},
		{name: "disabling an omit feature removes its paths", role: roleProvider, set: map[string]bool{"dsp.rainbow": false},
			want: map[string]any{rainbowEnabled: absent, vcCredentials: absent, vcOperator: absent}},
		{name: "disabling a render feature writes off", role: roleProvider, set: map[string]bool{"data.scorpio": false},
			want: map[string]any{scorpioEnabled: false}},
		{name: "a shared path stays on while one owner is on", role: roleProvider,
			set:  map[string]bool{"market.central": true, "contract.management": false},
			want: map[string]any{contractEnabled: true}},
		{name: "a shared path is off once every owner is", role: roleProvider,
			set:  map[string]bool{"market.central": false, "contract.management": false},
			want: map[string]any{contractEnabled: false}},
		{name: "an excluded feature leaves its path to the mode", role: roleProvider, infra: map[string]string{keycloakDep: modeExternal},
			want: map[string]any{keycloakEnabled: false}, fromMode: []string{keycloakEnabled}},
		{name: "dsp.edc off", role: roleProvider, set: map[string]bool{"dsp.edc": false},
			want: map[string]any{edcEnabled: false, identityhubSwitch: absent}},
		{name: "access.verification off keeps the subchart and its database", role: roleProvider,
			set: map[string]bool{"access.verification": false}, infra: map[string]string{postgresDep: modeBundled},
			want:     map[string]any{verifierEnabled: false, vcAuthTILEnabled: false, vcAuthEnabled: absent},
			prefixes: []string{vcAuthPostgres}},
		{name: "access.policies on", role: roleProvider, want: map[string]any{papEnabled: true, apisixEnabled: true}},
		{name: "the issuer alone never switches on the credential CRs", role: roleProvider,
			set:  map[string]bool{"identity.issuer": true, "identity.vcoperator": false},
			want: map[string]any{keycloakEnabled: true, vcCredentials: absent, vcOperator: absent}},
		{name: "tracing with a bundled collector", role: roleProvider, set: map[string]bool{"obs.tracing": true},
			infra: map[string]string{otlp: modeBundled}, want: map[string]any{collectorEnabled: true, operatorEnabled: absent}},
		{name: "tracing with an external collector", role: roleProvider, set: map[string]bool{"obs.tracing": true},
			infra: map[string]string{otlp: modeExternal}, want: map[string]any{collectorEnabled: false},
			fromMode: []string{collectorEnabled}},
		{name: "the consumer drops a not-offered component", role: roleConsumer,
			want: map[string]any{scorpioEnabled: false, contractEnabled: false, verifierEnabled: false}},
		{name: "a user turns a not-offered component on", role: roleConsumer, set: map[string]bool{"data.scorpio": true},
			want: map[string]any{scorpioEnabled: true}},
		{name: "a data-space-connector render with every feature off emits no trust-anchor key", role: roleConsumer,
			set:  map[string]bool{"identity.issuer": false, "identity.did": false},
			want: map[string]any{tilEnabled: absent, "consent-manager.enabled": absent, "consentManagement.enabled": absent}},
		{name: "the registry on", role: roleOperator, set: map[string]bool{"ta.registry": true}, want: map[string]any{tilEnabled: true}},
		{name: "the registry off", role: roleOperator, set: map[string]bool{"ta.registry": false}, want: map[string]any{tilEnabled: false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := toggled(t, bs, presetProfile(t, bs, tc.role), tc.set)
			for dep, mode := range tc.infra {
				if p.Infrastructure == nil {
					p.Infrastructure = map[string]profile.InfraChoice{}
				}
				p.Infrastructure[dep] = profile.InfraChoice{Mode: mode}
			}
			tree := renderRole(t, bs, p, "")
			for path, want := range tc.want {
				l, ok := leafAt(tree, path)
				switch {
				case want == absent && ok:
					t.Errorf("%s = %v from %s, want no leaf", path, l.Value, l.Provenance.Foundation)
				case want != absent && !ok:
					t.Errorf("%s: no leaf, want %v", path, want)
				case ok && !reflect.DeepEqual(l.Value, want):
					t.Errorf("%s = %v, want %v", path, l.Value, want)
				}
			}
			for _, path := range tc.fromMode {
				if l, ok := leafAt(tree, path); ok && featureWritten(l) {
					t.Errorf("%s written by %s, want the mode target", path, l.Provenance.Foundation)
				}
			}
			for _, prefix := range tc.prefixes {
				if !slices.ContainsFunc(tree.Leaves, func(l Leaf) bool { return strings.HasPrefix(l.Path.String(), prefix) }) {
					t.Errorf("no leaf under %s", prefix)
				}
			}
			if l, ok := leafAt(tree, operatorEnabled); ok && featureWritten(l) {
				t.Errorf("%s written by %s; the otelOperator modes own it", operatorEnabled, l.Provenance.Foundation)
			}
		})
	}
}

func TestFeatureRenderProvenance(t *testing.T) {
	bs := shippedBundles(t)
	p := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{"market.central": true, "contract.management": true})
	tree := renderRole(t, bs, p, "")
	l, ok := leafAt(tree, contractEnabled)
	want := Provenance{Foundation: FeaturePrefix + "contract.management", Answers: []string{"contract.management", "market.central"}, Fn: FnFeature}
	if !ok || !reflect.DeepEqual(l.Provenance, want) {
		t.Errorf("%s provenance = %+v (found %t), want %+v", contractEnabled, l.Provenance, ok, want)
	}
}

func TestNoRoleRendersNoFeature(t *testing.T) {
	bs := shippedBundles(t)
	p := profile.Profile{Model: profile.ModelRef{Chart: providerChart, Version: providerVersion}}
	tree := renderRole(t, bs, p, "")
	for _, l := range tree.Leaves {
		if featureWritten(l) {
			t.Errorf("%s written by %s without a role", l.Path, l.Provenance.Foundation)
		}
	}
	// A catalogue without a role renders nothing either, so a caller passing one stays safe.
	cat, err := profile.CatalogueBundle(bs, p.Model, nil)
	if err != nil {
		t.Fatal(err)
	}
	tree, err = Render(providerBundle(t), p, Options{Catalogue: cat})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range tree.Leaves {
		if featureWritten(l) {
			t.Errorf("%s written by %s without a role", l.Path, l.Provenance.Foundation)
		}
	}
}

func TestFeatureRenderPinsHandEdit(t *testing.T) {
	bs := shippedBundles(t)
	p := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{"dsp.edc": false})
	tree := renderRole(t, bs, p, "fdsc-edc:\n  enabled: true\n")
	l, ok := leafAt(tree, edcEnabled)
	if !ok || !l.Provenance.Pinned || l.Value != true || l.Provenance.Rendered != false {
		t.Errorf("%s = %+v (found %t), want the loaded true pinned over the rendered false", edcEnabled, l, ok)
	}
}

// TestFeatureRenderFollowsStage5 makes the render read the state Stage 5 shows, unrecorded features included.
func TestFeatureRenderFollowsStage5(t *testing.T) {
	bs := shippedBundles(t)
	tests := []struct {
		name string
		role string
		// unrecord drops these features from the profile, as opening a profile of an older bundle revision leaves them.
		unrecord []string
		want     map[string]any
	}{
		{name: "an unrecorded recommended feature is on", role: roleProvider, unrecord: []string{"data.scorpio"},
			want: map[string]any{scorpioEnabled: true}},
		{name: "an unrecorded required feature is on", role: roleProvider, unrecord: []string{"access.verification"},
			want: map[string]any{verifierEnabled: true}},
		{name: "consumer", role: roleConsumer},
		{name: "consumer-provider", role: "consumer-provider", unrecord: []string{"identity.issuer"}},
		{name: "operator", role: roleOperator},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := presetProfile(t, bs, tc.role)
			for _, id := range tc.unrecord {
				if _, ok := p.Features[id]; !ok {
					t.Fatalf("the %s preset does not record %s", tc.role, id)
				}
				delete(p.Features, id)
			}
			tree := renderRole(t, bs, p, "")
			for path, want := range tc.want {
				if l, ok := leafAt(tree, path); !ok || l.Value != want {
					t.Errorf("%s = %v (found %t), want %v", path, l.Value, ok, want)
				}
			}
			choices, err := p.FeatureChoices(bs)
			if err != nil {
				t.Fatal(err)
			}
			cat, err := p.FeatureCatalogue(bs)
			if err != nil {
				t.Fatal(err)
			}
			shared := sharedRenderPaths(cat, p.Model.Chart)
			for _, c := range choices {
				i := slices.IndexFunc(cat.Features, func(f model.Feature) bool { return f.ID == c.ID })
				f := cat.Features[i]
				if f.Chart != p.Model.Chart {
					continue
				}
				for _, r := range f.Renders {
					if shared[r.Path] {
						continue
					}
					l, ok := leafAt(tree, r.Path)
					if ok && !featureWritten(l) {
						continue
					}
					var want any = absent
					switch {
					case c.Enabled:
						want = r.Value
					case r.RendersOff():
						want = r.Off
					}
					if got := any(absent); ok {
						got = l.Value
						if !reflect.DeepEqual(got, want) {
							t.Errorf("%s (Stage 5 enabled %t): %s = %v, want %v", c.ID, c.Enabled, r.Path, got, want)
						}
					} else if want != absent {
						t.Errorf("%s (Stage 5 enabled %t): no leaf at %s, want %v", c.ID, c.Enabled, r.Path, want)
					}
				}
			}
		})
	}
}

// sharedRenderPaths returns the render paths more than one feature of chart writes.
func sharedRenderPaths(cat model.Bundle, chart string) map[string]bool {
	n := map[string]int{}
	for _, f := range cat.Features {
		if f.Chart != chart {
			continue
		}
		for _, r := range f.Renders {
			n[r.Path]++
		}
	}
	out := map[string]bool{}
	for p, c := range n {
		out[p] = c > 1
	}
	return out
}

// TestFeatureToggleRoundTripRenders: toggles never touch answers or Stage 4 choices, so switching a feature off and on
// again renders the original values.
func TestFeatureToggleRoundTripRenders(t *testing.T) {
	bs := shippedBundles(t)
	start := toggled(t, bs, presetProfile(t, bs, roleProvider), map[string]bool{marketLocal: true}).SetInfraMode(mongoDep, modeBundled)
	start.Answers = map[string]any{marketHostID: marketHost}
	want := renderRole(t, bs, start, "")
	off := toggled(t, bs, start, map[string]bool{marketLocal: false})
	if reflect.DeepEqual(renderRole(t, bs, off, ""), want) {
		t.Fatalf("turning %s off changed no value", marketLocal)
	}
	if got := renderRole(t, bs, toggled(t, bs, off, map[string]bool{marketLocal: true}), ""); !reflect.DeepEqual(got, want) {
		t.Errorf("render after the round trip = %+v, want %+v", got, want)
	}
}
