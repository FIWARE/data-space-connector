package profile

import (
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// Exclusion is what p's chosen Stage 4 modes remove from the output (ADR 0030); the zero value removes nothing.
// It is computed and never stored, so leaving the mode restores the recorded feature states.
type Exclusion struct {
	// Features maps every excluded feature, closed over requires, to the dependency excluding it.
	Features map[string]string
	// Foundations maps every omitted Stage 3 foundation to the dependency omitting it.
	Foundations map[string]string
}

// Drops reports whether an item gated on features, or owned by or requiring one of foundations, is removed.
func (e Exclusion) Drops(features []string, foundations ...string) bool {
	return slices.ContainsFunc(features, func(id string) bool { _, ok := e.Features[id]; return ok }) ||
		slices.ContainsFunc(foundations, func(id string) bool { _, ok := e.Foundations[id]; return ok })
}

// OnlyOmitted reports whether refs is not empty and every ref is an omitted foundation.
func (e Exclusion) OnlyOmitted(refs []string) bool {
	return len(refs) > 0 && !slices.ContainsFunc(refs, func(id string) bool { _, ok := e.Foundations[id]; return !ok })
}

// InfraModes maps every dependency with a chosen mode to that mode.
func (p Profile) InfraModes() map[string]string {
	out := map[string]string{}
	for dep, c := range p.Infrastructure {
		if c.Mode != "" {
			out[dep] = c.Mode
		}
	}
	return out
}

// Exclusion returns what p's chosen modes of model bundle b exclude and omit.
func (p Profile) Exclusion(b model.Bundle) Exclusion {
	modes := p.InfraModes()
	return Exclusion{Features: b.Excluded(modes), Foundations: b.Omitted(modes)}
}

// FeatureEnabled reports whether feature id is recorded on and no chosen mode of b excludes it.
func (p Profile) FeatureEnabled(b model.Bundle, id string) bool {
	return p.FeaturesOn(b, []string{id})
}

// FeaturesOn reports whether every feature of ids is enabled; an unrecorded or excluded feature counts as off.
func (p Profile) FeaturesOn(b model.Bundle, ids []string) bool {
	excluded := p.Exclusion(b).Features
	return !slices.ContainsFunc(ids, func(id string) bool {
		_, out := excluded[id]
		return out || !p.Features[id].Enabled
	})
}

// DependencyGated reports whether dependency dep of b is hidden; see model.Bundle.DependencyGated.
func (p Profile) DependencyGated(b model.Bundle, dep string) bool {
	return b.DependencyGated(dep, p.InfraModes(), func(id string) bool { return p.Features[id].Enabled })
}

// excludedFeatures is the feature exclusion of p's model bundle among bundles; empty when it is not shipped.
func (p Profile) excludedFeatures(bundles []model.Bundle) map[string]string {
	b := findBundle(bundles, p.Model.Chart, p.Model.Version)
	if b == nil {
		return map[string]string{}
	}
	return p.Exclusion(*b).Features
}
