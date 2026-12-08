package render

import (
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// FeaturePrefix starts the Provenance.Foundation of a leaf a feature writes; the feature id follows it.
	FeaturePrefix = "feature."
	// FnFeature is the Provenance.Fn of a leaf a feature writes.
	FnFeature = "feature"
)

// featureOwner is one feature's render at a shared path.
type featureOwner struct {
	id     string
	render model.Render
}

// featurePath is a render path of the target chart with every feature that writes it, in catalogue order.
type featurePath struct {
	path   roundtrip.Path
	owners []featureOwner
}

// featureLeaves renders the switches of opts.Catalogue's features of b's chart over p's feature states (ADR 0042,
// Decision 2). It renders nothing without a role or a catalogue, and nothing at a path of active, where a mode target
// writes instead. It errors when the catalogue does not declare p's role.
func featureLeaves(b model.Bundle, p profile.Profile, opts Options, active map[string]bool) ([]Leaf, error) {
	if p.Role == "" || opts.Catalogue.Chart == "" {
		return nil, nil
	}
	states, err := p.FeatureStates(opts.Catalogue, b)
	if err != nil {
		return nil, err
	}
	excluded := p.Exclusion(b).Features
	var leaves []Leaf
	for _, fp := range featurePaths(opts.Catalogue, b.Chart) {
		if active[fp.path.String()] || slices.ContainsFunc(fp.owners, func(o featureOwner) bool { _, out := excluded[o.id]; return out }) {
			continue
		}
		ids := make([]string, len(fp.owners))
		for i, o := range fp.owners {
			ids[i] = o.id
		}
		slices.Sort(ids)
		on := slices.IndexFunc(ids, func(id string) bool { return states[id].Enabled })
		var v any
		switch {
		case on >= 0:
			// The bundle check makes every owner agree on value and off.
			v = fp.owners[0].render.Value
		case !slices.ContainsFunc(fp.owners, func(o featureOwner) bool { return !o.render.RendersOff() }):
			on, v = 0, fp.owners[0].render.Off
		default:
			continue
		}
		leaves = append(leaves, Leaf{Path: slices.Clone(fp.path), Value: v, Provenance: Provenance{
			Foundation: FeaturePrefix + ids[on], Answers: ids, Fn: FnFeature,
		}})
	}
	return leaves, nil
}

// featurePaths groups the renders of cat's features of chart by path; features of another chart neither write nor
// clear a key of this one, and owners group by (chart, path) (ADR 0042, Decision 2, chart scope).
func featurePaths(cat model.Bundle, chart string) []featurePath {
	var out []featurePath
	at := map[string]int{}
	for _, f := range cat.Features {
		if f.Chart != chart {
			continue
		}
		for _, r := range f.Renders {
			// The bundle check has parsed every render path.
			p, _ := roundtrip.ParsePath(r.Path)
			i, ok := at[p.String()]
			if !ok {
				i = len(out)
				at[p.String()] = i
				out = append(out, featurePath{path: p})
			}
			out[i].owners = append(out[i].owners, featureOwner{id: f.ID, render: r})
		}
	}
	return out
}
