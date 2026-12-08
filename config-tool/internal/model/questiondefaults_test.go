package model

import (
	"os"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// chartValue returns the value at path in values, and false when the chart's own values.yaml does not declare it.
func chartValue(t *testing.T, values map[string]any, path string) (any, bool) {
	t.Helper()
	p, err := roundtrip.ParsePath(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var v any = values
	for _, s := range p {
		m, isMap := v.(map[string]any)
		k, isKey := s.Key()
		if !isMap || !isKey {
			return nil, false
		}
		if v, isKey = m[k]; !isKey {
			return nil, false
		}
	}
	return v, true
}

// TestQuestionDefaultsMatchChart keeps each question's displayed default equal to the chart's value at its first
// renders path, wherever the chart's own values.yaml declares that path (Decision 3 of ADR 0044).
func TestQuestionDefaultsMatchChart(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]map[string]any{}
	for _, b := range got {
		if !b.Latest {
			continue
		}
		for _, f := range b.Features {
			for _, q := range f.Questions {
				// An inherited question displays its source's value, not a default of its own (ADR 0045), and a
				// serviceTable renders through protectedServices and has no default (ADR 0046).
				if q.InheritsFrom != "" || len(q.Renders) == 0 {
					continue
				}
				vs, ok := values[f.Chart]
				if !ok {
					raw, err := os.ReadFile(chartsDir + f.Chart + "/" + chartValuesFile)
					if err != nil {
						t.Fatal(err)
					}
					if err := yaml.Unmarshal(raw, &vs); err != nil {
						t.Fatalf("charts/%s: %v", f.Chart, err)
					}
					values[f.Chart] = vs
				}
				want, declared := chartValue(t, vs, q.Renders[0])
				if declared && !reflect.DeepEqual(q.Default, want) {
					t.Errorf("%s: default %#v, charts/%s has %#v at %s", QuestionID(f.ID, q.ID), q.Default, f.Chart, want, q.Renders[0])
				}
			}
		}
	}
}
