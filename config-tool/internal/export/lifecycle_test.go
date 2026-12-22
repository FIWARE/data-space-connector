package export

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Tests of a file across several generates: keys the user adds under a block, and runs kept for their leaves (ADR 0051 § 2).

const (
	tirAnswer       = "dataspace.tirAddress"
	tirPath         = "decentralizedIam.vcAuthentication.vcverifier.deployment.verifier.tirAddress"
	tirLine         = "tirAddress: https://tir.127.0.0.1.nip.io/"
	userKeyPath     = "decentralizedIam.vcAuthentication.vcverifier.deployment.verifier.userKey"
	userKeyLine     = "userKey: mine # added below a generated block"
	displayAnswer   = "org.displayName"
	displayPath     = "keycloak.realm.displayNameHtml"
	frontendPath    = "keycloak.realm.frontendUrl"
	frontendAnswer  = "host.keycloak"
	frontendValue   = "https://keycloak-provider.127.0.0.1.nip.io"
	frontendKey     = "    frontendUrl:"
	keycloakHostRun = "    " + roundtrip.MarkerLabelPrefix + "Keycloak host\n    " + roundtrip.MarkerPrefix + frontendAnswer + "\n" + frontendKey
	displayMarker   = roundtrip.MarkerPrefix + displayAnswer + "\n"
	sharedMarker    = roundtrip.MarkerPrefix + frontendAnswer + "," + displayAnswer + "\n"
)

func TestGenerateLaterUserKey(t *testing.T) {
	e := providerEnv(t)
	first, p := e.generate(t, readProfile(t, providerProfile), nil)
	edited := insertBelow(t, first.Bytes, tirLine, userKeyLine)
	p = without(p, tirAnswer, displayAnswer)

	second, p := e.generate(t, p, edited)
	assertSpan(t, e.load(t, edited, nil).Doc, e.load(t, second.Bytes, nil).Doc, mustPath(t, userKeyPath))
	assertRetired(t, second, displayPath, true)
	assertRetired(t, second, tirPath, false)
	if g := group(t, second, tirPath); g.Kept == "" {
		t.Errorf("run %s is not kept", tirPath)
	}
	if got, want := record(t, second.Source, tirPath), record(t, first.Source, tirPath); got != want {
		t.Errorf("kept record = %+v, want the old %+v", got, want)
	}
	assertUnknown(t, e, second.Bytes, userKeyPath)

	third, _ := e.generate(t, p, second.Bytes)
	assertRetired(t, third, tirPath, true)
	if !bytes.Contains(third.Bytes, []byte(userKeyLine)) {
		t.Errorf("%s lost:\n%s", userKeyPath, third.Bytes)
	}
	assertUnknown(t, e, third.Bytes, userKeyPath)
}

func TestGenerateKeptRun(t *testing.T) {
	tests := []struct {
		name string
		// edit changes the shared run's text before the first generate.
		edit, editedLine string
		// retiredOnSecond: the second generate finds the run as recorded and retires the cleared leaf.
		retiredOnSecond bool
	}{
		{name: "cleared leaf edited", edit: "<span>MP Operations</span>", editedLine: "<span>Edited</span>"},
		{name: "other leaf edited", edit: frontendValue, editedLine: "https://edited.example.org", retiredOnSecond: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := providerEnv(t)
			shared, p := sharedRun(t, e)
			old := record(t, *p.Source, displayPath)
			src := []byte(strings.Replace(string(shared), tt.edit, tt.editedLine, 1))
			p = without(p, displayAnswer)

			first, p := e.generate(t, p, src)
			assertKept(t, e, src, first, old)
			if !bytes.Contains(first.Bytes, []byte(frontendValue)) {
				t.Errorf("%s not written back:\n%s", frontendPath, first.Bytes)
			}

			second, _ := e.generate(t, p, first.Bytes)
			if !tt.retiredOnSecond {
				assertKept(t, e, first.Bytes, second, old)
				return
			}
			assertRetired(t, second, displayPath, true)
			if record(t, second.Source, frontendPath) == (profile.GeneratedRun{}) {
				t.Errorf("run of %s not recorded afresh: %+v", frontendPath, second.Source.Generated)
			}
			if slices.ContainsFunc(second.Source.Generated, func(r profile.GeneratedRun) bool { return r.Path == displayPath }) {
				t.Errorf("record of the retired run %s survives", displayPath)
			}
		})
	}
}

// sharedRun generates the provider profile and joins the displayNameHtml and frontendUrl runs into one recorded run of
// both ids, as an earlier generate could have laid it.
func sharedRun(t *testing.T, e env) ([]byte, profile.Profile) {
	t.Helper()
	out, p := e.generate(t, readProfile(t, providerProfile), nil)
	s := string(out.Bytes)
	if !strings.Contains(s, keycloakHostRun) || !strings.Contains(s, displayMarker) {
		t.Fatalf("unexpected keycloak.realm layout:\n%s", s)
	}
	src := []byte(strings.Replace(strings.Replace(s, keycloakHostRun, frontendKey, 1), displayMarker, sharedMarker, 1))
	d, err := roundtrip.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(d.OwnedMarkers(), func(m roundtrip.OwnedMarker) bool { return m.Path.String() == displayPath })
	if i < 0 || len(d.OwnedMarkers()[i].Scope) != 2 {
		t.Fatalf("no shared run at %s", displayPath)
	}
	src2 := *p.Source
	src2.Generated = slices.DeleteFunc(slices.Clone(src2.Generated), func(r profile.GeneratedRun) bool {
		return r.Path == frontendPath || r.Path == displayPath
	})
	src2.Generated = append(src2.Generated, profile.GeneratedRun{Path: displayPath, SHA256: render.RunHash(d, d.OwnedMarkers()[i])})
	p.Source = &src2
	return src, p
}

// assertKept checks that out kept the cleared displayNameHtml byte-equal under its marker, its id listed, with the
// run's old record.
func assertKept(t *testing.T, e env, src []byte, out Output, old profile.GeneratedRun) {
	t.Helper()
	assertSpan(t, e.load(t, src, nil).Doc, e.load(t, out.Bytes, nil).Doc, mustPath(t, displayPath))
	assertRetired(t, out, displayPath, false)
	g := group(t, out, displayPath)
	if g.Kept == "" || !slices.Contains(g.IDs, displayAnswer) {
		t.Errorf("group %s = %+v, want kept with %s", displayPath, g, displayAnswer)
	}
	if got := record(t, out.Source, displayPath); got != old {
		t.Errorf("kept record = %+v, want the old %+v", got, old)
	}
}

// assertRetired checks whether out retired the leaf at path.
func assertRetired(t *testing.T, out Output, path string, want bool) {
	t.Helper()
	if got := slices.ContainsFunc(out.Retired, func(p roundtrip.Path) bool { return p.String() == path }); got != want {
		t.Errorf("%s retired = %v, want %v (retired %v)", path, got, want, out.Retired)
	}
}

// assertUnknown checks that path reloads from src as unknown.
func assertUnknown(t *testing.T, e env, src []byte, path string) {
	t.Helper()
	if !slices.ContainsFunc(e.load(t, src, nil).Report.Unknown, func(u load.Entry) bool { return u.Path == path }) {
		t.Errorf("%s does not reload as unknown:\n%s", path, src)
	}
}

// group is the output group whose marker sits on path.
func group(t *testing.T, out Output, path string) Group {
	t.Helper()
	i := slices.IndexFunc(out.Groups, func(g Group) bool { return g.Path.String() == path })
	if i < 0 {
		t.Fatalf("no group at %s", path)
	}
	return out.Groups[i]
}

// record is the generated record of the run marked at path, zero without one.
func record(t *testing.T, s profile.Source, path string) profile.GeneratedRun {
	t.Helper()
	i := slices.IndexFunc(s.Generated, func(r profile.GeneratedRun) bool { return r.Path == path })
	if i < 0 {
		return profile.GeneratedRun{}
	}
	return s.Generated[i]
}

// without is p with the given answers cleared.
func without(p profile.Profile, ids ...string) profile.Profile {
	p.Answers = maps.Clone(p.Answers)
	for _, id := range ids {
		delete(p.Answers, id)
	}
	return p
}

// insertBelow adds line, at the indentation of the line holding anchor, directly below it.
func insertBelow(t *testing.T, src []byte, anchor, line string) []byte {
	t.Helper()
	lines := strings.SplitAfter(string(src), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == anchor {
			indent := l[:len(l)-len(strings.TrimLeft(l, " "))]
			return []byte(strings.Join(slices.Insert(lines, i+1, indent+line+"\n"), ""))
		}
	}
	t.Fatalf("no line %q", anchor)
	return nil
}

const (
	proxyAnswer   = "proxy.https"
	proxyKey      = "https_proxy"
	proxyOptsLine = "proxy_opts:"
	proxyLeaf     = "https_proxy: http://squid-proxy.infra.svc.cluster.local:8888"
	proxyEdited   = "https_proxy: http://other-proxy.example:3128"
	sslVerifyKey  = "ssl_verify"
)

// TestGenerateInPlaceEach pins that an each leaf written into a loaded list element is a run of its own: clearing its
// answer retires it, and an edited one is kept with its old record and reported (ADR 0051 § 2).
func TestGenerateInPlaceEach(t *testing.T) {
	e := providerEnv(t)
	src := withoutLines(readFile(t, providerValues), proxyOptsLine, proxyLeaf)
	first, p := e.generate(t, readProfile(t, providerProfile), src)
	var leaves []roundtrip.Path
	for _, r := range first.Source.Generated {
		if path := mustPath(t, r.Path); render.InPlacePath(path) && path[len(path)-1] == roundtrip.Key(proxyKey) {
			leaves = append(leaves, path)
		}
	}
	if len(leaves) == 0 || bytes.Count(first.Bytes, []byte(proxyLeaf)) != len(leaves) {
		t.Fatalf("in-place records %v do not match the written %q leaves:\n%s", leaves, proxyLeaf, first.Bytes)
	}
	p = without(p, proxyAnswer)

	t.Run("cleared", func(t *testing.T) {
		second, _ := e.generate(t, p, first.Bytes)
		for _, l := range leaves {
			assertRetired(t, second, l.String(), true)
		}
		if bytes.Contains(second.Bytes, []byte(proxyLeaf)) {
			t.Errorf("cleared %s still written:\n%s", proxyAnswer, second.Bytes)
		}
	})
	t.Run("edited", func(t *testing.T) {
		edited := bytes.Replace(first.Bytes, []byte(proxyLeaf), []byte(proxyEdited), 1)
		doc := e.load(t, edited, nil).Doc
		changed := slices.IndexFunc(leaves, func(l roundtrip.Path) bool {
			n, err := doc.Lookup(l)
			return err == nil && strings.HasSuffix(proxyEdited, " "+n.Value)
		})
		if changed < 0 {
			t.Fatal("edited leaf not found")
		}
		second, _ := e.generate(t, p, edited)
		for i, l := range leaves {
			assertRetired(t, second, l.String(), i != changed)
		}
		kept := leaves[changed]
		if !slices.ContainsFunc(second.Kept, func(k roundtrip.Path) bool { return slices.Equal(k, kept) }) {
			t.Errorf("edited %s not reported kept (kept %v)", kept, second.Kept)
		}
		if !bytes.Contains(second.Bytes, []byte(proxyEdited)) {
			t.Errorf("edited %s lost:\n%s", kept, second.Bytes)
		}
		if got, want := record(t, second.Source, kept.String()), record(t, first.Source, kept.String()); got != want {
			t.Errorf("kept record = %+v, want the old %+v", got, want)
		}
	})
}

// TestGenerateHandEachUnreported pins that an each leaf with no record is the user's: generating over a hand-written
// file that sets proxy_opts and ssl_verify in its routes neither retires nor reports them, even with proxy.https
// cleared (ADR 0051 § 2).
func TestGenerateHandEachUnreported(t *testing.T) {
	e := providerEnv(t)
	for _, file := range []string{providerValues, eventingProviderValues} {
		t.Run(file, func(t *testing.T) {
			src := readFile(t, file)
			p := without(readProfile(t, providerProfile), proxyAnswer)
			p.Source = &profile.Source{File: sourceName}
			out, _ := e.generate(t, p, src)
			if len(out.Kept) != 0 {
				t.Errorf("hand-written leaves reported kept: %v", out.Kept)
			}
			for _, key := range []string{proxyKey + ":", sslVerifyKey + ":"} {
				if got, want := bytes.Count(out.Bytes, []byte(key)), bytes.Count(src, []byte(key)); got != want {
					t.Errorf("%s leaves = %d, want the hand-written %d", key, got, want)
				}
			}
		})
	}
}

// withoutLines is src without each line whose trimmed text is one of drop.
func withoutLines(src []byte, drop ...string) []byte {
	lines := strings.SplitAfter(string(src), "\n")
	lines = slices.DeleteFunc(lines, func(l string) bool { return slices.Contains(drop, strings.TrimSpace(l)) })
	return []byte(strings.Join(lines, ""))
}
