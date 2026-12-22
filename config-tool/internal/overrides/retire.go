package overrides

import (
	"errors"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// KeepReason says why a run keeps the owned leaves the render no longer writes.
type KeepReason string

const (
	// KeepAnchored: a leaf lies below an anchor the file defines, or holds one. Deleting it would change what each alias
	// of an anchor above expands to, or break the aliases of one it holds.
	KeepAnchored KeepReason = "anchored"
	// KeepComment: deleting a leaf would take a comment line dsc-config did not write with it.
	KeepComment KeepReason = "comment"
	// KeepForeign: a leaf is a list holding an element dsc-config did not write, only carried along (ADR 0046).
	KeepForeign KeepReason = "foreign-elements"
	// KeepNoRecord: the profile holds no record of the run, so nothing proves dsc-config wrote it as it stands.
	KeepNoRecord KeepReason = "no-record"
	// KeepChanged: the run differs from what the last generate wrote.
	KeepChanged KeepReason = "changed"
)

// KeptRun is a marker run of the layer's file that holds Kept leaves, Leaves in file order. Record is its old
// source.generated entry, nil without one; the writer keeps the marker and carries the record forward unchanged
// (ADR 0051 § 2).
type KeptRun struct {
	Marker roundtrip.OwnedMarker
	Record *profile.GeneratedRun
	Reason KeepReason
	Leaves []roundtrip.Path
}

// retirement is what Compose deletes and keeps; all paths are file paths.
type retirement struct {
	retired, kept []roundtrip.Path
	runs          []KeptRun
}

// retire deletes from d every leaf of an old marker run the render no longer writes, when ADR 0051 § 2 allows it, and
// returns what it deleted and kept. units are the rendered units over d, pinned the tree's pinned leaves. Runs are read
// from the file as loaded, so a session edit of a run keeps it unverified only through the hand-path rule.
func (l Layer) retire(d *roundtrip.Document, units []RenderedUnit, tree render.Tree) (retirement, error) {
	var out retirement
	if l.original == nil || len(l.writable) == 0 {
		return out, nil
	}
	recorded := render.RecordedRuns(&load.Result{Doc: l.original}, l.runs)
	pinned := l.pinnedPaths(tree)
	for _, m := range l.original.OwnedMarkers() {
		var cands []roundtrip.Path
		anchored, commented, foreign := false, false, false
		for _, s := range m.Scope {
			n, err := d.Lookup(s)
			if err != nil {
				continue
			}
			leaves(n, s, anchoredAbove(d, s), func(p roundtrip.Path, a bool) {
				if l.retirable(p, units, pinned) {
					cands = append(cands, p)
					anchored = anchored || a
					c, err := d.DeletesComments(p)
					commented = commented || c || err != nil
					foreign = foreign || !l.ownsList(d, p)
				}
			})
		}
		if len(cands) == 0 {
			continue
		}
		i := slices.IndexFunc(recorded, func(r render.RecordedRun) bool { return slices.Equal(r.Marker.Path, m.Path) })
		run := KeptRun{Marker: m, Leaves: cands}
		switch {
		case anchored:
			run.Reason = KeepAnchored
		case commented:
			run.Reason = KeepComment
		case foreign:
			run.Reason = KeepForeign
		case i < 0:
			run.Reason = KeepNoRecord
		case !recorded[i].Verified:
			run.Reason = KeepChanged
		default:
			out.retired = append(out.retired, cands...)
			continue
		}
		if i >= 0 {
			rec := recorded[i].Record
			run.Record = &rec
		}
		out.kept = append(out.kept, cands...)
		out.runs = append(out.runs, run)
	}
	if l.eachPaths != nil {
		l.retireInPlace(d, units, pinned, recorded, &out)
	}
	for _, p := range out.retired {
		if err := l.deleteOwned(d, p); err != nil {
			return retirement{}, err
		}
	}
	return out, nil
}

// retireInPlace decides each in-place leaf of d the render no longer writes. No marker can sit in a list element, so
// each such leaf is a run of its own whose record is the leaf's path (render.InPlaceRun); a leaf without a record is
// never a candidate. Otherwise the rule is the marker runs' one. A leaf at or below one a marker run in out already retired or kept is that run's to decide.
func (l Layer) retireInPlace(d *roundtrip.Document, units []RenderedUnit, pinned []roundtrip.Path, recorded []render.RecordedRun,
	out *retirement) {
	judged := slices.Concat(out.retired, out.kept)
	for _, p := range l.eachPaths(d, l.root) {
		if !l.retirable(p, units, pinned) ||
			slices.ContainsFunc(judged, func(q roundtrip.Path) bool { return hasPrefix(p, q) }) {
			continue
		}
		// No marker sits on an in-place leaf, so its record is the only proof the tool wrote it: without one the leaf
		// is the user's, like a recognized leaf, and is neither retired nor reported.
		i := slices.IndexFunc(recorded, func(r render.RecordedRun) bool { return slices.Equal(r.Marker.Path, p) })
		if i < 0 {
			continue
		}
		rec := recorded[i].Record
		run := KeptRun{Marker: render.InPlaceRun(p), Leaves: []roundtrip.Path{p}, Record: &rec}
		n, _ := d.Lookup(p)
		commented, err := d.DeletesComments(p)
		switch {
		case anchoredAbove(d, p) || (n != nil && n.Anchor != ""):
			run.Reason = KeepAnchored
		case commented || err != nil:
			run.Reason = KeepComment
		case !recorded[i].Verified:
			run.Reason = KeepChanged
		default:
			out.retired = append(out.retired, p)
			continue
		}
		out.kept = append(out.kept, p)
		out.runs = append(out.runs, run)
	}
}

// retirable reports whether the leaf at the file path p may be retired, its run aside: writable, not rendered, not set
// by hand and not pinned.
func (l Layer) retirable(p roundtrip.Path, units []RenderedUnit, pinned []roundtrip.Path) bool {
	if !hasPrefix(p, l.root) || !model.Writable(l.writable, p[len(l.root):]) {
		return false
	}
	if slices.ContainsFunc(units, func(u RenderedUnit) bool { return pathsOverlap(u.Path, p) }) ||
		slices.ContainsFunc(pinned, func(q roundtrip.Path) bool { return pathsOverlap(q, p) }) {
		return false
	}
	key := p.String()
	return !slices.ContainsFunc(l.hand, func(h string) bool { return overlaps(h, key) })
}

// pinnedPaths are the file paths of tree's pinned leaves.
func (l Layer) pinnedPaths(tree render.Tree) []roundtrip.Path {
	var out []roundtrip.Path
	for _, lf := range tree.Leaves {
		if lf.Provenance.Pinned {
			out = append(out, append(slices.Clone(l.root), lf.Path...))
		}
	}
	return out
}

// deleteOwned deletes p from d, then each parent below the root the deletion left empty: the tool created it, as it
// held only retired keys. A parent that defines an anchor or carries a comment dsc-config did not write is the user's
// too, so it stays as `{}`.
func (l Layer) deleteOwned(d *roundtrip.Document, p roundtrip.Path) error {
	if err := d.Delete(p); err != nil && !errors.Is(err, roundtrip.ErrNotFound) {
		return err
	}
	for q := p[:len(p)-1]; len(q) > len(l.root); q = q[:len(q)-1] {
		n, err := d.Lookup(q)
		if err != nil || n.Kind != yaml.MappingNode || len(n.Content) > 0 || n.Anchor != "" {
			return nil
		}
		if c, err := d.DeletesComments(q); err != nil || c {
			return nil
		}
		if err := d.Delete(q); errors.Is(err, roundtrip.ErrAnchorInUse) {
			return nil
		} else if err != nil {
			return err
		}
	}
	return nil
}

// ownsList reports whether the leaf at the file path p is no list, or a list of elements the tool writes only.
func (l Layer) ownsList(d *roundtrip.Document, p roundtrip.Path) bool {
	n, err := d.Lookup(p)
	if err != nil || n.Kind != yaml.SequenceNode || l.toolList == nil {
		return true
	}
	var elems []any
	if err := n.Decode(&elems); err != nil {
		return false
	}
	return l.toolList(p[len(l.root):], elems)
}

// anchoredAbove reports whether a mapping strictly above the file path p defines an anchor, so deleting below it
// changes every alias of it too.
func anchoredAbove(d *roundtrip.Document, p roundtrip.Path) bool {
	for i := range len(p) {
		if n, err := d.Lookup(p[:i]); err == nil && n.Anchor != "" {
			return true
		}
	}
	return false
}

// leaves calls fn for each leaf at or below n at p reached through mapping keys: a scalar, a sequence, an alias or an
// empty mapping. anchored is set below a node that defines an anchor, which deleting would break.
func leaves(n *yaml.Node, p roundtrip.Path, anchored bool, fn func(roundtrip.Path, bool)) {
	anchored = anchored || n.Anchor != ""
	if n.Kind != yaml.MappingNode || len(n.Content) == 0 {
		fn(p, anchored)
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if k.Kind != yaml.ScalarNode || k.Value == mergeKey {
			continue
		}
		leaves(n.Content[i+1], append(p[:len(p):len(p)], roundtrip.Key(k.Value)), anchored, fn)
	}
}

// pathsOverlap reports whether a and b are equal or one lies below the other.
func pathsOverlap(a, b roundtrip.Path) bool {
	return hasPrefix(a, b) || hasPrefix(b, a)
}
