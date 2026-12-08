package profile

import (
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// Exclusion is what p's chosen Stage 4 modes remove from the output (ADR 0040); the zero value removes nothing.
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

// FeatureEnabled reports whether feature id is on in the state Stage 5 shows; see FeatureOn.
func (p Profile) FeatureEnabled(cat, b model.Bundle, id string) bool {
	return p.FeatureOn(cat, b)(id)
}

// FeaturesOn reports whether every feature of ids is on in the state Stage 5 shows; see FeatureOn.
func (p Profile) FeaturesOn(cat, b model.Bundle, ids []string) bool {
	on := p.FeatureOn(cat, b)
	return !slices.ContainsFunc(ids, func(id string) bool { return !on(id) })
}

// FeatureOn reports per feature what Stage 5 and the render use: effectiveState over p's role in catalogue cat, off
// while a chosen mode of b excludes it. Without p's role in cat (no role, zero cat) only a recorded state is on.
func (p Profile) FeatureOn(cat, b model.Bundle) func(id string) bool {
	excluded := p.Exclusion(b).Features
	r := findRole(cat, p.Role)
	return func(id string) bool {
		if r == nil {
			_, out := excluded[id]
			return !out && p.Features[id].Enabled
		}
		return effectiveState(r, id, p.Features, excluded).Enabled
	}
}

// FeatureGated reports per item gated on features whether one of them is off as FeatureOn says, which drops the item
// from render and rules (ADR 0044). Without a role or a catalogue nothing is gated.
func (p Profile) FeatureGated(cat, b model.Bundle) func(features []string) bool {
	if p.Role == "" || cat.Chart == "" {
		return func([]string) bool { return false }
	}
	on := p.FeatureOn(cat, b)
	return func(features []string) bool {
		return slices.ContainsFunc(features, func(id string) bool { return !on(id) })
	}
}

// OwnersOff reports per target whether it has owners and every one is off as FeatureOn says, which drops it from the
// render (model.CompiledTarget.Owners, ADR 0044). Without a role or a catalogue nothing is dropped.
func (p Profile) OwnersOff(cat, b model.Bundle) func(owners []string) bool {
	if p.Role == "" || cat.Chart == "" {
		return func([]string) bool { return false }
	}
	on := p.FeatureOn(cat, b)
	return func(owners []string) bool {
		return len(owners) > 0 && !slices.ContainsFunc(owners, on)
	}
}

// DependencyGated reports whether dependency dep of b is hidden, with features on as FeatureOn says; see
// model.Bundle.DependencyGated.
func (p Profile) DependencyGated(cat, b model.Bundle, dep string) bool {
	return b.DependencyGated(dep, p.InfraModes(), p.FeatureOn(cat, b))
}

// excludedFeatures is the feature exclusion of p's model bundle among bundles; empty when it is not shipped.
func (p Profile) excludedFeatures(bundles []model.Bundle) map[string]string {
	b := findBundle(bundles, p.Model.Chart, p.Model.Version)
	if b == nil {
		return map[string]string{}
	}
	return p.Exclusion(*b).Features
}
