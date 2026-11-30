package render

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

func TestRenderComponentElementFollowsMode(t *testing.T) {
	b := modelFixture(t, "testdata/components-element.yaml")
	base := map[string]any{"broker.env[0].name": "LOG_LEVEL", "broker.env[0].value": "info"}
	tests := []struct {
		name    string
		mode    string
		answers map[string]any
		want    map[string]any
	}{
		{name: "no mode", want: map[string]any{}},
		{name: "another mode", mode: model.ModeBundled, want: map[string]any{}},
		{name: "row default", mode: model.ModeExternal,
			want: map[string]any{"broker.env[1].name": "DBNAME", "broker.env[1].value": "brokerdb"}},
		{name: "row answer", mode: model.ModeExternal, answers: map[string]any{"database.broker": "other"},
			want: map[string]any{"broker.env[1].name": "DBNAME", "broker.env[1].value": "other"}},
		{name: "schema in shared", mode: model.ModeExternal, answers: map[string]any{"layout": "shared", "schema.broker": "mine"},
			want: map[string]any{"broker.env[1].name": "DBNAME", "broker.env[1].value": "brokerdb", "broker.schema": "mine"}},
		// A stale answer of a question whose when fails: render resolves it, so only the target's When drops it.
		{name: "schema answer outside shared", mode: model.ModeExternal, answers: map[string]any{"schema.broker": "mine"},
			want: map[string]any{"broker.env[1].name": "DBNAME", "broker.env[1].value": "brokerdb"}},
		{name: "shared database in shared", mode: model.ModeExternal, answers: map[string]any{"layout": "shared", "sharedDatabase": "all"},
			want: map[string]any{"broker.env[1].name": "DBNAME", "broker.env[1].value": "brokerdb", "broker.shared": "all"}},
		{name: "shared database answer outside shared", mode: model.ModeExternal, answers: map[string]any{"sharedDatabase": "all"},
			want: map[string]any{"broker.env[1].name": "DBNAME", "broker.env[1].value": "brokerdb"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: profile.Target{Namespace: infraNS}}
			if tc.mode != "" {
				p.Infrastructure = map[string]profile.InfraChoice{"db": {Mode: tc.mode, Answers: tc.answers}}
			}
			tree, err := Render(b, p, Options{})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]any{}
			for _, l := range tree.Leaves {
				got[l.Path.String()] = l.Value
			}
			if len(tc.want) > 0 {
				for k, v := range base {
					tc.want[k] = v
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("leaves = %v, want %v", got, tc.want)
			}
			if len(tree.Withheld) > 0 {
				t.Errorf("withheld = %+v, want none", tree.Withheld)
			}
		})
	}
}

// componentsFixture is the model's two-row database fixture: app follows the layout, broker has fixedDefaults: [database].
const componentsFixture = "../model/testdata/infrastructure/components.yaml"

// TestRenderComponentDefaults pins the layout-driven database defaults, a row answer overriding every default and
// the YAML type each port fn writes.
func TestRenderComponentDefaults(t *testing.T) {
	b := modelFixture(t, componentsFixture)
	const release = "dsc"
	tests := []struct {
		name    string
		answers map[string]any
		want    map[string]any
	}{
		{name: "per component", answers: map[string]any{"server": "db"},
			want: map[string]any{"app.db.url": "jdbc:postgresql://db:5432/appdb", "broker.db.name": "brokerdb"}},
		{name: "shared moves app, not broker", answers: map[string]any{"server": "db", "layout": "shared", "sharedDatabase": "all"},
			want: map[string]any{"app.db.url": "jdbc:postgresql://db:5432/all", "broker.db.name": "brokerdb"}},
		{name: "row answers override every default",
			answers: map[string]any{"server": "db", "layout": "shared", "sharedDatabase": "all", "host.app": "pg", "port.app": "6543",
				"database.app": "mine", "database.broker": "theirs"},
			want: map[string]any{"app.db.url": "jdbc:postgresql://pg:6543/mine", "app.db.port": 6543, "broker.db.name": "theirs"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: profile.Target{ReleaseName: release},
				Infrastructure: map[string]profile.InfraChoice{"db": {Mode: model.ModeExternal, Answers: tc.answers}}}
			tree, err := Render(b, p, Options{})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]any{}
			for _, l := range tree.Leaves {
				got[l.Path.String()] = l.Value
			}
			want := map[string]any{"app.db.port": 5432, "app.db.user": "app", "app.db.existingSecret": release + "-app-db",
				"app.db.passwordKey": "password", "broker.db.host": "db", "broker.db.ssl": "require", "postgres.enabled": false}
			for k, v := range tc.want {
				want[k] = v
			}
			for k, v := range want {
				if !reflect.DeepEqual(got[k], v) {
					t.Errorf("%s = %#v, want %#v", k, got[k], v)
				}
			}
		})
	}
}

// intBundle writes a hostname answer through fn int, so only a numeric answer renders.
const intBundle = `chart: c
version: 1.0.0
revision: 1
topLevelKeys: [x]
foundations:
  - {id: a, stage: foundations, type: hostname, label: A, targets: [{path: x.port, fn: int, args: ["{{ .a }}"]}]}
`

// TestRenderInt pins that fn int writes a YAML integer and fails the render on anything else, a bundle bug.
func TestRenderInt(t *testing.T) {
	bs, err := model.Versions(fstest.MapFS{"1.0.0/bundle.yaml": {Data: []byte(intBundle)}})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		answer  string
		want    any
		wantErr bool
	}{
		{"8080", 8080, false},
		{"db.example.org", nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.answer, func(t *testing.T) {
			tree, err := Render(bs[0], profile.Profile{Answers: map[string]any{"a": tc.answer}}, Options{})
			if (err != nil) != tc.wantErr {
				t.Fatalf("Render error = %v, want error %v", err, tc.wantErr)
			}
			if err == nil && (len(tree.Leaves) != 1 || tree.Leaves[0].Value != tc.want) {
				t.Errorf("leaves = %+v, want x.port = %#v", tree.Leaves, tc.want)
			}
		})
	}
}
