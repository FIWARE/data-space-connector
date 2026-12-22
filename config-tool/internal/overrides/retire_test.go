package overrides

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Tests of retirement (ADR 0051 § 2). The fixtures' root is the document's, so values paths are file paths.

const (
	// header is the generated header; without it a file has no markers.
	header = roundtrip.HeaderPrefix + "1 for chart 2\n" + roundtrip.HeaderOwnedLine + "\n\n"
	// generatedBody is a file as the tool wrote it, header aside: a run x,y under a, a run z under b and an unknown key
	// after a blank line.
	generatedBody = `a:
  # dsc-config:owned x,y
  x: 1
  y: 2

  # a note of the user
  other: keep
b:
  # dsc-config:owned z
  z: 3
`
	generated = header + generatedBody
	// generatedAlone is a file whose only key under a is a generated run, so retiring it empties a.
	generatedAlone = header + `top: keep
a:
  # dsc-config:owned x
  x: 1
`
	// userNote is a comment the user wrote above a generated block.
	userNote = "# keep in sync with ops"
	// commentedRun is generated with userNote directly above the run x,y's marker.
	commentedRun = header + `a:
  ` + userNote + `
  # dsc-config:owned x,y
  x: 1
  y: 2
b:
  # dsc-config:owned z
  z: 3
`
	// anchoredParent is a file whose only key under the anchored a is a generated run; b aliases a.
	anchoredParent = header + `a: &base
  # dsc-config:owned x
  x: 1
b: *base
`
	// anchoredBelow is anchoredParent with the anchor on the run's own key.
	anchoredBelow = header + `a:
  # dsc-config:owned x
  x: &one 1
b: *one
`
	// listRun is a file whose run is the list a.routes, holding a tool-written element and, when mine is appended, a
	// hand-written one the tool only carried along.
	listRun = header + `top: keep
a:
  # dsc-config:owned svc
  routes:
    - name: tool
`
	// mine is a hand-written element of listRun's list.
	mine = "    - name: mine\n"
	// listRunEach is listRun whose tool-written element also holds an each leaf, with no in-place record of its own.
	listRunEach = listRun + `      proxy_opts:
        https_proxy: http://proxy:3128
`
	// eachLeaf is listRunEach's each leaf.
	eachLeaf = "a.routes[0].proxy_opts.https_proxy"
	// handEach is a hand-written route whose each leaf, under a user comment, has no marker and no in-place record.
	handEach = header + `top: keep
a:
  routes:
    - name: mine
      proxy_opts:
        # my proxy
        https_proxy: http://proxy:3128
`
	// handEachLeaf is handEach's each leaf.
	handEachLeaf = "a.routes[0].proxy_opts.https_proxy"
	// commentedParent is generatedAlone with a user comment on a.
	commentedParent = header + `top: keep
# my section
a:
  # dsc-config:owned x
  x: 1
`
	// editedX and editedY are generated with x's or y's leaf changed in an editor.
	editedX = "  x: 9\n"
	editedY = "  y: 7\n"
)

// writableAll are the writable paths of the fixtures: every leaf the tool writes.
var writableAll = []string{"a.x", "a.y", "b.z"}

// records are the run records generate took of src, as the writer stores them in source.generated.
func records(t *testing.T, src string) []profile.GeneratedRun {
	t.Helper()
	d, err := roundtrip.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var out []profile.GeneratedRun
	for _, m := range d.OwnedMarkers() {
		out = append(out, profile.GeneratedRun{Path: m.Path.String(), SHA256: render.RunHash(d, m)})
	}
	return out
}

// retiringFixture is fixture(src) retiring with writable paths and the run records runs.
func retiringFixture(t *testing.T, src string, writable []string, runs []profile.GeneratedRun) Layer {
	t.Helper()
	l := fixture(t, src)
	for _, w := range writable {
		l.writable = append(l.writable, path(t, w))
	}
	l.runs = runs
	return l
}

// edit is src with the line at old (from generated) replaced by line.
func edit(t *testing.T, src, line string) string {
	t.Helper()
	old := line[:strings.Index(line, ":")+1]
	i := strings.Index(src, old)
	if i < 0 {
		t.Fatalf("no %q in\n%s", old, src)
	}
	j := i + strings.IndexByte(src[i:], '\n') + 1
	return src[:i] + line + src[j:]
}

// paths renders ps for comparison.
func paths(ps []roundtrip.Path) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.String())
	}
	return out
}

// keptRuns are the marker paths of runs, each with whether it carries a record.
func keptRuns(runs []KeptRun) []string {
	out := []string{}
	for _, r := range runs {
		s := r.Marker.Path.String()
		if r.Record == nil {
			s += " (no record)"
		}
		out = append(out, s)
	}
	return out
}

// TestComposeRetires covers what one compose retires and keeps.
func TestComposeRetires(t *testing.T) {
	tests := []struct {
		name string
		src  string
		// runs are the records; nil takes records(generated).
		runs   []profile.GeneratedRun
		noRuns bool
		tree   map[string]any
		// want is the expected file; deleted names paths deleted from src for it instead.
		want              string
		deleted           []string
		retired, kept     []string
		keptRuns          []string
		reasons           []KeepReason
		wantSub, wantNone []string
		// toolElems names the list elements the tool writes; nil leaves every list the tool's.
		toolElems []string
		// each are the each leaves of the file, when there are any.
		each []string
	}{
		{
			name: "answered, generated, then unanswered: the key and its emptied parent go",
			src:  generatedAlone, runs: records(t, generatedAlone), tree: map[string]any{},
			want: header + "top: keep\n", retired: []string{"a.x"},
		},
		{
			name: "a dropped parent the render writes into again is created by the merge",
			src:  generatedAlone, runs: records(t, generatedAlone), tree: map[string]any{"a.w": 4},
			retired: []string{"a.x"}, wantSub: []string{"a:\n  w: 4\n"}, wantNone: []string{"x: 1"},
		},
		{
			name: "unknown keys and their comments in the same mapping are untouched",
			src:  generated, tree: map[string]any{"a.y": 2, "b.z": 3},
			deleted: []string{"a.x"}, retired: []string{"a.x"},
		},
		{
			name: "a rendered unit is not retired",
			src:  generated, tree: map[string]any{"a.x": 1, "a.y": 2, "b.z": 3},
			want: generated,
		},
		{
			name: "a leaf changed in an editor keeps its run; a verified run elsewhere is retired",
			src:  edit(t, generated, editedX), tree: map[string]any{"a.y": 2},
			deleted: []string{"b"}, retired: []string{"b.z"}, kept: []string{"a.x"}, keptRuns: []string{"a.x"},
		},
		{
			name: "a run without a record keeps its leaf",
			src:  generated, noRuns: true, tree: map[string]any{"a.y": 2, "b.z": 3},
			want: generated, kept: []string{"a.x"}, keptRuns: []string{"a.x (no record)"},
		},
		{
			name: "a key added directly below a marked key survives and keeps its run",
			src:  strings.Replace(generated, "  y: 2\n", "  y: 2\n  mine: 5\n", 1), runs: records(t, generated),
			tree: map[string]any{"a.y": 2, "b.z": 3},
			want: strings.Replace(generated, "  y: 2\n", "  y: 2\n  mine: 5\n", 1),
			kept: []string{"a.x"}, keptRuns: []string{"a.x"},
		},
		{
			name: "a user comment above the marker keeps a run whose first key would retire",
			src:  commentedRun, runs: records(t, commentedRun), tree: map[string]any{"a.y": 2, "b.z": 3},
			want: commentedRun, kept: []string{"a.x"}, keptRuns: []string{"a.x"}, reasons: []KeepReason{KeepComment},
		},
		{
			name: "a user comment above the marker survives retiring a later key of the run",
			src:  commentedRun, runs: records(t, commentedRun), tree: map[string]any{"a.x": 1, "b.z": 3},
			deleted: []string{"a.y"}, retired: []string{"a.y"}, wantSub: []string{userNote},
		},
		{
			name: "a run under an anchored ancestor is kept, so the alias still expands to it",
			src:  anchoredParent, runs: records(t, anchoredParent), tree: map[string]any{},
			want: anchoredParent, kept: []string{"a.x"}, keptRuns: []string{"a.x"}, reasons: []KeepReason{KeepAnchored},
		},
		{
			name: "a run holding an anchor is kept",
			src:  anchoredBelow, runs: records(t, anchoredBelow), tree: map[string]any{},
			want: anchoredBelow, kept: []string{"a.x"}, keptRuns: []string{"a.x"}, reasons: []KeepReason{KeepAnchored},
		},
		{
			name: "a list of tool-written elements only is retired",
			src:  listRun, runs: records(t, listRun), tree: map[string]any{}, toolElems: []string{"tool"},
			want: header + "top: keep\n", retired: []string{"a.routes"},
		},
		{
			name: "a list holding a hand-written element is kept whole",
			src:  listRun + mine, runs: records(t, listRun+mine), tree: map[string]any{}, toolElems: []string{"tool"},
			want: listRun + mine, kept: []string{"a.routes"}, keptRuns: []string{"a.routes"},
			reasons: []KeepReason{KeepForeign},
		},
		{
			name: "each leaves in a retired list are the list run's, not kept as in-place runs",
			src:  listRunEach, runs: records(t, listRunEach), tree: map[string]any{}, toolElems: []string{"tool"},
			each: []string{eachLeaf}, want: header + "top: keep\n", retired: []string{"a.routes"},
		},
		{
			name: "each leaves in a kept list are reported once, with the list run",
			src:  listRunEach + mine, runs: records(t, listRunEach+mine), tree: map[string]any{},
			toolElems: []string{"tool"}, each: []string{eachLeaf},
			want: listRunEach + mine, kept: []string{"a.routes"}, keptRuns: []string{"a.routes"},
			reasons: []KeepReason{KeepForeign},
		},
		{
			name: "an each leaf without a record is the user's, neither retired nor reported",
			src:  handEach, noRuns: true, tree: map[string]any{}, each: []string{handEachLeaf},
			want: handEach,
		},
		{
			name: "an emptied parent under a user comment stays as an empty mapping",
			src:  commentedParent, runs: records(t, commentedParent), tree: map[string]any{},
			retired: []string{"a.x"}, wantSub: []string{"# my section\na:"}, wantNone: []string{"x: 1"},
		},
		{
			name: "a file without a header has no markers and retires nothing",
			src:  generatedBody, tree: map[string]any{},
			want: generatedBody,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runs := tc.runs
			if runs == nil && !tc.noRuns {
				runs = records(t, generated)
			}
			l := retiringFixture(t, tc.src, append(slices.Clone(writableAll), "a.routes"), runs)
			if tc.toolElems != nil {
				l.toolList = func(_ roundtrip.Path, elems []any) bool {
					return !slices.ContainsFunc(elems, func(e any) bool {
						m, _ := e.(map[string]any)
						name, _ := m["name"].(string)
						return !slices.Contains(tc.toolElems, name)
					})
				}
			}
			if tc.each != nil {
				l.eachPaths = func(*roundtrip.Document, roundtrip.Path) []roundtrip.Path {
					var out []roundtrip.Path
					for _, e := range tc.each {
						out = append(out, path(t, e))
					}
					return out
				}
			}
			c, err := Compose(l, tree(t, tc.tree))
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(c.Kept, func(k roundtrip.Path) bool {
				return slices.ContainsFunc(c.Retired, func(r roundtrip.Path) bool { return pathsOverlap(k, r) })
			}) {
				t.Errorf("kept %v overlaps retired %v", paths(c.Kept), paths(c.Retired))
			}
			want := []byte(tc.want)
			if tc.deleted != nil {
				want = []byte(tc.src)
				for _, p := range tc.deleted {
					want = withDeleted(t, want, path(t, p))
				}
			}
			if (tc.want != "" || tc.deleted != nil) && !bytes.Equal(c.Bytes, want) {
				t.Errorf("composed\n%s\nwant\n%s", c.Bytes, want)
			}
			for _, s := range tc.wantSub {
				if !bytes.Contains(c.Bytes, []byte(s)) {
					t.Errorf("composed\n%s\nlacks %q", c.Bytes, s)
				}
			}
			for _, s := range tc.wantNone {
				if bytes.Contains(c.Bytes, []byte(s)) {
					t.Errorf("composed\n%s\nholds %q", c.Bytes, s)
				}
			}
			for _, got := range []struct {
				what      string
				got, want []string
			}{
				{"retired", paths(c.Retired), tc.retired},
				{"kept", paths(c.Kept), tc.kept},
				{"kept runs", keptRuns(c.KeptRuns), tc.keptRuns},
			} {
				if want := append([]string{}, got.want...); !slices.Equal(got.got, want) {
					t.Errorf("%s %v, want %v", got.what, got.got, want)
				}
			}
			if tc.reasons != nil {
				var got []KeepReason
				for _, r := range c.KeptRuns {
					got = append(got, r.Reason)
				}
				if !slices.Equal(got, tc.reasons) {
					t.Errorf("kept reasons %v, want %v", got, tc.reasons)
				}
			}
		})
	}
}

// TestRetireKeptDecidedByRecords pins that only the run records decide: a GUI save stamps the layer's source sha256
// with the edited file's, and the edited leaf still survives byte-equal and is reported retire-kept.
func TestRetireKeptDecidedByRecords(t *testing.T) {
	src := edit(t, generated, editedX)
	for _, stamped := range []bool{false, true} {
		l := retiringFixture(t, src, writableAll, records(t, generated))
		if stamped {
			sum := sha256.Sum256([]byte(src))
			l.report.SHA256 = hex.EncodeToString(sum[:])
		}
		c, findings, err := Check(l, tree(t, map[string]any{"a.y": 2, "b.z": 3}), model.Bundle{}, fstest.MapFS{})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(span(t, c.Bytes, "a.x"), span(t, []byte(src), "a.x")) {
			t.Errorf("stamped %t: a.x changed:\n%s", stamped, c.Bytes)
		}
		if len(findings) != 1 || findings[0].Rule != RuleRetireKept || findings[0].Path != "a.x" ||
			findings[0].Severity != model.SeverityWarning || findings[0].Field != FieldPrefix+"a.x" ||
			findings[0].PathLine != c.PathLine("a.x") || findings[0].Consequence == "" {
			t.Errorf("stamped %t: findings %+v, want one retire-kept warning on a.x", stamped, findings)
		}
	}
}

// TestHandEditedOwnedKeySurvives: a session edit of an owned leaf is never retired and stays flagged Conflict.
func TestHandEditedOwnedKeySurvives(t *testing.T) {
	l := must(t)(retiringFixture(t, generated, writableAll, records(t, generated)).Set(path(t, "a.x"), handValue))
	tr := tree(t, map[string]any{"a.y": 2, "b.z": 3})
	pinned := render.Leaf{Path: path(t, "a.x"), Value: handValue, Provenance: render.Provenance{Pinned: true}}
	tr.Leaves = append([]render.Leaf{pinned}, tr.Leaves...)
	c, err := Compose(l, tr)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Retired) > 0 || !bytes.Contains(c.Bytes, []byte("x: "+handValue)) {
		t.Errorf("retired %v, composed\n%s", paths(c.Retired), c.Bytes)
	}
	if o := find(t, l.List(tr), "a.x"); o.Origin != OriginHand || !o.Conflict {
		t.Errorf("override %+v, want a hand conflict", o)
	}
}

// TestKeptRunAcrossComposes composes, then composes again over the first output with the records the writer carries
// forward: X and Y share a recorded run and X's answer is cleared.
func TestKeptRunAcrossComposes(t *testing.T) {
	tests := []struct {
		name   string
		edit   string
		y      any
		second []string // retired by the second compose
	}{
		{name: "X's own leaf edited keeps the run both times", edit: editedX, y: 2},
		{name: "only Y's leaf edited: Y is written back, then X retires", edit: editedY, y: 2, second: []string{"a.x"}},
		{name: "Y's leaf edited and Y's answer changed keeps X both times (accepted cost)", edit: editedY, y: 5},
	}
	recs := records(t, generated)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := tree(t, map[string]any{"a.y": tc.y, "b.z": 3})
			src := edit(t, generated, tc.edit)
			for i, wantRetired := range [][]string{nil, tc.second} {
				c, err := Compose(retiringFixture(t, src, writableAll, recs), tr)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(paths(c.Retired), append([]string{}, wantRetired...)) {
					t.Errorf("compose %d retired %v, want %v", i+1, paths(c.Retired), wantRetired)
				}
				if wantRetired == nil {
					if len(c.KeptRuns) != 1 || c.KeptRuns[0].Record == nil || *c.KeptRuns[0].Record != recs[0] {
						t.Errorf("compose %d kept runs %+v, want a.x with its old record %+v", i+1, c.KeptRuns, recs[0])
					}
				} else if len(c.KeptRuns) > 0 {
					t.Errorf("compose %d kept runs %v, want none", i+1, keptRuns(c.KeptRuns))
				}
				src = string(c.Bytes)
			}
		})
	}
}

// TestKeptListedAndRemovable pins that a kept leaf is a Review override (origin kept) that Remove deletes, and that
// its retire-kept message gives the run's own reason.
func TestKeptListedAndRemovable(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		runs   []profile.GeneratedRun
		reason KeepReason
	}{
		{name: "edited run", src: edit(t, generated, editedX), runs: records(t, generated), reason: KeepChanged},
		{name: "run without a record", src: generated, reason: KeepNoRecord},
		{name: "user comment on the run", src: commentedRun, runs: records(t, commentedRun), reason: KeepComment},
	}
	tr := tree(t, map[string]any{"a.y": 2, "b.z": 3})
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l := retiringFixture(t, tc.src, writableAll, tc.runs)
			o := find(t, l.List(tr), "a.x")
			if o.Origin != OriginKept || o.Line != l.doc.KeyLine(path(t, "a.x")) || o.Value == "" {
				t.Errorf("override %+v, want a.x kept at its line", o)
			}
			c, err := Compose(l, tr)
			if err != nil {
				t.Fatal(err)
			}
			fs := KeptFindings(c, tr, model.Bundle{})
			if len(fs) != 1 || !strings.Contains(fs[0].Message, keptBecause[tc.reason]) {
				t.Errorf("findings %+v, want one naming %q", fs, keptBecause[tc.reason])
			}
			removed, err := l.Remove(path(t, "a.x"))
			if err != nil {
				t.Fatal(err)
			}
			if c, err := Compose(removed, tr); err != nil || len(c.Kept) != 0 || bytes.Contains(c.Bytes, []byte("\n  x: ")) {
				t.Errorf("after Remove: kept %v, err %v\n%s", paths(c.Kept), err, c.Bytes)
			}
			if slices.ContainsFunc(removed.List(tr), func(o Override) bool { return o.Origin == OriginKept }) {
				t.Errorf("after Remove a kept override is still listed")
			}
		})
	}
}
