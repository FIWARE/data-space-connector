package export

import (
	"bytes"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Tests that the writer changes owned keys, header and tool lines only, and that its output reloads as written.

// userExtras is appended to provider.yaml: unknown keys with comments, an anchor and an alias.
const userExtras = `
# a user comment above unknown keys
userExtras: &extras
  note: kept # trailing comment
  list:
    - a
    - b
userCopy: *extras
`

const (
	crlf = "\r\n"
	bom  = "\uFEFF"
	// headerLines is the generated header block: its two comment lines and the blank line below them.
	headerLines = 3
)

// fixture is provider.yaml plus userExtras, laid out by layout.
func fixture(t *testing.T, layout func(string) string) []byte {
	src := strings.TrimSuffix(string(readFile(t, providerValues)), "\n") + "\n" + userExtras
	return []byte(layout(src))
}

// preserveSources are the existing files the writer must leave alone outside owned keys.
func preserveSources() []struct {
	name string
	src  func(t *testing.T) []byte
} {
	return []struct {
		name string
		src  func(t *testing.T) []byte
	}{
		{"provider.yaml", func(t *testing.T) []byte { return readFile(t, providerValues) }},
		{"unknown keys, LF", func(t *testing.T) []byte { return fixture(t, func(s string) string { return s }) }},
		{"unknown keys, CRLF", func(t *testing.T) []byte {
			return fixture(t, func(s string) string { return strings.ReplaceAll(s, "\n", crlf) })
		}},
		{"unknown keys, BOM and CRLF", func(t *testing.T) []byte {
			return fixture(t, func(s string) string { return bom + strings.ReplaceAll(s, "\n", crlf) })
		}},
	}
}

func TestGenerateKeepsUnknownKeys(t *testing.T) {
	e := providerEnv(t)
	for _, s := range preserveSources() {
		t.Run(s.name, func(t *testing.T) {
			src := s.src(t)
			before := e.load(t, src, nil)
			if len(before.Report.Unknown) == 0 {
				t.Fatal("source has no unknown keys")
			}
			first, p := e.generate(t, readProfile(t, providerProfile), src)
			second, _ := e.generate(t, p, first.Bytes)
			for i, out := range []Output{first, second} {
				after := e.load(t, out.Bytes, nil)
				for _, u := range before.Report.Unknown {
					path := mustPath(t, u.Path)
					assertSpan(t, before.Doc, after.Doc, path)
					if !slices.ContainsFunc(after.Report.Unknown, func(a load.Entry) bool { return a.Path == u.Path }) {
						t.Errorf("generate %d: %s no longer reloads as unknown", i+1, u.Path)
					}
					if slices.ContainsFunc(out.Retired, func(r roundtrip.Path) bool { return below(path, r) }) {
						t.Errorf("generate %d retired unknown %s", i+1, u.Path)
					}
				}
			}
		})
	}
}

func TestGenerateReload(t *testing.T) {
	e := providerEnv(t)
	for _, c := range genCases() {
		t.Run(c.name, func(t *testing.T) {
			p := c.p(t, e)
			in := e.input(t, p, c.source(t))
			out, err := Generate(in)
			if err != nil {
				t.Fatal(err)
			}
			res := e.load(t, out.Bytes, mustPath(t, out.Source.Root))
			// Load back-derives through recognize: rules only (ADR 0044 § 7): an id without one is underived.
			hasRule := func(id string) bool {
				return slices.ContainsFunc(e.b.Rules(), func(r model.CompiledRule) bool { return r.Answer == id })
			}
			for _, m := range res.Report.Markers {
				for _, id := range m.Underived {
					if hasRule(id) {
						t.Errorf("marker at line %d: %s has a rule but is underived", m.Line, id)
					}
				}
			}
			// An element pinned to a hand value sets its answer first on a reload without the profile, so the
			// elements written from the profile's answer then disagree with it.
			pinnedAnswers := map[string]bool{}
			for _, l := range in.Tree.Leaves {
				if l.Provenance.Pinned && l.Provenance.Element != "" {
					for _, id := range l.Provenance.Answers {
						pinnedAnswers[id] = true
					}
				}
			}
			for _, l := range in.Tree.Leaves {
				// A kept foreign element is the user's, so it reloads by the element rules, not the marker; a base element
				// is the tool's, so it reloads owned.
				if l.Provenance.Pinned || l.Provenance.Origin == render.OriginLoaded ||
					slices.ContainsFunc(l.Provenance.Answers, func(id string) bool { return pinnedAnswers[id] }) {
					continue
				}
				if !slices.ContainsFunc(res.Report.Owned, func(o load.Entry) bool { return below(l.Path, mustPath(t, o.Path)) }) {
					t.Errorf("rendered %s does not reload as owned", l.Path)
				}
			}
			derived := map[string]any{}
			for _, a := range res.Report.Answers {
				derived[a.ID] = a.Value
			}
			for _, g := range out.Groups {
				for _, id := range g.IDs {
					given, ok := p.Answers[id]
					if !ok || !hasRule(id) {
						continue
					}
					if got := derived[id]; fmt.Sprint(got) != fmt.Sprint(given) {
						t.Errorf("answer %s reloads as %v, want %v", id, got, given)
					}
				}
			}
			for _, o := range res.Report.Owned {
				if e.b.Guard().Refuses(mustPath(t, o.Path)) {
					t.Errorf("secret path %s written", o.Path)
				}
			}
		})
	}
}

func TestGenerateCorpus(t *testing.T) {
	files, err := filepath.Glob(k3sGlob)
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, chartValues, trustValues)
	all := providerEnv(t).shipped
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			src := readFile(t, f)
			first, err := load.Load(src, filepath.Base(f), all, load.Options{})
			if err != nil {
				t.Fatal(err)
			}
			e := bundleEnv(t, first.Report.Chart, first.Report.ChartVersion)
			p := profile.Profile{Format: profile.FormatVersion,
				Model:   profile.ModelRef{Chart: e.b.Chart, Version: e.b.Version},
				Answers: load.SeedAnswers(first.Report, nil), Open: []profile.OpenQuestion{},
				Secrets: map[string]profile.SecretRef{}, Source: &profile.Source{Root: first.Report.Root}}
			root := mustPath(t, first.Report.Root)
			before := e.load(t, src, root)
			out, _ := e.generate(t, p, src)
			after := e.load(t, out.Bytes, root)
			for _, en := range slices.Concat(before.Report.Unknown, before.Report.Recognized) {
				assertSpan(t, before.Doc, after.Doc, mustPath(t, en.Path))
			}
			ownedAfter := ownedSpanLines(t, after)
			maps.Copy(ownedAfter, createdLines(before.Doc, after.Doc))
			assertChangesOwned(t, src, out.Bytes, ownedSpanLines(t, before), ownedAfter)
		})
	}
}

func TestDiff(t *testing.T) {
	// Markers count only below a generated header.
	header := string(roundtrip.Header{ToolVersion: "v1"}.Render())
	headerLines := []DiffLine{
		{Op: DiffEqual, Text: "# Generated by dsc-config v1", OldLine: 1, NewLine: 1},
		{Op: DiffEqual, Text: roundtrip.HeaderOwnedLine, OldLine: 2, NewLine: 2},
		{Op: DiffEqual, Text: "", OldLine: 3, NewLine: 3},
	}
	marked := header + "a: 1\n" + roundtrip.MarkerLabelPrefix + "x\n" + roundtrip.MarkerPrefix + "x\nb: 2\n"
	tests := []struct {
		name, before, after string
		want                []DiffLine
	}{
		{"equal", "a: 1\n", "a: 1\n", []DiffLine{{Op: DiffEqual, Text: "a: 1", OldLine: 1, NewLine: 1}}},
		{"insert and delete", "a: 1\nb: 2\n", "a: 1\nc: 3\n", []DiffLine{
			{Op: DiffEqual, Text: "a: 1", OldLine: 1, NewLine: 1},
			{Op: DiffInsert, Text: "c: 3", NewLine: 2},
			{Op: DiffDelete, Text: "b: 2", OldLine: 2},
		}},
		{"owned run", header + "a: 1\nb: 2\n", marked, append(slices.Clone(headerLines),
			DiffLine{Op: DiffEqual, Text: "a: 1", OldLine: 4, NewLine: 4},
			DiffLine{Op: DiffInsert, Text: roundtrip.MarkerLabelPrefix + "x", NewLine: 5, Owned: true},
			DiffLine{Op: DiffInsert, Text: roundtrip.MarkerPrefix + "x", NewLine: 6, Owned: true},
			DiffLine{Op: DiffEqual, Text: "b: 2", OldLine: 5, NewLine: 7, Owned: true},
		)},
		{"CRLF is one line", "a: 1\r\n", "a: 1\n", []DiffLine{{Op: DiffEqual, Text: "a: 1", OldLine: 1, NewLine: 1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Diff([]byte(tt.before), []byte(tt.after)); !slices.Equal(got, tt.want) {
				t.Errorf("Diff =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

// mustPath parses the path s.
func mustPath(t testing.TB, s string) roundtrip.Path {
	t.Helper()
	p, err := roundtrip.ParsePath(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// assertSpan checks that the pair at p has the same bytes in before and after.
func assertSpan(t testing.TB, before, after *roundtrip.Document, p roundtrip.Path) {
	t.Helper()
	was, ok := roundtrip.PairSpan(before, p)
	if !ok {
		return
	}
	now, ok := roundtrip.PairSpan(after, p)
	// The last pair of a file without a final line break gains one when the generate writes below it.
	if !ok || !bytes.Equal(trimBreak(was), trimBreak(now)) {
		t.Errorf("%s changed:\n was %q\n now %q", p, was, now)
	}
}

// trimBreak is b without one final line break.
func trimBreak(b []byte) []byte {
	return bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
}

// createdLines marks the 1-based key lines of after whose path before lacks: a mapping the merge created on the way to
// a rendered unit.
func createdLines(before, after *roundtrip.Document) map[int]bool {
	out := map[int]bool{}
	for _, l := range roundtrip.Classify(after, func(roundtrip.Path, *yaml.Node) roundtrip.Class { return roundtrip.ClassUnknown }) {
		for k := range l.Path {
			if _, ok := l.Path[k].Key(); !ok {
				continue
			}
			if _, err := before.Lookup(l.Path[:k+1]); err != nil {
				out[after.KeyLine(l.Path[:k+1])] = true
			}
		}
	}
	return out
}

// headerLine reports whether text, at the 1-based line n, belongs to the generated header block. The line right below
// it counts when blank: the diff may pair the header's blank line with a file's leading one.
func headerLine(n int, text string) bool {
	text = strings.TrimPrefix(text, bom)
	if n == headerLines+1 && text == "" {
		return true
	}
	return n <= headerLines && (strings.HasPrefix(text, roundtrip.HeaderPrefix) || text == roundtrip.HeaderOwnedLine || text == "")
}

// ownedSpanLines marks the 1-based lines of each owned leaf's pair in res.
func ownedSpanLines(t testing.TB, res *load.Result) map[int]bool {
	t.Helper()
	out := map[int]bool{}
	for _, o := range res.Report.Owned {
		p := slices.Concat(res.Root, mustPath(t, o.Path))
		span, ok := roundtrip.PairSpan(res.Doc, p)
		if !ok {
			continue
		}
		start := res.Doc.KeyLine(p)
		for l := start; l < start+max(bytes.Count(span, []byte("\n")), 1); l++ {
			out[l] = true
		}
	}
	return out
}

// assertChangesOwned checks that every line the generate deleted or inserted is a header or tool line, or lies in an
// owned pair or a marker run of its file.
func assertChangesOwned(t testing.TB, before, after []byte, ownedBefore, ownedAfter map[int]bool) {
	t.Helper()
	for _, l := range Diff(before, after) {
		tool := strings.HasPrefix(strings.TrimSpace(l.Text), toolLinePrefix) ||
			headerLine(max(l.OldLine, l.NewLine), l.Text)
		switch {
		case l.Op == DiffEqual || tool || l.Owned:
		case l.Op == DiffDelete && !ownedBefore[l.OldLine]:
			t.Errorf("deleted line %d %q is not owned", l.OldLine, l.Text)
		case l.Op == DiffInsert && !ownedAfter[l.NewLine]:
			t.Errorf("inserted line %d %q is not owned", l.NewLine, l.Text)
		}
	}
}
