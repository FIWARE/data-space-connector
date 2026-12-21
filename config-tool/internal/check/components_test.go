package check

import (
	"os"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	// componentsFixture declares dependency db with rows app and broker and the rules distinct-db-users,
	// db-host-unresolved, db-schema-unset and postgis-for-broker.
	componentsFixture = "../model/testdata/infrastructure/components.yaml"
	dbField           = model.InfrastructureFieldPrefix + "db"
	featureApp        = "data.app"
	featureBroker     = "data.broker"
	sharedUser        = "dsc"
)

// ruleField is a finding reduced to what these tests compare.
type ruleField struct{ rule, field, message string }

func componentsBundle(t *testing.T) model.Bundle {
	t.Helper()
	data, err := os.ReadFile(componentsFixture)
	if err != nil {
		t.Fatal(err)
	}
	bs, err := model.Versions(fstest.MapFS{"1.0.0/bundle.yaml": {Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	return bs[0]
}

// TestComponentRules covers notEquals, a distinct rule over dbName foundations gated by its when, and componentUnset.
func TestComponentRules(t *testing.T) {
	b := componentsBundle(t)
	hostUnset := func(row, label string) ruleField {
		return ruleField{"db-host-unresolved", dbField + ".host." + row, label + " has no host: answer Host."}
	}
	postgis := ruleField{"postgis-for-broker", dbField + ".postgis", "Confirm that PostGIS is installed."}
	tests := []struct {
		name    string
		mode    string
		answers map[string]any
		// brokerOff turns the broker row's feature off.
		brokerOff bool
		want      []ruleField
	}{
		{name: "no mode"},
		{name: "another mode", mode: model.ModeBundled},
		{name: "external, nothing answered", mode: model.ModeExternal,
			want: []ruleField{hostUnset("app", "App"), hostUnset("broker", "Broker"), postgis}},
		{name: "server resolves every row", mode: model.ModeExternal, answers: map[string]any{"server": "db.example.org"},
			want: []ruleField{postgis}},
		{name: "a row answer resolves its row only", mode: model.ModeExternal, answers: map[string]any{"host.app": "db.example.org"},
			want: []ruleField{hostUnset("broker", "Broker"), postgis}},
		{name: "a row whose feature is off", mode: model.ModeExternal, brokerOff: true,
			want: []ruleField{hostUnset("app", "App")}},
		{name: "postgis confirmed", mode: model.ModeExternal, answers: map[string]any{"server": "db", "postgis": "yes"}},
		{name: "postgis denied", mode: model.ModeExternal, answers: map[string]any{"server": "db", "postgis": "no"},
			want: []ruleField{postgis}},
		// schema is asked only in shared, so the perComponent cases above report no schema finding.
		{name: "shared, schema unset", mode: model.ModeExternal,
			answers: map[string]any{"server": "db", "postgis": "yes", "layout": "shared", "sharedDatabase": "all"},
			want:    []ruleField{{"db-schema-unset", dbField + ".schema.app", "App has no schema: answer Schema."}}},
		{name: "shared, distinct default users", mode: model.ModeExternal,
			answers: map[string]any{"server": "db", "postgis": "yes", "layout": "shared", "sharedDatabase": "all", "schema.app": "app"}},
		{name: "shared, equal users", mode: model.ModeExternal,
			answers: map[string]any{"server": "db", "postgis": "yes", "layout": "shared", "schema.app": "app", "user.app": sharedUser, "user.broker": sharedUser},
			want:    []ruleField{{"distinct-db-users", dbField + ".user.broker", "App and Broker share the user dsc."}}},
		// The given one of the pair is the one to change.
		{name: "shared, one user given", mode: model.ModeExternal,
			answers: map[string]any{"server": "db", "postgis": "yes", "layout": "shared", "schema.app": "app", "user.app": "broker"},
			want:    []ruleField{{"distinct-db-users", dbField + ".user.app", "App and Broker share the user broker."}}},
		// Quoted role names are case-sensitive, so dbName values compare exactly.
		{name: "shared, users differ in case", mode: model.ModeExternal,
			answers: map[string]any{"server": "db", "postgis": "yes", "layout": "shared", "schema.app": "app", "user.app": sharedUser, "user.broker": "DSC"}},
		{name: "per component, equal users", mode: model.ModeExternal,
			answers: map[string]any{"server": "db", "postgis": "yes", "user.app": sharedUser, "user.broker": sharedUser}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Features: map[string]profile.FeatureState{
				featureApp: {Enabled: true}, featureBroker: {Enabled: !tc.brokerOff},
			}}
			if tc.mode != "" {
				p.Infrastructure = map[string]profile.InfraChoice{"db": {Mode: tc.mode, Answers: tc.answers}}
			}
			findings, err := evaluate(t, b, p, render.Options{}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []ruleField
			for _, f := range findings {
				got = append(got, ruleField{f.Rule, f.Field, f.Message})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("findings = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestNotEquals pins that notEquals holds for an unset field and another value, and not for an equal one.
func TestNotEquals(t *testing.T) {
	b := componentsBundle(t)
	w := model.RuleWhen{Field: dbField + ".postgis", NotEquals: "yes"}
	tests := []struct {
		name   string
		answer any
		want   bool
	}{
		{"unset", nil, true},
		{"another value", "no", true},
		{"equal value", "yes", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{}.SetInfraMode("db", model.ModeExternal).SetInfraAnswer("db", "postgis", tc.answer)
			answers, err := render.Answers(b, p)
			if err != nil {
				t.Fatal(err)
			}
			if got := holds(b, b, w, p, answers); got != tc.want {
				t.Errorf("holds = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestUnrecordedFeatureCounts: an unrecorded feature the role recommends or requires (a profile of an older bundle
// revision) counts as on, as in Stage 5 and the render, so its component still needs a database host (ADR 0042).
func TestUnrecordedFeatureCounts(t *testing.T) {
	const (
		rule           = "postgres-host-unresolved"
		postgresDep    = "postgres"
		scorpioFeature = "data.scorpio"
	)
	b := shipped(t)
	scorpioHost := model.InfrastructureFieldPrefix + postgresDep + ".host.scorpio"
	tests := []struct {
		name     string
		features map[string]profile.FeatureState
		cat      model.Bundle
		want     bool
	}{
		{name: "unrecorded recommended", cat: b, want: true},
		{name: "recorded off", cat: b, features: map[string]profile.FeatureState{scorpioFeature: {Source: profile.SourceUser}}},
		{name: "no catalogue reads recorded only"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := withMode(profile.Profile{Role: model.RoleProvider, Features: tc.features}, postgresDep, model.ModeExternal)
			findings, err := evaluate(t, b, p, render.Options{Catalogue: tc.cat}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			got := slices.ContainsFunc(only(findings, rule), func(f Finding) bool { return f.Field == scorpioHost })
			if got != tc.want {
				t.Errorf("%s at %s = %t, want %t; findings %+v", rule, scorpioHost, got, tc.want, only(findings, rule))
			}
		})
	}
}
