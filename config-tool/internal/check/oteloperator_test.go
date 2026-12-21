package check

import (
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	otelOperator    = "otelOperator"
	autoInstrRule   = "otel-auto-instrumentation-without-own-operator"
	autoInstrField  = "infrastructure.otelOperator"
	autoInstrOn     = "tracing:\n  autoInstrumentation:\n    enabled: true\n"
	autoInstrOff    = "tracing:\n  autoInstrumentation:\n    enabled: false\n"
	autoInstrOffY11 = "tracing:\n  autoInstrumentation:\n    enabled: off\n"
	// autoInstrOwnOperator also turns the in-release operator on, an effective bundled for an unset mode.
	autoInstrOwnOperator = autoInstrOn + "opentelemetry-operator:\n  enabled: true\n"
)

// TestAutoInstrumentationWithoutOwnOperator pins that a loaded tracing.autoInstrumentation blocks unless the final
// values turn the in-release operator on: the chart's restart hook would wait forever for a webhook only it creates.
func TestAutoInstrumentationWithoutOwnOperator(t *testing.T) {
	b := shipped(t)
	tests := []struct {
		name   string
		mode   string
		loaded string
		want   bool
	}{
		{name: "cluster, auto-instrumentation on", mode: model.ModeCluster, loaded: autoInstrOn, want: true},
		{name: "cluster, auto-instrumentation off", mode: model.ModeCluster, loaded: autoInstrOff},
		{name: "cluster, YAML 1.1 off", mode: model.ModeCluster, loaded: autoInstrOffY11},
		{name: "cluster, nothing loaded", mode: model.ModeCluster},
		{name: "bundled, auto-instrumentation on", mode: model.ModeBundled, loaded: autoInstrOn},
		{name: "no mode, auto-instrumentation on (chart default off)", loaded: autoInstrOn, want: true},
		{name: "no mode, operator loaded on", loaded: autoInstrOwnOperator},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := targetProfile(nil)
			if tc.mode != "" {
				p.Infrastructure = map[string]profile.InfraChoice{otelOperator: {Mode: tc.mode}}
			}
			findings, err := evaluate(t, b, p, loadedOptions(t, tc.loaded), ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			got := only(findings, autoInstrRule)
			if (len(got) == 1) != tc.want || len(got) > 1 {
				t.Fatalf("findings = %+v, want one: %v", got, tc.want)
			}
			if tc.want && (!Blocking(got) || got[0].Field != autoInstrField) {
				t.Errorf("finding = %+v, want a blocking error on %s", got[0], autoInstrField)
			}
		})
	}
}
