// Package check evaluates a bundle's L2 rules over a profile (ADR 0031); only error findings block generate.
package check

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// Finding is one rule that holds for a profile, addressed by the open-field id it points at.
type Finding struct {
	Rule     string         `json:"rule"`
	Severity model.Severity `json:"severity"`
	Layer    model.Layer    `json:"layer"`
	Stage    model.Stage    `json:"stage"`
	Field    string         `json:"field"`
	Message  string         `json:"message"`
	// Consequence says what breaks while the finding stands; fixed text from the rule (ADR 0050).
	Consequence string `json:"consequence"`
	Doc         string `json:"doc"`
	// Related is the other field a distinct, didWebHost, needs or featureConsistency finding concerns; empty for a when rule.
	Related string `json:"related,omitempty"`
	// Line is the composed file's line of a schema finding (overrides.Findings), the template's line of a render
	// finding; 0 when it has none.
	Line int `json:"line,omitempty"`
	// Template is the chart template a render finding points at; empty for the other layers.
	Template string `json:"template,omitempty"`
	// Path is the raw values path the finding concerns, shown as its detail; empty when it names none.
	Path string `json:"path,omitempty"`
	// PathLine is Path's key line in the composed file (overrides.Locate); 0 when the file lacks it.
	PathLine int `json:"pathLine,omitempty"`
}

const (
	// didWebPrefix starts a did:web DID; its method-specific id follows.
	didWebPrefix = "did:web:"
	// didWebSeparator ends the host of a did:web method-specific id; a path follows it, and decoded, a port.
	didWebSeparator = ":"
	// rootDot is the trailing dot of a fully qualified host name.
	rootDot = "."
	// idSeparator ends the dependency segment of an infrastructure field.
	idSeparator = "."
)

// Evaluate returns the findings of b's rules over p, layer rules, sorted as Sort does; a rule's own
// findings keep foundation order. Rules read resolved answers, so a derived default counts, and read features only
// through a when on features.<id>, in componentUnset, which skips the rows Stage 4 hides, and in needs and
// featureConsistency (ADR 0043). The precondition kinds
// read the tree rendered with opts over the loaded file, the ownership kinds also env. p is settled
// first (ownership.Settle). It errors when the answers do not resolve or the render fails.
func Evaluate(b model.Bundle, p profile.Profile, opts render.Options, env ownership.Env) ([]Finding, error) {
	p = ownership.Settle(b, p, opts.Overrides)
	answers, err := render.Answers(b, p)
	if err != nil {
		return nil, err
	}
	tree, err := render.Render(b, p, opts)
	if err != nil {
		return nil, err
	}
	values := newChartValues(tree, opts.Overrides)
	cat := opts.Catalogue
	dropped := droppedFoundations(b, cat, p)
	findings := []Finding{}
	for _, r := range b.CheckRules() {
		var fs []Finding
		switch {
		// Values evaluates it over the composed values, which Evaluate does not have.
		case r.ValuePrefix != nil:
		case r.Distinct != nil:
			if allHold(b, cat, r.When, p, answers) {
				fs, err = distinct(b, r, p, answers, dropped)
			}
		case r.DIDWebHost != nil:
			fs = didWebHost(r, answers)
		case r.ClusterWideOwner != nil, r.ClusterWideOwnerUnverified != nil:
			fs, err = clusterWideOwner(b, r, p, env, values.Values)
		case r.ReleaseCollision != nil:
			fs, err = releaseCollision(b, r, p, env, values.Values)
		case r.Needs != nil:
			fs, err = needs(b, cat, r, p, values.Values)
		case r.FeatureConsistency != nil:
			fs, err = featureConsistency(b, cat, r, p)
		case r.CredentialType != nil:
			fs, err = credentialType(b, cat, r, p, tree)
		case r.ServiceReference != nil:
			fs, err = serviceReference(b, r, values, answers)
		// Before the plain when case: a memoryLimit rule's when is only its precondition.
		case r.MemoryLimit != nil:
			if allHold(b, cat, r.When, p, answers) {
				fs, err = memoryLimit(b, r, values)
			}
		case r.CACoverage != nil:
			if allHold(b, cat, r.When, p, answers) {
				fs, err = caCoverage(b, r, tree, values)
			}
		case r.NoProxyCoverage != nil:
			if allHold(b, cat, r.When, p, answers) {
				fs, err = noProxyCoverage(b, r, p, answers, values)
			}
		case r.ComponentUnset != nil:
			if allHold(b, cat, r.When, p, answers) {
				fs, err = componentUnset(b, cat, r, p, answers)
			}
		case r.InClusterReference != nil:
			if allHold(b, cat, r.When, p, answers) {
				fs, err = inClusterReference(b, r, p, answers, values)
			}
		case r.ValueSet != nil:
			if allHold(b, cat, r.When, p, answers) && valueSet(r, values) {
				fs = []Finding{finding(r, r.Field, "", r.Message)}
			}
		case allHold(b, cat, r.When, p, answers):
			fs = []Finding{finding(r, r.Field, "", r.Message)}
		}
		if err != nil {
			return nil, err
		}
		findings = append(findings, slices.DeleteFunc(fs, func(f Finding) bool { return dropped(answerID(b, f.Field)) })...)
	}
	Sort(findings)
	return findings, nil
}

// Sort orders findings by severity, layer, stage and rule id, in place; equal ones keep their order.
func Sort(findings []Finding) {
	slices.SortStableFunc(findings, func(a, b Finding) int {
		return cmp.Or(
			cmp.Compare(a.Severity.Rank(), b.Severity.Rank()),
			cmp.Compare(a.Layer.Rank(), b.Layer.Rank()),
			cmp.Compare(a.Stage.Rank(), b.Stage.Rank()),
			strings.Compare(a.Rule, b.Rule),
		)
	})
}

// droppedFoundations reports per foundation id whether the rules ignore it: it configures a component a chosen mode
// removes (ADR 0040) or, with p's role in cat, is gated on a feature that is off (ADR 0044). A dependency's mode
// question is never dropped, so the user can switch the excluding mode back.
func droppedFoundations(b, cat model.Bundle, p profile.Profile) func(id string) bool {
	ex, gated := p.Exclusion(b), p.FeatureGated(cat, b)
	return func(id string) bool {
		f, ok := b.Foundation(id)
		if !ok || slices.ContainsFunc(b.Infrastructure, func(d model.Dependency) bool { return model.InfraModeID(d.ID) == id }) {
			return false
		}
		return ex.Drops(f.Features, id) || gated(f.Features)
	}
}

// Blocking reports whether any finding is an error, which stops generate.
func Blocking(findings []Finding) bool {
	return slices.ContainsFunc(findings, func(f Finding) bool { return f.Severity == model.SeverityError })
}

func finding(r model.CheckRule, field, related, message string) Finding {
	return Finding{
		Rule: r.ID, Severity: r.Severity, Layer: model.LayerRules, Stage: r.Stage, Field: field, Related: related, Message: message,
		Consequence: r.Consequence, Doc: r.Doc,
	}
}

// distinct returns one finding per pair of r's foundations resolving to the same value: hosts compare normalized,
// dbName values exactly, since quoted PostgreSQL identifiers are case-sensitive. It points at the pinned one of the
// pair when exactly one is given, else at the later one. A dropped foundation takes no part.
func distinct(b model.Bundle, r model.CheckRule, p profile.Profile, answers map[string]any, dropped func(string) bool) ([]Finding, error) {
	ids := slices.DeleteFunc(b.DistinctIDs(r), dropped)
	if len(ids) == 0 {
		return nil, nil
	}
	resolve := host
	if f, _ := b.Foundation(ids[0]); f.Type == model.TypeDBName {
		resolve = exact
	}
	var out []Finding
	for i, first := range ids {
		v, ok := resolve(answers, first)
		if !ok {
			continue
		}
		for _, second := range ids[i+1:] {
			if v2, ok := resolve(answers, second); !ok || v2 != v {
				continue
			}
			msg, err := r.RenderMessage(map[string]string{
				model.MessageFirst: label(b, first), model.MessageSecond: label(b, second),
				model.MessageHost: v, model.MessageValue: v,
			})
			if err != nil {
				return nil, err
			}
			field, related := second, first
			if given(p, first) && !given(p, second) {
				field, related = first, second
			}
			out = append(out, finding(r, FieldOf(field), FieldOf(related), msg))
		}
	}
	return out, nil
}

// componentUnset returns one finding per components row of r's dependency that asks r's question, whose features
// are all on, whose question's when holds, and whose expanded answer does not resolve. It points at that row's field.
func componentUnset(b, cat model.Bundle, r model.CheckRule, p profile.Profile, answers map[string]any) ([]Finding, error) {
	cu := r.ComponentUnset
	d, _ := b.Dependency(cu.Dependency)
	var out []Finding
	for _, row := range d.Components {
		if !slices.Contains(row.Questions, cu.Question) {
			continue
		}
		id := model.InfraComponentQuestionID(d.ID, cu.Question, row.ID)
		f, _ := b.Foundation(id)
		if _, ok := answers[id]; ok || !p.FeaturesOn(cat, b, f.Features) || !conditionsHold(f.AskedWhen, answers) {
			continue
		}
		msg, err := r.RenderMessage(map[string]string{
			model.MessageComponent: row.Label, model.MessageField: perComponentLabel(d, cu.Question),
		})
		if err != nil {
			return nil, err
		}
		out = append(out, finding(r, FieldOf(id), "", msg))
	}
	return out, nil
}

// conditionsHold reports whether every condition holds over the resolved answers.
func conditionsHold(cs []model.TargetCondition, answers map[string]any) bool {
	return !slices.ContainsFunc(cs, func(c model.TargetCondition) bool { return !c.Holds(answers) })
}

// perComponentLabel is the label of perComponent question q of d; the bundle validated that one mode declares it.
func perComponentLabel(d model.Dependency, q string) string {
	for _, m := range d.Modes {
		if i := slices.IndexFunc(m.PerComponent, func(pq model.Question) bool { return pq.ID == q }); i >= 0 {
			return m.PerComponent[i].Label
		}
	}
	return q
}

// didWebHost returns a finding when the resolved DID is a did:web whose host is not the resolved document host.
func didWebHost(r model.CheckRule, answers map[string]any) []Finding {
	did, ok := answers[r.DIDWebHost.DID].(string)
	msid, isWeb := strings.CutPrefix(did, didWebPrefix)
	docHost, hostOK := host(answers, r.DIDWebHost.Host)
	if !ok || !isWeb || !hostOK {
		return nil
	}
	enc, _, _ := strings.Cut(msid, didWebSeparator)
	// The did type admits only well-formed percent-encoding, so decoding fails only on a hand-built profile.
	dec, err := url.PathUnescape(enc)
	if err != nil {
		dec = enc
	}
	didHost, _, _ := strings.Cut(dec, didWebSeparator)
	if normalize(didHost) == docHost {
		return nil
	}
	return []Finding{finding(r, model.AnswerFieldPrefix+r.DIDWebHost.DID, model.AnswerFieldPrefix+r.DIDWebHost.Host, r.Message)}
}

// host returns the normalized resolved answer id; false when it is unanswered.
func host(answers map[string]any, id string) (string, bool) {
	s, ok := answers[id].(string)
	return normalize(s), ok
}

// exact returns the resolved answer id unchanged; false when it is unanswered.
func exact(answers map[string]any, id string) (string, bool) {
	s, ok := answers[id].(string)
	return s, ok
}

// normalize makes host names compare equal regardless of case and a trailing root dot.
func normalize(h string) string {
	return strings.ToLower(strings.TrimSuffix(h, rootDot))
}

// label is the label of foundation id as the bundle declares it, or for an expanded perComponent answer, the label
// of its components row.
func label(b model.Bundle, id string) string {
	if i := slices.IndexFunc(b.Foundations, func(f model.Foundation) bool { return f.ID == id }); i >= 0 {
		return b.Foundations[i].Label
	}
	for _, d := range b.Dependencies() {
		for _, row := range d.Components {
			for _, q := range row.Questions {
				if model.InfraComponentQuestionID(d.ID, q, row.ID) == id {
					return row.Label
				}
			}
		}
	}
	return id
}

// FieldOf is the open-field id of answer id: its infrastructure field for a synthetic answer, else answers.<id>.
func FieldOf(id string) string {
	return model.AnswerField(id)
}

// given reports whether p answers id itself, rather than id deriving from a default.
func given(p profile.Profile, id string) bool {
	field, ok := model.InfraAnswerField(id)
	if !ok {
		_, ok = p.Answers[id]
		return ok
	}
	dep, local, _ := strings.Cut(strings.TrimPrefix(field, model.InfrastructureFieldPrefix), idSeparator)
	_, ok = p.Infrastructure[dep].Answers[local]
	return ok
}

// allHold reports whether every condition of ws holds.
func allHold(b, cat model.Bundle, ws []model.RuleWhen, p profile.Profile, answers map[string]any) bool {
	return !slices.ContainsFunc(ws, func(w model.RuleWhen) bool { return !holds(b, cat, w, p, answers) })
}

// holds reports whether w's field resolves to w.Equals, for NotEquals whether it does not resolve to it, or for
// Unset or Set whether the answer is absent or resolves; an unanswered or non-string field never equals anything.
func holds(b, cat model.Bundle, w model.RuleWhen, p profile.Profile, answers map[string]any) bool {
	if w.Unset || w.Set {
		_, ok := answers[answerID(b, w.Field)]
		return ok == w.Set
	}
	v, ok := value(b, cat, w.Field, p, answers)
	if w.NotEquals != "" {
		return !ok || v != w.NotEquals
	}
	return ok && v == w.Equals
}

// value reads a field the bundle validated as addressable.
func value(b, cat model.Bundle, field string, p profile.Profile, answers map[string]any) (string, bool) {
	switch field {
	case model.FieldTargetEnvironment:
		return string(p.Target.Environment), p.Target.Environment != ""
	case model.FieldTargetNamespace:
		return p.Target.Namespace, p.Target.Namespace != ""
	case model.FieldTargetReleaseName:
		return p.Target.ReleaseName, p.Target.ReleaseName != ""
	}
	if id, ok := strings.CutPrefix(field, model.FeatureFieldPrefix); ok {
		if p.FeatureEnabled(cat, b, id) {
			return model.FeatureOn, true
		}
		return model.FeatureOff, true
	}
	s, ok := answers[answerID(b, field)].(string)
	return s, ok
}

// answerID is the resolved-answer id of an answers.<id> or infrastructure.<dep>[.<q>] field.
func answerID(b model.Bundle, field string) string {
	if id, ok := b.InfraFieldAnswer(field); ok {
		return id
	}
	return strings.TrimPrefix(field, model.AnswerFieldPrefix)
}
