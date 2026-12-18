// Tests the Advanced rows against the shipped bundles and their embedded chart copies (ADR 0047, Decisions 5 and 6).
package advanced

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	bundles "github.com/FIWARE/data-space-connector/config-tool/model"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	dscChart = "data-space-connector"
	taChart  = "trust-anchor"
)

// shipped is a shipped bundle with its chart copy.
type shipped struct {
	b     model.Bundle
	chart fs.FS
}

// fixture returns the shipped bundles by chart and the catalogue, the bundle that declares the roles.
func fixture(t *testing.T) (map[string]shipped, model.Bundle) {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]shipped{}
	var cat model.Bundle
	for _, b := range bs {
		c, err := model.ChartCopy(bundles.FS, b.Version)
		if err != nil {
			t.Fatal(err)
		}
		out[b.Chart] = shipped{b: b, chart: c}
		if len(b.Roles) > 0 {
			cat = b
		}
	}
	return out, cat
}

// rowsByPath lists feature's rows under answers with an empty layer, keyed by path; cat is merged for s's chart.
func rowsByPath(t *testing.T, s shipped, cat model.Bundle, feature string, answers map[string]any) map[string]Field {
	t.Helper()
	cat = model.MergeBodies(cat, []model.Bundle{s.b}, s.b.Chart, s.b.Version)
	l := overrides.Empty(s.b.Guard())
	fields, err := Fields(s.b, cat, s.chart, feature, answers, render.NewValues(render.Tree{}, l.Result()), l)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Field{}
	for _, f := range fields {
		out[f.Path] = f
	}
	return out
}

func TestFieldsTypedRows(t *testing.T) {
	all, cat := fixture(t)
	tests := []struct {
		name, chart, feature, path string
		want                       Field
	}{
		{"schema integer", dscChart, "dsp.edc", "identityhub.autoscaling.maxReplicas",
			Field{Type: TypeInteger, Source: SourceSchema, Default: 100}},
		{"schema boolean", dscChart, "dsp.edc", "identityhub.autoscaling.enabled",
			Field{Type: TypeBoolean, Source: SourceSchema, Default: false}},
		{"schema string", dscChart, "dsp.edc", "identityhub.image.pullPolicy",
			Field{Type: TypeString, Source: SourceSchema, Default: "IfNotPresent"}},
		{"schema open map", dscChart, "dsp.edc", "identityhub.affinity",
			Field{Type: TypeObject, Source: SourceSchema, Default: map[string]any{}}},
		{"values string", dscChart, "data.scorpio", "scorpio.image.tag",
			Field{Type: TypeString, Source: SourceValues, Default: "java-4.1.10"}},
		{"values boolean", dscChart, "access.policies", "decentralizedIam.odrlAuthorization.apisix.etcd.enabled",
			Field{Type: TypeBoolean, Source: SourceValues, Default: false}},
		{"values list", dscChart, "access.policies", "decentralizedIam.odrlAuthorization.odrl-pap.deployment.additionalVolumes",
			Field{Type: TypeArray, Source: SourceValues}},
		{"trust-anchor integer", taChart, "ta.registry", "trusted-issuers-list.database.port",
			Field{Type: TypeInteger, Source: SourceValues, Default: 5432}},
		{"trust-anchor boolean", taChart, "ta.registry", "trusted-issuers-list.database.persistence",
			Field{Type: TypeBoolean, Source: SourceValues, Default: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := rowsByPath(t, all[tt.chart], cat, tt.feature, nil)[tt.path]
			switch {
			case !ok:
				t.Fatalf("no row %s", tt.path)
			case got.Type != tt.want.Type || got.Source != tt.want.Source:
				t.Errorf("type/source = %s/%s, want %s/%s", got.Type, got.Source, tt.want.Type, tt.want.Source)
			case tt.want.Default != nil && !equal(got.Default, tt.want.Default):
				t.Errorf("default = %#v, want %#v", got.Default, tt.want.Default)
			case got.Value != nil || got.Origin != OriginDefault:
				t.Errorf("value/origin = %v/%s, want nil/%s", got.Value, got.Origin, OriginDefault)
			}
		})
	}
}

func TestFieldsDescription(t *testing.T) {
	all, cat := fixture(t)
	rows := rowsByPath(t, all[dscChart], cat, "data.scorpio", nil)
	if got, want := rows["scorpio.service.type"].Description, "ClusterIP is the recommended type for most clusters"; got != want {
		t.Errorf("description = %q, want %q", got, want)
	}
}

// TestFieldsExcluded pins Decision 6: no row overlaps a list the render composes, and its siblings stay rows.
func TestFieldsExcluded(t *testing.T) {
	all, cat := fixture(t)
	tests := []struct {
		feature, list, sibling string
	}{
		{"data.scorpio", "scorpio.additionalEnvVars", "scorpio.image.tag"},
		{"identity.vcoperator", "vc-operator.extraEnvVars", "vcCredentials.issuer.name"},
		{"access.policies", "decentralizedIam.odrlAuthorization.apisix.routes",
			"decentralizedIam.odrlAuthorization.apisix.etcd.enabled"},
	}
	for _, tt := range tests {
		t.Run(tt.list, func(t *testing.T) {
			s := all[dscChart]
			list := mustPath(t, tt.list)
			rows := rowsByPath(t, s, cat, tt.feature, nil)
			for p := range rows {
				if overlaps(mustPath(t, p), list) {
					t.Errorf("row %s overlaps the rendered list", p)
				}
			}
			if _, ok := rows[tt.sibling]; !ok {
				t.Errorf("sibling %s is missing", tt.sibling)
			}
			if !Owned(s.b, cat, nil, list) {
				t.Error("Owned = false, want true")
			}
		})
	}
}

// TestFieldsGatedTargets pins that a target gated by Only or When is written only while its gate holds, so the keys
// resources.profile custom or an unchosen infra mode leaves to the user are rows and free for Add a key.
func TestFieldsGatedTargets(t *testing.T) {
	all, cat := fixture(t)
	s := all[dscChart]
	tests := []struct {
		name, answer, value, feature, path string
		written                            bool
	}{
		{"resources custom", "resources.profile", "custom", "identity.issuer", "keycloak.resources", false},
		{"resources production", "resources.profile", "production", "identity.issuer", "keycloak.resources", true},
		{"postgres bundled", "infra.postgres.mode", "bundled", "data.scorpio", "scorpio.db.dbhost", false},
		{"postgres external", "infra.postgres.mode", "external", "data.scorpio", "scorpio.db.dbhost", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			answers := map[string]any{tt.answer: tt.value}
			p := mustPath(t, tt.path)
			if got := Owned(s.b, cat, answers, p); got != tt.written {
				t.Errorf("Owned = %v, want %v", got, tt.written)
			}
			rows := rowsByPath(t, s, cat, tt.feature, answers)
			hasRow := slices.ContainsFunc(slices.Collect(maps.Keys(rows)), func(r string) bool { return overlaps(mustPath(t, r), p) })
			if hasRow == tt.written {
				t.Errorf("row at or below %s = %v, want %v", tt.path, hasRow, !tt.written)
			}
			if n, err := Count(s.b, cat, s.chart, tt.feature, answers); err != nil || n != len(rows) {
				t.Errorf("Count = %d, %v, want %d", n, err, len(rows))
			}
		})
	}
}

// TestFieldsGuardJudgesRows pins that the guard refuses a row, never a mapping walked through: the marketplace's
// token mapping keeps its enabled row.
func TestFieldsGuardJudgesRows(t *testing.T) {
	all, cat := fixture(t)
	s := all[dscChart]
	rows := rowsByPath(t, s, cat, "market.local", nil)
	var found []string
	for p, f := range rows {
		if strings.HasSuffix(p, ".token.enabled") && f.Type == TypeBoolean {
			found = append(found, p)
		}
	}
	if len(found) == 0 {
		t.Error("no token.enabled row below the marketplace")
	}
	for _, p := range found {
		if !s.b.Guard().Refuses(mustPath(t, strings.TrimSuffix(p, ".enabled"))) {
			t.Errorf("%s: the guard does not refuse its parent, so the row proves nothing", p)
		}
	}
}

func TestFieldsOtherFeatureKeys(t *testing.T) {
	all, cat := fixture(t)
	if rows := rowsByPath(t, all[taChart], cat, "ta.registry", nil); len(rows) == 0 {
		t.Fatal("ta.registry lists no rows")
	} else {
		for p := range rows {
			if hasPrefix(mustPath(t, p), mustPath(t, "trusted-issuers-list.ingress.til")) {
				t.Errorf("row %s belongs to ta.onboarding", p)
			}
		}
	}
}

// TestFieldsNeverWrittenOrSecret walks every feature of every shipped bundle.
func TestFieldsNeverWrittenOrSecret(t *testing.T) {
	all, cat := fixture(t)
	for _, f := range cat.Features {
		s := all[f.Chart]
		cat := model.MergeBodies(cat, []model.Bundle{s.b}, s.b.Chart, s.b.Version)
		t.Run(f.ID, func(t *testing.T) {
			rows := rowsByPath(t, s, cat, f.ID, nil)
			n, err := Count(s.b, cat, s.chart, f.ID, nil)
			if err != nil || n != len(rows) {
				t.Errorf("Count = %d, %v, want %d", n, err, len(rows))
			}
			for path := range rows {
				p := mustPath(t, path)
				if Owned(s.b, cat, nil, p) {
					t.Errorf("row %s is a written path", path)
				}
				if s.b.Guard().Refuses(p) {
					t.Errorf("row %s is a guarded secret", path)
				}
			}
		})
	}
}

func TestOwned(t *testing.T) {
	all, cat := fixture(t)
	b := all[dscChart].b
	if !slices.ContainsFunc(b.CompiledFoundations(), func(f model.CompiledFoundation) bool { return len(f.Targets) > 0 }) {
		t.Fatal("no foundation target")
	}
	target := b.CompiledFoundations()[0].Targets[0].Path
	tests := []struct {
		name string
		path roundtrip.Path
		want bool
	}{
		{"a foundation target", target, true},
		{"below a foundation target", appendKey(target, "x"), true},
		{"an ancestor of a target", target[:1], true},
		{"a free key", mustPath(t, "scorpio.image.tag"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Owned(b, cat, nil, tt.path); got != tt.want {
				t.Errorf("Owned(%s) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

// providerFile is a corpus file whose load holds both loaded overrides and loaded leaves that are not overrides.
const providerFile = "../../../k3s/provider.yaml"

// TestFieldsOrigin pins that a row has an origin only when it is exactly one listed override, which is all
// DELETE /api/overrides removes.
func TestFieldsOrigin(t *testing.T) {
	all, cat := fixture(t)
	s := all[dscChart]
	src, err := os.ReadFile(providerFile)
	if err != nil {
		t.Fatal(err)
	}
	res, err := load.Load(src, filepath.Base(providerFile), []model.Bundle{s.b}, load.Options{})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := overrides.FromLoad(res, s.b.Guard())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		layer   overrides.Layer
		set     string
		feature string
		path    string
		want    overrides.Origin
	}{
		{name: "hand edit of the row", layer: overrides.Empty(s.b.Guard()), set: "scorpio.image.tag", feature: "data.scorpio", path: "scorpio.image.tag", want: overrides.OriginHand},
		{name: "hand edit below an object row", layer: overrides.Empty(s.b.Guard()), set: "keycloak.signingKey.zzKey", feature: "identity.issuer", path: "keycloak.signingKey", want: OriginDefault},
		{name: "loaded override", layer: loaded, feature: "data.scorpio", path: "scorpio.db.user", want: overrides.OriginLoaded},
		{name: "loaded leaf that is no override", layer: loaded, feature: "identity.issuer", path: "keycloak.realm.clients", want: OriginDefault},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := tt.layer
			if tt.set != "" {
				if l, err = l.Set(mustPath(t, tt.set), "custom"); err != nil {
					t.Fatal(err)
				}
			}
			fields, err := Fields(s.b, cat, s.chart, tt.feature, nil, render.NewValues(render.Tree{}, l.Result()), l)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(fields, func(f Field) bool { return f.Path == tt.path })
			if i < 0 {
				t.Fatalf("no row %s", tt.path)
			}
			if got := fields[i]; got.Origin != tt.want || got.Value == nil {
				t.Errorf("origin/value = %s/%v, want %s and a value", got.Origin, got.Value, tt.want)
			}
		})
	}
}

func TestFieldsUnknownFeature(t *testing.T) {
	all, cat := fixture(t)
	s := all[taChart]
	if _, err := Fields(s.b, cat, s.chart, "data.scorpio", nil, render.Values{}, overrides.Empty(s.b.Guard())); !errors.Is(err, ErrUnknownFeature) {
		t.Errorf("err = %v, want ErrUnknownFeature", err)
	}
}

// TestVisitSchema covers schema shapes the shipped schema lacks: enums, nullable types and closed objects.
func TestVisitSchema(t *testing.T) {
	const values = `app:
  # -- the mode
  mode: fast
  # @schema
  # type: [integer, "null"]
  # @schema
  # -- replicas, empty for the default
  replicas:
`
	const schema = `{"properties": {"app": {"type": "object", "properties": {
  "mode": {"type": "string", "enum": ["fast", "safe"], "default": "fast", "description": "the mode"},
  "replicas": {"type": ["integer", "null"]},
  "image": {"type": "string", "description": "the image to run.\nUsually a digest.\n\nBoth sources can be  used."},
  "closed": {"type": "object", "additionalProperties": false},
  "labels": {"type": "object", "additionalProperties": true}
}}}}`
	chart := fstest.MapFS{
		model.ChartSchemaFile: {Data: []byte(schema)},
		model.ChartValuesFile: {Data: []byte(values)},
	}
	sch, root, err := readChart(chart)
	if err != nil {
		t.Fatal(err)
	}
	app := mustPath(t, "app")
	s := &scope{keys: []featureKey{{path: app}}, schema: sch}
	sub, _ := schemaAt(sch, app)
	val, comment := valuesAt(root, app)
	s.visit(app, sub, val, comment)
	got := map[string]Field{}
	for _, r := range s.rows {
		got[r.field.Path] = r.field
	}
	tests := []struct {
		path string
		want Field
	}{
		{"app.mode", Field{Type: TypeString, Enum: []any{"fast", "safe"}, Default: "fast", Description: "the mode"}},
		{"app.replicas", Field{Type: TypeInteger, Description: "replicas, empty for the default"}},
		{"app.labels", Field{Type: TypeObject}},
		{"app.image", Field{Type: TypeString, Description: "the image to run. Usually a digest. Both sources can be used."}},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			f, ok := got[tt.path]
			switch {
			case !ok:
				t.Fatal("no row")
			case f.Type != tt.want.Type || f.Source != SourceSchema || f.Description != tt.want.Description:
				t.Errorf("row = %+v, want %+v", f, tt.want)
			case !equal(f.Enum, tt.want.Enum) || !equal(f.Default, tt.want.Default):
				t.Errorf("enum/default = %v/%v, want %v/%v", f.Enum, f.Default, tt.want.Enum, tt.want.Default)
			}
		})
	}
	if _, ok := got["app.closed"]; ok {
		t.Error("a closed object without properties is a row")
	}
}

func TestDescribe(t *testing.T) {
	tests := []struct{ name, comment, want string }{
		{"helm-docs marker", "# -- one line", "one line"},
		{"continuation", "# -- first\n# second", "first second"},
		{"last paragraph", "# section header\n\n# -- the key", "the key"},
		{"schema block", "# @schema\n# type: object\n# @schema\n# -- the map", "the map"},
		{"none", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describe(tt.comment); got != tt.want {
				t.Errorf("describe = %q, want %q", got, tt.want)
			}
		})
	}
}

func mustPath(t *testing.T, s string) roundtrip.Path {
	t.Helper()
	p, err := roundtrip.ParsePath(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// equal compares decoded YAML/JSON values.
func equal(a, b any) bool {
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, equal)
	case map[string]any:
		y, ok := b.(map[string]any)
		return ok && len(x) == len(y)
	}
	return a == b
}
