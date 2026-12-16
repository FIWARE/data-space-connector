package overrides

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	repoRoot          = "../../.."
	k3sDir            = repoRoot + "/k3s"
	chartValues       = repoRoot + "/charts/data-space-connector/values.yaml"
	trustAnchorValues = repoRoot + "/charts/trust-anchor/values.yaml"
	providerFile      = k3sDir + "/provider.yaml"
	// editKey and editValue are the key the one-edit variant adds under the root.
	editKey   = "zzOverride"
	editValue = 1
	// editedValue replaces a rendered-over-loaded unit in the fourth variant.
	editedValue = "zz-edited"
)

// requiredCorpus guards against a moved k3s directory letting the corpus test pass vacuously.
var requiredCorpus = []string{"provider.yaml", "consumer.yaml", "trust-anchor.yaml", "dsp-consumer.yaml"}

// corpusFiles are the values files a user may load: k3s/*.yaml and both charts' values.
func corpusFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(k3sDir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range requiredCorpus {
		if !slices.Contains(files, filepath.Join(k3sDir, name)) {
			t.Fatalf("corpus file %s missing", name)
		}
	}
	return append(files, chartValues, trustAnchorValues)
}

// embedded returns the shipped bundles.
func embedded(t *testing.T) []model.Bundle {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	return bs
}

// loaded loads src and returns the result with the bundle it was classified against.
func loaded(t *testing.T, src []byte, name string) (*load.Result, model.Bundle) {
	t.Helper()
	bs := embedded(t)
	res, err := load.Load(src, name, bs, load.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bs {
		if b.Chart == res.Report.Chart && b.Version == res.Report.ChartVersion {
			return res, b
		}
	}
	t.Fatalf("no bundle %s %s", res.Report.Chart, res.Report.ChartVersion)
	return nil, model.Bundle{}
}

// rendered renders the answers res back-derives, plus extra, over the layer l. A chart without foundations renders
// nothing.
func rendered(t *testing.T, b model.Bundle, res *load.Result, l Layer, extra map[string]any) render.Tree {
	t.Helper()
	if len(b.Foundations) == 0 {
		return render.Tree{}
	}
	answers := load.SeedAnswers(res.Report, nil)
	for k, v := range extra {
		answers[k] = v
	}
	tree, err := render.Render(b, profile.Profile{Answers: answers}, render.Options{Overrides: l.Result()})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// composed composes l with tree and fails the test on error.
func composed(t *testing.T, l Layer, tree render.Tree) Composed {
	t.Helper()
	c, err := Compose(l, tree)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// withSet is src with value set at p through roundtrip, the expectation of an editor edit at p.
func withSet(t *testing.T, src []byte, p roundtrip.Path, value any) []byte {
	t.Helper()
	d, err := roundtrip.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Set(p, value); err != nil {
		t.Fatal(err)
	}
	out, err := d.Write()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestCorpusEditorPath runs the Expert editor's path over every corpus file with a real render (acceptance 2): an
// unchanged save, the same through the diff, one added key, and one edited rendered-over-loaded unit.
func TestCorpusEditorPath(t *testing.T) {
	for _, path := range corpusFiles(t) {
		t.Run(filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path), func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			res, b := loaded(t, src, filepath.Base(path))
			l, err := FromLoad(res, b.Guard())
			if err != nil {
				t.Fatal(err)
			}
			tree := rendered(t, b, res, l, nil)
			c := composed(t, l, tree)

			t.Run("unchanged", func(t *testing.T) {
				got, rep, err := Replace(l, c.Bytes, c)
				if err != nil {
					t.Fatal(err)
				}
				assertBytes(t, got.Bytes(), src)
				if len(rep.Hand)+len(rep.Removed)+len(rep.Rerendered) > 0 {
					t.Errorf("report = %+v, want empty", rep)
				}
				assertBytes(t, composed(t, got, tree).Bytes, c.Bytes)
			})
			t.Run("unchanged through the diff", func(t *testing.T) {
				got, rep, err := replaceDiff(l, c.Bytes, c)
				if err != nil {
					t.Fatal(err)
				}
				assertBytes(t, got.Bytes(), src)
				if len(got.Hand()) > 0 || len(rep.Removed)+len(rep.Rerendered) > 0 {
					t.Errorf("hand %v, report %+v, want none", got.Hand(), rep)
				}
			})
			t.Run("one edit", func(t *testing.T) {
				edit := roundtrip.Path{roundtrip.Key(editKey)}
				got, _, err := Replace(l, withSet(t, c.Bytes, edit, editValue), c)
				if err != nil {
					t.Fatal(err)
				}
				assertBytes(t, got.Bytes(), withSet(t, src, edit, editValue))
				if want := []string{editKey}; !slices.Equal(got.Hand(), want) {
					t.Errorf("hand = %v, want %v", got.Hand(), want)
				}
				// Stable: the next render composes a file whose unchanged save gives the same layer back.
				again := composed(t, got, rendered(t, b, res, got, nil))
				back, _, err := replaceDiff(got, again.Bytes, again)
				if err != nil {
					t.Fatal(err)
				}
				assertBytes(t, back.Bytes(), got.Bytes())
			})
			u, ok := renderedOverLoaded(t, l, c)
			if !ok {
				return
			}
			t.Run("edit a rendered-over-loaded unit", func(t *testing.T) {
				text := withSet(t, c.Bytes, u.Path, editedValue)
				got, _, err := Replace(l, text, c)
				if err != nil {
					t.Fatal(err)
				}
				assertBytes(t, got.Bytes(), withSet(t, src, u.Path, editedValue))
				if want := []string{u.Path.String()}; !slices.Equal(got.Hand(), want) {
					t.Errorf("hand = %v, want %v", got.Hand(), want)
				}
			})
		})
	}
}

// renderedOverLoaded is the first scalar unit the render wrote over a different loaded value.
func renderedOverLoaded(t *testing.T, l Layer, c Composed) (RenderedUnit, bool) {
	t.Helper()
	cd, err := roundtrip.Parse(c.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range c.Rendered {
		if !u.Prior {
			continue
		}
		was, _ := roundtrip.PairSpan(l.doc, u.Path)
		now, _ := roundtrip.PairSpan(cd, u.Path)
		if n, err := cd.Lookup(u.Path); err == nil && n.Kind == yaml.ScalarNode && !bytes.Equal(was, now) {
			return u, true
		}
	}
	return RenderedUnit{}, false
}

// assertBytes fails when got differs from want, naming the first differing line.
func assertBytes(t *testing.T, got, want []byte) {
	t.Helper()
	if bytes.Equal(got, want) {
		return
	}
	gl, wl := bytes.Split(got, []byte(lf)), bytes.Split(want, []byte(lf))
	for i := range max(len(gl), len(wl)) {
		var g, w []byte
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if !bytes.Equal(g, w) {
			t.Fatalf("bytes differ at line %d:\n got: %q\nwant: %q", i+1, g, w)
		}
	}
	t.Fatalf("bytes differ (%d vs %d bytes)", len(got), len(want))
}
