package gate

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/helmrender"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	dscChart   = "data-space-connector"
	valuesName = "values.yaml"
	testDomain = "example.org"
	// didKeyRule warns about a did:key in production; it is the L2 warning the cases use.
	didKeyRule = "did-key-in-production"
	// schemaError is a hand value the DSC schema refuses: maxReplicas is an integer.
	schemaError = "identityhub:\n  autoscaling:\n    maxReplicas: many\n"
	// failValue is not a DSC key, so L1 refuses it, and makes the fixture chart's template fail.
	failValue = "fail: \"yes\"\n"
	// undecodable is a values.yaml no YAML decoder accepts.
	undecodable = "a: [\n"
	// conflictKey is where unencodable writes a value roundtrip cannot encode, so the values do not compose.
	conflictKey = "contract-management"
	// brokenPath is a string leaf brokenValueRule checks; brokenValues sets it under an open subchart key.
	brokenPath   = "keycloak.realm.name"
	brokenValues = "keycloak:\n  realm:\n    name: other\n"
	// superuserKey is a value under the guarded identityhub.superuser.key; the fixture chart's template quotes it.
	superuserKey    = "hub-superuser-s3cret"
	superuserValues = "identityhub:\n  superuser:\n    key: " + superuserKey + "\n"
)

// unencodable is a leaf value no YAML node encodes.
var unencodable = uint8(1)

// fixtureChart is helmrender's fixture chart, named like the DSC chart, whose template fails when the value fail is set.
var fixtureChart = filepath.Join("..", "helmrender", "testdata", dscChart)

// otherChart is a helmrender fixture chart that is not the DSC chart, as a --chart-dir for the wrong target would be.
var otherChart = filepath.Join("..", "helmrender", "testdata", "umbrella")

// brokenValueRule is a valuePrefix rule whose message does not execute, so check.Values fails on brokenPath.
var brokenValueRule = model.CheckRule{ID: "broken-value-rule", Severity: model.SeverityError, Stage: model.StageReview,
	ValuePrefix: &model.RuleValuePrefix{Prefix: "/elsewhere/", Paths: []model.RulePrefixPath{{Path: brokenPath}}},
	Message:     "{{ .value.missing }}"}

// gateCase is one profile and values file and what the gate must report for them.
type gateCase struct {
	name        string
	environment profile.Environment
	answers     map[string]any
	values      string
	chartDir    string
	// unencodable adds a leaf to the render that does not compose.
	unencodable bool
	// brokenRule adds brokenValueRule to the bundle.
	brokenRule bool
	// brokenDefaults replaces the embedded chart copy with one whose values.yaml does not decode.
	brokenDefaults bool
	// extraRule is added to the bundle when set.
	extraRule *model.CheckRule
	// rules are the rules that must be reported, each exactly once with its layer.
	rules        map[string]model.Layer
	wantBlocking bool
	// ran is whether each layer ran, in schema, rules, render order.
	ran [3]bool
	// reason marks the layers that must give a reason although they ran.
	reason [3]bool
}

func TestValidate(t *testing.T) {
	didKey := map[string]any{"domain.base": testDomain, "did.method": "did:key",
		"did.value": "did:key:z6MkhaXgBZDvotDkL5257faiztiGiC2QtKLGpbnnEGta2doK"}
	cases := []gateCase{
		{name: "no chart skips L3 with an info finding", environment: profile.EnvDevelopment,
			answers: map[string]any{"domain.base": testDomain},
			rules:   map[string]model.Layer{RuleRenderSkipped: model.LayerRender}, ran: [3]bool{true, true, false}},
		{name: "a warning alone does not block", environment: profile.EnvProduction, answers: didKey,
			rules: map[string]model.Layer{didKeyRule: model.LayerRules, RuleRenderSkipped: model.LayerRender},
			ran:   [3]bool{true, true, false}},
		{name: "an L1 error blocks and does not hide L2", environment: profile.EnvProduction, answers: didKey,
			values: schemaError, wantBlocking: true,
			rules: map[string]model.Layer{overrides.RuleSchema: model.LayerSchema, didKeyRule: model.LayerRules},
			ran:   [3]bool{true, true, false}},
		{name: "a compose failure still runs L2", environment: profile.EnvProduction, answers: didKey,
			unencodable: true, wantBlocking: true,
			rules: map[string]model.Layer{RuleLayerFailed: model.LayerSchema, didKeyRule: model.LayerRules},
			ran:   [3]bool{false, true, false}},
		{name: "an L1 error and a template failure both come back", environment: profile.EnvDevelopment,
			answers: map[string]any{"domain.base": testDomain}, values: failValue, chartDir: fixtureChart,
			wantBlocking: true,
			rules: map[string]model.Layer{overrides.RuleSchema: model.LayerSchema,
				helmrender.RuleRenderFailed: model.LayerRender},
			ran: [3]bool{true, true, true}},
		{name: "a chart directory of another chart does not render", environment: profile.EnvDevelopment,
			answers: map[string]any{"domain.base": testDomain}, chartDir: otherChart,
			rules: map[string]model.Layer{RuleRenderNotRun: model.LayerRender}, ran: [3]bool{true, true, false}},
		{name: "failing value rules keep L2 ran with its findings", environment: profile.EnvProduction,
			answers: didKey, values: brokenValues, brokenRule: true, wantBlocking: true,
			rules:  map[string]model.Layer{RuleLayerFailed: model.LayerRules, didKeyRule: model.LayerRules},
			ran:    [3]bool{true, true, false},
			reason: [3]bool{false, true, false}},
		{name: "values that do not coalesce block in L2", environment: profile.EnvProduction,
			answers: didKey, brokenDefaults: true, wantBlocking: true,
			rules:  map[string]model.Layer{RuleLayerFailed: model.LayerRules, didKeyRule: model.LayerRules},
			ran:    [3]bool{true, true, false},
			reason: [3]bool{false, true, false}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Validate(context.Background(), input(t, c))
			assertExplained(t, got.Findings)
			if got.Blocking != c.wantBlocking {
				t.Errorf("blocking = %v, want %v; findings %+v", got.Blocking, c.wantBlocking, got.Findings)
			}
			for rule, layer := range c.rules {
				var n int
				for _, f := range got.Findings {
					if f.Rule == rule && f.Layer == layer {
						n++
					}
				}
				if n != 1 {
					t.Errorf("%d findings of %s in layer %s, want 1; findings %+v", n, rule, layer, got.Findings)
				}
			}
			for i, layer := range []model.Layer{model.LayerSchema, model.LayerRules, model.LayerRender} {
				j := slices.IndexFunc(got.Layers, func(s LayerStatus) bool { return s.Layer == layer })
				wantReason := !c.ran[i] || c.reason[i]
				if j < 0 || got.Layers[j].Ran != c.ran[i] || wantReason && got.Layers[j].Reason == "" {
					t.Errorf("layer %s: status %+v, want ran %v, a reason %v", layer, got.Layers, c.ran[i], wantReason)
				}
			}
		})
	}
}

// environmentRules are the findings about the tool's environment, which point at Review with no field (ADR 0050).
var environmentRules = []string{RuleRenderSkipped, RuleRenderNotRun, RuleLayerFailed, helmrender.RuleDependenciesMissing}

// assertExplained fails t for a finding without a stage, a consequence or a doc, or without a field unless it is about
// the environment or a template failure no key produced, which names its template instead.
func assertExplained(t *testing.T, findings []check.Finding) {
	t.Helper()
	for _, f := range findings {
		if f.Stage == "" || f.Consequence == "" || f.Doc == "" {
			t.Errorf("finding %+v lacks a stage, consequence or doc", f)
		}
		templateOnly := f.Rule == helmrender.RuleRenderFailed && f.Template != ""
		if f.Field == "" && !slices.Contains(environmentRules, f.Rule) && !templateOnly {
			t.Errorf("finding %+v has no field", f)
		}
	}
}

// TestRenderFailureNamesTemplate pins that an L3 failure carries the template and its line.
func TestRenderFailureNamesTemplate(t *testing.T) {
	got := Validate(context.Background(), input(t, gateCase{environment: profile.EnvDevelopment,
		answers: map[string]any{"domain.base": testDomain}, values: failValue, chartDir: fixtureChart}))
	i := slices.IndexFunc(got.Findings, func(f check.Finding) bool { return f.Rule == helmrender.RuleRenderFailed })
	if i < 0 {
		t.Fatalf("no %s finding in %+v", helmrender.RuleRenderFailed, got.Findings)
	}
	if f := got.Findings[i]; !strings.HasSuffix(f.Template, "templates/configmap.yaml") || f.Line == 0 {
		t.Errorf("finding %+v, want the template and its line", f)
	}
}

// TestRenderFailureAttribution pins that an L3 failure naming a values path links the longest prefix of it present in
// the composed values to whoever wrote it, keeps Helm's raw path, and stays on Review when no key produced the value.
func TestRenderFailureAttribution(t *testing.T) {
	const (
		answer = "domain.base"
		// rawPath is what the fixture's broken template reads; brokenLeaf the longest prefix a value can set.
		rawPath    = "broken.leaf.name"
		brokenLeaf = "broken.leaf"
		guard      = "brokenPath: true\n"
		// handLeaf sets broken.leaf on line handLeafLine; handSibling sets broken but not broken.leaf.
		handLeaf     = guard + "broken:\n  leaf: x\n"
		handLeafLine = 3
		handSibling  = guard + "broken:\n  other: 1\n"
	)
	b, _ := dscBundle(t)
	f, ok := b.Foundation(answer)
	if !ok {
		t.Fatalf("no foundation %s", answer)
	}
	written := func(key string, value any) *render.Leaf {
		return &render.Leaf{Path: roundtrip.Path{roundtrip.Key("broken"), roundtrip.Key(key)}, Value: value,
			Provenance: render.Provenance{Foundation: answer, Answers: []string{answer}, Fn: "copy"}}
	}
	cases := []struct {
		name   string
		values string
		// answerLeaf is added to the tree, as if the answer wrote it.
		answerLeaf *render.Leaf
		stage      model.Stage
		field      string
		// pathLine is the line wanted; -1 means any line of the composed file.
		pathLine int
	}{
		{name: "an answer wrote the prefix", values: guard, answerLeaf: written("leaf", "x"), stage: f.Stage,
			field: check.FieldOf(answer), pathLine: -1},
		{name: "a hand override wrote the prefix", values: handLeaf, stage: model.StageReview,
			field: overrides.FieldPrefix + brokenLeaf, pathLine: handLeafLine},
		{name: "no key produced the value", values: guard, stage: model.StageReview},
		{name: "a hand-written mapping lacks the segment", values: handSibling, stage: model.StageReview},
		{name: "an answer-written mapping lacks the segment", values: guard, answerLeaf: written("other", 1),
			stage: model.StageReview},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := input(t, gateCase{environment: profile.EnvDevelopment, answers: map[string]any{answer: testDomain},
				values: c.values, chartDir: fixtureChart})
			if c.answerLeaf != nil {
				in.Tree.Leaves = append(in.Tree.Leaves, *c.answerLeaf)
			}
			got := Validate(context.Background(), in)
			i := slices.IndexFunc(got.Findings, func(f check.Finding) bool { return f.Rule == helmrender.RuleRenderFailed })
			if i < 0 {
				t.Fatalf("no %s finding in %+v", helmrender.RuleRenderFailed, got.Findings)
			}
			g := got.Findings[i]
			lineOK := g.PathLine == c.pathLine || c.pathLine < 0 && g.PathLine > 0
			if g.Path != rawPath || g.Stage != c.stage || g.Field != c.field || !lineOK || g.Template == "" || g.Line == 0 {
				t.Errorf("finding %+v, want path %s, stage %s, field %q, path line %d, a template and its line",
					g, rawPath, c.stage, c.field, c.pathLine)
			}
		})
	}
}

// TestRedact pins that a secret value a finding quotes is replaced, and a value containing another goes whole.
func TestRedact(t *testing.T) {
	const short, long = "s3cret", "s3cret-and-more"
	r := Result{
		Findings: []check.Finding{{Message: "refused " + long + " and " + short}},
		Layers:   []LayerStatus{{Reason: "saw " + short}},
	}
	r.redact([]string{short, long})
	if want := "refused " + redacted + " and " + redacted; r.Findings[0].Message != want {
		t.Errorf("message = %q, want %q", r.Findings[0].Message, want)
	}
	if want := "saw " + redacted; r.Layers[0].Reason != want {
		t.Errorf("reason = %q, want %q", r.Layers[0].Reason, want)
	}
}

// TestRedactsRenderFailure pins that a guarded value from the loaded file never reaches an L3 finding's message.
func TestRedactsRenderFailure(t *testing.T) {
	got := Validate(context.Background(), input(t, gateCase{environment: profile.EnvDevelopment,
		answers: map[string]any{"domain.base": testDomain}, values: superuserValues, chartDir: fixtureChart}))
	i := slices.IndexFunc(got.Findings, func(f check.Finding) bool { return f.Rule == helmrender.RuleRenderFailed })
	if i < 0 {
		t.Fatalf("no %s finding in %+v", helmrender.RuleRenderFailed, got.Findings)
	}
	if m := got.Findings[i].Message; strings.Contains(m, superuserKey) || !strings.Contains(m, redacted) {
		t.Errorf("message = %q, want %q redacted", m, superuserKey)
	}
}

// TestKeepsChartDefaultSecrets pins that a secret only the chart's values.yaml sets is public and stays readable: a
// finding quoting the shipped Vault dev token is not redacted.
func TestKeepsChartDefaultSecrets(t *testing.T) {
	b, _ := dscBundle(t)
	chart, err := model.ChartCopy(bundles.FS, b.Version)
	if err != nil {
		t.Fatal(err)
	}
	defaults, err := validate.Coalesced(chart, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	public := secretValues(b.Guard(), defaults)
	if len(public) == 0 {
		t.Fatal("the shipped chart defaults hold no secret; the test needs one")
	}
	quote := model.CheckRule{ID: "quote-default", Severity: model.SeverityWarning, Stage: model.StageReview,
		ValuePrefix: &model.RuleValuePrefix{Prefix: "/elsewhere/", Paths: []model.RulePrefixPath{{Path: brokenPath}}},
		Message:     "default " + public[0]}
	got := Validate(context.Background(), input(t, gateCase{environment: profile.EnvDevelopment,
		answers: map[string]any{"domain.base": testDomain}, values: brokenValues, extraRule: &quote}))
	i := slices.IndexFunc(got.Findings, func(f check.Finding) bool { return f.Rule == quote.ID })
	if i < 0 {
		t.Fatalf("no %s finding in %+v", quote.ID, got.Findings)
	}
	if m := got.Findings[i].Message; m != quote.Message {
		t.Errorf("message = %q, want %q unredacted", m, quote.Message)
	}
}

// TestSecretValues pins which leaves of the supplied values the shipped guard picks out for redaction.
func TestSecretValues(t *testing.T) {
	const secret = "the-secret"
	cases := []struct {
		name   string
		values any
		want   []string
	}{
		{name: "a refused secretPaths scalar",
			values: map[string]any{"identityhub": map[string]any{"superuser": map[string]any{"key": secret}}},
			want:   []string{secret}},
		{name: "a refused key pattern",
			values: map[string]any{"keycloak": map[string]any{"auth": map[string]any{"adminPassword": secret}}},
			want:   []string{secret}},
		{name: "an env-style element whose name is guarded",
			values: map[string]any{"rainbow": map[string]any{"env": []any{
				map[string]any{"name": "DB_PASSWORD", "value": secret},
				map[string]any{"name": "LOG_LEVEL", "value": "debug"}}}},
			want: []string{secret}},
		{name: "a map-style env key whose name is guarded",
			values: map[string]any{"rainbow": map[string]any{"env": map[string]any{"API_TOKEN": secret, "MODE": "x"}}},
			want:   []string{secret}},
		{name: "a reference key and a plain leaf are not secret",
			values: map[string]any{"keycloak": map[string]any{"auth": map[string]any{"existingSecret": "kc-admin"},
				"realm": map[string]any{"name": "test-realm"}}}},
		{name: "an empty secret is not listed",
			values: map[string]any{"identityhub": map[string]any{"superuser": map[string]any{"key": ""}}}},
		{name: "a value under two secret paths is listed once",
			values: map[string]any{"identityhub": map[string]any{"superuser": map[string]any{"key": secret}},
				"vault": map[string]any{"token": secret}},
			want: []string{secret}},
	}
	b, _ := dscBundle(t)
	guard := b.Guard()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := secretValues(guard, c.values); !slices.Equal(got, c.want) {
				t.Errorf("secretValues = %q, want %q", got, c.want)
			}
		})
	}
}

// dscBundle is the shipped DSC bundle, with every shipped bundle.
func dscBundle(t *testing.T) (model.Bundle, []model.Bundle) {
	t.Helper()
	shipped, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(shipped, func(b model.Bundle) bool { return b.Chart == dscChart })
	if i < 0 {
		t.Fatal("no DSC bundle")
	}
	return shipped[i], shipped
}

// input renders c's profile over its values file against the shipped DSC bundle.
func input(t *testing.T, c gateCase) Input {
	t.Helper()
	b, shipped := dscBundle(t)
	if c.brokenRule {
		b.Checks = append(slices.Clone(b.Checks), brokenValueRule)
	}
	if c.extraRule != nil {
		b.Checks = append(slices.Clone(b.Checks), *c.extraRule)
	}
	chart, err := model.ChartCopy(bundles.FS, b.Version)
	if err != nil {
		t.Fatal(err)
	}
	if c.brokenDefaults {
		chart = fstest.MapFS{model.ChartVersionFile: {Data: []byte(b.Version)},
			model.ChartValuesFile: {Data: []byte(undecodable)}}
	}
	p := profile.Profile{
		Format: profile.FormatVersion,
		Model:  profile.ModelRef{Chart: b.Chart, Version: b.Version, Revision: b.Revision},
		Target: profile.Target{Type: profile.TargetFile, Namespace: "provider", ReleaseName: "provider",
			Chart: b.Chart, ChartVersion: b.Version, Environment: c.environment},
		Answers: c.answers,
	}
	cat, err := p.FeatureCatalogue(shipped)
	if err != nil {
		t.Fatal(err)
	}
	layer := overrides.Empty(b.Guard())
	var res *load.Result
	if c.values != "" {
		root := roundtrip.Path{}
		if res, err = load.Load([]byte(c.values), valuesName, []model.Bundle{b}, load.Options{Root: &root, Bundle: &b}); err != nil {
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
	if c.unencodable {
		tree.Leaves = append(tree.Leaves, render.Leaf{Path: roundtrip.Path{roundtrip.Key(conflictKey), roundtrip.Key(valuesName)}, Value: unencodable})
	}
	return Input{Bundle: b, Profile: p, Options: opts, Tree: tree, Layer: layer, Chart: chart, ChartDir: c.chartDir}
}
