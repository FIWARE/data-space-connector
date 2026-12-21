package check

import (
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// TestFeatureSwitchDecidesDeployment pins ADR 0042 Decision 5: once a role is chosen, identity.issuer off renders
// keycloak.enabled: false and Keycloak drops out of every deployment-reading finding; with no role nothing renders,
// so the chart default keeps Keycloak deployed.
func TestFeatureSwitchDecidesDeployment(t *testing.T) {
	b := shipped(t)
	rules := []struct {
		rule    string
		answers map[string]any
		loaded  string
		// keycloak is the text that names Keycloak in the rule's messages.
		keycloak string
	}{
		{rule: memoryRule, answers: map[string]any{profileAnswer: profileCustom}, loaded: "keycloak:\n  resources: null\n",
			keycloak: "Keycloak"},
		{rule: caRule, answers: map[string]any{caAnswer: caSecret}, loaded: keycloakEnv + "/other\n",
			keycloak: notReached + "Keycloak"},
		{rule: noProxyRule, answers: map[string]any{httpsAnswer: proxyURL}, loaded: keycloakIdp,
			keycloak: "keycloak.fullnameOverride"},
	}
	for _, r := range rules {
		for _, role := range []string{"", providerRole} {
			t.Run(r.rule+"/role="+role, func(t *testing.T) {
				p := targetProfile(r.answers)
				p.Target.Environment = profile.EnvProduction
				p.Role = role
				p.Features = map[string]profile.FeatureState{issuerFeature: {Enabled: false, Source: profile.SourceUser}}
				opts := loadedOptions(t, r.loaded)
				if role != "" {
					opts.Catalogue = b
				}
				findings, err := evaluate(t, b, p, opts, ownership.Env{})
				if err != nil {
					t.Fatal(err)
				}
				counted := slices.ContainsFunc(only(findings, r.rule), func(f Finding) bool { return strings.Contains(f.Message, r.keycloak) })
				if want := role == ""; counted != want {
					t.Errorf("Keycloak counted = %v, want %v; findings %+v", counted, want, only(findings, r.rule))
				}
			})
		}
	}
}
