package model

import (
	"reflect"
	"slices"
	"testing"
)

const (
	validComponents   = "testdata/infrastructure/components.yaml"
	invalidComponents = "testdata/infrastructure/components-invalid.yaml"
	dbMode            = "infra.db.mode"
	dbLayout          = "infra.db.layout"
)

func TestComponentsCompile(t *testing.T) {
	b := loadFixture(t, validComponents)
	if got, want := len(b.Foundations), 2; got != want {
		t.Errorf("declared foundations = %d, want %d: the Stage 3 list must not change", got, want)
	}
	var compiled []string
	for _, f := range b.CompiledFoundations() {
		compiled = append(compiled, f.ID)
	}
	want := []string{
		"pair.db", "pair.host",
		dbMode, "infra.db.server", "infra.db.serverPort", "infra.db.ssl", dbLayout, "infra.db.sharedDatabase", "infra.db.postgis",
		"infra.db.host.app", "infra.db.port.app", "infra.db.database.app", "infra.db.user.app", "infra.db.schema.app", "infra.db.secret.app",
		"infra.db.host.broker", "infra.db.database.broker", "infra.db.user.broker", "infra.db.secret.broker",
		"infra.cache.mode",
	}
	if !reflect.DeepEqual(compiled, want) {
		t.Errorf("CompiledFoundations = %v, want %v", compiled, want)
	}
	if got := InfraComponentQuestionID("db", "host", "app"); got != "infra.db.host.app" {
		t.Errorf("InfraComponentQuestionID = %q, want infra.db.host.app", got)
	}
	external := []TargetCondition{{ID: dbMode, Equals: ModeExternal}}
	shared := append(slices.Clone(external), TargetCondition{ID: dbLayout, Equals: "shared"})
	for _, id := range want[3 : len(want)-1] {
		wantAsked := external
		if id == "infra.db.sharedDatabase" || id == "infra.db.schema.app" {
			wantAsked = shared
		}
		if f, _ := b.Foundation(id); !reflect.DeepEqual(f.AskedWhen, wantAsked) {
			t.Errorf("%s: AskedWhen = %v, want %v", id, f.AskedWhen, wantAsked)
		}
	}
	mode, _ := b.Foundation(dbMode)
	var paths []string
	for _, ct := range mode.Targets {
		paths = append(paths, ct.Path.String())
		if ct.Path.String() == "app.db.port" && ct.Fn != FnInt {
			t.Errorf("app.db.port: fn = %s, want %s", ct.Fn, FnInt)
		}
	}
	wantPaths := []string{"postgres.enabled", "postgres.enabled", "app.db.url", "app.db.port", "app.db.user", "app.db.existingSecret",
		"app.db.passwordKey", "broker.db.host", "broker.db.name", "broker.db.ssl", "broker.env"}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Errorf("mode targets = %v, want %v: the rows' targets join the mode's", paths, wantPaths)
	}
	for _, ct := range mode.Targets[2:] {
		if !reflect.DeepEqual(ct.When, external) {
			t.Errorf("%s: When = %v, want %v", ct.Path, ct.When, external)
		}
	}
	env := mode.Targets[len(mode.Targets)-1]
	if env.Element == nil || env.Element.Key != "DBNAME" || env.Element.KeyField != "name" {
		t.Fatalf("broker.env: element = %+v, want key DBNAME under key field name", env.Element)
	}
	if want := []string{"infra.db.database.broker"}; !reflect.DeepEqual(env.Refs, want) {
		t.Errorf("broker.env: refs = %v, want %v", env.Refs, want)
	}
}

func TestComponentDefaults(t *testing.T) {
	b := loadFixture(t, validComponents)
	sharedWhen := &Condition{ID: dbLayout, Equals: "shared"}
	type entry struct {
		source string
		when   *Condition
	}
	tests := []struct {
		id      string
		want    []entry
		refs    []string
		feature []string
	}{
		{"infra.db.database.app", []entry{{"{{ .infra.db.sharedDatabase }}", sharedWhen}, {"appdb", nil}},
			[]string{dbLayout, dbMode, "infra.db.sharedDatabase"}, []string{"data.app"}},
		{"infra.db.database.broker", []entry{{"brokerdb", nil}}, []string{dbMode}, []string{"data.app", "data.broker"}},
		{"infra.db.host.app", []entry{{"{{ .infra.db.server }}", nil}}, []string{dbMode, "infra.db.server"}, []string{"data.app"}},
		{"infra.db.user.broker", []entry{{"broker", nil}}, []string{dbMode}, []string{"data.app", "data.broker"}},
		{"infra.db.secret.app", []entry{{"{{ .target.release }}-app-db", nil}}, []string{dbMode, RefTargetRelease}, []string{"data.app"}},
		{"infra.db.serverPort", []entry{{"5432", nil}}, []string{dbMode}, []string{"data.app"}},
		{"infra.db.postgis", nil, []string{dbMode}, []string{"data.app", "data.broker"}},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			f, ok := b.Foundation(tc.id)
			if !ok {
				t.Fatalf("Foundation(%s) is missing", tc.id)
			}
			var got []entry
			for _, d := range f.Defaults() {
				got = append(got, entry{d.Source(), d.When})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Defaults() = %+v, want %+v", got, tc.want)
			}
			if !reflect.DeepEqual(f.DefaultRefs(), tc.refs) {
				t.Errorf("DefaultRefs() = %v, want %v", f.DefaultRefs(), tc.refs)
			}
			if !reflect.DeepEqual(f.Features, tc.feature) {
				t.Errorf("Features = %v, want %v", f.Features, tc.feature)
			}
		})
	}
	if mode, _ := b.Foundation(dbMode); !reflect.DeepEqual(mode.Features, []string{"data.app"}) {
		t.Errorf("mode Features = %v, want the dependency's", mode.Features)
	}
}

func TestActiveDefault(t *testing.T) {
	b := loadFixture(t, validComponents)
	const sharedTpl = "{{ .infra.db.sharedDatabase }}"
	external := map[string]any{dbMode: ModeExternal, dbLayout: "perComponent"}
	shared := map[string]any{dbMode: ModeExternal, dbLayout: "shared"}
	sharedSet := map[string]any{dbMode: ModeExternal, dbLayout: "shared", "infra.db.sharedDatabase": "common"}
	tests := []struct {
		name, id string
		answers  map[string]any
		reserved bool
		want     string
		ok       bool
	}{
		{"per component skips the unresolved shared entry", "infra.db.database.app", external, false, "appdb", true},
		{"shared takes the shared database", "infra.db.database.app", sharedSet, false, sharedTpl, true},
		{"shared without a shared database falls through", "infra.db.database.app", shared, false, "appdb", true},
		{"fixed default ignores the layout", "infra.db.database.broker", sharedSet, false, "brokerdb", true},
		{"another mode derives nothing", "infra.db.database.app", map[string]any{dbMode: ModeBundled}, false, "", false},
		{"a reserved ref resolves", "infra.db.secret.app", external, true, "{{ .target.release }}-app-db", true},
		{"an unresolved reserved ref derives nothing", "infra.db.secret.app", external, false, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := b.Foundation(tc.id)
			resolved := func(ids []string) bool {
				return !slices.ContainsFunc(ids, func(id string) bool {
					_, ok := tc.answers[id]
					return !ok && !(tc.reserved && id == RefTargetRelease)
				})
			}
			d, ok := f.ActiveDefault(tc.answers, resolved)
			if ok != tc.ok || d.Source() != tc.want {
				t.Errorf("ActiveDefault = %q, %v; want %q, %v", d.Source(), ok, tc.want, tc.ok)
			}
		})
	}
}

func TestComponentRequirements(t *testing.T) {
	b := loadFixture(t, validComponents)
	external := []TargetCondition{{ID: dbMode, Equals: ModeExternal}}
	type req struct {
		refs, keys []string
		purpose    string
	}
	var got []req
	for _, r := range b.Requirements() {
		if !reflect.DeepEqual(r.When, external) {
			t.Errorf("requirement %v: When = %v, want %v", r.Refs, r.When, external)
		}
		got = append(got, req{r.Refs, r.Keys, r.Purpose})
	}
	want := []req{
		{[]string{"infra.db.secret.app"}, []string{"password"}, "The password of the app's role."},
		{[]string{"infra.db.secret.broker"}, []string{"username", "password"}, "The broker's role and its password."},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Requirements = %+v, want %+v", got, want)
	}
	answers := map[string]any{dbMode: ModeExternal, "infra.db.secret.app": "dsc-app-db"}
	if name, _, ok, err := b.Requirements()[0].Resolve(answers); err != nil || !ok || name != "dsc-app-db" {
		t.Errorf("Resolve = %q, %v, %v; want the answer as the name", name, ok, err)
	}
}

func TestComponentRules(t *testing.T) {
	b := loadFixture(t, validComponents)
	rs := b.CheckRules()
	byID := map[string]CheckRule{}
	for _, r := range rs {
		byID[r.ID] = r
	}
	distinct := byID["distinct-db-users"]
	if ids := b.DistinctIDs(distinct); !slices.Equal(ids, []string{"infra.db.user.app", "infra.db.user.broker"}) {
		t.Errorf("DistinctIDs = %v, want both user rows", ids)
	}
	msg, err := distinct.RenderMessage(map[string]string{MessageFirst: "App", MessageSecond: "Broker", MessageValue: "dsc"})
	if want := "App and Broker share the user dsc."; err != nil || msg != want {
		t.Errorf("distinct message = %q, %v; want %q", msg, err, want)
	}
	unset := byID["db-host-unresolved"]
	if want := (&RuleComponentUnset{Dependency: "db", Question: "host"}); !reflect.DeepEqual(unset.ComponentUnset, want) {
		t.Errorf("componentUnset = %+v, want %+v", unset.ComponentUnset, want)
	}
	msg, err = unset.RenderMessage(map[string]string{MessageComponent: "App", MessageField: "Server"})
	if want := "App has no host: answer Server."; err != nil || msg != want {
		t.Errorf("componentUnset message = %q, %v; want %q", msg, err, want)
	}
	if w := byID["postgis-for-broker"].When[2]; w != (RuleWhen{Field: "infrastructure.db.postgis", NotEquals: "yes"}) {
		t.Errorf("when[2] = %+v, want notEquals yes", w)
	}
}

func TestComponentsValidation(t *testing.T) {
	testOverrides(t, validComponents, invalidComponents)
}
