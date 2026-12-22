package overrides

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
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
	// Overwritten are the rendered units of an unverified recorded run whose layer bytes this write replaces: an
	// editor edit generate overwrites until US-9.4, reported as overwrite-edited (ADR 0051 § 9).
	Overwritten []roundtrip.Path
	// merged is what was merged, wrapped under the root; Replace re-composes from it.
	merged map[string]any
	// elems are the in-place patches of loaded list elements, applied after merged.
	elems []elemPatch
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
// value, so it is not a rendered unit; tree.Nested() writes the same bytes. A pinned leaf in a list the render writes
// is merged with its kept value. An in-place leaf patches its loaded list element; its unit lies in a sequence item. A
// Retiring layer first retires owned leaves.
func Compose(l Layer, tree render.Tree) (Composed, error) {
	written, patches := splitInPlace(tree)
	merged, err := wrap(l.root, unpinned(written).Nested())
	if err != nil {
		return Composed{}, err
	}
	d, err := roundtrip.Parse(l.src)
	if err != nil {
		return Composed{}, err
	}
	elems := inPlace(l.root, patches)
	w, err := walkUnits(d, merged, elems)
	if err != nil {
		return Composed{}, err
	}
	before := priorSpans(d, w.units)
	ret, err := l.retire(d, w.units, tree)
	if err != nil {
		return Composed{}, err
	}
	if len(ret.retired) > 0 {
		// A dropped mapping the render writes into again is created by the merge now.
		if w, err = walkUnits(d, merged, elems); err != nil {
			return Composed{}, err
		}
	}
	if err := roundtrip.Merge(d, merged); err != nil {
		return Composed{}, err
	}
	if err := applyPatches(d, elems); err != nil {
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
		KeptRuns: ret.runs, Overwritten: l.overwritten(cd, w.units, before), merged: merged, elems: elems, doc: cd,
		root: l.root}, nil
}

// priorSpans are the pair bytes in d of each unit the layer had, keyed by path.
func priorSpans(d *roundtrip.Document, units []RenderedUnit) map[string][]byte {
	out := map[string][]byte{}
	for _, u := range units {
		if !u.Prior {
			continue
		}
		if b, ok := roundtrip.PairSpan(d, u.Path); ok {
			out[u.Path.String()] = b
		}
	}
	return out
}

// overwritten lists the units of an unverified recorded run whose bytes in out differ from before. Only a record
// proves the tool wrote a value, so a unit outside every recorded run is overwritten without a report.
func (l Layer) overwritten(out *roundtrip.Document, units []RenderedUnit, before map[string][]byte) []roundtrip.Path {
	if l.original == nil {
		return nil
	}
	var edited []render.RecordedRun
	for _, r := range render.RecordedRuns(&load.Result{Doc: l.original}, l.runs) {
		if !r.Verified {
			edited = append(edited, r)
		}
	}
	var res []roundtrip.Path
	for _, u := range units {
		was, ok := before[u.Path.String()]
		if !ok || !slices.ContainsFunc(edited, func(r render.RecordedRun) bool { return r.InRun(u.Path) }) {
			continue
		}
		if now, _ := roundtrip.PairSpan(out, u.Path); !bytes.Equal(was, now) {
			res = append(res, u.Path)
		}
	}
	return res
}

// walkUnits lists the units of the merge and then of the element patches, in the order Compose writes them.
func walkUnits(d *roundtrip.Document, merged map[string]any, elems []elemPatch) (unitWalk, error) {
	w := unitWalk{doc: d}
	if err := w.walk(nil, merged, false); err != nil {
		return w, err
	}
	for _, e := range elems {
		if err := w.walk(e.at, e.over, false); err != nil {
			return w, err
		}
	}
	return w, nil
}

// splitInPlace separates the unpinned in-place leaves of tree from the leaves the merge writes; a pinned in-place leaf
// keeps its loaded value, so it is in neither. An in-place leaf in a list another unpinned leaf writes is merged with it.
func splitInPlace(tree render.Tree) (written render.Tree, patches []render.Leaf) {
	lists := map[string]bool{}
	for _, l := range tree.Leaves {
		if !l.Provenance.InPlace && !l.Provenance.Pinned {
			for _, q := range listPaths(l.Path) {
				lists[q] = true
			}
		}
	}
	for _, l := range tree.Leaves {
		switch {
		case !l.Provenance.InPlace || slices.ContainsFunc(listPaths(l.Path), func(q string) bool { return lists[q] }):
			written.Leaves = append(written.Leaves, l)
		case !l.Provenance.Pinned:
			patches = append(patches, l)
		}
	}
	return written, patches
}

// elemPatch is the in-place leaves of one loaded list element, nested below the element's file path.
type elemPatch struct {
	at   roundtrip.Path
	over map[string]any
}

// inPlace groups the in-place leaves by their loaded list element below root, one patch per element, so a mapping the
// first leaf creates holds its siblings too.
func inPlace(root roundtrip.Path, leaves []render.Leaf) []elemPatch {
	rel := map[string]*render.Tree{}
	var elems []roundtrip.Path
	for _, l := range leaves {
		k := len(l.Path) - 1
		for k >= 0 {
			if _, ok := l.Path[k].Index(); ok {
				break
			}
			k--
		}
		elem := slices.Concat(root, l.Path[:k+1])
		t, ok := rel[elem.String()]
		if !ok {
			t = &render.Tree{}
			rel[elem.String()] = t
			elems = append(elems, elem)
		}
		t.Leaves = append(t.Leaves, render.Leaf{Path: l.Path[k+1:], Value: l.Value})
	}
	out := make([]elemPatch, 0, len(elems))
	for _, e := range elems {
		out = append(out, elemPatch{at: e, over: rel[e.String()].Nested()})
	}
	return out
}

// applyPatches merges each element patch into d, patching the element in place.
func applyPatches(d *roundtrip.Document, ps []elemPatch) error {
	for _, p := range ps {
		if err := roundtrip.MergeAt(d, p.at, p.over); err != nil {
			return fmt.Errorf("overrides: in-place leaves at %s: %w", p.at, err)
		}
	}
	return nil
}

// unpinned is tree without its pinned leaves, except kept ones in a list an unpinned leaf also writes: the merge sets
// a list whole, so dropping them would drop the loaded values they keep.
func unpinned(tree render.Tree) render.Tree {
	written := map[string]bool{}
	for _, l := range tree.Leaves {
		if !l.Provenance.Pinned {
			for _, q := range listPaths(l.Path) {
				written[q] = true
			}
		}
	}
	return render.Tree{Leaves: slices.DeleteFunc(slices.Clone(tree.Leaves), func(l render.Leaf) bool {
		return l.Provenance.Pinned && !(l.Provenance.Kept && slices.ContainsFunc(listPaths(l.Path), func(q string) bool { return written[q] }))
	})}
}

// listPaths are the paths of the lists p lies in.
func listPaths(p roundtrip.Path) []string {
	var out []string
	for k := range p {
		if _, ok := p[k].Index(); ok {
			out = append(out, p[:k].String())
		}
	}
	return out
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
