package helmrender

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"helm.sh/helm/v4/pkg/chart/v2/loader"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	fixtureVersion = "1.0.0"
	testRelease    = "rel"
	testNamespace  = "ns"
	failLine       = 8
	parseLine      = 4
	// brokenLine is the guarded `name:` line reading .Values.broken.leaf.name.
	brokenLine = 11
	// brokenPath is the values path that line reads, as Helm names it.
	brokenPath = "broken.leaf.name"
	// basicChart is the fixture whose templates fail on demand; it carries the DSC chart's name so the gate, server
	// and CLI tests can render it for the DSC bundle.
	basicChart = "data-space-connector"
)

// want is the part of a finding a case pins.
type want struct {
	rule     string
	severity model.Severity
	layer    model.Layer
	field    string
	// stage is the finding's stage; empty means Review.
	stage    model.Stage
	template string
	line     int
	// path is the values path a render failure names; empty when it names none.
	path     string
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
		{name: "clean render", chart: basicChart, values: "replicas: 2"},
		{name: "fail on a value names template and line", chart: basicChart, values: "fail: true",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: basicChart + "/templates/configmap.yaml", line: failLine, contains: "fail is set"}}},
		{name: "template parse error", chart: "parseerror",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: "parseerror/templates/configmap.yaml", line: parseLine}}},
		// Evaluating a field on a scalar is a type error; Helm names the whole chain it read.
		{name: "field of a scalar names template, line and values path", chart: basicChart,
			values: "brokenPath: true\nbroken: {leaf: x}",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: basicChart + "/templates/configmap.yaml", line: brokenLine, path: brokenPath,
				contains: "can't evaluate field name"}}},
		{name: "unset values path names template, line and values path", chart: basicChart, values: "brokenPath: true",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: basicChart + "/templates/configmap.yaml", line: brokenLine, path: brokenPath,
				contains: "nil pointer"}}},
		{name: "malformed manifest has a template but no line", chart: basicChart, values: "malformed: true",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: basicChart + "/templates/malformed.yaml"}}},
		{name: "missing dependency warns and skips", chart: "missingdep",
			want: []want{{rule: RuleDependenciesMissing, severity: model.SeverityWarning, layer: model.LayerRender,
				contains: "helm dependency build"}}},
		{name: "chart version differs from the bundle", chart: basicChart, version: "9.9.9", values: "replicas: 2",
			want: []want{{rule: RuleChartVersion, severity: model.SeverityWarning, layer: model.LayerRender,
				field: model.FieldTargetChartVersion, stage: model.StageTarget, contains: "9.9.9"}}},
		// The umbrella's own schema is L1's: only the template failure comes back.
		{name: "umbrella schema is not checked", chart: basicChart, values: "replicas: x\nfail: true",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: basicChart + "/templates/configmap.yaml", line: failLine}}},
		{name: "vendored subchart schema", chart: "umbrella", values: "plain: {size: x}",
			want: []want{{rule: RuleSubchartSchema, severity: model.SeverityError, layer: model.LayerSchema,
				field: FieldPrefix + "plain", contains: "/size"}}},
		{name: "aliased subchart schema under its alias", chart: "umbrella", values: "renamed: {size: x}",
			want: []want{{rule: RuleSubchartSchema, severity: model.SeverityError, layer: model.LayerSchema,
				field: FieldPrefix + "renamed"}}},
		// A failure inside the aliased subchart proves Install got an unprocessed chart and rendered it.
		{name: "aliased subchart renders under its alias", chart: "umbrella", values: "renamed: {fail: true}",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: "umbrella/charts/renamed/templates/configmap.yaml", line: failLine}}},
		{name: "subchart schema error and template failure both come back", chart: "umbrella",
			values: "plain: {size: x, fail: true}",
			want: []want{
				{rule: RuleSubchartSchema, severity: model.SeverityError, layer: model.LayerSchema,
					field: FieldPrefix + "plain"},
				{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
					template: "umbrella/charts/plain/templates/configmap.yaml", line: failLine}}},
		{name: "disabled subchart is not rendered", chart: "umbrella", values: "gated: {fail: true}"},
		{name: "enabled gated subchart is rendered", chart: "umbrella", values: "gated: {fail: true, enabled: true}",
			want: []want{{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
				template: "umbrella/charts/gated/templates/configmap.yaml", line: failLine}}},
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
			got, err := Render(context.Background(), Options{ChartDir: filepath.Join("testdata", c.chart), Chart: c.chart,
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
	if w.stage == "" {
		w.stage = model.StageReview
	}
	if f.Rule != w.rule || f.Severity != w.severity || f.Layer != w.layer || f.Field != w.field ||
		f.Template != w.template || f.Line != w.line || f.Path != w.path || f.Stage != w.stage {
		t.Errorf("finding %+v, want %+v", f, w)
	}
	if !strings.Contains(f.Message, w.contains) {
		t.Errorf("message %q does not contain %q", f.Message, w.contains)
	}
}

func TestRenderRefusesUnreadableInput(t *testing.T) {
	cases := []struct{ name, chart, release, values string }{
		{name: "no chart", chart: "absent", release: testRelease},
		{name: "values not YAML", chart: basicChart, release: testRelease, values: "a: [b"},
		{name: "no release name", chart: basicChart},
		{name: "invalid release name", chart: basicChart, release: "Not_Valid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Render(context.Background(), Options{ChartDir: filepath.Join("testdata", c.chart),
				Release: c.release, Namespace: testNamespace}, []byte(c.values)); err == nil {
				t.Fatal("Render succeeded, want an error")
			}
		})
	}
}

// A chart directory holding the other chart (a --chart-dir for the wrong target) does not render.
func TestRenderRefusesWrongChart(t *testing.T) {
	const otherChart = "trust-anchor"
	_, err := Render(context.Background(), Options{ChartDir: filepath.Join("testdata", basicChart), Chart: otherChart,
		Release: testRelease, Namespace: testNamespace}, nil)
	if !errors.Is(err, ErrWrongChart) || !strings.Contains(err.Error(), otherChart) {
		t.Fatalf("err %v, want ErrWrongChart naming %s", err, otherChart)
	}
}

func TestRenderHonoursCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Render(ctx, Options{ChartDir: filepath.Join("testdata", basicChart), Release: testRelease},
		nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
}

// A context that ends during the render is an error, never a render-failed finding.
func TestInstallReportsContextEnd(t *testing.T) {
	ch, err := loader.Load(filepath.Join("testdata", basicChart))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f, failed, err := install(ctx, ch, Options{Release: testRelease, Namespace: testNamespace},
		map[string]any{"fail": true})
	if !errors.Is(err, context.Canceled) || failed {
		t.Fatalf("install = %+v, %v, %v; want context.Canceled and no finding", f, failed, err)
	}
}

// A schema pass that cannot run is a finding and does not hide the render.
func TestSchemaPassFailureKeepsRender(t *testing.T) {
	saved := schemaPass
	t.Cleanup(func() { schemaPass = saved })
	schemaPass = func(string, map[string]any) ([]check.Finding, error) { return nil, errors.New("boom") }
	got, err := Render(context.Background(), Options{ChartDir: filepath.Join("testdata", basicChart),
		Release: testRelease, Namespace: testNamespace}, []byte("fail: true"))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	wants := []want{
		{rule: RuleSubchartSchema, severity: model.SeverityError, layer: model.LayerSchema, contains: "boom"},
		{rule: RuleRenderFailed, severity: model.SeverityError, layer: model.LayerRender,
			template: basicChart + "/templates/configmap.yaml", line: failLine},
	}
	if len(got) != len(wants) {
		t.Fatalf("got %d findings %+v, want %d", len(got), got, len(wants))
	}
	for i, w := range wants {
		assertFinding(t, got[i], w)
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
		msg  string
		want location
	}{
		{"execution error at (c/templates/a.yaml:8:6): boom", location{template: "c/templates/a.yaml", line: 8}},
		{"parse error at (c/templates/a.yaml:4): unexpected", location{template: "c/templates/a.yaml", line: 4}},
		{"template: c/charts/s/templates/a.yaml:12:3: executing \"x\" at <.a.b>: nil pointer",
			location{template: "c/charts/s/templates/a.yaml", line: 12}},
		{"template: c/charts/s/templates/a.yaml:12:3: executing \"x\" at <.Values.a.b>: nil pointer",
			location{template: "c/charts/s/templates/a.yaml", line: 12, path: "s.a.b"}},
		{"c/templates/a.yaml:11:18\n  executing \"c/templates/a.yaml\" at <.Values.a.b>:\n    nil pointer",
			location{template: "c/templates/a.yaml", line: 11, path: "a.b"}},
		{"c/charts/s/charts/n/templates/a.yaml:2:1\n  executing \"x\" at <quote $.Values.a_1.b>:\n    boom",
			location{template: "c/charts/s/charts/n/templates/a.yaml", line: 2, path: "s.n.a_1.b"}},
		// An include's frame comes first; the innermost frame reading .Values names the path, and the rendered
		// template's chart owns it, since the helper reads its caller's context, not the defining chart's.
		{"c/templates/a.yaml:3:4\n  executing \"c/templates/a.yaml\" at <include \"h\" .>:\n    error calling include\n" +
			"c/charts/s/templates/_h.tpl:5:6\n  executing \"h\" at <.Values.x.y>:\n    nil pointer",
			location{template: "c/templates/a.yaml", line: 3, path: "x.y"}},
		// A subchart's template calling its library chart's helper reads the subchart's values.
		{"c/charts/s/templates/a.yaml:3:4\n  executing \"c/charts/s/templates/a.yaml\" at <include \"common.h\" .>:\n" +
			"    error calling include\n" +
			"c/charts/s/charts/common/templates/_h.tpl:2:10\n  executing \"common.h\" at <.Values.x>:\n    nil pointer",
			location{template: "c/charts/s/templates/a.yaml", line: 3, path: "s.x"}},
		// The same in text/template's plain form, where the include wraps the helper's error.
		{"template: c/charts/s/templates/a.yaml:3:4: executing \"c/charts/s/templates/a.yaml\" at <include \"common.h\" .>: " +
			"error calling include: template: c/charts/s/charts/common/templates/_h.tpl:2:10: executing \"common.h\" " +
			"at <.Values.x>: nil pointer", location{template: "c/charts/s/templates/a.yaml", line: 3, path: "s.x"}},
		{"YAML parse error on c/templates/a.yaml: error converting YAML", location{template: "c/templates/a.yaml"}},
		{"something else", location{}},
	}
	for _, c := range cases {
		t.Run(c.msg, func(t *testing.T) {
			if got := locate(c.msg); got != c.want {
				t.Fatalf("locate = %+v; want %+v", got, c.want)
			}
		})
	}
}
