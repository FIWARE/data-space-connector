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
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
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
	tree := rendered(t, b, res, l, nil)
	c := composed(t, l, tree)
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
	if got := Findings(vr, &res.Report, tree, b); !check.Blocking(got) {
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
			got := Findings(vr, rep, render.Tree{}, b)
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

// TestFindingsOrigin checks that a schema error below keys one answer alone wrote points at that answer and its
// stage, and that any other stays an override on Review (ADR 0049). The answers' own types would refuse these
// values, so the trees are built directly.
func TestFindingsOrigin(t *testing.T) {
	const (
		replicasAnswer = "dsp.edc.identityhubReplicas"
		ingressKey     = "certManagerResources.ingressClass"
		ingressAnswer  = "infra.certManager.ingressClass"
		ingressValue   = 42
	)
	b, chart := dscBundle(t)
	leaf := func(key string, value any, answer string, pinned bool) render.Leaf {
		return render.Leaf{Path: path(t, key), Value: value,
			Provenance: render.Provenance{Foundation: answer, Answers: []string{answer}, Fn: string(model.FnCopy), Pinned: pinned, Kept: pinned}}
	}
	shared := leaf(invalidKey, invalidValue, replicasAnswer, false)
	shared.Provenance.Answers = []string{replicasAnswer, ingressAnswer}
	tests := []struct {
		name      string
		leaves    []render.Leaf
		hand      string
		key       string
		wantStage model.Stage
		wantField string
	}{
		{name: "owned leaf", leaves: []render.Leaf{leaf(invalidKey, invalidValue, replicasAnswer, false)}, key: invalidKey,
			wantStage: model.StageConfiguration, wantField: model.AnswerFieldPrefix + replicasAnswer},
		{name: "infrastructure leaf", leaves: []render.Leaf{leaf(ingressKey, ingressValue, ingressAnswer, false)}, key: ingressKey,
			wantStage: model.StageInfrastructure, wantField: model.InfrastructureFieldPrefix + "certManager.ingressClass"},
		{name: "owned key set by hand", leaves: []render.Leaf{leaf(invalidKey, invalidValue, replicasAnswer, true)},
			hand: invalidKey, key: invalidKey,
			wantStage: model.StageReview, wantField: FieldPrefix + invalidKey},
		{name: "hand key", hand: invalidKey, key: invalidKey,
			wantStage: model.StageReview, wantField: FieldPrefix + invalidKey},
		{name: "chart key written from two answers", leaves: []render.Leaf{shared}, key: invalidKey,
			wantStage: model.StageReview, wantField: FieldPrefix + invalidKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := Empty(b.Guard())
			if tt.hand != "" {
				l = must(t)(l.Set(path(t, tt.hand), invalidValue))
			}
			c, got, err := Check(l, render.Tree{Leaves: tt.leaves}, b, chart)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(got, func(f check.Finding) bool { return f.Line > 0 })
			if len(got) != 1 || i < 0 {
				t.Fatalf("findings %+v, want one at %s with a line", got, tt.key)
			}
			f := got[0]
			if f.Stage != tt.wantStage || f.Field != tt.wantField || !check.Blocking(got) {
				t.Errorf("finding %+v, want a blocking one in %s at %s", f, tt.wantStage, tt.wantField)
			}
			// The values path is the detail, never part of the message (ADR 0050).
			if wantLine := c.PathLine(tt.key); f.Path != tt.key || f.PathLine != wantLine || f.Line != wantLine || wantLine == 0 {
				t.Errorf("finding %+v, want path %s at line %d", f, tt.key, wantLine)
			}
			if strings.Contains(f.Message, tt.key) {
				t.Errorf("message %q names the path %s", f.Message, tt.key)
			}
			if f.Consequence == "" || f.Doc == "" {
				t.Errorf("finding %+v lacks a consequence or doc", f)
			}
		})
	}
}

// TestLocate fills the line of a finding's path from the composed file, and leaves a set line or a missing path alone.
func TestLocate(t *testing.T) {
	const (
		absentKey = "identityhub.noSuchKey"
		setLine   = 7
	)
	b, _ := dscBundle(t)
	l := must(t)(Empty(b.Guard()).Set(path(t, invalidKey), invalidValue))
	c := composed(t, l, render.Tree{})
	tests := []struct {
		name string
		in   check.Finding
		want int
	}{
		{name: "a path in the file", in: check.Finding{Path: invalidKey}, want: c.PathLine(invalidKey)},
		{name: "a path the file lacks", in: check.Finding{Path: absentKey}},
		{name: "a line already set", in: check.Finding{Path: invalidKey, PathLine: setLine}, want: setLine},
		{name: "no path", in: check.Finding{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Locate([]check.Finding{tt.in}, c)[0].PathLine; got != tt.want {
				t.Errorf("PathLine = %d, want %d", got, tt.want)
			}
		})
	}
	if c.PathLine(invalidKey) == 0 {
		t.Errorf("%s has no line in %s", invalidKey, c.Bytes)
	}
}
