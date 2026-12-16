package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/recent"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/server"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	agreementChart   = "data-space-connector"
	agreementVersion = "10.16.0"
	agreementValues  = "values.yaml"
	agreementProfile = "provider.dscprofile.yaml"
	dataServiceID    = "data-service"
	tmfAPIID         = "tmf-api"
	tmforumFeature   = "contract.tmforum"
	externalFeature  = "data.external"
	servicesAnswer   = "access.policies.services"
)

// agreementSession talks to a running server with the bearer token, as the UI would with its cookie.
type agreementSession struct {
	t      *testing.T
	base   string
	bearer string
}

// newAgreementSession starts a server for the test's lifetime.
func newAgreementSession(t *testing.T) *agreementSession {
	t.Helper()
	t.Setenv(recent.ConfigHomeEnv, t.TempDir())
	srv, err := server.New(fstest.MapFS{"index.html": {Data: []byte("<html></html>")}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = srv.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	u, err := url.Parse(srv.URL())
	if err != nil {
		t.Fatal(err)
	}
	return &agreementSession{t: t, base: "http://" + srv.Addr().String(), bearer: u.Query().Get("token")}
}

// send posts body with content type ct and decodes a 200 response into out.
func (s *agreementSession) send(method, path, ct string, body io.Reader, out any) {
	s.t.Helper()
	req, err := http.NewRequest(method, s.base+path, body)
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+s.bearer)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		s.t.Fatalf("%s %s = %d: %s", method, path, resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		s.t.Fatal(err)
	}
}

// sendJSON sends body as JSON.
func (s *agreementSession) sendJSON(method, path string, body, out any) {
	s.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		s.t.Fatal(err)
	}
	s.send(method, path, "application/json", bytes.NewReader(data), out)
}

// load attaches values with the session profile p and returns the load's sha256.
func (s *agreementSession) load(values []byte, p profile.Profile) string {
	s.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("values", agreementValues)
	if err == nil {
		_, err = fw.Write(values)
	}
	var data []byte
	if err == nil {
		data, err = json.Marshal(p)
	}
	if err == nil {
		err = mw.WriteField("profile", string(data))
	}
	if err == nil {
		err = mw.Close()
	}
	if err != nil {
		s.t.Fatal(err)
	}
	var report struct {
		SHA256 string `json:"sha256"`
	}
	s.send(http.MethodPost, "/api/load?"+url.Values{"name": {agreementValues}}.Encode(), mw.FormDataContentType(), &body, &report)
	return report.SHA256
}

// agreedPin is what both front ends must agree on about a pin; the server adds labels to its sources.
type agreedPin struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Path  string `json:"path"`
	Value any    `json:"value"`
}

// agreed is a render reduced to what the CLI and the server must agree on, in JSON form.
type agreed struct {
	Tree map[string]any `json:"tree"`
	Pins []agreedPin    `json:"pins"`
}

// viaJSON decodes the JSON of v into out.
func viaJSON(t *testing.T, v, out any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
}

// agreementProfileFor is a custom-role provider whose table renders both seeds.
func agreementProfileFor(t *testing.T, bs []model.Bundle) profile.Profile {
	t.Helper()
	p, err := profile.Unmarshal([]byte(validProfile))
	if err != nil {
		t.Fatal(err)
	}
	p.Answers = map[string]any{
		"domain.base":          "example.org",
		"dataspace.tirAddress": "https://tir.example.org/",
		"dataspace.credentialTypes": []any{
			map[string]any{"type": "UserCredential", "description": "user"},
			map[string]any{"type": "OperatorCredential", "description": "operator"},
		},
	}
	if p, _, _, err = p.ApplyPreset(bs, model.RoleCustom, nil); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"access.policies", "access.verification", "data.scorpio", tmforumFeature, externalFeature} {
		if p, _, err = p.ToggleFeature(bs, id, true, true, nil); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// TestRenderAgreesWithServer pins ADR 0046's "same result everywhere": the CLI's render of a saved profile and
// POST /api/render of the same profile and source file write the same tree, pins and retired elements.
func TestRenderAgreesWithServer(t *testing.T) {
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == agreementChart && b.Version == agreementVersion })
	b := bs[i]
	base := agreementProfileFor(t, bs)
	cat, err := base.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	generated, err := render.Render(b, base, render.Options{Catalogue: cat})
	if err != nil {
		t.Fatal(err)
	}
	values, err := yaml.Marshal(generated.Nested())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, agreementValues), values, roundtrip.ValuesFileMode); err != nil {
		t.Fatal(err)
	}
	s := newAgreementSession(t)
	sha := s.load(values, base)

	tmforumOff, _, err := base.ToggleFeature(bs, tmforumFeature, false, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := b.Services()
	row := c.Seeds[slices.IndexFunc(c.Seeds, func(r model.ServiceRow) bool { return r.ID == dataServiceID })]
	row.ID, row.Feature = "broker", externalFeature
	renamed := base
	renamed.Answers = map[string]any{servicesAnswer: []any{map[string]any{"id": dataServiceID, "removed": true}, row.Answer()}}
	for k, v := range base.Answers {
		renamed.Answers[k] = v
	}

	path := filepath.Join(dir, agreementProfile)
	for _, tc := range []struct {
		name    string
		profile profile.Profile
		retired []string
	}{
		{"unchanged", base, nil},
		{"tmforum off", tmforumOff, []string{tmfAPIID}},
		{"renamed", renamed, []string{dataServiceID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var saved struct{}
			s.sendJSON(http.MethodPut, "/api/profile",
				map[string]any{"path": path, "overwrite": true, "profile": tc.profile, "sourceSha256": sha}, &saved)
			var fromServer agreed
			s.sendJSON(http.MethodPost, "/api/render", map[string]any{"profile": tc.profile, "sourceSha256": sha}, &fromServer)

			var stderr bytes.Buffer
			out, err := renderOutput(&stderr, path, bundles.FS)
			if err != nil {
				t.Fatalf("%v; stderr %q", err, stderr.String())
			}
			pins, err := render.Pins(out.bundle, out.profile, out.tree, out.catalogue)
			if err != nil {
				t.Fatal(err)
			}
			var fromCLI agreed
			viaJSON(t, map[string]any{"tree": out.tree, "pins": pins}, &fromCLI)

			if !reflect.DeepEqual(fromCLI, fromServer) {
				t.Errorf("CLI and server disagree:\ncli    %v\nserver %v", fromCLI, fromServer)
			}
			var retired []render.Retired
			viaJSON(t, fromCLI.Tree["retired"], &retired)
			var services []string
			for _, r := range retired {
				services = append(services, r.Service)
			}
			slices.Sort(services)
			if services = slices.Compact(services); !slices.Equal(services, tc.retired) {
				t.Errorf("retired services = %v, want %v", services, tc.retired)
			}
		})
	}
}
