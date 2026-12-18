// Package requirements lists the cluster objects a profile's values reference but the tool never creates, so that
// NEXT_STEPS.md can name them (ADR 0035). It resolves names and keys only and never reads or holds their content.
package requirements

import (
	"fmt"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
)

// Secret is a Secret in the release namespace: one the user creates before installing, unless CreatedBy is set.
type Secret struct {
	// Namespace is the profile's target namespace; empty while Stage 1 leaves it unanswered.
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	// Keys are the data keys the Secret must hold.
	Keys    []string `json:"keys"`
	Purpose string   `json:"purpose"`
	// CreatedBy is model.SecretCreatorJob for a class-A Secret the chart creates itself; Rotation is then its rotation.
	CreatedBy string `json:"createdBy,omitempty"`
	Rotation  string `json:"rotation,omitempty"`
}

// Secrets returns the Secrets p's given and derived answers name, each once, in bundle order. A requirement whose name
// or keys read an unanswered question, or whose When does not hold, is left out; rows naming the same Secret merge their keys
// and keep the first purpose. A requirement of a component a chosen mode removes, or, with p's role in catalogue cat,
// gated on a feature that is off, is left out (ADR 0040, ADR 0044). The feature secrets of on-features follow (see
// featureSecrets); values are the composed values validate.Coalesced returns. The error is render.Answers'.
func Secrets(b, cat model.Bundle, p profile.Profile, values any) ([]Secret, error) {
	answers, err := render.Answers(b, p)
	if err != nil {
		return nil, err
	}
	ex, gated := p.Exclusion(b), p.FeatureGated(cat, b)
	var secrets []Secret
	for _, r := range b.Requirements() {
		if ex.Drops(r.Features, slices.Concat(r.Refs, r.Requires)...) || gated(r.Features) {
			continue
		}
		name, keys, ok, err := r.Resolve(answers)
		if err != nil {
			return nil, fmt.Errorf("requirement %s: %w", strings.Join(r.Keys, ","), err)
		}
		if !ok {
			continue
		}
		secrets = merge(secrets, Secret{Namespace: p.Target.Namespace, Name: name, Keys: keys, Purpose: r.Purpose})
	}
	for _, s := range featureSecrets(b, cat, p, values) {
		secrets = merge(secrets, s)
	}
	return secrets, nil
}

// featureSecrets are the class-A Secrets of the features of b's chart that are on in p (ADR 0048). Each is listed
// while its neededWhen leaf reads true in values: as chart-created while every createdBy switch does too, else as a
// Secret the user creates when its otherwise says so. Its name is the nameFrom leaf's, falling back to its own.
func featureSecrets(b, cat model.Bundle, p profile.Profile, values any) []Secret {
	on := p.FeatureOn(cat, b)
	var out []Secret
	for _, f := range cat.Features {
		if f.Chart != b.Chart || !on(f.ID) {
			continue
		}
		for _, fs := range f.Secrets {
			if !isTrue(values, fs.NeededWhen) {
				continue
			}
			s := Secret{Namespace: p.Target.Namespace, Name: fs.Name, Keys: secretKeys(fs, values), Purpose: fs.Purpose}
			if name, ok := leaf(values, fs.NameFrom).(string); ok && name != "" {
				s.Name = name
			}
			switch {
			case !slices.ContainsFunc(fs.CreatedBy.Switches, func(path string) bool { return !isTrue(values, path) }):
				s.CreatedBy, s.Rotation = fs.CreatedBy.Kind, fs.Rotation
			case fs.Otherwise != model.SecretOtherwiseUser:
				continue
			}
			out = append(out, s)
		}
	}
	return out
}

// secretKeys are the keys the chart writes into fs under values: a key whose rule's when leaf is unset is left out,
// and one whose rule's nameFrom leaf names another key is listed under that name.
func secretKeys(fs model.FeatureSecret, values any) []string {
	keys := make([]string, 0, len(fs.Keys))
	for _, k := range fs.Keys {
		i := slices.IndexFunc(fs.KeyRules, func(r model.SecretKeyRule) bool { return r.Key == k })
		if i >= 0 {
			r := fs.KeyRules[i]
			if r.When != "" && !isSet(values, r.When) {
				continue
			}
			if name, ok := leaf(values, r.NameFrom).(string); ok && name != "" {
				k = name
			}
		}
		keys = append(keys, k)
	}
	return keys
}

// merge adds s to secrets, or its keys to the entry of the same name, which keeps its purpose and creator.
func merge(secrets []Secret, s Secret) []Secret {
	i := slices.IndexFunc(secrets, func(e Secret) bool { return e.Name == s.Name })
	if i < 0 {
		// Keys are re-added below, so the entry never aliases the bundle's slice.
		e := s
		e.Keys = nil
		secrets, i = append(secrets, e), len(secrets)
	}
	for _, k := range s.Keys {
		if !slices.Contains(secrets[i].Keys, k) {
			secrets[i].Keys = append(secrets[i].Keys, k)
		}
	}
	return secrets
}

// isTrue reports whether the leaf at path reads the boolean true, as the chart's `if` gates on it.
func isTrue(values any, path string) bool {
	v, _ := leaf(values, path).(bool)
	return v
}

// isSet reports whether the leaf at path is set as a chart's `if` reads it: true, or a non-empty string, list or map.
func isSet(values any, path string) bool {
	switch v := leaf(values, path).(type) {
	case bool:
		return v
	case string:
		return v != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	case nil:
		return false
	default:
		return true
	}
}

// leaf is the value at the dotted path in values, nil for an empty or unparsable path; bundle paths are checked at load.
func leaf(values any, path string) any {
	if path == "" {
		return nil
	}
	p, err := roundtrip.ParsePath(path)
	if err != nil {
		return nil
	}
	return validate.At(values, p)
}
