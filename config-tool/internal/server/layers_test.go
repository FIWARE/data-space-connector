package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/gate"
	"github.com/FIWARE/data-space-connector/config-tool/internal/helmrender"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	pathValidateLayers = "/api/validate/layers"
	// schemaErrorValues breaks the DSC schema twice: a string where an integer belongs, and an unknown top-level key
	// that also makes the fixture chart's template fail.
	schemaErrorValues = "identityhub:\n  autoscaling:\n    maxReplicas: many\nfail: \"yes\"\n"
	maxReplicasPath   = "identityhub.autoscaling.maxReplicas"
)

// fixtureChart is helmrender's fixture named like the DSC chart, whose template fails when the values set fail.
var fixtureChart = filepath.Join("..", "helmrender", "testdata", "data-space-connector")

// chartSession is a profile session whose server renders L3 against dir ("" skips L3); set before it serves.
func chartSession(t *testing.T, dir string) *profileSession {
	t.Helper()
	srv := newServer(t, builtUI)
	srv.chartDir = func(string) string { return dir }
	serve(t, srv)
	return &profileSession{t: t, srv: srv, cookie: login(t, srv)}
}

// validateLayers posts body to /api/validate/layers; the result is decoded on 200.
func (ps *profileSession) validateLayers(body string) (int, string, gate.Result) {
	ps.t.Helper()
	resp, raw := do(ps.t, ps.srv, request{method: http.MethodPost, path: pathValidateLayers, origin: ownOrigin(ps.srv), cookie: ps.cookie, body: body})
	var got gate.Result
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			ps.t.Fatalf("body %q is not a gate result: %v", raw, err)
		}
	}
	return resp.StatusCode, raw, got
}

// countFindings counts the findings of layer with rule ("" for any rule).
func countFindings(res gate.Result, layer model.Layer, rule string) int {
	n := 0
	for _, f := range res.Findings {
		if f.Layer == layer && (rule == "" || f.Rule == rule) {
			n++
		}
	}
	return n
}

// TestValidateLayers pins POST /api/validate/layers (ADR 0049): every layer reports, an L3 without a chart is skipped
// with an info finding, and an L1 error and a template failure both come back, the latter with template and line.
func TestValidateLayers(t *testing.T) {
	tests := []struct {
		name     string
		values   string
		chartDir string
		wantRan  map[model.Layer]bool
		// want counts findings by layer and rule.
		want         map[model.Layer]map[string]int
		wantBlocking bool
	}{
		{name: "no chart skips L3",
			wantRan: map[model.Layer]bool{model.LayerSchema: true, model.LayerRules: true, model.LayerRender: false},
			want:    map[model.Layer]map[string]int{model.LayerRender: {gate.RuleRenderSkipped: 1}}},
		{name: "a schema error and a template failure both report", values: schemaErrorValues, chartDir: fixtureChart,
			wantRan:      map[model.Layer]bool{model.LayerSchema: true, model.LayerRules: true, model.LayerRender: true},
			want:         map[model.Layer]map[string]int{model.LayerRender: {helmrender.RuleRenderFailed: 1}},
			wantBlocking: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := chartSession(t, tc.chartDir)
			req := renderRequest{Profile: domainProfile(renderDomain)}
			if tc.values != "" {
				req.SourceSHA256 = ps.load(valuesName, tc.values).SHA256
			}
			data, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			status, raw, got := ps.validateLayers(string(data))
			if status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, raw)
			}
			for _, l := range got.Layers {
				if want, ok := tc.wantRan[l.Layer]; !ok || l.Ran != want {
					t.Errorf("layer %s ran = %v, want %v (%s)", l.Layer, l.Ran, want, l.Reason)
				}
			}
			if len(got.Layers) != len(tc.wantRan) {
				t.Errorf("layers = %+v, want %d", got.Layers, len(tc.wantRan))
			}
			for layer, rules := range tc.want {
				for rule, n := range rules {
					if c := countFindings(got, layer, rule); c != n {
						t.Errorf("%s %s findings = %d, want %d: %+v", layer, rule, c, n, got.Findings)
					}
				}
			}
			if tc.wantBlocking && !got.Blocking {
				t.Errorf("blocking = false, want true: %+v", got.Findings)
			}
			if tc.values == "" {
				return
			}
			var schemaHit, templateHit bool
			for _, f := range got.Findings {
				schemaHit = schemaHit || (f.Layer == model.LayerSchema && strings.HasSuffix(f.Field, maxReplicasPath))
				templateHit = templateHit || (f.Rule == helmrender.RuleRenderFailed && f.Template != "" && f.Line > 0)
			}
			if !schemaHit || !templateHit {
				t.Errorf("schema finding %v, template finding %v, want both: %+v", schemaHit, templateHit, got.Findings)
			}
		})
	}
}

// TestValidateLayersRefusals pins that a body that is no render request is refused with 4xx.
func TestValidateLayersRefusals(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{name: "not JSON", body: "{", want: http.StatusBadRequest},
		{name: "trailing data", body: "{}xyz", want: http.StatusBadRequest},
		{name: "unknown field", body: `{"target":{"namespace":"x"}}`, want: http.StatusUnprocessableEntity},
		{name: "incomplete profile", body: "{}", want: http.StatusUnprocessableEntity},
		{name: "invalid scan", body: `{"scan":"x"}`, want: http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := chartSession(t, "")
			if status, raw, _ := ps.validateLayers(tc.body); status != tc.want {
				t.Errorf("status = %d, want %d: %s", status, tc.want, raw)
			}
		})
	}
}

// TestValidateTreatsJSONAsYAML pins that POST /api/validate keeps its Expert behaviour: a JSON body without a
// Content-Type header is read as the raw YAML it also is.
func TestValidateTreatsJSONAsYAML(t *testing.T) {
	ps := newProfileSession(t)
	body := `{"identityhub": {"autoscaling": {"maxReplicas": "many"}}}`
	resp, raw := do(t, ps.srv, request{method: http.MethodPost, path: "/api/validate?chart=" + dscChart, origin: ownOrigin(ps.srv), cookie: ps.cookie, body: body})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, raw)
	}
	var got validateResponse
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("body %q is not a validate response: %v", raw, err)
	}
	if len(got.Errors) != 1 || got.Errors[0].Path != maxReplicasPath {
		t.Errorf("errors = %+v, want one at %s", got.Errors, maxReplicasPath)
	}
}
