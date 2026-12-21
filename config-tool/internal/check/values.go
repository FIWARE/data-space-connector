package check

import (
	"fmt"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// overridesFieldPrefix starts the field of a finding on a composed values path; overrides.FieldPrefix, which this
// package cannot import, is the same (the test keeps them equal).
const overridesFieldPrefix = model.OverridesFieldPrefix

// Values returns the findings of b's rules that read the composed values (valuePrefix), sorted as Sort does.
// coalesced is validate.Coalesced's result, so a chart default counts. It errors when the answers do not resolve.
func Values(b, cat model.Bundle, p profile.Profile, coalesced any) ([]Finding, error) {
	answers, err := render.Answers(b, p)
	if err != nil {
		return nil, err
	}
	findings := []Finding{}
	for _, r := range b.CheckRules() {
		if r.ValuePrefix == nil || !allHold(b, cat, r.When, p, answers) {
			continue
		}
		fs, err := valuePrefix(r, coalesced)
		if err != nil {
			return nil, err
		}
		findings = append(findings, fs...)
	}
	Sort(findings)
	return findings, nil
}

// valuePrefix returns one finding per path of r whose when holds and whose value is a string outside r's rendered
// prefix; nothing when the prefix does not render.
func valuePrefix(r model.CheckRule, coalesced any) ([]Finding, error) {
	prefix, ok := r.ValuePrefix.RenderPrefix(coalesced)
	if !ok {
		return nil, nil
	}
	var out []Finding
	for _, p := range r.ValuePrefix.Paths {
		if p.When != nil && !p.When.Holds(coalesced) {
			continue
		}
		v, _ := model.ValueAt(coalesced, p.Path)
		s, ok := v.(string)
		if !ok || s == "" || strings.HasPrefix(s, prefix) {
			continue
		}
		msg, err := r.RenderMessage(map[string]string{model.MessagePath: p.Path, model.MessageValue: s, model.MessagePrefix: prefix})
		if err != nil {
			return nil, fmt.Errorf("rule %s: %w", r.ID, err)
		}
		out = append(out, finding(r, overridesFieldPrefix+p.Path, "", msg))
	}
	return out, nil
}
