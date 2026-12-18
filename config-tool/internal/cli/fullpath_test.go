package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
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
)

// fullPathCase is one reference values file, the chart load must detect in it, an answer it must back-derive and
// the role it is generated with.
type fullPathCase struct {
	values      string
	chart       string
	role        string
	answer      string
	answerValue string
}

// generated is what one pass of the full path writes: the composed file and the findings validating it.
type generated struct {
	out      []byte
	findings []check.Finding
}

// generateOver renders p over res, composes the tree over res's overrides layer and validates the result.
func generateOver(t *testing.T, shipped []model.Bundle, b model.Bundle, p profile.Profile, res *load.Result) generated {
	t.Helper()
	cat, err := p.FeatureCatalogue(shipped)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := render.Render(b, p, render.Options{Overrides: res, Catalogue: cat})
	if err != nil {
		t.Fatal(err)
	}
	layer, err := overrides.FromLoad(res, b.Guard())
	if err != nil {
		t.Fatal(err)
	}
	chart, err := model.ChartCopy(bundles.FS, b.Version)
	if err != nil {
		t.Fatal(err)
	}
	composed, findings, err := overrides.Check(layer, tree, chart)
	if err != nil {
		t.Fatal(err)
	}
	return generated{out: composed.Bytes, findings: findings}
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

// TestFullPath takes each reference file through load, back-derivation, render, compose, validation and generate,
// then saves the profile, reopens it as the CLI does and requires the same bytes again.
func TestFullPath(t *testing.T) {
	shipped, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	cases := []fullPathCase{
		{values: repoRoot + "k3s/provider.yaml", chart: "data-space-connector", role: model.RoleProvider,
			answer: "did.value", answerValue: "did:web:mp-operations.org"},
		{values: repoRoot + "k3s/trust-anchor.yaml", chart: "trust-anchor", role: model.RoleOperator,
			answer: "domain.base", answerValue: fullPathDomain},
	}
	for _, c := range cases {
		t.Run(c.chart, func(t *testing.T) {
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

			first := generateOver(t, shipped, b, p, res)
			if check.Blocking(first.findings) {
				t.Errorf("validation blocks: %+v", first.findings)
			}
			if doc, err := roundtrip.Parse(first.out); err != nil {
				t.Fatal(err)
			} else if again, err := doc.Write(); err != nil || !bytes.Equal(again, first.out) {
				t.Errorf("the generated file does not round-trip byte-faithfully: %v", err)
			}

			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, fullPathOutput), first.out, 0o600); err != nil {
				t.Fatal(err)
			}
			reloaded := loadValues(t, shipped, fullPathOutput, first.out)
			if reloaded.Report.Chart != c.chart {
				t.Fatalf("the generated file reloads as %q", reloaded.Report.Chart)
			}
			if second := generateOver(t, shipped, b, p, reloaded); !bytes.Equal(second.out, first.out) {
				t.Errorf("generating over the generated file changes it:\n%s", lineDiff(first.out, second.out))
			}

			sum := sha256.Sum256(first.out)
			p.Source = &profile.Source{File: fullPathOutput, Root: reloaded.Root.String(), SHA256: hex.EncodeToString(sum[:])}
			if c, err := profile.CatalogueBundle(shipped, p.Model, nil); err == nil && (c.Chart != b.Chart || c.Version != b.Version) {
				p.Catalogue = &profile.ModelRef{Chart: c.Chart, Version: c.Version, Revision: c.Revision}
			}
			path := filepath.Join(dir, fullPathProfile)
			if err := profile.WriteFile(path, p, false); err != nil {
				t.Fatal(err)
			}
			reopened, rb, _, err := loadProfile(path, bundles.FS)
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			source := loadSource(&stderr, path, reopened, rb)
			if source == nil || stderr.Len() > 0 {
				t.Fatalf("reopening does not load the generated file: %s", stderr.String())
			}
			if third := generateOver(t, shipped, rb, reopened, source); !bytes.Equal(third.out, first.out) {
				t.Errorf("the reopened profile generates another file:\n%s", lineDiff(first.out, third.out))
			}
			if _, err := renderOutput(io.Discard, path, bundles.FS); err != nil {
				t.Errorf("the CLI cannot render the reopened profile: %v", err)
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
