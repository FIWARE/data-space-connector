package requirements

import (
	"reflect"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// otlpHeaderKeys are the keys of the OTLP header Secret, one per kind of reader.
var otlpHeaderKeys = []string{"OTEL_EXPORTER_OTLP_HEADERS", "QUARKUS_OTEL_EXPORTER_OTLP_TRACES_HEADERS", "KC_TRACING_HEADER_AUTHORIZATION"}

// TestExternalSecrets pins that vault and otlp external each list exactly their one Secret once it is named, and
// that keycloak external lists none.
func TestExternalSecrets(t *testing.T) {
	const (
		vaultSecret   = "vault-token"
		headersSecret = "otlp-headers"
	)
	vaultAnswers := map[string]any{"address": "https://vault.example.org", "secret": vaultSecret}
	tests := []struct {
		name    string
		dep     string
		mode    string
		answers map[string]any
		want    map[string][]string
	}{
		{"vault bundled", "vault", model.ModeBundled, nil, map[string][]string{}},
		{"vault external without Secret", "vault", model.ModeExternal, map[string]any{"address": "https://vault.example.org"},
			map[string][]string{}},
		{"vault external, default key", "vault", model.ModeExternal, vaultAnswers, map[string][]string{vaultSecret: {"token"}}},
		{"vault external, own key", "vault", model.ModeExternal,
			map[string]any{"address": "https://vault.example.org", "secret": vaultSecret, "tokenKey": "root"},
			map[string][]string{vaultSecret: {"root"}}},
		{"otlp bundled", "otlp", model.ModeBundled, nil, map[string][]string{}},
		{"otlp external without Secret", "otlp", model.ModeExternal, map[string]any{"endpoint": "https://otlp.example.org"},
			map[string][]string{}},
		{"otlp external", "otlp", model.ModeExternal,
			map[string]any{"endpoint": "https://otlp.example.org", "headersSecret": headersSecret},
			map[string][]string{headersSecret: otlpHeaderKeys}},
		{"keycloak bundled", "keycloak", model.ModeBundled, nil, map[string][]string{}},
		{"keycloak external", "keycloak", model.ModeExternal,
			map[string]any{"url": "https://keycloak.example.org", "realm": "issuer"}, map[string][]string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{
				Target:         profile.Target{Namespace: namespace, ReleaseName: "dsc"},
				Infrastructure: map[string]profile.InfraChoice{tc.dep: {Mode: tc.mode, Answers: tc.answers}},
			}
			secrets, err := Secrets(shippedBundle(t), p)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string][]string{}
			for _, s := range secrets {
				got[s.Name] = s.Keys
				if s.Namespace != namespace || s.Purpose == "" {
					t.Errorf("%s: namespace %q, purpose %q, want %q and a purpose", s.Name, s.Namespace, s.Purpose, namespace)
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Secrets = %v, want %v", got, tc.want)
			}
		})
	}
}
