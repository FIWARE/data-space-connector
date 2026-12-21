package overrides

import (
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
)

// didKeyInProduction makes the shipped did-key-in-production rule hold.
var didKeyInProduction = profile.Profile{
	Target:  profile.Target{Environment: profile.EnvProduction},
	Answers: map[string]any{"did.method": "did:key"},
}

// TestFindingsCarryTheirLayer checks that each finding source stamps its layer (ADR 0049).
func TestFindingsCarryTheirLayer(t *testing.T) {
	b, chart := dscBundle(t)
	tests := []struct {
		name     string
		findings func() ([]check.Finding, error)
		want     model.Layer
	}{
		{"rules", func() ([]check.Finding, error) {
			return check.Evaluate(b, didKeyInProduction, render.Options{}, ownership.Env{})
		}, model.LayerRules},
		{"schema", func() ([]check.Finding, error) {
			body := strings.ReplaceAll(invalidKey, ".", ":\n  ") + ": " + invalidValue + "\n"
			vr, err := validate.Values(chart, []byte(body), nil)
			return Findings(vr, nil, render.Tree{}, b), err
		}, model.LayerSchema},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.findings()
			if err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 {
				t.Fatal("no findings")
			}
			for _, f := range got {
				if f.Layer != tt.want {
					t.Errorf("finding %s: layer %q, want %q", f.Rule, f.Layer, tt.want)
				}
			}
		})
	}
}
