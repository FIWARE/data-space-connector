package roundtrip

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureEdit is an edit of a fixture checked as one byte replacement: old becomes new, once, and
// nothing else changes.
type fixtureEdit struct {
	name     string
	fixture  string
	path     string
	old, new string
}

func assertFixtureEdit(t *testing.T, tt fixtureEdit, edit func(d *Document, p Path) error) {
	t.Helper()
	src := readFile(t, filepath.Join(testdataDir, tt.fixture))
	d := mustParse(t, src)
	if err := edit(d, mustPath(t, tt.path)); err != nil {
		t.Fatalf("%s: %v", tt.path, err)
	}
	want := bytes.Replace(src, []byte(tt.old), []byte(tt.new), 1)
	if bytes.Equal(want, src) || bytes.Count(src, []byte(tt.old)) != 1 {
		t.Fatalf("fixture %s does not hold %q exactly once", tt.fixture, tt.old)
	}
	if got := mustWrite(t, d); !bytes.Equal(got, want) {
		t.Errorf("Write =\n%q\nwant\n%q", got, want)
	}
}

func TestDeleteFixtures(t *testing.T) {
	tests := []fixtureEdit{
		{name: "block key with value", fixture: "crlf.yaml", path: "key",
			old: "# Head comment: CRLF line endings.\r\nkey: value # line comment\r\n", new: ""},
		{name: "last child leaves {}", fixture: "crlf.yaml", path: "nested.child",
			old: "nested:\r\n  child: true\r\n", new: "nested: {}\r\n"},
		{name: "list with blank line before", fixture: "crlf.yaml", path: "list", old: "list:\r\n  - one\r\n", new: ""},
		{name: "head comment goes with the first key", fixture: "bom.yaml", path: "größe",
			old: "# Head comment: a UTF-8 BOM and non-ASCII text.\ngröße: 1 # line comment\n", new: ""},
		{name: "flow entry of a block key", fixture: "bom.yaml", path: "ä.ö", old: "{ö: ü, k: v}", new: "{k: v}"},
		{name: "last flow entry", fixture: "bom.yaml", path: "ä.k", old: "{ö: ü, k: v}", new: "{ö: ü}"},
		{name: "flow mapping entry", fixture: "flow.yaml", path: "nested.a", old: "{a: [1, 2], b: {c: d}}", new: "{b: {c: d}}"},
		{name: "lone flow entry", fixture: "flow.yaml", path: "nested.b.c", old: "b: {c: d}", new: "b: {}"},
		{name: "multi-line flow first entry", fixture: "flow.yaml", path: "mapMulti.x", old: "  x: 1,\n  y: 2\n", new: "  y: 2\n"},
		{name: "multi-line flow last entry", fixture: "flow.yaml", path: "mapMulti.y", old: "  x: 1,\n  y: 2\n", new: "  x: 1\n"},
		{name: "multi-line flow value", fixture: "flow.yaml", path: "multiLine",
			old: "multiLine: [\n  one, # comment inside a flow sequence\n  two\n]\n", new: ""},
		{name: "key below a merge key", fixture: "anchors.yaml", path: "provider.sidecar", old: "  sidecar: *img\n", new: ""},
		{name: "anchor used only inside", fixture: "anchors.yaml", path: "provider.items",
			old: "  items:\n    - &item {name: a, port: 80}\n    - *item\n", new: ""},
		{name: "every duplicate goes", fixture: "duplicate-keys.yaml", path: "a",
			old: "# Head comment: duplicate mapping keys; the last occurrence wins, as in Helm.\na: [] # line comment on the shadowed a\na: [x]\n",
			new: ""},
		{name: "duplicates sharing an anchor", fixture: "duplicate-keys.yaml", path: "c",
			old: "c:\n  d: &shared {port: 80}\nc:\n  e: *shared\n  f: 2\n  # foot comment of c\n", new: ""},
		{name: "tagged value", fixture: "tags.yaml", path: "custom", old: "custom: !custom\n  key: value # line comment\n", new: ""},
		{name: "non-ASCII flow entry", fixture: nonASCIIFixture, path: "flow.ö", old: "flow:\n  ö: [é, x]\n", new: "flow: {}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertFixtureEdit(t, tt, (*Document).Delete)
		})
	}
}

func TestDeleteInline(t *testing.T) {
	tests := []struct {
		name, src, path, want string
	}{
		{name: "blank lines collapse", src: "a: 1\n\n# about b\nb:\n  x: 1\n\nc: 3\n", path: "b", want: "a: 1\n\nc: 3\n"},
		{name: "no trailing newline", src: "a: 1\nb:\n  x: 1 # c\nc: 3", path: "c", want: "a: 1\nb:\n  x: 1 # c"},
		{name: "gap above the last pair at an open end", src: "a: 1\n\n\nb: 2", path: "b", want: "a: 1"},
		{name: "deeper foot comment goes with the value", src: "a:\n  x: 1\n  # foot\nb: 2\n", path: "a", want: "b: 2\n"},
		{name: "child comment stays with the parent", src: "a:\n  x: 1\n  # foot\nb: 2\n", path: "a.x", want: "a: {}\n  # foot\nb: 2\n"},
		{name: "anchored parent keeps its anchor and comment", src: "d: &d # lc\n  x: 1\ne: *d\n", path: "d.x", want: "d: &d {} # lc\ne: *d\n"},
		{name: "first key keeps the parent line", src: "p: # c\n  # about x\n  x: 1\n  y: 2\n", path: "p.x", want: "p: # c\n  y: 2\n"},
		{name: "key inside a list item", src: "l:\n  - a: 1\n    b: 2\n", path: "l[0].b", want: "l:\n  - a: 1\n"},
		{name: "only key leaves an empty document", src: "# doc\n\na: 1\n", path: "a", want: "# doc\n\n"},
		{name: "block scalar", src: "a: |\n  x\n  y\nb: 1\n", path: "a", want: "b: 1\n"},
		{name: "pending Set is written first", src: "a: 1\nb: 2\n", path: "a", want: "b: 2\nc: 3\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, []byte(tt.src))
			if strings.HasPrefix(tt.name, "pending") {
				if err := d.Set(mustPath(t, "c"), 3); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.Delete(mustPath(t, tt.path)); err != nil {
				t.Fatalf("Delete: %v", err)
			}
			if got := string(mustWrite(t, d)); got != tt.want {
				t.Errorf("Write = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDeleteKeepsHeader(t *testing.T) {
	d := mustParse(t, append(testHeader.Render(), "a: 1\nb: 2\n"...))
	if err := d.Delete(mustPath(t, "a")); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustWrite(t, d)), string(testHeader.Render())+"b: 2\n"; got != want {
		t.Errorf("Write = %q, want %q", got, want)
	}
	if !d.Generated() || d.Header() != testHeader {
		t.Errorf("header lost: Generated %v, Header %+v", d.Generated(), d.Header())
	}
}

func TestDeleteRefusals(t *testing.T) {
	anchors := string(readFile(t, filepath.Join(testdataDir, "anchors.yaml")))
	tests := []struct {
		name, src, path string
		want            error
	}{
		{name: "root", src: "a: 1\n", path: "", want: ErrInvalidPath},
		{name: "list element", src: "l: [1, 2]\n", path: "l[0]", want: ErrInvalidPath},
		{name: "missing key", src: "a: 1\n", path: "b", want: ErrNotFound},
		{name: "missing parent", src: "a: 1\n", path: "x.y", want: ErrNotFound},
		{name: "empty document", src: "# only a comment\n", path: "a", want: ErrNotFound},
		{name: "through an alias", src: anchors, path: "consumer.image", want: ErrAliasPath},
		{name: "inherited key", src: anchors, path: "provider.image", want: ErrMergeKey},
		{name: "merge key", src: anchors, path: "provider.<<", want: ErrMergeKey},
		{name: "anchor used elsewhere", src: anchors, path: "defaults", want: ErrAnchorInUse},
		{name: "anchored leaf used elsewhere", src: anchors, path: "defaults.image", want: ErrAnchorInUse},
		{name: "key on a dash line", src: "l:\n  - a: 1\n    b: 2\n", path: "l[0].a", want: ErrUnsupportedScalar},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, []byte(tt.src))
			if err := d.Delete(mustPath(t, tt.path)); !errors.Is(err, tt.want) {
				t.Fatalf("Delete(%q) = %v, want %v", tt.path, err, tt.want)
			}
			assertUnchangedAfterRefusal(t, d, tt.src)
		})
	}
}

func TestDeleteOverridesInherited(t *testing.T) {
	src := "base: &b\n  r: 1\np:\n  <<: *b\n  r: 2\n"
	d := mustParse(t, []byte(src))
	if err := d.Delete(mustPath(t, "p.r")); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustWrite(t, d)), "base: &b\n  r: 1\np:\n  <<: *b\n"; got != want {
		t.Errorf("Write = %q, want %q", got, want)
	}
}

// TestDeletesComments pins which comment lines count as the user's when a key is about to be deleted.
func TestDeletesComments(t *testing.T) {
	tests := []struct {
		name, src, path string
		want            bool
	}{
		{name: "no comment", src: "a:\n  x: 1\n  y: 2\n", path: "a.x"},
		{name: "tool lines only", src: "a:\n  " + MarkerEndPrefix + "\n  " + MarkerLabelPrefix + "X\n  " + MarkerPrefix + "x\n  x: 1\n", path: "a.x"},
		{name: "user line above the tool lines", src: "a:\n  # keep in sync with ops\n  " + MarkerLabelPrefix + "X\n  " + MarkerPrefix + "x\n  x: 1\n", path: "a.x", want: true},
		{name: "a comment after a blank line is not the key's", src: "a:\n  # far away\n\n  x: 1\n", path: "a.x"},
		{name: "line comment", src: "a:\n  x: 1 # why\n", path: "a.x", want: true},
		{name: "line comment in a list", src: "a:\n  x:\n    - 1 # why\n", path: "a.x", want: true},
		{name: "comment line below the value, indented past the key", src: "a:\n  x:\n    - 1\n    # more\n  y: 2\n", path: "a.x", want: true},
		{name: "the next key's head comment is not the key's", src: "a:\n  x: 1\n  # about y\n  y: 2\n", path: "a.x"},
		{name: "a block scalar's hash line is content", src: "a:\n  x: |\n    # not a comment\n  y: 2\n", path: "a.x"},
		{name: "parent head comment", src: "# my section\na:\n  x: 1\n", path: "a", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := mustParse(t, []byte(tt.src)).DeletesComments(mustPath(t, tt.path))
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("DeletesComments(%s) = %t, want %t", tt.path, got, tt.want)
			}
		})
	}
}
