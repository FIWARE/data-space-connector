package render

import (
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	gateDomain      = "example.org"
	gateDBServer    = "db.example.org"
	gateIssuer      = "letsencrypt-prod"
	gateKeycloakURL = "https://keycloak.example.org"
	// scorpioPostgis and statusListDB are mode targets of the operator cluster gated on their feature.
	scorpioPostgis = "decentralizedIam.vcAuthentication.managedPostgres.config.preparedDatabases.ngb.extensions.postgis"
	statusListDB   = "decentralizedIam.vcAuthentication.managedPostgres.config.databases.statuslistdb"
)

// gatedLeaves are the leaves of tree written by a target of b gated on feature; a feature's own switch and a base or
// loaded element of a list are not.
func gatedLeaves(b model.Bundle, tree Tree, feature string) []Leaf {
	var out []Leaf
	for _, l := range tree.Leaves {
		f, ok := b.Foundation(l.Provenance.Foundation)
		if !ok || l.Provenance.Fn == FnFeature || l.Provenance.Origin != "" {
			continue
		}
		if slices.Contains(f.Targets[l.Provenance.Target].Features, feature) {
			out = append(out, l)
		}
	}
	return out
}

// TestFeatureGate renders the provider preset with a feature on and off: off, no target gated on it writes, and only
// its whenDisabled switch may remain; without a role the feature state changes nothing (ADR 0044, Decision 4).
func TestFeatureGate(t *testing.T) {
	bs := shippedBundles(t)
	b := providerBundle(t)
	cases := []struct {
		name    string
		feature string
		// foundation is the foundation whose gated target must render while the feature is on.
		foundation string
		element    bool
		// path, when set, is the gated leaf that must render while the feature is on.
		path  string
		infra map[string]profile.InfraChoice
	}{
		{name: "host foundation", feature: "data.scorpio", foundation: "host.scorpio"},
		{name: "infra row", feature: "data.scorpio", foundation: model.InfraModeID(postgres),
			infra: map[string]profile.InfraChoice{postgres: {Mode: model.ModeExternal, Answers: map[string]any{"server": gateDBServer}}}},
		{name: "infra row element", feature: "data.scorpio", foundation: model.InfraModeID(postgres), element: true,
			infra: map[string]profile.InfraChoice{postgres: {Mode: model.ModeExternal, Answers: map[string]any{"server": gateDBServer}}}},
		{name: "mode target cluster", feature: "data.scorpio", foundation: model.InfraModeID(postgres), path: scorpioPostgis,
			infra: map[string]profile.InfraChoice{postgres: {Mode: model.ModeCluster}}},
		{name: "mode target bundled", feature: "identity.statuslist", foundation: model.InfraModeID(postgres), path: statusListDB,
			infra: map[string]profile.InfraChoice{postgres: {Mode: model.ModeBundled}}},
		{name: "list element", feature: "obs.tracing", foundation: "infra.otlp.endpoint", element: true,
			infra: map[string]profile.InfraChoice{"otlp": {Mode: "external", Answers: map[string]any{"endpoint": otlpEndpoint}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := presetProfile(t, bs, roleProvider)
			base.Answers = map[string]any{domainBase: gateDomain}
			base.Infrastructure = tc.infra
			on := toggled(t, bs, base, map[string]bool{tc.feature: true})
			off := toggled(t, bs, on, map[string]bool{tc.feature: false})

			onTree := renderRole(t, bs, on, "")
			if !slices.ContainsFunc(gatedLeaves(b, onTree, tc.feature), func(l Leaf) bool {
				f, _ := b.Foundation(l.Provenance.Foundation)
				return l.Provenance.Foundation == tc.foundation && (f.Targets[l.Provenance.Target].Element != nil) == tc.element &&
					(tc.path == "" || l.Path.String() == tc.path)
			}) {
				t.Fatalf("%s on: no gated leaf of %s (element %t); the case tests nothing", tc.feature, tc.foundation, tc.element)
			}

			offTree := renderRole(t, bs, off, "")
			if got := gatedLeaves(b, offTree, tc.feature); len(got) > 0 {
				t.Errorf("%s off: gated leaves still render: %v", tc.feature, got)
			}
			cat, err := off.FeatureCatalogue(bs)
			if err != nil {
				t.Fatal(err)
			}
			k := slices.IndexFunc(cat.Features, func(f model.Feature) bool { return f.ID == tc.feature })
			if k < 0 {
				t.Fatalf("no feature %s in the catalogue", tc.feature)
			}
			feature := cat.Features[k]
			for _, l := range offTree.Leaves {
				if l.Provenance.Fn == FnFeature && l.Provenance.Foundation == FeaturePrefix+tc.feature &&
					!slices.ContainsFunc(feature.Renders, func(r model.Render) bool { return r.RendersOff() && reflect.DeepEqual(r.Off, l.Value) }) {
					t.Errorf("%s off writes %s = %v, not its whenDisabled switch", tc.feature, l.Path, l.Value)
				}
			}

			if again := renderRole(t, bs, toggled(t, bs, off, map[string]bool{tc.feature: true}), ""); !reflect.DeepEqual(again, onTree) {
				t.Errorf("%s back on does not restore the render", tc.feature)
			}

			noRole := func(p profile.Profile) profile.Profile { p.Role = ""; return p }
			if a, b := renderRole(t, bs, noRole(off), ""), renderRole(t, bs, noRole(on), ""); !reflect.DeepEqual(a, b) {
				t.Errorf("without a role %s off renders differently from on", tc.feature)
			}
		})
	}
}

// ownedBy reports whether path p is one of feature's keys or lies below one.
func ownedBy(t *testing.T, feature model.Feature, p string) bool {
	t.Helper()
	return slices.ContainsFunc(feature.Keys, func(k string) bool {
		kp, err := roundtrip.ParsePath(k)
		if err != nil {
			t.Fatal(err)
		}
		return p == kp.String() || isUnder(p, kp.String())
	})
}

// TestDisabledFeatureWritesNoKey turns each feature of the provider preset off in turn, over several Stage 4 settings:
// no leaf a target writes lies under the keys of a feature that is off, unless a feature that is on owns it too. Only a
// feature's own switch and a base element of a chart list are exempt (ADR 0044, Decision 4).
func TestDisabledFeatureWritesNoKey(t *testing.T) {
	bs := shippedBundles(t)
	b := providerBundle(t)
	settings := []struct {
		name  string
		infra map[string]profile.InfraChoice
	}{
		{name: "chart defaults"},
		{name: "postgres cluster", infra: map[string]profile.InfraChoice{postgres: {Mode: model.ModeCluster}}},
		{name: "postgres external", infra: map[string]profile.InfraChoice{
			postgres: {Mode: model.ModeExternal, Answers: map[string]any{"server": gateDBServer}}}},
		{name: "otlp external", infra: map[string]profile.InfraChoice{
			"otlp": {Mode: model.ModeExternal, Answers: map[string]any{"endpoint": otlpEndpoint}}}},
		{name: "certManager cluster", infra: map[string]profile.InfraChoice{
			"certManager": {Mode: model.ModeCluster, Answers: map[string]any{"issuer": gateIssuer}}}},
		{name: "keycloak external", infra: map[string]profile.InfraChoice{
			"keycloak": {Mode: model.ModeExternal, Answers: map[string]any{"url": gateKeycloakURL}}}},
	}
	for _, s := range settings {
		t.Run(s.name, func(t *testing.T) {
			base := presetProfile(t, bs, roleProvider)
			base.Answers = map[string]any{domainBase: gateDomain}
			base.Infrastructure = s.infra
			disableEachFeature(t, bs, b, base)
		})
	}
}

// disableEachFeature turns each feature of b's chart off in base in turn and checks that no leaf lies only under the
// keys of features that are off and not excluded by a chosen mode.
func disableEachFeature(t *testing.T, bs []model.Bundle, b model.Bundle, base profile.Profile) {
	t.Helper()
	cat, err := base.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	for _, feature := range cat.Features {
		if feature.Chart != b.Chart {
			continue
		}
		t.Run(feature.ID, func(t *testing.T) {
			p := toggled(t, bs, base, map[string]bool{feature.ID: false})
			on := p.FeatureOn(cat, b)
			excluded := p.Exclusion(b).Features
			tree := renderRole(t, bs, p, "")
			for _, l := range tree.Leaves {
				if l.Provenance.Fn == FnFeature || l.Provenance.Origin != "" {
					continue
				}
				path := l.Path.String()
				var offOwners []string
				ownedByOn := false
				for _, f := range cat.Features {
					if f.Chart != b.Chart || !ownedBy(t, f, path) {
						continue
					}
					if on(f.ID) {
						ownedByOn = true
					} else if _, ok := excluded[f.ID]; !ok {
						// A mode that excludes a feature takes its paths over (ADR 0040).
						offOwners = append(offOwners, f.ID)
					}
				}
				if len(offOwners) > 0 && !ownedByOn {
					t.Errorf("%s off: %s (from %s) lies under %v, which are off", feature.ID, path, l.Provenance.Foundation, offOwners)
				}
			}
		})
	}
}

// TestSharedOwner pins that a foundation target under the keys of two features renders while either is on.
func TestSharedOwner(t *testing.T) {
	const path = "contract-management.did"
	bs := shippedBundles(t)
	base := presetProfile(t, bs, roleProvider)
	base.Answers = map[string]any{domainBase: gateDomain}
	cases := []struct {
		name string
		set  map[string]bool
		want bool
	}{
		{name: "contract.management on", set: map[string]bool{"market.central": false, "contract.management": true}, want: true},
		{name: "market.central on", set: map[string]bool{"contract.management": false, "market.central": true}, want: true},
		{name: "both off", set: map[string]bool{"contract.management": false, "market.central": false}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := renderRole(t, bs, toggled(t, bs, base, tc.set), "")
			if got := slices.ContainsFunc(tree.Leaves, func(l Leaf) bool { return l.Path.String() == path }); got != tc.want {
				t.Errorf("%s rendered: %t, want %t", path, got, tc.want)
			}
		})
	}
}
