package check

import (
	"maps"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	hostVault     = "host.vault"
	hostCollision = "host-collision"
	sharedHost    = "shared.example.org"
)

// withMode chooses mode for dependency dep on top of p's own choices.
func withMode(p profile.Profile, dep, mode string) profile.Profile {
	infra := maps.Clone(p.Infrastructure)
	if infra == nil {
		infra = map[string]profile.InfraChoice{}
	}
	infra[dep] = profile.InfraChoice{Mode: mode, Answers: p.Infrastructure[dep].Answers}
	p.Infrastructure = infra
	return p
}

// TestExclusionDropsFindings pins that what a chosen mode removes takes no part in the rules (ADR 0040).
func TestExclusionDropsFindings(t *testing.T) {
	b := shipped(t)
	collide := func(id string) profile.Profile {
		return targetProfile(map[string]any{id: sharedHost, hostMarket: sharedHost})
	}
	pgOpen := pgProfile(model.ModeExternal, rowHosts(keycloakDep))
	tests := []struct {
		name  string
		p     profile.Profile
		rule  string
		field string
		want  bool
	}{
		{"keycloak bundled: host collides", withMode(collide(hostKeycloak), keycloakDep, model.ModeBundled), hostCollision, field(hostMarket), true},
		{"keycloak external: host dropped", withMode(collide(hostKeycloak), keycloakDep, model.ModeExternal), hostCollision, field(hostMarket), false},
		{"vault bundled: host collides", withMode(collide(hostVault), vault, model.ModeBundled), hostCollision, field(hostMarket), true},
		{"vault external: host omitted", withMode(collide(hostVault), vault, model.ModeExternal), hostCollision, field(hostMarket), false},
		{"keycloak bundled: postgres row open", withMode(pgOpen, keycloakDep, model.ModeBundled), pgHostUnresolved, pgField + ".host." + keycloakDep, true},
		{"keycloak external: postgres row dropped", withMode(pgOpen, keycloakDep, model.ModeExternal), pgHostUnresolved, pgField + ".host." + keycloakDep, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := evaluate(t, b, tc.p, render.Options{}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			fired := false
			for _, f := range only(got, tc.rule) {
				fired = fired || f.Field == tc.field || f.Related == tc.field
			}
			if fired != tc.want {
				t.Errorf("%s at %s fired = %v, want %v; findings %+v", tc.rule, tc.field, fired, tc.want, only(got, tc.rule))
			}
		})
	}
}

// TestExcludedFeatureField: a features.<id> condition reads an excluded feature as off.
func TestExcludedFeatureField(t *testing.T) {
	b := shipped(t)
	on := profile.Profile{Features: map[string]profile.FeatureState{issuerFeature: {Enabled: true, Source: profile.SourceUser}}}
	for mode, want := range map[string]string{model.ModeBundled: model.FeatureOn, model.ModeExternal: model.FeatureOff} {
		t.Run(mode, func(t *testing.T) {
			if got, _ := value(b, b, model.FeatureFieldPrefix+issuerFeature, withMode(on, keycloakDep, mode), nil); got != want {
				t.Errorf("value = %q, want %q", got, want)
			}
		})
	}
}

// TestFeatureGateDropsFindings pins that, with a role, a foundation gated on a feature that is off takes no part in
// the rules, the host collision included; without a role nothing is gated (ADR 0044).
func TestFeatureGateDropsFindings(t *testing.T) {
	const (
		scorpio = "data.scorpio"
		market  = "market.local"
	)
	b := shipped(t)
	marketOn := profile.FeatureState{Enabled: true, Source: profile.SourceUser}
	off := map[string]profile.FeatureState{scorpio: {Enabled: false, Source: profile.SourceUser}, market: marketOn}
	on := map[string]profile.FeatureState{scorpio: {Enabled: true, Source: profile.SourceUser}, market: marketOn}
	tests := []struct {
		name     string
		role     string
		features map[string]profile.FeatureState
		want     bool
	}{
		{"provider, scorpio on: host collides", model.RoleProvider, on, true},
		{"provider, scorpio off: host dropped", model.RoleProvider, off, false},
		{"no role, scorpio off: nothing gated", "", off, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := targetProfile(map[string]any{hostScorpio: sharedHost, hostMarket: sharedHost})
			p.Role, p.Features = tc.role, tc.features
			got, err := evaluate(t, b, p, render.Options{Catalogue: b}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			fired := false
			for _, f := range only(got, hostCollision) {
				fired = fired || f.Field == field(hostScorpio) || f.Related == field(hostScorpio)
			}
			if fired != tc.want {
				t.Errorf("%s on %s fired = %t, want %t; findings %+v", hostCollision, hostScorpio, fired, tc.want, only(got, hostCollision))
			}
		})
	}
}
