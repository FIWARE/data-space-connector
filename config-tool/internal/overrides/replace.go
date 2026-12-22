package overrides

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	utf8BOM = "\ufeff"
	cr      = "\r"
	lf      = "\n"
	crlf    = cr + lf
)

// errReplaceVerification is a replace whose new layer does not compose back to the edited text.
var errReplaceVerification = errors.New("overrides: the replaced layer does not compose to the edited text")

// ReplaceReport says what an editor save changed; paths are file paths.
type ReplaceReport struct {
	// Hand are the hand paths the save added.
	Hand []string `json:"hand"`
	// Removed are the layer entries the text no longer holds; the render or the chart default applies there.
	Removed []string `json:"removed"`
	// Rerendered are the rendered keys the text deleted; the render writes them again.
	Rerendered []string `json:"rerendered"`
}

// Replace makes the Expert editor's text the new layer, taking back what the render of c put there (ADR 0047 §4).
// Text equal to c.Bytes, up to line separators and a leading BOM, returns l unchanged.
func Replace(l Layer, text []byte, c Composed) (Layer, ReplaceReport, error) {
	if bytes.Equal(normalize(text), normalize(c.Bytes)) {
		return l, ReplaceReport{}, nil
	}
	return replaceDiff(l, text, c)
}

// normalize drops a leading BOM and turns CRLF into LF, as an editor may.
func normalize(b []byte) []byte {
	return bytes.ReplaceAll(bytes.TrimPrefix(b, []byte(utf8BOM)), []byte(crlf), []byte(lf))
}

// layout gives text the layer's line separator and BOM.
func (l Layer) layout(text []byte) []byte {
	text = normalize(text)
	if bytes.Contains(l.src, []byte(crlf)) {
		text = bytes.ReplaceAll(text, []byte(lf), []byte(crlf))
	}
	if bytes.HasPrefix(l.src, []byte(utf8BOM)) {
		text = append([]byte(utf8BOM), text...)
	}
	return text
}

// replaceDiff is Replace without the unchanged-text shortcut.
func replaceDiff(l Layer, text []byte, c Composed) (Layer, ReplaceReport, error) {
	var rep ReplaceReport
	n, err := roundtrip.Parse(l.layout(text))
	if errors.Is(err, roundtrip.ErrMultiDocument) {
		return l, rep, refuse(nil, ReasonMultiDocument, err.Error())
	}
	if err != nil {
		return l, rep, refuse(nil, ReasonInvalidYAML, err.Error())
	}
	cd, err := roundtrip.Parse(c.Bytes)
	if err != nil {
		return l, rep, err
	}
	if err := newDuplicates(n, cd); err != nil {
		return l, rep, err
	}
	d := diff{rendered: map[string]bool{}, ancestors: map[string]bool{}}
	for _, u := range c.Rendered {
		d.rendered[u.Path.String()] = true
		for i := range u.Path {
			d.ancestors[u.Path[:i].String()] = true
		}
	}
	var restore, remove []roundtrip.Path
	for _, u := range c.Rendered {
		was, _ := roundtrip.PairSpan(cd, u.Path)
		now, ok := roundtrip.PairSpan(n, u.Path)
		switch {
		case ok && !sameUnit(cd, n, u.Path, was, now):
			if u.Inherited {
				return l, rep, refuse(u.Path, u.reason, "edit the anchor instead")
			}
			d.hand = append(d.hand, u.Path)
		case u.Prior:
			if !ok {
				rep.Rerendered = append(rep.Rerendered, u.Path.String())
			}
			if old, _ := roundtrip.PairSpan(l.doc, u.Path); !ok || !bytes.Equal(old, now) {
				restore = append(restore, u.Path)
			}
		case ok:
			remove = append(remove, u.Path)
		default:
			rep.Rerendered = append(rep.Rerendered, u.Path.String())
		}
	}
	if err := d.mapping(rootNode(cd), rootNode(n), nil); err != nil {
		return l, rep, err
	}
	// A hand path at or above a rendered unit pins it, so that unit is neither restored nor re-rendered.
	restore = slices.DeleteFunc(restore, d.underHand)
	rep.Rerendered = slices.DeleteFunc(rep.Rerendered, func(s string) bool {
		p, err := roundtrip.ParsePath(s)
		return err == nil && d.underHand(p)
	})
	if err := l.checkSecrets(n, cd, append(d.hand, d.guard...)); err != nil {
		return l, rep, err
	}
	if err := inheritedAlike(l.doc, n, c.Rendered, append(slices.Clone(restore), remove...)); err != nil {
		return l, rep, err
	}
	if err := takeBack(n, l.doc, restore, remove, c.Created); err != nil {
		return l, rep, err
	}
	out, err := l.written(n)
	if err != nil {
		return l, rep, err
	}
	for _, p := range d.removed {
		out = out.drop(p.String())
		out.gone[p.String()] = true
		rep.Removed = append(rep.Removed, p.String())
	}
	for _, p := range d.hand {
		out = out.addHand(p.String())
		rep.Hand = append(rep.Hand, p.String())
	}
	if err := verify(out, text, c, d.hand, rep.Rerendered); err != nil {
		return l, ReplaceReport{}, err
	}
	return out, rep, nil
}

// sameUnit reports whether the unit at p kept its bytes from c to n. The last pair of a file without a final line
// break gains one when the user types below it, so a difference in that break alone counts when the value is equal.
func sameUnit(c, n *roundtrip.Document, p roundtrip.Path, was, now []byte) bool {
	if bytes.Equal(was, now) {
		return true
	}
	trim := func(b []byte) []byte { return bytes.TrimSuffix(bytes.TrimSuffix(b, []byte(lf)), []byte(cr)) }
	if !bytes.Equal(trim(was), trim(now)) {
		return false
	}
	cv, cerr := c.Lookup(p)
	nv, nerr := n.Lookup(p)
	return cerr == nil && nerr == nil && sameValue(cv, nv)
}

// newDuplicates refuses a duplicated key in n that cd does not duplicate.
func newDuplicates(n, cd *roundtrip.Document) error {
	had := map[string]bool{}
	for _, p := range roundtrip.DuplicateKeys(cd) {
		had[p.String()] = true
	}
	for _, p := range roundtrip.DuplicateKeys(n) {
		if !had[p.String()] {
			return refuse(p, ReasonDuplicateKey, "")
		}
	}
	return nil
}

// takeBack restores the old layer's bytes of the unchanged rendered units that it had, deletes those it lacked, and
// then deletes the mappings the render created that are left empty, children first.
func takeBack(n, old *roundtrip.Document, restore, remove, created []roundtrip.Path) error {
	for _, p := range restore {
		if err := n.Splice(p, old); err != nil {
			return refusal(p, err)
		}
	}
	for _, p := range remove {
		if err := n.Delete(p); err != nil {
			return refusal(p, err)
		}
	}
	for _, p := range slices.Backward(created) {
		if m, err := n.Lookup(p); err != nil || m.Kind != yaml.MappingNode || len(m.Content) > 0 {
			continue
		}
		if err := n.Delete(p); err != nil {
			return refusal(p, err)
		}
	}
	return nil
}

// diff compares the composed file with the edited text outside the rendered units (ADR 0047 §4 step 5). guard holds
// the paths that only an edited anchor changed: not hand paths, but the secret guard still reads them.
type diff struct {
	rendered, ancestors map[string]bool
	hand, removed       []roundtrip.Path
	guard               []roundtrip.Path
}

// mapping compares the mappings c (composed) and n (text) at p. Mappings recurse; any other value is one unit.
func (d *diff) mapping(c, n *yaml.Node, p roundtrip.Path) error {
	cs, ns := pairs(c), pairs(n)
	for _, k := range keysOf(c) {
		q := append(p[:len(p):len(p)], roundtrip.Key(k))
		if d.rendered[q.String()] {
			continue
		}
		cv, nv := cs[k], ns[k]
		switch {
		case k == mergeKey:
			// The anchor's own edit is a hand path where it is defined; only a changed or deleted `<<` source is refused.
			if nv == nil || !sameSource(cv, nv) {
				return refuse(p, ReasonMergeKey, "")
			}
			if !sameValue(cv, nv) {
				d.guard = append(d.guard, p)
			}
		case nv == nil:
			d.gone(cv, q)
		case cv.Kind == yaml.MappingNode && nv.Kind == yaml.MappingNode:
			if err := d.mapping(cv, nv, q); err != nil {
				return err
			}
		case sameValue(cv, nv):
		case sameSource(cv, nv):
			d.guard = append(d.guard, q)
		default:
			d.hand = append(d.hand, q)
		}
	}
	for _, k := range keysOf(n) {
		if cs[k] != nil {
			continue
		}
		if k == mergeKey {
			return refuse(p, ReasonMergeKey, "")
		}
		d.hand = append(d.hand, append(p[:len(p):len(p)], roundtrip.Key(k)))
	}
	return nil
}

// sameSource reports whether a and b are written alike, comparing aliases by name rather than by what they resolve to.
func sameSource(a, b *yaml.Node) bool {
	switch {
	case a.Kind != b.Kind:
		return false
	case a.Kind == yaml.AliasNode:
		return a.Value == b.Value
	case a.Kind == yaml.ScalarNode:
		return sameValue(a, b)
	}
	if len(a.Content) != len(b.Content) {
		return false
	}
	for i := range a.Content {
		if !sameSource(a.Content[i], b.Content[i]) {
			return false
		}
	}
	return true
}

// underHand reports whether p is a hand path of d or lies below one.
func (d *diff) underHand(p roundtrip.Path) bool {
	return slices.ContainsFunc(d.hand, func(h roundtrip.Path) bool { return hasPrefix(p, h) })
}

// gone records the composed value c at p, which the text deleted, as removed; below p only what the render did not
// write, which Replace restores instead. A `<<` there is recorded as the keys it gave the mapping.
func (d *diff) gone(c *yaml.Node, p roundtrip.Path) {
	if !d.ancestors[p.String()] || c.Kind != yaml.MappingNode {
		d.removed = append(d.removed, p)
		return
	}
	cs := pairs(c)
	for _, k := range keysOf(c) {
		q := append(p[:len(p):len(p)], roundtrip.Key(k))
		switch {
		case k == mergeKey:
			d.goneInherited(c, cs[k], p)
		case !d.rendered[q.String()]:
			d.gone(cs[k], q)
		}
	}
}

// goneInherited records the keys that the `<<` value src gave mapping c at p, and that neither c nor the render sets.
func (d *diff) goneInherited(c, src *yaml.Node, p roundtrip.Path) {
	m := map[string]any{}
	inherit(m, valueOf(src))
	own := pairs(c)
	for _, k := range slices.Sorted(maps.Keys(m)) {
		q := append(p[:len(p):len(p)], roundtrip.Key(k))
		if own[k] == nil && !d.rendered[q.String()] {
			d.removed = append(d.removed, q)
		}
	}
}

// inheritedAlike refuses an Inherited unit at one of back, which takeBack writes back as the old layer's alias or
// `<<`, when an anchor edit in n makes it resolve to another value than the inlined copy the text kept.
func inheritedAlike(old, n *roundtrip.Document, units []RenderedUnit, back []roundtrip.Path) error {
	was := valueOf(rootNode(old))
	now := resolver{anchors: anchorsOf(rootNode(n))}.value(rootNode(old))
	for _, u := range units {
		if !u.Inherited || !slices.ContainsFunc(back, func(p roundtrip.Path) bool { return p.String() == u.Path.String() }) {
			continue
		}
		a, _ := valueAt(was, u.Path)
		b, _ := valueAt(now, u.Path)
		if !reflect.DeepEqual(a, b) {
			return refuse(u.Path, u.reason, "the render writes a resolved copy of the edited anchor here; "+
				"change the anchor in the loaded file")
		}
	}
	return nil
}

// anchorsOf maps each anchor defined at or below n to its node; a redefined name keeps its last definition.
func anchorsOf(n *yaml.Node) map[string]*yaml.Node {
	m := map[string]*yaml.Node{}
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Anchor != "" {
			m[n.Anchor] = n
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(n)
	return m
}

// valueAt is the decoded value at p below v.
func valueAt(v any, p roundtrip.Path) (any, bool) {
	for _, s := range p {
		if k, ok := s.Key(); ok {
			m, isMap := v.(map[string]any)
			if v, ok = m[k]; !isMap || !ok {
				return nil, false
			}
			continue
		}
		i, _ := s.Index()
		l, ok := v.([]any)
		if !ok || i < 0 || i >= len(l) {
			return nil, false
		}
		v = l[i]
	}
	return v, true
}

// rootNode is the document's top mapping, or an empty mapping for an empty document.
func rootNode(d *roundtrip.Document) *yaml.Node {
	if n, err := d.Lookup(nil); err == nil && n.Kind == yaml.MappingNode {
		return n
	}
	return &yaml.Node{Kind: yaml.MappingNode}
}

// pairs maps each scalar key of mapping n to its value; a duplicated key resolves to its last occurrence, as Lookup.
func pairs(n *yaml.Node) map[string]*yaml.Node {
	m := map[string]*yaml.Node{}
	if n.Kind != yaml.MappingNode {
		return m
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if k := n.Content[i]; k.Kind == yaml.ScalarNode {
			m[k.Value] = n.Content[i+1]
		}
	}
	return m
}

// keysOf lists the scalar keys of mapping n in file order, each once.
func keysOf(n *yaml.Node) []string {
	var ks []string
	if n.Kind != yaml.MappingNode {
		return ks
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if k := n.Content[i]; k.Kind == yaml.ScalarNode && !slices.Contains(ks, k.Value) {
			ks = append(ks, k.Value)
		}
	}
	return ks
}

// verify checks that the new layer composes to the values of text, apart from the re-rendered keys. The render is the
// one c merged, without the units that became hand paths, which the next render pins.
func verify(l Layer, text []byte, c Composed, hand []roundtrip.Path, rerendered []string) error {
	merged := deepCopy(c.merged).(map[string]any)
	for _, p := range hand {
		prune(merged, p)
	}
	d, err := roundtrip.Parse(l.src)
	if err != nil {
		return err
	}
	if err := roundtrip.Merge(d, merged); err != nil {
		return err
	}
	if err := applyPatches(d, unhanded(c.elems, hand)); err != nil {
		return err
	}
	out, err := d.Write()
	if err != nil {
		return err
	}
	got, err := documentValue(out)
	if err != nil {
		return err
	}
	want, err := documentValue(text)
	if err != nil {
		return err
	}
	if m, ok := got.(map[string]any); ok {
		for _, s := range rerendered {
			if p, err := roundtrip.ParsePath(s); err == nil {
				prune(m, p)
			}
		}
		if len(m) == 0 && want == nil {
			got = nil
		}
	}
	if !reflect.DeepEqual(got, want) {
		return fmt.Errorf("%w", errReplaceVerification)
	}
	return nil
}

// documentValue is the value of the YAML document src, nil when it is empty.
func documentValue(src []byte) (any, error) {
	d, err := roundtrip.Parse(src)
	if err != nil {
		return nil, err
	}
	n, err := d.Lookup(nil)
	if err != nil {
		return nil, nil
	}
	return valueOf(n), nil
}

// prune deletes the key path p from m, and every mapping on the way that the deletion leaves empty.
func prune(m map[string]any, p roundtrip.Path) {
	if len(p) == 0 {
		return
	}
	k, ok := p[0].Key()
	if !ok {
		return
	}
	if len(p) == 1 {
		delete(m, k)
		return
	}
	sub, ok := m[k].(map[string]any)
	if !ok {
		return
	}
	prune(sub, p[1:])
	if len(sub) == 0 {
		delete(m, k)
	}
}

// deepCopy copies the maps and lists of a nested value.
func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = deepCopy(e)
		}
		return m
	case []any:
		s := make([]any, len(t))
		for i, e := range t {
			s[i] = deepCopy(e)
		}
		return s
	default:
		return v
	}
}

// unhanded is ps without the leaves at or below a hand path.
func unhanded(ps []elemPatch, hand []roundtrip.Path) []elemPatch {
	out := make([]elemPatch, 0, len(ps))
	for _, p := range ps {
		over := deepCopy(p.over).(map[string]any)
		for _, h := range hand {
			if len(h) <= len(p.at) {
				if slices.Equal(h, p.at[:len(h)]) {
					over = map[string]any{}
				}
				continue
			}
			if slices.Equal(h[:len(p.at)], p.at) {
				prune(over, h[len(p.at):])
			}
		}
		if len(over) > 0 {
			out = append(out, elemPatch{at: p.at, over: over})
		}
	}
	return out
}
