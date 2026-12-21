package check

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	mongoDep         = "mongo"
	mongoField       = model.InfrastructureFieldPrefix + mongoDep
	mongoServerUnset = "mongo-server-unset"

	needsOff      = "feature-needs-dependency"
	needsExcluded = "feature-dependency-excluded"
	unsatisfied   = "feature-unsatisfied"

	vaultDep          = "vault"
	otlpDep           = "otlp"
	walletsFeature    = "identity.wallets"
	managementFeature = "contract.management"
	tmforumFeature    = "contract.tmforum"
	externalFeature   = "data.external"
	policiesFeature   = "access.policies"
	consumerRole      = "consumer"
	postgresOffValues = "decentralizedIam:\n  vcAuthentication:\n    postgres-operator:\n      enabled: false\n"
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
		{"marketplace, no mode", mongoProfile(true, "", nil), []string{needsOff + " " + mongoField}},
		{"no marketplace, no mode", mongoProfile(false, "", nil), nil},
		{"bundled", mongoProfile(true, model.ModeBundled, nil), nil},
		{"cluster", mongoProfile(true, model.ModeCluster, nil), nil},
		{"external, server unset", mongoProfile(true, model.ModeExternal, nil), []string{mongoServerUnset + " " + mongoField + ".server"}},
		{"external, server set", mongoProfile(true, model.ModeExternal, server), nil},
		{"external, no marketplace", mongoProfile(false, model.ModeExternal, nil), nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings, err := evaluate(t, b, tc.p, render.Options{}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []Finding
			var keys []string
			for _, f := range findings {
				if f.Rule == needsOff || f.Rule == mongoServerUnset {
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

// features records each id as on or off with source.
func features(source profile.FeatureSource, states map[string]bool) map[string]profile.FeatureState {
	out := make(map[string]profile.FeatureState, len(states))
	for id, on := range states {
		out[id] = profile.FeatureState{Enabled: on, Source: source}
	}
	return out
}

// TestNeeds pins the needs and featureConsistency kinds (ADR 0043): a need is met by a chosen mode, the chart
// default or an impliedBy, never by a loaded owner switch; only a deliberate choice is reported as excluded.
func TestNeeds(t *testing.T) {
	const (
		edcFeature     = "dsp.edc"
		tracingFeature = "obs.tracing"
	)
	b := shipped(t)
	on := func(ids ...string) map[string]profile.FeatureState {
		m := map[string]bool{}
		for _, id := range ids {
			m[id] = true
		}
		return features(profile.SourceUser, m)
	}
	withModes := func(fs map[string]profile.FeatureState, modes map[string]string) profile.Profile {
		p := profile.Profile{Features: fs}
		for dep, mode := range modes {
			p = withMode(p, dep, mode)
		}
		return p
	}
	consumer := func(fs map[string]profile.FeatureState) profile.Profile {
		return profile.Profile{Role: consumerRole, Features: fs}
	}
	tests := []struct {
		name   string
		p      profile.Profile
		loaded string
		// want holds "<rule> <field>" per finding; wantText a substring of the first one's message.
		want     []string
		wantText string
	}{
		{"marketplace, mongo unset", withModes(on(marketFeature, tmforumFeature), nil), "",
			[]string{needsOff + " " + mongoField}, "MongoDB"},
		{"marketplace, mongo bundled", withModes(on(marketFeature, tmforumFeature), map[string]string{mongoDep: model.ModeBundled}), "", nil, ""},
		{"marketplace, mongo cluster", withModes(on(marketFeature, tmforumFeature), map[string]string{mongoDep: model.ModeCluster}), "", nil, ""},
		{"marketplace, mongo external", withModes(on(marketFeature, tmforumFeature), map[string]string{mongoDep: model.ModeExternal}), "", nil, ""},
		{"marketplace off", withModes(features(profile.SourceUser, map[string]bool{marketFeature: false}), nil), "", nil, ""},
		{"issuer, postgres chart default", withModes(on(issuerFeature), nil), "", nil, ""},
		{"issuer, loaded file turns postgres off", withModes(on(issuerFeature), nil), postgresOffValues,
			[]string{needsOff + " " + model.InfrastructureFieldPrefix + postgresDep}, "PostgreSQL"},
		{"issuer and policies, loaded file turns postgres off", withModes(on(issuerFeature, policiesFeature), nil), postgresOffValues,
			[]string{needsOff + " " + model.InfrastructureFieldPrefix + postgresDep, needsOff + " " + model.InfrastructureFieldPrefix + postgresDep},
			"no way to run it is chosen"},
		{"tracing, otlp unset", withModes(on(tracingFeature), nil), "", nil, ""},
		{"tracing, otlp external", withModes(on(tracingFeature), map[string]string{otlpDep: model.ModeExternal}), "", nil, ""},
		{"edc, vault unset", withModes(on(edcFeature), nil), "",
			[]string{needsOff + " " + model.InfrastructureFieldPrefix + vaultDep}, "Secret store"},
		{"wallets user-on, external keycloak", withModes(map[string]profile.FeatureState{
			issuerFeature:  {Enabled: true, Source: profile.SourcePreset},
			walletsFeature: {Enabled: true, Source: profile.SourceUser},
		}, map[string]string{keycloakDep: model.ModeExternal}), "",
			[]string{needsExcluded + " " + model.InfrastructureFieldPrefix + keycloakDep}, "Wallet"},
		{"preset issuer, external keycloak",
			withModes(features(profile.SourcePreset, map[string]bool{issuerFeature: true}), map[string]string{keycloakDep: model.ModeExternal}), "", nil, ""},
		{"broken requires", withModes(on(managementFeature, policiesFeature), nil), "",
			[]string{unsatisfied + " " + model.FeatureFieldPrefix + managementFeature}, ""},
		{"user requirer, loaded requirement off",
			withModes(map[string]profile.FeatureState{
				managementFeature: {Enabled: true, Source: profile.SourceUser},
				policiesFeature:   {Enabled: true, Source: profile.SourceUser},
				tmforumFeature:    {Enabled: false, Source: profile.SourceLoaded},
			}, nil), "",
			[]string{unsatisfied + " " + model.FeatureFieldPrefix + managementFeature}, ""},
		{"consumer, data.external on, access.policies not offered", consumer(on(externalFeature)), "",
			[]string{unsatisfied + " " + model.FeatureFieldPrefix + externalFeature}, ""},
	}
	rules := []string{needsOff, needsExcluded, unsatisfied}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings, err := evaluate(t, b, tc.p, loadedOptions(t, tc.loaded), ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []Finding
			var keys []string
			for _, f := range findings {
				if slices.Contains(rules, f.Rule) {
					got = append(got, f)
					keys = append(keys, f.Rule+" "+f.Field)
				}
			}
			if !reflect.DeepEqual(keys, tc.want) {
				t.Fatalf("findings = %v, want %v", keys, tc.want)
			}
			// The UI keys and ids finding notes by rule, field and related, so no two findings may share them.
			seen := map[[3]string]bool{}
			for _, f := range got {
				k := [3]string{f.Rule, f.Field, f.Related}
				if seen[k] {
					t.Errorf("duplicate finding %v", k)
				}
				seen[k] = true
			}
			if len(got) > 0 && !strings.Contains(got[0].Message, tc.wantText) {
				t.Errorf("message = %q, want it to contain %q", got[0].Message, tc.wantText)
			}
			for _, f := range got {
				wantStage := model.StageInfrastructure
				if f.Rule == unsatisfied {
					wantStage = model.StageFeatures
				}
				if f.Stage != wantStage {
					t.Errorf("%s: stage = %s, want %s", f.Rule, f.Stage, wantStage)
				}
			}
		})
	}
}

// TestFeatureConsistencyConflict pins the conflictMessage branch, which no shipped feature reaches yet.
func TestFeatureConsistencyConflict(t *testing.T) {
	const (
		alpha    = "alpha"
		beta     = "beta"
		gamma    = "gamma"
		conflict = "{{ .feature }} and {{ .other }} cannot be on together."
	)
	cat := model.Bundle{Chart: "fixture", Features: []model.Feature{
		{ID: alpha, Title: "Alpha", Conflicts: []string{beta}},
		{ID: beta, Title: "Beta"},
		{ID: gamma, Title: "Gamma"},
	}}
	r := model.CheckRule{
		ID: unsatisfied, Severity: model.SeverityError, Stage: model.StageFeatures,
		FeatureConsistency: &model.RuleFeatureConsistency{ConflictMessage: conflict},
		Message:            "{{ .feature }} requires {{ .other }}.",
	}
	tests := []struct {
		name string
		on   []string
		want []Finding
	}{
		{"both on", []string{alpha, beta, gamma}, []Finding{{
			Rule: unsatisfied, Severity: model.SeverityError, Layer: model.LayerRules, Stage: model.StageFeatures,
			Field: model.FeatureFieldPrefix + alpha, Related: model.FeatureFieldPrefix + beta,
			Message: "Alpha and Beta cannot be on together.",
		}}},
		{"one on", []string{alpha, gamma}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := map[string]bool{}
			for _, id := range tc.on {
				m[id] = true
			}
			got, err := featureConsistency(cat, cat, r, profile.Profile{Features: features(profile.SourceUser, m)})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("findings = %#v, want %#v", got, tc.want)
			}
		})
	}
}
