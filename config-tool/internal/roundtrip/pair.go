package roundtrip

import (
	"bytes"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"
)

// pairSpan is a mapping pair located in the body of a document without pending edits.
type pairSpan struct {
	// parent is the mapping, index the position of the live key in its Content; parentKey is the
	// key of parent's own pair, nil for the root or a sequence item.
	parent, parentKey *yaml.Node
	index             int
	key, value        *yaml.Node
	// ctx is the value's context, as locateIn gives it.
	ctx leafCtx
	// keyOff is the key's first token. [start, end) is the pair: in block context from the key
	// line's start (keyOff when the key shares its line with an indicator) through the line break
	// after the value, in a flow mapping from keyOff to the end of the value.
	keyOff, start, end int
	// valueEnd is the end of the value's last token, before any comment.
	valueEnd int
	// ownLine is set when only indentation precedes the key on its line.
	ownLine bool
}

// findPair locates the live pair p names. A path ending in an index gives ErrInvalidPath, a `<<`
// key or a key only inherited through one ErrMergeKey.
func (d *Document) findPair(p Path) (pairSpan, error) {
	if len(p) == 0 {
		return pairSpan{}, fmt.Errorf("%w: the root is not a pair", ErrInvalidPath)
	}
	k, ok := p[len(p)-1].Key()
	if !ok {
		return pairSpan{}, fmt.Errorf("%w: %s ends in a sequence index", ErrInvalidPath, p)
	}
	if isEmptyDoc(d.root) {
		return pairSpan{}, fmt.Errorf("%w: %s: empty document", ErrNotFound, p)
	}
	ploc, err := d.locateIn(d.root, p[:len(p)-1])
	if err != nil {
		return pairSpan{}, err
	}
	parent := ploc.node
	switch {
	case parent.Kind == yaml.AliasNode:
		return pairSpan{}, fmt.Errorf("%w: %s passes through alias *%s", ErrAliasPath, p, parent.Value)
	case ploc.merge:
		return pairSpan{}, fmt.Errorf("%w: %s passes through a merge key", ErrMergeKey, p)
	}
	key, value := child(parent, Key(k))
	switch {
	case key == nil && inherits(parent, k):
		return pairSpan{}, fmt.Errorf("%w: %s is only inherited through `<<`", ErrMergeKey, p)
	case key == nil:
		return pairSpan{}, fmt.Errorf("%w: %s", ErrNotFound, p)
	case key.Tag == mergeTag:
		return pairSpan{}, fmt.Errorf("%w: %s is a merge key", ErrMergeKey, p)
	}
	ps := pairSpan{parent: parent, parentKey: ploc.key, index: slices.Index(parent.Content, key), key: key, value: value, ctx: ploc.ctx}
	if parent.Style&yaml.FlowStyle != 0 {
		ps.ctx.flow = true
	} else if !ps.ctx.flow {
		ps.ctx.owner = key.Column - 1
	}
	if ps.keyOff, ok = d.offset(key.Line, key.Column); !ok {
		return pairSpan{}, fmt.Errorf("%w: %s: key position outside the body", ErrUnsupportedScalar, p)
	}
	if ps.valueEnd, err = d.lastEnd(value, ps.ctx); err != nil {
		return pairSpan{}, fmt.Errorf("%s: %w", p, err)
	}
	if ps.ctx.flow {
		ps.start, ps.end = ps.keyOff, ps.valueEnd
		return ps, nil
	}
	ls := lineStart(d.body, ps.keyOff)
	ps.ownLine = len(bytes.TrimLeft(d.body[ls:ps.keyOff], " \t")) == 0
	ps.start, ps.end = ps.keyOff, lineAfter(d.body, ps.valueEnd)
	if ps.ownLine {
		ps.start = ls
	}
	return ps, nil
}

// headStart returns where the comment lines directly above the block pair ps begin: the run
// without a blank line that ends at its key line and starts below the previous sibling's subtree,
// or below the line that opens the parent. Without such lines it is ps.start.
func (d *Document) headStart(ps pairSpan) int {
	from := ps.start
	switch {
	case ps.index > 0:
		prevKey, prevValue := ps.parent.Content[ps.index-2], ps.parent.Content[ps.index-1]
		end, err := d.subtreeEnd(prevValue, leafCtx{owner: prevKey.Column - 1})
		if err != nil {
			return ps.start
		}
		from = end
	case ps.parent == d.root.Content[0]:
		from = 0
	case ps.parentKey != nil:
		from = lineAfter(d.body, d.lineStarts[ps.parentKey.Line-1])
	case ps.parent.Line < ps.key.Line:
		from = lineAfter(d.body, d.lineStarts[ps.parent.Line-1])
	}
	if from >= ps.start {
		return ps.start
	}
	if head, _ := d.gapLines(from, ps.start); len(head) > 0 {
		return head[0]
	}
	return ps.start
}

// inherits reports whether mapping m has key k only through a merge key `<<`.
func inherits(m *yaml.Node, k string) bool {
	if !hasMergeKey(m) {
		return false
	}
	v, err := decodeValue(m)
	if err != nil {
		return false
	}
	if v, err = stringKeys(v); err != nil {
		return false
	}
	mv, _ := v.(map[string]any)
	_, ok := mv[k]
	return ok
}

// usedAnchorIn returns an anchor defined in one of the subtrees roots, the roots themselves
// included, that an alias outside them refers to, or "".
func (d *Document) usedAnchorIn(roots ...*yaml.Node) string {
	inside := map[*yaml.Node]bool{}
	var mark func(*yaml.Node)
	mark = func(n *yaml.Node) {
		inside[n] = true
		for _, c := range n.Content {
			mark(c)
		}
	}
	for _, r := range roots {
		mark(r)
	}
	var used func(*yaml.Node) string
	used = func(n *yaml.Node) string {
		if n.Kind == yaml.AliasNode && inside[n.Alias] && !inside[n] {
			return n.Alias.Anchor
		}
		for _, c := range n.Content {
			if a := used(c); a != "" {
				return a
			}
		}
		return ""
	}
	return used(d.root)
}

// expected returns a copy of the current tree with edit applied to the copy of the mapping at
// parent: the values a byte edit of that mapping must give.
func (d *Document) expected(parent Path, edit func(m *yaml.Node)) (*yaml.Node, error) {
	c := cloneTree(d.root, map[*yaml.Node]*yaml.Node{})
	loc, err := d.locateIn(c, parent)
	if err != nil {
		return nil, err
	}
	edit(loc.node)
	return c, nil
}

// commit applies the pending Set edits to the body and re-parses it, so that byte edits see the
// offsets Write would give.
func (d *Document) commit() error {
	if len(d.reps)+len(d.groups) == 0 {
		return nil
	}
	ps, err := d.pendingPatches()
	if err != nil {
		return err
	}
	body, err := applyPatches(d.body, ps)
	if err != nil {
		return err
	}
	return d.rebuild(body, d.root)
}

// committed returns d when it has no pending edits, else a parsed copy of what Write gives.
func (d *Document) committed() (*Document, error) {
	if len(d.reps)+len(d.groups) == 0 {
		return d, nil
	}
	out, err := d.Write()
	if err != nil {
		return nil, err
	}
	return Parse(out)
}

// rebuild re-parses the document with body as its body and checks that its values equal those of
// the tree want. On success d is the re-parsed document and keeps a header passed to SetHeader;
// on error d is unchanged.
func (d *Document) rebuild(body []byte, want *yaml.Node) error {
	var src bytes.Buffer
	if d.bom {
		src.WriteString(utf8BOM)
	}
	src.Write(d.headerRaw)
	src.Write(body)
	src.Write(d.tail)
	nd, err := Parse(src.Bytes())
	if err != nil {
		return fmt.Errorf("%w: output does not parse: %v", ErrPatchVerification, err)
	}
	if !bytes.Equal(nd.headerRaw, d.headerRaw) || !bytes.Equal(nd.tail, d.tail) {
		return fmt.Errorf("%w: the edit moved the header or the trailing markers", ErrPatchVerification)
	}
	got, err := decodeValue(nd.root)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPatchVerification, err)
	}
	wantValue, err := decodeValue(want)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPatchVerification, err)
	}
	// A document left without keys is empty, which decodes to nil.
	if m, ok := wantValue.(map[string]any); ok && len(m) == 0 && got == nil {
		got = wantValue
	}
	if !equalValue(got, wantValue) {
		return fmt.Errorf("%w: written values differ from the edited tree", ErrPatchVerification)
	}
	header, set := d.header, d.headerSet
	*d = *nd
	if set {
		d.header, d.headerSet = header, true
	}
	return nil
}

// atomic writes pending edits, then runs edit and restores d when it fails, so a failed edit
// leaves no partial change. The tree is deep-copied because Set, which edit may call, edits it
// in place.
func (d *Document) atomic(edit func() error) error {
	if err := d.commit(); err != nil {
		return err
	}
	saved := *d
	saved.root = cloneTree(d.root, map[*yaml.Node]*yaml.Node{})
	// commit left no pending edits, but the maps may still exist and be shared with d.
	saved.reps, saved.groups = nil, nil
	if err := edit(); err != nil {
		*d = saved
		return err
	}
	return nil
}

// PairSpan returns the bytes of the pair at p as Write would give them: from the start of the key
// line through the line break after the value, or the `key: value` entry in a flow mapping.
// ok is false when p names no pair that is written in the file.
func PairSpan(d *Document, p Path) ([]byte, bool) {
	c, err := d.committed()
	if err != nil {
		return nil, false
	}
	ps, err := c.findPair(p)
	if err != nil {
		return nil, false
	}
	return bytes.Clone(c.body[ps.start:ps.end]), true
}

// DuplicateKeys returns, in document order, the paths whose mapping holds their key more than once.
// Duplicates below a shadowed pair are not listed, as Skipped does not enter it.
func DuplicateKeys(d *Document) []Path {
	var out []Path
	seen := map[string]bool{}
	walkPairs(d, func(Path, *yaml.Node, int) {}, func(s SkippedPair) {
		if s.Reason != SkipShadowed || s.Key.Kind != yaml.ScalarNode {
			return
		}
		p := append(slices.Clone(s.Parent), Key(s.Key.Value))
		if k := p.String(); !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	})
	return out
}
