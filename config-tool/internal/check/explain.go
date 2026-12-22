package check

import (
	"maps"
	"slices"
)

// Rule ids of the findings no bundle rule raises (ADR 0050). They restate overrides.Rule*, helmrender.Rule* and
// gate.Rule*, as those packages import this one; a gate test keeps both sides equal.
const (
	ruleSchema              = "schema"
	ruleSubchartSchema      = "subchart-schema"
	ruleRenderFailed        = "render-failed"
	ruleDependenciesMissing = "render-dependencies-missing"
	ruleChartVersion        = "render-chart-version"
	ruleRenderSkipped       = "render-skipped"
	ruleRenderNotRun        = "render-not-run"
	ruleLayerFailed         = "layer-failed"
	ruleRetireKept          = "retire-kept"
	ruleOverwriteEdited     = "overwrite-edited"
)

// Repo-relative docs the non-rule findings link to.
const (
	docChartValues = "README.md#helm-chart"
	docValidation  = "config-tool/README.md#validating-before-generating"
	docOverrides   = "config-tool/README.md#overrides-and-the-expert-escape-hatch"
	docGenerating  = "config-tool/README.md#generating-a-valuesyaml"
)

// Consequences of the non-rule findings: fixed text saying what breaks while the finding stands.
const (
	consequenceSchema         = "Helm refuses to install values that break the chart's values.schema.json."
	consequenceSubchartSchema = "Helm refuses to install the connector while a subchart's values break that subchart's schema."
	consequenceRenderFailed   = "helm install fails on this template, so no part of the release is deployed."
	consequenceNotRendered    = "The templates were not rendered, so a template failure only shows at install."
	consequenceChartVersion   = "The render used another chart version than the bundle's, so its result may not hold at install."
	consequenceLayerFailed    = "A validation layer did not run to its end, so the problems it finds stay hidden."
	consequenceRetireKept     = "The key keeps overriding the chart default, though no answer writes it any more."
	consequenceOverwrite      = "The edit made to this key in the file is lost; the written file holds the profile's value."
)

// explanation is the consequence and doc of a finding no bundle rule raises.
type explanation struct {
	consequence, doc string
}

// explanations holds the consequence and doc of every rule id no bundle rule declares.
var explanations = map[string]explanation{
	ruleSchema:              {consequenceSchema, docChartValues},
	ruleSubchartSchema:      {consequenceSubchartSchema, docChartValues},
	ruleRenderFailed:        {consequenceRenderFailed, docValidation},
	ruleDependenciesMissing: {consequenceNotRendered, docValidation},
	ruleChartVersion:        {consequenceChartVersion, docValidation},
	ruleRenderSkipped:       {consequenceNotRendered, docValidation},
	ruleRenderNotRun:        {consequenceNotRendered, docValidation},
	ruleLayerFailed:         {consequenceLayerFailed, docValidation},
	ruleRetireKept:          {consequenceRetireKept, docOverrides},
	ruleOverwriteEdited:     {consequenceOverwrite, docGenerating},
}

// Explain is f with an empty Consequence or Doc filled from the table of non-rule findings; other findings are
// returned unchanged.
func Explain(f Finding) Finding {
	e, ok := explanations[f.Rule]
	if !ok {
		return f
	}
	if f.Consequence == "" {
		f.Consequence = e.consequence
	}
	if f.Doc == "" {
		f.Doc = e.doc
	}
	return f
}

// ExplainedRules lists the rule ids Explain knows, sorted.
func ExplainedRules() []string {
	return slices.Sorted(maps.Keys(explanations))
}
