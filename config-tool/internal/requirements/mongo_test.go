package requirements

import (
	"reflect"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// TestMongoSecrets pins that only external lists the marketplace's two password Secrets.
func TestMongoSecrets(t *testing.T) {
	const release = "dsc"
	password := []string{"password"}
	external := map[string][]string{release + "-charging-mongo": password, release + "-logic-proxy-mongo": password}
	tests := []struct {
		mode    string
		answers map[string]any
		want    map[string][]string
	}{
		{model.ModeBundled, nil, map[string][]string{}},
		{model.ModeCluster, nil, map[string][]string{}},
		{model.ModeExternal, map[string]any{"server": "mongo.example.org"}, external},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			p := profile.Profile{
				Target:         profile.Target{Namespace: namespace, ReleaseName: release},
				Infrastructure: map[string]profile.InfraChoice{"mongo": {Mode: tc.mode, Answers: tc.answers}},
			}
			secrets, err := Secrets(shippedBundle(t), model.Bundle{}, p, nil)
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
