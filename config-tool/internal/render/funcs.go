package render

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// evaluate computes a target's value. Every answer it references is in answers; ns is the same
// answers nested by id segment, the namespace its templates run against. A join leaves out the args live drops.
func evaluate(t model.CompiledTarget, answers, ns map[string]any, live func(refs []string) bool) (any, error) {
	switch t.Fn {
	case model.FnConst:
		return t.Value, nil
	case model.FnCopy:
		// A copy target references exactly one answer; its value keeps its type.
		return answers[t.Refs[0]], nil
	case model.FnTpl:
		return model.Execute(t.Templates()[0], ns)
	case model.FnInt:
		s, err := model.Execute(t.Templates()[0], ns)
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			// The answer types admit only well-formed values, so this is a bundle bug.
			return nil, fmt.Errorf("fn %s: %q is not an integer", model.FnInt, s)
		}
		return n, nil
	case model.FnJoin:
		parts := make([]string, 0, len(t.Templates()))
		for i, tpl := range t.Templates() {
			if !live(t.ArgRefs()[i]) {
				continue
			}
			s, err := model.Execute(tpl, ns)
			if err != nil {
				return nil, err
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, t.Sep), nil
	}
	return nil, fmt.Errorf("fn %q is unknown", t.Fn)
}
