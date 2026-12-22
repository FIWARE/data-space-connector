package overrides

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// errIndexRoot refuses a root that runs through a list element: the render cannot be wrapped under it.
var errIndexRoot = errors.New("overrides: the values root runs through a list element")

// Composed is the generated file: the render merged over the layer, the overrides winning (ADR 0047 §3).
type Composed struct {
	Bytes []byte
	// Rendered are the units the render wrote, in merge order.
	Rendered []RenderedUnit
	// Created are the mappings the merge created, parents before children.
	Created []roundtrip.Path
	// Retired are the owned leaves deleted because the render no longer writes them (ADR 0051 § 2); Kept are those a
	// run without a matching record keeps, reported as retire-kept, and KeptRuns their runs in file order.
	Retired, Kept []roundtrip.Path
	KeptRuns      []KeptRun
	// merged is what was merged, wrapped under the root; Replace re-composes from it.
	merged map[string]any
	// doc is Bytes parsed and root the layer's values root, so a values path finds its line (PathLine).
	doc  *roundtrip.Document
	root roundtrip.Path
}

// PathLine is the key line in Bytes of the values path (relative to the root); 0 when the file lacks it or the path
// does not parse.
func (c Composed) PathLine(path string) int {
	p, err := roundtrip.ParsePath(path)
	if err != nil || c.doc == nil {
		return 0
	}
	return c.doc.KeyLine(append(slices.Clip(c.root), p...))
}

// Mapping reports whether the values path (relative to the root) holds a mapping in Bytes; false when it is absent.
func (c Composed) Mapping(path string) bool {
	p, err := roundtrip.ParsePath(path)
	if err != nil || c.doc == nil {
		return false
	}
	n, err := c.doc.Lookup(append(slices.Clip(c.root), p...))
	if err != nil {
		return false
	}
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	return n.Kind == yaml.MappingNode
}

// RenderedUnit is one value the render wrote: a scalar, a whole list, or a whole mapping written over an alias, a
// `<<`-inherited value or a non-mapping. Path is a file path, Line its key line in Composed.Bytes.
type RenderedUnit struct {
	Path roundtrip.Path
	Line int
	// Prior is set when the layer had the unit; its bytes there are what an unchanged unit gets back.
	Prior bool
	// Inherited is set for a mapping merged over an alias or a `<<`-inherited value; editing inside it is refused.
	Inherited bool
	// reason is the refusal of an edit inside an Inherited unit.
	reason Reason
}

// Compose merges the unpinned leaves of tree, under the layer's root, over the layer. A pinned leaf is the layer's own
// value, so it is not a rendered unit; tree.Nested() writes the same bytes. A Retiring layer first retires owned leaves.
func Compose(l Layer, tree render.Tree) (Composed, error) {
	merged, err := wrap(l.root, unpinned(tree).Nested())
	if err != nil {
		return Composed{}, err
	}
	d, err := roundtrip.Parse(l.src)
	if err != nil {
		return Composed{}, err
	}
	w := unitWalk{doc: d}
	if err := w.walk(nil, merged, false); err != nil {
		return Composed{}, err
	}
	ret, err := l.retire(d, w.units, tree)
	if err != nil {
		return Composed{}, err
	}
	if len(ret.retired) > 0 {
		// A dropped mapping the render writes into again is created by the merge now.
		w = unitWalk{doc: d}
		if err := w.walk(nil, merged, false); err != nil {
			return Composed{}, err
		}
	}
	if err := roundtrip.Merge(d, merged); err != nil {
		return Composed{}, err
	}
	out, err := d.Write()
	if err != nil {
		return Composed{}, err
	}
	cd, err := roundtrip.Parse(out)
	if err != nil {
		return Composed{}, err
	}
	for i := range w.units {
		w.units[i].Line = cd.KeyLine(w.units[i].Path)
	}
	return Composed{Bytes: out, Rendered: w.units, Created: w.created, Retired: ret.retired, Kept: ret.kept,
		KeptRuns: ret.runs, merged: merged, doc: cd, root: l.root}, nil
}

// unpinned is tree without its pinned leaves.
func unpinned(tree render.Tree) render.Tree {
	return render.Tree{Leaves: slices.DeleteFunc(slices.Clone(tree.Leaves), func(l render.Leaf) bool {
		return l.Provenance.Pinned
	})}
}

// wrap nests m under root; an empty m stays empty, so it creates no root mapping.
func wrap(root roundtrip.Path, m map[string]any) (map[string]any, error) {
	if len(m) == 0 {
		return map[string]any{}, nil
	}
	for i := len(root) - 1; i >= 0; i-- {
		k, ok := root[i].Key()
		if !ok {
			return nil, fmt.Errorf("%w: %s", errIndexRoot, root)
		}
		m = map[string]any{k: m}
	}
	return m, nil
}

// unitWalk lists the units roundtrip.Merge writes, deciding each one as Merge does, before it runs.
type unitWalk struct {
	doc     *roundtrip.Document
	units   []RenderedUnit
	created []roundtrip.Path
}

// walk visits over below p in Merge's sorted key order; created is set below a mapping Merge creates.
func (w *unitWalk) walk(p roundtrip.Path, over map[string]any, created bool) error {
	for _, k := range slices.Sorted(maps.Keys(over)) {
		q := append(p[:len(p):len(p)], roundtrip.Key(k))
		sub, isMap := over[k].(map[string]any)
		if created {
			if isMap {
				w.created = append(w.created, q)
				if err := w.walk(q, sub, true); err != nil {
					return err
				}
				continue
			}
			w.unit(q, false, "")
			continue
		}
		n, err := w.doc.Lookup(q)
		if err != nil && !errors.Is(err, roundtrip.ErrNotFound) {
			return err
		}
		switch {
		case !isMap:
			w.unit(q, err == nil, "")
		case err != nil && inherits(w.doc, p, k):
			w.unit(q, false, ReasonMergeKey)
		case err != nil:
			w.created = append(w.created, q)
			if err := w.walk(q, sub, true); err != nil {
				return err
			}
		case n.Kind == yaml.MappingNode:
			if err := w.walk(q, sub, false); err != nil {
				return err
			}
		case n.Kind == yaml.AliasNode && n.Alias != nil && n.Alias.Kind == yaml.MappingNode:
			w.unit(q, true, ReasonAliasPath)
		default:
			w.unit(q, true, "")
		}
	}
	return nil
}

// unit records a unit at p; a reason marks it Inherited.
func (w *unitWalk) unit(p roundtrip.Path, prior bool, reason Reason) {
	w.units = append(w.units, RenderedUnit{Path: p, Prior: prior, Inherited: reason != "", reason: reason})
}

// inherits reports whether the mapping at p inherits a mapping for k through a merge key, which Merge then writes
// whole, deep-merged with the override.
func inherits(d *roundtrip.Document, p roundtrip.Path, k string) bool {
	n, err := d.Lookup(p)
	if err != nil || n.Kind != yaml.MappingNode {
		return false
	}
	if !slices.ContainsFunc(n.Content, func(c *yaml.Node) bool { return c.Kind == yaml.ScalarNode && c.Value == mergeKey }) {
		return false
	}
	var cur map[string]any
	if err := n.Decode(&cur); err != nil {
		return false
	}
	_, ok := cur[k].(map[string]any)
	return ok
}
