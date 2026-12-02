package check

import (
	"reflect"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	mongoDep         = "mongo"
	mongoField       = model.InfrastructureFieldPrefix + mongoDep
	mongoForMarket   = "mongo-for-local-marketplace"
	mongoServerUnset = "mongo-server-unset"
)

// mongoProfile chooses mode with answers, with the local marketplace on or off.
func mongoProfile(market bool, mode string, answers map[string]any) profile.Profile {
	p := profile.Profile{Features: map[string]profile.FeatureState{marketFeature: {Enabled: market}}}
	if mode != "" {
		p.Infrastructure = map[string]profile.InfraChoice{mongoDep: {Mode: mode, Answers: answers}}
	}
	return p
}

func TestMongoRules(t *testing.T) {
	b := shipped(t)
	server := map[string]any{"server": "mongo.example.org"}
	tests := []struct {
		name string
		p    profile.Profile
		// want holds "<rule> <field>" per finding.
		want []string
	}{
		{"marketplace, no mode", mongoProfile(true, "", nil), []string{mongoForMarket + " " + mongoField}},
		{"no marketplace, no mode", mongoProfile(false, "", nil), nil},
		{"bundled", mongoProfile(true, model.ModeBundled, nil), nil},
		{"cluster", mongoProfile(true, model.ModeCluster, nil), nil},
		{"external, server unset", mongoProfile(true, model.ModeExternal, nil), []string{mongoServerUnset + " " + mongoField + ".server"}},
		{"external, server set", mongoProfile(true, model.ModeExternal, server), nil},
		{"external, no marketplace", mongoProfile(false, model.ModeExternal, nil), nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings, err := Evaluate(b, tc.p, render.Options{}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []Finding
			var keys []string
			for _, f := range findings {
				if f.Rule == mongoForMarket || f.Rule == mongoServerUnset {
					got = append(got, f)
					keys = append(keys, f.Rule+" "+f.Field)
				}
			}
			if !reflect.DeepEqual(keys, tc.want) {
				t.Errorf("findings = %v, want %v", keys, tc.want)
			}
			if Blocking(got) != (len(tc.want) > 0) {
				t.Errorf("Blocking = %v, want %v", Blocking(got), len(tc.want) > 0)
			}
		})
	}
}
