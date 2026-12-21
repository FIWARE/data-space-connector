package gate

import (
	"bufio"
	"bytes"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/helmrender"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	// requireHelmEnv turns the missing-chart and missing-subchart skips into failures (set in CI, as for the trial).
	requireHelmEnv   = "DSC_CONFIG_REQUIRE_HELM"
	requireHelmValue = "1"
	// chartDirEnvPrefix plus the chart name in upper snake case names the chart directory to render, e.g. the
	// pinned chart CI pulls; without it the chart of the checkout renders.
	chartDirEnvPrefix = "DSC_CONFIG_CHART_DIR_"
	// presetOutEnv names a directory TestPresetsRender writes each preset's composed values to, as <role>.yaml, so
	// CI can run dsc-config validate on one.
	presetOutEnv = "DSC_CONFIG_PRESET_OUT"
	// presetFileMode is the mode of a written preset values file.
	presetFileMode = 0o644
	// removedTemplate fails on a value the chart no longer reads under an open subchart key, so the schema passes it.
	removedTemplate = "templates/removed-values.yaml"
	// removedValues sets that value; removedFail is the text of the fail it trips, which locates its line.
	removedValues = "scorpio:\n  ccs: {}\n"
	removedFail   = `fail "scorpio.ccs`
	// presetTIR and presetCredential answer the data space questions the provider rules require; a user gives them too.
	presetTIR        = "https://tir." + testDomain + "/"
	presetCredential = "UserCredential"
)

// presetAnswers are the answers every preset gets besides Target; ApplyPreset drops those another chart does not declare.
var presetAnswers = map[string]any{"domain.base": testDomain, "dataspace.tirAddress": presetTIR,
	"dataspace.credentialTypes": []any{map[string]any{model.CredentialTypeKey: presetCredential}}}

// chartDirEnv is the variable naming the directory of chart, e.g. DSC_CONFIG_CHART_DIR_TRUST_ANCHOR.
func chartDirEnv(chart string) string {
	return chartDirEnvPrefix + strings.ToUpper(strings.ReplaceAll(chart, "-", "_"))
}

// requireHelm is whether the environment demands the render run against the pinned chart.
func requireHelm() bool { return os.Getenv(requireHelmEnv) == requireHelmValue }

// skipOrFail skips the test, or fails it when requireHelmEnv demands the render.
func skipOrFail(t *testing.T, reason string) {
	t.Helper()
	if requireHelm() {
		t.Fatalf("%s (%s=%s)", reason, requireHelmEnv, requireHelmValue)
	}
	t.Skip(reason)
}

// helmChartDir is the directory of chart the helm tests render: chartDirEnv when set, else the checkout's.
func helmChartDir(t *testing.T, chart string) string {
	t.Helper()
	if dir := os.Getenv(chartDirEnv(chart)); dir != "" {
		return dir
	}
	dir, err := helmrender.Locate(".", chart)
	if err != nil {
		skipOrFail(t, err.Error())
	}
	return dir
}

// TestPresetsRender renders every role preset with Target and presetAnswers through all three layers against the
// chart (ADR 0049): a preset with an error finding is a bundle bug. Under requireHelmEnv the chart must be the pinned one.
// With presetOutEnv set it writes each preset's composed values there.
func TestPresetsRender(t *testing.T) {
	for _, role := range model.KnownRoles {
		t.Run(role, func(t *testing.T) {
			in := presetInput(t, role, "")
			in.ChartDir = helmChartDir(t, in.Bundle.Chart)
			got := validateRendered(t, in)
			for _, f := range got.Findings {
				if f.Severity == model.SeverityError {
					t.Errorf("error finding %+v", f)
				}
			}
			if dir := os.Getenv(presetOutEnv); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, role+".yaml"), got.Values, presetFileMode); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// TestPresetRenderNamesTemplate pins that a value the schema passes but a template fails on comes back from L3 with
// that template and the line of its fail.
func TestPresetRenderNamesTemplate(t *testing.T) {
	in := presetInput(t, model.RoleProvider, removedValues)
	in.ChartDir = helmChartDir(t, in.Bundle.Chart)
	got := validateRendered(t, in)
	if i := slices.IndexFunc(got.Findings, func(f check.Finding) bool {
		return f.Layer == model.LayerSchema &&
			f.Severity == model.SeverityError
	}); i >= 0 {
		t.Errorf("L1 refuses the value, want it to pass the schema: %+v", got.Findings[i])
	}
	i := slices.IndexFunc(got.Findings, func(f check.Finding) bool { return f.Rule == helmrender.RuleRenderFailed })
	if i < 0 {
		t.Fatalf("no %s finding in %+v", helmrender.RuleRenderFailed, got.Findings)
	}
	want := path.Join(in.Bundle.Chart, removedTemplate)
	if f := got.Findings[i]; f.Template != want || f.Line != failLine(t, in.ChartDir) {
		t.Errorf("finding %+v, want %s:%d", f, want, failLine(t, in.ChartDir))
	}
}

// validateRendered runs the gate over in; it skips or fails when the chart's subcharts are not built, and under
// requireHelmEnv fails unless the rendered chart is the bundle's version.
func validateRendered(t *testing.T, in Input) Result {
	t.Helper()
	got := Validate(t.Context(), in)
	for _, f := range got.Findings {
		switch f.Rule {
		case helmrender.RuleDependenciesMissing:
			skipOrFail(t, f.Message)
		case helmrender.RuleChartVersion:
			if requireHelm() {
				t.Errorf("rendered another chart than the pinned one: %s", f.Message)
			}
		}
	}
	if i := slices.IndexFunc(got.Layers, func(s LayerStatus) bool { return s.Layer == model.LayerRender }); i < 0 ||
		!got.Layers[i].Ran {
		t.Fatalf("L3 did not run: %+v", got.Layers)
	}
	return got
}

// failLine is the line of removedFail in the chart's removedTemplate.
func failLine(t *testing.T, chartDir string) int {
	t.Helper()
	src, err := os.ReadFile(path.Join(chartDir, removedTemplate))
	if err != nil {
		t.Fatal(err)
	}
	s := bufio.NewScanner(bytes.NewReader(src))
	for n := 1; s.Scan(); n++ {
		if strings.Contains(s.Text(), removedFail) {
			return n
		}
	}
	t.Fatalf("no %s in %s", removedFail, removedTemplate)
	return 0
}

// presetInput is the gate input of role's preset applied to a new profile with Target and presetAnswers, over the
// values file values (none when empty), settled and rendered as the server renders it.
func presetInput(t *testing.T, role, values string) Input {
	t.Helper()
	b, shipped := dscBundle(t)
	base := profile.Profile{
		Format: profile.FormatVersion,
		Model:  profile.ModelRef{Chart: b.Chart, Version: b.Version, Revision: b.Revision},
		Target: profile.Target{Type: profile.TargetFile, Namespace: role, ReleaseName: role, Chart: b.Chart,
			ChartVersion: b.Version, Environment: profile.EnvDevelopment},
		Answers: presetAnswers,
	}
	p, _, _, err := base.ApplyPreset(shipped, role, nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(shipped, func(s model.Bundle) bool { return s.Chart == p.Model.Chart && s.Version == p.Model.Version })
	if i < 0 {
		t.Fatalf("no bundle %s@%s", p.Model.Chart, p.Model.Version)
	}
	b = shipped[i]
	p.Target.ChartVersion = b.Version
	cat, err := p.FeatureCatalogue(shipped)
	if err != nil {
		t.Fatal(err)
	}
	layer := overrides.Empty(b.Guard())
	var res *load.Result
	if values != "" {
		root := roundtrip.Path{}
		if res, err = load.Load([]byte(values), valuesName, []model.Bundle{b}, load.Options{Root: &root, Bundle: &b}); err != nil {
			t.Fatal(err)
		}
		if layer, err = overrides.FromLoad(res, b.Guard()); err != nil {
			t.Fatal(err)
		}
	}
	opts := render.Options{Overrides: res, Catalogue: cat}
	p = ownership.Settle(b, p, res)
	tree, err := render.Render(b, p, opts)
	if err != nil {
		t.Fatal(err)
	}
	chart, err := model.ChartCopy(bundles.FS, b.Version)
	if err != nil {
		t.Fatal(err)
	}
	return Input{Bundle: b, Profile: p, Options: opts, Tree: tree, Layer: layer, Chart: chart}
}
