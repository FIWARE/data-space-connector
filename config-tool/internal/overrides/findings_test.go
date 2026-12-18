package overrides

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	// invalidKey is a schema-described integer, and invalidValue a value its schema refuses.
	invalidKey   = "identityhub.replicaCount"
	invalidValue = "three"
	// otherBundle is a bundle this binary does not ship.
	otherBundle = "9.0.0"
	// headerTool is the tool version written into test headers.
	headerTool = "v0.2.0"
	// dscChart is the chart the schema tests validate against.
	dscChart = "data-space-connector"
)

// dscBundle is the shipped bundle for the DSC chart, with its embedded chart copy.
func dscBundle(t *testing.T) (model.Bundle, fs.FS) {
	t.Helper()
	bs := embedded(t)
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == dscChart })
	if i < 0 {
		t.Fatal("no DSC bundle")
	}
	c, err := model.ChartCopy(bundles.FS, bs[i].Version)
	if err != nil {
		t.Fatal(err)
	}
	return bs[i], c
}

// TestInvalidHandValueCaught is acceptance 3 at core level: a hand Set of an invalid value composes, and the schema
// reports it at its path and line, blocking generate.
func TestInvalidHandValueCaught(t *testing.T) {
	_, res, b, l := providerLayer(t)
	_, chart := dscBundle(t)
	l = must(t)(l.Set(path(t, invalidKey), invalidValue))
	c := composed(t, l, rendered(t, b, res, l, nil))
	vr, err := validate.Values(chart, c.Bytes, l.Root())
	if err != nil {
		t.Fatal(err)
	}
	cd, err := roundtrip.Parse(c.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	wantLine := cd.KeyLine(append(slices.Clip(l.Root()), path(t, invalidKey)...))
	i := slices.IndexFunc(vr.Errors, func(e validate.Error) bool { return e.Path == invalidKey })
	if i < 0 || vr.Errors[i].Line != wantLine || wantLine == 0 {
		t.Fatalf("errors %v, want %s at line %d", vr.Errors, invalidKey, wantLine)
	}
	if got := Findings(vr, &res.Report); !check.Blocking(got) {
		t.Errorf("findings %v do not block", got)
	}
}

// TestFindingsSeverity checks that a schema error blocks unless the file names another bundle than the one used
// (ADR 0047, Decision 7).
func TestFindingsSeverity(t *testing.T) {
	b, chart := dscBundle(t)
	body := strings.ReplaceAll(invalidKey, ".", ":\n  ") + ": " + invalidValue + "\n"
	header := func(version string) string {
		return string(roundtrip.Header{ToolVersion: headerTool, ChartVersion: version}.Render())
	}
	tests := []struct {
		name      string
		noFile    bool
		src       string
		requested bool
		wantFrom  load.VersionSource
		warn      bool
	}{
		{name: "generated file reopened", src: header(b.Version) + body, wantFrom: load.FromHeader},
		{name: "no header", src: body, wantFrom: load.FromLatest},
		{name: "header without a chart version", src: header("") + body, wantFrom: load.FromLatest},
		{name: "new profile", noFile: true},
		{name: "requested, generated file", src: header(b.Version) + body, requested: true, wantFrom: load.FromRequested},
		{name: "requested, no header", src: body, requested: true, wantFrom: load.FromRequested},
		{name: "requested, other bundle", src: header(otherBundle) + body, requested: true,
			wantFrom: load.FromRequested, warn: true},
		{name: "unshipped bundle", src: header(otherBundle) + body, wantFrom: load.FromLatest, warn: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := body
			var rep *load.Report
			if !tt.noFile {
				src = tt.src
				opts := load.Options{}
				if tt.requested {
					opts.Bundle = &b
				}
				res, err := load.Load([]byte(src), "values.yaml", embedded(t), opts)
				if err != nil {
					t.Fatal(err)
				}
				if res.Report.ChartVersionFrom != tt.wantFrom || res.Report.ChartVersion != b.Version {
					t.Fatalf("bundle %s from %s, want %s from %s",
						res.Report.ChartVersion, res.Report.ChartVersionFrom, b.Version, tt.wantFrom)
				}
				rep = &res.Report
			}
			vr, err := validate.Values(chart, []byte(src), nil)
			if err != nil {
				t.Fatal(err)
			}
			got := Findings(vr, rep)
			if len(got) == 0 {
				t.Fatal("no findings")
			}
			if check.Blocking(got) == tt.warn {
				t.Errorf("blocking = %t, want %t: %v", check.Blocking(got), !tt.warn, got)
			}
			note := fmt.Sprintf(otherBundleNote, vr.SchemaVersion, b.Version, otherBundle)
			for i, f := range got {
				if f.Line != vr.Errors[i].Line {
					t.Errorf("finding %+v at line %d, want %d", f, f.Line, vr.Errors[i].Line)
				}
				if f.Rule != RuleSchema || f.Stage != model.StageReview || f.Field != FieldPrefix+invalidKey {
					t.Errorf("finding %+v, want rule %s in %s at %s", f, RuleSchema, model.StageReview, FieldPrefix+invalidKey)
				}
				if hasNote := strings.HasSuffix(f.Message, note); hasNote != tt.warn {
					t.Errorf("message %q: note %t, want %t", f.Message, hasNote, tt.warn)
				}
			}
		})
	}
}
