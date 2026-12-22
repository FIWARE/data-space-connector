package render

import (
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// RecordedRun is a marker run of a loaded file that the profile's source.generated records (ADR 0051 § 2, § 8).
type RecordedRun struct {
	Marker roundtrip.OwnedMarker
	Record profile.GeneratedRun
	// Verified is set when the run's scope still hashes to Record: the tool's bytes, unedited.
	Verified bool
}

// RunHash is the canonical-JSON SHA-256 of m's scope in d, every scope key with its value, as ElementHash hashes an
// element: the hash a profile.GeneratedRun records. A scope key d lacks counts as absent.
func RunHash(d *roundtrip.Document, m roundtrip.OwnedMarker) string {
	scope := map[string]any{}
	for _, p := range m.Scope {
		k, ok := p[len(p)-1].Key()
		if !ok {
			continue
		}
		n, err := d.Lookup(p)
		if err != nil {
			continue
		}
		var v any
		if err := n.Decode(&v); err != nil {
			continue
		}
		scope[k] = v
	}
	return ElementHash(scope)
}

// RecordedRuns returns the runs of res that runs records, in document order: marker runs, then in-place leaves, each a
// run of its own leaf (InPlaceRun). It is the only place that compares run hashes; nil without res or records. runs
// must come from the profile whose source res is (ADR 0051 § 1).
func RecordedRuns(res *load.Result, runs []profile.GeneratedRun) []RecordedRun {
	if res == nil || res.Doc == nil || len(runs) == 0 {
		return nil
	}
	byPath := make(map[string]profile.GeneratedRun, len(runs))
	for _, r := range runs {
		byPath[r.Path] = r
	}
	var out []RecordedRun
	for _, m := range res.Doc.OwnedMarkers() {
		r, ok := byPath[m.Path.String()]
		if !ok {
			continue
		}
		out = append(out, RecordedRun{Marker: m, Record: r, Verified: RunHash(res.Doc, m) == r.SHA256})
	}
	var inPlace []RecordedRun
	for _, r := range runs {
		p, err := roundtrip.ParsePath(r.Path)
		if err != nil || !InPlacePath(p) {
			continue
		}
		if _, err := res.Doc.Lookup(p); err != nil {
			continue
		}
		m := InPlaceRun(p)
		inPlace = append(inPlace, RecordedRun{Marker: m, Record: r, Verified: RunHash(res.Doc, m) == r.SHA256})
	}
	slices.SortStableFunc(inPlace, func(a, b RecordedRun) int { return res.Doc.KeyLine(a.Marker.Path) - res.Doc.KeyLine(b.Marker.Path) })
	return append(out, inPlace...)
}

// InPlacePath reports whether the file path p runs through a list element and ends in a key: an in-place leaf, which
// no marker can sit on, so generate records it as a run of its own (ADR 0051 § 2).
func InPlacePath(p roundtrip.Path) bool {
	if len(p) == 0 {
		return false
	}
	if _, ok := p[len(p)-1].Key(); !ok {
		return false
	}
	return slices.ContainsFunc(p, func(s roundtrip.Segment) bool { _, ok := s.Index(); return ok })
}

// InPlaceRun is the markerless run of the in-place leaf at p: its scope is the leaf alone.
func InPlaceRun(p roundtrip.Path) roundtrip.OwnedMarker {
	return roundtrip.OwnedMarker{Path: p, Scope: []roundtrip.Path{p}}
}

// InRun reports whether the file path p lies at or below a scope key of run.
func (r RecordedRun) InRun(p roundtrip.Path) bool {
	return inScope(r.Marker, p)
}

// inScope reports whether the file path p lies at or below a scope key of m.
func inScope(m roundtrip.OwnedMarker, p roundtrip.Path) bool {
	for _, s := range m.Scope {
		if below(p, s) {
			return true
		}
	}
	return false
}

// below reports whether p equals or lies below q.
func below(p, q roundtrip.Path) bool {
	if len(p) < len(q) {
		return false
	}
	for i := range q {
		if p[i] != q[i] {
			return false
		}
	}
	return true
}

// ToolList reports whether every element of elems, the list loaded at the chart path p, is one dsc-config writes: the
// base element of its key, an element at an element target's key, or a table element written holds (ADR 0046). A
// path that is no lists row is a leaf its target writes whole, so true. Retirement keeps a list holding any other.
func ToolList(b model.Bundle, written []profile.WrittenElement, p roundtrip.Path, elems []any) bool {
	l, ok := b.List(p)
	if !ok {
		return true
	}
	table := ""
	if c, ok := b.Services(); ok {
		for _, tl := range tableLists(c) {
			if slices.Equal(tl.path, p) {
				table = tl.name
			}
		}
	}
	keys := map[string]bool{}
	for _, f := range b.CompiledFoundations() {
		for _, t := range f.Targets {
			if t.Element != nil && slices.Equal(t.Path, p) {
				keys[t.Element.Key] = true
			}
		}
	}
	src := profile.Source{Written: written}
	return !slices.ContainsFunc(elems, func(e any) bool {
		if l.IsBase(e) {
			return false
		}
		k, ok := l.KeyOf(e)
		switch {
		case !ok:
			return true
		case table != "":
			return !src.Holds(table, k, ElementHash(e))
		default:
			return !keys[k]
		}
	})
}

// EachPaths are the file paths of every each leaf d holds below root: for each each target of b, the leaf in each
// element of its list that holds the target's Within mapping, ready or not. Retirement reads them (ADR 0051 § 2).
func EachPaths(b model.Bundle, d *roundtrip.Document, root roundtrip.Path) []roundtrip.Path {
	var out []roundtrip.Path
	for _, f := range b.CompiledFoundations() {
		for _, t := range f.Targets {
			if t.Each == nil {
				continue
			}
			list := slices.Concat(root, t.Path)
			n, err := d.Lookup(list)
			if err != nil || n.Kind != yaml.SequenceNode {
				continue
			}
			for j := range n.Content {
				elem := slices.Concat(list, roundtrip.Path{roundtrip.Index(j)})
				p := slices.Concat(elem, t.Each)
				if load.EachBlocked(d, elem, t) || slices.ContainsFunc(out, func(q roundtrip.Path) bool { return slices.Equal(q, p) }) {
					continue
				}
				if _, err := d.Lookup(p); err == nil {
					out = append(out, p)
				}
			}
		}
	}
	return out
}
