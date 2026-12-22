package roundtrip

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// markerOp is one marker edit of a test case.
type markerOp func(d *Document, t *testing.T) error

func setMarker(path, label string, ids ...string) markerOp {
	return func(d *Document, t *testing.T) error { return d.SetMarker(mustPath(t, path), label, ids) }
}

func deleteMarker(path string) markerOp {
	return func(d *Document, t *testing.T) error { return d.DeleteMarker(mustPath(t, path)) }
}

func setScopeEnd(path string) markerOp {
	return func(d *Document, t *testing.T) error { return d.SetScopeEnd(mustPath(t, path)) }
}

func deleteScopeEnd(path string) markerOp {
	return func(d *Document, t *testing.T) error { return d.DeleteScopeEnd(mustPath(t, path)) }
}

// TestMarkerEdits checks each edit's bytes in LF, CRLF and BOM form, and that repeating it is a no-op.
func TestMarkerEdits(t *testing.T) {
	tests := []struct {
		name, src, want string
		ops             []markerOp
	}{
		{
			name: "nested key",
			src:  "a:\n  b: 1\n  c: 2\n",
			ops:  []markerOp{setMarker("a.c", "Label C", "x.c")},
			want: "a:\n  b: 1\n  # dsc-config:group Label C\n  # dsc-config:owned x.c\n  c: 2\n",
		},
		{
			name: "first nested key",
			src:  "a: # note\n  b: 1\n",
			ops:  []markerOp{setMarker("a.b", "B", "x.b", "y")},
			want: "a: # note\n  # dsc-config:group B\n  # dsc-config:owned x.b,y\n  b: 1\n",
		},
		{
			name: "last key without a final line break",
			src:  "a: 1\nb: 2",
			ops:  []markerOp{setMarker("b", "B", "b")},
			want: "a: 1\n# dsc-config:group B\n# dsc-config:owned b\nb: 2",
		},
		{
			name: "after a blank line",
			src:  "a: 1\n\nb: 2\n",
			ops:  []markerOp{setMarker("b", "B", "b")},
			want: "a: 1\n\n# dsc-config:group B\n# dsc-config:owned b\nb: 2\n",
		},
		{
			name: "below a header",
			src:  genHeader + "a: 1\n",
			ops:  []markerOp{setMarker("a", "A", "a")},
			want: genHeader + "# dsc-config:group A\n# dsc-config:owned a\na: 1\n",
		},
		{
			name: "replace label and ids",
			src:  "a: 1\n# dsc-config:group Old\n# dsc-config:owned old\nb: 2\n",
			ops:  []markerOp{setMarker("b", "New", "new")},
			want: "a: 1\n# dsc-config:group New\n# dsc-config:owned new\nb: 2\n",
		},
		{
			name: "label an unlabelled marker below a user comment",
			src:  "a: 1\n# user note\n# dsc-config:owned old\nb: 2\n",
			ops:  []markerOp{setMarker("b", "New", "new")},
			want: "a: 1\n# user note\n# dsc-config:group New\n# dsc-config:owned new\nb: 2\n",
		},
		{
			name: "two labels collapse into one",
			src:  "# dsc-config:group One\n# dsc-config:group Two\n# dsc-config:owned a\na: 1\n",
			ops:  []markerOp{setMarker("a", "Three", "a")},
			want: "# dsc-config:group Three\n# dsc-config:owned a\na: 1\n",
		},
		{
			name: "user comment with tabs stays",
			src:  "a: 1\n#\tuser\tnote\nb: 2\n",
			ops:  []markerOp{setMarker("b", "B", "b")},
			want: "a: 1\n#\tuser\tnote\n# dsc-config:group B\n# dsc-config:owned b\nb: 2\n",
		},
		{
			name: "delete keeps the user comment above an unlabelled marker",
			src:  "a: 1\n# user note\n# dsc-config:owned old\nb: 2\n",
			ops:  []markerOp{deleteMarker("b")},
			want: "a: 1\n# user note\nb: 2\n",
		},
		{
			name: "delete keeps a terminator",
			src:  "a: 1\n# dsc-config:end\n# dsc-config:group G\n# dsc-config:owned x\nb: 2\n",
			ops:  []markerOp{deleteMarker("b")},
			want: "a: 1\n# dsc-config:end\nb: 2\n",
		},
		{
			name: "delete without a marker",
			src:  "a: 1\n# user note\nb: 2\n",
			ops:  []markerOp{deleteMarker("b")},
			want: "a: 1\n# user note\nb: 2\n",
		},
		{
			name: "replace a marker above a user comment",
			src:  "a: 1\n# dsc-config:group G\n# dsc-config:owned old\n# user note\nb: 2\n",
			ops:  []markerOp{setMarker("b", "New", "new")},
			want: "a: 1\n# user note\n# dsc-config:group New\n# dsc-config:owned new\nb: 2\n",
		},
		{
			name: "delete a marker above a user comment",
			src:  "a: 1\n# dsc-config:group G\n# dsc-config:owned old\n# user note\nb: 2\n",
			ops:  []markerOp{deleteMarker("b")},
			want: "a: 1\n# user note\nb: 2\n",
		},
		{
			name: "delete markers on both sides of a user comment",
			src:  "a: 1\n# dsc-config:owned old\n# user note\n# dsc-config:group G\n# dsc-config:owned new\nb: 2\n",
			ops:  []markerOp{deleteMarker("b")},
			want: "a: 1\n# user note\nb: 2\n",
		},
		{
			name: "scope end in a head comment that already holds one",
			src:  "a: 1\n# dsc-config:end\n# user note\n# dsc-config:owned x\nb: 2\n",
			ops:  []markerOp{setScopeEnd("b")},
			want: "a: 1\n# dsc-config:end\n# user note\n# dsc-config:owned x\nb: 2\n",
		},
		{
			name: "delete scope end above a user comment",
			src:  "a: 1\n# dsc-config:end\n# user note\nb: 2\n",
			ops:  []markerOp{deleteScopeEnd("b")},
			want: "a: 1\n# user note\nb: 2\n",
		},
		{
			name: "scope end",
			src:  "a:\n  b: 1\n  c: 2\n",
			ops:  []markerOp{setScopeEnd("a.c")},
			want: "a:\n  b: 1\n  # dsc-config:end\n  c: 2\n",
		},
		{
			name: "scope end goes above a label",
			src:  "a: 1\n# dsc-config:group G\n# dsc-config:owned x\nb: 2\n",
			ops:  []markerOp{setScopeEnd("b")},
			want: "a: 1\n# dsc-config:end\n# dsc-config:group G\n# dsc-config:owned x\nb: 2\n",
		},
		{
			name: "set marker keeps a scope end",
			src:  "a: 1\n# dsc-config:end\nb: 2\n",
			ops:  []markerOp{setMarker("b", "B", "b")},
			want: "a: 1\n# dsc-config:end\n# dsc-config:group B\n# dsc-config:owned b\nb: 2\n",
		},
		{
			name: "delete scope end",
			src:  "a: 1\n# user note\n# dsc-config:end\nb: 2\n",
			ops:  []markerOp{deleteScopeEnd("b")},
			want: "a: 1\n# user note\nb: 2\n",
		},
		{
			name: "marker then delete",
			src:  "a:\n  b: 1\n\n  c: 2\n",
			ops:  []markerOp{setMarker("a.c", "C", "c"), deleteMarker("a.c")},
			want: "a:\n  b: 1\n\n  c: 2\n",
		},
	}
	variants := []struct {
		name string
		form func(string) string
	}{
		{"lf", func(s string) string { return s }},
		{"crlf", func(s string) string { return string(toCRLF([]byte(s))) }},
		{"bom", func(s string) string { return utf8BOM + s }},
	}
	for _, tt := range tests {
		for _, v := range variants {
			t.Run(tt.name+"/"+v.name, func(t *testing.T) {
				d := mustParse(t, []byte(v.form(tt.src)))
				for _, op := range tt.ops {
					if err := op(d, t); err != nil {
						t.Fatal(err)
					}
				}
				want := v.form(tt.want)
				if got := string(mustWrite(t, d)); got != want {
					t.Fatalf("got\n%q\nwant\n%q", got, want)
				}
				for _, op := range tt.ops[len(tt.ops)-1:] {
					if err := op(d, t); err != nil {
						t.Fatal(err)
					}
				}
				if got := string(mustWrite(t, d)); got != want {
					t.Errorf("repeating the last edit changed the bytes:\n%q", got)
				}
			})
		}
	}
}

// TestMarkerKeepsTheKeyLineBreak writes a new line with the break of the key line, not the file's.
func TestMarkerKeepsTheKeyLineBreak(t *testing.T) {
	d := mustParse(t, []byte("a: 1\nb: 2\r\n"))
	if err := d.SetScopeEnd(mustPath(t, "b")); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustWrite(t, d)), "a: 1\n# dsc-config:end\r\nb: 2\r\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestMarkerEditRefusals checks the typed errors, and that a refused edit leaves the document as it was.
func TestMarkerEditRefusals(t *testing.T) {
	const src = "a:\n  b: 1\nl:\n  - k: 1\nf: {k: 1}\n"
	tests := []struct {
		name string
		op   markerOp
		want error
	}{
		{"sequence item", setMarker("l[0].k", "K", "k"), ErrMarkerPosition},
		{"flow mapping", setMarker("f.k", "K", "k"), ErrMarkerPosition},
		{"flow mapping delete", deleteMarker("f.k"), ErrMarkerPosition},
		{"flow mapping scope end", setScopeEnd("f.k"), ErrMarkerPosition},
		{"sequence scope end delete", deleteScopeEnd("l[0].k"), ErrMarkerPosition},
		{"missing key", setMarker("a.z", "Z", "z"), ErrNotFound},
		{"empty label", setMarker("a.b", " ", "b"), ErrInvalidMarker},
		{"label with a line break", setMarker("a.b", "B\nc: 1", "b"), ErrInvalidMarker},
		{"no ids", setMarker("a.b", "B"), ErrInvalidMarker},
		{"id with the separator", setMarker("a.b", "B", "x,y"), ErrInvalidMarker},
		{"id with a space", setMarker("a.b", "B", "x y"), ErrInvalidMarker},
		{"empty id", setMarker("a.b", "B", ""), ErrInvalidMarker},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, []byte(src))
			if err := tt.op(d, t); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			assertUnchangedAfterRefusal(t, d, src)
		})
	}
}

// TestMarkerReadBack writes markers and a terminator after a pending Set: Write's self-check accepts
// them, and OwnedMarkers reads back exactly the written ids and scopes.
func TestMarkerReadBack(t *testing.T) {
	src := genHeader + "top:\n  a: 1\n  b: 2\n  c: 3\n  d: 4\nother: x\n"
	d := mustParse(t, []byte(src))
	if err := d.Set(mustPath(t, "top.b"), 5); err != nil {
		t.Fatal(err)
	}
	for _, op := range []markerOp{
		setMarker("top.a", "A", "x.a", "x.b"),
		setScopeEnd("top.c"),
		setMarker("other", "Other", "o"),
	} {
		if err := op(d, t); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Set(mustPath(t, "top.d"), 6); err != nil {
		t.Fatal(err)
	}
	out := mustParse(t, mustWrite(t, d))
	got := summarizeMarkers(out.OwnedMarkers())
	want := []markerSummary{
		{path: "top.a", line: 6, ids: []string{"x.a", "x.b"}, scope: []string{"top.a", "top.b"}},
		{path: "other", line: 13, ids: []string{"o"}, scope: []string{"other"}},
	}
	if !slices.EqualFunc(got, want, func(a, b markerSummary) bool {
		return a.path == b.path && a.line == b.line && slices.Equal(a.ids, b.ids) && slices.Equal(a.scope, b.scope)
	}) {
		t.Errorf("markers = %+v, want %+v", got, want)
	}
	if v, err := out.Lookup(mustPath(t, "top.d")); err != nil || v.Value != "6" {
		t.Errorf("top.d = %v, %v; want 6", v, err)
	}
}

// TestCorpusMarkerUndo sets and deletes a marker at every top-level key and at the first and last key
// below each mapping-valued one: the marker reads back, and the delete restores the bytes.
func TestCorpusMarkerUndo(t *testing.T) {
	const label, id = "Corpus", "corpus.id"
	for _, file := range corpusFiles(t) {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()
			src := readFile(t, file)
			for _, p := range corpusMarkerKeys(mustParse(t, src)) {
				d := mustParse(t, src)
				if err := d.SetMarker(p, label, []string{id}); err != nil {
					t.Errorf("SetMarker(%s): %v", p, err)
					continue
				}
				marked := mustParse(t, mustWrite(t, d))
				if !slices.ContainsFunc(marked.markers(marked.root), func(m OwnedMarker) bool { return slices.Equal(m.Path, p) }) {
					t.Errorf("SetMarker(%s): marker not read back", p)
				}
				if err := d.DeleteMarker(p); err != nil {
					t.Errorf("DeleteMarker(%s): %v", p, err)
					continue
				}
				if got := mustWrite(t, d); !bytes.Equal(got, src) {
					t.Errorf("SetMarker then DeleteMarker at %s changed the bytes", p)
				}
			}
		})
	}
}

// corpusMarkerKeys returns the top-level keys of d and the first and last key of each block mapping
// below one.
func corpusMarkerKeys(d *Document) []Path {
	var out []Path
	for _, k := range topLevelKeys(d) {
		p := Path{Key(k)}
		out = append(out, p)
		_, v := child(d.root.Content[0], Key(k))
		if v.Kind != yaml.MappingNode || v.Style&yaml.FlowStyle != 0 || len(v.Content) == 0 {
			continue
		}
		for _, key := range []*yaml.Node{v.Content[0], v.Content[len(v.Content)-2]} {
			if key.Kind == yaml.ScalarNode && key.Tag != mergeTag {
				out = append(out, Path{Key(k), Key(key.Value)})
			}
		}
	}
	return out
}
