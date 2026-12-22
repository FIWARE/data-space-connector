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

// Diff is the line diff from before to after (longest common subsequence), for Review's YAML pane. Text has no line break.
func Diff(before, after []byte) []DiffLine {
	a, b := splitLines(before), splitLines(after)
	ownedOld, ownedNew := ownedLines(before, len(a)), ownedLines(after, len(b))
	// lcs[i][j] is the common subsequence length of a[i:] and b[j:].
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []DiffLine
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, DiffLine{Op: DiffEqual, Text: b[j], OldLine: i + 1, NewLine: j + 1, Owned: ownedNew[j]})
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			out = append(out, DiffLine{Op: DiffInsert, Text: b[j], NewLine: j + 1, Owned: ownedNew[j]})
			j++
		default:
			out = append(out, DiffLine{Op: DiffDelete, Text: a[i], OldLine: i + 1, Owned: ownedOld[i]})
			i++
		}
	}
	return out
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
