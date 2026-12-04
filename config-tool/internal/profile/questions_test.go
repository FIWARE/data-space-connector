package profile

import (
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// replicaQuestions are the shipped integer questions; the chart's schema declares their keys as integers.
var replicaQuestions = []string{
	model.QuestionID("dsp.edc", "replicas"),
	model.QuestionID("dsp.edc", "identityhubReplicas"),
}

// TestReplicaAnswersValidate pins that a replica answer is a whole number of at least one; encoding/json decodes
// every number to a float64, so a whole float64 is accepted.
func TestReplicaAnswersValidate(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		name   string
		answer any
		ok     bool
	}{
		{"one", 1, true},
		{"whole float from JSON", float64(2), true},
		{"fraction", 1.5, false},
		{"zero", 0, false},
		{"negative", -1, false},
		{"text", "2", false},
	}
	for _, id := range replicaQuestions {
		for _, tc := range tests {
			t.Run(id+"/"+tc.name, func(t *testing.T) {
				p := dscProfile()
				p.Answers = map[string]any{id: tc.answer}
				errs := p.Validate(shipped)
				if ok := len(errs) == 0; ok != tc.ok {
					t.Errorf("Validate(%v) = %v, want ok %v", tc.answer, errs, tc.ok)
				}
				if !tc.ok && (len(errs) != 1 || errs[0].Field != answersFieldPrefix+id) {
					t.Errorf("Validate(%v) = %v, want one error on %s%s", tc.answer, errs, answersFieldPrefix, id)
				}
			})
		}
	}
}
