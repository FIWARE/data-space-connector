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
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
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
	// OriginKept is an owned leaf the render no longer writes that its run keeps (ADR 0051 § 2); Remove deletes it.
	OriginKept Origin = "kept"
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
	// writable are the bundle's writable paths and runs the source's generate records, both set by Retiring.
	writable []roundtrip.Path
	runs     []profile.GeneratedRun
	// toolList reports whether a loaded list at a chart path holds only elements the tool writes; set by Retiring.
	toolList func(roundtrip.Path, []any) bool
	// eachPaths lists the each leaves a document holds below a root, which no marker reaches; set by Retiring.
	eachPaths func(*roundtrip.Document, roundtrip.Path) []roundtrip.Path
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

// Loaded returns the file bytes as loaded, before any edit; nil for a layer built with Empty.
func (l Layer) Loaded() []byte {
	if l.original == nil {
		return nil
	}
	src, _ := l.original.Write()
	return src
}

// Root is where the chart's values sit in the layer's file.
func (l Layer) Root() roundtrip.Path {
	return slices.Clone(l.root)
}

// Report is the load report of the layer's file as loaded; nil for a layer built with Empty.
func (l Layer) Report() *load.Report {
	if l.original == nil {
		return nil
	}
	rep := l.report
	return &rep
}

// Retiring returns l whose Compose retires the owned leaves of b the render no longer writes (ADR 0051 § 2). runs are
// the profile's source.generated, passed only when l is the load of the profile's source; without them nothing is
// retired and every such leaf is kept. written is the file's table evidence, which tells the tool's list elements apart.
func (l Layer) Retiring(b model.Bundle, runs []profile.GeneratedRun, written []profile.WrittenElement) Layer {
	l.writable, l.runs = b.WritablePaths(), slices.Clone(runs)
	written = slices.Clone(written)
	l.toolList = func(p roundtrip.Path, elems []any) bool { return render.ToolList(b, written, p, elems) }
	l.eachPaths = func(d *roundtrip.Document, root roundtrip.Path) []roundtrip.Path { return render.EachPaths(b, d, root) }
	return l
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
	if err := l.checkSecrets(n.doc, l.doc, []roundtrip.Path{secretScope(full)}); err != nil {
		return l, err
	}
	key := full.String()
	if !bytes.Equal(n.src, l.src) || !(n.isHand(key) || n.isLive(key)) {
		n = n.addHand(key)
	}
	return n, nil
}

// secretScope is the file path whose leaves an edit at p must pass the guard: the whole list element when p is an
// env-style element's `name`, since renaming it can turn the element's value into a guarded one.
func secretScope(p roundtrip.Path) roundtrip.Path {
	if len(p) < 2 {
		return p
	}
	if k, ok := p[len(p)-1].Key(); !ok || k != envNameKey {
		return p
	}
	if _, ok := p[len(p)-2].Index(); !ok {
		return p
	}
	return p[:len(p)-1]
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

// List returns every override of the layer in file order, the leaves a Retiring layer keeps over tree included.
// Conflict marks a hand path that overlaps a leaf of tree, which the render owns (US-9.4 resolves it).
func (l Layer) List(tree render.Tree) []Override {
	var out []Override
	for _, e := range l.liveEntries(l.report.Unknown) {
		o := Override{Path: e.Path, Origin: OriginLoaded, Line: e.Line, Value: e.Value}
		if p, err := roundtrip.ParsePath(e.Path); err == nil {
			if n, err := l.doc.Lookup(p); err == nil {
				o.Line, o.Value = l.doc.KeyLine(p), load.Preview(n)
			}
		}
		out = append(out, o)
	}
	// Edits above a skipped pair move it, so its line is read again from the current document, matched by path in
	// order because duplicates of one key share a path.
	current := map[string][]load.Entry{}
	for _, e := range load.SkippedEntries(l.doc) {
		current[e.Path] = append(current[e.Path], e)
	}
	for _, e := range l.liveEntries(l.report.Skipped) {
		if now := current[e.Path]; len(now) > 0 {
			e, current[e.Path] = now[0], now[1:]
		}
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
				o.Line, o.Value = l.doc.KeyLine(p), load.Preview(n)
			}
		}
		o.Conflict = slices.ContainsFunc(owned, func(leaf string) bool { return overlaps(leaf, h) })
		out = append(out, o)
	}
	out = append(out, l.keptOverrides(tree)...)
	slices.SortStableFunc(out, func(a, b Override) int { return cmp.Compare(a.Line, b.Line) })
	return out
}

// keptOverrides are the Kept leaves of composing tree over l; a compose that fails lists none, as Compose reports it.
func (l Layer) keptOverrides(tree render.Tree) []Override {
	c, err := Compose(l, tree)
	if err != nil {
		return nil
	}
	out := make([]Override, 0, len(c.Kept))
	for _, p := range c.Kept {
		o := Override{Path: p.String(), Origin: OriginKept, Line: l.doc.KeyLine(p)}
		if n, err := l.doc.Lookup(p); err == nil {
			o.Value = load.Preview(n)
		}
		out = append(out, o)
	}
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

// checkSecrets refuses a guarded leaf below one of the file paths at whose value in doc is new. A value that some
// guarded leaf below the same path already held in before, wherever it moved to, or that the loaded file holds at
// that very path, stays as loaded (ADR 0047 §8): moving a list element or renaming a loaded one types no secret.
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
			if !l.refuses(q, parent) || l.loadedAt(q, leaf) ||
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

// loadedAt reports whether the loaded file holds leaf's value at the file path q.
func (l Layer) loadedAt(q roundtrip.Path, leaf *yaml.Node) bool {
	if l.original == nil {
		return false
	}
	o, err := l.original.Lookup(q)
	return err == nil && sameValue(o, leaf)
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

// envName is the `name` string of an env-style list element as Helm reads it (a `<<` one included), "" when parent
// is not a mapping that holds one.
func envName(parent *yaml.Node) string {
	if parent == nil || parent.Kind != yaml.MappingNode {
		return ""
	}
	m, _ := valueOf(parent).(map[string]any)
	name, _ := m[envNameKey].(string)
	return name
}

// walkLeaves calls fn for every scalar or scalar alias below n at path p, with the node holding it (parent for n
// itself), list elements included, until fn returns false. It walks n as Helm reads it: an alias of a collection is
// walked at p, and a mapping's `<<` keys it does not set itself are walked as its own leaves.
func walkLeaves(n, parent *yaml.Node, p roundtrip.Path, fn func(roundtrip.Path, *yaml.Node, *yaml.Node) bool) bool {
	return leafWalker{fn: fn, open: map[*yaml.Node]bool{}}.walk(n, parent, p)
}

// leafWalker carries walkLeaves' callback and the alias targets being walked, so an alias cycle ends.
type leafWalker struct {
	fn   func(roundtrip.Path, *yaml.Node, *yaml.Node) bool
	open map[*yaml.Node]bool
}

func (w leafWalker) walk(n, parent *yaml.Node, p roundtrip.Path) bool {
	switch n.Kind {
	case yaml.MappingNode:
		set := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Value == mergeKey {
				continue
			}
			set[k.Value] = true
			if !w.walk(n.Content[i+1], n, append(p[:len(p):len(p)], roundtrip.Key(k.Value))) {
				return false
			}
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == mergeKey && !w.inherited(n.Content[i+1], n, p, set) {
				return false
			}
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			if !w.walk(c, n, append(p[:len(p):len(p)], roundtrip.Index(i))) {
				return false
			}
		}
	case yaml.DocumentNode:
		for _, c := range n.Content {
			if !w.walk(c, parent, p) {
				return false
			}
		}
	case yaml.AliasNode:
		if n.Alias == nil || n.Alias.Kind == yaml.ScalarNode {
			return w.fn(p, n, parent)
		}
		return w.within(n.Alias, func() bool { return w.walk(n.Alias, parent, p) })
	default:
		return w.fn(p, n, parent)
	}
	return true
}

// inherited walks the keys a `<<` value src (a mapping, an alias of one, or a list of them, earlier ones winning)
// gives the mapping m at p, skipping those in set, which it extends.
func (w leafWalker) inherited(src, m *yaml.Node, p roundtrip.Path, set map[string]bool) bool {
	switch src.Kind {
	case yaml.AliasNode:
		if src.Alias == nil {
			return true
		}
		return w.within(src.Alias, func() bool { return w.inherited(src.Alias, m, p, set) })
	case yaml.SequenceNode:
		for _, c := range src.Content {
			if !w.inherited(c, m, p, set) {
				return false
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(src.Content); i += 2 {
			k := src.Content[i]
			if k.Kind != yaml.ScalarNode || k.Value == mergeKey || set[k.Value] {
				continue
			}
			set[k.Value] = true
			if !w.walk(src.Content[i+1], m, append(p[:len(p):len(p)], roundtrip.Key(k.Value))) {
				return false
			}
		}
		for i := 0; i+1 < len(src.Content); i += 2 {
			if src.Content[i].Value == mergeKey && !w.inherited(src.Content[i+1], m, p, set) {
				return false
			}
		}
	}
	return true
}

// within runs walk with target marked open; a target already open is an alias cycle and is not entered again.
func (w leafWalker) within(target *yaml.Node, walk func() bool) bool {
	if w.open[target] {
		return true
	}
	w.open[target] = true
	defer delete(w.open, target)
	return walk()
}

// sameValue reports whether a and b hold equal values as Helm reads them.
func sameValue(a, b *yaml.Node) bool {
	return reflect.DeepEqual(valueOf(a), valueOf(b))
}

// valueOf decodes n as Helm reads it: aliases resolve, explicit keys win over `<<` ones, and a duplicated key resolves
// to its last occurrence, where yaml.v3's own decoder refuses the duplicate.
func valueOf(n *yaml.Node) any {
	return resolver{}.value(n)
}

// missingAnchor is the value of an alias whose anchor a resolver's anchors lack; it equals no decoded value.
type missingAnchor struct{}

// resolver decodes like valueOf. With anchors set, an alias resolves by name to that anchor of another document.
type resolver struct {
	anchors map[string]*yaml.Node
}

// value decodes n; see valueOf.
func (r resolver) value(n *yaml.Node) any {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil
		}
		return r.value(n.Content[0])
	case yaml.AliasNode:
		if r.anchors == nil {
			return r.value(n.Alias)
		}
		if a, ok := r.anchors[n.Value]; ok {
			return valueOf(a)
		}
		return missingAnchor{}
	case yaml.SequenceNode:
		s := make([]any, len(n.Content))
		for i, c := range n.Content {
			s[i] = r.value(c)
		}
		return s
	case yaml.MappingNode:
		m := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == mergeKey {
				inherit(m, r.value(n.Content[i+1]))
			}
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if k := n.Content[i]; k.Value != mergeKey {
				m[k.Value] = r.value(n.Content[i+1])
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
