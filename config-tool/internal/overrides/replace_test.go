package overrides

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// replaceSrc is the loaded file of the Replace table: a leaf nobody renders, a loaded override (extra), a leaf the
	// render writes over and a list the render writes over.
	replaceSrc = "# head\nneither: 1 # nobody renders it\nextra: keep # a loaded override\nowned: loaded-a # rendered over\n" +
		"list:\n  - x\n"
	// aliasSrc has a mapping alias the render writes over.
	aliasSrc = "base: &b {p: 1}\nuse: *b\n"
	// inlinedAliasSrc has a mapping alias that the render inlines when it writes below it.
	inlinedAliasSrc = "base: &b\n  other: 1\nidentityhub:\n  superuser: *b\n"
	// inlinedMergeSrc has a `<<`-inherited mapping that the render inlines when it writes below it.
	inlinedMergeSrc = "base: &b\n  sub:\n    other: 1\nm:\n  <<: *b\n"
	// handKey is a hand override the table sets before composing.
	handKey = "mine"
)

// replaceLeaves render over replaceSrc: owned and list over loaded values, added.key into a mapping the merge
// creates, rlist as a new list.
var replaceLeaves = map[string]any{"owned": "rendered-b", "added.key": "new", "rlist[0]": "r1", "rlist[1]": "r2",
	"list[0]": "y"}

// TestReplace runs one row per case of ADR 0047 §4 over replaceSrc: edit turns the composed file into the editor's
// text, want is the new layer.
func TestReplace(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		withHand                  bool
		edit                      func(string) string
		want                      string
		hand, removed, rerendered []string
		live                      []string
	}{
		{name: "a changed scalar with an added comment",
			edit: replace("neither: 1 #", "# raised by hand\nneither: 2 #"),
			want: strings.Replace(replaceSrc, "neither: 1 #", "# raised by hand\nneither: 2 #", 1),
			hand: []string{"neither"}, live: []string{"extra"}},
		{name: "a new key", edit: func(s string) string { return s + "newKey: v\n" },
			want: replaceSrc + "newKey: v\n", hand: []string{"newKey"}, live: []string{"extra"}},
		{name: "unchanged rendered units are taken back", edit: replace("# head\n", "# head edited\n"),
			want: strings.Replace(replaceSrc, "# head\n", "# head edited\n", 1), live: []string{"extra"}},
		{name: "a rendered list left unchanged", edit: replace("neither: 1", "neither: 3"),
			want: strings.Replace(replaceSrc, "neither: 1", "neither: 3", 1), hand: []string{"neither"},
			live: []string{"extra"}},
		{name: "a rendered list with one element changed", edit: replace("  - r2\n", "  - r3\n"),
			want: replaceSrc + "rlist:\n  - r1\n  - r3\n", hand: []string{"rlist"}, live: []string{"extra"}},
		{name: "a user key inside a render-created mapping", edit: replace("  key: new\n", "  key: new\n  own: 1\n"),
			want: replaceSrc + "added:\n  own: 1\n", hand: []string{"added.own"}, live: []string{"extra"}},
		{name: "a deleted hand override", withHand: true, edit: replace(handKey+": 1\n", ""),
			want: replaceSrc, removed: []string{handKey}, live: []string{"extra"}},
		{name: "a deleted loaded override", edit: replace("extra: keep # a loaded override\n", ""),
			want: strings.Replace(replaceSrc, "extra: keep # a loaded override\n", "", 1), removed: []string{"extra"}},
		{name: "a deleted rendered key", edit: replace("owned: rendered-b # rendered over\n", ""),
			want: replaceSrc, rerendered: []string{"owned"}, live: []string{"extra"}},
		{name: "a deleted render-added key", edit: replace("added:\n  key: new\n", ""),
			want: replaceSrc, rerendered: []string{"added.key"}, live: []string{"extra"}},
		{name: "a deleted loaded leaf that is neither", edit: replace("neither: 1 # nobody renders it\n", ""),
			want: strings.Replace(replaceSrc, "neither: 1 # nobody renders it\n", "", 1), removed: []string{"neither"},
			live: []string{"extra"}},
		{name: "a loaded override edited in place", edit: replace("extra: keep", "extra: changed"),
			want: strings.Replace(replaceSrc, "extra: keep", "extra: changed", 1), hand: []string{"extra"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t, replaceSrc, "extra")
			if tc.withHand {
				l = must(t)(l.Set(path(t, handKey), 1))
			}
			c := composed(t, l, tree(t, replaceLeaves))
			got, rep, err := Replace(l, []byte(tc.edit(string(c.Bytes))), c)
			if err != nil {
				t.Fatal(err)
			}
			assertBytes(t, got.Bytes(), []byte(tc.want))
			for _, s := range []struct {
				what      string
				got, want []string
			}{
				{"report hand", rep.Hand, tc.hand}, {"hand", got.Hand(), tc.hand}, {"removed", rep.Removed, tc.removed},
				{"rerendered", rep.Rerendered, tc.rerendered}, {"live", liveOf(got), tc.live},
			} {
				if !slices.Equal(s.got, s.want) {
					t.Errorf("%s = %v, want %v", s.what, s.got, s.want)
				}
			}
		})
	}
}

// replace returns an edit that replaces the first old by new.
func replace(old, new string) func(string) string {
	return func(s string) string { return strings.Replace(s, old, new, 1) }
}

// liveOf lists the live loaded overrides of l.
func liveOf(l Layer) []string {
	var out []string
	for _, e := range l.Result().Report.Unknown {
		out = append(out, e.Path)
	}
	return out
}

// TestReplaceAliasUnit checks a unit the render wrote over an alias: unchanged, the alias comes back; edited inside,
// the save is refused.
func TestReplaceAliasUnit(t *testing.T) {
	l := fixture(t, aliasSrc)
	c := composed(t, l, tree(t, map[string]any{"use.p": 2}))
	got, _, err := replaceDiff(l, c.Bytes, c)
	if err != nil {
		t.Fatal(err)
	}
	assertBytes(t, got.Bytes(), []byte(aliasSrc))
	_, _, err = Replace(l, []byte(strings.Replace(string(c.Bytes), "p: 2", "p: 3", 1)), c)
	assertRefused(t, err, ReasonAliasPath)
}

// TestReplaceAnchorEdits accepts an edit of an anchor that `<<` or an alias uses, as a hand path where the anchor is
// defined, and refuses a changed `<<` source.
func TestReplaceAnchorEdits(t *testing.T) {
	anchors, err := os.ReadFile("../roundtrip/testdata/anchors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		src      string
		leaves   map[string]any
		old, new string
		hand     []string
		reason   Reason
	}{
		{name: "a merged value", src: string(anchors), old: "  replicas: 1\n", new: "  replicas: 3\n",
			hand: []string{"defaults.replicas"}},
		{name: "an anchored scalar", src: string(anchors), old: "app:1.0", new: "app:2.0",
			hand: []string{"defaults.image"}},
		{name: "another alias as the merge source", src: "other: &other {replicas: 5}\n" + string(anchors),
			old: "<<: *defaults", new: "<<: *other", reason: ReasonMergeKey},
		{name: "an inline map as the merge source", src: string(anchors), old: "<<: *defaults",
			new: "<<: {replicas: 1}", reason: ReasonMergeKey},
		{name: "an anchor edit that reaches a guarded key", reason: ReasonSecretKey,
			src: "base: &b\n  other: 1\nidentityhub:\n  superuser:\n    <<: *b\n",
			old: "  other: 1\n", new: "  other: 1\n  key: s3cr3t\n"},
		{name: "a deleted merge key", src: string(anchors), old: "  <<: *defaults # merge key\n", new: "",
			reason: ReasonMergeKey},
		{name: "an anchor a rendered alias unit resolves through", src: inlinedAliasSrc,
			leaves: map[string]any{"identityhub.superuser.x": 1}, old: "&b\n  other: 1\n", new: "&b\n  other: 2\n",
			reason: ReasonAliasPath},
		{name: "an anchor a rendered merge-key unit resolves through", src: inlinedMergeSrc,
			leaves: map[string]any{"m.sub.x": 1}, old: "&b\n  sub:\n    other: 1\n",
			new: "&b\n  sub:\n    other: 2\n", reason: ReasonMergeKey},
		{name: "an anchor edit that adds a guarded key under a rendered alias unit", src: inlinedAliasSrc,
			leaves: map[string]any{"identityhub.superuser.x": 1}, old: "&b\n  other: 1\n",
			new: "&b\n  other: 1\n  key: s3cr3t\n", reason: ReasonAliasPath},
		{name: "an anchor edit beside a rendered alias unit it does not reach", src: "a: &a 1\n" + inlinedAliasSrc,
			leaves: map[string]any{"identityhub.superuser.x": 1}, old: "&a 1", new: "&a 2", hand: []string{"a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t, tc.src)
			c := composed(t, l, tree(t, tc.leaves))
			if !strings.Contains(string(c.Bytes), tc.old) {
				t.Fatalf("composed file lacks %q", tc.old)
			}
			text := strings.Replace(string(c.Bytes), tc.old, tc.new, 1)
			got, rep, err := Replace(l, []byte(text), c)
			if tc.reason != "" {
				assertRefused(t, err, tc.reason)
				assertBytes(t, got.Bytes(), []byte(tc.src))
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.leaves == nil {
				assertBytes(t, got.Bytes(), []byte(text))
			}
			if !slices.Equal(rep.Hand, tc.hand) || !slices.Equal(got.Hand(), tc.hand) {
				t.Errorf("hand = %v (layer %v), want %v", rep.Hand, got.Hand(), tc.hand)
			}
		})
	}
}

// TestReplaceDeletedMergingMapping deletes a mapping that merges an anchor and holds a rendered unit: the keys `<<`
// gave it are reported as removed, never `<<` itself.
func TestReplaceDeletedMergingMapping(t *testing.T) {
	anchors, err := os.ReadFile("../roundtrip/testdata/anchors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l := fixture(t, string(anchors))
	c := composed(t, l, tree(t, map[string]any{"provider.added": "r"}))
	text := string(c.Bytes)
	from, to := strings.Index(text, "provider:\n"), strings.Index(text, "consumer:")
	if from < 0 || to < from {
		t.Fatalf("composed file lacks the provider block:\n%s", text)
	}
	_, rep, err := Replace(l, []byte(text[:from]+text[to:]), c)
	if err != nil {
		t.Fatal(err)
	}
	wantRemoved := []string{"provider.image", "provider.replicas", "provider.sidecar", "provider.items"}
	if !slices.Equal(rep.Removed, wantRemoved) {
		t.Errorf("removed = %v, want %v", rep.Removed, wantRemoved)
	}
	if !slices.Equal(rep.Rerendered, []string{"provider.added"}) {
		t.Errorf("rerendered = %v, want [provider.added]", rep.Rerendered)
	}
}

// TestReplaceRefusals triggers every refusal an editor save can give; the layer stays as it was.
func TestReplaceRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		edit   func(string) string
		reason Reason
	}{
		{name: "invalid YAML", edit: func(s string) string { return s + "bad: [unclosed\n" }, reason: ReasonInvalidYAML},
		{name: "multi-document", edit: func(s string) string { return s + "---\nother: 1\n" }, reason: ReasonMultiDocument},
		{name: "a new duplicate key", edit: func(s string) string { return s + "neither: 2\n" }, reason: ReasonDuplicateKey},
		{name: "an added merge key", edit: func(s string) string { return s + "<<: {a: 1}\n" }, reason: ReasonMergeKey},
		{name: "a realm client secret inside a list", reason: ReasonSecretKey, edit: func(s string) string {
			return s + "keycloak:\n  realm:\n    clients:\n      - clientId: portal\n        secret: s3cr3t\n"
		}},
		{name: "a secret inherited through a merge key in a new block", reason: ReasonSecretKey,
			edit: func(s string) string { return s + "newblock:\n  <<: {password: s3cr3t}\n  x: 1\n" }},
		{name: "a secret reached through an alias of a map", reason: ReasonSecretKey, edit: func(s string) string {
			return s + "spare: &creds {key: s3cr3t}\nidentityhub:\n  superuser: *creds\n"
		}},
		{name: "a literal password in an env list", reason: ReasonSecretKey, edit: func(s string) string {
			return s + "tm-forum-api:\n  additionalEnvVars:\n    - name: POSTGRES_PASSWORD\n      value: hunter2\n"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t, replaceSrc, "extra")
			c := composed(t, l, tree(t, replaceLeaves))
			got, _, err := Replace(l, []byte(tc.edit(string(c.Bytes))), c)
			assertRefused(t, err, tc.reason)
			assertBytes(t, got.Bytes(), []byte(replaceSrc))
		})
	}
}

// TestReplaceEditedRealmClientSecret refuses a changed secret inside a loaded list the user edits, and keeps the
// loaded secrets as loaded when an element moves them to another index.
func TestReplaceEditedRealmClientSecret(t *testing.T) {
	const (
		clientA = "      - clientId: a\n        secret: sa\n"
		clientB = "      - clientId: b\n        secret: sb\n"
		src     = "keycloak:\n  realm:\n    clients:\n" + clientA + clientB
	)
	for _, tc := range []struct {
		name    string
		edit    func(string) string
		refused bool
	}{
		{name: "a changed secret", edit: replace("secret: sa", "secret: typed"), refused: true},
		{name: "a new client with a secret in front", refused: true,
			edit: replace(clientA, "      - {clientId: n, secret: typed}\n"+clientA)},
		{name: "an edit beside a loaded secret", edit: replace("clientId: a", "clientId: shop")},
		{name: "the first client deleted", edit: replace(clientA, "")},
		{name: "a client without a secret in front", edit: replace(clientA, "      - clientId: n\n"+clientA)},
		{name: "the clients swapped", edit: replace(clientA+clientB, clientB+clientA)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t, src, "keycloak.realm.clients")
			c := composed(t, l, render.Tree{})
			_, _, err := Replace(l, []byte(tc.edit(string(c.Bytes))), c)
			if tc.refused {
				assertRefused(t, err, ReasonSecretKey)
			} else if err != nil {
				t.Errorf("Replace: %v", err)
			}
		})
	}
	// SetText on the list inserts a client in front through the Advanced path.
	l := fixture(t, src, "keycloak.realm.clients")
	text := "- clientId: n\n- clientId: a\n  secret: sa\n- clientId: b\n  secret: sb\n"
	if _, err := l.SetText(path(t, "keycloak.realm.clients"), []byte(text)); err != nil {
		t.Errorf("SetText: %v", err)
	}
}

// TestReplaceEnvSecret refuses a literal value typed for a guarded env-style element, and allows a Secret reference
// or a guarded literal that was loaded and only moved.
func TestReplaceEnvSecret(t *testing.T) {
	const (
		user = "    - name: POSTGRES_USER\n      value: tmf\n"
		pass = "    - name: POSTGRES_PASSWORD\n      value: loaded\n"
		src  = "tm-forum-api:\n  additionalEnvVars:\n" + user + pass
	)
	for _, tc := range []struct {
		name    string
		edit    func(string) string
		refused bool
	}{
		{name: "a changed password", edit: replace("value: loaded", "value: typed"), refused: true},
		{name: "a new lower-case token", refused: true,
			edit: replace(user, user+"    - {name: vault_token, value: typed}\n")},
		{name: "a Secret reference", edit: replace(pass, "    - name: POSTGRES_PASSWORD\n      valueFrom:\n"+
			"        secretKeyRef: {name: tmf-db, key: password}\n")},
		{name: "the loaded password moved", edit: replace(user+pass, pass+user)},
		{name: "a value that is no secret", edit: replace("value: tmf", "value: other")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t, src, "tm-forum-api.additionalEnvVars")
			c := composed(t, l, render.Tree{})
			_, _, err := Replace(l, []byte(tc.edit(string(c.Bytes))), c)
			if tc.refused {
				assertRefused(t, err, ReasonSecretKey)
			} else if err != nil {
				t.Errorf("Replace: %v", err)
			}
		})
	}
	// Set of the element's value itself, the edited unit being the leaf.
	l := fixture(t, src, "tm-forum-api.additionalEnvVars")
	_, err := l.Set(path(t, "tm-forum-api.additionalEnvVars[1].value"), "typed")
	assertRefused(t, err, ReasonSecretKey)
	// Renaming an element judges its value under the new name: a typed value is refused, a loaded one stays.
	const first = "tm-forum-api.additionalEnvVars[0]"
	typed, err := l.Set(path(t, first+".value"), "hunter2")
	if err != nil {
		t.Fatalf("Set of an unguarded value: %v", err)
	}
	_, err = typed.Set(path(t, first+".name"), "POSTGRES_PASSWORD")
	assertRefused(t, err, ReasonSecretKey)
	if _, err := l.Set(path(t, first+".name"), "POSTGRES_PASSWORD"); err != nil {
		t.Errorf("renaming an element whose value was loaded: %v", err)
	}
}

// TestReplaceRenderedUnitBelowHand checks a rendered unit whose ancestor the text replaced with another value: the
// hand path pins it, so it is neither restored nor reported as re-rendered.
func TestReplaceRenderedUnitBelowHand(t *testing.T) {
	const src = "ext:\n  key: loaded\n"
	l := fixture(t, src)
	c := composed(t, l, tree(t, map[string]any{"ext.key": "rendered", "added.key": "new"}))
	text := strings.NewReplacer("ext:\n  key: rendered\n", "ext: 5\n", "added:\n  key: new\n", "added: 6\n").
		Replace(string(c.Bytes))
	got, rep, err := Replace(l, []byte(text), c)
	if err != nil {
		t.Fatal(err)
	}
	assertBytes(t, got.Bytes(), []byte("ext: 5\nadded: 6\n"))
	if want := []string{"ext", "added"}; !slices.Equal(rep.Hand, want) || len(rep.Rerendered) > 0 {
		t.Errorf("hand = %v, rerendered = %v, want %v and none", rep.Hand, rep.Rerendered, want)
	}
}

// TestReplaceLineSeparators runs the editor's path on CRLF and BOM files, the text sent with LF and without the BOM:
// an unchanged save is a no-op, and a real edit keeps the layer's separator and BOM.
func TestReplaceLineSeparators(t *testing.T) {
	for _, name := range []string{"crlf.yaml", "bom.yaml"} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile("../roundtrip/testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			res, b := loaded(t, src, name)
			l := must(t)(FromLoad(res, b.Guard()))
			c := composed(t, l, rendered(t, b, res, l, nil))
			text := normalize(c.Bytes)
			for variant, replaceFn := range map[string]func(Layer, []byte, Composed) (Layer, ReplaceReport, error){
				"shortcut": Replace, "diff": replaceDiff,
			} {
				got, _, err := replaceFn(l, text, c)
				if err != nil {
					t.Fatalf("%s: %v", variant, err)
				}
				assertBytes(t, got.Bytes(), src)
			}
			edit := roundtrip.Path{roundtrip.Key(editKey)}
			got, _, err := Replace(l, withSet(t, text, edit, editValue), c)
			if err != nil {
				t.Fatal(err)
			}
			assertBytes(t, got.Bytes(), withSet(t, src, edit, editValue))
		})
	}
}
