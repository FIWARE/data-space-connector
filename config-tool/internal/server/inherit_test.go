package server

import (
	"net/http"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	// inheritFixture is a bundle whose questions inherit a host, an infra answer and a release-derived name.
	inheritFixture  = "../render/testdata/inherit.yaml"
	inheritVersion  = "1.0.0"
	scorpioDomainID = "data.scorpio.serverDomain"
	scorpioSecretID = "data.scorpio.secret"
	scorpioNameID   = "data.scorpio.name"
	serverDomainID  = "identity.statuslist.serverDomain"
	inheritDomain   = "example.org"
	statusListHost  = "status-list." + inheritDomain
	handEdited      = "status.example.net"
)

// statusListValues is a values file that sets only the status list server domain.
func statusListValues(domain string) string {
	return "statusListServer:\n  env:\n    serverDomain: " + domain + "\n"
}

// TestLoadFlagsInherited: POST /api/load judges over the file's own answers, with a zero target and no infrastructure.
func TestLoadFlagsInherited(t *testing.T) {
	models := fstest.MapFS{inheritVersion + "/bundle.yaml": {Data: readBytes(t, inheritFixture)}}
	tests := []struct {
		name string
		body string
		id   string
		want bool
	}{
		{name: "generated", body: "scorpio:\n  ingress:\n    host: scorpio.example.org\n  serverDomain: scorpio.example.org\n",
			id: scorpioDomainID, want: true},
		{name: "hand-edited", body: "scorpio:\n  ingress:\n    host: scorpio.example.org\n  serverDomain: broker.example.net\n",
			id: scorpioDomainID},
		{name: "source unresolved", body: "scorpio:\n  serverDomain: scorpio.example.org\n", id: scorpioDomainID},
		{name: "an infra source", body: "scorpio:\n  db:\n    secret: db-credentials\n", id: scorpioSecretID},
		{name: "a target source", body: "scorpio:\n  name: provider-scorpio\n", id: scorpioNameID},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, builtUI)
			srv.models = models
			serve(t, srv)
			status, raw, report := postLoad(t, srv, login(t, srv), valuesName, tc.body)
			if status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, raw)
			}
			for _, a := range report.Answers {
				if a.ID == tc.id {
					if a.Inherited != tc.want {
						t.Errorf("%s inherited = %t, want %t", a.ID, a.Inherited, tc.want)
					}
					return
				}
			}
			t.Errorf("report answers %v lack %s", report.Answers, tc.id)
		})
	}
}

// TestOpenDropsInherited: a profile open judges the file's value against the profile's own source and keeps a given answer.
func TestOpenDropsInherited(t *testing.T) {
	tests := []struct {
		name    string
		loaded  string
		answers map[string]any
		want    any
	}{
		{name: "generated reloads unpinned", loaded: statusListHost, answers: map[string]any{"domain.base": inheritDomain}},
		{name: "hand-edited reloads pinned", loaded: handEdited, answers: map[string]any{"domain.base": inheritDomain},
			want: handEdited},
		{name: "a saved override equal to the derived value survives", loaded: statusListHost,
			answers: map[string]any{"domain.base": inheritDomain, serverDomainID: statusListHost}, want: statusListHost},
		{name: "source unresolved", loaded: statusListHost, want: statusListHost},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			dir := t.TempDir()
			values := statusListValues(tc.loaded)
			writeBytes(t, filepath.Join(dir, valuesName), values)
			report := ps.load(valuesName, values)
			path := filepath.Join(dir, profileName)
			ps.mustSave(saveRequest{Path: path, SourceSHA256: report.SHA256,
				Profile: profile.Profile{Target: completeTarget(), Answers: tc.answers}})

			status, raw, got := ps.open(path)
			if status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, raw)
			}
			if v, ok := got.Profile.Answers[serverDomainID]; v != tc.want || ok != (tc.want != nil) {
				t.Errorf("answers = %v, want %s = %v", got.Profile.Answers, serverDomainID, tc.want)
			}
		})
	}
}
