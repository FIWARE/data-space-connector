package overrides

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// changedAnswer is a foundation the provider file back-derives, and changedValue a value that differs from its.
	changedAnswer = "dataspace.tirAddress"
	changedValue  = "http://tir.changed.example.org"
	// handValue is the value hand edits write over an owned leaf.
	handValue = "hand-made"
)

// path parses a path literal and fails the test on error.
func path(t *testing.T, s string) roundtrip.Path {
	t.Helper()
	p, err := roundtrip.ParsePath(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fixture is a layer over src whose report lists unknown as the loaded overrides; the root is the document's.
func fixture(t *testing.T, src string, unknown ...string) Layer {
	t.Helper()
	l, err := FromLoad(fixtureResult(t, src, unknown...), embedded(t)[0].Guard())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// fixtureResult is a load result over src whose report lists unknown as unknown entries.
func fixtureResult(t *testing.T, src string, unknown ...string) *load.Result {
	t.Helper()
	d, err := roundtrip.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	res := &load.Result{Doc: d}
	for _, u := range unknown {
		res.Report.Unknown = append(res.Report.Unknown, load.Entry{Path: u})
	}
	return res
}

// tree is a render tree of the given leaves, in path order.
func tree(t *testing.T, leaves map[string]any) render.Tree {
	t.Helper()
	var tr render.Tree
	for _, k := range slices.Sorted(maps.Keys(leaves)) {
		tr.Leaves = append(tr.Leaves, render.Leaf{Path: path(t, k), Value: leaves[k]})
	}
	return tr
}

// span is the bytes of the pair at the file path s in src.
func span(t *testing.T, src []byte, s string) []byte {
	t.Helper()
	d, err := roundtrip.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := roundtrip.PairSpan(d, path(t, s))
	if !ok {
		t.Fatalf("no pair %s in\n%s", s, src)
	}
	return b
}

// find returns the override at the file path s.
func find(t *testing.T, os []Override, s string) Override {
	t.Helper()
	for _, o := range os {
		if o.Path == s {
			return o
		}
	}
	t.Fatalf("no override %s in %+v", s, os)
	return Override{}
}

// must returns a function that fails the test on err, so it can wrap a mutator's results.
func must(t *testing.T) func(Layer, error) Layer {
	t.Helper()
	return func(l Layer, err error) Layer {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
}

// providerLayer loads k3s/provider.yaml into a layer.
func providerLayer(t *testing.T) ([]byte, *load.Result, model.Bundle, Layer) {
	t.Helper()
	src, err := os.ReadFile(providerFile)
	if err != nil {
		t.Fatal(err)
	}
	res, b := loaded(t, src, "provider.yaml")
	l, err := FromLoad(res, b.Guard())
	if err != nil {
		t.Fatal(err)
	}
	return src, res, b, l
}

// TestAdvancedKeySurvives is acceptance 1: a key no question renders is written verbatim, survives a changed
// foundation and is listed as a hand override.
func TestAdvancedKeySurvives(t *testing.T) {
	const key = "identityhub.deployment.replicaCount"
	_, res, b, l := providerLayer(t)
	l = must(t)(l.Set(path(t, key), 3))
	want := span(t, l.Bytes(), key)

	before := composed(t, l, rendered(t, b, res, l, nil))
	after := composed(t, l, rendered(t, b, res, l, map[string]any{changedAnswer: changedValue}))
	if bytes.Equal(before.Bytes, after.Bytes) {
		t.Fatal("changing " + changedAnswer + " changed nothing")
	}
	for _, c := range []Composed{before, after} {
		if got := span(t, c.Bytes, key); !bytes.Equal(got, want) {
			t.Errorf("composed %q, want %q", got, want)
		}
	}
	if o := find(t, l.List(rendered(t, b, res, l, nil)), key); o.Origin != OriginHand || o.Conflict {
		t.Errorf("override = %+v, want a hand override without conflict", o)
	}
}

// TestHandSetOnOwnedLeafPins checks that a hand edit of a rendered leaf wins and is flagged as a conflict.
func TestHandSetOnOwnedLeafPins(t *testing.T) {
	_, res, b, l := providerLayer(t)
	leaf, ok := firstStringLeaf(rendered(t, b, res, l, nil))
	if !ok {
		t.Fatal("the provider render writes no string leaf")
	}
	l = must(t)(l.Set(leaf, handValue))
	tr := rendered(t, b, res, l, nil)
	c := composed(t, l, tr)
	if got, want := span(t, c.Bytes, leaf.String()), span(t, l.Bytes(), leaf.String()); !bytes.Equal(got, want) {
		t.Errorf("composed %q, want the hand bytes %q", got, want)
	}
	if o := find(t, l.List(tr), leaf.String()); o.Origin != OriginHand || !o.Conflict {
		t.Errorf("override = %+v, want a hand conflict", o)
	}
}

// firstStringLeaf is the path of tr's first unpinned string leaf outside a list, which the render owns whole.
func firstStringLeaf(tr render.Tree) (roundtrip.Path, bool) {
	for _, leaf := range tr.Leaves {
		if _, ok := leaf.Value.(string); ok && !leaf.Provenance.Pinned && slices.IndexFunc(leaf.Path, isIndex) < 0 {
			return leaf.Path, true
		}
	}
	return nil, false
}

// TestSetTextKeepsBytes checks that a typed YAML value keeps its comment and quoting, re-indented only.
func TestSetTextKeepsBytes(t *testing.T) {
	l := must(t)(Empty(model.Guard{}).SetText(path(t, "extra.config"), []byte("# typed\nname: 'quoted'\nport: 80\n")))
	c := composed(t, l, render.Tree{})
	want := "extra:\n  config:\n    # typed\n    name: 'quoted'\n    port: 80\n"
	if string(c.Bytes) != want {
		t.Errorf("composed:\n%s\nwant:\n%s", c.Bytes, want)
	}
	if os := l.List(render.Tree{}); len(os) != 1 || os[0].Path != "extra.config" || os[0].Origin != OriginHand {
		t.Errorf("overrides = %+v, want one hand override at extra.config", os)
	}
}

// TestSetEqualValue checks the rule for a value equal to the current one (ADR 0047 §5), one row per kind of path.
func TestSetEqualValue(t *testing.T) {
	const src = "owned: a # rendered\nextra: keep\nextram:\n  sub: keep\n"
	owned := tree(t, map[string]any{"owned": "a"})
	for _, tc := range []struct {
		name      string
		prior     func(Layer) Layer
		path      string
		listed    string
		value     any
		changed   bool
		hand      []string
		origin    Origin
		conflict  bool
		unchanged bool
	}{
		{name: "a key the layer lacks", path: "added", value: 5, changed: true, hand: []string{"added"}, origin: OriginHand},
		{name: "a loaded owned leaf", path: "owned", value: "a", hand: []string{"owned"}, origin: OriginHand, conflict: true},
		{name: "a live loaded override", path: "extra", value: "keep", origin: OriginLoaded},
		{name: "below a live loaded override", path: "extram.sub", listed: "extram", value: "keep", origin: OriginLoaded},
		{name: "a hand path", path: "added", value: 5, changed: false, hand: []string{"added"}, origin: OriginHand,
			prior: func(l Layer) Layer { return must(t)(l.Set(path(t, "added"), 5)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t, src, "extra", "extram")
			if tc.prior != nil {
				l = tc.prior(l)
			}
			if tc.listed == "" {
				tc.listed = tc.path
			}
			got := must(t)(l.Set(path(t, tc.path), tc.value))
			if changed := !bytes.Equal(got.Bytes(), l.Bytes()); changed != tc.changed {
				t.Errorf("bytes changed = %v, want %v:\n%s", changed, tc.changed, got.Bytes())
			}
			if !slices.Equal(got.Hand(), tc.hand) {
				t.Errorf("hand = %v, want %v", got.Hand(), tc.hand)
			}
			if o := find(t, got.List(owned), tc.listed); o.Origin != tc.origin || o.Conflict != tc.conflict {
				t.Errorf("override = %+v, want origin %s, conflict %v", o, tc.origin, tc.conflict)
			}
		})
	}
}

// TestListSkippedLine checks that a skipped override is listed at its current line after an edit moves it.
func TestListSkippedLine(t *testing.T) {
	const src = "first: 1\ndup: a\ndup: b\n"
	for _, tc := range []struct {
		name  string
		edit  func(Layer) Layer
		shift int
	}{
		{name: "no edit", edit: func(l Layer) Layer { return l }},
		{name: "lines added above", shift: 3,
			edit: func(l Layer) Layer { return must(t)(l.SetText(path(t, "first"), []byte("x: 1\ny: 2\nz: 3\n"))) }},
		{name: "lines added below", edit: func(l Layer) Layer { return must(t)(l.Set(path(t, "last"), 1)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := fixtureResult(t, src)
			res.Report.Skipped = load.SkippedEntries(res.Doc)
			if len(res.Report.Skipped) != 1 {
				t.Fatalf("skipped = %+v, want one entry", res.Report.Skipped)
			}
			loaded := res.Report.Skipped[0]
			l, err := FromLoad(res, embedded(t)[0].Guard())
			if err != nil {
				t.Fatal(err)
			}
			if o := find(t, tc.edit(l).List(render.Tree{}), loaded.Path); o.Line != loaded.Line+tc.shift {
				t.Errorf("line = %d, want %d", o.Line, loaded.Line+tc.shift)
			}
		})
	}
}

// TestRemove checks that removing a hand edit over a loaded value restores it byte for byte, and that a hand-only key
// and a loaded override are deleted.
func TestRemove(t *testing.T) {
	const src = "# head\nname: 'quoted' # kept\nblock:\n  # inner comment\n  a: 1 # line\n  b: [x, y]\nextra: keep\n"
	for _, tc := range []struct {
		name string
		edit func(Layer) Layer
		path string
		want string
	}{
		{name: "a single-quoted scalar", path: "name", want: src,
			edit: func(l Layer) Layer { return must(t)(l.Set(path(t, "name"), "other")) }},
		{name: "a block with comments", path: "block", want: src,
			edit: func(l Layer) Layer { return must(t)(l.SetText(path(t, "block"), []byte("c: 3\n"))) }},
		{name: "a key inside a block", path: "block.a", want: src,
			edit: func(l Layer) Layer { return must(t)(l.Set(path(t, "block.a"), 2)) }},
		{name: "a hand-only key", path: "added.key", want: src,
			edit: func(l Layer) Layer { return must(t)(l.Set(path(t, "added.key"), true)) }},
		{name: "a loaded override", path: "extra", want: "# head\nname: 'quoted' # kept\nblock:\n  # inner comment\n" +
			"  a: 1 # line\n  b: [x, y]\n", edit: func(l Layer) Layer { return l }},
		{name: "a loaded override deleted in the editor, then set by hand", path: "extra",
			want: "# head\nname: 'quoted' # kept\nblock:\n  # inner comment\n  a: 1 # line\n  b: [x, y]\n",
			edit: func(l Layer) Layer {
				return must(t)(editorDelete(t, l, "extra").Set(path(t, "extra"), 2))
			}},
		{name: "a key deleted in the editor, then its block set by hand", path: "block",
			want: "# head\nname: 'quoted' # kept\nblock:\n  b: [x, y]\nextra: keep\n",
			edit: func(l Layer) Layer {
				return must(t)(editorDelete(t, l, "block.a").SetText(path(t, "block"), []byte("c: 3\n")))
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := tc.edit(fixture(t, src, "extra"))
			got := must(t)(l.Remove(path(t, tc.path)))
			assertBytes(t, got.Bytes(), []byte(tc.want))
			if len(got.Hand()) > 0 {
				t.Errorf("hand = %v, want none", got.Hand())
			}
			if slices.ContainsFunc(got.List(render.Tree{}), func(o Override) bool { return o.Path == tc.path }) {
				t.Errorf("%s still listed", tc.path)
			}
		})
	}
}

// editorDelete saves the composed file of l, without a render, with the key at p deleted.
func editorDelete(t *testing.T, l Layer, p string) Layer {
	t.Helper()
	c := composed(t, l, render.Tree{})
	got, _, err := Replace(l, withDeleted(t, c.Bytes, path(t, p)), c)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestRemovedLoadedOverrideIsGone checks, after Remove and after an editor save that deletes it, that a loaded
// override on a rendered leaf leaves the list, the report and the pins, so the render writes that leaf again.
func TestRemovedLoadedOverrideIsGone(t *testing.T) {
	src, res, b, plain := providerLayer(t)
	changed := map[string]any{changedAnswer: changedValue}
	leaf, ok := changedLeaf(t, rendered(t, b, res, plain, nil), rendered(t, b, res, plain, changed))
	if !ok {
		t.Fatal("no provider leaf depends on " + changedAnswer)
	}
	// The file is the provider's, with that leaf reported as an unknown key (a hand edit of an owned key).
	res.Report.Unknown = append(slices.Clone(res.Report.Unknown), load.Entry{Path: leaf.String()})
	l := must(t)(FromLoad(res, b.Guard()))
	pinned := rendered(t, b, res, l, changed)
	if c := composed(t, l, pinned); !bytes.Equal(span(t, c.Bytes, leaf.String()), span(t, src, leaf.String())) {
		t.Fatal("the loaded override is not pinned")
	}

	removedByEditor := func(t *testing.T) Layer {
		c := composed(t, l, pinned)
		text := withDeleted(t, c.Bytes, leaf)
		got, rep, err := Replace(l, text, c)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(rep.Removed, leaf.String()) {
			t.Errorf("removed = %v, want %s", rep.Removed, leaf)
		}
		return got
	}
	for name, remove := range map[string]func(*testing.T) Layer{
		"Remove":        func(t *testing.T) Layer { return must(t)(l.Remove(leaf)) },
		"editor delete": removedByEditor,
	} {
		t.Run(name, func(t *testing.T) {
			got := remove(t)
			tr := rendered(t, b, res, got, changed)
			if slices.ContainsFunc(got.List(tr), func(o Override) bool { return o.Path == leaf.String() }) {
				t.Error("still listed")
			}
			if slices.ContainsFunc(got.Result().Report.Unknown, func(e load.Entry) bool { return e.Path == leaf.String() }) {
				t.Error("still an unknown entry")
			}
			if slices.Contains(render.PinnedPaths(tr, got.Result()), leaf.String()) {
				t.Error("still pinned")
			}
			c := composed(t, got, tr)
			if bytes.Equal(span(t, c.Bytes, leaf.String()), span(t, src, leaf.String())) {
				t.Error("the render does not write the leaf again")
			}
		})
	}
}

// changedLeaf is the first scalar leaf whose value differs between a and b.
func changedLeaf(t *testing.T, a, b render.Tree) (roundtrip.Path, bool) {
	t.Helper()
	for _, x := range a.Leaves {
		if _, ok := x.Value.(string); !ok {
			continue
		}
		for _, y := range b.Leaves {
			if x.Path.String() == y.Path.String() && x.Value != y.Value && slices.IndexFunc(x.Path, isIndex) < 0 {
				return x.Path, true
			}
		}
	}
	return nil, false
}

// isIndex reports whether s is a list index.
func isIndex(s roundtrip.Segment) bool {
	_, ok := s.Index()
	return ok
}

// withDeleted is src without the pair at p.
func withDeleted(t *testing.T, src []byte, p roundtrip.Path) []byte {
	t.Helper()
	d, err := roundtrip.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Delete(p); err != nil {
		t.Fatal(err)
	}
	out, err := d.Write()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestRefusals triggers every refusal code a layer edit can give, from the fixtures.
func TestRefusals(t *testing.T) {
	anchors, err := os.ReadFile("../roundtrip/testdata/anchors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	g := embedded(t)[0].Guard()
	for _, tc := range []struct {
		name   string
		src    string
		edit   func(Layer) (Layer, error)
		reason Reason
	}{
		{name: "through an alias", src: string(anchors), reason: ReasonAliasPath,
			edit: func(l Layer) (Layer, error) { return l.Set(path(t, "consumer.replicas"), 3) }},
		{name: "an inherited key", src: string(anchors), reason: ReasonMergeKey,
			edit: func(l Layer) (Layer, error) { return l.Remove(path(t, "provider.image")) }},
		{name: "an anchored value", src: string(anchors), reason: ReasonAnchorInUse,
			edit: func(l Layer) (Layer, error) { return l.Set(path(t, "defaults"), "flat") }},
		{name: "below a scalar", src: "a: 1\n", reason: ReasonNotMapping,
			edit: func(l Layer) (Layer, error) { return l.Set(path(t, "a.b"), 2) }},
		{name: "invalid YAML text", src: "a: 1\n", reason: ReasonInvalidYAML,
			edit: func(l Layer) (Layer, error) { return l.SetText(path(t, "b"), []byte("[unclosed")) }},
		{name: "multi-document text", src: "a: 1\n", reason: ReasonMultiDocument,
			edit: func(l Layer) (Layer, error) { return l.SetText(path(t, "b"), []byte("x: 1\n---\ny: 2\n")) }},
		{name: "multi-line text into a flow mapping", src: "a: {x: 1}\n", reason: ReasonFlowContext,
			edit: func(l Layer) (Layer, error) { return l.SetText(path(t, "a.y"), []byte("p: 1\nq: 2\n")) }},
		{name: "a secret leaf", src: "a: 1\n", reason: ReasonSecretKey,
			edit: func(l Layer) (Layer, error) { return l.Set(path(t, "vault.server.dev.devRootToken"), "root") }},
		{name: "a secret inherited through a merge key", src: "a: 1\n", reason: ReasonSecretKey,
			edit: func(l Layer) (Layer, error) {
				return l.SetText(path(t, "newblock"), []byte("<<: {password: s3cr3t}\nother: 1\n"))
			}},
		{name: "a secret in a map-style env block", src: "a: 1\n", reason: ReasonSecretKey,
			edit: func(l Layer) (Layer, error) { return l.Set(path(t, "identityhub.env.POSTGRES_PASSWORD"), "hunter2") }},
		{name: "a secret typed into a map-style env block", src: "a: 1\n", reason: ReasonSecretKey,
			edit: func(l Layer) (Layer, error) {
				return l.SetText(path(t, "identityhub.env"), []byte("DB_PASSWORD: hunter2\n"))
			}},
		{name: "a secret below a typed map", src: "a: 1\n", reason: ReasonSecretKey,
			edit: func(l Layer) (Layer, error) {
				return l.SetText(path(t, "keycloak.realm.clients"), []byte("- clientId: x\n  secret: s3cr3t\n"))
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := FromLoad(fixtureResult(t, tc.src), g)
			if err != nil {
				t.Fatal(err)
			}
			got, err := tc.edit(l)
			assertRefused(t, err, tc.reason)
			assertBytes(t, got.Bytes(), l.Bytes())
		})
	}
}

// assertRefused fails unless err is a RefusalError with reason.
func assertRefused(t *testing.T, err error, reason Reason) {
	t.Helper()
	var r *RefusalError
	if !errors.As(err, &r) || r.Reason != reason {
		t.Fatalf("err = %v, want a %s refusal", err, reason)
	}
}

// TestLoadedSecretStays checks that a loaded secret value is no hand edit, so the guard lets it stay as loaded.
func TestLoadedSecretStays(t *testing.T) {
	const src = "vault:\n  server:\n    dev:\n      devRootToken: root\nother: 1\n"
	l := fixture(t, src)
	if _, err := l.Set(path(t, "other"), 2); err != nil {
		t.Fatalf("set beside a loaded secret: %v", err)
	}
	if _, err := l.Set(path(t, "vault.server.dev.devRootToken"), "root"); err != nil {
		t.Fatalf("confirming a loaded secret: %v", err)
	}
}
