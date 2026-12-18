package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/configuration"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	tmforumFeature  = "contract.tmforum"
	allInOneAnswer  = "contract.tmforum.allInOne"
	allInOnePath    = "tm-forum-api.allInOne.enabled"
	edcFeature      = "dsp.edc"
	tracingFeature  = "obs.tracing"
	tracingKey      = "tracing"
	dsConfigFeature = "dsp.config"
	modelsQuestion  = "supportedModels"
	loadedModel     = "https://schemas.example.org/model.json"
	// modelsValues hand-writes a Stage 6 list, which a load cannot read back, so the render keeps it pinned.
	modelsValues = "dataSpaceConfig:\n  supportedModels:\n    - " + loadedModel + "\n"
	// generatedModelsValues is that list under an owned marker, which no leaf can derive its answer from.
	generatedModelsValues = roundtrip.HeaderPrefix + "v0.2.0 for chart " + latestChart + "\n" +
		roundtrip.HeaderOwnedLine + "\n\n" +
		"dataSpaceConfig:\n  # dsc-config:owned dsp.config.supportedModels\n  supportedModels:\n" +
		"    - " + loadedModel + "\n"
)

// configurationPath is GET /api/configuration for chart and version.
func configurationPath(chart, version string) string {
	q := url.Values{}
	if chart != "" {
		q.Set(queryChart, chart)
	}
	if version != "" {
		q.Set(queryVersion, version)
	}
	return "/api/configuration?" + q.Encode()
}

// pages posts p with the load sha names to POST /api/configuration and fails the test on any status but 200.
func (ps *profileSession) pages(p profile.Profile, sha string) pagesResponse {
	ps.t.Helper()
	status, raw := ps.post("/api/configuration", pagesRequest{Profile: p, SourceSHA256: sha})
	if status != http.StatusOK {
		ps.t.Fatalf("configuration status = %d: %s", status, raw)
	}
	var got pagesResponse
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		ps.t.Fatalf("body %q is not a pages response: %v", raw, err)
	}
	return got
}

// customProfile is the custom preset, which turns nothing on, with features toggled on.
func customProfile(t *testing.T, features ...string) profile.Profile {
	t.Helper()
	on := map[string]bool{}
	for _, id := range features {
		on[id] = true
	}
	return presetRenderProfile(t, model.RoleCustom, on)
}

// pageOf is the page of feature, or nil.
func pageOf(got pagesResponse, feature string) *configuration.Page {
	i := slices.IndexFunc(got.Pages, func(pg configuration.Page) bool { return pg.Feature == feature })
	if i < 0 {
		return nil
	}
	return &got.Pages[i]
}

// leafAt is the value of the render leaf at path; false without one.
func leafAt(b renderBody, path string) (any, bool) {
	i := slices.IndexFunc(b.Tree.Leaves, func(l renderLeaf) bool { return l.Path == path })
	if i < 0 {
		return nil, false
	}
	return b.Tree.Leaves[i].Value, true
}

func TestConfigurationQuestions(t *testing.T) {
	ps := newProfileSession(t)
	tests := []struct {
		name    string
		chart   string
		version string
		status  int
	}{
		{name: "latest DSC", chart: load.DefaultChart, status: http.StatusOK},
		{name: "pinned DSC", chart: load.DefaultChart, version: latestChart, status: http.StatusOK},
		{name: "unknown chart", chart: "no-such-chart", status: http.StatusNotFound},
		{name: "unknown version", chart: load.DefaultChart, version: "0.0.1", status: http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := do(t, ps.srv, request{path: configurationPath(tc.chart, tc.version), cookie: ps.cookie})
			if resp.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tc.status, raw)
			}
			if tc.status != http.StatusOK {
				return
			}
			var got struct {
				Features []struct {
					Feature   string          `json:"feature"`
					Keys      json.RawMessage `json:"keys"`
					Questions []struct {
						AnswerID string             `json:"answerId"`
						Type     model.QuestionType `json:"type"`
						Default  any                `json:"default"`
						Renders  []struct {
							Path string `json:"path"`
						} `json:"renders"`
					} `json:"questions"`
				} `json:"features"`
			}
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			b := latestBundle(t, mustBundles(t, ps.srv), load.DefaultChart)
			var want []string
			wantKeys := map[string][]string{}
			for _, f := range b.Features {
				if f.Chart == b.Chart {
					want = append(want, f.ID)
					wantKeys[f.ID] = f.Keys
				}
			}
			var ids []string
			gotKeys := map[string][]string{}
			for _, f := range got.Features {
				ids = append(ids, f.Feature)
				// The UI's "Chart keys" line reads them; a feature without keys sends [], never null.
				var keys []string
				if string(f.Keys) == "null" || json.Unmarshal(f.Keys, &keys) != nil || keys == nil {
					t.Errorf("%s keys = %s, want a JSON list", f.Feature, f.Keys)
				} else if !slices.Equal(keys, nonNil(wantKeys[f.Feature])) {
					t.Errorf("%s keys = %v, want the catalogue's %v", f.Feature, keys, wantKeys[f.Feature])
				}
				gotKeys[f.Feature] = keys
			}
			if !slices.Equal(ids, want) {
				t.Errorf("features = %v, want the chart's features in catalogue order %v", ids, want)
			}
			if !slices.Contains(gotKeys[tracingFeature], tracingKey) {
				t.Errorf("%s keys = %v, want them to hold %s", tracingFeature, gotKeys[tracingFeature], tracingKey)
			}
			var found bool
			for _, f := range got.Features {
				for _, q := range f.Questions {
					if q.AnswerID != allInOneAnswer {
						continue
					}
					found = f.Feature == tmforumFeature
					if q.Type != model.QuestionBool || q.Default != false || len(q.Renders) != 1 || q.Renders[0].Path != allInOnePath {
						t.Errorf("question = %+v, want a bool defaulting to false rendering %s", q, allInOnePath)
					}
				}
			}
			if !found {
				t.Errorf("no question %s on %s", allInOneAnswer, tmforumFeature)
			}
		})
	}
}

func TestConfigurationPages(t *testing.T) {
	ps := newProfileSession(t)
	three := []string{tmforumFeature, edcFeature, dsConfigFeature}
	got := ps.pages(customProfile(t, three...), "")
	var ids []string
	for _, pg := range got.Pages {
		ids = append(ids, pg.Feature)
		if pg.Status != configuration.StatusDefaults {
			t.Errorf("untouched page %s status = %s, want %s", pg.Feature, pg.Status, configuration.StatusDefaults)
		}
	}
	slices.Sort(ids)
	if want := slices.Sorted(slices.Values(three)); !slices.Equal(ids, want) {
		t.Errorf("pages = %v, want %v", ids, want)
	}
	if got.NeedConfiguration != len(three) {
		t.Errorf("needConfiguration = %d, want %d", got.NeedConfiguration, len(three))
	}
	if _, ok := leafAt(ps.mustRender(customProfile(t, three...), ""), allInOnePath); ok {
		t.Errorf("untouched page renders %s", allInOnePath)
	}

	answered := customProfile(t, three...)
	answered.Answers[allInOneAnswer] = false
	got = ps.pages(answered, "")
	if pg := pageOf(got, tmforumFeature); pg == nil || pg.Status != configuration.StatusConfigured ||
		!slices.Equal(pg.Answered, []string{allInOneAnswer}) {
		t.Errorf("answered page = %+v, want configured with %s answered", pg, allInOneAnswer)
	}
	if got.NeedConfiguration != len(three)-1 {
		t.Errorf("needConfiguration = %d, want %d", got.NeedConfiguration, len(three)-1)
	}
	// An answer equal to the default still renders (ADR 0044).
	if v, ok := leafAt(ps.mustRender(answered, ""), allInOnePath); !ok || v != false {
		t.Errorf("%s = %v (present %t), want false", allInOnePath, v, ok)
	}
}

// Every list of a page reaches the UI as [], never null, even when it is empty.
func TestConfigurationPagesListsNeverNull(t *testing.T) {
	ps := newProfileSession(t)
	status, raw := ps.post("/api/configuration", pagesRequest{Profile: customProfile(t, tmforumFeature)})
	if status != http.StatusOK {
		t.Fatalf("configuration status = %d: %s", status, raw)
	}
	var got struct {
		Pages []map[string]json.RawMessage `json:"pages"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil || len(got.Pages) == 0 {
		t.Fatalf("body %q has no pages: %v", raw, err)
	}
	lists := []string{"questions", "answered", "kept", "underived", "inherited", "overridden", "missing"}
	for _, pg := range got.Pages {
		for _, key := range lists {
			var v []string
			if field, ok := pg[key]; !ok || json.Unmarshal(field, &v) != nil || v == nil {
				t.Errorf("page %s: %s = %s, want a list", pg["feature"], key, pg[key])
			}
		}
	}
}

func TestConfigurationPagesWithRole(t *testing.T) {
	ps := newProfileSession(t)
	p := customProfile(t, tmforumFeature)
	if pageOf(ps.pages(p, ""), tmforumFeature) == nil {
		t.Fatalf("no page for the enabled %s", tmforumFeature)
	}
	p.Features[tmforumFeature] = profile.FeatureState{Enabled: false, Source: profile.SourceUser}
	p.Answers[allInOneAnswer] = true
	if pageOf(ps.pages(p, ""), tmforumFeature) != nil {
		t.Errorf("a feature turned off keeps its page")
	}
	if v, ok := leafAt(ps.mustRender(p, ""), allInOnePath); ok {
		t.Errorf("an off feature's answer renders %s = %v", allInOnePath, v)
	}
}

// Without a role nothing is gated, so an answered question renders and gets its page (ADR 0044).
func TestConfigurationPagesWithoutRole(t *testing.T) {
	ps := newProfileSession(t)
	p := domainProfile(renderDomain)
	if got := ps.pages(p, ""); len(got.Pages) != 0 {
		t.Errorf("pages = %+v, want none", got.Pages)
	}
	p.Answers[allInOneAnswer] = true
	if pg := pageOf(ps.pages(p, ""), tmforumFeature); pg == nil || pg.Status != configuration.StatusConfigured {
		t.Errorf("page = %+v, want %s configured", pg, tmforumFeature)
	}
	if v, ok := leafAt(ps.mustRender(p, ""), allInOnePath); !ok || v != true {
		t.Errorf("%s = %v (present %t), want true", allInOnePath, v, ok)
	}
}

func TestConfigurationPagesKeepLoadedList(t *testing.T) {
	ps := newProfileSession(t)
	sha := ps.load(valuesName, modelsValues).SHA256
	p := customProfile(t, dsConfigFeature)
	want := model.QuestionID(dsConfigFeature, modelsQuestion)

	pg := pageOf(ps.pages(p, sha), dsConfigFeature)
	if pg == nil || !slices.Equal(pg.Kept, []string{want}) || pg.Status != configuration.StatusConfigured {
		t.Errorf("page = %+v, want %s kept and configured", pg, want)
	}
	// Without the source nothing is pinned.
	if pg := pageOf(ps.pages(p, ""), dsConfigFeature); pg == nil || len(pg.Kept) != 0 || pg.Status != configuration.StatusDefaults {
		t.Errorf("page without source = %+v, want nothing kept", pg)
	}
	sha = ps.load(valuesName, generatedModelsValues).SHA256
	if pg := pageOf(ps.pages(p, sha), dsConfigFeature); pg == nil || !slices.Equal(pg.Underived, []string{want}) ||
		len(pg.Kept) != 0 || pg.Status != configuration.StatusDefaults {
		t.Errorf("generated page = %+v, want %s underived", pg, want)
	}
	if status, raw := ps.post("/api/configuration", pagesRequest{Profile: p, SourceSHA256: "deadbeef"}); status != http.StatusUnprocessableEntity {
		t.Errorf("unknown source: status = %d, want %d: %s", status, http.StatusUnprocessableEntity, raw)
	}
}

func TestConfigurationAnswersSurviveSaveAndOpen(t *testing.T) {
	ps := newProfileSession(t)
	path := filepath.Join(t.TempDir(), profileName)
	p := customProfile(t, tmforumFeature, dsConfigFeature)
	p.Answers[allInOneAnswer] = true
	models := model.QuestionID(dsConfigFeature, modelsQuestion)
	p.Answers[models] = []any{loadedModel}
	ps.mustSave(saveRequest{Path: path, Profile: p})

	status, raw, opened := ps.open(path)
	if status != http.StatusOK {
		t.Fatalf("open status = %d: %s", status, raw)
	}
	if v := opened.Profile.Answers[allInOneAnswer]; v != true {
		t.Errorf("reopened %s = %v, want true", allInOneAnswer, v)
	}
	if v, ok := opened.Profile.Answers[models].([]any); !ok || !slices.Equal(v, []any{loadedModel}) {
		t.Errorf("reopened %s = %#v, want [%s]", models, opened.Profile.Answers[models], loadedModel)
	}
	got := ps.pages(opened.Profile, "")
	for _, id := range []string{tmforumFeature, dsConfigFeature} {
		if pg := pageOf(got, id); pg == nil || pg.Status != configuration.StatusConfigured {
			t.Errorf("reopened page %s = %+v, want configured", id, pg)
		}
	}
}

// TestConfigurationQuestionsTrustAnchor pins that trust-anchor pages carry the catalogue's title, summary and docs,
// which its bundle does not declare, and the bodies' questions.
func TestConfigurationQuestionsTrustAnchor(t *testing.T) {
	ps := newProfileSession(t)
	resp, raw := do(t, ps.srv, request{path: configurationPath(trustAnchorChart, ""), cookie: ps.cookie})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, raw)
	}
	type question struct {
		AnswerID string `json:"answerId"`
	}
	var got struct {
		Features []struct {
			Feature, Title, Summary, Docs string
			Questions                     []question
		}
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"ta.registry": "ta.registry.fullnameOverride", "ta.onboarding": "",
		"consent.authority": "consent.authority.holderDid", "obs.metrics": "obs.metrics.scrapers",
	}
	ids := []string{}
	for _, f := range got.Features {
		ids = append(ids, f.Feature)
		if f.Title == "" || f.Summary == "" || f.Docs == "" {
			t.Errorf("%s = %q / %q / %q, want the catalogue's title, summary and docs", f.Feature, f.Title, f.Summary, f.Docs)
		}
		answer, ok := want[f.Feature]
		if !ok {
			t.Errorf("unexpected feature %s", f.Feature)
		}
		if answer != "" && !slices.ContainsFunc(f.Questions, func(q question) bool { return q.AnswerID == answer }) {
			t.Errorf("%s has no question %s", f.Feature, answer)
		}
	}
	if len(ids) != len(want) {
		t.Errorf("features = %v, want %d", ids, len(want))
	}
}

// TestConfigurationTrustAnchorBodies pins that a trust-anchor target reads its feature bodies from its own bundle
// (ADR 0048): the Operator's toggles render their switches and every on feature gets a Stage 6 page.
func TestConfigurationTrustAnchorBodies(t *testing.T) {
	ps := newProfileSession(t)
	p := presetRenderProfile(t, model.RoleOperator, map[string]bool{"ta.onboarding": true, "consent.authority": true})
	if p.Target.Chart != trustAnchorChart {
		t.Fatalf("target chart = %s, want %s", p.Target.Chart, trustAnchorChart)
	}
	tree := ps.mustRender(p, "")
	for _, path := range []string{"trusted-issuers-list.enabled", "consentManagement.enabled", "consent-manager.enabled", "consent-facade.enabled"} {
		if v, ok := leafAt(tree, path); !ok || v != true {
			t.Errorf("%s = %v (present %t), want true", path, v, ok)
		}
	}
	got := ps.pages(p, "")
	for _, id := range []string{"ta.registry", "ta.onboarding", "consent.authority"} {
		if pageOf(got, id) == nil {
			t.Errorf("no page for the enabled %s in %+v", id, got.Pages)
		}
	}
}
