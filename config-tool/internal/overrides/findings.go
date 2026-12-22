package overrides

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
)

const (
	// RuleSchema is the rule id of a schema finding.
	RuleSchema = "schema"
	// RuleRetireKept is the rule id of an owned leaf the render no longer writes that an edited run keeps (ADR 0051 § 2).
	RuleRetireKept = "retire-kept"
	// RuleOverwriteEdited is the rule id of an edited rendered unit generate overwrites until US-9.4 (ADR 0051 § 9).
	RuleOverwriteEdited = "overwrite-edited"
	// FieldPrefix starts the field of a schema finding; the values path follows.
	FieldPrefix = model.OverridesFieldPrefix
	// otherBundleNote says why a schema error only warns (ADR 0047, Decision 7).
	otherBundleNote = "; validated against chart %s (bundle %s); this file names bundle %s"
	// retireKeptMessage says what to change about a kept leaf: its path, why it stays (keptBecause) and the remedy.
	retireKeptMessage = "%s is no longer written by any answer but stays, because %s; remove it under Review's " +
		"overrides if the chart default should apply"
	// overwriteEditedMessage says what to change about an overwritten unit. Worded per run, because § 9 also lists
	// units that were not edited themselves.
	overwriteEditedMessage = "%s sits in a generated block that was changed in the file since the last generate, " +
		"so its value in the file is overwritten with the profile's value; set its answer to the file's value to " +
		"keep that instead"
)

// keptBecause words each KeepReason for retireKeptMessage.
var keptBecause = map[KeepReason]string{
	KeepAnchored: "its generated block defines an anchor",
	KeepComment:  "a comment dsc-config did not write sits on its generated block",
	KeepForeign:  "its list holds elements dsc-config did not write",
	KeepNoRecord: "this profile has no record of generating its block in this file",
	KeepChanged:  "its generated block was changed since the last generate",
}

// Findings turns schema errors into findings. They block unless the loaded file names another bundle than the one it
// was loaded with, as then this chart's schema is not the file's own; rep is nil without a loaded file. Each points
// where Attribute says, carries its values path as Path and its consequence and doc (check.Explain).
func Findings(res validate.Result, rep *load.Report, tree render.Tree, b model.Bundle) []check.Finding {
	severity, note := model.SeverityError, ""
	if rep != nil && rep.HeaderChartVersion != "" && rep.HeaderChartVersion != rep.ChartVersion {
		severity = model.SeverityWarning
		note = fmt.Sprintf(otherBundleNote, res.SchemaVersion, rep.ChartVersion, rep.HeaderChartVersion)
	}
	out := make([]check.Finding, 0, len(res.Errors))
	for _, e := range res.Errors {
		stage, field := attribute(e.Path, tree, b)
		out = append(out, check.Explain(check.Finding{
			Rule: RuleSchema, Severity: severity, Layer: model.LayerSchema, Stage: stage, Field: field,
			Message: e.Message + note, Line: e.Line, Path: e.Path, PathLine: e.Line,
		}))
	}
	return out
}

// Attribute is the stage and field a finding about the values path belongs to, and the path's line in c (0 when c
// lacks it): the answer that alone wrote the values there (render.Tree.Owner), else the override on Review.
func Attribute(path string, tree render.Tree, b model.Bundle, c Composed) (model.Stage, string, int) {
	stage, field := attribute(path, tree, b)
	return stage, field, c.PathLine(path)
}

// attribute is Attribute without the line.
func attribute(path string, tree render.Tree, b model.Bundle) (model.Stage, string) {
	if p, err := roundtrip.ParsePath(path); err == nil {
		if id, ok := tree.Owner(p); ok {
			if f, ok := b.Foundation(id); ok {
				return f.Stage, check.FieldOf(id)
			}
		}
	}
	return model.StageReview, FieldPrefix + path
}

// Locate fills PathLine from c for every finding with a Path and none; a path c lacks keeps 0.
func Locate(findings []check.Finding, c Composed) []check.Finding {
	for i, f := range findings {
		if f.Path != "" && f.PathLine == 0 {
			findings[i].PathLine = c.PathLine(f.Path)
		}
	}
	return findings
}

// Check composes tree over l and turns the schema errors of the result into findings, as the render response and
// generate report them. chart is b's embedded chart copy (model.ChartCopy); one without a VERSION file, as a test
// bundle FS has, validates nothing.
// The retire-kept and then the overwrite-edited warnings of c come first.
func Check(l Layer, tree render.Tree, b model.Bundle, chart fs.FS) (Composed, []check.Finding, error) {
	c, err := Compose(l, tree)
	if err != nil {
		return Composed{}, nil, err
	}
	kept := append(KeptFindings(c, tree, b), OverwriteFindings(c, tree, b)...)
	res, err := validate.Values(chart, c.Bytes, l.root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return c, kept, nil
	case err != nil:
		return c, kept, err
	}
	return c, append(kept, Findings(res, l.Report(), tree, b)...), nil
}

// KeptFindings are the non-blocking retire-kept warnings of c, one per Kept leaf in file order, each saying why its run
// keeps it and pointing at the kept override Review's Remove deletes (Layer.List).
func KeptFindings(c Composed, tree render.Tree, b model.Bundle) []check.Finding {
	out := make([]check.Finding, 0, len(c.Kept))
	for _, run := range c.KeptRuns {
		for _, p := range run.Leaves {
			path := roundtrip.Path(p[len(c.root):]).String()
			stage, field, line := Attribute(path, tree, b, c)
			out = append(out, check.Explain(check.Finding{
				Rule: RuleRetireKept, Severity: model.SeverityWarning, Layer: model.LayerSchema, Stage: stage, Field: field,
				Message: fmt.Sprintf(retireKeptMessage, path, keptBecause[run.Reason]), Line: line, Path: path, PathLine: line,
			}))
		}
	}
	return out
}

// OverwriteFindings are the non-blocking overwrite-edited warnings of c, one per Overwritten unit in merge order.
func OverwriteFindings(c Composed, tree render.Tree, b model.Bundle) []check.Finding {
	out := make([]check.Finding, 0, len(c.Overwritten))
	for _, p := range c.Overwritten {
		path := roundtrip.Path(p[len(c.root):]).String()
		stage, field, line := Attribute(path, tree, b, c)
		out = append(out, check.Explain(check.Finding{
			Rule: RuleOverwriteEdited, Severity: model.SeverityWarning, Layer: model.LayerSchema, Stage: stage,
			Field: field, Message: fmt.Sprintf(overwriteEditedMessage, path), Line: line, Path: path, PathLine: line,
		}))
	}
	return out
}
