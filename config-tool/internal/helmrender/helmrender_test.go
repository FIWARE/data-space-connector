package helmrender

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
)

const (
	fixtureVersion = "1.0.0"
	testRelease    = "rel"
	testNamespace  = "ns"
	failLine       = 8
	parseLine      = 4
)

// want is the part of a finding a case pins.
type want struct {
	rule     string
	severity model.Severity
	layer    model.Layer
	field    string
	template string
	line     int
	contains string
}

func TestRender(t *testing.T) {
	cases := []struct {
		name    string
		chart   string
		version string
		values  string
		want    []want
	}{
		{name: "clean render", chart: "basic", values: "replicas: 2"},
		{name: "fail on a value names template and line", chart: "basic", values: "fail: true",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: "basic/templates/configmap.yaml", line: failLine, contains: "fail is set"}}},
		{name: "template parse error", chart: "parseerror",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: "parseerror/templates/configmap.yaml", line: parseLine}}},
		{name: "malformed manifest has a template but no line", chart: "basic", values: "malformed: true",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: "basic/templates/malformed.yaml"}}},
		{name: "missing dependency warns and skips", chart: "missingdep",
			want: []want{{rule: RuleDependenciesMissing, severity: model.SeverityWarning, layer: model.LayerRender,
				contains: "helm dependency build"}}},
		{name: "chart version differs from the bundle", chart: "basic", version: "9.9.9", values: "replicas: 2",
			want: []want{{rule: RuleChartVersion, severity: model.SeverityWarning, layer: model.LayerRender,
				contains: "9.9.9"}}},
		// The umbrella's own schema is L1's: only the template failure comes back.
		{name: "umbrella schema is not checked", chart: "basic", values: "replicas: x\nfail: true",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: "basic/templates/configmap.yaml", line: failLine}}},
		{name: "vendored subchart schema", chart: "umbrella", values: "plain: {size: x}",
			want: []want{{rule: RuleSubchartSchema, severity: model.SeverityError, layer: model.LayerSchema,
				field: FieldPrefix + "plain", contains: "/size"}}},
		// Rendering under the alias proves Install got an unprocessed chart.
		{name: "aliased subchart schema under its alias", chart: "umbrella", values: "renamed: {size: x}",
			want: []want{{rule: RuleSubchartSchema, severity: model.SeverityError, layer: model.LayerSchema,
				field: FieldPrefix + "renamed"}}},
		{name: "aliased subchart values under its chart name are not its values", chart: "umbrella",
			values: "source: {size: x}"},
		{name: "disabled subchart is not checked", chart: "umbrella", values: "gated: {size: x}"},
		{name: "enabled gated subchart is checked", chart: "umbrella", values: "gated: {size: x, enabled: true}",
			want: []want{{rule: RuleSubchartSchema, severity: model.SeverityError, layer: model.LayerSchema,
				field: FieldPrefix + "gated"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			version := c.version
			if version == "" {
				version = fixtureVersion
			}
			got, err := Render(context.Background(), Options{ChartDir: filepath.Join("testdata", c.chart),
				Release: testRelease, Namespace: testNamespace, BundleVersion: version}, []byte(c.values))
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %d findings %+v, want %d", len(got), got, len(c.want))
			}
			for i, w := range c.want {
				assertFinding(t, got[i], w)
			}
		})
	}
}

func assertFinding(t *testing.T, f check.Finding, w want) {
	t.Helper()
	if f.Rule != w.rule || f.Severity != w.severity || f.Layer != w.layer || f.Field != w.field ||
		f.Template != w.template || f.Line != w.line || f.Stage != model.StageReview {
		t.Errorf("finding %+v, want %+v", f, w)
	}
	if !strings.Contains(f.Message, w.contains) {
		t.Errorf("message %q does not contain %q", f.Message, w.contains)
	}
}

func TestRenderRefusesUnreadableInput(t *testing.T) {
	cases := []struct{ name, chart, values string }{
		{name: "no chart", chart: "absent", values: ""},
		{name: "values not YAML", chart: "basic", values: "a: [b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Render(context.Background(), Options{ChartDir: filepath.Join("testdata", c.chart),
				Release: testRelease, Namespace: testNamespace}, []byte(c.values)); err == nil {
				t.Fatal("Render succeeded, want an error")
			}
		})
	}
}

func TestRenderHonoursCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Render(ctx, Options{ChartDir: filepath.Join("testdata", "basic"), Release: testRelease},
		nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
}

func TestLocate(t *testing.T) {
	root := t.TempDir()
	chartDir := filepath.Join(root, chartsDir, "demo")
	nested := filepath.Join(root, "a", "b")
	for _, d := range []string{chartDir, nested} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(chartDir, chartFile), []byte("name: demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, start, chart, want string
		wantErr                  error
	}{
		{name: "from a nested directory", start: nested, chart: "demo", want: chartDir},
		{name: "from the root", start: root, chart: "demo", want: chartDir},
		{name: "no such chart", start: nested, chart: "other", wantErr: ErrNoChart},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Locate(c.start, c.chart)
			if !errors.Is(err, c.wantErr) || got != c.want {
				t.Fatalf("Locate = %q, %v; want %q, %v", got, err, c.want, c.wantErr)
			}
		})
	}
}

func TestLocations(t *testing.T) {
	cases := []struct {
		msg, template string
		line          int
	}{
		{"execution error at (c/templates/a.yaml:8:6): boom", "c/templates/a.yaml", 8},
		{"parse error at (c/templates/a.yaml:4): unexpected", "c/templates/a.yaml", 4},
		{"template: c/charts/s/templates/a.yaml:12:3: executing \"x\" at <.a.b>: nil pointer", "c/charts/s/templates/a.yaml", 12},
		{"YAML parse error on c/templates/a.yaml: error converting YAML", "c/templates/a.yaml", 0},
		{"something else", "", 0},
	}
	for _, c := range cases {
		t.Run(c.msg, func(t *testing.T) {
			if tpl, line := locate(c.msg); tpl != c.template || line != c.line {
				t.Fatalf("locate = %q, %d; want %q, %d", tpl, line, c.template, c.line)
			}
		})
	}
}

func TestFieldPrefixMatchesOverrides(t *testing.T) {
	if FieldPrefix != overrides.FieldPrefix {
		t.Fatalf("FieldPrefix %q, overrides.FieldPrefix %q", FieldPrefix, overrides.FieldPrefix)
	}
}
