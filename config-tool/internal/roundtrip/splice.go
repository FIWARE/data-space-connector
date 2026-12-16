package roundtrip

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// placeholder is the value a missing key is first inserted with through Set, which creates the
// parent mappings; the byte edit that follows replaces the whole pair.
const placeholder = "dsc-config-placeholder"

// Splice writes the bytes of the pair at p in from over the pair at p in d, re-indented to d's key
// column only. When d lacks the key, the pair is inserted after the nearest earlier sibling from
// has that d has too, else before the nearest later one, else at the end of the mapping, whose
// missing parents are created as Set does. Pending edits of both documents are written first; from
// is not changed. The result is re-parsed and checked, and on error d is unchanged.
// Errors: those of Delete and Set, and ErrFlowContext for a multi-line pair into a flow mapping.
func (d *Document) Splice(p Path, from *Document) error {
	f, err := from.committed()
	if err != nil {
		return err
	}
	fp, err := f.findPair(p)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	lines := pairLinesOf(f.body[fp.keyOff:fp.end])
	// A flow mapping takes the pair without its line comment, which would swallow the rest of the line.
	flowText := f.body[fp.keyOff:fp.valueEnd]
	fromCol := f.column(fp.keyOff)
	return d.atomic(func() error {
		if err := d.commit(); err != nil {
			return err
		}
		dp, err := d.findPair(p)
		if errors.Is(err, ErrNotFound) {
			var done bool
			if done, err = d.insertNear(p, fp, lines, fromCol); done || err != nil {
				return err
			}
			if dp, err = d.placeholderPair(p); err != nil {
				return err
			}
		}
		if err != nil {
			return err
		}
		if a := d.usedAnchorIn(dp.key, dp.value); a != "" {
			return fmt.Errorf("%w: %s defines &%s", ErrAnchorInUse, p, a)
		}
		text, err := d.placeLines(dp, lines, flowText, fromCol)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		want, err := d.expected(p[:len(p)-1], func(m *yaml.Node) {
			copies := map[*yaml.Node]*yaml.Node{}
			m.Content[dp.index] = cloneTree(fp.key, copies)
			m.Content[dp.index+1] = cloneTree(fp.value, copies)
		})
		if err != nil {
			return err
		}
		body, err := applyPatches(d.body, []*patch{{start: dp.keyOff, end: dp.end, text: []byte(text)}})
		if err != nil {
			return err
		}
		return d.rebuild(body, want)
	})
}

// placeholderPair inserts p with the placeholder value through Set and locates the new pair.
func (d *Document) placeholderPair(p Path) (pairSpan, error) {
	if err := d.Set(p, placeholder); err != nil {
		return pairSpan{}, err
	}
	if err := d.commit(); err != nil {
		return pairSpan{}, err
	}
	return d.findPair(p)
}

// insertNear inserts the block pair fp next to a sibling d shares with fp's mapping. It reports
// false, changing nothing, when d's mapping is missing, empty, flow style or shares no sibling.
func (d *Document) insertNear(p Path, fp pairSpan, lines []string, fromCol int) (bool, error) {
	if isEmptyDoc(d.root) {
		return false, nil
	}
	parent := p[:len(p)-1]
	loc, err := d.locateIn(d.root, parent)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	m := loc.node
	if m.Kind != yaml.MappingNode || len(m.Content) == 0 || m.Style&yaml.FlowStyle != 0 || loc.ctx.flow {
		return false, nil
	}
	off, col, ok := d.siblingPoint(parent, m, fp)
	if !ok {
		return false, nil
	}
	shifted, err := shiftLines(lines[1:], col-fromCol)
	if err != nil {
		return false, fmt.Errorf("%s: %w", p, err)
	}
	text := d.joinLines(append([]string{strings.Repeat(" ", col) + lines[0]}, shifted...), off, off)
	want, err := d.expected(parent, func(m *yaml.Node) {
		copies := map[*yaml.Node]*yaml.Node{}
		m.Content = append(m.Content, cloneTree(fp.key, copies), cloneTree(fp.value, copies))
	})
	if err != nil {
		return false, err
	}
	body, err := applyPatches(d.body, []*patch{{start: off, end: off, text: []byte(text)}})
	if err != nil {
		return false, err
	}
	return true, d.rebuild(body, want)
}

// siblingPoint returns where fp goes in d's block mapping m at parent, and the column of m's keys:
// after the subtree of the nearest earlier sibling of fp that m holds, else before the head
// comment of the nearest later one.
func (d *Document) siblingPoint(parent Path, m *yaml.Node, fp pairSpan) (int, int, bool) {
	siblings := fp.parent.Content
	for j := fp.index - 2; j >= 0; j -= 2 {
		key, value := liveSibling(m, siblings[j])
		if key == nil {
			continue
		}
		end, err := d.subtreeEnd(value, leafCtx{owner: key.Column - 1})
		if err != nil {
			return 0, 0, false
		}
		return end, key.Column - 1, true
	}
	for j := fp.index + 2; j < len(siblings); j += 2 {
		key, _ := liveSibling(m, siblings[j])
		if key == nil {
			continue
		}
		ps, err := d.findPair(append(parent[:len(parent):len(parent)], Key(key.Value)))
		if err != nil || !ps.ownLine {
			return 0, 0, false
		}
		return d.headStart(ps), key.Column - 1, true
	}
	return 0, 0, false
}

// liveSibling returns the pair of m whose key equals the scalar key k, nil for none or a merge key.
func liveSibling(m, k *yaml.Node) (key, value *yaml.Node) {
	if k.Kind != yaml.ScalarNode || k.Tag == mergeTag {
		return nil, nil
	}
	key, value = child(m, Key(k.Value))
	if key == nil || key.Tag == mergeTag {
		return nil, nil
	}
	return key, value
}

// placeLines renders lines, a pair whose key was at column fromCol, over the pair dp: from dp's key
// token to the end of its span, keeping dp's line break. A flow dp takes flowText, which must be one line.
func (d *Document) placeLines(dp pairSpan, lines []string, flowText []byte, fromCol int) (string, error) {
	if dp.ctx.flow {
		if bytes.ContainsAny(flowText, "\r\n") {
			return "", ErrFlowContext
		}
		return string(flowText), nil
	}
	shifted, err := shiftLines(lines[1:], d.column(dp.keyOff)-fromCol)
	if err != nil {
		return "", err
	}
	return strings.Join(append(lines[:1:1], shifted...), d.eol) + d.spanEnd(dp), nil
}

// spanEnd is the line break that ends the block pair dp's span: none at an EOF without one.
func (d *Document) spanEnd(dp pairSpan) string {
	if dp.end > 0 && d.body[dp.end-1] == '\n' {
		return d.eol
	}
	return ""
}

// pairLinesOf splits a pair's text into lines without line breaks, dropping the final break.
func pairLinesOf(text []byte) []string {
	text = bytes.TrimSuffix(bytes.TrimSuffix(text, []byte(lineFeed)), []byte("\r"))
	lines := strings.Split(string(text), lineFeed)
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

// shiftLines moves every line by shift columns. A whitespace-only line gains nothing and loses at
// most its spaces; another line with too little indentation to move left gives ErrUnsupportedScalar.
func shiftLines(lines []string, shift int) ([]string, error) {
	out := make([]string, len(lines))
	for i, l := range lines {
		switch n := leadingSpaces([]byte(l)); {
		case strings.TrimSpace(l) == "" && shift >= 0:
			out[i] = l
		case strings.TrimSpace(l) == "":
			out[i] = l[min(n, -shift):]
		case shift >= 0:
			out[i] = strings.Repeat(" ", shift) + l
		case n >= -shift:
			out[i] = l[-shift:]
		default:
			return nil, fmt.Errorf("%w: line %q cannot move %d columns left", ErrUnsupportedScalar, l, -shift)
		}
	}
	return out, nil
}
