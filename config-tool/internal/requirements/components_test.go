package requirements

import (
	"os"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// TestComponentSecrets pins that each components row lists its Secret only in its mode and only while the Secret
// answer resolves, with the row's keys and purpose.
func TestComponentSecrets(t *testing.T) {
	data, err := os.ReadFile("../model/testdata/infrastructure/components.yaml")
	if err != nil {
		t.Fatal(err)
	}
	bs, err := model.Versions(fstest.MapFS{"1.0.0/bundle.yaml": {Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	const (
		release       = "dsc"
		appPurpose    = "The password of the app's role."
		brokerPurpose = "The broker's role and its password."
	)
	tests := []struct {
		name    string
		release string
		choice  profile.InfraChoice
		want    []Secret
	}{
		{"bundled", release, profile.InfraChoice{Mode: model.ModeBundled}, nil},
		{"external, unresolved release", "", profile.InfraChoice{Mode: model.ModeExternal}, nil},
		{"external, derived names", release, profile.InfraChoice{Mode: model.ModeExternal}, []Secret{
			{Namespace: namespace, Name: release + "-app-db", Keys: []string{"password"}, Purpose: appPurpose},
			{Namespace: namespace, Name: release + "-broker-db", Keys: []string{"username", "password"}, Purpose: brokerPurpose},
		}},
		{"external, a row answer without release", "", profile.InfraChoice{Mode: model.ModeExternal,
			Answers: map[string]any{"secret.broker": "broker-auth"}}, []Secret{
			{Namespace: namespace, Name: "broker-auth", Keys: []string{"username", "password"}, Purpose: brokerPurpose},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: profile.Target{Namespace: namespace, ReleaseName: tc.release},
				Infrastructure: map[string]profile.InfraChoice{"db": tc.choice}}
			got, err := Secrets(bs[0], model.Bundle{}, p, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Secrets = %+v, want %+v", got, tc.want)
			}
		})
	}
}
