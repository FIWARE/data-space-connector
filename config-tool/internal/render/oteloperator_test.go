package render

import (
	"reflect"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	otelOperator       = "otelOperator"
	otelOperatorSwitch = "opentelemetry-operator.enabled"
)

// TestOTelOperatorModes: both modes write the subchart switch and nothing else.
func TestOTelOperatorModes(t *testing.T) {
	b := providerBundle(t)
	prefix := model.InfraIDPrefix + otelOperator + "."
	tests := []struct {
		mode string
		want map[string]any
	}{
		{"", map[string]any{}},
		{model.ModeBundled, map[string]any{otelOperatorSwitch: true}},
		{model.ModeCluster, map[string]any{otelOperatorSwitch: false}},
	}
	for _, tc := range tests {
		t.Run("mode "+tc.mode, func(t *testing.T) {
			p := profile.Profile{Target: profile.Target{Namespace: infraNS, ReleaseName: pgRelease}}
			if tc.mode != "" {
				p.Infrastructure = map[string]profile.InfraChoice{otelOperator: {Mode: tc.mode}}
			}
			tree, err := Render(b, p, Options{})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]any{}
			for _, l := range tree.Leaves {
				if strings.HasPrefix(l.Provenance.Foundation, prefix) {
					got[l.Path.String()] = l.Value
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("leaves = %v, want %v", got, tc.want)
			}
		})
	}
}
