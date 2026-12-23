package profile

import (
	"cmp"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// Prepare returns p shaped as every written profile is (ADR 0052 § 5), so Save, the repoint and the bundle write the
// same bytes: the shipped model and catalogue, empty secrets, Normalize. Source stays the caller's; it does not validate.
func Prepare(bundles []model.Bundle, p Profile) Profile {
	p.Model = preparedModel(bundles, p.Target, p.Model)
	p.Catalogue = preparedCatalogue(bundles, p.Model, p.Role, p.Catalogue)
	p.Secrets = map[string]SecretRef{}
	return Normalize(p)
}

// Normalize gives p the shape Marshal writes (format, sorted open, non-nil answers and secrets), so a response shows
// the profile as stored.
func Normalize(p Profile) Profile {
	p.Format = FormatVersion
	p.Open = slices.SortedFunc(slices.Values(p.Open), func(a, b OpenQuestion) int { return cmp.Compare(a.Field, b.Field) })
	if p.Answers == nil {
		p.Answers = map[string]any{}
	}
	if p.Secrets == nil {
		p.Secrets = map[string]SecretRef{}
	}
	return p
}

// preparedModel picks the bundle a written profile records (ADR 0025 § 5): the target's chart version, else the held
// model of the same chart, else the latest bundle of the chart, at the shipped revision. Without a shipped bundle it
// returns a reference Validate refuses.
func preparedModel(bundles []model.Bundle, t Target, held ModelRef) ModelRef {
	if t.ChartVersion != "" {
		if b := findBundle(bundles, t.Chart, t.ChartVersion); b != nil {
			return refOf(*b)
		}
		return ModelRef{Chart: t.Chart, Version: t.ChartVersion}
	}
	if held.Chart == t.Chart {
		if b := findBundle(bundles, held.Chart, held.Version); b != nil {
			return refOf(*b)
		}
	}
	if i := slices.IndexFunc(bundles, func(b model.Bundle) bool { return b.Chart == t.Chart && b.Latest }); i >= 0 {
		return refOf(bundles[i])
	}
	return ModelRef{Chart: t.Chart}
}

// preparedCatalogue picks the role catalogue a written profile records: nil without a role or when CatalogueBundle is
// the model's own bundle, else that bundle at the shipped revision.
func preparedCatalogue(bundles []model.Bundle, m ModelRef, role string, held *ModelRef) *ModelRef {
	if role == "" {
		return nil
	}
	c, err := CatalogueBundle(bundles, m, held)
	if err != nil || c.Chart == m.Chart && c.Version == m.Version {
		return nil
	}
	ref := refOf(c)
	return &ref
}

// refOf names b at its shipped revision.
func refOf(b model.Bundle) ModelRef {
	return ModelRef{Chart: b.Chart, Version: b.Version, Revision: b.Revision}
}
