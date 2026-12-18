package model

import (
	"errors"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/model"
)

// trustAnchorFixture is the second chart's fixture bundle; the catalogue fixture's roles and features refer to it.
const trustAnchorFixture = "0.1.0/bundle.yaml"

// catalogueFS returns both fixture bundles, with old replaced by new in the catalogue fixture.
func catalogueFS(t *testing.T, old, new string) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, file := range []string{fixtureFile, trustAnchorFixture} {
		data, err := os.ReadFile(path.Join(fixtureDir, file))
		if err != nil {
			t.Fatal(err)
		}
		fsys[file] = &fstest.MapFile{Data: data}
	}
	if old != "" {
		replaceIn(t, fsys, fixtureFile, old, new)
	}
	return fsys
}

// replaceIn replaces the first old in fsys' file with new.
func replaceIn(t *testing.T, fsys fstest.MapFS, file, old, new string) {
	t.Helper()
	src := string(fsys[file].Data)
	if !strings.Contains(src, old) {
		t.Fatalf("%s does not contain %q", file, old)
	}
	fsys[file] = &fstest.MapFile{Data: []byte(strings.Replace(src, old, new, 1))}
}

func TestCatalogue(t *testing.T) {
	got, err := Versions(catalogueFS(t, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	b := got[slices.IndexFunc(got, func(b Bundle) bool { return b.Chart == chart })]
	charts := map[string]string{}
	for _, f := range b.Features {
		charts[f.ID] = f.Chart
	}
	if charts["identity.did"] != chart || charts["ta.registry"] != trustAnchor {
		t.Errorf("feature charts = %v, want %s by default and %s where set", charts, chart, trustAnchor)
	}
	ids := make([]string, len(b.Roles))
	for i, r := range b.Roles {
		ids[i] = r.ID
	}
	if !slices.Equal(ids, KnownRoles) {
		t.Errorf("roles = %v, want %v", ids, KnownRoles)
	}
	if b.Roles[4].Floor != nil || *b.Roles[0].Floor != (Floor{Memory: "0.8Gi", CPU: "50m", MeasuredWith: "10.13.2"}) {
		t.Errorf("floors = %+v / %+v, want consumer's and none for custom", b.Roles[0].Floor, b.Roles[4].Floor)
	}
	want := &RoleMatrix{
		Components:     map[string]string{"Keycloak": "identity.issuer", "DID": "identity.did", "Trusted Issuers Registry": "ta.registry"},
		Infrastructure: []string{"PostgreSQL"},
	}
	if !reflect.DeepEqual(b.RoleMatrix, want) {
		t.Errorf("roleMatrix = %+v, want %+v", b.RoleMatrix, want)
	}
}

// TestSinceOfAnotherChartNotCompared pins that a feature's since is compared only with its own chart's version.
func TestSinceOfAnotherChartNotCompared(t *testing.T) {
	fsys := catalogueFS(t, "group: operator, chart: trust-anchor}", "group: operator, chart: trust-anchor, since: 2.0.0}")
	if _, err := Versions(fsys); err != nil {
		t.Fatalf("Versions: %v", err)
	}
}

func TestCatalogueValidation(t *testing.T) {
	const (
		// didKeys is identity.did's keys and renders; a row writing its own renders replaces both.
		didKeys      = "keys: [did], renders: [{path: did.enabled, value: true}]"
		didFeature   = "{id: identity.did, title: DID, summary: Publish a DID, group: identity, " + didKeys + "}"
		consumerOffs = "{identity.issuer: recommended, identity.did: recommended, data.scorpio: not-offered,"
		customOffs   = "{identity.issuer: available, identity.did: available,"
		head         = "chart: " + chart + "\nversion: 1.0.0\nrevision: 1\n"
		oneFeature   = "features:\n  - {id: a, title: A, summary: A, group: data}\n"
		// sharedRenders is obs.tracing's keys up to obs.metrics' entry, both owning grafana.
		sharedRenders = "keys: [tracing, grafana]}\n  - {id: obs.metrics, title: Metrics, summary: Dashboards, group: observability, keys: [grafana]}"
	)
	tests := []struct {
		name, old, new string
		wantErr        string
	}{
		// features
		{"feature id missing", didFeature, "{title: DID, summary: s, group: identity}", "features[1]: id is missing"},
		{"feature id repeated", "{id: identity.did,", "{id: identity.issuer,", `features[1]: id "identity.issuer" is already used by features[0]`},
		{"feature title missing", "title: DID, ", "", "features[1] (identity.did): title is missing"},
		{"feature summary missing", "summary: Publish a DID, ", "", "features[1] (identity.did): summary is missing"},
		{"feature group missing", "group: identity, keys: [did]", "keys: [did]", "features[1] (identity.did): group is missing"},
		{"feature group unknown", "group: identity, keys: [did]", "group: misc, keys: [did]", `features[1] (identity.did): group "misc" is unknown`},
		{"requires unknown", "requires: [identity.did]", "requires: [identity.nope]", `features[2] (data.scorpio): requires "identity.nope", which is not in the catalogue`},
		{"requires itself", "requires: [identity.did]", "requires: [data.scorpio]", "features[2] (data.scorpio): requires itself"},
		{"key malformed", "keys: [did]", "keys: ['did..x']", "features[1] (identity.did): keys[0]: roundtrip: invalid path"},
		{"key empty", "keys: [did]", "keys: ['']", "features[1] (identity.did): keys[0] is empty"},
		{"key with wildcard", "keys: [did]", "keys: [did.*]", `features[1] (identity.did): keys[0]: "did.*" holds "*"`},
		{"key repeated", "keys: [did]", "keys: [did, did]", `features[1] (identity.did): keys[1]: "did" is already listed at keys[0]`},
		{"key under an earlier key", "keys: [did]", "keys: [did, did.port]", `features[1] (identity.did): keys[1]: "did.port" is under keys[0] "did"`},
		{"key above a later key", "keys: [did]", "keys: [did.port, did]", `features[1] (identity.did): keys[1]: keys[0] "did.port" is under "did"`},
		{"key outside topLevelKeys", "keys: [did]", "keys: [did, vault]", `1.0.0/bundle.yaml: features[1] (identity.did): keys[1]: "vault" is not in topLevelKeys of data-space-connector 1.0.0`},
		{"another chart's feature carries a body", "group: operator, chart: trust-anchor}", "group: operator, chart: trust-anchor, keys: [trusted-issuers-list]}", "features[6] (ta.registry): keys belongs in the feature's body in the bundle of chart trust-anchor"},
		{"feature chart not shipped", "", head + "features:\n  - {id: a, title: A, summary: A, group: data, chart: nowhere}\n", `features[0] (a): chart "nowhere" has no shipped bundle`},
		{"unknown feature field", "group: identity, keys: [did]", "group: identity, key: [did]", "field key not found"},
		{"suggests unknown", "requires: [identity.did]", "requires: [identity.did], suggests: [identity.nope]", `features[2] (data.scorpio): suggests "identity.nope", which is not in the catalogue`},
		{"suggests itself", "requires: [identity.did]", "requires: [identity.did], suggests: [data.scorpio]", "features[2] (data.scorpio): suggests itself"},
		{"conflicts unknown", "requires: [identity.did]", "requires: [identity.did], conflicts: [identity.nope]", `features[2] (data.scorpio): conflicts "identity.nope", which is not in the catalogue`},
		{"conflicts itself", "requires: [identity.did]", "requires: [identity.did], conflicts: [data.scorpio]", "features[2] (data.scorpio): conflicts itself"},
		{"requires and conflicts", "requires: [identity.did]", "requires: [identity.did], conflicts: [identity.did]", `features[2] (data.scorpio): both requires and conflicts "identity.did"`},
		{"requirement conflicts with its requirer", "keys: [grafana]}", "keys: [grafana], requires: [data.scorpio], conflicts: [identity.did]}", "features[5] (obs.metrics): requires identity.did, which conflicts with it"},
		{"requirements conflict with each other", sharedRenders, "keys: [tracing, grafana], conflicts: [identity.did]}\n  - {id: obs.metrics, title: Metrics, summary: Dashboards, group: observability, keys: [grafana], requires: [obs.tracing, data.scorpio]}",
			"features[5] (obs.metrics): requires both identity.did and obs.tracing, which conflict"},
		{"preset recommends conflicting features", "keys: [keycloak]}", "keys: [keycloak], conflicts: [identity.did]}", "roles[0] (consumer): recommends identity.issuer and identity.did, which conflict"},
		{"needs no dependency", "keys: [did]", "keys: [did], needs: [postgres]", `features[1] (identity.did): needs[0]: "postgres" is no infrastructure dependency of data-space-connector 1.0.0`},
		{"since not semver", "keys: [did]", "keys: [did], since: '10.16'", `features[1] (identity.did): since "10.16" is not semver`},
		{"removedIn not semver", "keys: [did]", "keys: [did], removedIn: next", `features[1] (identity.did): removedIn "next" is not semver`},
		{"since not below removedIn", "keys: [did]", "keys: [did], since: 10.16.0, removedIn: 10.16.0", "features[1] (identity.did): since 10.16.0 is not below removedIn 10.16.0"},
		{"since above the bundle version", "keys: [did]", "keys: [did], since: 1.0.1", "features[1] (identity.did): since 1.0.1 is above the bundle's " + chart + " 1.0.0"},
		{"render malformed", didKeys, "keys: [did], renders: [{path: 'did..x', value: true}]", "features[1] (identity.did): renders[0]: roundtrip: invalid path"},
		{"render path missing", didKeys, "keys: [did], renders: [{value: true}]", "features[1] (identity.did): renders[0]: path is missing"},
		{"render wildcard", didKeys, "keys: [did], renders: [{path: did.*, value: true}]", `features[1] (identity.did): renders[0]: "did.*" holds "*"`},
		{"render outside keys", didKeys, "keys: [did], renders: [{path: scorpio.enabled, value: true}]", `features[1] (identity.did): renders[0]: "scorpio.enabled" is under none of the feature's keys`},
		{"render repeated", didKeys, "keys: [did], renders: [{path: did.enabled, value: true}, {path: did.enabled, value: true}]", `features[1] (identity.did): renders[1]: "did.enabled" is already listed at renders[0]`},
		{"render value missing", didKeys, "keys: [did], renders: [{path: did.enabled}]", "features[1] (identity.did): renders[0]: value is missing"},
		{"whenDisabled unknown", didKeys, "keys: [did], renders: [{path: did.enabled, value: true, whenDisabled: keep}]", `features[1] (identity.did): renders[0]: whenDisabled "keep" is unknown`},
		{"off missing", didKeys, "keys: [did], renders: [{path: did.enabled, value: true, whenDisabled: render}]", "features[1] (identity.did): renders[0]: off is missing; whenDisabled render needs it"},
		{"off without render", didKeys, "keys: [did], renders: [{path: did.enabled, value: true, whenDisabled: omit, off: false}]", "features[1] (identity.did): renders[0]: off is set, but only whenDisabled render writes it"},
		{"shared path value disagrees", sharedRenders, "keys: [tracing, grafana], renders: [{path: grafana.enabled, value: true}]}\n  - {id: obs.metrics, title: Metrics, summary: Dashboards, group: observability, keys: [grafana], renders: [{path: grafana.enabled, value: false}]}",
			"features[5] (obs.metrics): renders[0]: grafana.enabled writes value false, but obs.tracing writes true"},
		{"shared path off disagrees", sharedRenders, "keys: [tracing, grafana], renders: [{path: grafana.enabled, value: true, whenDisabled: render, off: false}]}\n  - {id: obs.metrics, title: Metrics, summary: Dashboards, group: observability, keys: [grafana], renders: [{path: grafana.enabled, value: true, whenDisabled: render, off: 'no'}]}",
			"features[5] (obs.metrics): renders[0]: grafana.enabled writes off no, but obs.tracing writes false"},
		{"shared path off from a later owner disagrees", sharedRenders, "keys: [tracing, grafana], renders: [{path: grafana.enabled, value: true}]}\n  - {id: obs.metrics, title: Metrics, summary: Dashboards, group: observability, keys: [grafana], renders: [{path: grafana.enabled, value: true, whenDisabled: render, off: false}]}\n  - {id: obs.dashboards, title: Dashboards, summary: Dashboards, group: observability, keys: [grafana], renders: [{path: grafana.enabled, value: true, whenDisabled: render, off: 'no'}]}",
			"features[6] (obs.dashboards): renders[0]: grafana.enabled writes off no, but obs.metrics writes false"},
		{"render value not scalar", didKeys, "keys: [did], renders: [{path: did.port, value: {a: 1}}]", "features[1] (identity.did): renders[0]: value map[a:1] is not a scalar"},
		{"render off not scalar", didKeys, "keys: [did], renders: [{path: did.enabled, value: true, whenDisabled: render, off: [false]}]", "features[1] (identity.did): renders[0]: off [false] is not a scalar"},
		{"render nested in the feature", didKeys, "keys: [did], renders: [{path: did.enabled, value: true}, {path: did, value: true}]", "features[1] (identity.did): renders[1]: did nests with did.enabled of identity.did"},
		{"render nested across features", sharedRenders, "keys: [tracing, grafana], renders: [{path: grafana.enabled, value: true}]}\n  - {id: obs.metrics, title: Metrics, summary: Dashboards, group: observability, keys: [grafana], renders: [{path: grafana, value: true}]}",
			"features[5] (obs.metrics): renders[0]: grafana nests with grafana.enabled of obs.tracing"},
		// roles
		{"roles out of order", "  - id: consumer\n", "  - id: provider\n", "roles are [provider provider consumer-provider operator custom], want [consumer provider consumer-provider operator custom]"},
		{"role unknown", "  - id: custom\n", "  - id: everything\n", "roles are [consumer provider consumer-provider operator everything]"},
		{"role title missing", "    title: Consumer\n", "", "roles[0] (consumer): title is missing"},
		{"role summary missing", "    summary: Consume data\n", "", "roles[0] (consumer): summary is missing"},
		{"role chart missing", "Consume data\n    chart: data-space-connector\n", "Consume data\n", "roles[0] (consumer): chart is missing"},
		{"role docs missing", "    docs: roles/consumer/README.md\n", "", "roles[0] (consumer): docs is missing"},
		{"floor memory unit", "memory: 0.8Gi", "memory: 0.8G", `roles[0] (consumer): floor.memory "0.8G" does not match`},
		{"floor memory missing", "memory: 0.8Gi, ", "", `roles[0] (consumer): floor.memory "" does not match`},
		{"floor cpu in cores", "cpu: 50m", "cpu: 0.05", `roles[0] (consumer): floor.cpu "0.05" does not match`},
		{"floor measuredWith not semver", "measuredWith: 10.13.2}", "measuredWith: '10.13'}", `roles[0] (consumer): floor.measuredWith "10.13" is not semver`},
		{"preset names an unknown feature", consumerOffs, "{identity.nope: available, identity.issuer: recommended, identity.did: recommended, data.scorpio: not-offered,", `roles[0] (consumer): feature "identity.nope" is not in the catalogue`},
		{"preset offer unknown", consumerOffs, "{identity.issuer: maybe, identity.did: recommended, data.scorpio: not-offered,", `roles[0] (consumer): feature identity.issuer: offer "maybe" is unknown`},
		{"preset misses a feature", consumerOffs, "{identity.issuer: recommended, identity.did: recommended,", "roles[0] (consumer): feature data.scorpio is missing"},
		{"preset offers another chart's feature", "obs.metrics: available, ta.registry: not-offered}", "obs.metrics: available, ta.registry: available}", "roles[0] (consumer): offers ta.registry of chart trust-anchor, want only features of chart data-space-connector"},
		{"operator offers a dsc feature", "{identity.issuer: not-offered,", "{identity.issuer: available,", "roles[3] (operator): offers identity.issuer of chart data-space-connector, want only features of chart trust-anchor"},
		{"custom recommends", customOffs, "{identity.issuer: recommended, identity.did: available,", "roles[4] (custom): recommends identity.issuer; custom must recommend nothing"},
		{"custom requires", customOffs, "{identity.issuer: required, identity.did: available,", "roles[4] (custom): recommends identity.issuer; custom must recommend nothing"},
		{"required requires available", "identity.did: recommended, data.scorpio: recommended", "identity.did: available, data.scorpio: required", "roles[1] (provider): recommends data.scorpio but not its requirement identity.did"},
		{"recommended requires available", "identity.did: recommended, data.scorpio: recommended", "identity.did: available, data.scorpio: recommended", "roles[1] (provider): recommends data.scorpio but not its requirement identity.did"},
		{"available requires not offered", customOffs, "{identity.issuer: available, identity.did: not-offered,", "roles[4] (custom): offers data.scorpio but not its requirement identity.did"},
		{"roles without features", "", head + "roles: [{id: consumer}]\n", "roles need features"},
		{"missing role", "", head + oneFeature + "roles: [{id: consumer}]\n", "roles are [consumer], want"},
		// roleMatrix
		{"matrix names an unknown feature", "DID: identity.did", "DID: identity.nope", `roleMatrix.components["DID"]: "identity.nope" is not in the catalogue`},
		{"matrix row is a component and infrastructure", "infrastructure: [PostgreSQL]", "infrastructure: [PostgreSQL, DID]", `roleMatrix.infrastructure[1]: "DID" is also a component`},
		{"matrix without roles", "", head + oneFeature + "roleMatrix: {infrastructure: [PostgreSQL]}\n", "roleMatrix needs roles"},
		// recognize rules at stage features
		{"feature rule names no catalogue id", "answer: dsp.rainbow.enabled", "answer: dsp.edc.enabled", `recognize[2]: answer "dsp.edc.enabled" is not <catalogue id>.enabled`},
		{"feature rule answer without suffix", "answer: dsp.rainbow.enabled", "answer: dsp.rainbow", `recognize[2]: answer "dsp.rainbow" is not <catalogue id>.enabled`},
		{"feature rule is a value", "answer: dsp.rainbow.enabled, stage: features, kind: toggle", "answer: dsp.rainbow.enabled, stage: features, kind: value", "recognize[2]: kind value at stage features, want toggle"},
		{"feature rule off its renders", "{path: rainbow.enabled, answer: dsp.rainbow.enabled", "{path: rainbow.image, answer: dsp.rainbow.enabled", "recognize[2]: path rainbow.image is not a render path of feature dsp.rainbow"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fsys := catalogueFS(t, tc.old, tc.new)
			if tc.old == "" {
				// A whole catalogue fixture of its own leaves the bodies of the second chart without a catalogue.
				fsys = fstest.MapFS{fixtureFile: {Data: []byte(tc.new)}}
			}
			_, err := Versions(fsys)
			if err == nil || !strings.Contains(err.Error(), fixtureFile) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to name %s and mention %q", err, fixtureFile, tc.wantErr)
			}
		})
	}
}

func TestFeatureConsequence(t *testing.T) {
	const old = "summary: Publish a DID, "
	tests := []struct {
		name, consequence string
		want, wantErr     string
	}{
		{"decoded", "consequence: No DID document, ", "No DID document", ""},
		{"empty is accepted", "", "", ""},
		{"blank is refused", "consequence: ' ', ", "", "features[1] (identity.did): consequence is blank"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Versions(catalogueFS(t, old, old+tc.consequence))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			b := got[slices.IndexFunc(got, func(b Bundle) bool { return b.Chart == chart })]
			if c := b.Features[1].Consequence; c != tc.want {
				t.Errorf("consequence = %q, want %q", c, tc.want)
			}
		})
	}
}

// TestShippedRecommendedHaveConsequence keeps a consequence on every feature a shipped role recommends.
func TestShippedRecommendedHaveConsequence(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got {
		recommended := map[string]bool{}
		for _, r := range b.Roles {
			for id, offer := range r.Features {
				if offer.Recommends() {
					recommended[id] = true
				}
			}
		}
		for _, f := range b.Features {
			if recommended[f.ID] && strings.TrimSpace(f.Consequence) == "" {
				t.Errorf("%s %s: feature %s is recommended but has no consequence", b.Chart, b.Version, f.ID)
			}
		}
	}
}

// TestShippedFeatureDocsExist checks every shipped feature's docs path, without its #anchor, against the repo.
func TestShippedFeatureDocsExist(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got {
		for _, f := range b.Features {
			if f.Docs == "" {
				continue
			}
			file, _, _ := strings.Cut(f.Docs, "#")
			if _, err := os.Stat(path.Join(repoRoot, file)); err != nil {
				t.Errorf("%s %s: feature %s: docs %q: %v", b.Chart, b.Version, f.ID, f.Docs, err)
			}
		}
	}
}

func TestCatalogueRoleChartNotShipped(t *testing.T) {
	fsys := catalogueFS(t, "", "")
	delete(fsys, trustAnchorFixture)
	const want = fixtureFile + `: roles[3] (operator): chart "trust-anchor" has no shipped bundle`
	if _, err := Versions(fsys); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to mention %q", err, want)
	}
}

func TestCatalogueSharedKeys(t *testing.T) {
	if _, err := Versions(catalogueFS(t, "keys: [did]", "keys: [did, keycloak.realm]")); err != nil {
		t.Errorf("a key shared with another feature must be valid: %v", err)
	}
}

// TestFeatureBodies refuses a malformed body in a bundle without roles (ADR 0048).
func TestFeatureBodies(t *testing.T) {
	const body = "{id: ta.registry, keys: [trusted-issuers-list]"
	tests := []struct {
		name, old, new string
		wantFile       string
		wantErr        string
	}{
		{"unknown id", "{id: ta.registry,", "{id: ta.nope,", trustAnchorFixture, "features[0] (ta.nope): names no feature of the catalogue data-space-connector 1.0.0"},
		{"catalogue field", body, "{id: ta.registry, title: Registry, keys: [trusted-issuers-list]", trustAnchorFixture, "features[0] (ta.registry): title belongs in the catalogue"},
		{"chart field", body, "{id: ta.registry, chart: trust-anchor, keys: [trusted-issuers-list]", trustAnchorFixture, "features[0] (ta.registry): chart belongs in the catalogue"},
		{"duplicate", "features:\n", "features:\n  - {id: ta.registry}\n", trustAnchorFixture, `features[1]: id "ta.registry" is already used by features[0]`},
		{"key outside its chart's topLevelKeys", "keys: [trusted-issuers-list]", "keys: [trusted-issuers-list, did]", trustAnchorFixture, `features[0] (ta.registry): keys[1]: "did" is not in topLevelKeys of trust-anchor 0.1.0`},
		{"requires unknown", body, body + ", requires: [ta.nope]", trustAnchorFixture, `features[0] (ta.registry): requires "ta.nope", which is not in the catalogue`},
		{"merged requirement not offered", body, body + ", requires: [identity.did]", fixtureFile, "roles[3] (operator): recommends ta.registry but not its requirement identity.did (with the bodies of trust-anchor 0.1.0)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fsys := catalogueFS(t, "", "")
			replaceIn(t, fsys, trustAnchorFixture, tc.old, tc.new)
			_, err := Versions(fsys)
			if err == nil || !strings.Contains(err.Error(), tc.wantFile) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to name %s and mention %q", err, tc.wantFile, tc.wantErr)
			}
		})
	}
}

// TestMergedCatalogue pins the catalogue each target sees: the trust-anchor target gets the bodies of its own bundle.
func TestMergedCatalogue(t *testing.T) {
	bundles, err := Versions(catalogueFS(t, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, chart, version string
		wantKeys             []string
		wantRenders          int
	}{
		{"own chart keeps the bare entry", chart, "1.0.0", nil, 0},
		{"target with bodies", trustAnchor, "0.1.0", []string{"trusted-issuers-list"}, 1},
		{"empty version is the latest", trustAnchor, "", []string{"trusted-issuers-list"}, 1},
		{"unshipped version takes the latest's bodies", trustAnchor, "9.9.9", []string{"trusted-issuers-list"}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cat, err := RoleCatalogue(bundles, tc.chart, tc.version)
			if err != nil {
				t.Fatal(err)
			}
			f := cat.Features[slices.IndexFunc(cat.Features, func(f Feature) bool { return f.ID == "ta.registry" })]
			if !slices.Equal(f.Keys, tc.wantKeys) || len(f.Renders) != tc.wantRenders || f.Title != "Registry" || f.Chart != trustAnchor {
				t.Errorf("ta.registry = %+v, want keys %v, %d renders, the catalogue's title and chart", f, tc.wantKeys, tc.wantRenders)
			}
		})
	}
}

func TestRoleCatalogue(t *testing.T) {
	roles := []Role{{ID: RoleConsumer}}
	dsc := Bundle{Chart: chart, Version: "10.16.0", Latest: true, Roles: roles}
	dscOld := Bundle{Chart: chart, Version: "10.15.0", Roles: roles}
	dscBare := Bundle{Chart: chart, Version: "10.16.0", Latest: true}
	rc := Bundle{Chart: chart, Version: "10.17.0-rc1", Roles: roles}
	ta := Bundle{Chart: trustAnchor, Version: "1.3.6", Latest: true}
	taRoles := Bundle{Chart: trustAnchor, Version: "1.3.6", Latest: true, Roles: roles}
	tests := []struct {
		name           string
		bundles        []Bundle
		chart, version string
		want           Bundle
		wantErr        error
	}{
		{"own bundle", []Bundle{dsc, dscOld, ta}, chart, "10.15.0", dscOld, nil},
		{"empty version is the chart's latest", []Bundle{dsc, dscOld, ta}, chart, "", dsc, nil},
		{"fallback to the latest bundle with roles", []Bundle{dsc, dscOld, ta}, trustAnchor, "1.3.6", dsc, nil},
		{"fallback for an empty version", []Bundle{dsc, dscOld, ta}, trustAnchor, "", dsc, nil},
		{"unknown version falls back", []Bundle{dsc, ta}, chart, "9.0.0", dsc, nil},
		{"a newer rc is not the fallback", []Bundle{rc, dsc, ta}, trustAnchor, "1.3.6", dsc, nil},
		{"the rc is the fallback when no latest has roles", []Bundle{rc, dscBare, ta}, trustAnchor, "1.3.6", rc, nil},
		{"the highest latest with roles wins", []Bundle{taRoles, dsc}, "other", "1.0.0", dsc, nil},
		{"no bundle declares roles", []Bundle{dscBare, ta}, trustAnchor, "1.3.6", Bundle{}, ErrNoRoles},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := RoleCatalogue(tc.bundles, tc.chart, tc.version)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("RoleCatalogue = %s %s, want %s %s", got.Chart, got.Version, tc.want.Chart, tc.want.Version)
			}
		})
	}
}

const (
	rendersFixture = "testdata/catalogue/renders.yaml"
	rendersInvalid = "testdata/catalogue/renders-invalid.yaml"
)

// TestRenderCollisions pins the two overlaps a mode target may have with a feature render, and refuses any other.
func TestRenderCollisions(t *testing.T) {
	b := loadFixture(t, rendersFixture)
	if got := b.Features[1].Renders[0]; got.Value != true || got.Off != false || !got.RendersOff() {
		t.Errorf("tracing renders[0] = %+v, want value true, off false, whenDisabled render", got)
	}
	testOverrides(t, rendersFixture, rendersInvalid)
}

func TestOfferRecommends(t *testing.T) {
	tests := []struct {
		offer Offer
		want  bool
	}{
		{OfferRequired, true},
		{OfferRecommended, true},
		{OfferAvailable, false},
		{OfferNotOffered, false},
	}
	for _, tc := range tests {
		t.Run(string(tc.offer), func(t *testing.T) {
			if got := tc.offer.Recommends(); got != tc.want {
				t.Errorf("%s.Recommends() = %v, want %v", tc.offer, got, tc.want)
			}
		})
	}
}
