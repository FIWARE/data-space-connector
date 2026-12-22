package render

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Tree is a rendered values tree: one scalar per leaf, sorted by path.
type Tree struct {
	Leaves []Leaf `json:"leaves"`
	// Withheld are the mechanisms left out for an edited list, a collision with a foreign element or a conflict (ADR 0035).
	Withheld []Withheld `json:"withheld,omitempty"`
	// Truncated maps each owned list a chosen mode shortened (ADR 0040) to its rendered length; a writer and every
	// reader of the final values drop the loaded elements at or past it, which would otherwise survive the overlay.
	Truncated map[string]int `json:"truncated,omitempty"`
	// Replaced are the lists the render writes whole, sorted: their leaves are the final list, kept loaded elements
	// included at their new indices, so a writer and every reader of the final values read no loaded node below them.
	Replaced []string `json:"replaced,omitempty"`
	// Services is what the render did with each row of the services table; empty without a role.
	Services []ServiceResult `json:"services,omitempty"`
	// Retired are the tool-written table elements of the loaded file the render drops (ADR 0046, Decision 3).
	Retired []Retired `json:"retired,omitempty"`
}

// Leaf is one chart key the render writes. Path is chart-relative.
type Leaf struct {
	Path       roundtrip.Path
	Value      any
	Provenance Provenance
}

// Provenance says which foundation target wrote a leaf and whether a hand edit pinned it.
type Provenance struct {
	Foundation string `json:"foundation"`
	// Answers are the answer ids the target references; empty for const.
	Answers []string `json:"answers"`
	Fn      string   `json:"fn"`
	// Target is the index of the target in its foundation's targets list.
	Target int  `json:"target"`
	Pinned bool `json:"pinned"`
	// Kept is set on a pinned leaf whose loaded node is a scalar, which Value then holds.
	Kept bool `json:"kept"`
	// Rendered is what the render would have written; set only on a pinned leaf.
	Rendered any `json:"rendered,omitempty"`
	// Element is the key of the list element the leaf lies in, for a list written by keyed elements.
	Element string `json:"element,omitempty"`
	// Origin is OriginBase or OriginLoaded on a leaf of an element the render keeps but does not own; Foundation
	// is then the first foundation in bundle order whose element makes the list be written.
	Origin string `json:"origin,omitempty"`
	// InPlace is set on an each leaf written into a loaded element of a list the render does not otherwise write: a
	// writer patches the element and never sets the list.
	InPlace bool `json:"inPlace,omitempty"`
	// Row is the id of the services-table row whose element holds the leaf (ADR 0046).
	Row string `json:"row,omitempty"`
	// Reason says why a pinned leaf the table no longer writes stays; set only on such a leaf.
	Reason string `json:"reason,omitempty"`
	// table ties a leaf of a services-table list to its element for Diff; nil elsewhere.
	table *tableLeaf
}

// MarshalJSON writes the path in roundtrip.ParsePath syntax.
func (l Leaf) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Path       string     `json:"path"`
		Value      any        `json:"value"`
		Provenance Provenance `json:"provenance"`
	}{l.Path.String(), l.Value, l.Provenance})
}

// Nested builds the map/slice form of t. A pinned leaf without a kept value is left out, so the
// overrides layer keeps its subtree; a list index nothing writes is nil.
func (t Tree) Nested() map[string]any {
	root := map[string]any{}
	for _, l := range t.Leaves {
		if l.Provenance.Pinned && !l.Provenance.Kept {
			continue
		}
		root = insert(root, l.Path, l.Value).(map[string]any)
	}
	return root
}

// Owner is the one answer that alone wrote every leaf at or below path. ok is false when no leaf lies there, or when
// one is pinned, kept from a base or loaded element, a const or written from several answers, or two answers differ.
func (t Tree) Owner(path roundtrip.Path) (answer string, ok bool) {
	for _, l := range t.Leaves {
		if len(l.Path) < len(path) || comparePaths(l.Path[:len(path)], path) != 0 {
			continue
		}
		pv := l.Provenance
		if pv.Pinned || pv.Origin != "" || len(pv.Answers) != 1 || (ok && pv.Answers[0] != answer) {
			return "", false
		}
		answer, ok = pv.Answers[0], true
	}
	return answer, ok
}

// insert sets p below node to v, creating the maps and slices on the way.
func insert(node any, p roundtrip.Path, v any) any {
	if len(p) == 0 {
		return v
	}
	if i, ok := p[0].Index(); ok {
		s, _ := node.([]any)
		for len(s) <= i {
			s = append(s, nil)
		}
		s[i] = insert(s[i], p[1:], v)
		return s
	}
	k, _ := p[0].Key()
	m, _ := node.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	m[k] = insert(m[k], p[1:], v)
	return m
}

// comparePaths orders segment-wise: indices numerically, keys bytewise, an index before a key.
func comparePaths(a, b roundtrip.Path) int {
	for i := range min(len(a), len(b)) {
		ai, aIdx := a[i].Index()
		bi, bIdx := b[i].Index()
		switch {
		case aIdx && bIdx:
			if c := cmp.Compare(ai, bi); c != 0 {
				return c
			}
		case aIdx != bIdx:
			if aIdx {
				return -1
			}
			return 1
		default:
			ak, _ := a[i].Key()
			bk, _ := b[i].Key()
			if c := cmp.Compare(ak, bk); c != 0 {
				return c
			}
		}
	}
	return cmp.Compare(len(a), len(b))
}

func sortLeaves(ls []Leaf) {
	slices.SortFunc(ls, func(a, b Leaf) int { return comparePaths(a.Path, b.Path) })
}
