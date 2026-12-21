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
	// FieldPrefix starts the field of a schema finding; the values path follows.
	FieldPrefix = "overrides."
	// lineSuffix names the composed file's line of a violation.
	lineSuffix = " (line %d)"
	// otherBundleNote says why a schema error only warns (ADR 0047, Decision 7).
	otherBundleNote = "; validated against chart %s (bundle %s); this file names bundle %s"
)

// Findings turns schema errors into findings. They block unless the loaded file names another bundle than the one it
// was loaded with, as then this chart's schema is not the file's own; rep is nil without a loaded file. An error below
// keys that one answer of b alone wrote (render.Tree.Owner) points at that answer and its stage, any other at Review.
func Findings(res validate.Result, rep *load.Report, tree render.Tree, b model.Bundle) []check.Finding {
	severity, note := model.SeverityError, ""
	if rep != nil && rep.HeaderChartVersion != "" && rep.HeaderChartVersion != rep.ChartVersion {
		severity = model.SeverityWarning
		note = fmt.Sprintf(otherBundleNote, res.SchemaVersion, rep.ChartVersion, rep.HeaderChartVersion)
	}
	out := make([]check.Finding, 0, len(res.Errors))
	for _, e := range res.Errors {
		msg := e.Message
		if e.Line > 0 {
			msg += fmt.Sprintf(lineSuffix, e.Line)
		}
		stage, field := origin(e.Path, tree, b)
		out = append(out, check.Finding{
			Rule: RuleSchema, Severity: severity, Layer: model.LayerSchema, Stage: stage, Field: field, Message: msg + note,
			Line: e.Line,
		})
	}
	return out
}

// origin is the stage and field of the answer that alone wrote the values at path, else Review and the override.
func origin(path string, tree render.Tree, b model.Bundle) (model.Stage, string) {
	if p, err := roundtrip.ParsePath(path); err == nil {
		if id, ok := tree.Owner(p); ok {
			if f, ok := b.Foundation(id); ok {
				return f.Stage, check.FieldOf(id)
			}
		}
	}
	return model.StageReview, FieldPrefix + path
}

// Check composes tree over l and turns the schema errors of the result into findings, as the render response and
// generate report them. chart is b's embedded chart copy (model.ChartCopy); one without a VERSION file, as a test
// bundle FS has, validates nothing.
func Check(l Layer, tree render.Tree, b model.Bundle, chart fs.FS) (Composed, []check.Finding, error) {
	c, err := Compose(l, tree)
	if err != nil {
		return Composed{}, nil, err
	}
	res, err := validate.Values(chart, c.Bytes, l.root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return c, nil, nil
	case err != nil:
		return c, nil, err
	}
	return c, Findings(res, l.Report(), tree, b), nil
}
