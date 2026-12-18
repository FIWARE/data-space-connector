package requirements

import (
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	taChart       = "trust-anchor"
	taVersion     = "1.3.6"
	taNamespace   = "trust-anchor"
	consentFeat   = "consent.authority"
	generateKey   = consentFeat + ".generateSigningKey"
	envSecret     = "consent-manager-env"
	signingSecret = "consent-manager-signing-keys"
)

// operatorProfile is an Operator profile of the trust-anchor bundle with the consent authority switched to on.
func operatorProfile(t *testing.T, bs []model.Bundle, on bool) profile.Profile {
	t.Helper()
	p := profile.Profile{
		Model:  profile.ModelRef{Chart: taChart, Version: taVersion},
		Target: profile.Target{Chart: taChart, Namespace: taNamespace},
	}
	p, _, _, err := p.ApplyPreset(bs, model.RoleOperator, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p, _, err = p.ToggleFeature(bs, consentFeat, on, true, nil); err != nil {
		t.Fatal(err)
	}
	return p
}

// composedSecrets runs the server's path: a layer holding hand, render, compose, coalesce, list.
func composedSecrets(t *testing.T, bs []model.Bundle, p profile.Profile, hand map[string]any) []Secret {
	t.Helper()
	b := bundleOf(t, bs, taChart, taVersion)
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	layer := overrides.Empty(b.Guard())
	for path, v := range hand {
		at, err := roundtrip.ParsePath(path)
		if err != nil {
			t.Fatal(err)
		}
		if layer, err = layer.Set(at, v); err != nil {
			t.Fatal(err)
		}
	}
	// The layer's hand paths pin their leaves, so the render leaves them to the layer as the server's does.
	tree, err := render.Render(b, p, render.Options{Overrides: layer.Result(), Catalogue: cat})
	if err != nil {
		t.Fatal(err)
	}
	composed, err := overrides.Compose(layer, tree)
	if err != nil {
		t.Fatal(err)
	}
	chart, err := model.ChartCopy(bundles.FS, taVersion)
	if err != nil {
		t.Fatal(err)
	}
	values, err := validate.Coalesced(chart, composed.Bytes, layer.Root())
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := Secrets(b, cat, p, values)
	if err != nil {
		t.Fatal(err)
	}
	return secrets
}

func bundleOf(t *testing.T, bs []model.Bundle, chart, version string) model.Bundle {
	t.Helper()
	for _, b := range bs {
		if b.Chart == chart && b.Version == version {
			return b
		}
	}
	t.Fatalf("no embedded %s %s bundle", chart, version)
	return model.Bundle{}
}

func TestFeatureSecrets(t *testing.T) {
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	env := Secret{Namespace: taNamespace, Name: envSecret, Keys: []string{"DB_USER", "DB_PASSWORD", "LOG_PSEUDONYM_KEY",
		"ERASURE_VERIFICATION_SECRET"}, Purpose: "Database credentials, log pseudonym and erasure keys of the consent-manager, " +
		"and its SMTP credentials when consentManagement.smtp.existingSecret is set",
		CreatedBy: model.SecretCreatorJob, Rotation: model.SecretRotationNever}
	smtpEnv := env
	smtpEnv.Keys = append(slices.Clone(env.Keys), "SMTP_USER", "SMTP_PASSWORD")
	signing := Secret{Namespace: taNamespace, Name: signingSecret, Keys: []string{"signing-key.jwk"},
		Purpose:   "Key the consent-manager signs consent receipts with (an EC P-256 JWK)",
		CreatedBy: model.SecretCreatorJob, Rotation: model.SecretRotationNever}
	userSigning := signing
	userSigning.CreatedBy, userSigning.Rotation = "", ""
	renamed := func(s Secret, name string) Secret { s.Name = name; return s }
	keyFile := func(s Secret, key string) Secret { s.Keys = []string{key}; return s }
	tests := []struct {
		name    string
		on      bool
		answers map[string]any
		hand    map[string]any
		want    []Secret
	}{
		{"feature on, chart defaults", true, nil, nil, []Secret{env, signing}},
		{"signing key generated", true, map[string]any{generateKey: true}, nil, []Secret{env, signing}},
		{"signing key not generated", true, map[string]any{generateKey: false}, nil, []Secret{env, userSigning}},
		{"manager off by hand", true, nil, map[string]any{"consent-manager.enabled": false}, nil},
		{"renamed", true, nil, map[string]any{
			"consent-manager.secrets.existingSecret": "authority-env",
			"consent-manager.signingKeys.secretName": "authority-keys",
		}, []Secret{renamed(env, "authority-env"), renamed(signing, "authority-keys")}},
		{"smtp credentials", true, nil, map[string]any{"consentManagement.smtp.existingSecret": "smtp"},
			[]Secret{smtpEnv, signing}},
		{"smtp credentials empty", true, nil, map[string]any{"consentManagement.smtp.existingSecret": ""},
			[]Secret{env, signing}},
		{"signing key file renamed", true, map[string]any{generateKey: false},
			map[string]any{"consent-manager.signingKeys.signingKeyFile": "key.jwk"},
			[]Secret{env, keyFile(userSigning, "key.jwk")}},
		{"feature off", false, nil, nil, nil},
		{"feature off, manager on by hand", false, nil, map[string]any{"consent-manager.enabled": true}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := operatorProfile(t, bs, tc.on)
			p.Answers = tc.answers
			if got := composedSecrets(t, bs, p, tc.hand); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Secrets = %+v, want %+v", got, tc.want)
			}
		})
	}
}
