package profile

import (
	"fmt"
	"maps"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// FeatureChoice is the state of one feature next to its preset value; the UI words it (ADR 0018).
type FeatureChoice struct {
	ID      string      `json:"id"`
	Offer   model.Offer `json:"offer"`
	Preset  bool        `json:"preset"`
	Enabled bool        `json:"enabled"`
	// Deliberate is set when Enabled differs from Preset and the state did not come from the preset; never while excluded.
	Deliberate bool          `json:"deliberate"`
	Source     FeatureSource `json:"source"`
	// ExcludedBy is the dependency whose chosen mode forces the feature off and stops offering it (ADR 0030).
	ExcludedBy string `json:"excludedBy,omitempty"`
}

// SetFeature records the user's toggle of feature id as source user, whatever decided it before; turning on a
// feature a chosen mode excludes fails with ErrFeatureExcluded. It never modifies p's maps and returns p unchanged
// with any error.
func (p Profile) SetFeature(bundles []model.Bundle, id string, enabled bool) (Profile, error) {
	cat, r, err := p.roleCatalogue(bundles)
	if err != nil {
		return p, err
	}
	if _, ok := r.Features[id]; !ok {
		return p, fmt.Errorf("%w %q", ErrUnknownFeature, id)
	}
	if !inScope(cat, r, id) {
		return p, fmt.Errorf("%w: %s sets values of chart %s, role %s deploys chart %s", ErrFeatureOfOtherChart, id, featureChart(cat, id), r.ID, r.Chart)
	}
	if by, ok := p.excludedFeatures(bundles)[id]; ok && enabled {
		return p, fmt.Errorf("%w: %s by dependency %s", ErrFeatureExcluded, id, by)
	}
	out := p
	out.Features = maps.Clone(p.Features)
	if out.Features == nil {
		out.Features = map[string]FeatureState{}
	}
	out.Features[id] = FeatureState{Enabled: enabled, Source: SourceUser}
	return out, nil
}

// FeatureChoices lists every feature of the role's chart in catalogue order; an unrecorded feature
// reports its preset value from the preset, an excluded one is off and not offered.
func (p Profile) FeatureChoices(bundles []model.Bundle) ([]FeatureChoice, error) {
	cat, r, err := p.roleCatalogue(bundles)
	if err != nil {
		return nil, err
	}
	excluded := p.excludedFeatures(bundles)
	choices := []FeatureChoice{}
	for _, f := range cat.Features {
		o, ok := r.Features[f.ID]
		if !ok || !inScope(cat, r, f.ID) {
			continue
		}
		preset := o.Recommends()
		s := effectiveState(r, f.ID, p.Features, excluded)
		by := excluded[f.ID]
		if by != "" {
			o = model.OfferNotOffered
		}
		choices = append(choices, FeatureChoice{
			ID: f.ID, Offer: o, Preset: preset, Enabled: s.Enabled, Source: s.Source,
			Deliberate: by == "" && s.Enabled != preset && s.Source != SourcePreset, ExcludedBy: by,
		})
	}
	return choices, nil
}

// FeatureStates is the state Stage 5 shows for every feature of catalogue cat, with the exclusion of p's modes of
// model bundle b; nil when p has no role, ErrUnknownRole when cat lacks it. The render reads it, so the two never
// drift (ADR 0032).
func (p Profile) FeatureStates(cat, b model.Bundle) (map[string]FeatureState, error) {
	if p.Role == "" {
		return nil, nil
	}
	r := findRole(cat, p.Role)
	if r == nil {
		return nil, fmt.Errorf("%w %q in bundle %s@%s", ErrUnknownRole, p.Role, cat.Chart, cat.Version)
	}
	excluded := p.Exclusion(b).Features
	out := make(map[string]FeatureState, len(cat.Features))
	for _, f := range cat.Features {
		out[f.ID] = effectiveState(r, f.ID, p.Features, excluded)
	}
	return out, nil
}

// FeatureCatalogue is the role catalogue among bundles that p's features come from; the zero bundle when p has no role.
func (p Profile) FeatureCatalogue(bundles []model.Bundle) (model.Bundle, error) {
	if p.Role == "" {
		return model.Bundle{}, nil
	}
	return CatalogueBundle(bundles, p.Model, p.Catalogue)
}

// effectiveState is feature id's recorded state, else role r's preset value (off when r does not list id), and
// always off while excluded lists id. FeatureChoices, RoleChangeTo and FeatureStates share it, so Stage 5, the
// role-change summary and the render agree (ADR 0019, ADR 0032).
func effectiveState(r *model.Role, id string, recorded map[string]FeatureState, excluded map[string]string) FeatureState {
	s, ok := recorded[id]
	if !ok {
		s = FeatureState{Enabled: r.Features[id].Recommends(), Source: SourcePreset}
	}
	if _, out := excluded[id]; out {
		s.Enabled = false
	}
	return s
}

// roleCatalogue resolves the profile's role catalogue and role.
func (p Profile) roleCatalogue(bundles []model.Bundle) (model.Bundle, *model.Role, error) {
	if p.Role == "" {
		return model.Bundle{}, nil, ErrNoRole
	}
	cat, err := CatalogueBundle(bundles, p.Model, p.Catalogue)
	if err != nil {
		return model.Bundle{}, nil, err
	}
	r := findRole(cat, p.Role)
	if r == nil {
		return model.Bundle{}, nil, fmt.Errorf("%w %q in bundle %s@%s", ErrUnknownRole, p.Role, cat.Chart, cat.Version)
	}
	return cat, r, nil
}
