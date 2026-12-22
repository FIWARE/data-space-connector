package export

import (
	"bytes"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// DiffOp is what a diff line does.
type DiffOp string

// The DiffOps: a line both files share, one only the old file has, one only the new file has.
const (
	DiffEqual  DiffOp = "equal"
	DiffDelete DiffOp = "delete"
	DiffInsert DiffOp = "insert"
)

// DiffLine is one line of the old-to-new diff. Lines are 1-based file lines, 0 in the file that lacks the line; Owned is
// set when the line lies in a marker run, label and marker lines included, of the file it comes from.
type DiffLine struct {
	Op      DiffOp `json:"op"`
	Text    string `json:"text"`
	OldLine int    `json:"oldLine"`
	NewLine int    `json:"newLine"`
	Owned   bool   `json:"owned"`
}

// Diff is the line diff from before to after, for Review's YAML pane. Text has no line break. It trims the common
// prefix and suffix, then bisects with Myers' linear-space middle snake, so memory stays O(lines) and time O(lines·edits).
func Diff(before, after []byte) []DiffLine {
	a, b := splitLines(before), splitLines(after)
	ownedOld, ownedNew := ownedLines(before, len(a)), ownedLines(after, len(b))
	d := differ{a: a, b: b}
	d.compare(0, len(a), 0, len(b))
	var out []DiffLine
	i, j := 0, 0
	emit := func(toA, toB int) {
		for ; j < toB; j++ {
			out = append(out, DiffLine{Op: DiffInsert, Text: b[j], NewLine: j + 1, Owned: ownedNew[j]})
		}
		for ; i < toA; i++ {
			out = append(out, DiffLine{Op: DiffDelete, Text: a[i], OldLine: i + 1, Owned: ownedOld[i]})
		}
	}
	for _, m := range d.matches {
		emit(m[0], m[1])
		out = append(out, DiffLine{Op: DiffEqual, Text: b[j], OldLine: i + 1, NewLine: j + 1, Owned: ownedNew[j]})
		i, j = i+1, j+1
	}
	emit(len(a), len(b))
	return out
}

// differ collects the matched line pairs of a and b, in order.
type differ struct {
	a, b    []string
	matches [][2]int
}

// compare matches the lines of a[aLo:aHi] against b[bLo:bHi].
func (d *differ) compare(aLo, aHi, bLo, bHi int) {
	for aLo < aHi && bLo < bHi && d.a[aLo] == d.b[bLo] {
		d.matches = append(d.matches, [2]int{aLo, bLo})
		aLo, bLo = aLo+1, bLo+1
	}
	suffix := 0
	for aLo < aHi && bLo < bHi && d.a[aHi-1] == d.b[bHi-1] {
		aHi, bHi, suffix = aHi-1, bHi-1, suffix+1
	}
	if aLo < aHi && bLo < bHi {
		x, y, ok := bisect(d.a[aLo:aHi], d.b[bLo:bHi])
		// A split at either corner would recurse on the same range; such a core has no common line worth finding.
		if ok && (x > 0 || y > 0) && (x < aHi-aLo || y < bHi-bLo) {
			d.compare(aLo, aLo+x, bLo, bLo+y)
			d.compare(aLo+x, aHi, bLo+y, bHi)
		}
	}
	for k := range suffix {
		d.matches = append(d.matches, [2]int{aHi + k, bHi + k})
	}
}

// bisect finds the middle snake of a and b (Myers 1986, § 4b) and returns the point to split them at; ok is false when
// the forward and reverse paths never meet. Only two diagonal vectors are kept, so memory is O(len(a)+len(b)).
func bisect(a, b []string) (x, y int, ok bool) {
	n, m := len(a), len(b)
	maxD := (n + m + 1) / 2
	off := maxD + 1
	v1, v2 := make([]int, 2*off+1), make([]int, 2*off+1)
	for i := range v1 {
		v1[i], v2[i] = -1, -1
	}
	v1[off+1], v2[off+1] = 0, 0
	delta := n - m
	// With an odd delta the paths meet on a forward step, else on a reverse one.
	front := delta%2 != 0
	// Diagonals that ran off the grid are skipped from then on.
	k1Start, k1End, k2Start, k2End := 0, 0, 0, 0
	for d := 0; d <= maxD; d++ {
		for k1 := -d + k1Start; k1 <= d-k1End; k1 += 2 {
			i := off + k1
			var x1 int
			if k1 == -d || (k1 != d && v1[i-1] < v1[i+1]) {
				x1 = v1[i+1]
			} else {
				x1 = v1[i-1] + 1
			}
			y1 := x1 - k1
			for x1 < n && y1 < m && a[x1] == b[y1] {
				x1, y1 = x1+1, y1+1
			}
			v1[i] = x1
			switch {
			case x1 > n:
				k1End += 2
			case y1 > m:
				k1Start += 2
			case front:
				if j := off + delta - k1; j >= 0 && j < len(v2) && v2[j] != -1 && x1 >= n-v2[j] {
					return x1, y1, true
				}
			}
		}
		for k2 := -d + k2Start; k2 <= d-k2End; k2 += 2 {
			i := off + k2
			var x2 int
			if k2 == -d || (k2 != d && v2[i-1] < v2[i+1]) {
				x2 = v2[i+1]
			} else {
				x2 = v2[i-1] + 1
			}
			y2 := x2 - k2
			for x2 < n && y2 < m && a[n-x2-1] == b[m-y2-1] {
				x2, y2 = x2+1, y2+1
			}
			v2[i] = x2
			switch {
			case x2 > n:
				k2End += 2
			case y2 > m:
				k2Start += 2
			case !front:
				if j := off + delta - k2; j >= 0 && j < len(v1) && v1[j] != -1 {
					x1 := v1[j]
					if x1 >= n-x2 {
						return x1, x1 - (j - off), true
					}
				}
			}
		}
	}
	return 0, 0, false
}

// splitLines splits src into lines without their line breaks; a final line break starts no extra line.
func splitLines(src []byte) []string {
	if len(src) == 0 {
		return nil
	}
	lines := bytes.Split(bytes.TrimSuffix(src, []byte("\n")), []byte("\n"))
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = string(bytes.TrimSuffix(l, []byte("\r")))
	}
	return out
}

// LineRange is a run of 1-based file lines, both ends included.
type LineRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// OwnedRanges are the line ranges of src that lie in a marker run, as Diff marks them Owned; nil without any.
func OwnedRanges(src []byte) []LineRange {
	var out []LineRange
	for i, owned := range ownedLines(src, len(splitLines(src))) {
		switch {
		case !owned:
		case len(out) > 0 && out[len(out)-1].End == i:
			out[len(out)-1].End = i + 1
		default:
			out = append(out, LineRange{Start: i + 1, End: i + 1})
		}
	}
	return out
}

// ownedLines marks, per 0-based line of src (n lines), whether it lies in a marker run: from the tool lines above the
// marker through the end of the last scope pair. All false when src does not parse or has no header.
func ownedLines(src []byte, n int) []bool {
	owned := make([]bool, n)
	d, err := roundtrip.Parse(src)
	if err != nil {
		return owned
	}
	lines := splitLines(src)
	for _, m := range d.OwnedMarkers() {
		start := m.Line
		for start > 1 && bytes.HasPrefix(bytes.TrimSpace([]byte(lines[start-2])), []byte(toolLinePrefix)) {
			start--
		}
		end := m.Line
		if len(m.Scope) > 0 {
			last := m.Scope[len(m.Scope)-1]
			span, ok := roundtrip.PairSpan(d, last)
			if ok {
				end = d.KeyLine(last) + max(bytes.Count(span, []byte("\n")), 1) - 1
			}
		}
		for l := start; l <= min(end, n); l++ {
			owned[l-1] = true
		}
	}
	return owned
}
