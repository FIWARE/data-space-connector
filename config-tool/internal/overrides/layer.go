// Package overrides is the one overrides layer (ADR 0047): the loaded values file, or an empty one, plus the paths
// set by hand. Advanced, the Expert editor and Review all edit it, and Compose merges a render over it.
package overrides

import (
	"bytes"
	"cmp"
	"errors"
	"maps"
	"reflect"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Origin says where an override comes from.
type Origin string

const (
	// OriginLoaded is an unknown or skipped entry of the loaded file.
	OriginLoaded Origin = "loaded"
	// OriginHand is a value set in this session.
	OriginHand Origin = "hand"
)

const (
	// mergeKey is the YAML merge key; a path cannot name it, so an edit of it is refused.
	mergeKey = "<<"
	// keySeparator and indexOpen start a path segment in roundtrip.ParsePath syntax.
	keySeparator = '.'
	indexOpen    = '['
	// envNameKey names an env-style list element; the guard reads it to judge the element's literal value.
	envNameKey = "name"
)

// Layer is the overrides layer. It is a value: every mutator returns a new Layer and leaves the receiver intact, so a
// refused edit changes nothing. The zero Layer is not usable; build one with FromLoad or Empty.
type Layer struct {
	src []byte
	// doc is src parsed; it never carries pending edits.
	doc  *roundtrip.Document
	root roundtrip.Path
	// original is the loaded file as parsed, never patched; Remove splices from it. Nil for Empty.
	original *roundtrip.Document
	report   load.Report
	// live are the loaded override paths still in the layer: the report's unknown and skipped paths, minus removed ones.
	live map[string]bool
	// gone are the file paths an editor save or Remove took out of the layer; Remove never restores them from original.
	gone map[string]bool
	// hand are the file paths set by hand, in the order they were first set.
	hand  []string
	guard model.Guard
}

// Override is one entry of the layer as Review lists it. Path is a file path; Value is a display preview.
type Override struct {
	Path     string `json:"path"`
	Origin   Origin `json:"origin"`
	Line     int    `json:"line"`
	Value    string `json:"value"`
	Conflict bool   `json:"conflict"`
}

// FromLoad builds the layer from a loaded file; g refuses secret leaves in hand edits.
func FromLoad(res *load.Result, g model.Guard) (Layer, error) {
	src, err := res.Doc.Write()
	if err != nil {
		return Layer{}, err
	}
	doc, err := roundtrip.Parse(src)
	if err != nil {
		return Layer{}, err
	}
	original, err := roundtrip.Parse(src)
	if err != nil {
		return Layer{}, err
	}
	live := map[string]bool{}
	for _, e := range slices.Concat(res.Report.Unknown, res.Report.Skipped) {
		live[e.Path] = true
	}
	return Layer{src: src, doc: doc, root: slices.Clone(res.Root), original: original, report: res.Report, live: live,
		gone: map[string]bool{}, hand: slices.Clone(res.Hand), guard: g}, nil
}

// Empty is the layer without a loaded file: an empty document whose chart values sit at the root.
func Empty(g model.Guard) Layer {
	doc, _ := roundtrip.Parse(nil)
	return Layer{doc: doc, live: map[string]bool{}, gone: map[string]bool{}, guard: g}
}

// Bytes returns the layer's file bytes.
func (l Layer) Bytes() []byte {
	return bytes.Clone(l.src)
}

// Root is where the chart's values sit in the layer's file.
func (l Layer) Root() roundtrip.Path {
	return slices.Clone(l.root)
}

// Hand returns the file paths set by hand, in the order they were first set.
func (l Layer) Hand() []string {
	return slices.Clone(l.hand)
}

// Set writes value at the chart path p as a hand override. Errors are RefusalErrors where the user can act on them.
func (l Layer) Set(p roundtrip.Path, value any) (Layer, error) {
	return l.edit(p, func(d *roundtrip.Document, full roundtrip.Path) error { return d.Set(full, value) })
}

// SetText writes the YAML text at the chart path p as typed, re-indented only (roundtrip.Document.SetText).
func (l Layer) SetText(p roundtrip.Path, text []byte) (Layer, error) {
	return l.edit(p, func(d *roundtrip.Document, full roundtrip.Path) error { return d.SetText(full, text) })
}

// edit applies one hand edit at the chart path p. A value equal to the current one changes no bytes, but still
// records a hand path unless p already is one or a live loaded override (ADR 0047 §5).
func (l Layer) edit(p roundtrip.Path, apply func(*roundtrip.Document, roundtrip.Path) error) (Layer, error) {
	full := slices.Concat(l.root, p)
	d, err := roundtrip.Parse(l.src)
	if err != nil {
		return l, err
	}
	if err := apply(d, full); err != nil {
		return l, refusal(full, err)
	}
	n, err := l.written(d)
	if err != nil {
		return l, refusal(full, err)
	}
	if err := l.checkSecrets(n.doc, l.doc, []roundtrip.Path{full}); err != nil {
		return l, err
	}
	key := full.String()
	if !bytes.Equal(n.src, l.src) || !(n.isHand(key) || n.isLive(key)) {
		n = n.addHand(key)
	}
	return n, nil
}

// Remove takes the override at the chart path p out of the layer. A hand edit over a loaded value gets the loaded
// pair back verbatim, minus what an earlier save or Remove took out; anything else is deleted, so the render or the
// chart default applies there again.
func (l Layer) Remove(p roundtrip.Path) (Layer, error) {
	full := slices.Concat(l.root, p)
	key := full.String()
	d, err := roundtrip.Parse(l.src)
	if err != nil {
		return l, err
	}
	restore := false
	if slices.Contains(l.hand, key) && l.original != nil && !l.isGone(key) {
		_, lerr := l.original.Lookup(full)
		restore = lerr == nil
	}
	if restore {
		err = d.Splice(full, l.original)
		if err == nil {
			err = l.deleteGoneBelow(d, key)
		}
	} else {
		err = d.Delete(full)
	}
	if err == nil {
		err = l.pruneCreated(d, full)
	}
	if err != nil {
		return l, refusal(full, err)
	}
	n, err := l.written(d)
	if err != nil {
		return l, refusal(full, err)
	}
	n = n.drop(key)
	if !restore {
		n.gone[key] = true
		return n, nil
	}
	for _, e := range slices.Concat(l.report.Unknown, l.report.Skipped) {
		if (e.Path == key || isUnder(e.Path, key)) && !l.isGone(e.Path) {
			n.live[e.Path] = true
		}
	}
	return n, nil
}

// isGone reports whether the file path key was taken out of the layer or lies below such a path.
func (l Layer) isGone(key string) bool {
	for g := range l.gone {
		if g == key || isUnder(key, g) {
			return true
		}
	}
	return false
}

// deleteGoneBelow deletes from d the gone paths below key that a restore from original brought back.
func (l Layer) deleteGoneBelow(d *roundtrip.Document, key string) error {
	for _, g := range slices.Sorted(maps.Keys(l.gone)) {
		if !isUnder(g, key) {
			continue
		}
		p, err := roundtrip.ParsePath(g)
		if err != nil {
			return err
		}
		if err := d.Delete(p); err != nil && !errors.Is(err, roundtrip.ErrNotFound) {
			return err
		}
	}
	return nil
}

// pruneCreated deletes the mappings above p that are left empty and that the loaded file did not have: a hand Set
// created them, so removing its key takes them too.
func (l Layer) pruneCreated(d *roundtrip.Document, p roundtrip.Path) error {
	for i := len(p) - 1; i > 0; i-- {
		up := p[:i]
		if n, err := d.Lookup(up); err != nil || n.Kind != yaml.MappingNode || len(n.Content) > 0 {
			return nil
		}
		if l.original != nil {
			if _, err := l.original.Lookup(up); err == nil {
				return nil
			}
		}
		if err := d.Delete(up); err != nil {
			return err
		}
	}
	return nil
}

// Result is the view a render reads: the current document, Hand filled, and the report's unknown and skipped entries
// filtered to the live loaded overrides, so a removed override no longer pins its path.
func (l Layer) Result() *load.Result {
	doc, _ := roundtrip.Parse(l.src)
	rep := l.report
	rep.Unknown = l.liveEntries(l.report.Unknown)
	rep.Skipped = l.liveEntries(l.report.Skipped)
	rep.Counts.Unknown, rep.Counts.Skipped = len(rep.Unknown), len(rep.Skipped)
	rep.Counts.Total = rep.Counts.Owned + rep.Counts.Recognized + rep.Counts.Unknown + rep.Counts.Skipped
	return &load.Result{Doc: doc, Root: slices.Clone(l.root), Report: rep, Hand: slices.Clone(l.hand)}
}

// List returns every override of the layer in file order. Conflict marks a hand path that overlaps a leaf of tree,
// which the render owns (US-9.4 resolves it).
func (l Layer) List(tree render.Tree) []Override {
	var out []Override
	for _, e := range l.liveEntries(l.report.Unknown) {
		o := Override{Path: e.Path, Origin: OriginLoaded, Line: e.Line, Value: e.Value}
		if p, err := roundtrip.ParsePath(e.Path); err == nil {
			if n, err := l.doc.Lookup(p); err == nil {
				o.Line, o.Value = keyLine(l.doc, p), load.Preview(n)
			}
		}
		out = append(out, o)
	}
	for _, e := range l.liveEntries(l.report.Skipped) {
		out = append(out, Override{Path: e.Path, Origin: OriginLoaded, Line: e.Line, Value: e.Value})
	}
	owned := make([]string, len(tree.Leaves))
	for i, leaf := range tree.Leaves {
		owned[i] = slices.Concat(l.root, leaf.Path).String()
	}
	for _, h := range l.hand {
		o := Override{Path: h, Origin: OriginHand}
		if p, err := roundtrip.ParsePath(h); err == nil {
			if n, err := l.doc.Lookup(p); err == nil {
				o.Line, o.Value = keyLine(l.doc, p), load.Preview(n)
			}
		}
		o.Conflict = slices.ContainsFunc(owned, func(leaf string) bool { return overlaps(leaf, h) })
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(a, b Override) int { return cmp.Compare(a.Line, b.Line) })
	return out
}

// liveEntries filters es to the live loaded overrides.
func (l Layer) liveEntries(es []load.Entry) []load.Entry {
	out := []load.Entry{}
	for _, e := range es {
		if l.live[e.Path] {
			out = append(out, e)
		}
	}
	return out
}

// written is l with d's bytes as its document and its path sets copied, so the receiver stays intact.
func (l Layer) written(d *roundtrip.Document) (Layer, error) {
	src, err := d.Write()
	if err != nil {
		return l, err
	}
	doc, err := roundtrip.Parse(src)
	if err != nil {
		return l, err
	}
	l.src, l.doc = src, doc
	l.live, l.gone, l.hand = maps.Clone(l.live), maps.Clone(l.gone), slices.Clone(l.hand)
	return l, nil
}

// isHand reports whether the file path key is a hand path or lies below one.
func (l Layer) isHand(key string) bool {
	return slices.ContainsFunc(l.hand, func(h string) bool { return h == key || isUnder(key, h) })
}

// isLive reports whether the file path key is a live loaded override or lies below one.
func (l Layer) isLive(key string) bool {
	for p := range l.live {
		if p == key || isUnder(key, p) {
			return true
		}
	}
	return false
}

// addHand records key as a hand path. A live loaded override at or below it becomes part of it, and so does a hand
// path below it. The caller owns l's sets.
func (l Layer) addHand(key string) Layer {
	if l.isHand(key) {
		return l
	}
	l.hand = slices.DeleteFunc(l.hand, func(h string) bool { return isUnder(h, key) })
	l.hand = append(l.hand, key)
	for p := range l.live {
		if p == key || isUnder(p, key) {
			delete(l.live, p)
		}
	}
	return l
}

// drop forgets every hand path and live loaded override at or below the removed file path key. The caller owns l's sets.
func (l Layer) drop(key string) Layer {
	gone := func(p string) bool { return p == key || isUnder(p, key) }
	l.hand = slices.DeleteFunc(l.hand, gone)
	for p := range l.live {
		if gone(p) {
			delete(l.live, p)
		}
	}
	return l
}

// checkSecrets refuses a guarded leaf below one of the file paths at whose value in doc is new: a value that some
// guarded leaf below the same path already held in before stays as loaded (ADR 0047 §8), wherever it moved to, so
// inserting or deleting a list element in front of a loaded secret is not a new secret.
func (l Layer) checkSecrets(doc, before *roundtrip.Document, at []roundtrip.Path) error {
	for _, p := range at {
		if !hasPrefix(p, l.root) {
			continue
		}
		n, err := doc.Lookup(p)
		if err != nil {
			continue
		}
		var held []*yaml.Node
		if old, err := before.Lookup(p); err == nil {
			walkLeaves(old, parentOf(before, p), p, func(q roundtrip.Path, leaf, parent *yaml.Node) bool {
				if l.refuses(q, parent) {
					held = append(held, leaf)
				}
				return true
			})
		}
		var refused roundtrip.Path
		walkLeaves(n, parentOf(doc, p), p, func(q roundtrip.Path, leaf, parent *yaml.Node) bool {
			if !l.refuses(q, parent) ||
				slices.ContainsFunc(held, func(old *yaml.Node) bool { return sameValue(old, leaf) }) {
				return true
			}
			refused = q
			return false
		})
		if refused != nil {
			return refuse(refused, ReasonSecretKey, secretMessage)
		}
	}
	return nil
}

// refuses reports whether the guard refuses the leaf at the file path q, whose parent node is parent: by its path, or
// as the literal value of a guarded env-style element.
func (l Layer) refuses(q roundtrip.Path, parent *yaml.Node) bool {
	rel := q[len(l.root):]
	return l.guard.Refuses(rel) || l.guard.RefusesEnv(rel, envName(parent))
}

// parentOf is the node holding p in d, nil for the root or a path d lacks.
func parentOf(d *roundtrip.Document, p roundtrip.Path) *yaml.Node {
	if len(p) == 0 {
		return nil
	}
	n, err := d.Lookup(p[:len(p)-1])
	if err != nil {
		return nil
	}
	return n
}

// envName is the `name` scalar of an env-style list element, "" when parent is not a mapping that holds one.
func envName(parent *yaml.Node) string {
	if parent == nil || parent.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if k, v := parent.Content[i], parent.Content[i+1]; k.Value == envNameKey && v.Kind == yaml.ScalarNode {
			return v.Value
		}
	}
	return ""
}

// walkLeaves calls fn for every scalar or alias below n at path p, with the node holding it (parent for n itself),
// list elements included, until fn returns false. A merge key's value is not entered: it names an anchor, not a value of p.
func walkLeaves(n, parent *yaml.Node, p roundtrip.Path, fn func(roundtrip.Path, *yaml.Node, *yaml.Node) bool) bool {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Value == mergeKey {
				continue
			}
			if !walkLeaves(n.Content[i+1], n, append(p[:len(p):len(p)], roundtrip.Key(k.Value)), fn) {
				return false
			}
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			if !walkLeaves(c, n, append(p[:len(p):len(p)], roundtrip.Index(i)), fn) {
				return false
			}
		}
	case yaml.DocumentNode:
		for _, c := range n.Content {
			if !walkLeaves(c, parent, p, fn) {
				return false
			}
		}
	default:
		return fn(p, n, parent)
	}
	return true
}

// sameValue reports whether a and b hold equal values as Helm reads them.
func sameValue(a, b *yaml.Node) bool {
	return reflect.DeepEqual(valueOf(a), valueOf(b))
}

// valueOf decodes n as Helm reads it: aliases resolve, explicit keys win over `<<` ones, and a duplicated key resolves
// to its last occurrence, where yaml.v3's own decoder refuses the duplicate.
func valueOf(n *yaml.Node) any {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil
		}
		return valueOf(n.Content[0])
	case yaml.AliasNode:
		return valueOf(n.Alias)
	case yaml.SequenceNode:
		s := make([]any, len(n.Content))
		for i, c := range n.Content {
			s[i] = valueOf(c)
		}
		return s
	case yaml.MappingNode:
		m := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == mergeKey {
				inherit(m, valueOf(n.Content[i+1]))
			}
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if k := n.Content[i]; k.Value != mergeKey {
				m[k.Value] = valueOf(n.Content[i+1])
			}
		}
		return m
	default:
		var v any
		if err := n.Decode(&v); err != nil {
			return n.Value
		}
		return v
	}
}

// inherit copies the keys of a merge key's value (a mapping, or a list of them, earlier ones winning) that m lacks.
func inherit(m map[string]any, v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			if _, ok := m[k]; !ok {
				m[k] = e
			}
		}
	case []any:
		for _, e := range t {
			inherit(m, e)
		}
	}
}

// keyLine is the file line of the key that ends p (of the element for an index); 0 when p is not in d.
func keyLine(d *roundtrip.Document, p roundtrip.Path) int {
	if len(p) == 0 {
		return 0
	}
	parent, err := d.Lookup(p[:len(p)-1])
	if err != nil {
		return 0
	}
	line := 0
	if i, ok := p[len(p)-1].Index(); ok {
		if parent.Kind == yaml.SequenceNode && i < len(parent.Content) {
			line = parent.Content[i].Line
		}
	} else if k, _ := p[len(p)-1].Key(); parent.Kind == yaml.MappingNode {
		// A duplicated key resolves to its last occurrence, as Lookup does.
		for i := 0; i+1 < len(parent.Content); i += 2 {
			if parent.Content[i].Value == k {
				line = parent.Content[i].Line
			}
		}
	}
	if line == 0 {
		return 0
	}
	return d.FileLine(line)
}

// hasPrefix reports whether p starts with q.
func hasPrefix(p, q roundtrip.Path) bool {
	return len(p) >= len(q) && slices.Equal(p[:len(q)], q)
}

// overlaps reports whether the file paths a and b are equal or one lies below the other.
func overlaps(a, b string) bool {
	return a == b || isUnder(a, b) || isUnder(b, a)
}

// isUnder reports whether the file path p lies strictly below q; every path lies below the root "".
func isUnder(p, q string) bool {
	if len(p) <= len(q) || p[:len(q)] != q {
		return false
	}
	return q == "" || p[len(q)] == keySeparator || p[len(q)] == indexOpen
}
