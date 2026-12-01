package issuer

import (
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	chart   = "data-space-connector"
	version = "10.16.0"
	baseURL = "https://keycloak.example.org"
	realm   = "issuer"
)

func shippedBundle(t *testing.T) model.Bundle {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bs {
		if b.Chart == chart && b.Version == version {
			return b
		}
	}
	t.Fatalf("no embedded %s %s bundle", chart, version)
	return model.Bundle{}
}

func TestExternal(t *testing.T) {
	realmURL := baseURL + "/realms/" + realm
	given := map[string]any{
		"url": baseURL, "realm": realm, "issuer": "https://id.example.org/issuer",
		"credentialEndpoint": "https://id.example.org/credential", "tokenEndpoint": "https://id.example.org/token",
	}
	tests := []struct {
		name   string
		infra  map[string]profile.InfraChoice
		want   Issuer
		wantOK bool
	}{
		{"unset", nil, Issuer{}, false},
		{"bundled", map[string]profile.InfraChoice{Dependency: {Mode: model.ModeBundled}}, Issuer{}, false},
		{"external, derived endpoints", map[string]profile.InfraChoice{Dependency: {
			Mode: model.ModeExternal, Answers: map[string]any{"url": baseURL, "realm": realm},
		}}, Issuer{
			URL: baseURL, Realm: realm, Issuer: realmURL,
			CredentialEndpoint: realmURL + "/protocol/oid4vc/credential",
			TokenEndpoint:      realmURL + "/protocol/openid-connect/token",
		}, true},
		{"external, given endpoints", map[string]profile.InfraChoice{Dependency: {Mode: model.ModeExternal, Answers: given}},
			Issuer{
				URL: baseURL, Realm: realm, Issuer: "https://id.example.org/issuer",
				CredentialEndpoint: "https://id.example.org/credential", TokenEndpoint: "https://id.example.org/token",
			}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok, err := External(shippedBundle(t), profile.Profile{Infrastructure: tc.infra})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("External = %+v, %v, want %+v, %v", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
