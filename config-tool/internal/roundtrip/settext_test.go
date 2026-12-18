package roundtrip

import (
	"errors"
	"path/filepath"
	"testing"
)

// typedMap is user text with a comment, a single-quoted scalar and keys out of order.
const typedMap = "# picked by hand\nzeta: 'quoted value'\nalpha:\n  - x   # spaced comment\n  - {k: v}\n"

func TestSetText(t *testing.T) {
	tests := []struct {
		name, src, path, value, want string
	}{
		{name: "map replaces a nested value", src: "a:\n  b:\n    c: 1\n  d: 2\n", path: "a.b", value: typedMap,
			want: "a:\n  b:\n    # picked by hand\n    zeta: 'quoted value'\n    alpha:\n      - x   # spaced comment\n      - {k: v}\n  d: 2\n"},
		{name: "map creates a nested key", src: "a:\n  d: 2\n", path: "a.b.c", value: typedMap,
			want: "a:\n  d: 2\n  b:\n    c:\n      # picked by hand\n      zeta: 'quoted value'\n      alpha:\n        - x   # spaced comment\n        - {k: v}\n"},
		{name: "map into an empty document", src: "", path: "a", value: "y: 1\nx: 2\n", want: "a:\n  y: 1\n  x: 2\n"},
		{name: "indented text is moved left", src: "a: 1\n", path: "a", value: "      y: 1\n      x: 2\n", want: "a:\n  y: 1\n  x: 2\n"},
		{name: "map keeps the value's own column", src: "a:\n    old: 1\n", path: "a", value: "new: 2\n", want: "a:\n    new: 2\n"},
		{name: "flow list stays on the key line", src: "a: 1 # c\nb: 2\n", path: "a", value: "[x, 'y', {z: 1}]\n", want: "a: [x, 'y', {z: 1}] # c\nb: 2\n"},
		{name: "scalar replaces a map", src: "a:\n  x: 1\nb: 2\n", path: "a", value: "\"text\"", want: "a: \"text\"\nb: 2\n"},
		{name: "own comment replaces the line comment", src: "a: 1 # old\n", path: "a", value: "2 # new", want: "a: 2 # new\n"},
		{name: "map keeps the key line comment", src: "a: &x # c\n  y: 1\n", path: "a", value: "z: 2", want: "a: # c\n  z: 2\n"},
		{name: "block scalar starts on the key line", src: "a: 1\n", path: "a", value: "|\n  line one\n  line two\n", want: "a: |\n  line one\n  line two\n"},
		{name: "multi-line flow list", src: "m:\n  a: 1\n", path: "m.a", value: "[\n  one,\n  two\n]", want: "m:\n  a: [\n      one,\n      two\n    ]\n"},
		{name: "list in an indentless document", src: "l:\n- x\nm: 1\n", path: "m", value: "- a\n- b\n", want: "l:\n- x\nm:\n- a\n- b\n"},
		{name: "CRLF document gets CRLF lines", src: "a:\r\n  b: 1\r\n", path: "a.b", value: "x: 1\ny: 2\n", want: "a:\r\n  b:\r\n    x: 1\r\n    y: 2\r\n"},
		{name: "CRLF text into an LF document", src: "a: 1\n", path: "a", value: "x: 1\r\ny: 2\r\n", want: "a:\n  x: 1\n  y: 2\n"},
		{name: "no trailing newline", src: "a: 1\nb: 2", path: "b", value: "x: 1", want: "a: 1\nb:\n  x: 1"},
		{name: "flow mapping one-line value", src: "m: {a: 1, b: 2}\n", path: "m.a", value: "[x, y]", want: "m: {a: [x, y], b: 2}\n"},
		{name: "keep block scalar keeps its trailing blank lines", src: "a: 1\nb: 2\n", path: "a", value: "|+\n  x\n\n", want: "a: |+\n  x\n\nb: 2\n"},
		{name: "trailing blank lines of a clipped scalar go", src: "a: 1\n", path: "a", value: "|\n  x\n\n\n", want: "a: |\n  x\n"},
		{name: "block scalar header comment stays for a scalar", src: "a: | # c\n  x\n", path: "a", value: "2", want: "a: 2 # c\n"},
		{name: "block scalar header comment stays for a map", src: "a: >- # c\n  x\nb: 1\n", path: "a", value: "z: 1", want: "a: # c\n  z: 1\nb: 1\n"},
		{name: "block scalar header comment stays for a block scalar", src: "a: >- # c\n  x\nb: 1\n", path: "a", value: "|\n  y\n", want: "a: | # c\n  y\nb: 1\n"},
		{name: "comment inside a multi-line flow value goes", src: "a: [ # c\n  x\n]\nb: 1\n", path: "a", value: "2", want: "a: 2\nb: 1\n"},
		{name: "list item mapping", src: "l:\n  - a: 1\n    b: 2\n", path: "l[0].b", value: "k: v", want: "l:\n  - a: 1\n    b:\n      k: v\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, []byte(tt.src))
			if err := d.SetText(mustPath(t, tt.path), []byte(tt.value)); err != nil {
				t.Fatalf("SetText: %v", err)
			}
			if got := string(mustWrite(t, d)); got != tt.want {
				t.Errorf("Write =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestSetTextEqualBytesMakeNoEdit(t *testing.T) {
	tests := []struct{ name, src, path, value string }{
		{name: "scalar", src: "a: 'x' # c\n", path: "a", value: "'x'"},
		{name: "map", src: "a:\n  b: 1 # c\n  # d\n  c: [1]\n", path: "a", value: "b: 1 # c\n# d\nc: [1]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, []byte(tt.src))
			if err := d.SetText(mustPath(t, tt.path), []byte(tt.value)); err != nil {
				t.Fatal(err)
			}
			if got := string(mustWrite(t, d)); got != tt.src {
				t.Errorf("Write = %q, want the source unchanged", got)
			}
		})
	}
}

func TestSetTextRefusals(t *testing.T) {
	anchors := string(readFile(t, filepath.Join(testdataDir, "anchors.yaml")))
	tests := []struct {
		name, src, path, value string
		want                   error
	}{
		{name: "multi-line into a flow mapping", src: "m: {a: 1}\n", path: "m.a", value: "x: 1\ny: 2\n", want: ErrFlowContext},
		{name: "multi-line new key in a flow mapping", src: "m: {a: 1}\n", path: "m.b", value: "- x\n- y\n", want: ErrFlowContext},
		{name: "two documents", src: "a: 1\n", path: "a", value: "x: 1\n---\ny: 2\n", want: ErrMultiDocument},
		{name: "invalid YAML", src: "a: 1\n", path: "a", value: "x: [1,\n", want: ErrInvalidValue},
		{name: "empty text", src: "a: 1\n", path: "a", value: "  \n# only a comment\n", want: ErrInvalidValue},
		{name: "document marker", src: "a: 1\n", path: "a", value: "---\nx: 1\n", want: ErrInvalidValue},
		{name: "root", src: "a: 1\n", path: "", value: "1", want: ErrInvalidPath},
		{name: "list element", src: "l: [1]\n", path: "l[0]", value: "2", want: ErrInvalidPath},
		{name: "through an alias", src: anchors, path: "consumer.image", value: "x", want: ErrAliasPath},
		{name: "inherited key", src: anchors, path: "provider.image", value: "x", want: ErrMergeKey},
		{name: "merge key", src: anchors, path: "provider.<<", value: "{}", want: ErrMergeKey},
		{name: "anchor in use", src: anchors, path: "defaults", value: "x: 1", want: ErrAnchorInUse},
		{name: "keep block scalar before a blank line", src: "a: 1\n\nb: 2\n", path: "a", value: "|+\n  x\n", want: ErrPatchVerification},
		{name: "below a scalar", src: "a: 1\n", path: "a.b", value: "x", want: ErrNotMapping},
		{name: "new key before a blank line", src: "m:\n  k: 1\n\nb: 2\n", path: "m.z", value: "|+\n  x\n", want: ErrPatchVerification},
		{name: "new parent before a blank line", src: "m:\n  k: 1\n\nb: 2\n", path: "m.x.y", value: "|+\n  x\n", want: ErrPatchVerification},
		{name: "indentation indicator", src: "a: 1\n", path: "b", value: "|2\n    x\n", want: ErrUnsupportedScalar},
		{name: "indentation indicator after chomping", src: "a: 1\n", path: "a", value: ">-1\n  x\n", want: ErrUnsupportedScalar},
		{name: "indentation indicator with a tag", src: "a: 1\n", path: "a", value: "!!str |2 # c\n    x\n", want: ErrUnsupportedScalar},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, []byte(tt.src))
			if err := d.SetText(mustPath(t, tt.path), []byte(tt.value)); !errors.Is(err, tt.want) {
				t.Fatalf("SetText = %v, want %v", err, tt.want)
			}
			assertUnchangedAfterRefusal(t, d, tt.src)
		})
	}
}
