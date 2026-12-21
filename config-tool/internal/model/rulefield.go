package model

import (
	"fmt"
	"slices"
	"strings"
)

// FieldMatches reports whether field is pattern, or starts with pattern's prefix when pattern ends in FieldWildcard.
func FieldMatches(pattern, field string) bool {
	if prefix, ok := strings.CutSuffix(pattern, FieldWildcard); ok {
		return strings.HasPrefix(field, prefix)
	}
	return field == pattern
}

// AnswerField is the open-field id of answer id: infrastructure.<dependency>[.<question>] for a synthetic
// infrastructure answer, answers.<id> for any other.
func AnswerField(id string) string {
	if field, ok := InfraAnswerField(id); ok {
		return field
	}
	return AnswerFieldPrefix + id
}

// computedKind names r's kind when it computes its finding's field per finding; empty for a kind whose finding
// always points at r.Field.
func (r CheckRule) computedKind() string {
	for _, k := range []string{
		kindIf(r.Distinct != nil, "distinct"), kindIf(r.DIDWebHost != nil, "didWebHost"),
		kindIf(r.ComponentUnset != nil, "componentUnset"), kindIf(r.ValuePrefix != nil, "valuePrefix"),
	} {
		if k != "" {
			return k
		}
	}
	if r.CredentialType != nil {
		return ""
	}
	return r.standaloneKind()
}

// emittedFields lists the fields r's kind can emit, and the field families it emits under, each a prefix.
func (r CheckRule) emittedFields(c ruleContext) (fields, prefixes []string) {
	switch {
	case r.Distinct != nil:
		for _, id := range c.order {
			if strings.HasPrefix(id, r.Distinct.Prefix) {
				fields = append(fields, AnswerField(id))
			}
		}
	case r.DIDWebHost != nil:
		fields = []string{AnswerFieldPrefix + r.DIDWebHost.DID}
	case r.ComponentUnset != nil:
		cu := r.ComponentUnset
		for _, d := range c.deps {
			if d.ID != cu.Dependency {
				continue
			}
			for _, row := range d.Components {
				if slices.Contains(row.Questions, cu.Question) {
					fields = append(fields, AnswerField(InfraComponentQuestionID(d.ID, cu.Question, row.ID)))
				}
			}
		}
	case r.ValuePrefix != nil:
		for _, p := range r.ValuePrefix.Paths {
			fields = append(fields, OverridesFieldPrefix+p.Path)
		}
	case r.ReleaseCollision != nil:
		fields = releaseCollisionFields
	case r.ServiceReference != nil && c.services != nil:
		fields = []string{AnswerFieldPrefix + c.services.Answer}
	case r.ServiceReference != nil:
		prefixes = []string{AnswerFieldPrefix}
	case r.Needs != nil, r.ClusterWideOwner != nil, r.ClusterWideOwnerUnverified != nil:
		prefixes = []string{InfrastructureFieldPrefix}
	case r.FeatureConsistency != nil:
		prefixes = []string{FeatureFieldPrefix}
	}
	return fields, prefixes
}

// checkFieldPattern refuses a malformed pattern, a pattern on a kind whose finding points at r.Field, and a field
// that does not cover every field its kind can emit. An exact field of a computed kind must be shown in r's stage.
func checkFieldPattern(r CheckRule, c ruleContext) error {
	prefix, pattern := strings.CutSuffix(r.Field, FieldWildcard)
	kind := r.computedKind()
	switch {
	case strings.Contains(prefix, FieldWildcard):
		return fmt.Errorf("field %q: %s may only end a pattern", r.Field, FieldWildcard)
	case pattern && kind == "":
		return fmt.Errorf("field %q: only a kind that computes its field per finding takes a pattern", r.Field)
	case pattern && !strings.HasSuffix(prefix, idSeparator):
		return fmt.Errorf("field %q: a pattern ends in %q", r.Field, idSeparator+FieldWildcard)
	case kind == "":
		return nil
	}
	fields, prefixes := r.emittedFields(c)
	for _, f := range fields {
		if !FieldMatches(r.Field, f) {
			return fmt.Errorf("%s: field %q does not cover %s, which the rule can emit", kind, r.Field, f)
		}
	}
	for _, p := range prefixes {
		if !pattern || !strings.HasPrefix(p, prefix) {
			return fmt.Errorf("%s: field %q does not cover %s%s, which the rule can emit", kind, r.Field, p, FieldWildcard)
		}
	}
	if pattern || strings.HasPrefix(r.Field, OverridesFieldPrefix) {
		// A pattern's stage is anchored on what the kind names; checkValuePrefix fixes Review for overrides.
		return nil
	}
	stage, err := ruleFieldStage(r.Field, c.fs, c.features)
	if err != nil {
		return fmt.Errorf("%s: field: %w", kind, err)
	}
	if stage != r.Stage {
		return fmt.Errorf("%s: stage %s is not %s, the stage of field %s", kind, r.Stage, stage, r.Field)
	}
	return nil
}
