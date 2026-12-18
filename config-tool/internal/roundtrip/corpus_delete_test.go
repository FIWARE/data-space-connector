package roundtrip

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestCorpusDelete deletes every top-level key of every corpus file in turn: the output re-parses,
// the key is gone and every other top-level pair keeps its bytes. The new last pair of a file
// without a final line break loses its own, so the file still ends without one.
func TestCorpusDelete(t *testing.T) {
	for _, file := range corpusFiles(t) {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()
			src := readFile(t, file)
			orig := mustParse(t, src)
			keys := topLevelKeys(orig)
			if len(keys) == 0 {
				t.Fatal("no top-level keys")
			}
			spans := map[string][]byte{}
			for _, k := range keys {
				spans[k], _ = PairSpan(orig, Path{Key(k)})
			}
			openEnd := !bytes.HasSuffix(src, []byte(lineFeed))
			for i, k := range keys {
				d := mustParse(t, src)
				if err := d.Delete(Path{Key(k)}); err != nil {
					t.Errorf("Delete(%s): %v", k, err)
					continue
				}
				out := mustParse(t, mustWrite(t, d))
				if _, err := out.Lookup(Path{Key(k)}); !errors.Is(err, ErrNotFound) {
					t.Errorf("Delete(%s): Lookup after = %v, want ErrNotFound", k, err)
				}
				for j, other := range keys {
					if other == k {
						continue
					}
					want := spans[other]
					if openEnd && i == len(keys)-1 && j == i-1 {
						want = bytes.TrimSuffix(bytes.TrimSuffix(want, []byte(lineFeed)), []byte("\r"))
					}
					if got, _ := PairSpan(out, Path{Key(other)}); !bytes.Equal(got, want) {
						t.Errorf("Delete(%s) changed %s:\n%q\nwant\n%q", k, other, got, want)
					}
				}
			}
		})
	}
}

// topLevelKeys lists the root mapping's keys that occur once and are not merge keys.
func topLevelKeys(d *Document) []string {
	if isEmptyDoc(d.root) {
		return nil
	}
	m := d.root.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil
	}
	var dups []string
	for _, p := range DuplicateKeys(d) {
		if len(p) == 1 {
			dups = append(dups, p.String())
		}
	}
	var keys []string
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Tag != mergeTag && !slices.Contains(dups, k.Value) {
			keys = append(keys, k.Value)
		}
	}
	return keys
}
