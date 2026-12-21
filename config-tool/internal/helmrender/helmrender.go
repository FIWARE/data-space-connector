// Package helmrender is L3 of validation: an offline helm template of the composed values against a chart on disk
// (ADR 0049). It never fetches subcharts, never runs a helm binary and never talks to a cluster.
package helmrender

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"helm.sh/helm/v4/pkg/action"
	ci "helm.sh/helm/v4/pkg/chart"
	"helm.sh/helm/v4/pkg/chart/common"
	"helm.sh/helm/v4/pkg/chart/common/util"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	chartutil "helm.sh/helm/v4/pkg/chart/v2/util"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	// RuleDependenciesMissing warns that Chart.yaml lists subcharts that are not vendored; the render is skipped.
	RuleDependenciesMissing = "render-dependencies-missing"
	// RuleChartVersion warns that the rendered chart is not the bundle's version, so the result is advisory.
	RuleChartVersion = "render-chart-version"
	// RuleSubchartSchema is a subchart's values.schema.json refusing its values (layer schema).
	RuleSubchartSchema = "subchart-schema"
	// RuleRenderFailed is a template that does not render or renders a malformed manifest.
	RuleRenderFailed = "render-failed"

	// FieldPrefix starts the field of a subchart-schema finding; the values path follows.
	FieldPrefix = model.OverridesFieldPrefix

	// KubeVersion is the Kubernetes version the render reports in .Capabilities: above PREREQUISITES.md's 1.26
	// minimum, and fixed so findings do not move with the client-go pin.
	KubeVersion = "v1.33.0"

	// chartsDir holds a repository's charts, each in a directory named after the chart.
	chartsDir = "charts"
	// chartFile marks a chart directory.
	chartFile = "Chart.yaml"
)

// schemaPass is the subchart schema pass Render runs; a variable so a test can make it fail.
var schemaPass = subchartSchemas

// ErrNoChart means Locate found no charts/<chart>/Chart.yaml in the start directory or above it.
var ErrNoChart = errors.New("helmrender: chart not found")

// ErrWrongChart means the chart directory holds another chart than Options.Chart, e.g. a --chart-dir for the other one.
var ErrWrongChart = errors.New("wrong chart")

// Options names the chart to render and the release it renders as.
type Options struct {
	// ChartDir is a chart directory or packaged chart.
	ChartDir string
	// Chart is the chart name the values are for; ChartDir must hold it. Empty skips the check.
	Chart string
	// Release and Namespace come from the target; Release must be a valid release name.
	Release   string
	Namespace string
	// BundleVersion is the chart version the bundle pins; empty skips the version check.
	BundleVersion string
}

// Locate returns the directory of chart: the first charts/<chart>/Chart.yaml found walking up from start.
// It wraps ErrNoChart when none is found.
func Locate(start, chartName string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, chartsDir, chartName)
		if info, err := os.Stat(filepath.Join(candidate, chartFile)); err == nil && info.Mode().IsRegular() {
			return candidate, nil
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("%w: no %s above %s", ErrNoChart, filepath.Join(chartsDir, chartName, chartFile), start)
		}
		dir = parent
	}
}

// Finder is the chart directory L3 renders for a chart name: dir when set, else Locate from the working directory,
// and "" (L3 skipped) when there is none.
func Finder(dir string) func(chartName string) string {
	return func(chartName string) string {
		if dir != "" {
			return dir
		}
		wd, err := os.Getwd()
		if err != nil {
			return ""
		}
		found, err := Locate(wd, chartName)
		if err != nil {
			return ""
		}
		return found
	}
}

// Render renders values against the chart in o and returns the L3 findings, sorted as check.Sort does. Missing
// subcharts skip the render with a warning. A template failure is a finding; the error is for a chart or values
// that cannot be read at all, a chart other than o.Chart (ErrWrongChart), an invalid o.Release, or ctx ending (the
// layer did not run).
func Render(ctx context.Context, o Options, values []byte) ([]check.Finding, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := chartutil.ValidateReleaseName(o.Release); err != nil {
		return nil, fmt.Errorf("helmrender: release: %w", err)
	}
	vals, err := common.ReadValues(values)
	if err != nil {
		return nil, fmt.Errorf("helmrender: values: %w", err)
	}
	ch, err := loader.Load(o.ChartDir)
	if err != nil {
		return nil, fmt.Errorf("helmrender: load %s: %w", o.ChartDir, err)
	}
	if o.Chart != "" && ch.Name() != o.Chart {
		return nil, fmt.Errorf("%w: %s holds chart %s, the profile targets %s", ErrWrongChart, o.ChartDir, ch.Name(), o.Chart)
	}
	findings := []check.Finding{}
	if o.BundleVersion != "" && ch.Metadata.Version != o.BundleVersion {
		f := finding(RuleChartVersion, model.SeverityWarning, model.LayerRender, model.FieldTargetChartVersion,
			fmt.Sprintf("rendered chart %s %s, but the bundle pins %s; pass the pinned chart for an authoritative result",
				ch.Name(), ch.Metadata.Version, o.BundleVersion))
		f.Stage = model.StageTarget
		findings = append(findings, f)
	}
	if err := action.CheckDependencies(ch, metaDependencies(ch)); err != nil {
		findings = append(findings, finding(RuleDependenciesMissing, model.SeverityWarning, model.LayerRender, "",
			fmt.Sprintf("render skipped: %v; run `helm dependency build %s` or pass a packaged chart", err, o.ChartDir)))
		check.Sort(findings)
		return findings, nil
	}
	// The schema pass and the render are independent (ADR 0049): a pass that cannot run must not hide the render.
	schema, err := schemaPass(o.ChartDir, vals)
	if err != nil {
		schema = []check.Finding{finding(RuleSubchartSchema, model.SeverityError, model.LayerSchema, "",
			fmt.Sprintf("subchart schemas not checked: %v", err))}
	}
	findings = append(findings, schema...)
	f, failed, err := install(ctx, ch, o, vals)
	if err != nil {
		return nil, err
	}
	if failed {
		findings = append(findings, f)
	}
	check.Sort(findings)
	return findings, nil
}

// subchartSchemas validates each enabled subchart's values against its own schema. It works on a fresh load,
// because ProcessDependencies renames aliased subcharts and drops disabled ones in place, and Install must get an
// unprocessed chart (ADR 0049, Decision 5).
func subchartSchemas(chartDir string, vals map[string]any) ([]check.Finding, error) {
	ch, err := loader.Load(chartDir)
	if err != nil {
		return nil, fmt.Errorf("helmrender: load %s: %w", chartDir, err)
	}
	if err := chartutil.ProcessDependencies(ch, vals); err != nil {
		return nil, fmt.Errorf("helmrender: dependencies: %w", err)
	}
	coalesced, err := util.CoalesceValues(ch, vals)
	if err != nil {
		return nil, fmt.Errorf("helmrender: coalesce: %w", err)
	}
	var findings []check.Finding
	for _, sub := range ch.Dependencies() {
		raw, ok := coalesced[sub.Name()]
		if !ok || raw == nil {
			continue
		}
		subVals, isMap := raw.(map[string]any)
		if !isMap {
			findings = append(findings, subchartFinding(sub.Name(), fmt.Sprintf("expected a mapping, got %T", raw)))
			continue
		}
		if err := util.ValidateAgainstSchema(sub, subVals); err != nil {
			findings = append(findings, subchartFinding(sub.Name(), strings.TrimSpace(err.Error())))
		}
	}
	return findings, nil
}

// install runs a client-only helm template of ch; it returns a render-failed finding and true when that fails,
// and ctx's error when ctx ended, so a timeout is never reported as a template failure. The umbrella's schema is
// L1's job, so the render skips schema validation.
func install(ctx context.Context, ch *chart.Chart, o Options, vals map[string]any) (check.Finding, bool, error) {
	kubeVersion, err := common.ParseKubeVersion(KubeVersion)
	if err != nil {
		panic(fmt.Sprintf("helmrender: KubeVersion %q: %v", KubeVersion, err))
	}
	cfg := action.NewConfiguration()
	cfg.SetLogger(slog.DiscardHandler)
	in := action.NewInstall(cfg)
	in.DryRunStrategy = action.DryRunClient
	in.SkipSchemaValidation = true
	in.Replace = true
	in.IncludeCRDs = true
	in.ReleaseName = o.Release
	in.Namespace = o.Namespace
	in.KubeVersion = kubeVersion
	if _, err := in.RunWithContext(ctx, ch, vals); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return check.Finding{}, false, ctxErr
		}
		f := finding(RuleRenderFailed, model.SeverityError, model.LayerRender, "", strings.TrimSpace(err.Error()))
		loc := locate(err.Error())
		f.Template, f.Line, f.Path = loc.template, loc.line, loc.path
		return f, true, nil
	}
	return check.Finding{}, false, nil
}

// metaDependencies is ch's Chart.yaml dependency list in the form CheckDependencies takes.
func metaDependencies(ch *chart.Chart) []ci.Dependency {
	deps := make([]ci.Dependency, 0, len(ch.Metadata.Dependencies))
	for _, d := range ch.Metadata.Dependencies {
		deps = append(deps, d)
	}
	return deps
}

// subchartFinding reports the values under name breaking that subchart's schema.
func subchartFinding(name, detail string) check.Finding {
	return finding(RuleSubchartSchema, model.SeverityError, model.LayerSchema, FieldPrefix+name,
		fmt.Sprintf("values of subchart %s break its values.schema.json: %s", name, detail))
}

// finding is an L3 finding on Review.
func finding(rule string, severity model.Severity, layer model.Layer, field, message string) check.Finding {
	return check.Finding{Rule: rule, Severity: severity, Layer: layer, Stage: model.StageReview, Field: field, Message: message}
}
