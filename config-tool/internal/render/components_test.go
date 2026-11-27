package render

import (
	"reflect"
	"testing"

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
