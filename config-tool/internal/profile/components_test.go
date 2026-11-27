package profile

import (
	"os"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// TestValidateComponentAnswers accepts an expanded perComponent answer only for a row that asks the question.
func TestValidateComponentAnswers(t *testing.T) {
	data, err := os.ReadFile("../model/testdata/infrastructure/components.yaml")
	if err != nil {
		t.Fatal(err)
	}
	bs, err := model.Versions(fstest.MapFS{"1.0.0/bundle.yaml": {Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	const field = model.InfrastructureFieldPrefix + "db."
	tests := []struct {
		name       string
		answers    map[string]any
		wantFields []string
	}{
		{"row answers", map[string]any{"host.app": "pg", "port.app": "6543", "user.broker": "broker"}, nil},
		{"question the row does not ask", map[string]any{"port.broker": "6543"}, []string{field + "port.broker"}},
		{"unknown row", map[string]any{"host.cache": "pg"}, []string{field + "host.cache"}},
		{"unexpanded", map[string]any{"host": "pg"}, []string{field + "host"}},
		{"refused value", map[string]any{"port.app": "70000"}, []string{field + "port.app"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := Profile{Infrastructure: map[string]InfraChoice{"db": {Mode: model.ModeExternal, Answers: tc.answers}}}
			var got []string
			for _, e := range p.validateInfrastructure(&bs[0]) {
				got = append(got, e.Field)
			}
			if !slices.Equal(got, tc.wantFields) {
				t.Errorf("errors = %v, want fields %v", got, tc.wantFields)
			}
		})
	}
}
