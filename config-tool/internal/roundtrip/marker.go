package roundtrip

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

const (
	// MarkerPrefix starts an owned marker line: `# dsc-config:owned <id>[,<id>...]`.
	MarkerPrefix = "# dsc-config:owned "
	// MarkerLabelPrefix starts the label line the writer puts directly above its marker (ADR 0051).
	MarkerLabelPrefix = "# dsc-config:group "
	// MarkerEndPrefix is the terminator line that ends a marker's scope above a key it must not own.
	MarkerEndPrefix = "# dsc-config:end"

	markerIDSep = ","
)

// OwnedMarker is an owned marker and the keys in its scope (ADR 0024).
// Path is the marked key; Scope is Path followed by the sibling keys it also owns, each with its
// subtree. Line is the marker's file line.
type OwnedMarker struct {
	Path      Path
	Line      int
	AnswerIDs []string
	Scope     []Path
}

// OwnedMarkers returns the file's owned markers in document order, nil when the file has no
// generated header. Markers count only in the head comment of a block mapping key that is
// reached through mappings alone; markers on sequence items, in flow collections or in line and
// foot comments are ignored.
func (d *Document) OwnedMarkers() []OwnedMarker {
	root := d.src
	if root == nil {
		root = d.root
	}
	if !d.hasHeader() {
		return nil
	}
	return d.markers(root)
}

// markers returns the markers below the document node root whether or not the file has a header.
func (d *Document) markers(root *yaml.Node) []OwnedMarker {
	if len(root.Content) == 0 {
		return nil
	}
	var markers []OwnedMarker
	d.collectMarkers(nil, root.Content[0], 0, &markers)
	return markers
}

// OwnedBy returns the marker whose scope covers p; the innermost one when markers nest.
func OwnedBy(markers []OwnedMarker, p Path) (OwnedMarker, bool) {
	var best OwnedMarker
	depth := -1
	for _, m := range markers {
		for _, s := range m.Scope {
			if len(s) > depth && len(s) <= len(p) && slices.Equal(s, p[:len(s)]) {
				best, depth = m, len(s)
			}
		}
	}
	return best, depth >= 0
}

// collectMarkers appends the markers of the block mapping m at p and of the block mappings below
// it. start is the offset of the first line that may hold the first key's head comment.
func (d *Document) collectMarkers(p Path, m *yaml.Node, start int, markers *[]OwnedMarker) {
	if m.Kind != yaml.MappingNode || m.Style&yaml.FlowStyle != 0 {
		return
	}
	live := livePairs(m)
	// gapStart is where the lines between the previous pair and this key begin, -1 when the
	// previous value's end could not be placed: then no marker or scope crosses the gap.
	gapStart := start
	open := -1
	for i := range live {
		key, value := m.Content[2*i], m.Content[2*i+1]
		// A shadowed or non-scalar key is a sibling for the scope rule but is never owned itself.
		var path Path
		if key.Kind == yaml.ScalarNode {
			path = append(p[:len(p):len(p)], Key(key.Value))
		}
		owned := live[i] && path != nil
		keyStart := d.lineStarts[key.Line-1]
		head, blank := d.gapLines(gapStart, keyStart)
		switch {
		case gapStart < 0 || blank || len(head) > 0:
			open = -1
		case open >= 0 && owned:
			(*markers)[open].Scope = append((*markers)[open].Scope, path)
		}
		if ids, line, ok := d.findMarker(head); ok {
			mk := OwnedMarker{Path: path, Line: d.FileLine(line), AnswerIDs: ids}
			if owned {
				mk.Scope = []Path{path}
			}
			*markers = append(*markers, mk)
			open = len(*markers) - 1
		}
		if owned && key.Tag != mergeTag {
			d.collectMarkers(path, value, lineAfter(d.body, keyStart), markers)
		}
		if i < len(live)-1 {
			end, err := d.subtreeEnd(value, leafCtx{owner: key.Column - 1})
			gapStart = end
			if err != nil {
				gapStart = -1
			}
		}
	}
}

// gapLines returns the offsets of the comment lines directly above the key line at keyStart
// (its head comment, top first) and whether a blank line lies in [start, keyStart).
func (d *Document) gapLines(start, keyStart int) ([]int, bool) {
	if start < 0 {
		return nil, false
	}
	var lines []int
	blank := false
	for off := start; off < keyStart; off = lineAfter(d.body, off) {
		t := bytes.TrimLeft(lineText(d.body, off), " \t")
		switch {
		case len(t) == 0:
			blank, lines = true, nil
		case t[0] == commentStart:
			lines = append(lines, off)
		default:
			lines = nil
		}
	}
	return lines, blank
}

// findMarker parses the marker nearest the key among the head comment lines at offsets head.
// It returns the answer ids and the marker's body line; ok is false when there is none.
func (d *Document) findMarker(head []int) ([]string, int, bool) {
	for _, off := range slices.Backward(head) {
		text := strings.TrimSpace(string(lineText(d.body, off)))
		rest, ok := strings.CutPrefix(text, MarkerPrefix)
		if !ok {
			continue
		}
		var ids []string
		for _, id := range strings.Split(rest, markerIDSep) {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			return ids, d.lineAt(off), true
		}
	}
	return nil, 0, false
}

// toolLine is the kind of a comment line the marker writer owns; notTool is any other line.
type toolLine int

const (
	notTool toolLine = iota
	labelLine
	markerLine
	endLine
)

// toolKinds maps each tool line prefix to its kind; a line is a tool line when its trimmed text is
// the prefix without its trailing space, or starts with that plus a space.
var toolKinds = []struct {
	prefix string
	kind   toolLine
}{{MarkerLabelPrefix, labelLine}, {MarkerPrefix, markerLine}, {MarkerEndPrefix, endLine}}

func toolLineOf(text []byte) toolLine {
	t := strings.TrimSpace(string(text))
	for _, k := range toolKinds {
		base := strings.TrimSpace(k.prefix)
		if t == base || strings.HasPrefix(t, base+" ") {
			return k.kind
		}
	}
	return notTool
}

// toolText is one tool line: its kind and its bytes, line break included.
type toolText struct {
	kind toolLine
	raw  []byte
}

// SetMarker writes the label line and the marker for ids directly above the block mapping key at p,
// replacing any label and marker lines already there; a terminator above them stays. ids are written
// in the given order. Errors: ErrInvalidMarker, ErrMarkerPosition, ErrNotFound, ErrAliasPath, ErrMergeKey.
func (d *Document) SetMarker(p Path, label string, ids []string) error {
	if strings.TrimSpace(label) == "" || strings.ContainsAny(label, yamlLineBreaks) || len(ids) == 0 {
		return fmt.Errorf("%w: label %q, ids %q", ErrInvalidMarker, label, ids)
	}
	for _, id := range ids {
		if id == "" || strings.Contains(id, markerIDSep) || strings.IndexFunc(id, unicode.IsSpace) >= 0 {
			return fmt.Errorf("%w: id %q", ErrInvalidMarker, id)
		}
	}
	return d.editToolLines(p, func(old []toolText, line func(string) toolText) []toolText {
		out := keepKind(old, endLine)
		return append(out, line(MarkerLabelPrefix+label), line(MarkerPrefix+strings.Join(ids, markerIDSep)))
	}, func() error {
		for _, m := range d.markers(d.root) {
			if slices.Equal(m.Path, p) && slices.Equal(m.AnswerIDs, ids) {
				return nil
			}
		}
		return fmt.Errorf("%w: %s: the marker would not be read back", ErrMarkerPosition, p)
	})
}

// DeleteMarker removes the label and marker lines directly above the key at p; a terminator stays.
// Without them it changes nothing. Errors: ErrMarkerPosition, ErrNotFound, ErrAliasPath, ErrMergeKey.
func (d *Document) DeleteMarker(p Path) error {
	return d.editToolLines(p, func(old []toolText, _ func(string) toolText) []toolText {
		return keepKind(old, endLine)
	}, nil)
}

// SetScopeEnd writes the terminator line above the key at p and any label and marker of its own,
// so no marker scope above runs on into p. Errors: as DeleteMarker.
func (d *Document) SetScopeEnd(p Path) error {
	return d.editToolLines(p, func(old []toolText, line func(string) toolText) []toolText {
		if slices.ContainsFunc(old, func(t toolText) bool { return t.kind == endLine }) {
			return old
		}
		return append([]toolText{line(MarkerEndPrefix)}, old...)
	}, nil)
}

// DeleteScopeEnd removes the terminator lines directly above the key at p. Errors: as DeleteMarker.
func (d *Document) DeleteScopeEnd(p Path) error {
	return d.editToolLines(p, func(old []toolText, _ func(string) toolText) []toolText {
		return slices.DeleteFunc(old, func(t toolText) bool { return t.kind == endLine })
	}, nil)
}

// keepKind returns the lines of ts of kind k.
func keepKind(ts []toolText, k toolLine) []toolText {
	var out []toolText
	for _, t := range ts {
		if t.kind == k {
			out = append(out, t)
		}
	}
	return out
}

// editToolLines replaces the contiguous tool lines directly above the key at p with edit's result,
// as one byte patch; user comments above them are never part of the run. line renders a new line at
// the key's indentation with the key line's line break. check, when set, runs on the edited document;
// on any error d is unchanged.
func (d *Document) editToolLines(p Path, edit func(old []toolText, line func(string) toolText) []toolText, check func() error) error {
	return d.atomic(func() error {
		ps, err := d.markerPair(p)
		if err != nil {
			return err
		}
		indent, eol := d.body[ps.start:ps.keyOff], d.lineBreak(ps.start)
		line := func(text string) toolText {
			raw := append(append(slices.Clone(indent), text...), eol...)
			return toolText{kind: toolLineOf([]byte(text)), raw: raw}
		}
		start, old := d.toolLinesAbove(ps)
		var text []byte
		for _, t := range edit(old, line) {
			text = append(text, t.raw...)
		}
		if bytes.Equal(text, d.body[start:ps.start]) {
			return nil
		}
		body, err := applyPatches(d.body, []*patch{{start: start, end: ps.start, text: text}})
		if err != nil {
			return err
		}
		if err := d.rebuild(body, d.root); err != nil {
			return err
		}
		if check != nil {
			return check()
		}
		return nil
	})
}

// markerPair locates the key at p and refuses one OwnedMarkers never reads a marker from: a path
// through a sequence item, a key in a flow collection, or a key that shares its line.
func (d *Document) markerPair(p Path) (pairSpan, error) {
	for _, s := range p {
		if _, ok := s.Key(); !ok {
			return pairSpan{}, fmt.Errorf("%w: %s runs through a sequence item", ErrMarkerPosition, p)
		}
	}
	ps, err := d.findPair(p)
	if err != nil {
		return pairSpan{}, err
	}
	if ps.ctx.flow || !ps.ownLine {
		return pairSpan{}, fmt.Errorf("%w: %s is not a block mapping key on its own line", ErrMarkerPosition, p)
	}
	return ps, nil
}

// toolLinesAbove returns where the tool lines directly above the block pair ps begin, and those
// lines top first; without any, ps.start and nil.
func (d *Document) toolLinesAbove(ps pairSpan) (int, []toolText) {
	var offs []int
	for off := d.headStart(ps); off < ps.start; off = lineAfter(d.body, off) {
		offs = append(offs, off)
	}
	i := len(offs)
	for i > 0 && toolLineOf(lineText(d.body, offs[i-1])) != notTool {
		i--
	}
	start, lines := ps.start, make([]toolText, 0, len(offs)-i)
	for j, off := range offs[i:] {
		if j == 0 {
			start = off
		}
		lines = append(lines, toolText{kind: toolLineOf(lineText(d.body, off)), raw: d.body[off:lineAfter(d.body, off)]})
	}
	return start, lines
}

// lineBreak returns the line break that ends the body line starting at off, or the document's when
// that line is the last and has none.
func (d *Document) lineBreak(off int) string {
	end := lineAfter(d.body, off)
	switch {
	case end == off || d.body[end-1] != '\n':
		return d.eol
	case end-2 >= off && d.body[end-2] == '\r':
		return crlf
	}
	return lineFeed
}
