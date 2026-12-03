package profile

import (
	"fmt"
	"maps"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/resolve"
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
	// RequiredBy are the on features that directly require this one, in catalogue order (ADR 0033).
	RequiredBy []string `json:"requiredBy,omitempty"`
}

// Toggle is ToggleFeature's resolution plus the changes that need the user's consent (ADR 0033).
type Toggle struct {
	resolve.Resolution
	Consent []resolve.Change
	// Pending is set when Consent was not given, so the returned profile is p unchanged: a preview.
	Pending bool
}

// ToggleFeature records the user's toggle of feature id as source user and closes it over requires and conflicts
// (ADR 0033): every other change is recorded as source dependency. loaded holds the values file's toggles (nil
// without one). When a change turns a feature off or moves a toggle the file set and confirm is false, it returns p
// itself with Pending set: the preview. It never modifies p's maps and touches no field but Features.
func (p Profile) ToggleFeature(bundles []model.Bundle, id string, on, confirm bool, loaded map[string]bool) (Profile, Toggle, error) {
	cat, r, err := p.roleCatalogue(bundles)
	if err != nil {
		return p, Toggle{}, err
	}
	if _, ok := r.Features[id]; !ok {
		return p, Toggle{}, fmt.Errorf("%w %q", ErrUnknownFeature, id)
	}
	if !inScope(cat, r, id) {
		return p, Toggle{}, fmt.Errorf("%w: %s sets values of chart %s, role %s deploys chart %s", ErrFeatureOfOtherChart, id, featureChart(cat, id), r.ID, r.Chart)
	}
	excluded := p.excludedFeatures(bundles)
	if by, ok := excluded[id]; ok && on {
		return p, Toggle{}, fmt.Errorf("%w: %s by dependency %s", ErrFeatureExcluded, id, by)
	}
	res := resolve.NewGraph(cat.Features).Toggle(onStates(cat, r, p.Features, excluded), excluded, id, on)
	for _, c := range res.Changes {
		if c.On && !inScope(cat, r, c.Feature) {
			return p, Toggle{Resolution: res}, fmt.Errorf("%w: %s requires %s of chart %s, role %s deploys chart %s", ErrFeatureOfOtherChart, c.Because, c.Feature, featureChart(cat, c.Feature), r.ID, r.Chart)
		}
	}
	kept := maps.Clone(loaded)
	if kept == nil {
		kept = map[string]bool{}
	}
	// A profile opened without its values file still knows which toggles the file set.
	for fid, f := range p.Features {
		if _, ok := kept[fid]; !ok && f.Source == SourceLoaded {
			kept[fid] = f.Enabled
		}
	}
	t := Toggle{Resolution: res, Consent: res.Consent(kept)}
	if len(t.Consent) > 0 && !confirm {
		t.Pending = true
		return p, t, nil
	}
	out := p
	out.Features = maps.Clone(p.Features)
	if out.Features == nil {
		out.Features = map[string]FeatureState{}
	}
	out.Features[id] = FeatureState{Enabled: on, Source: SourceUser}
	for _, c := range res.Changes {
		out.Features[c.Feature] = FeatureState{Enabled: c.On, Source: SourceDependency}
	}
	return out, t, nil
}

// FeatureChoices lists every feature of the role's chart in catalogue order; an unrecorded feature
// reports its preset value from the preset, an excluded one is off and not offered.
func (p Profile) FeatureChoices(bundles []model.Bundle) ([]FeatureChoice, error) {
	cat, r, err := p.roleCatalogue(bundles)
	if err != nil {
		return nil, err
	}
	excluded := p.excludedFeatures(bundles)
	states := onStates(cat, r, p.Features, excluded)
	g := resolve.NewGraph(cat.Features)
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
			RequiredBy: g.RequiredBy(states, f.ID),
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

// onStates is effectiveState's on/off value for every feature of cat, the input of the resolver.
func onStates(cat model.Bundle, r *model.Role, recorded map[string]FeatureState, excluded map[string]string) map[string]bool {
	out := make(map[string]bool, len(cat.Features))
	for _, f := range cat.Features {
		out[f.ID] = effectiveState(r, f.ID, recorded, excluded).Enabled
	}
	return out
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
