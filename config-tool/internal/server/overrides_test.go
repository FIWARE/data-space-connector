package server

// Tests of the overrides endpoints (ADR 0047): Advanced edits, the Expert editor and their refusals, end to end.

import (
	"bytes"
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	freeKey       = "scorpio.image.tag"
	freeFeature   = "data.scorpio"
	handValue     = "hand-tag-7f3a"
	schemaKey     = "identityhub.autoscaling.maxReplicas"
	schemaFeature = "dsp.edc"
)

// overridePost is the body of POST /api/overrides as the UI sends it.
type overridePost struct {
	Profile       profile.Profile `json:"profile"`
	SourceSHA256  string          `json:"sourceSha256"`
	Feature       string          `json:"feature"`
	Path          string          `json:"path"`
	Value         any             `json:"value,omitempty"`
	YAML          *string         `json:"yaml,omitempty"`
	ReplaceLoaded bool            `json:"replaceLoaded,omitempty"`
}

// expertPut is the body of PUT /api/expert.
type expertPut struct {
	Profile       profile.Profile `json:"profile"`
	SourceSHA256  string          `json:"sourceSha256"`
	Text          string          `json:"text"`
	BaseSHA256    string          `json:"baseSha256"`
	ReplaceLoaded bool            `json:"replaceLoaded,omitempty"`
}

// send posts body as JSON and decodes a response of want status into out, when given.
func (ps *profileSession) send(method, path string, body any, want int, out any) string {
	ps.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		ps.t.Fatal(err)
	}
	resp, raw := do(ps.t, ps.srv, request{method: method, path: path, origin: ownOrigin(ps.srv), cookie: ps.cookie, body: string(data)})
	if resp.StatusCode != want {
		ps.t.Fatalf("%s %s status = %d, want %d: %.300s", method, path, resp.StatusCode, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(raw), out); err != nil {
			ps.t.Fatalf("body %.200q: %v", raw, err)
		}
	}
	return raw
}

func (ps *profileSession) setOverride(req overridePost) overridesResponse {
	ps.t.Helper()
	var got overridesResponse
	ps.send(http.MethodPost, "/api/overrides", req, http.StatusOK, &got)
	return got
}

func (ps *profileSession) expert(p profile.Profile, sha string) expertResponse {
	ps.t.Helper()
	var got expertResponse
	ps.send(http.MethodPost, "/api/expert", sessionRequest{Profile: p, SourceSHA256: sha}, http.StatusOK, &got)
	return got
}

func (ps *profileSession) listOverrides() overridesResponse {
	ps.t.Helper()
	var got overridesResponse
	ps.send(http.MethodGet, "/api/overrides", nil, http.StatusOK, &got)
	return got
}

// roleProfile is domainProfile(domain) with the provider preset applied, so its features have Advanced pages.
func (ps *profileSession) roleProfile(domain string) profile.Profile {
	ps.t.Helper()
	return ps.mustPreset(domainProfile(domain), model.RoleProvider).Profile
}

// origins maps each listed override's path to its origin.
func origins(r overridesResponse) map[string]overrides.Origin {
	out := map[string]overrides.Origin{}
	for _, o := range r.Overrides {
		out[o.Path] = o.Origin
	}
	return out
}

// TestAdvancedOverrideSurvivesFoundations: a key set through Advanced appears verbatim in the composed file after a
// foundation change, and is listed as a hand override.
func TestAdvancedOverrideSurvivesFoundations(t *testing.T) {
	ps := newProfileSession(t)
	p := ps.roleProfile("one.example")
	var adv advancedResponse
	ps.send(http.MethodPost, "/api/advanced", advancedRequest{sessionRequest: sessionRequest{Profile: p}, Feature: freeFeature},
		http.StatusOK, &adv)
	if adv.Count == 0 || adv.Count != len(adv.Fields) {
		t.Fatalf("advanced count = %d for %d fields", adv.Count, len(adv.Fields))
	}
	ps.setOverride(overridePost{Profile: p, Feature: freeFeature, Path: freeKey, Value: handValue})
	for _, domain := range []string{"one.example", "two.example"} {
		got := ps.expert(ps.roleProfile(domain), "")
		if !strings.Contains(got.Text, "tag: "+handValue) || !strings.Contains(got.Text, domain) {
			t.Errorf("composed file for %s lacks the override or the domain:\n%s", domain, got.Text)
		}
	}
	if o := origins(ps.listOverrides()); o[freeKey] != overrides.OriginHand {
		t.Errorf("overrides = %v, want %s from hand", o, freeKey)
	}
	if status, raw, got := ps.render(ps.roleProfile("two.example"), ""); status != http.StatusOK || hasLeaf(got, freeKey) {
		t.Errorf("render status = %d, want the override outside the tree: %.300s", status, raw)
	}
}

// hasLeaf reports whether the render tree holds path.
func hasLeaf(b renderBody, path string) bool {
	for _, l := range b.Tree.Leaves {
		if l.Path == path {
			return true
		}
	}
	return false
}

// TestExpertRoundTrip: saving the composed file unchanged keeps the loaded layer byte for byte.
func TestExpertRoundTrip(t *testing.T) {
	src, err := os.ReadFile(filepath.Clean(providerFile))
	if err != nil {
		t.Fatal(err)
	}
	ps := newProfileSession(t)
	sha := ps.load("provider.yaml", string(src)).SHA256
	p := profile.Profile{Target: completeTarget()}
	opened := ps.expert(p, sha)
	if len(opened.Owned) == 0 {
		t.Error("no owned units marked")
	}
	var saved expertSaveResponse
	ps.send(http.MethodPut, "/api/expert", expertPut{Profile: p, SourceSHA256: sha, Text: opened.Text, BaseSHA256: opened.SHA256},
		http.StatusOK, &saved)
	if len(saved.Hand)+len(saved.Removed)+len(saved.Rerendered) != 0 {
		t.Errorf("unchanged save reported %+v", saved.ReplaceReport)
	}
	if saved.Text != opened.Text {
		t.Error("the recomposed text differs from the saved one")
	}
	if got := loadedSlot(ps.srv).Bytes(); !bytes.Equal(got, src) {
		t.Error("an unchanged save changed the layer's bytes")
	}
}

// TestExpertEditBecomesHand: a key typed into the editor becomes a hand override.
func TestExpertEditBecomesHand(t *testing.T) {
	ps := newProfileSession(t)
	p := domainProfile("one.example")
	opened := ps.expert(p, "")
	const parent, typedKey = "\nscorpio:\n", "scorpio.handKey"
	if !strings.Contains(opened.Text, parent) {
		t.Fatalf("composed file has no block mapping scorpio:\n%s", opened.Text)
	}
	text := strings.Replace(opened.Text, parent, parent+"  handKey: "+handValue+" # typed\n", 1)
	var saved expertSaveResponse
	ps.send(http.MethodPut, "/api/expert", expertPut{Profile: p, Text: text, BaseSHA256: opened.SHA256}, http.StatusOK, &saved)
	if len(saved.Hand) != 1 || saved.Hand[0] != typedKey || !strings.Contains(saved.Text, handValue+" # typed") {
		t.Errorf("hand = %v, want [%s] kept as typed", saved.Hand, typedKey)
	}
	if o := origins(ps.listOverrides()); o[typedKey] != overrides.OriginHand {
		t.Errorf("overrides = %v, want %s from hand", o, typedKey)
	}
}

// TestExpertOwnedEditKept: an edited owned key is pinned in the save's response, which matches a fresh composition.
func TestExpertOwnedEditKept(t *testing.T) {
	ps := newProfileSession(t)
	p := domainProfile("one.example")
	opened := ps.expert(p, "")
	const owned, edited, ownedKey = "did: did:web:one.example\n", "did: did:web:two.example\n", "contract-management.did"
	if !strings.Contains(opened.Text, owned) {
		t.Fatalf("composed file has no owned line %q:\n%s", owned, opened.Text)
	}
	text := strings.Replace(opened.Text, owned, edited, 1)
	var saved expertSaveResponse
	ps.send(http.MethodPut, "/api/expert", expertPut{Profile: p, Text: text, BaseSHA256: opened.SHA256}, http.StatusOK, &saved)
	if !slices.Contains(saved.Hand, ownedKey) || strings.Count(saved.Text, owned) != strings.Count(text, owned) {
		t.Errorf("hand = %v, text keeps the edit = %t, want %s pinned", saved.Hand, strings.Contains(saved.Text, edited), ownedKey)
	}
	if fresh := ps.expert(p, ""); fresh.SHA256 != saved.SHA256 || fresh.Text != saved.Text {
		t.Errorf("save response sha %s differs from a fresh composition %s", saved.SHA256, fresh.SHA256)
	}
}

// TestExpertStaleSave: a save based on an older composition gets 409 and the fresh text.
func TestExpertStaleSave(t *testing.T) {
	ps := newProfileSession(t)
	p := domainProfile("one.example")
	opened := ps.expert(p, "")
	ps.setOverride(overridePost{Profile: p, Path: freeKey, Value: handValue})
	var stale staleBody
	ps.send(http.MethodPut, "/api/expert", expertPut{Profile: p, Text: opened.Text, BaseSHA256: opened.SHA256},
		http.StatusConflict, &stale)
	if stale.SHA256 == opened.SHA256 || !strings.Contains(stale.Text, handValue) {
		t.Errorf("stale body = %+v, want the fresh text", stale)
	}
}

// TestSchemaErrorBlocksRender: an invalid value is refused by the Advanced form and, when loaded, blocks generate.
func TestSchemaErrorBlocksRender(t *testing.T) {
	ps := newProfileSession(t)
	p := profile.Profile{Target: completeTarget()}
	ps.send(http.MethodPost, "/api/overrides", overridePost{Profile: p, Feature: schemaFeature, Path: schemaKey, Value: "many"},
		http.StatusUnprocessableEntity, nil)
	sha := ps.load(valuesName, "identityhub:\n  autoscaling:\n    maxReplicas: many\n").SHA256
	status, raw, _ := ps.render(p, sha)
	if status != http.StatusOK {
		t.Fatalf("render status = %d: %s", status, raw)
	}
	var got struct {
		Findings []check.Finding `json:"findings"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if !check.Blocking(got.Findings) || !strings.Contains(raw, `"overrides.`+schemaKey+`"`) {
		t.Errorf("findings = %+v, want a blocking schema error at %s", got.Findings, schemaKey)
	}
	if e := ps.expert(p, sha); len(e.Findings) == 0 {
		t.Error("the editor shows no schema finding")
	}
}

// TestOverrideRefusals: each refusal is a 422 with its reason code.
func TestOverrideRefusals(t *testing.T) {
	ps := newProfileSession(t)
	bundles, err := model.Versions(ps.srv.models)
	if err != nil {
		t.Fatal(err)
	}
	b := findBundle(bundles, dscChart, latestChart)
	owned := b.CompiledFoundations()[0].Targets[0].Path.String()
	yaml := func(s string) *string { return &s }
	p := ps.roleProfile("one.example")
	tests := []struct {
		name   string
		file   string
		req    overridePost
		reason overrides.Reason
	}{
		{"outside the feature", "", overridePost{Feature: schemaFeature, Path: freeKey, Value: "x"}, overrides.ReasonOutsideFeature},
		{"owned key", "", overridePost{Path: owned, Value: "x"}, overrides.ReasonOwnedKey},
		{"schema", "", overridePost{Path: schemaKey, Value: "many"}, overrides.ReasonSchema},
		{"secret", "", overridePost{Path: "identityhub.superuser.key", Value: "s3cr3t"}, overrides.ReasonSecretKey},
		{"invalid yaml", "", overridePost{Path: freeKey, YAML: yaml("[unclosed")}, overrides.ReasonInvalidYAML},
		{"not a mapping", "scorpio:\n  image: plain\n", overridePost{Path: freeKey, Value: "x"}, overrides.ReasonNotMapping},
		{"through an alias", "base: &b\n  image:\n    tag: a\nscorpio: *b\n", overridePost{Path: freeKey, Value: "x"},
			overrides.ReasonAliasPath},
		{"flow context", "scorpio: {image: {tag: a}}\n", overridePost{Path: "scorpio.image.extra", YAML: yaml("a: 1\nb: 2\n")},
			overrides.ReasonFlowContext},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := tt.req
			req.Profile = p
			if tt.file != "" {
				req.SourceSHA256 = ps.load(valuesName, tt.file).SHA256
			}
			var got refusalBody
			ps.send(http.MethodPost, "/api/overrides", req, http.StatusUnprocessableEntity, &got)
			if got.Reason != tt.reason || got.Path != req.Path || got.Message == "" {
				t.Errorf("refusal = %+v, want %s at %s", got, tt.reason, req.Path)
			}
		})
	}
}

// TestExpertRefusals: an editor text the layer cannot take is a 422 with its reason code.
func TestExpertRefusals(t *testing.T) {
	ps := newProfileSession(t)
	p := domainProfile("one.example")
	tests := []struct {
		name   string
		extra  string
		reason overrides.Reason
	}{
		{"invalid yaml", "bad: [unclosed\n", overrides.ReasonInvalidYAML},
		{"multi-document", "---\nother: 1\n", overrides.ReasonMultiDocument},
		{"duplicate key", "dup: 1\ndup: 2\n", overrides.ReasonDuplicateKey},
		{"merge key", "<<: {a: 1}\n", overrides.ReasonMergeKey},
		{"secret", "identityhub:\n  superuser:\n    key: s3cr3t\n", overrides.ReasonSecretKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opened := ps.expert(p, "")
			var got refusalBody
			ps.send(http.MethodPut, "/api/expert", expertPut{Profile: p, Text: opened.Text + tt.extra, BaseSHA256: opened.SHA256},
				http.StatusUnprocessableEntity, &got)
			if got.Reason != tt.reason {
				t.Errorf("refusal = %+v, want %s", got, tt.reason)
			}
		})
	}
}

// TestRemoveOverride: DELETE takes a hand override out; a path that is no listed override is refused.
func TestRemoveOverride(t *testing.T) {
	ps := newProfileSession(t)
	p := profile.Profile{Target: completeTarget()}
	ps.send(http.MethodDelete, "/api/overrides?path="+freeKey, nil, http.StatusNotFound, nil)
	ps.setOverride(overridePost{Profile: p, Path: freeKey, Value: handValue})
	// The layer holds scorpio as the parent of the override, which is no override of its own.
	ps.send(http.MethodDelete, "/api/overrides?path=scorpio", nil, http.StatusNotFound, nil)
	if got := origins(ps.listOverrides()); got[freeKey] != overrides.OriginHand {
		t.Fatalf("overrides after a refused remove = %v, want %s kept", got, freeKey)
	}
	var got overridesResponse
	ps.send(http.MethodDelete, "/api/overrides?path="+url.QueryEscape(freeKey), nil, http.StatusOK, &got)
	if got.Count != 0 {
		t.Errorf("overrides after remove = %+v, want none", got.Overrides)
	}
	if e := ps.expert(p, ""); strings.Contains(e.Text, handValue) {
		t.Error("the removed override is still composed")
	}
}

// TestLoadReplacesHandEdits: a load after hand edits makes the loaded file the layer.
func TestLoadReplacesHandEdits(t *testing.T) {
	ps := newProfileSession(t)
	p := profile.Profile{Target: completeTarget()}
	ps.setOverride(overridePost{Profile: p, Path: freeKey, Value: handValue})
	ps.load(valuesName, "unknownTop: 1\n")
	got := origins(ps.listOverrides())
	if _, ok := got[freeKey]; ok || got["unknownTop"] != overrides.OriginLoaded {
		t.Errorf("overrides = %v, want only the loaded unknownTop", got)
	}
}

// TestEditWithoutSourceKeepsLoaded: an edit that names no loaded file is refused with 409 while one is loaded, so
// the loaded file and the hand edits over it are never dropped silently; replaceLoaded confirms the replace.
func TestEditWithoutSourceKeepsLoaded(t *testing.T) {
	const otherKey = "scorpio.image.pullPolicy"
	p := profile.Profile{Target: completeTarget()}
	tests := []struct {
		name string
		edit func(ps *profileSession, confirm bool, want int) string
	}{
		{"advanced set", func(ps *profileSession, confirm bool, want int) string {
			return ps.send(http.MethodPost, "/api/overrides",
				overridePost{Profile: p, Path: otherKey, Value: "Always", ReplaceLoaded: confirm}, want, nil)
		}},
		{"expert save", func(ps *profileSession, confirm bool, want int) string {
			e := ps.expert(p, "")
			return ps.send(http.MethodPut, "/api/expert",
				expertPut{Profile: p, Text: e.Text, BaseSHA256: e.SHA256, ReplaceLoaded: confirm}, want, nil)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ps := newProfileSession(t)
			rep := ps.load(valuesName, "unknownTop: 1\n")
			ps.setOverride(overridePost{Profile: p, SourceSHA256: rep.SHA256, Path: freeKey, Value: handValue})
			before := origins(ps.listOverrides())

			if raw := tt.edit(ps, false, http.StatusConflict); !strings.Contains(raw, reasonReplacesLayer) {
				t.Errorf("409 body = %s, want reason %s", raw, reasonReplacesLayer)
			}
			if got := origins(ps.listOverrides()); !maps.Equal(got, before) {
				t.Fatalf("overrides after a refused edit = %v, want %v", got, before)
			}

			tt.edit(ps, true, http.StatusOK)
			if got := origins(ps.listOverrides()); got["unknownTop"] != "" || got[freeKey] != "" {
				t.Errorf("overrides after a confirmed replace = %v, want the loaded layer gone", got)
			}
		})
	}
}

// TestSaveProfileNotesHandOverrides: saving with hand overrides says they live only in this session.
func TestSaveProfileNotesHandOverrides(t *testing.T) {
	ps := newProfileSession(t)
	p := profile.Profile{Target: completeTarget()}
	ps.setOverride(overridePost{Profile: p, Path: freeKey, Value: handValue})
	status, raw, got := ps.save(saveRequest{Path: filepath.Join(t.TempDir(), profileName), Profile: p})
	if status != http.StatusOK {
		t.Fatalf("save status = %d: %s", status, raw)
	}
	if !strings.Contains(strings.Join(got.Notes, "\n"), "1 hand-made overrides") {
		t.Errorf("notes = %q, want the hand-override note", got.Notes)
	}
	if strings.Contains(raw, handValue) {
		t.Error("the override value reached the profile response")
	}
}

// TestOverrideValueNeverLogged: no log line carries a value set through POST /api/overrides.
func TestOverrideValueNeverLogged(t *testing.T) {
	var buf bytes.Buffer
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })
	ps := newProfileSession(t)
	p := profile.Profile{Target: completeTarget()}
	ps.setOverride(overridePost{Profile: p, Path: freeKey, Value: handValue})
	ps.send(http.MethodPost, "/api/overrides", overridePost{Profile: p, Path: freeKey, YAML: func() *string {
		s := handValue + ": [unclosed"
		return &s
	}()}, http.StatusUnprocessableEntity, nil)
	ps.listOverrides()
	if strings.Contains(buf.String(), handValue) {
		t.Errorf("log carries the override value:\n%s", buf.String())
	}
}
