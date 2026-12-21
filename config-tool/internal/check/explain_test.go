package check

import (
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/doclink"
)

// repoRootFromCheck is the repository root as seen from this package's directory.
const repoRootFromCheck = "../../.."

// TestExplanationDocs keeps every non-rule finding's doc pointing at a file and heading the repository has.
func TestExplanationDocs(t *testing.T) {
	for _, id := range ExplainedRules() {
		e := explanations[id]
		if e.consequence == "" {
			t.Errorf("%s: no consequence", id)
		}
		if err := doclink.Check(repoRootFromCheck, e.doc); err != nil {
			t.Errorf("%s: doc %s: %v", id, e.doc, err)
		}
	}
}

// TestExplain fills only what a finding lacks, and leaves findings of bundle rules alone.
func TestExplain(t *testing.T) {
	tests := []struct {
		name string
		in   Finding
		want Finding
	}{
		{name: "an empty schema finding", in: Finding{Rule: ruleSchema},
			want: Finding{Rule: ruleSchema, Consequence: consequenceSchema, Doc: docChartValues}},
		{name: "a set doc", in: Finding{Rule: ruleRenderFailed, Doc: "x.md"},
			want: Finding{Rule: ruleRenderFailed, Consequence: consequenceRenderFailed, Doc: "x.md"}},
		{name: "a bundle rule", in: Finding{Rule: "did-web-host"}, want: Finding{Rule: "did-web-host"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Explain(tt.in); got != tt.want {
				t.Errorf("Explain = %+v, want %+v", got, tt.want)
			}
		})
	}
}
