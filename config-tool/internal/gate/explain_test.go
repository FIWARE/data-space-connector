package gate

import (
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/helmrender"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
)

// TestExplainedRules keeps check's table of non-rule findings equal to the rule ids the layers emit, so a renamed or
// added id fails here instead of losing its consequence and doc.
func TestExplainedRules(t *testing.T) {
	emitted := []string{
		overrides.RuleSchema, overrides.RuleRetireKept, overrides.RuleOverwriteEdited,
		helmrender.RuleSubchartSchema, helmrender.RuleRenderFailed, helmrender.RuleDependenciesMissing,
		helmrender.RuleChartVersion,
		RuleRenderSkipped, RuleRenderNotRun, RuleLayerFailed,
	}
	slices.Sort(emitted)
	if got := check.ExplainedRules(); !slices.Equal(got, emitted) {
		t.Errorf("check explains %v, the layers emit %v", got, emitted)
	}
}
