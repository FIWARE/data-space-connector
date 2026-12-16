package server

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/configuration"
	"github.com/FIWARE/data-space-connector/config-tool/internal/dataspace"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	policiesFeature     = "access.policies"
	verificationFeature = "access.verification"
	externalFeature     = "data.external"
	servicesAnswer      = "access.policies.services"
	dataServiceID       = "data-service"
	tmfAPIID            = "tmf-api"
	renamedServiceID    = "broker"
	userCredential      = "UserCredential"
	operatorCredential  = "OperatorCredential"
	servicesTIR         = "https://tir.example.org/"
)

// servicesSession is a profile session whose profile renders both seeds.
func servicesSession(t *testing.T) (*profileSession, profile.Profile) {
	t.Helper()
	p := customProfile(t, policiesFeature, verificationFeature, scorpioFeature, tmforumFeature, externalFeature)
	p.Answers[dataspace.TIRAddressID] = servicesTIR
	p.Answers[dataspace.CredentialTypesID] = []any{
		map[string]any{"type": userCredential, "description": "user"},
		map[string]any{"type": operatorCredential, "description": "operator"},
	}
	return newProfileSession(t), p
}

// renamed is p with the data-service seed stored as an edit under another id, which moves its elements' keys.
func renamed(t *testing.T, p profile.Profile) profile.Profile {
	t.Helper()
	b := servicesBundle(t)
	c, _ := b.Services()
	i := slices.IndexFunc(c.Seeds, func(r model.ServiceRow) bool { return r.ID == dataServiceID })
	row := c.Seeds[i]
	row.ID, row.Feature = renamedServiceID, externalFeature
	p.Answers = cloneAnswers(p.Answers)
	p.Answers[servicesAnswer] = []any{map[string]any{"id": dataServiceID, "removed": true}, row.Answer()}
	return p
}

// cloneAnswers is a shallow copy of answers, so a variant leaves the original profile alone.
func cloneAnswers(answers map[string]any) map[string]any {
	out := make(map[string]any, len(answers))
	for k, v := range answers {
		out[k] = v
	}
	return out
}

// servicesBundle is the latest DSC bundle.
func servicesBundle(t *testing.T) model.Bundle {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	return *findBundle(bs, load.DefaultChart, latestChart)
}

// generated is the values file the tool writes for p, nothing loaded.
func generated(t *testing.T, p profile.Profile) string {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := render.Render(servicesBundle(t), p, render.Options{Catalogue: cat})
	if err != nil {
		t.Fatal(err)
	}
	out, err := yaml.Marshal(tree.Nested())
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// loadWith posts values as a multipart POST /api/load with the session profile p, nil for none.
func (ps *profileSession) loadWith(values string, p *profile.Profile) loadResponse {
	ps.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(formValues, valuesName)
	if err == nil {
		_, err = io.WriteString(fw, values)
	}
	if err == nil && p != nil {
		var data []byte
		if data, err = json.Marshal(p); err == nil {
			err = mw.WriteField(formProfile, string(data))
		}
	}
	if err == nil {
		err = mw.Close()
	}
	if err != nil {
		ps.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+ps.srv.Addr().String()+loadPath(valuesName), &body)
	if err != nil {
		ps.t.Fatal(err)
	}
	req.Header.Set(headerContentType, mw.FormDataContentType())
	req.Header.Set(headerOrigin, ownOrigin(ps.srv))
	req.AddCookie(ps.cookie)
	resp, err := client.Do(req)
	if err != nil {
		ps.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		ps.t.Fatalf("load status = %d: %s", resp.StatusCode, raw)
	}
	var report loadResponse
	if err := json.Unmarshal(raw, &report); err != nil {
		ps.t.Fatal(err)
	}
	return report
}

// retiredServices posts p to POST /api/render and returns the services of the elements it retires, sorted.
func (ps *profileSession) retiredServices(p profile.Profile, sha string) []string {
	ps.t.Helper()
	status, raw := ps.post("/api/render", renderRequest{Profile: p, SourceSHA256: sha})
	if status != http.StatusOK {
		ps.t.Fatalf("render status = %d: %s", status, raw)
	}
	var body struct {
		Tree struct {
			Retired []render.Retired `json:"retired"`
		} `json:"tree"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		ps.t.Fatal(err)
	}
	var ids []string
	for _, r := range body.Tree.Retired {
		ids = append(ids, r.Service)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// TestConfigurationServicesOffer pins the serviceTable field's offer: the allowed hosts with the seed that reserves
// each, the seeds in answer form, and the credential choices.
func TestConfigurationServicesOffer(t *testing.T) {
	ps := newProfileSession(t)
	resp, raw := do(t, ps.srv, request{path: configurationPath(load.DefaultChart, latestChart), cookie: ps.cookie})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, raw)
	}
	// Only the fields the offer needs: renders carry paths the response encodes as text.
	var got struct {
		Features []struct {
			Questions []struct {
				AnswerID string             `json:"answerId"`
				Type     model.QuestionType `json:"type"`
				Services *servicesBody      `json:"services"`
			} `json:"questions"`
		} `json:"features"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	var offer *servicesBody
	for _, f := range got.Features {
		for _, q := range f.Questions {
			if q.AnswerID == servicesAnswer {
				offer = q.Services
			}
			if q.Type != model.QuestionServiceTable && q.Services != nil {
				t.Errorf("%s offers services", q.AnswerID)
			}
		}
	}
	if offer == nil {
		t.Fatalf("no services offer for %s", servicesAnswer)
	}
	seeds := map[string]string{}
	for _, h := range offer.Hosts {
		seeds[h.ID] = h.Seed
	}
	want := map[string]string{"host.dataService": dataServiceID, "host.tmfApi": tmfAPIID, "host.contractManagement": ""}
	if !maps.Equal(seeds, want) {
		t.Errorf("hosts = %v, want %v", seeds, want)
	}
	var ids []any
	for _, s := range offer.Seeds {
		ids = append(ids, s.Row["id"])
	}
	if !slices.Equal(ids, []any{dataServiceID, tmfAPIID}) {
		t.Errorf("seeds = %v", ids)
	}
	if offer.OwnFeature != externalFeature || offer.CredentialTypes.ID != dataspace.CredentialTypesID ||
		!slices.Contains(offer.Formats, model.FormatSDJWT) || !slices.Contains(offer.Issuers, model.IssuersAny) {
		t.Errorf("offer = %+v", offer)
	}
}

// TestConfigurationServiceRows pins the rows and resolved hosts of POST /api/configuration, and that it renders
// without side effects on the loaded slot.
func TestConfigurationServiceRows(t *testing.T) {
	ps, p := servicesSession(t)
	got := ps.pages(p, "")
	if h := got.ServiceHosts["host.dataService"]; !strings.HasSuffix(h, renderDomain) {
		t.Errorf("host.dataService = %q, want one under %s", h, renderDomain)
	}
	pg := pageOf(got, policiesFeature)
	if pg == nil {
		t.Fatalf("no %s page", policiesFeature)
	}
	status := map[string]string{}
	for _, r := range pg.Services {
		status[r.ID] = r.Status
	}
	want := map[string]string{dataServiceID: render.ServiceRendered, tmfAPIID: render.ServiceRendered}
	if !maps.Equal(status, want) {
		t.Errorf("rows = %v, want %v", status, want)
	}
	if loadedSlot(ps.srv) != nil {
		t.Error("POST /api/configuration filled the loaded slot")
	}
	p.Answers[dataspace.CredentialTypesID] = []any{map[string]any{"type": operatorCredential, "description": "operator"}}
	pg = pageOf(ps.pages(p, ""), policiesFeature)
	if pg == nil || !slices.Contains(pg.Missing, servicesAnswer) || pg.Status != configuration.StatusIncomplete {
		t.Errorf("page without UserCredential = %+v, want the table missing", pg)
	}
}

// TestLoadRecordsWritten pins the reload-then-edit round trip (ADR 0046, Decision 3): a file loaded with the
// profile that wrote it is evidence, so renaming a row retires its old elements; loaded without one it is not.
func TestLoadRecordsWritten(t *testing.T) {
	ps, p := servicesSession(t)
	values := generated(t, p)

	sha := ps.loadWith(values, &p).SHA256
	if got := ps.retiredServices(p, sha); len(got) != 0 {
		t.Errorf("unchanged profile retires %v", got)
	}
	if got := ps.retiredServices(renamed(t, p), sha); !slices.Equal(got, []string{dataServiceID}) {
		t.Errorf("renamed row retires %v, want %s", got, dataServiceID)
	}
	sha = ps.loadWith(values, nil).SHA256
	if got := ps.retiredServices(renamed(t, p), sha); len(got) != 0 {
		t.Errorf("without evidence the rename retires %v", got)
	}
}

// TestLoadReportsWrittenNote pins that a session profile whose attach render fails is reported in the load's notes,
// and that a profile that renders adds none.
func TestLoadReportsWrittenNote(t *testing.T) {
	ps, p := servicesSession(t)
	values := generated(t, p)
	if got := ps.loadWith(values, &p).Notes; len(got) != 0 {
		t.Errorf("notes = %v, want none", got)
	}
	broken := p
	broken.Answers = cloneAnswers(p.Answers)
	broken.Answers[servicesAnswer] = "not a table"
	got := ps.loadWith(values, &broken).Notes
	if len(got) != 1 || !strings.Contains(got[0], valuesName) {
		t.Errorf("notes = %v, want one naming %s", got, valuesName)
	}
}

// TestLoadSettlesSessionModel pins that a multipart load settles the session profile's model as every other profile
// body does, so the UI's unresolved `model.version` still records evidence, and an unshipped model says why it does not.
func TestLoadSettlesSessionModel(t *testing.T) {
	const unshipped = "0.0.1"
	for _, tc := range []struct {
		name     string
		version  string
		evidence bool
	}{
		{name: "held model", version: latestChart, evidence: true},
		{name: "unresolved model", version: "", evidence: true},
		{name: "unshipped target", version: unshipped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ps, p := servicesSession(t)
			values := generated(t, p)
			p.Model.Version = tc.version
			if tc.version == unshipped {
				p.Target.ChartVersion = unshipped
			}
			got := ps.loadWith(values, &p)
			ps.srv.loadMu.Lock()
			written := ps.srv.written
			ps.srv.loadMu.Unlock()
			if tc.evidence != (len(written) > 0) {
				t.Errorf("written = %v, want evidence %t", written, tc.evidence)
			}
			if tc.evidence != (len(got.Notes) == 0) {
				t.Errorf("notes = %v, want a note only without evidence", got.Notes)
			}
		})
	}
}

// TestSavedWrittenRetiresAfterReopen pins that save copies the evidence into source.written and a reopened profile
// still retires the old elements of a renamed row.
func TestSavedWrittenRetiresAfterReopen(t *testing.T) {
	ps, p := servicesSession(t)
	dir := t.TempDir()
	values := generated(t, p)
	writeBytes(t, filepath.Join(dir, valuesName), values)
	sha := ps.loadWith(values, &p).SHA256
	path := filepath.Join(dir, profileName)
	saved := ps.mustSave(saveRequest{Path: path, Profile: p, SourceSHA256: sha})
	if saved.Profile.Source == nil || len(saved.Profile.Source.Written) == 0 {
		t.Fatalf("saved source = %+v, want written entries", saved.Profile.Source)
	}
	stored, err := profile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stored.Source.Written, saved.Profile.Source.Written) {
		t.Errorf("stored written = %v, want %v", stored.Source.Written, saved.Profile.Source.Written)
	}

	status, raw, opened := ps.open(path)
	if status != http.StatusOK {
		t.Fatalf("open status = %d: %s", status, raw)
	}
	if got := ps.retiredServices(renamed(t, opened.Profile), sha); !slices.Equal(got, []string{dataServiceID}) {
		t.Errorf("reopened rename retires %v, want %s", got, dataServiceID)
	}
	// A save after the edit keeps the evidence of the file, not of the edit.
	again := ps.mustSave(saveRequest{Path: path, Overwrite: true, Profile: renamed(t, opened.Profile), SourceSHA256: sha})
	if !slices.Equal(again.Profile.Source.Written, saved.Profile.Source.Written) {
		t.Errorf("written after the edit = %v, want %v", again.Profile.Source.Written, saved.Profile.Source.Written)
	}
	if _, err := os.Stat(filepath.Join(dir, valuesName)); err != nil {
		t.Fatal(err)
	}
}

// TestRereadKeepsWritten pins that Review's re-read under another root keeps the opened profile's evidence through
// the next save, while a plain load of the same bytes, a new configuration, starts without it.
func TestRereadKeepsWritten(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reread bool
		keep   bool
	}{
		{name: "re-read", reread: true, keep: true},
		{name: "plain load"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ps, p := servicesSession(t)
			dir := t.TempDir()
			values := generated(t, p)
			writeBytes(t, filepath.Join(dir, valuesName), values)
			sha := ps.loadWith(values, &p).SHA256
			path := filepath.Join(dir, profileName)
			saved := ps.mustSave(saveRequest{Path: path, Profile: p, SourceSHA256: sha})
			status, raw, opened := ps.open(path)
			if status != http.StatusOK {
				t.Fatalf("open status = %d: %s", status, raw)
			}

			q := url.Values{queryName: {valuesName}, queryRoot: {""}}
			if tc.reread {
				q.Set(queryReread, "")
			}
			resp, raw := do(t, ps.srv, request{method: http.MethodPost, path: "/api/load?" + q.Encode(), origin: ownOrigin(ps.srv), cookie: ps.cookie, body: values})
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("re-read status = %d: %s", resp.StatusCode, raw)
			}
			again := ps.mustSave(saveRequest{Path: path, Overwrite: true, Profile: opened.Profile, SourceSHA256: sha})
			var want []profile.WrittenElement
			if tc.keep {
				want = saved.Profile.Source.Written
			}
			if !slices.Equal(again.Profile.Source.Written, want) {
				t.Errorf("written after the load = %v, want %v", again.Profile.Source.Written, want)
			}
		})
	}
}

// TestAttachWrittenKeepsStoredOnError pins that a profile its attach render fails on keeps the stored entries the
// file still holds, drops the rest, and says why.
func TestAttachWrittenKeepsStoredOnError(t *testing.T) {
	_, p := servicesSession(t)
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	res, err := load.Load([]byte(generated(t, p)), valuesName, bs, load.Options{})
	if err != nil {
		t.Fatal(err)
	}
	stored, note := attachWritten(bs, &p, res)
	if len(stored) == 0 || note != "" {
		t.Fatalf("attach = %v, %q; want entries and no note", stored, note)
	}
	gone := profile.WrittenElement{List: profile.WrittenServices, Key: "gone", SHA256: stored[0].SHA256}
	broken := p
	broken.Answers = cloneAnswers(p.Answers)
	broken.Answers[servicesAnswer] = "not a table"
	broken.Source = &profile.Source{File: valuesName, Written: append(slices.Clone(stored), gone)}
	got, note := attachWritten(bs, &broken, res)
	if !slices.Equal(got, stored) {
		t.Errorf("written = %v, want the stored entries still in the file %v", got, stored)
	}
	if !strings.Contains(note, valuesName) {
		t.Errorf("note = %q, want one naming %s", note, valuesName)
	}
}
