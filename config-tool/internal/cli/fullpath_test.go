package cli

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	repoRoot = "../../../"
	// fullPathDomain is the base domain k3s/trust-anchor.yaml derives its hosts from.
	fullPathDomain    = "127.0.0.1.nip.io"
	fullPathOutput    = "values.yaml"
	fullPathProfile   = "values" + profile.FileSuffix
	fullPathNamespace = "fullpath"
	consentAuthority  = "consent.authority"
)

// fullPathCase is one reference values file, the chart load must detect in it, an answer it must back-derive and
// the role it is generated with. answers and infrastructure are what the file implies but load does not back-derive:
// Stage 4 modes are never taken from a loaded file, and credential types are data space facts. toggles are features
// switched after the preset; rendered are leaves the render must write, proving those features reached it.
type fullPathCase struct {
	name           string
	values         string
	chart          string
	role           string
	answer         string
	answerValue    string
	answers        map[string]any
	infrastructure map[string]profile.InfraChoice
	toggles        map[string]bool
	rendered       []string
}

// clusterTrustAnchor is the Stage 4 of k3s/trust-anchor.yaml: the operators release's cert-manager and PostgreSQL.
var clusterTrustAnchor = map[string]profile.InfraChoice{"certManager": clusterCertManager, "postgres": {Mode: model.ModeCluster}}

// clusterCertManager is the k3s files' cert-manager: the operators release's, with its selfsigned-issuer.
var clusterCertManager = profile.InfraChoice{Mode: model.ModeCluster, Answers: map[string]any{"issuer": "selfsigned-issuer"}}

// renderCLI saves p to dir and renders it through renderOutput, the path generate takes, so ownership settling, the
// L2 rules and the schema check all run. Reopening must load the profile's source without a warning.
func renderCLI(t *testing.T, shipped []model.Bundle, b model.Bundle, p profile.Profile, dir string) rendering {
	t.Helper()
	cat, err := profile.CatalogueBundle(shipped, p.Model, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cat.Chart != b.Chart || cat.Version != b.Version {
		p.Catalogue = &profile.ModelRef{Chart: cat.Chart, Version: cat.Version, Revision: cat.Revision}
	}
	path := filepath.Join(dir, fullPathProfile)
	if err := profile.WriteFile(path, p, true); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	ro, err := renderOutput(&stderr, path, bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	if stderr.Len() > 0 {
		t.Fatalf("reopening the profile warns: %s", stderr.String())
	}
	return ro
}

// writeSource writes src to dir as name and points p's source at it, as saving after a load does.
func writeSource(t *testing.T, p *profile.Profile, dir, name string, src []byte, res *load.Result) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), src, roundtrip.ValuesFileMode); err != nil {
		t.Fatal(err)
	}
	p.Source = &profile.Source{File: name, Root: res.Root.String(), SHA256: res.Report.SHA256}
}

// loadValues loads src as the GUI's load does: no chart, version or root given, so all three are detected.
func loadValues(t *testing.T, shipped []model.Bundle, name string, src []byte) *load.Result {
	t.Helper()
	res, err := load.Load(src, name, shipped, load.Options{})
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	return res
}

// topLevelKeys are the keys of the chart's own values.yaml.
func topLevelKeys(t *testing.T, chart string) map[string]bool {
	t.Helper()
	src, err := os.ReadFile(repoRoot + "charts/" + chart + "/values.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(src, &m); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for k := range m {
		keys[k] = true
	}
	return keys
}

// TestFullPath takes each reference file through load and back-derivation, then saves the profile and renders it
// through generate's own path (settle, render, L2 rules, compose, schema check), which must not block. Generating
// again over the generated file must reproduce it byte for byte.
func TestFullPath(t *testing.T) {
	shipped, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	cases := []fullPathCase{
		{name: "provider", values: repoRoot + "k3s/provider.yaml", chart: "data-space-connector", role: model.RoleProvider,
			answer: "did.value", answerValue: "did:web:mp-operations.org",
			// k3s/provider.yaml's data-service row asks for a UserCredential.
			answers: map[string]any{"dataspace.credentialTypes": []any{
				map[string]any{model.CredentialTypeKey: "UserCredential"},
			}},
			// The operators release's PostgreSQL (with PostGIS for Scorpio) and MongoDB operators, as in provider.dscprofile.yaml.
			infrastructure: map[string]profile.InfraChoice{
				"certManager": clusterCertManager,
				"postgres":    {Mode: model.ModeCluster, Answers: map[string]any{"clusterPostgis": "yes"}},
				"mongo":       {Mode: model.ModeCluster},
			}},
		{name: "trust-anchor", values: repoRoot + "k3s/trust-anchor.yaml", chart: "trust-anchor", role: model.RoleOperator,
			answer: "domain.base", answerValue: fullPathDomain, infrastructure: clusterTrustAnchor},
		// The consent authority with only its required answers and the CA, so its rules, the class-A secrets and the
		// consent-manager/consent-facade keys go through L2 and the trust-anchor schema.
		{name: "trust-anchor-consent", values: repoRoot + "k3s/trust-anchor.yaml", chart: "trust-anchor",
			role: model.RoleOperator, answer: "domain.base", answerValue: fullPathDomain, infrastructure: clusterTrustAnchor,
			toggles: map[string]bool{consentAuthority: true},
			answers: map[string]any{
				consentAuthority + ".issuer":                   "https://verifier." + fullPathDomain,
				consentAuthority + ".discoveryUrl":             "https://verifier." + fullPathDomain + "/services/consent-manager/.well-known/openid-configuration",
				consentAuthority + ".holderDid":                "did:web:authority." + fullPathDomain,
				consentAuthority + ".signingKeySecret":         "authority-tls",
				consentAuthority + ".operatorCredentialSecret": "vc-operator-credential",
				"ca.privateSecret":                             "authority-ca",
			},
			rendered: []string{
				"consent-manager.identityProviders.primary.issuer",
				"consent-facade.oid4vp.enabled",
				"consent-facade.oid4vp.credentials[0].secretName",
				"consent-facade.truststore.caSecret.name",
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src, err := os.ReadFile(c.values)
			if err != nil {
				t.Fatal(err)
			}
			res := loadValues(t, shipped, filepath.Base(c.values), src)
			rep := res.Report
			if rep.Chart != c.chart {
				t.Fatalf("detected chart %q, want %q (%s)", rep.Chart, c.chart, rep.ChartNote)
			}
			i := slices.IndexFunc(shipped, func(b model.Bundle) bool { return b.Chart == rep.Chart && b.Version == rep.ChartVersion })
			if i < 0 {
				t.Fatalf("no bundle %s@%s", rep.Chart, rep.ChartVersion)
			}
			b := shipped[i]

			// Only a tool marker or a keyed list element makes a leaf owned, so trust-anchor.yaml, which has neither, has none.
			if rep.Counts.Recognized == 0 || rep.Counts.Unknown == 0 {
				t.Errorf("counts %+v: want recognized and unknown leaves", rep.Counts)
			}
			keys := topLevelKeys(t, c.chart)
			for _, e := range slices.Concat(rep.Owned, rep.Recognized) {
				p, err := roundtrip.ParsePath(e.Path)
				if err != nil {
					t.Fatal(err)
				}
				if top, _ := p[len(res.Root)].Key(); !keys[top] {
					t.Errorf("%s is classified for %s, which has no key %q", e.Path, c.chart, top)
				}
			}

			p := profile.Profile{
				Format: profile.FormatVersion,
				Model:  profile.ModelRef{Chart: b.Chart, Version: b.Version, Revision: b.Revision},
				Target: profile.Target{Type: profile.TargetFile, Namespace: fullPathNamespace, ReleaseName: c.role,
					Chart: b.Chart, ChartVersion: b.Version, Environment: profile.EnvDevelopment},
				Answers: load.SeedAnswers(rep, nil),
				Secrets: map[string]profile.SecretRef{},
			}
			if got := p.Answers[c.answer]; got != c.answerValue {
				t.Errorf("back-derived %s = %v, want %s", c.answer, got, c.answerValue)
			}
			if p, _, _, err = p.ApplyPreset(shipped, c.role, nil); err != nil {
				t.Fatal(err)
			}
			if p.Model.Chart != c.chart {
				t.Fatalf("the %s preset moved the profile to %s", c.role, p.Model.Chart)
			}
			for id, on := range c.toggles {
				if p, _, err = p.ToggleFeature(shipped, id, on, true, nil); err != nil {
					t.Fatalf("ToggleFeature(%s, %t): %v", id, on, err)
				}
			}
			maps.Copy(p.Answers, c.answers)
			p.Infrastructure = c.infrastructure

			dir := t.TempDir()
			writeSource(t, &p, dir, filepath.Base(c.values), src, res)
			first := renderCLI(t, shipped, b, p, dir)
			if check.Blocking(first.findings) {
				t.Errorf("generate refuses the profile: %+v", first.findings)
			}
			for _, want := range c.rendered {
				if !slices.ContainsFunc(first.tree.Leaves, func(l render.Leaf) bool { return l.Path.String() == want }) {
					t.Errorf("the render writes no %s", want)
				}
			}
			if doc, err := roundtrip.Parse(first.values); err != nil {
				t.Fatal(err)
			} else if again, err := doc.Write(); err != nil || !bytes.Equal(again, first.values) {
				t.Errorf("the generated file does not round-trip byte-faithfully: %v", err)
			}

			reloaded := loadValues(t, shipped, fullPathOutput, first.values)
			if reloaded.Report.Chart != c.chart {
				t.Fatalf("the generated file reloads as %q", reloaded.Report.Chart)
			}
			writeSource(t, &p, dir, fullPathOutput, first.values, reloaded)
			if second := renderCLI(t, shipped, b, p, dir); !bytes.Equal(second.values, first.values) {
				t.Errorf("generating over the generated file changes it:\n%s", lineDiff(first.values, second.values))
			}
		})
	}
}

// lineDiff lists the lines of got that want lacks, enough to locate a byte difference.
func lineDiff(want, got []byte) string {
	have := map[string]bool{}
	for _, l := range strings.Split(string(want), "\n") {
		have[l] = true
	}
	var out []string
	for _, l := range strings.Split(string(got), "\n") {
		if !have[l] {
			out = append(out, "+ "+l)
		}
	}
	return strings.Join(out, "\n")
}
