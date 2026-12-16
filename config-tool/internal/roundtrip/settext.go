package roundtrip

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// valueText is YAML text a user typed for one value, parsed and split into lines.
type valueText struct {
	node *yaml.Node
	// lines are the text's lines without line breaks, leading blank lines dropped, and trailing ones
	// too unless they are content (of a block scalar with keep chomping, `|+`).
	lines []string
}

// block reports whether the text is a non-empty block collection, which goes below the key.
func (v valueText) block() bool {
	n := v.node
	return (n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode) && n.Style&yaml.FlowStyle == 0 && len(n.Content) > 0
}

// SetText writes value, YAML text a user typed, as the value at p. A one-line scalar or flow
// collection goes on the key line; anything else goes below the key, every line moved to the
// key's child column and written with the document's line separator, and nothing else changed.
// A comment on the key line stays, unless it sits inside a multi-line flow value, which the new
// value replaces. A missing key is inserted as Set does, with its parent mappings.
// Text equal to the current value's bytes makes no edit. Pending edits are written first; the
// result is re-parsed and checked, and on error d is unchanged.
// Errors: ErrInvalidValue, ErrMultiDocument, ErrFlowContext, ErrAnchorInUse, and those of Set.
func (d *Document) SetText(p Path, value []byte) error {
	v, err := parseValueText(value)
	if err != nil {
		return err
	}
	return d.atomic(func() error {
		ps, err := d.findPair(p)
		created := false
		if errors.Is(err, ErrNotFound) {
			ps, err = d.placeholderPair(p)
			created = true
		}
		if err != nil {
			return err
		}
		if a := d.usedAnchorIn(ps.value); a != "" {
			return fmt.Errorf("%w: %s defines &%s", ErrAnchorInUse, p, a)
		}
		text, err := d.renderText(ps, v, created)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if bytes.Equal(text, d.body[ps.keyOff:ps.end]) {
			return nil
		}
		want, err := d.expected(p[:len(p)-1], func(m *yaml.Node) {
			m.Content[ps.index+1] = cloneTree(v.node, map[*yaml.Node]*yaml.Node{})
		})
		if err != nil {
			return err
		}
		body, err := applyPatches(d.body, []*patch{{start: ps.keyOff, end: ps.end, text: text}})
		if err != nil {
			return err
		}
		return d.rebuild(body, want)
	})
}

// parseValueText parses value as exactly one YAML node without document markers.
func parseValueText(value []byte) (valueText, error) {
	s := strings.ReplaceAll(strings.TrimPrefix(string(value), utf8BOM), crlf, lineFeed)
	lines := strings.Split(strings.TrimSuffix(s, lineFeed), lineFeed)
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	full := lines
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	node, err := decodeValueText(lines)
	if err != nil {
		return valueText{}, err
	}
	if len(full) > len(lines) {
		// Trailing blank lines are content of a `|+` scalar: keep them when dropping them changes the value.
		whole, err := decodeValueText(full)
		if err != nil {
			return valueText{}, err
		}
		if !reflect.DeepEqual(decodeAny(node), decodeAny(whole)) {
			node, lines = whole, full
		}
	}
	if hasIndentIndicator(node, lines) {
		// The indicator counts from the parent's column, which moves when the text goes below a key.
		return valueText{}, fmt.Errorf("%w: block scalar with an indentation indicator", ErrUnsupportedScalar)
	}
	for _, l := range lines {
		if (line{text: []byte(l)}).startsMarker() {
			return valueText{}, fmt.Errorf("%w: document marker %q", ErrInvalidValue, l)
		}
	}
	return valueText{node: node, lines: lines}, nil
}

// hasIndentIndicator reports whether n, parsed from lines, is a block scalar whose header holds an
// explicit indentation indicator (`|2`, `>-1`).
func hasIndentIndicator(n *yaml.Node, lines []string) bool {
	if !blockScalar(n) || n.Line < 1 || n.Line > len(lines) {
		return false
	}
	l := lines[n.Line-1]
	if n.Column-1 < len(l) {
		l = l[n.Column-1:]
	}
	i := strings.IndexAny(l, "|>")
	if i < 0 {
		return false
	}
	header, _, _ := strings.Cut(l[i+1:], " ")
	return strings.ContainsAny(header, "123456789")
}

// decodeValueText decodes lines as exactly one YAML document and returns its node.
func decodeValueText(lines []string) (*yaml.Node, error) {
	// The final line break is kept: in the file one follows the value, and a block scalar keeps it.
	dec := yaml.NewDecoder(strings.NewReader(strings.Join(lines, lineFeed) + lineFeed))
	var doc yaml.Node
	switch err := dec.Decode(&doc); {
	case err == io.EOF:
		return nil, fmt.Errorf("%w: no value", ErrInvalidValue)
	case err != nil:
		return nil, fmt.Errorf("%w: %v", ErrInvalidValue, err)
	}
	var next yaml.Node
	if err := dec.Decode(&next); err != io.EOF {
		return nil, ErrMultiDocument
	}
	return doc.Content[0], nil
}

// decodeAny decodes n into plain Go values, nil when it does not decode.
func decodeAny(n *yaml.Node) any {
	var v any
	if err := n.Decode(&v); err != nil {
		return nil
	}
	return v
}

// renderText renders v as the pair ps: ps's key token through its `:`, then the value, then ps's
// line break. created is set for a pair that only holds the placeholder, whose comment is not kept.
func (d *Document) renderText(ps pairSpan, v valueText, created bool) ([]byte, error) {
	mark, err := d.afterColon(ps.key, ps.ctx)
	if err != nil {
		return nil, err
	}
	head := string(d.body[ps.keyOff:mark])
	first := strings.TrimLeft(v.lines[0], " ")
	oneLine := len(v.lines) == 1 && !v.block()
	if ps.ctx.flow {
		if !oneLine {
			return nil, ErrFlowContext
		}
		return []byte(head + " " + first), nil
	}
	comment := ""
	if !created {
		comment = d.keyLineComment(ps, mark)
	}
	col := d.childColumn(ps, v.node, created)
	var out string
	switch {
	case oneLine:
		if commentIndex([]byte(first)) >= 0 {
			comment = ""
		}
		out = head + " " + first + comment
	case v.block():
		lines, err := shiftLines(v.lines, col-minIndent(v.lines))
		if err != nil {
			return nil, err
		}
		out = head + comment + d.eol + strings.Join(lines, d.eol)
	default:
		// A multi-line scalar or flow collection starts on the key line. Only a block scalar's header
		// may carry a comment; after the first line of any other value it would change the value.
		lines, err := shiftLines(v.lines[1:], col-minIndent(v.lines[1:]))
		if err != nil {
			return nil, err
		}
		if !blockScalar(v.node) || commentIndex([]byte(first)) >= 0 {
			comment = ""
		}
		out = head + " " + first + comment + d.eol + strings.Join(lines, d.eol)
	}
	return []byte(out + d.spanEnd(ps)), nil
}

// keyLineComment returns the comment that ends ps's key line, with the blanks before it, when the
// value's text on that line is only properties, a block scalar's header, or ends before it; else "".
func (d *Document) keyLineComment(ps pairSpan, mark int) string {
	lineEnd := mark + len(lineText(d.body, mark))
	from := mark
	n := ps.value
	blockCollection := (n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode) && n.Style&yaml.FlowStyle == 0 && len(n.Content) > 0
	if !blockCollection && !blockScalar(n) {
		end, err := d.lastEnd(n, ps.ctx)
		if err != nil || end > lineEnd {
			return ""
		}
		from = end
	}
	rest := d.body[from:lineEnd]
	i := commentIndex(rest)
	if i < 0 || (from > mark && len(bytes.TrimSpace(rest[:i])) > 0) {
		return ""
	}
	for i > 0 && isBlank(rest[i-1]) {
		i--
	}
	return string(rest[i:])
}

// childColumn returns the column the lines of node go to below ps's key: that of the value's own
// block entries when it has them, else one indent unit past the key, or the key's own column for
// a sequence in an indentless document.
func (d *Document) childColumn(ps pairSpan, node *yaml.Node, created bool) int {
	old := ps.value
	if !created && old.Kind == node.Kind && old.Style&yaml.FlowStyle == 0 && len(old.Content) > 0 {
		if old.Kind == yaml.SequenceNode {
			return d.dashColumn(old)
		}
		return old.Content[0].Column - 1
	}
	col, l := d.column(ps.keyOff), d.layout()
	if node.Kind == yaml.SequenceNode && l.indentless {
		return col
	}
	return col + l.unit
}

// minIndent returns the smallest indentation of the lines that are not blank, 0 when all are.
func minIndent(lines []string) int {
	least := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if n := leadingSpaces([]byte(l)); least < 0 || n < least {
			least = n
		}
	}
	return max(least, 0)
}

// blockScalar reports whether n is a literal or folded scalar, whose header ends the key line.
func blockScalar(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0
}
