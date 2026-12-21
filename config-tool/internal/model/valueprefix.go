package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// MessagePrefix is the key of a valuePrefix message for the rendered prefix; the message also uses MessagePath and
// MessageValue, the offending path and its value.
const MessagePrefix = "prefix"

// valuePrefixKeys are the keys a valuePrefix message may use.
var valuePrefixKeys = []string{MessagePath, MessageValue, MessagePrefix}

// RuleValuePrefix finds each path of Paths whose composed value is a string not starting with Prefix (ADR 0049).
// It reads the composed values (check.Values), so a chart default counts; an unset path never fires.
type RuleValuePrefix struct {
	// Prefix is a template whose {{ .a.b }} actions read composed values paths; a ref that is no non-empty string
	// skips the rule.
	Prefix string           `yaml:"prefix"`
	Paths  []RulePrefixPath `yaml:"paths"`
}

// RulePrefixPath is one checked values path, checked only while its When holds.
type RulePrefixPath struct {
	Path string         `yaml:"path"`
	When *RuleValueWhen `yaml:"when"`
}

// RuleValueWhen holds while the composed scalar at Path, printed, equals Equals, or for NotEquals does not; an
// unset path or a list or map equals nothing. It has exactly one of the two.
type RuleValueWhen struct {
	Path      string `yaml:"path"`
	Equals    string `yaml:"equals"`
	NotEquals string `yaml:"notEquals"`
}

// PrefixRefs lists the values paths r's prefix template reads; the bundle validated the template.
func (r RuleValuePrefix) PrefixRefs() []string {
	_, refs, _ := parseTemplate(r.Prefix, r.Prefix)
	return refs
}

// RenderPrefix fills r's prefix from the composed values; false when a ref is not a non-empty string.
func (r RuleValuePrefix) RenderPrefix(values any) (string, bool) {
	t, refs, err := parseTemplate(r.Prefix, r.Prefix)
	if err != nil {
		return "", false
	}
	for _, ref := range refs {
		v, _ := ValueAt(values, ref)
		if s, _ := v.(string); s == "" {
			return "", false
		}
	}
	var sb strings.Builder
	if err := t.Execute(&sb, values); err != nil {
		return "", false
	}
	return sb.String(), true
}

// Holds reports whether w holds over the composed values.
func (w RuleValueWhen) Holds(values any) bool {
	v, ok := ValueAt(values, w.Path)
	equal := false
	if ok {
		switch v.(type) {
		case map[string]any, []any:
		default:
			equal = fmt.Sprint(v) == w.Equals+w.NotEquals
		}
	}
	if w.NotEquals != "" {
		return !equal
	}
	return equal
}

// ValueAt is the value at the dotted key path in a decoded values tree; false when a segment is missing.
func ValueAt(values any, path string) (any, bool) {
	p, err := roundtrip.ParsePath(path)
	if err != nil {
		return nil, false
	}
	for _, seg := range p {
		k, isKey := seg.Key()
		m, isMap := values.(map[string]any)
		if !isKey || !isMap {
			return nil, false
		}
		if values, isKey = m[k]; !isKey {
			return nil, false
		}
	}
	return values, true
}

// checkValuePrefix refuses a valuePrefix rule whose stage is not review, whose prefix does not parse or reads paths
// outside the chart, without paths, with a path or per-path when outside the chart or a when with not exactly one
// of equals and notEquals, a bad rule-level when, and a message using keys other than valuePrefixKeys.
func checkValuePrefix(r CheckRule, c ruleContext) error {
	k := r.ValuePrefix
	if r.Stage != StageReview {
		return fmt.Errorf("valuePrefix: stage %s is not %s", r.Stage, StageReview)
	}
	for i, w := range r.When {
		if err := checkWhen(w, c.fs, c.features); err != nil {
			return fmt.Errorf("when[%d]: %w", i, err)
		}
	}
	if k.Prefix == "" {
		return errors.New("valuePrefix: prefix is missing")
	}
	_, refs, err := parseTemplate(r.ID, k.Prefix)
	if err != nil {
		return fmt.Errorf("valuePrefix: prefix: %w", err)
	}
	for _, ref := range refs {
		if err := checkResourcePath(ref, false, c.topLevelKeys); err != nil {
			return fmt.Errorf("valuePrefix: prefix: %w", err)
		}
	}
	if len(k.Paths) == 0 {
		return errors.New("valuePrefix: paths is empty")
	}
	for i, p := range k.Paths {
		if err := checkPrefixPath(p, c.topLevelKeys); err != nil {
			return fmt.Errorf("valuePrefix: paths[%d]: %w", i, err)
		}
	}
	return checkMessage(r, valuePrefixKeys)
}

func checkPrefixPath(p RulePrefixPath, topLevelKeys []string) error {
	if err := checkResourcePath(p.Path, false, topLevelKeys); err != nil {
		return fmt.Errorf("path: %w", err)
	}
	w := p.When
	if w == nil {
		return nil
	}
	if err := checkResourcePath(w.Path, false, topLevelKeys); err != nil {
		return fmt.Errorf("when: path: %w", err)
	}
	if (w.Equals == "") == (w.NotEquals == "") {
		return fmt.Errorf("when: %s has not exactly one of %s", w.Path, strings.Join([]string{"equals", "notEquals"}, " and "))
	}
	return nil
}
