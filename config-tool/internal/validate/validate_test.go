package validate_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	k3sDir = "../../../k3s"
	// The charts the embedded bundles target.
	dscChart         = "data-space-connector"
	trustAnchorChart = "trust-anchor"
	// fixtureVersion is the VERSION of the fixture chart.
	fixtureVersion = "0.0.1"
	// fixtureSchema has what the shipped schema lacks: an enum, required keys and a plain string key.
	fixtureSchema = `{"$schema": "http://json-schema.org/draft-07/schema#", "additionalProperties": false, "properties": {
		"mode": {"type": "string", "enum": ["a", "b"]},
		"name": {"type": "string"}, "flag": {"type": "boolean"},
		"b": {"type": "object", "required": ["x"], "properties": {"x": {"type": "string"}, "y": {"type": "integer"}}},
		"open": {"type": "object", "additionalProperties": true},
		"list": {"type": "array", "items": {"type": "object", "properties": {"count": {"type": "integer"}}}}}}`
	fixtureValues = "mode: a\nb:\n  x: v\n"
)

// trustAnchorFiles are the k3s files written for the trust-anchor chart; every other one is for the DSC chart.
var trustAnchorFiles = []string{"trust-anchor.yaml", "consent-trust-anchor-components.yaml"}

// fixtureChart is a chart copy with fixtureSchema.
var fixtureChart = fstest.MapFS{
	model.ChartSchemaFile:  {Data: []byte(fixtureSchema)},
	model.ChartValuesFile:  {Data: []byte(fixtureValues)},
	model.ChartVersionFile: {Data: []byte(fixtureVersion + "\n")},
}

// schemalessChart is a chart copy without a values.schema.json.
var schemalessChart = fstest.MapFS{
	model.ChartValuesFile:  {Data: []byte(fixtureValues)},
	model.ChartVersionFile: {Data: []byte(fixtureVersion + "\n")},
}

// chartCopy is the embedded chart copy of the shipped bundle for chart.
func chartCopy(t *testing.T, chart string) fs.FS {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == chart })
	if i < 0 {
		t.Fatalf("no bundle for %s", chart)
	}
	c, err := model.ChartCopy(bundles.FS, bs[i].Version)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// mustDecode decodes YAML text as Helm does.
func mustDecode(t *testing.T, text string) any {
	t.Helper()
	v, err := validate.Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// mustPath parses a path literal.
func mustPath(t *testing.T, s string) roundtrip.Path {
	t.Helper()
	p, err := roundtrip.ParsePath(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestCorpusValidates checks every k3s file against the schema of its chart.
func TestCorpusValidates(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(k3sDir, "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no k3s files: %v", err)
	}
	charts := map[string]fs.FS{dscChart: chartCopy(t, dscChart), trustAnchorChart: chartCopy(t, trustAnchorChart)}
	for _, f := range files {
		name := filepath.Base(f)
		chart := dscChart
		if slices.Contains(trustAnchorFiles, name) {
			chart = trustAnchorChart
		}
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			res, err := validate.Values(charts[chart], src, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Errors) > 0 {
				t.Errorf("%s errors: %v", chart, res.Errors)
			}
			if res.SchemaVersion == "" {
				t.Error("no schema version")
			}
		})
	}
}

// TestValuesErrors covers invalid values with their path and line, and Helm's coalescing over the defaults.
func TestValuesErrors(t *testing.T) {
	header := string(roundtrip.Header{ToolVersion: "v0.2.0", ChartVersion: fixtureVersion}.Render())
	tests := []struct {
		name        string
		fixed       bool
		trustAnchor bool
		src         string
		root        string
		want        []validate.Error
	}{
		{name: "string for an integer", src: "identityhub:\n  replicaCount: three\n",
			want: []validate.Error{{Path: "identityhub.replicaCount", Line: 2}}},
		{name: "unknown key under a closed object", src: "identityhub:\n  enabled: true\n  nosuchkey: 1\n",
			want: []validate.Error{{Path: "identityhub.nosuchkey", Line: 3}}},
		{name: "below a root", src: "dsc:\n  identityhub:\n    replicaCount: three\n", root: "dsc",
			want: []validate.Error{{Path: "identityhub.replicaCount", Line: 3}}},
		{name: "lines count the header", src: header + "identityhub:\n  replicaCount: three\n",
			want: []validate.Error{{Path: "identityhub.replicaCount", Line: 5}}},
		{name: "open subchart key", src: "keycloak:\n  anything: [1, 2]\n"},
		{name: "enum outside its set", fixed: true, src: "mode: c\n", want: []validate.Error{{Path: "mode", Line: 1}}},
		{name: "list element", fixed: true, src: "list:\n  - count: 1\n  - count: two\n",
			want: []validate.Error{{Path: "list[1].count", Line: 3}}},
		// Helm reads values with YAML 1.1 rules, where an unquoted yes/on/off is a boolean.
		{name: "YAML 1.1 yes is a boolean", src: "identityhub:\n  enabled: yes\n"},
		{name: "YAML 1.1 off is a boolean", fixed: true, src: "flag: off\n"},
		{name: "YAML 1.1 on is not a string", fixed: true, src: "name: on\n", want: []validate.Error{{Path: "name", Line: 1}}},
		{name: "quoted on is a string", fixed: true, src: "name: 'on'\n"},
		{name: "null deletes a default", fixed: true, src: "mode: null\nb: null\n"},
		{name: "defaults fill a required key", fixed: true, src: "b:\n  y: 1\n"},
		{name: "null deletes a required key", fixed: true, src: "b:\n  x: null\n",
			want: []validate.Error{{Path: "b", Line: 1}}},
		{name: "empty file", fixed: true, src: ""},
		{name: "trust-anchor valid", trustAnchor: true, src: "consentManagement:\n  setup:\n    backoffLimit: 5\n"},
		{name: "trust-anchor mistyped own key", trustAnchor: true, src: "consentManagement:\n  smtp:\n    existingSecert: x\n",
			want: []validate.Error{{Path: "consentManagement.smtp.existingSecert", Line: 3}}},
		{name: "trust-anchor null deletes a limit", trustAnchor: true,
			src: "consentManagement:\n  setup:\n    activeDeadlineSeconds: null\n    ttlSecondsAfterFinished: null\n"},
		{name: "trust-anchor open subchart key", trustAnchor: true, src: "trusted-issuers-list:\n  anything: [1, 2]\n"},
		{name: "trust-anchor Helm's global", trustAnchor: true, src: "global:\n  anything: 1\n"},
	}
	dsc, trustAnchor := chartCopy(t, dscChart), chartCopy(t, trustAnchorChart)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chart, version := dsc, ""
			switch {
			case tt.fixed:
				chart, version = fixtureChart, fixtureVersion
			case tt.trustAnchor:
				chart = trustAnchor
			}
			var root roundtrip.Path
			if tt.root != "" {
				root = mustPath(t, tt.root)
			}
			res, err := validate.Values(chart, []byte(tt.src), root)
			if err != nil {
				t.Fatal(err)
			}
			if version != "" && res.SchemaVersion != version {
				t.Errorf("schema version %q, want %q", res.SchemaVersion, version)
			}
			if len(res.Errors) != len(tt.want) {
				t.Fatalf("errors %v, want %v", res.Errors, tt.want)
			}
			for i, e := range res.Errors {
				if e.Path != tt.want[i].Path || e.Line != tt.want[i].Line || e.Message == "" {
					t.Errorf("error %d = %+v, want path %s line %d and a message", i, e, tt.want[i].Path, tt.want[i].Line)
				}
			}
		})
	}
}

// TestValuesWithoutSchema checks that a chart without a schema validates anything.
func TestValuesWithoutSchema(t *testing.T) {
	res, err := validate.Values(schemalessChart, []byte("nosuchkey: 1\n"), nil)
	if err != nil || len(res.Errors) > 0 || res.SchemaVersion == "" {
		t.Errorf("result %+v, %v; want no errors and a schema version", res, err)
	}
}

// TestField checks one value against the sub-schema at its path.
func TestField(t *testing.T) {
	dsc, trustAnchor := chartCopy(t, dscChart), chartCopy(t, trustAnchorChart)
	tests := []struct {
		name  string
		chart fs.FS
		path  string
		value any
		ok    bool
	}{
		{name: "integer", chart: dsc, path: "identityhub.replicaCount", value: 2, ok: true},
		{name: "null deletes", chart: dsc, path: "identityhub.replicaCount", value: nil, ok: true},
		{name: "string for an integer", chart: dsc, path: "identityhub.replicaCount", value: "two"},
		{name: "unknown key under a closed object", chart: dsc, path: "identityhub.nosuchkey", value: 1},
		{name: "below an open subchart key", chart: dsc, path: "keycloak.anything.deep", value: "x", ok: true},
		{name: "enum", chart: fixtureChart, path: "mode", value: "b", ok: true},
		{name: "enum outside its set", chart: fixtureChart, path: "mode", value: "c"},
		{name: "list element", chart: fixtureChart, path: "list[0].count", value: "x"},
		{name: "a decoded string keeps its type", chart: fixtureChart, path: "flag", value: "yes"},
		{name: "a value read with Decode", chart: fixtureChart, path: "flag", value: mustDecode(t, "yes"), ok: true},
		{name: "defaults fill a required key", chart: fixtureChart, path: "b", value: map[string]any{"y": 1}, ok: true},
		{name: "null deletes a required key", chart: fixtureChart, path: "b", value: map[string]any{"x": nil}},
		{name: "mapping of the wrong type", chart: fixtureChart, path: "b", value: map[string]any{"y": "one"}},
		{name: "no schema", chart: schemalessChart, path: "any.thing", value: 1, ok: true},
		{name: "trust-anchor own key", chart: trustAnchor, path: "consentManagement.setup.backoffLimit", value: 5, ok: true},
		{name: "trust-anchor unknown own key", chart: trustAnchor, path: "consentManagement.smtp.existingSecert", value: "x"},
		{name: "trust-anchor null deletes", chart: trustAnchor, path: "consentManagement.setup.activeDeadlineSeconds", value: nil, ok: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validate.Field(tt.chart, mustPath(t, tt.path), tt.value)
			var ve validate.Error
			switch {
			case tt.ok && err != nil:
				t.Errorf("refused: %v", err)
			case !tt.ok && !errors.As(err, &ve):
				t.Errorf("err = %v, want a validate.Error", err)
			case !tt.ok && ve.Path != tt.path:
				t.Errorf("error path %q, want %q", ve.Path, tt.path)
			}
		})
	}
}

// TestCoalescedKeepsDefaults merges over the cached chart defaults without changing them for the next caller.
func TestCoalescedKeepsDefaults(t *testing.T) {
	tests := []struct {
		name, composed string
		want           map[string]any
	}{
		{"override", "b:\n  x: w\n  z: w2\n", map[string]any{"mode": "a", "b": map[string]any{"x": "w", "z": "w2"}}},
		{"deletion", "b: null\n", map[string]any{"mode": "a"}},
		{"defaults", "", map[string]any{"mode": "a", "b": map[string]any{"x": "v"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validate.Coalesced(fixtureChart, []byte(tc.composed), nil)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Coalesced = %v, want %v", got, tc.want)
			}
		})
	}
}
