package nextsteps

import (
	"bytes"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/prerequisites"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

var update = flag.Bool("update", false, "rewrite the golden file")

const (
	dscChart       = "data-space-connector"
	dscVersion     = "10.16.0"
	dscChartRef    = "oci://quay.io/fiware/helm-charts/" + dscChart
	taChart        = "trust-anchor"
	taVersion      = "1.3.6"
	namespace      = "provider"
	release        = "provider"
	toolVersion    = "1.2.3"
	profileName    = "provider.dscprofile.yaml"
	valuesFile     = "provider.yaml"
	providerFile   = "../render/testdata/provider.dscprofile.yaml"
	goldenFile     = "testdata/provider.NEXT_STEPS.md"
	certManager    = "certManager"
	consentFeature = "consent.authority"
	// sentinelFormat replaces every guarded leaf, so a leak of any secret value is found by its text.
	sentinelFormat = "guarded-secret-value-%d"
)

func shipped(t *testing.T) []model.Bundle {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	return bs
}

func bundleOf(t *testing.T, bs []model.Bundle, chart, version string) model.Bundle {
	t.Helper()
	for _, b := range bs {
		if b.Chart == chart && b.Version == version {
			return b
		}
	}
	t.Fatalf("no embedded %s %s bundle", chart, version)
	return model.Bundle{}
}

// input builds Render's input along the server's path: render, compose over an empty layer, coalesce.
func input(t *testing.T, bs []model.Bundle, p profile.Profile, scan *cluster.Result) Input {
	t.Helper()
	b := bundleOf(t, bs, p.Model.Chart, p.Model.Version)
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	layer := overrides.Empty(b.Guard())
	tree, err := render.Render(b, p, render.Options{Overrides: layer.Result(), Catalogue: cat})
	if err != nil {
		t.Fatal(err)
	}
	composed, err := overrides.Compose(layer, tree)
	if err != nil {
		t.Fatal(err)
	}
	chart, err := model.ChartCopy(bundles.FS, b.Version)
	if err != nil {
		t.Fatal(err)
	}
	values, err := validate.Coalesced(chart, composed.Bytes, layer.Root())
	if err != nil {
		t.Fatal(err)
	}
	return Input{Bundle: b, Catalogue: cat, Profile: p, ProfileName: "/home/me/" + profileName,
		ValuesFile: "/home/me/" + valuesFile, Values: values, Scan: scan, ToolVersion: toolVersion}
}

func mustRender(t *testing.T, in Input) string {
	t.Helper()
	out, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func providerProfile(t *testing.T) profile.Profile {
	t.Helper()
	p, err := profile.ReadFile(providerFile)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func dscProfile(infra map[string]profile.InfraChoice) profile.Profile {
	return profile.Profile{
		Model:          profile.ModelRef{Chart: dscChart, Version: dscVersion},
		Target:         profile.Target{Namespace: namespace, ReleaseName: release, Chart: dscChart},
		Answers:        map[string]any{"domain.base": "example.org"},
		Infrastructure: infra,
	}
}

// operatorProfile is a trust-anchor Operator profile with the consent authority on and its signing key not generated,
// so it needs one Secret the user creates and one the chart creates.
func operatorProfile(t *testing.T) profile.Profile {
	t.Helper()
	bs := shipped(t)
	p := profile.Profile{
		Model:  profile.ModelRef{Chart: taChart, Version: taVersion},
		Target: profile.Target{Chart: taChart, Namespace: taChart},
	}
	p, _, _, err := p.ApplyPreset(bs, model.RoleOperator, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p, _, err = p.ToggleFeature(bs, consentFeature, true, true, nil); err != nil {
		t.Fatal(err)
	}
	p.Answers = map[string]any{consentFeature + ".generateSigningKey": false}
	return p
}

func dependency(t *testing.T, b model.Bundle, id string) model.Dependency {
	t.Helper()
	i := slices.IndexFunc(b.Infrastructure, func(d model.Dependency) bool { return d.ID == id })
	if i < 0 || b.Infrastructure[i].Detect == nil || b.Infrastructure[i].Install == nil {
		t.Fatalf("no detected, installable dependency %s", id)
	}
	return b.Infrastructure[i]
}

func TestInstallCommand(t *testing.T) {
	bundle := model.Bundle{Chart: dscChart, Version: dscVersion, Revision: 1, ChartRef: dscChartRef}
	full := profile.Target{Namespace: namespace, ReleaseName: release, ChartVersion: dscVersion}
	tests := []struct {
		name       string
		chartRef   string
		target     profile.Target
		valuesFile string
		want       string
	}{
		{"full target", dscChartRef, full, "/out/" + valuesFile,
			"helm upgrade --install provider " + dscChartRef + " --version 10.16.0 -n provider --create-namespace -f provider.yaml"},
		{"empty target", dscChartRef, profile.Target{}, "values.yaml",
			"helm upgrade --install <release> " + dscChartRef + " --version <chartVersion> -n " + model.NamespacePlaceholder +
				" --create-namespace -f values.yaml"},
		{"no chartRef", "", full, "values.yaml",
			"helm upgrade --install provider <chart> --version 10.16.0 -n provider --create-namespace -f values.yaml"},
		{"values file with a space", dscChartRef, full, "/out/my values.yaml",
			"helm upgrade --install provider " + dscChartRef + " --version 10.16.0 -n provider --create-namespace -f 'my values.yaml'"},
		{"values file with shell syntax", dscChartRef, full, "a;$(rm -rf x).yaml",
			"helm upgrade --install provider " + dscChartRef + " --version 10.16.0 -n provider --create-namespace -f 'a;$(rm -rf x).yaml'"},
		{"values file with a quote", dscChartRef, full, "it's.yaml",
			"helm upgrade --install provider " + dscChartRef + ` --version 10.16.0 -n provider --create-namespace -f 'it'\''s.yaml'`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := bundle
			b.ChartRef = tc.chartRef
			got := mustRender(t, Input{Bundle: b, Catalogue: b, Profile: profile.Profile{Target: tc.target},
				ProfileName: profileName, ValuesFile: tc.valuesFile})
			want := RunFrom + "\n\n" + shellFence + "\n" + tc.want + "\n" + codeFence + "\n"
			if !strings.HasSuffix(got, want) {
				t.Errorf("output ends\n%s\nwant it to end\n%s", tail(got), want)
			}
		})
	}
}

func TestReasonText(t *testing.T) {
	for _, r := range []prerequisites.Reason{prerequisites.ReasonNotScanned, prerequisites.ReasonNotFound,
		prerequisites.ReasonNoController, prerequisites.ReasonOwnRelease, prerequisites.ReasonUnknown} {
		if reasons[r] == "" {
			t.Errorf("reason %q has no text", r)
		}
	}
	if got, want := reasonText("added-later"), reasons[prerequisites.ReasonUnknown]; got != want {
		t.Errorf("reasonText of an unlisted Reason = %q, want %q", got, want)
	}
}

func TestSections(t *testing.T) {
	bs := shipped(t)
	dsc := bundleOf(t, bs, dscChart, dscVersion)
	cm := dependency(t, dsc, certManager)
	cmCluster := map[string]profile.InfraChoice{certManager: {Mode: model.ModeCluster, Answers: map[string]any{"issuer": "ca"}}}
	scan := func(items ...cluster.Finding) *cluster.Result {
		status := cluster.StatusNotFound
		if len(items) > 0 {
			status = cluster.StatusFound
		}
		return &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{{ID: cm.Detect.Probe, Status: status, Items: items}}}
	}
	cmSection := func(reason string) []string {
		return append([]string{"### " + cm.Title + "\n\n" + reason + "\n"}, cm.Install.Commands(namespace)...)
	}
	tests := []struct {
		name    string
		profile func(t *testing.T) profile.Profile
		scan    *cluster.Result
		want    []string
		absent  []string
	}{
		{"no Secrets", func(*testing.T) profile.Profile { return dscProfile(nil) }, nil,
			[]string{noSecrets, noPrereqs}, []string{secretsTableHead, titleChartSecrets}},
		{"external dependency's Secret", func(*testing.T) profile.Profile {
			return dscProfile(map[string]profile.InfraChoice{"vault": {Mode: model.ModeExternal,
				Answers: map[string]any{"address": "https://vault.example.org", "secret": "vault-token"}}})
		}, nil, []string{introSecrets, secretsTableHead, "| provider | `vault-token` | `token` | "},
			[]string{noSecrets, titleChartSecrets}},
		{"user- and chart-created Secrets", operatorProfile, nil,
			[]string{secretsTableHead, "| trust-anchor | `consent-manager-signing-keys` | `signing-key.jwk` | ",
				titleChartSecrets + "\n\n" + introChartSecrets + "\n\n" + chartSecretsTableHead,
				"| trust-anchor | `consent-manager-env` | `DB_USER`, `DB_PASSWORD`, `LOG_PSEUDONYM_KEY`, " +
					"`ERASURE_VERIFICATION_SECRET` | " + model.SecretRotationNever + " | "},
			[]string{noSecrets}},
		{"cluster dependency, no scan", func(*testing.T) profile.Profile { return dscProfile(cmCluster) }, nil,
			append(cmSection(reasons[prerequisites.ReasonNotScanned]), introPrereqs), []string{noPrereqs}},
		{"cluster dependency missing", func(*testing.T) profile.Profile { return dscProfile(cmCluster) }, scan(),
			cmSection(reasons[prerequisites.ReasonNotFound]), []string{noPrereqs}},
		{"cluster dependency installed", func(*testing.T) profile.Profile { return dscProfile(cmCluster) },
			scan(cluster.Finding{Kind: cluster.KindController, Name: "cert-manager", Namespace: certManager}),
			[]string{noPrereqs}, []string{"### " + cm.Title}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := mustRender(t, input(t, bs, tc.profile(t), tc.scan))
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("output lacks %q:\n%s", w, got)
				}
			}
			for _, a := range tc.absent {
				if strings.Contains(got, a) {
					t.Errorf("output holds %q:\n%s", a, got)
				}
			}
		})
	}
}

func TestMarker(t *testing.T) {
	got := mustRender(t, input(t, shipped(t), providerProfile(t), nil))
	first, _, _ := strings.Cut(got, "\n")
	if want := "<!-- dsc-config:next-steps " + profileName + " -->"; first != want || Marker(profileName) != want {
		t.Errorf("first line %q, Marker %q, want %q", first, Marker(profileName), want)
	}
}

// TestDeterministic renders the provider example from two profiles whose maps were built in opposite key orders.
func TestDeterministic(t *testing.T) {
	bs := shipped(t)
	p := providerProfile(t)
	rebuilt := p
	rebuilt.Answers = make(map[string]any, len(p.Answers))
	for _, k := range slices.Backward(slices.Sorted(maps.Keys(p.Answers))) {
		rebuilt.Answers[k] = p.Answers[k]
	}
	rebuilt.Infrastructure = make(map[string]profile.InfraChoice, len(p.Infrastructure))
	for _, k := range slices.Backward(slices.Sorted(maps.Keys(p.Infrastructure))) {
		rebuilt.Infrastructure[k] = p.Infrastructure[k]
	}
	first := mustRender(t, input(t, bs, p, nil))
	if second := mustRender(t, input(t, bs, rebuilt, nil)); first != second {
		t.Errorf("two runs differ:\n%s\n---\n%s", first, second)
	}
}

// TestNoSecretValue replaces every leaf the bundle Guard refuses in the provider example's values with a sentinel and
// asserts none is written.
func TestNoSecretValue(t *testing.T) {
	in := input(t, shipped(t), providerProfile(t), nil)
	var sentinels []string
	in.Values = replaceGuarded(in.Values, nil, in.Bundle.Guard(), &sentinels)
	if len(sentinels) == 0 {
		t.Fatal("no guarded leaf in the values; the test checks nothing")
	}
	got := mustRender(t, in)
	for _, s := range sentinels {
		if strings.Contains(got, s) {
			t.Errorf("output holds the guarded value %q", s)
		}
	}
}

// replaceGuarded returns v with each scalar leaf at a path guard refuses replaced by a new sentinel.
func replaceGuarded(v any, at roundtrip.Path, guard model.Guard, sentinels *[]string) any {
	switch n := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(n))
		for k, c := range n {
			out[k] = replaceGuarded(c, append(slices.Clone(at), roundtrip.Key(k)), guard, sentinels)
		}
		return out
	case []any:
		out := make([]any, len(n))
		for i, c := range n {
			out[i] = replaceGuarded(c, append(slices.Clone(at), roundtrip.Index(i)), guard, sentinels)
		}
		return out
	}
	if !guard.Refuses(at) {
		return v
	}
	s := fmt.Sprintf(sentinelFormat, len(*sentinels))
	*sentinels = append(*sentinels, s)
	return s
}

func TestGolden(t *testing.T) {
	got, err := Render(input(t, shipped(t), providerProfile(t), nil))
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(goldenFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("output differs from %s (rerun with -update):\n%s", goldenFile, got)
	}
}

// tail is the last lines of s, enough to show the install section.
func tail(s string) string {
	const shown = 6
	ls := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	return strings.Join(ls[max(0, len(ls)-shown):], "\n")
}
