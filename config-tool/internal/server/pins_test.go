package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	// serverDomainLabel is serverDomainID's label in the shipped bundle.
	serverDomainLabel = "Status list server domain"
	hostStatusListID  = "host.statusList"
)

// hasPin reports whether pins hold an answer pin on id or a leaf pin on path.
func hasPin(pins []pinBody, kind render.PinKind, key string) bool {
	return slices.ContainsFunc(pins, func(p pinBody) bool { return p.Kind == kind && (p.ID == key || p.Path == key) })
}

// TestPinsSurviveSaveAndOpen: an answer pin and a leaf pin of the loaded file come back after save and open; loading
// the file without the hand-edited key releases the leaf pin. An unknown key kept at its rendered value stays a pin,
// because it no longer follows its sources.
func TestPinsSurviveSaveAndOpen(t *testing.T) {
	ps := newProfileSession(t)
	dir := t.TempDir()
	writeBytes(t, filepath.Join(dir, valuesName), handEditedValues)
	report := ps.load(valuesName, handEditedValues)
	p := domainProfile(renderDomain)
	p.Answers[serverDomainID] = handEdited
	path := filepath.Join(dir, profileName)
	ps.mustSave(saveRequest{Path: path, SourceSHA256: report.SHA256, Profile: p})

	_, raw, opened := ps.open(path)
	if opened.Report == nil {
		t.Fatalf("open restored no source: %s", raw)
	}
	pins := ps.mustRender(opened.Profile, opened.Report.SHA256).Pins
	if !hasPin(pins, render.PinAnswer, serverDomainID) || !hasPin(pins, render.PinLeaf, keycloakURLPath) {
		t.Errorf("pins after open = %+v, want %s and %s", pins, serverDomainID, keycloakURLPath)
	}

	sha := ps.load(valuesName, "keycloak:\n  realm: {}\n").SHA256
	if pins := ps.mustRender(opened.Profile, sha).Pins; hasPin(pins, render.PinLeaf, keycloakURLPath) {
		t.Errorf("pins after reload without the key = %+v, want no pin on %s", pins, keycloakURLPath)
	}
}

// TestRenderLabelsInheritedEntries: the derived diff and the pins name a Stage 6 question by its label and stage.
func TestRenderLabelsInheritedEntries(t *testing.T) {
	ps := newProfileSession(t)
	ps.mustRender(domainProfile(renderDomain), "")
	got := ps.mustRender(domainProfile(otherRenderDomain), "")
	i := slices.IndexFunc(got.Derived.Rederived, func(c rederivedBody) bool { return c.ID == serverDomainID })
	if i < 0 {
		t.Fatalf("re-derived = %+v, want %s", got.Derived.Rederived, serverDomainID)
	}
	if c := got.Derived.Rederived[i]; c.Label != serverDomainLabel || c.Stage != model.StageConfiguration {
		t.Errorf("re-derived %s = %+v, want label %q, stage %s", serverDomainID, c, serverDomainLabel, model.StageConfiguration)
	}

	p := domainProfile(otherRenderDomain)
	p.Answers[serverDomainID] = handEdited
	pins := ps.mustRender(p, "").Pins
	want := []answerLabel{{ID: hostStatusListID, Label: "Status list host", Stage: model.StageFoundations}}
	if len(pins) != 1 || pins[0].Label != serverDomainLabel || pins[0].Stage != model.StageConfiguration ||
		!slices.Equal(pins[0].Sources, want) {
		t.Errorf("pins = %+v, want %s labelled, sourced from %+v", pins, serverDomainID, want)
	}
}

// TestQuestionsNameInheritedSource: GET /api/configuration names an inherited question's source with its label and stage.
func TestQuestionsNameInheritedSource(t *testing.T) {
	ps := newProfileSession(t)
	resp, raw := do(t, ps.srv, request{path: configurationPath(completeTarget().Chart, latestChart), cookie: ps.cookie})
	var body struct {
		Features []struct {
			Questions []struct {
				AnswerID     string       `json:"answerId"`
				InheritsFrom *answerLabel `json:"inheritsFrom"`
			} `json:"questions"`
		} `json:"features"`
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, raw)
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	for _, f := range body.Features {
		for _, q := range f.Questions {
			if q.AnswerID != serverDomainID {
				if q.InheritsFrom != nil && q.InheritsFrom.Label == "" {
					t.Errorf("%s inherits from an unlabelled %+v", q.AnswerID, q.InheritsFrom)
				}
				continue
			}
			want := answerLabel{ID: hostStatusListID, Label: "Status list host", Stage: model.StageFoundations}
			if q.InheritsFrom == nil || *q.InheritsFrom != want {
				t.Errorf("%s inheritsFrom = %+v, want %+v", serverDomainID, q.InheritsFrom, want)
			}
			return
		}
	}
	t.Errorf("questions lack %s", serverDomainID)
}
