package export

import (
	"bytes"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const (
	// diffSeed fixes the random inputs of TestDiffMinimal.
	diffSeed = 149
	// diffCases is how many random pairs TestDiffMinimal checks.
	diffCases = 500
	// diffMaxLines bounds each random file; diffAlphabet keeps lines repeating so the diffs are not trivial.
	diffMaxLines, diffAlphabet = 30, 4
	// diffMaxAlloc bounds what one Diff of the chart's values.yaml may allocate. The old full LCS table took ~176 MB.
	diffMaxAlloc = 32 << 20
	// diffEdits is how many lines TestDiffCost changes in the chart's values.yaml.
	diffEdits = 5
)

// TestDiffMinimal pins that Diff rebuilds both files and keeps as many equal lines as a longest common subsequence.
func TestDiffMinimal(t *testing.T) {
	r := rand.New(rand.NewPCG(diffSeed, diffSeed))
	random := func() []string {
		lines := make([]string, r.IntN(diffMaxLines+1))
		for i := range lines {
			lines[i] = string(rune('a' + r.IntN(diffAlphabet)))
		}
		return lines
	}
	for range diffCases {
		a, b := random(), random()
		got := Diff(joinLines(a), joinLines(b))
		var oldSide, newSide []string
		equal := 0
		for _, l := range got {
			if l.Op != DiffInsert {
				oldSide = append(oldSide, l.Text)
			}
			if l.Op != DiffDelete {
				newSide = append(newSide, l.Text)
			}
			if l.Op == DiffEqual {
				equal++
			}
		}
		if !slices.Equal(oldSide, a) || !slices.Equal(newSide, b) {
			t.Fatalf("Diff(%q, %q) does not rebuild both files: %+v", a, b, got)
		}
		if want := lcsLen(a, b); equal != want {
			t.Fatalf("Diff(%q, %q) keeps %d equal lines, want %d", a, b, equal, want)
		}
	}
}

// TestDiffCost pins that diffing the chart's values.yaml allocates O(lines), for a few edits and for a full rewrite.
func TestDiffCost(t *testing.T) {
	src := readFile(t, chartValues)
	lines := strings.SplitAfter(string(src), "\n")
	edited := slices.Clone(lines)
	for i := range diffEdits {
		k := (i + 1) * len(edited) / (diffEdits + 1)
		edited[k] = "# edited\n" + edited[k]
	}
	reversed := slices.Clone(lines)
	slices.Reverse(reversed)
	for _, tt := range []struct {
		name  string
		after []byte
	}{
		{"few edits", []byte(strings.Join(edited, ""))},
		{"reversed", []byte(strings.Join(reversed, ""))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := allocated(func() { Diff(src, tt.after) }); got > diffMaxAlloc {
				t.Errorf("Diff allocated %d bytes, want at most %d", got, diffMaxAlloc)
			}
		})
	}
}

// BenchmarkDiffChartValues measures one Diff of the chart's values.yaml against a copy with a few edits.
func BenchmarkDiffChartValues(b *testing.B) {
	src := readFile(b, chartValues)
	after := bytes.Replace(src, []byte("enabled: true"), []byte("enabled: false"), diffEdits)
	b.ReportAllocs()
	for b.Loop() {
		Diff(src, after)
	}
}

// allocated is the number of bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// joinLines is lines as a file, each line ended by a line break.
func joinLines(lines []string) []byte {
	var out []byte
	for _, l := range lines {
		out = append(append(out, l...), '\n')
	}
	return out
}

// lcsLen is the length of a longest common subsequence of a and b, the reference TestDiffMinimal checks against.
func lcsLen(a, b []string) int {
	prev, cur := make([]int, len(b)+1), make([]int, len(b)+1)
	for i := range a {
		for j := range b {
			if a[i] == b[j] {
				cur[j+1] = prev[j] + 1
			} else {
				cur[j+1] = max(prev[j+1], cur[j])
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
