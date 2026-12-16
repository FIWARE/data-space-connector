package render

import (
	"maps"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// tagBool is the YAML short tag of a loaded bool scalar.
const tagBool = "!!bool"

// The plain scalars that Helm's YAML 1.1 reader (go-yaml v2) takes for bools and yaml.v3 decodes as strings, in
// the only casings v2 accepts; any other casing is a string for Helm too.
var (
	yaml11True  = []string{"y", "Y", "yes", "Yes", "YES", "on", "On", "ON"}
	yaml11False = []string{"n", "N", "no", "No", "NO", "off", "Off", "OFF"}
)

// Values are the values the chart receives: the rendered tree over the loaded file (ADR 0041). Read through them,
// never through the tree, because the tree lacks loaded keys no answered foundation writes.
type Values struct {
	tree   Tree
	leaves map[string]Leaf
	// res is the loaded file; nil when nothing is loaded.
	res *load.Result
}

// NewValues layers tree over res; res may be nil.
func NewValues(tree Tree, res *load.Result) Values {
	leaves := make(map[string]Leaf, len(tree.Leaves))
	for _, l := range tree.Leaves {
		leaves[l.Path.String()] = l
	}
	return Values{tree: tree, leaves: leaves, res: res}
}

// Leaves returns the rendered leaves, sorted, pinned ones included.
func (v Values) Leaves() []Leaf {
	return v.tree.Leaves
}

// Cut reports whether p lies in a loaded element past the end of a list the render shortened, or in any loaded
// element of a list the render writes whole.
func (v Values) Cut(p roundtrip.Path) bool {
	if v.inReplaced(p) {
		return true
	}
	for k := range p {
		if i, ok := p[k].Index(); ok {
			if n, ok := v.tree.Truncated[p[:k].String()]; ok && i >= n {
				return true
			}
		}
	}
	return false
}

// inReplaced reports whether p lies in an element of a list the render writes whole.
func (v Values) inReplaced(p roundtrip.Path) bool {
	for k := range p {
		if _, isIndex := p[k].Index(); isIndex {
			if _, ok := slices.BinarySearch(v.tree.Replaced, p[:k].String()); ok {
				return true
			}
		}
	}
	return false
}

// Rendered returns the value the tree writes at p. A pinned leaf defers to the loaded file, so it is not one, unless
// it keeps its loaded value inside a list written whole, where the loaded node at p may be another element.
func (v Values) Rendered(p roundtrip.Path) (any, bool) {
	l, ok := v.leaves[p.String()]
	if !ok || l.Provenance.Pinned && !(l.Provenance.Kept && v.inReplaced(p)) {
		return nil, false
	}
	return l.Value, true
}

// LoadedOnly returns the values of the loaded file over the chart defaults, without the rendered tree.
func (v Values) LoadedOnly() Values {
	return NewValues(Tree{}, v.res)
}

// HasLoaded reports whether a values file is loaded.
func (v Values) HasLoaded() bool {
	return v.res != nil
}

// Loaded returns the node of the loaded file at chart path p.
func (v Values) Loaded(p roundtrip.Path) (*yaml.Node, bool) {
	if v.res == nil || v.Cut(p) {
		return nil, false
	}
	n, err := v.res.Doc.Lookup(slices.Concat(v.res.Root, p))
	return n, err == nil
}

// LoadedTag returns the short tag of the loaded scalar at p; empty when p holds no scalar.
func (v Values) LoadedTag(p roundtrip.Path) string {
	n, ok := v.Loaded(p)
	if !ok || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.ShortTag()
}

// LoadedBool returns the loaded bool at p as Helm reads it, so an untagged plain `off` or `yes` counts (YAML 1.1);
// false when p holds no bool scalar.
func (v Values) LoadedBool(p roundtrip.Path) (value, ok bool) {
	n, found := v.Loaded(p)
	switch {
	case !found || n.Kind != yaml.ScalarNode:
		return false, false
	case n.ShortTag() == tagBool:
		if err := n.Decode(&value); err != nil {
			return false, false
		}
		return value, true
	case n.Style != 0:
		// Quoted or tagged: a string for YAML 1.1 too.
		return false, false
	}
	switch {
	case slices.Contains(yaml11True, n.Value):
		return true, true
	case slices.Contains(yaml11False, n.Value):
		return false, true
	}
	return false, false
}

// Bool returns the bool the chart receives at p: rendered, else loaded, else def. A rendered value that is not a
// bool gives def, as does a loaded one.
func (v Values) Bool(p roundtrip.Path, def bool) bool {
	if r, ok := v.Rendered(p); ok {
		if b, isBool := r.(bool); isBool {
			return b
		}
		return def
	}
	if b, ok := v.LoadedBool(p); ok {
		return b
	}
	return def
}

// Final is the value the chart receives at p: the rendered leaf, else the children the tree and the loaded file hold
// below p, else the loaded node; nil when neither holds p.
func (v Values) Final(p roundtrip.Path) any {
	if r, ok := v.Rendered(p); ok {
		return r
	}
	keys, indices := map[string]bool{}, map[int]bool{}
	for _, l := range v.Leaves() {
		if len(l.Path) > len(p) && slices.Equal(l.Path[:len(p)], p) {
			if i, ok := l.Path[len(p)].Index(); ok {
				indices[i] = true
			} else {
				k, _ := l.Path[len(p)].Key()
				keys[k] = true
			}
		}
	}
	n, loaded := v.Loaded(p)
	switch {
	case loaded && n.Kind == yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			keys[n.Content[i].Value] = true
		}
	case loaded && n.Kind == yaml.SequenceNode:
		for i := range n.Content {
			if !v.Cut(append(slices.Clone(p), roundtrip.Index(i))) {
				indices[i] = true
			}
		}
	}
	switch {
	case len(indices) > 0:
		out := make([]any, slices.Max(slices.Collect(maps.Keys(indices)))+1)
		for i := range indices {
			out[i] = v.Final(append(slices.Clone(p), roundtrip.Index(i)))
		}
		return out
	case len(keys) > 0:
		out := map[string]any{}
		for k := range keys {
			out[k] = v.Final(append(slices.Clone(p), roundtrip.Key(k)))
		}
		return out
	case loaded:
		var out any
		if err := n.Decode(&out); err == nil {
			return out
		}
	}
	return nil
}
