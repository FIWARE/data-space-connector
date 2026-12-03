package check

import (
	"cmp"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/resolve"
)

// Need is a feature of the catalogue whose infrastructure dependency is not met, and why (ADR 0033).
type Need struct {
	Feature    string
	Dependency string
	Reason     model.NeedReason
}

// Unmet lists the needs of catalogue cat's features that model bundle b's dependencies do not meet under p and v, in
// catalogue order, then by dependency id. A loaded owner switch does not meet a need; a preset entry is never
// reported as excluded, since a mode excludes preset features by design.
func Unmet(b, cat model.Bundle, p profile.Profile, v render.Values) []Need {
	on := p.FeatureOn(cat, b)
	cat = catalogueOr(cat, b)
	var out []Need
	for _, f := range cat.Features {
		var needs []Need
		if on(f.ID) {
			for _, id := range f.Needs {
				d, ok := b.Dependency(id)
				if ok && NeedMode(d, p, on, v) == "" {
					needs = append(needs, Need{Feature: f.ID, Dependency: id, Reason: model.NeedOff})
				}
			}
		}
		if s, ok := p.Features[f.ID]; ok && s.Enabled && s.Source != profile.SourcePreset {
			for _, d := range b.Infrastructure {
				if m, ok := d.Mode(p.Infrastructure[d.ID].Mode); ok && slices.Contains(m.Excluded, f.ID) {
					needs = append(needs, Need{Feature: f.ID, Dependency: d.ID, Reason: model.NeedExcluded})
				}
			}
		}
		slices.SortFunc(needs, func(a, b Need) int { return cmp.Compare(a.Dependency, b.Dependency) })
		out = append(out, needs...)
	}
	return out
}

// NeedMode is the mode Unmet counts for d: p's chosen mode, else ownership.DefaultMode. Unlike
// ownership.EffectiveMode it ignores a loaded owner switch, so an empty result is exactly a NeedOff.
func NeedMode(d model.Dependency, p profile.Profile, on func(string) bool, v render.Values) string {
	return cmp.Or(p.Infrastructure[d.ID].Mode, ownership.DefaultMode(d, on, v))
}

// needs returns one finding per unmet need of r's reason, pointing at the dependency's Stage 4 field and doc. Related
// names the feature, so the findings of several features needing one dependency stay distinct.
func needs(b, cat model.Bundle, r model.CheckRule, p profile.Profile, v render.Values) ([]Finding, error) {
	var out []Finding
	for _, n := range Unmet(b, cat, p, v) {
		if n.Reason != r.Needs.Reason {
			continue
		}
		d, _ := b.Dependency(n.Dependency)
		msg, err := r.RenderMessage(map[string]string{
			model.MessageFeature: featureTitle(catalogueOr(cat, b), n.Feature), model.MessageDependency: d.Title,
		})
		if err != nil {
			return nil, err
		}
		f := finding(r, model.InfrastructureFieldPrefix+d.ID, model.FeatureFieldPrefix+n.Feature, msg)
		f.Doc = cmp.Or(d.Doc, r.Doc)
		out = append(out, f)
	}
	return out, nil
}

// featureConsistency returns one finding per requires or conflicts the effective feature state breaks. Settle runs
// with every feature fixed, so it moves nothing and reports exactly the contradictions; fixing only the recorded
// entries would let it quietly pull on an unrecorded feature the render keeps off.
func featureConsistency(b, cat model.Bundle, r model.CheckRule, p profile.Profile) ([]Finding, error) {
	on := p.FeatureOn(cat, b)
	cat = catalogueOr(cat, b)
	state := make(map[string]bool, len(cat.Features))
	for _, f := range cat.Features {
		state[f.ID] = on(f.ID)
	}
	res := resolve.NewGraph(cat.Features).Settle(state, state, p.Exclusion(b).Features)
	var out []Finding
	for _, u := range res.Unresolved {
		data := map[string]string{model.MessageFeature: featureTitle(cat, u.Feature), model.MessageOther: featureTitle(cat, u.Other)}
		fill := r.RenderMessage
		if u.Relation == resolve.Conflicts {
			fill = r.RenderConflictMessage
		}
		msg, err := fill(data)
		if err != nil {
			return nil, err
		}
		out = append(out, finding(r, model.FeatureFieldPrefix+u.Feature, model.FeatureFieldPrefix+u.Other, msg))
	}
	return out, nil
}

// catalogueOr is cat, or b for the zero catalogue (render.Options without one), so b's own features still count.
func catalogueOr(cat, b model.Bundle) model.Bundle {
	if cat.Chart == "" {
		return b
	}
	return cat
}

// featureTitle is the title of feature id in cat, or id when cat lacks it.
func featureTitle(cat model.Bundle, id string) string {
	if i := slices.IndexFunc(cat.Features, func(f model.Feature) bool { return f.ID == id }); i >= 0 {
		return cat.Features[i].Title
	}
	return id
}
