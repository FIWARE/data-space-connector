package requirements

import (
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// TestPostgresSecrets pins that only external lists a Secret per component row of the shipped bundle, with the keys
// that component reads.
func TestPostgresSecrets(t *testing.T) {
	const release = "dsc"
	password := []string{"password"}
	credentials := []string{"username", "password"}
	external := map[string][]string{
		release + "-keycloak-postgres": credentials, release + "-til-postgres": password,
		release + "-verifier-postgres": credentials, release + "-pap-postgres": password,
		release + "-scorpio-postgres": password, release + "-identityhub-postgres": password,
		release + "-status-list-postgres": password,
	}
	tests := []struct {
		mode    string
		answers map[string]any
		want    map[string][]string
	}{
		{model.ModeBundled, nil, map[string][]string{}},
		{model.ModeCluster, map[string]any{"clusterPostgis": "yes"}, map[string][]string{}},
		{model.ModeExternal, map[string]any{"server": "db.example.org"}, external},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			p := profile.Profile{
				Target:         profile.Target{Namespace: namespace, ReleaseName: release},
				Infrastructure: map[string]profile.InfraChoice{"postgres": {Mode: tc.mode, Answers: tc.answers}},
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

// TestSecretsFeatureGate pins that, with a role, an external postgres row of a feature that is off lists no Secret,
// and that without a role the feature state leaves the list alone (ADR 0044).
func TestSecretsFeatureGate(t *testing.T) {
	const (
		release = "dsc"
		role    = "provider"
		feature = "data.scorpio"
	)
	scorpio := release + "-scorpio-postgres"
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	base := profile.Profile{
		Model:          profile.ModelRef{Chart: chart, Version: version},
		Target:         profile.Target{Chart: chart, Namespace: namespace, ReleaseName: release},
		Infrastructure: map[string]profile.InfraChoice{"postgres": {Mode: model.ModeExternal, Answers: map[string]any{"server": "db.example.org"}}},
	}
	if base, _, _, err = base.ApplyPreset(bs, role, nil); err != nil {
		t.Fatal(err)
	}
	off, _, err := base.ToggleFeature(bs, feature, false, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	noRole := func(p profile.Profile) profile.Profile { p.Role = ""; return p }
	tests := []struct {
		name string
		p    profile.Profile
		want bool
	}{
		{"role, feature on", base, true},
		{"role, feature off", off, false},
		{"no role, feature recorded off", noRole(off), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cat, err := tc.p.FeatureCatalogue(bs)
			if err != nil {
				t.Fatal(err)
			}
			secrets, err := Secrets(shippedBundle(t), cat, tc.p, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.ContainsFunc(secrets, func(s Secret) bool { return s.Name == scorpio }); got != tc.want {
				t.Errorf("%s listed: %t, want %t", scorpio, got, tc.want)
			}
		})
	}
}
