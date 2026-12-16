package roundtrip

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestSplice(t *testing.T) {
	const from = "m:\n  a: 9\n  # head\n  b:\n      - x # y\n      - z\n  c: 3\n"
	tests := []struct {
		name, src, from, path, want string
	}{
		{name: "replaces the pair", src: "m:\n  a: 1\n  b: 2 # old\n  c: 3\n", from: from, path: "m.b",
			want: "m:\n  a: 1\n  b:\n      - x # y\n      - z\n  c: 3\n"},
		{name: "re-indents to the key column", src: "m:\n    b: 2\n", from: from, path: "m.b", want: "m:\n    b:\n        - x # y\n        - z\n"},
		{name: "inserts after the earlier sibling", src: "m:\n  a: 1\n  # about c\n  c: 3\n", from: from, path: "m.b",
			want: "m:\n  a: 1\n  b:\n      - x # y\n      - z\n  # about c\n  c: 3\n"},
		{name: "inserts before the later sibling's comment", src: "m:\n  # about c\n  c: 3\n", from: from, path: "m.b",
			want: "m:\n  b:\n      - x # y\n      - z\n  # about c\n  c: 3\n"},
		{name: "creates the parent", src: "z: 1\n", from: from, path: "m.b", want: "z: 1\nm:\n  b:\n      - x # y\n      - z\n"},
		{name: "into an empty document", src: "", from: "a: |\n  text\n", path: "a", want: "a: |\n  text\n"},
		{name: "CRLF target", src: "a: 1\r\nb: 2\r\n", from: "a:\n  x: 1\n", path: "a", want: "a:\r\n  x: 1\r\nb: 2\r\n"},
		{name: "flow entry into a block pair", src: "a: 1\n", from: "{a: [1, 2], b: 3}\n", path: "a", want: "a: [1, 2]\n"},
		{name: "one-line pair into a flow mapping", src: "m: {a: 1, b: 2}\n", from: "m:\n  a: 'x' # c\n", path: "m.a", want: "m: {a: 'x', b: 2}\n"},
		{name: "no trailing newline", src: "a: 1", from: "a: 2 # c\n", path: "a", want: "a: 2 # c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, []byte(tt.src))
			if err := d.Splice(mustPath(t, tt.path), mustParse(t, []byte(tt.from))); err != nil {
				t.Fatalf("Splice: %v", err)
			}
			if got := string(mustWrite(t, d)); got != tt.want {
				t.Errorf("Write =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestSpliceRefusals(t *testing.T) {
	anchors := string(readFile(t, filepath.Join(testdataDir, "anchors.yaml")))
	tests := []struct {
		name, src, from, path string
		want                  error
	}{
		{name: "missing in the source", src: "a: 1\n", from: "b: 1\n", path: "a", want: ErrNotFound},
		{name: "multi-line pair into a flow mapping", src: "m: {a: 1}\n", from: "m:\n  a:\n    x: 1\n", path: "m.a", want: ErrFlowContext},
		{name: "new multi-line pair into a flow mapping", src: "m: {a: 1}\nz: 0\n", from: "m:\n  b:\n    x: 1\n", path: "m.b", want: ErrFlowContext},
		{name: "through an alias", src: anchors, from: "consumer:\n  image: x\n", path: "consumer.image", want: ErrAliasPath},
		{name: "inherited key", src: anchors, from: "provider:\n  image: x\n", path: "provider.image", want: ErrMergeKey},
		{name: "merge key in the source", src: "a: 1\n", from: anchors, path: "provider.<<", want: ErrMergeKey},
		{name: "anchor in use", src: anchors, from: "defaults: {}\n", path: "defaults", want: ErrAnchorInUse},
		{name: "list element", src: "l: [1]\n", from: "l: [2]\n", path: "l[0]", want: ErrInvalidPath},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, []byte(tt.src))
			if err := d.Splice(mustPath(t, tt.path), mustParse(t, []byte(tt.from))); !errors.Is(err, tt.want) {
				t.Fatalf("Splice = %v, want %v", err, tt.want)
			}
			assertUnchangedAfterRefusal(t, d, tt.src)
		})
	}
}

func TestSpliceLeavesSourceUnchanged(t *testing.T) {
	from := mustParse(t, []byte("a: 1\n"))
	if err := from.Set(mustPath(t, "a"), 2); err != nil {
		t.Fatal(err)
	}
	d := mustParse(t, []byte("a: 0\n"))
	if err := d.Splice(mustPath(t, "a"), from); err != nil {
		t.Fatal(err)
	}
	if got := string(mustWrite(t, d)); got != "a: 2\n" {
		t.Errorf("target = %q, want the source's pending value", got)
	}
	if pendingEdits(from) != 1 {
		t.Errorf("Splice wrote the source's pending edits")
	}
}

func TestPairSpan(t *testing.T) {
	const src = "# about a\na: 1 # c\nb:\n  x: [1,\n    2]\n  # foot\nf: {k: v, l: w}\nl:\n  - p: 1\n    q: 2\nd: 1\nd: 2\n"
	tests := []struct {
		path, want string
		ok         bool
	}{
		{path: "a", want: "a: 1 # c\n", ok: true},
		{path: "b", want: "b:\n  x: [1,\n    2]\n", ok: true},
		{path: "b.x", want: "  x: [1,\n    2]\n", ok: true},
		{path: "f.l", want: "l: w", ok: true},
		{path: "l[0].p", want: "p: 1\n", ok: true},
		{path: "l[0].q", want: "    q: 2\n", ok: true},
		{path: "d", want: "d: 2\n", ok: true},
		{path: "missing"},
		{path: "l[0]"},
		{path: ""},
	}
	d := mustParse(t, []byte(src))
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got, ok := PairSpan(d, mustPath(t, tt.path))
			if ok != tt.ok || string(got) != tt.want {
				t.Errorf("PairSpan = %q, %v; want %q, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestPairSpanSeesPendingEdits(t *testing.T) {
	d := mustParse(t, []byte("a: 1\n"))
	if err := d.Set(mustPath(t, "a"), 2); err != nil {
		t.Fatal(err)
	}
	if got, ok := PairSpan(d, mustPath(t, "a")); !ok || string(got) != "a: 2\n" {
		t.Errorf("PairSpan = %q, %v; want the pending value", got, ok)
	}
	if pendingEdits(d) != 1 {
		t.Errorf("PairSpan wrote the pending edits")
	}
}

func TestDuplicateKeysPaths(t *testing.T) {
	tests := []struct {
		name, src string
		want      []string
	}{
		{name: "fixture", src: string(readFile(t, filepath.Join(testdataDir, duplicateKeysFixture))), want: []string{"a", "c"}},
		{name: "nested and repeated", src: "m:\n  x: 1\n  x: 2\n  x: 3\nl:\n  - k: 1\n    k: 2\n", want: []string{"m.x", "l[0].k"}},
		{name: "none", src: "a: 1\nb: {a: 1}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, p := range DuplicateKeys(mustParse(t, []byte(tt.src))) {
				got = append(got, p.String())
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("DuplicateKeys = %q, want %q", got, tt.want)
			}
		})
	}
}
