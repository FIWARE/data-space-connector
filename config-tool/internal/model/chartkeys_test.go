package model

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"testing/fstest"

	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	chartsDir       = repoRoot + "/charts/"
	missingKeyError = "feature %s: chart key %s not in charts/%s; fix the path in model/<version>/bundle.yaml, or, if only a subchart's own values declare it, add a SubchartOnlyKeys row in internal/model/chartkeys.go"
)

func chartKeys(t *testing.T, chart string) *ChartKeys {
	t.Helper()
	k, err := ReadChartKeys(os.DirFS(chartsDir + chart))
	if err != nil {
		t.Fatalf("charts/%s: %v", chart, err)
	}
	return k
}

// TestChartKeysHas pins the resolution rule of ADR 0042, Decision 3, on the shipped charts.
func TestChartKeysHas(t *testing.T) {
	tests := []struct {
		name, chart, path string
		want              bool
	}{
		{"schema property", chart, "statusListServer.enabled", true},
		{"schema subtree", chart, "tracing", true},
		{"open subchart, in values.yaml", chart, "keycloak.realm.wallets", true},
		{"open subchart, condition only", chart, "fdsc-edc.enabled", true},
		{"open subchart, missing", chart, "keycloak.realm.nope", false},
		{"closed schema, missing", chart, "statusListServer.nope", false},
		{"unknown top-level key", chart, "nope", false},
		{"malformed path", chart, "a..b", false},
		{"no schema, in values.yaml", trustAnchor, "trusted-issuers-list.fullnameOverride", true},
		{"subchart-only key", trustAnchor, "trusted-issuers-list.ingress.til", false},
		{"no schema, condition only", trustAnchor, "consent-manager.enabled", true},
		{"no schema, missing", trustAnchor, "trusted-issuers-list.nope", false},
	}
	keys := map[string]*ChartKeys{chart: chartKeys(t, chart), trustAnchor: chartKeys(t, trustAnchor)}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := keys[tc.chart].Has(tc.path); got != tc.want {
				t.Errorf("charts/%s Has(%s) = %t, want %t", tc.chart, tc.path, got, tc.want)
			}
		})
	}
}

// TestChartKeysFixture covers what the shipped charts do not: list items, comma-separated conditions and aliases.
func TestChartKeysFixture(t *testing.T) {
	chart := fstest.MapFS{
		ChartSchemaFile: {Data: []byte(`{"properties": {
			"list": {"type": "array", "items": {"properties": {"name": {"type": "string"}}}},
			"open": {"additionalProperties": true, "properties": {"listed": {"type": "string"}}}}}`)},
		ChartValuesFile: {Data: []byte("base: &b {x: 1}\nopen:\n  extra: *b\n")},
		chartFile:       {Data: []byte("dependencies:\n  - {name: a, condition: 'a.enabled, open.sub.enabled'}\n")},
	}
	k, err := ReadChartKeys(chart)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		path string
		want bool
	}{
		{"list[0].name", true},
		{"list[0].nope", false},
		{"open.listed", true},
		{"open.extra.x", true},
		{"open.extra.y", false},
		{"open.sub", true},
		{"open.sub.enabled", true},
		{"open.sub.enabled.deeper", false},
		{"a.enabled", false},
	}
	for _, tc := range tests {
		if got := k.Has(tc.path); got != tc.want {
			t.Errorf("Has(%s) = %t, want %t", tc.path, got, tc.want)
		}
	}
	for path, want := range map[string]bool{"a.enabled": true, "open.sub.enabled": true, "open.sub": false, "open.listed": false} {
		if got := k.IsCondition(path); got != want {
			t.Errorf("IsCondition(%s) = %t, want %t", path, got, want)
		}
	}
}

func TestReadChartKeysErrors(t *testing.T) {
	tests := []struct {
		name  string
		chart fstest.MapFS
	}{
		{"no values.yaml", fstest.MapFS{chartFile: {Data: []byte("{}")}}},
		{"no Chart.yaml", fstest.MapFS{ChartValuesFile: {Data: []byte("{}")}}},
		{"bad schema", fstest.MapFS{ChartSchemaFile: {Data: []byte("{")}, ChartValuesFile: {Data: []byte("{}")},
			chartFile: {Data: []byte("{}")}}},
		{"bad condition", fstest.MapFS{ChartValuesFile: {Data: []byte("{}")},
			chartFile: {Data: []byte("dependencies: [{condition: 'a[x'}]")}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadChartKeys(tc.chart); err == nil {
				t.Error("err = nil, want one")
			}
		})
	}
}

// missingFeatureKeys returns one message per key, render, question render or secret path of features that its chart
// does not declare.
func missingFeatureKeys(t *testing.T, features []Feature, charts map[string]*ChartKeys) []string {
	t.Helper()
	var missing []string
	for _, f := range features {
		keys, ok := charts[f.Chart]
		if !ok {
			keys = chartKeys(t, f.Chart)
			charts[f.Chart] = keys
		}
		paths := slices.Clone(f.Keys)
		for _, r := range f.Renders {
			paths = append(paths, r.Path)
		}
		for _, q := range f.Questions {
			paths = append(paths, q.Paths()...)
		}
		for _, s := range f.Secrets {
			paths = append(paths, s.Paths()...)
		}
		for _, p := range paths {
			if keys.Has(p) || slices.ContainsFunc(SubchartOnlyKeys, func(s SubchartOnlyKey) bool { return s.Covers(f.Chart, p) }) {
				continue
			}
			missing = append(missing, fmt.Sprintf(missingKeyError, f.ID, p, f.Chart))
		}
	}
	return missing
}

// TestEmbeddedFeatureChartKeys checks every feature key, render and question render path of the latest bundles
// against the charts in this repository; an older bundle describes an older chart, which the repository no longer
// holds.
func TestEmbeddedFeatureChartKeys(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	charts := map[string]*ChartKeys{}
	for _, b := range got {
		if !b.Latest {
			continue
		}
		for _, m := range missingFeatureKeys(t, b.Features, charts) {
			t.Error(m)
		}
	}
}

// TestSubchartOnlyKeysNeeded keeps the table minimal: a row ChartKeys already resolves is stale.
func TestSubchartOnlyKeysNeeded(t *testing.T) {
	for _, s := range SubchartOnlyKeys {
		if chartKeys(t, s.Chart).Has(s.Path) {
			t.Errorf("SubchartOnlyKeys: %s (%s %s) is in charts/%s now; drop the row", s.Path, s.Subchart, s.Version, s.Chart)
		}
	}
}

// TestFeatureChartKeysMisspelled shows the failure a misspelled path gives.
func TestFeatureChartKeysMisspelled(t *testing.T) {
	features := []Feature{
		{ID: "data.scorpio", Chart: chart, Keys: []string{"scorpoi"}},
		{ID: "obs.tracing", Chart: chart, Keys: []string{"tracing"},
			Questions: []FeatureQuestion{{ID: "sampler", Renders: []string{"tracing.smapler"}}}},
		{ID: "ta.registry", Chart: trustAnchor, Keys: []string{"trusted-issuers-list"},
			Renders: []Render{{Path: "trusted-issuers-list.enabeld", Value: true}}},
		{ID: "consent.authority", Chart: trustAnchor, Keys: []string{"consent-facade.oid4vp"},
			Questions: []FeatureQuestion{{ID: "holderDid", Renders: []string{"consent-facade.oid4vp.holdr.id"}}}},
	}
	got := missingFeatureKeys(t, features, map[string]*ChartKeys{})
	want := []string{
		"feature data.scorpio: chart key scorpoi not in charts/data-space-connector; fix the path in model/<version>/bundle.yaml, or, if only a subchart's own values declare it, add a SubchartOnlyKeys row in internal/model/chartkeys.go",
		"feature obs.tracing: chart key tracing.smapler not in charts/data-space-connector; fix the path in model/<version>/bundle.yaml, or, if only a subchart's own values declare it, add a SubchartOnlyKeys row in internal/model/chartkeys.go",
		"feature ta.registry: chart key trusted-issuers-list.enabeld not in charts/trust-anchor; fix the path in model/<version>/bundle.yaml, or, if only a subchart's own values declare it, add a SubchartOnlyKeys row in internal/model/chartkeys.go",
		"feature consent.authority: chart key consent-facade.oid4vp.holdr.id not in charts/trust-anchor; fix the path in model/<version>/bundle.yaml, or, if only a subchart's own values declare it, add a SubchartOnlyKeys row in internal/model/chartkeys.go",
	}
	if !slices.Equal(got, want) {
		t.Errorf("missing = %q, want %q", got, want)
	}
}

// TestRegistrationSwitchChartKey checks that the latest bundles' verifier registration switch is a chart or subchart key.
func TestRegistrationSwitchChartKey(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got {
		c, ok := b.Services()
		if !b.Latest || !ok {
			continue
		}
		p := c.RegistrationSwitch.String()
		if !chartKeys(t, b.Chart).Has(p) && !slices.ContainsFunc(SubchartOnlyKeys, func(s SubchartOnlyKey) bool {
			return s.Chart == b.Chart && s.Path == p
		}) {
			t.Errorf("%s %s: registration.enabled %s is not a key of the chart", b.Chart, b.Version, p)
		}
	}
}

// TestTrustAnchorPathsDeclared checks every path the trust-anchor bundle writes or reads outside its features against
// the chart; a path below a SubchartOnlyKeys row counts as declared only when the row lists it as a leaf.
func TestTrustAnchorPathsDeclared(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	b := got[slices.IndexFunc(got, func(b Bundle) bool { return b.Chart == trustAnchor && b.Latest })]
	keys := chartKeys(t, trustAnchor)
	var paths []string
	for _, f := range b.CompiledFoundations() {
		for _, tg := range f.Targets {
			paths = append(paths, tg.Path.String())
		}
	}
	for _, r := range b.Recognize {
		paths = append(paths, r.Path)
	}
	for _, in := range b.Ingresses {
		paths = append(paths, in.Path)
	}
	if b.Resources != nil {
		for _, c := range b.Resources.Components {
			paths = append(paths, c.Path)
		}
	}
	if len(paths) == 0 {
		t.Fatal("no paths, want the hosts, ingresses and resources")
	}
	for _, p := range paths {
		if keys.Has(p) || slices.ContainsFunc(SubchartOnlyKeys, func(s SubchartOnlyKey) bool { return s.Covers(trustAnchor, p) }) {
			continue
		}
		t.Errorf("chart key %s not in charts/%s; fix the path in the bundle or add a SubchartOnlyKeys row", p, trustAnchor)
	}
}
