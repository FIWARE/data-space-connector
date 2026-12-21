// Package gate runs the three validation layers over one profile, each independently of the others' result, and
// decides whether the findings block generation (ADR 0049). L1 is the schema, L2 the bundle rules, L3 the helm render.
package gate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/helmrender"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
)

const (
	// RuleRenderSkipped is the info finding of an L3 that had no chart to render.
	RuleRenderSkipped = "render-skipped"
	// RuleRenderNotRun warns that L3 could not run (unreadable chart, timeout); it is not a template failure.
	RuleRenderNotRun = "render-not-run"
	// RuleLayerFailed is an error finding of a layer that failed internally, e.g. values that do not compose.
	RuleLayerFailed = "layer-failed"

	// RenderTimeout bounds L3; the umbrella chart renders in seconds, so this only stops a runaway template.
	RenderTimeout = 2 * time.Minute

	// redacted replaces a secret value wherever a finding's message or a layer's reason quotes it.
	redacted = "[redacted]"
	// envNameKey is the sibling key naming an env-style list element ({name, value}).
	envNameKey = "name"

	reasonNoChart     = "no chart directory: pass --chart-dir or run inside a checkout of the chart"
	reasonNotComposed = "the values did not compose"
	// reasonNoProfile says why ValidateFile does not run L2.
	reasonNoProfile = "the rules need a profile"
	// reasonValueRules says L2 ran without its rules over the composed values.
	reasonValueRules = "rules over the composed values skipped: " + reasonNotComposed
	// whatCoalesce prefixes the error of values that composed but could not be merged over the chart defaults.
	whatCoalesce = "the values could not be coalesced"
	// reasonValueRulesFailed says L2 ran but its rules over the composed values failed internally.
	reasonValueRulesFailed = "rules over the composed values not evaluated"
)

// Input is one profile's state as the render response and generate see it.
type Input struct {
	Bundle model.Bundle
	// Profile is settled (ownership.Settle) and Options the options it was rendered with; Tree is that render.
	Profile profile.Profile
	Options render.Options
	Tree    render.Tree
	Layer   overrides.Layer
	Env     ownership.Env
	// Chart is the bundle's embedded chart copy (model.ChartCopy) L1 validates against.
	Chart fs.FS
	// ChartDir is the chart L3 renders; empty skips L3 with an info finding.
	ChartDir string
}

// LayerStatus says whether a layer ran; Reason says why it did not, or what part of it was skipped.
type LayerStatus struct {
	Layer  model.Layer `json:"layer"`
	Ran    bool        `json:"ran"`
	Reason string      `json:"reason,omitempty"`
}

// Result is the findings of all layers sorted as check.Sort does, with secret values redacted.
type Result struct {
	Findings []check.Finding `json:"findings"`
	// Blocking is check.Blocking of Findings: any error blocks, warnings and info never do.
	Blocking bool          `json:"blocking"`
	Layers   []LayerStatus `json:"layers"`
	// Values is the composed values file generate writes; nil when the values did not compose.
	Values []byte `json:"-"`
}

// Validate runs L1, L2 and L3 over in. A layer that fails internally reports an error finding; the others still run.
// Only ctx ending stops L3 early, as a warning.
func Validate(ctx context.Context, in Input) Result {
	return run(ctx, in, true)
}

// ValidateFile runs L1 and L3 over a values file without a profile (dsc-config validate): in.Tree is empty and in.Layer
// the loaded file. L2 needs a profile, so its status says it did not run (TECH_STACK.md#decision).
func ValidateFile(ctx context.Context, in Input) Result {
	return run(ctx, in, false)
}

// run is Validate, with L2 only when rules is set.
func run(ctx context.Context, in Input, rules bool) Result {
	var res Result
	composed, schema, err := overrides.Check(in.Layer, in.Tree, in.Bundle, in.Chart)
	composedOK := err == nil
	var coalesced, supplied any
	var coalesceErr error
	if composedOK {
		res.Values = composed.Bytes
		res.Findings = append(res.Findings, schema...)
		res.Layers = append(res.Layers, LayerStatus{Layer: model.LayerSchema, Ran: true})
		coalesced, coalesceErr = validate.Coalesced(in.Chart, composed.Bytes, in.Layer.Root())
		supplied = suppliedValues(composed.Bytes, in.Layer.Root())
	} else {
		res.fail(model.LayerSchema, "schema not checked", err)
	}
	if rules {
		res.rules(in, composedOK, coalesced, coalesceErr)
	} else {
		res.Layers = append(res.Layers, LayerStatus{Layer: model.LayerRules, Reason: reasonNoProfile})
	}
	if composedOK {
		res.render(ctx, in, composed)
	} else {
		res.Layers = append(res.Layers, LayerStatus{Layer: model.LayerRender, Reason: reasonNotComposed})
	}
	if composedOK {
		res.Findings = overrides.Locate(res.Findings, composed)
	}
	for i, f := range res.Findings {
		res.Findings[i] = check.Explain(f)
	}
	// Chart defaults are public in values.yaml, so only what the user supplied is redacted.
	res.redact(secretValues(in.Bundle.Guard(), supplied))
	if res.Findings == nil {
		res.Findings = []check.Finding{}
	}
	check.Sort(res.Findings)
	res.Blocking = check.Blocking(res.Findings)
	return res
}

// rules runs L2: the rules over the answers, and over the coalesced values when they composed. A coalesce failure
// (coalesceErr) is an error finding like a failure of those rules, since they could not run.
func (r *Result) rules(in Input, composedOK bool, coalesced any, coalesceErr error) {
	findings, err := check.Evaluate(in.Bundle, in.Profile, in.Options, in.Env)
	if err != nil {
		r.fail(model.LayerRules, "rules not evaluated", err)
		return
	}
	r.Findings = append(r.Findings, findings...)
	status := LayerStatus{Layer: model.LayerRules, Ran: true}
	if !composedOK {
		status.Reason = reasonValueRules
		r.Layers = append(r.Layers, status)
		return
	}
	var values []check.Finding
	err = coalesceErr
	if err != nil {
		err = fmt.Errorf("%s: %w", whatCoalesce, err)
	} else {
		values, err = check.Values(in.Bundle, in.Options.Catalogue, in.Profile, coalesced)
	}
	if err != nil {
		// The answer rules above did run and report, so only this part of L2 is missing; an error, so it blocks.
		status.Reason = reasonValueRulesFailed + ": " + err.Error()
		f := finding(RuleLayerFailed, model.SeverityError, status.Reason)
		f.Layer = model.LayerRules
		values = []check.Finding{f}
	}
	r.Findings = append(r.Findings, values...)
	r.Layers = append(r.Layers, status)
}

// render runs L3 on composed, bounded by RenderTimeout.
func (r *Result) render(ctx context.Context, in Input, composed overrides.Composed) {
	if in.ChartDir == "" {
		r.Findings = append(r.Findings, finding(RuleRenderSkipped, model.SeverityInfo, "template render skipped: "+reasonNoChart))
		r.Layers = append(r.Layers, LayerStatus{Layer: model.LayerRender, Reason: reasonNoChart})
		return
	}
	values, err := chartValues(composed.Bytes, in.Layer.Root())
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, RenderTimeout)
		defer cancel()
		var findings []check.Finding
		findings, err = helmrender.Render(ctx, helmrender.Options{
			ChartDir: in.ChartDir, Chart: in.Bundle.Chart, Release: in.Profile.Target.ReleaseName,
			Namespace: in.Profile.Target.Namespace, BundleVersion: in.Bundle.Version,
		}, values)
		if err == nil {
			for i := range findings {
				attributeRender(&findings[i], in, composed)
			}
			r.Findings = append(r.Findings, findings...)
			r.Layers = append(r.Layers, LayerStatus{Layer: model.LayerRender, Ran: true})
			return
		}
	}
	reason := err.Error()
	if errors.Is(err, context.DeadlineExceeded) {
		reason = fmt.Sprintf("the render took longer than %s", RenderTimeout)
	}
	r.Findings = append(r.Findings, finding(RuleRenderNotRun, model.SeverityWarning, "template render did not run: "+reason))
	r.Layers = append(r.Layers, LayerStatus{Layer: model.LayerRender, Reason: reason})
}

// attributeRender points an L3 finding that names a values path at the key that produced the failing value: the
// longest prefix of the path present in composed, since Helm names the whole chain including the segment that failed.
// A shorter prefix counts only when it is not a mapping: a mapping lacking the next segment means the chart default
// did, so like a path with no prefix at all the finding stays on Review with its template.
func attributeRender(f *check.Finding, in Input, composed overrides.Composed) {
	p, err := roundtrip.ParsePath(f.Path)
	if err != nil {
		return
	}
	for n := len(p); n > 0; n-- {
		prefix := p[:n].String()
		if composed.PathLine(prefix) == 0 {
			continue
		}
		if n < len(p) && composed.Mapping(prefix) {
			return
		}
		f.Stage, f.Field, f.PathLine = overrides.Attribute(prefix, in.Tree, in.Bundle, composed)
		return
	}
}

// fail records that layer failed internally as an error finding and its status.
func (r *Result) fail(layer model.Layer, what string, err error) {
	f := finding(RuleLayerFailed, model.SeverityError, what+": "+err.Error())
	f.Layer = layer
	r.Findings = append(r.Findings, f)
	r.Layers = append(r.Layers, LayerStatus{Layer: layer, Reason: err.Error()})
}

// redact replaces every secret value in the findings' messages and the layers' reasons; longer values go first, so a
// secret containing another is replaced whole.
func (r *Result) redact(secrets []string) {
	if len(secrets) == 0 {
		return
	}
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	pairs := make([]string, 0, 2*len(secrets))
	for _, s := range secrets {
		pairs = append(pairs, s, redacted)
	}
	rep := strings.NewReplacer(pairs...)
	for i := range r.Findings {
		r.Findings[i].Message = rep.Replace(r.Findings[i].Message)
	}
	for i := range r.Layers {
		r.Layers[i].Reason = rep.Replace(r.Layers[i].Reason)
	}
}

// chartValues is the values under root of composed, the document helm renders; composed itself when root is empty.
func chartValues(composed []byte, root roundtrip.Path) ([]byte, error) {
	if len(root) == 0 {
		return composed, nil
	}
	all, err := validate.Decode(composed)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(validate.At(all, root))
}

// suppliedValues is composed's values under root without chart defaults; nil when they do not decode.
func suppliedValues(composed []byte, root roundtrip.Path) any {
	all, err := validate.Decode(composed)
	if err != nil {
		return nil
	}
	return validate.At(all, root)
}

// secretValues lists the non-empty string leaves of values that the guard treats as secret material.
func secretValues(g model.Guard, values any) []string {
	var out []string
	var walk func(p roundtrip.Path, v any, envName string)
	walk = func(p roundtrip.Path, v any, envName string) {
		switch t := v.(type) {
		case map[string]any:
			name, _ := t[envNameKey].(string)
			for k, c := range t {
				walk(append(slices.Clip(p), roundtrip.Key(k)), c, name)
			}
		case []any:
			for i, c := range t {
				walk(append(slices.Clip(p), roundtrip.Index(i)), c, "")
			}
		case string:
			if t != "" && (g.Refuses(p) || g.RefusesEnv(p, envName)) && !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	walk(nil, values, "")
	return out
}

// finding is a gate finding on Review, in layer render unless the caller sets Layer.
func finding(rule string, severity model.Severity, message string) check.Finding {
	return check.Finding{Rule: rule, Severity: severity, Layer: model.LayerRender, Stage: model.StageReview, Message: message}
}
