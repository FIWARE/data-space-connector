package roundtrip

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"
)

// emptyMapping is written after its key when a block mapping loses its last pair, so the key
// keeps a mapping rather than turning null.
const emptyMapping = " {}"

// Delete removes the pair at p as a byte patch: in a block mapping its key line through the end of
// its value, with the comment lines directly above the key and those below the value indented past
// it; in a flow mapping the entry and its separator. Every duplicate of the key goes. A nested
// block mapping that loses its last pair becomes `{}`; the root becomes an empty document. Pending
// Set edits are written first; the result is re-parsed and checked, and on error d is unchanged.
// Errors: ErrInvalidPath (root or list element), ErrNotFound, ErrAliasPath, ErrMergeKey,
// ErrAnchorInUse, ErrUnsupportedScalar, ErrPatchVerification.
func (d *Document) Delete(p Path) error {
	return d.atomic(func() error {
		ps, err := d.findPair(p)
		if err != nil {
			return err
		}
		for {
			if a := d.usedAnchorIn(ps.key, ps.value); a != "" {
				return fmt.Errorf("%w: %s defines &%s", ErrAnchorInUse, p, a)
			}
			if err := d.deletePair(p, ps); err != nil {
				return err
			}
			// The shadowed duplicates surface one by one; an inherited value is not in the file.
			ps, err = d.findPair(p)
			if errors.Is(err, ErrNotFound) || errors.Is(err, ErrMergeKey) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	})
}

// DeletesComments reports whether Delete(p) would take a comment line the marker writer does not own
// with it: a user line of the key's head comment, a comment line below the value, or a line comment.
// A comment line inside a nested block scalar counts too, so the answer errs towards true.
// Errors: those of locating p, as Delete.
func (d *Document) DeletesComments(p Path) (bool, error) {
	ps, err := d.findPair(p)
	if err != nil {
		return false, err
	}
	if hasLineComment(ps.key) || hasLineComment(ps.value) {
		return true, nil
	}
	if ps.ctx.flow {
		return false, nil
	}
	_, head := d.headLines(ps)
	if slices.ContainsFunc(head, func(t toolText) bool { return t.kind == notTool && isCommentLine(t.raw) }) {
		return true, nil
	}
	if blockScalar(ps.value) {
		return false, nil
	}
	end, err := d.subtreeEnd(ps.value, ps.ctx)
	if err != nil {
		return false, fmt.Errorf("%s: %w", p, err)
	}
	for off := lineAfter(d.body, ps.start); off < end; off = lineAfter(d.body, off) {
		if isCommentLine(lineText(d.body, off)) {
			return true, nil
		}
	}
	return false, nil
}

// hasLineComment reports whether n or a node below it carries a line comment; aliases are not followed.
func hasLineComment(n *yaml.Node) bool {
	return n.LineComment != "" || slices.ContainsFunc(n.Content, hasLineComment)
}

// isCommentLine reports whether line holds only a comment.
func isCommentLine(line []byte) bool {
	t := bytes.TrimLeft(line, " \t")
	return len(t) > 0 && t[0] == commentStart
}

// deletePair removes the one pair ps at p.
func (d *Document) deletePair(p Path, ps pairSpan) error {
	var patches []*patch
	var err error
	if ps.ctx.flow {
		patches, err = d.flowRemoval(ps)
	} else {
		patches, err = d.blockRemoval(p, ps)
	}
	if err != nil {
		return err
	}
	want, err := d.expected(p[:len(p)-1], func(m *yaml.Node) {
		m.Content = append(m.Content[:ps.index:ps.index], m.Content[ps.index+2:]...)
	})
	if err != nil {
		return err
	}
	body, err := applyPatches(d.body, patches)
	if err != nil {
		return err
	}
	return d.rebuild(body, want)
}

// blockRemoval removes the block pair ps with its head comment. When a blank line precedes it, the
// blank lines after it go too, so no double gap is left.
func (d *Document) blockRemoval(p Path, ps pairSpan) ([]*patch, error) {
	if !ps.ownLine {
		return nil, fmt.Errorf("%w: %s: the key shares its line with an indicator", ErrUnsupportedScalar, p)
	}
	start := d.headStart(ps)
	end, err := d.subtreeEnd(ps.value, ps.ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if start == 0 || isBlankLine(d.body, lineStart(d.body, start-1)) {
		for end < len(d.body) && isBlankLine(d.body, end) {
			end = lineAfter(d.body, end)
		}
	}
	// At an EOF without a line break the gap above goes too, so the file still ends without one.
	for d.openEnd(end) && start > 0 && isBlankLine(d.body, lineStart(d.body, start-1)) {
		start = lineStart(d.body, start-1)
	}
	rm := d.removeLines(start, end)
	if len(ps.parent.Content) > 2 || ps.parent == d.root.Content[0] {
		return []*patch{rm}, nil
	}
	point, err := d.emptyPoint(ps)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return combine(&patch{start: point, end: point, text: []byte(emptyMapping)}, rm), nil
}

// emptyPoint returns where `{}` goes for ps's parent: after the parent's `:` or `-` and its
// anchor and tag tokens.
func (d *Document) emptyPoint(ps pairSpan) (int, error) {
	var mark int
	var err error
	if ps.parentKey != nil {
		mark, err = d.afterColon(ps.parentKey, leafCtx{})
	} else {
		mark, err = d.afterDash(ps.parent)
	}
	if err != nil {
		return 0, err
	}
	point, _, _ := d.valuePoint(mark, leafCtx{})
	return point, nil
}

// flowRemoval removes the flow mapping entry ps with one separator: the one after it, or the one
// before it for the last entry. A lone entry leaves the brackets empty.
func (d *Document) flowRemoval(ps pairSpan) ([]*patch, error) {
	m, i := ps.parent, ps.index
	if len(m.Content) == 2 {
		open, end, err := d.flowExtent(m, ps.ctx)
		if err != nil {
			return nil, err
		}
		return []*patch{{start: open + 1, end: end - 1}}, nil
	}
	if i+2 < len(m.Content) {
		next := m.Content[i+2]
		off, ok := d.offset(next.Line, next.Column)
		if !ok {
			return nil, fmt.Errorf("%w: %d:%d: key position outside the body", ErrUnsupportedScalar, next.Line, next.Column)
		}
		return []*patch{{start: ps.keyOff, end: off}}, nil
	}
	prevEnd, err := d.lastEnd(m.Content[i-1], ps.ctx)
	if err != nil {
		return nil, err
	}
	return []*patch{{start: prevEnd, end: ps.end}}, nil
}

// isBlankLine reports whether the line at off holds only whitespace.
func isBlankLine(b []byte, off int) bool {
	for _, ch := range lineText(b, off) {
		if !isBlank(ch) {
			return false
		}
	}
	return true
}
