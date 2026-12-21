// External test package: overrides imports check, and the finding's field must use overrides.FieldPrefix.
package check_test

import (
	"os"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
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
	keystoreRule     = "keycloak-keystore-path"
	edcDIDRule       = "edc-did-from-identityhub"
	selfsignedRule   = "selfsigned-issuer-in-production"
	issuerFeature    = "identity.issuer"
	edcFeature       = "dsp.edc"
	didFeature       = "identity.did"
	elsiStorePath    = "elsi.storePath"
	signingStorePath = "keycloak.signingKey.storePath"
	certManagerDep   = "certManager"
	certManagerType  = "infrastructure.certManager.type"
	// k3sProvider is the provider values of the local trial, whose keystore lies under the chart's realm.
	k3sProvider = "../../../k3s/provider.yaml"
)

// shippedDSC is the shipped data-space-connector bundle, which is also its own catalogue.
func shippedDSC(t *testing.T) model.Bundle {
	t.Helper()
	all, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(b model.Bundle) bool { return b.Chart == "data-space-connector" })
	if i < 0 {
		t.Fatal("no data-space-connector bundle")
	}
	return all[i]
}

// withFeatures records each of on as on and each of off as off by the user.
func withFeatures(p profile.Profile, on, off []string) profile.Profile {
	p.Features = map[string]profile.FeatureState{}
	for _, id := range on {
		p.Features[id] = profile.FeatureState{Enabled: true, Source: profile.SourceUser}
	}
	for _, id := range off {
		p.Features[id] = profile.FeatureState{Enabled: false, Source: profile.SourceUser}
	}
	return p
}

// ruleFindings keeps the findings of rule.
func ruleFindings(findings []check.Finding, rule string) []check.Finding {
	return slices.DeleteFunc(slices.Clone(findings), func(f check.Finding) bool { return f.Rule != rule })
}

// TestKeycloakKeystorePath pins that only the keystore _realm.tpl reads must lie under the realm's data folder,
// with the chart's defaults (realm test-realm, ELSI off, no signing key) coalesced under the composed values.
func TestKeycloakKeystorePath(t *testing.T) {
	b := shippedDSC(t)
	chart, err := model.ChartCopy(bundles.FS, b.Version)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := os.ReadFile(k3sProvider)
	if err != nil {
		t.Fatal(err)
	}
	const (
		wrongSigning = "keycloak:\n  signingKey:\n    storePath: /did-material/cert.pfx\n"
		otherRealm   = "keycloak:\n  realm:\n    name: other-realm\n  signingKey:\n    storePath: /opt/keycloak/data/test-realm/cert.pfx\n"
		ownRealm     = "keycloak:\n  realm:\n    name: other-realm\n  signingKey:\n    storePath: /opt/keycloak/data/other-realm/cert.pfx\n"
		wrongELSI    = "elsi:\n  storePath: /did-material/keystore.p12\n"
		elsiOn       = "elsi:\n  enabled: true\n  storePath: /did-material/keystore.p12\n"
		elsiOnRight  = "elsi:\n  enabled: true\n  storePath: /opt/keycloak/data/test-realm/keystore.p12\n" + wrongSigning
	)
	tests := []struct {
		name     string
		values   string
		issuerOn bool
		want     []string
	}{
		{"signing key outside the data folder", wrongSigning, true, []string{signingStorePath}},
		{"signing key under another realm", otherRealm, true, []string{signingStorePath}},
		{"signing key under its own realm", ownRealm, true, nil},
		{"unset path keeps the chart default", "", true, nil},
		{"issuer off", wrongSigning, false, nil},
		{"wrong ELSI path with ELSI off", wrongELSI, true, nil},
		{"wrong ELSI path with ELSI on", elsiOn, true, []string{elsiStorePath}},
		{"wrong signing key path with ELSI on", elsiOnRight, true, nil},
		{"k3s provider", string(provider), true, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			on, off := []string{issuerFeature}, []string(nil)
			if !tc.issuerOn {
				on, off = nil, on
			}
			p := withFeatures(profile.Profile{}, on, off)
			values, err := validate.Coalesced(chart, []byte(tc.values), roundtrip.Path{})
			if err != nil {
				t.Fatal(err)
			}
			findings, err := check.Values(b, b, p, values)
			if err != nil {
				t.Fatal(err)
			}
			check.AssertContract(t, b, findings)
			got := []string{}
			for _, f := range ruleFindings(findings, keystoreRule) {
				if f.Severity != model.SeverityError || f.Stage != model.StageReview || f.Message == "" || f.Doc == "" {
					t.Errorf("finding = %+v, want an error in stage review with message and doc", f)
				}
				got = append(got, f.Field)
			}
			want := []string{}
			for _, path := range tc.want {
				want = append(want, overrides.FieldPrefix+path)
			}
			if !slices.Equal(got, want) {
				t.Errorf("fields = %v, want %v", got, want)
			}
			if blocked := check.Blocking(findings); blocked != (len(want) > 0) {
				t.Errorf("Blocking = %v, want %v", blocked, len(want) > 0)
			}
		})
	}
}

// TestFeatureAndInfrastructureWarnings pins the two plain when warnings: a DID document next to the IdentityHub,
// and a self-signed bundled issuer in production, where the unanswered type counts as its default.
func TestFeatureAndInfrastructureWarnings(t *testing.T) {
	b := shippedDSC(t)
	certManager := func(env profile.Environment, mode string, answers map[string]any) profile.Profile {
		return profile.Profile{
			Target:         profile.Target{Environment: env},
			Answers:        map[string]any{"domain.base": "fiware.org"},
			Infrastructure: map[string]profile.InfraChoice{certManagerDep: {Mode: mode, Answers: answers}},
		}
	}
	selfsigned := map[string]any{"type": "selfsigned"}
	tests := []struct {
		name      string
		rule      string
		p         profile.Profile
		wantField string
	}{
		{"EDC with the DID document", edcDIDRule,
			withFeatures(profile.Profile{}, []string{edcFeature, didFeature}, nil), model.FeatureFieldPrefix + didFeature},
		{"EDC without the DID document", edcDIDRule, withFeatures(profile.Profile{}, []string{edcFeature}, []string{didFeature}), ""},
		{"DID document without EDC", edcDIDRule, withFeatures(profile.Profile{}, []string{didFeature}, []string{edcFeature}), ""},
		{"self-signed in production", selfsignedRule, certManager(profile.EnvProduction, model.ModeBundled, selfsigned), certManagerType},
		{"type unanswered in production", selfsignedRule, certManager(profile.EnvProduction, model.ModeBundled, nil), certManagerType},
		{"Let's Encrypt in production", selfsignedRule,
			certManager(profile.EnvProduction, model.ModeBundled, map[string]any{"type": "prod", "acmeEmail": "ops@fiware.org", "ingressClass": "traefik"}), ""},
		{"self-signed in development", selfsignedRule, certManager(profile.EnvDevelopment, model.ModeBundled, selfsigned), ""},
		{"cluster issuer in production", selfsignedRule,
			certManager(profile.EnvProduction, model.ModeCluster, map[string]any{"issuer": "ca-issuer", "type": "selfsigned"}), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings, err := check.Evaluate(b, tc.p, render.Options{Catalogue: b}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			check.AssertContract(t, b, findings)
			got := ruleFindings(findings, tc.rule)
			if tc.wantField == "" {
				if len(got) != 0 {
					t.Errorf("findings = %+v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].Field != tc.wantField || got[0].Severity != model.SeverityWarning || got[0].Doc == "" {
				t.Errorf("findings = %+v, want one %s warning on %s", got, tc.rule, tc.wantField)
			}
			if check.Blocking(got) {
				t.Error("a warning blocks")
			}
		})
	}
}
