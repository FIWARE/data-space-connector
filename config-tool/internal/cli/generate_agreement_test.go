package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/nextsteps"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// providerFile is the hand-written source of the loaded-source cases: it carries no generated records.
const providerFile = "../../../k3s/provider.yaml"

// openedProfile is the part of the open-profile response the agreement tests read.
type openedProfile struct {
	Profile     profile.Profile `json:"profile"`
	HeldAnswers []string        `json:"heldAnswers"`
	Report      *struct {
		SHA256 string `json:"sha256"`
	} `json:"report"`
}

// open opens the profile at path through the server and returns it with the sha256 of the load it restored.
func (s *agreementSession) open(path string) (profile.Profile, string) {
	s.t.Helper()
	var got openedProfile
	s.sendJSON(http.MethodPost, "/api/profile/open", map[string]any{"path": path}, &got)
	if got.Report == nil {
		return got.Profile, ""
	}
	return got.Profile, got.Report.SHA256
}

// agreeGenerate asserts that POST /api/render's values, POST /api/generate and dsc-config generate -p path, each
// writing outside the profile's source, produce the same bytes and leave the profile file alone; returns them.
func agreeGenerate(t *testing.T, s *agreementSession, path string, p profile.Profile, sha string) string {
	t.Helper()
	before := readFile(t, path)
	req := map[string]any{"profile": p, "sourceSha256": sha, "profilePath": path}

	var rendered struct {
		Values string `json:"values"`
	}
	s.sendJSON(http.MethodPost, "/api/render", req, &rendered)

	serverOut := filepath.Join(t.TempDir(), agreementValues)
	req["output"] = serverOut
	var generated struct {
		ProfileUpdated bool   `json:"profileUpdated"`
		Note           string `json:"note"`
	}
	s.sendJSON(http.MethodPost, "/api/generate", req, &generated)
	if generated.ProfileUpdated {
		t.Errorf("server generate to %s repointed the profile", serverOut)
	}

	cliOut := filepath.Join(t.TempDir(), agreementValues)
	if _, stderr, err := executeSplit(t, "generate", "-p", path, "-o", cliOut); err != nil {
		t.Fatalf("generate: %v; stderr %q", err, stderr)
	}

	fromServer, fromCLI := readFile(t, serverOut), readFile(t, cliOut)
	if fromServer != fromCLI {
		t.Errorf("CLI and server generate differ:\ncli\n%s\nserver\n%s", fromCLI, fromServer)
	}
	if rendered.Values != fromServer {
		t.Errorf("POST /api/render values differ from the written file:\nrender\n%s\nwritten\n%s", rendered.Values, fromServer)
	}
	if after := readFile(t, path); after != before {
		t.Errorf("generate to another path changed the profile:\nbefore\n%s\nafter\n%s", before, after)
	}
	return fromServer
}

// TestGenerateAgreesWithServer pins ADR 0051's agreement: GUI and CLI write byte-identical values for a fresh
// profile and for one whose source is a hand-written file both front ends seed answers from.
func TestGenerateAgreesWithServer(t *testing.T) {
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := os.ReadFile(providerFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		profile profile.Profile
		source  []byte
	}{
		{"fresh", agreementProfileFor(t, bs), nil},
		{"hand-written source", keptProfile(t), provider},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newAgreementSession(t)
			p := tc.profile
			dir := t.TempDir()
			path := filepath.Join(dir, agreementProfile)
			var sha string
			if tc.source != nil {
				if err := os.WriteFile(filepath.Join(dir, agreementValues), tc.source, roundtrip.ValuesFileMode); err != nil {
					t.Fatal(err)
				}
				sha = s.load(tc.source, p)
			}
			var saved openedProfile
			s.sendJSON(http.MethodPut, "/api/profile", map[string]any{"path": path, "profile": p, "sourceSha256": sha}, &saved)
			opened, openedSha := s.open(path)
			if (tc.source != nil) != (opened.Source != nil) {
				t.Fatalf("opened source = %+v, want one iff the profile has a source", opened.Source)
			}
			if tc.source != nil && len(opened.Answers) <= len(p.Answers) {
				t.Errorf("open seeded no answers from %s: %v", providerFile, opened.Answers)
			}
			agreeGenerate(t, s, path, opened, openedSha)
		})
	}
}

// TestGenerateAgreesAfterReopen pins ADR 0051 § 8 across front ends: after an answer of a generated run is cleared
// in the profile file, the reopened profile renders and generates the same bytes as the CLI, without the cleared key.
func TestGenerateAgreesAfterReopen(t *testing.T) {
	p := keptProfile(t)
	dir := t.TempDir()
	path := filepath.Join(dir, agreementProfile)
	if err := profile.WriteFile(path, p, false); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := executeSplit(t, "generate", "-p", path, "-o", filepath.Join(dir, agreementValues)); err != nil {
		t.Fatalf("generate: %v; stderr %q", err, stderr)
	}
	generated, err := profile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if generated.Source == nil || len(generated.Source.Generated) == 0 {
		t.Fatalf("generate recorded no runs: %+v", generated.Source)
	}
	delete(generated.Answers, keptXID)
	if err := profile.WriteFile(path, generated, true); err != nil {
		t.Fatal(err)
	}

	s := newAgreementSession(t)
	opened, sha := s.open(path)
	if _, ok := opened.Answers[keptXID]; ok {
		t.Errorf("reopen seeded the cleared %s back", keptXID)
	}
	values := agreeGenerate(t, s, path, opened, sha)
	if strings.Contains(values, keptXLine) {
		t.Errorf("cleared %s re-emitted:\n%s", keptXPath, values)
	}
	if !strings.Contains(values, keptYLine) {
		t.Errorf("%s missing:\n%s", keptYPath, values)
	}
}

// bundleFiles are the names of the bundle written for agreementProfile with values file valuesFile.
func bundleFiles(valuesFile string) []string {
	return []string{valuesFile, agreementProfile, nextsteps.FileName}
}

// TestBundleAgreesWithServer pins ADR 0052's agreement: POST /api/generate {dir} without a scan and dsc-config
// generate -p --output-dir write byte-identical bundles, and the bundle's profile is what Save writes for it.
func TestBundleAgreesWithServer(t *testing.T) {
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := os.ReadFile(providerFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		profile profile.Profile
		source  []byte
		// raw, when set, is written as the profile file instead of saving profile through PUT /api/profile.
		raw string
	}{
		{name: "fresh", profile: agreementProfileFor(t, bs)},
		{name: "hand-written source", profile: keptProfile(t), source: provider},
		{name: "hand-edited profile", raw: handEditedProfile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newAgreementSession(t)
			dir := t.TempDir()
			path := filepath.Join(dir, agreementProfile)
			var ignored map[string]any
			if tc.raw != "" {
				if err := os.WriteFile(path, []byte(tc.raw), profile.FileMode); err != nil {
					t.Fatal(err)
				}
			} else {
				p := tc.profile
				var sha string
				if tc.source != nil {
					if err := os.WriteFile(filepath.Join(dir, agreementValues), tc.source, roundtrip.ValuesFileMode); err != nil {
						t.Fatal(err)
					}
					sha = s.load(tc.source, p)
				}
				s.sendJSON(http.MethodPut, "/api/profile", map[string]any{"path": path, "profile": p, "sourceSha256": sha}, &ignored)
			}
			opened, sha := s.open(path)
			opened.Source = nil

			serverDir, cliDir := t.TempDir(), t.TempDir()
			s.sendJSON(http.MethodPost, "/api/generate",
				map[string]any{"profile": opened, "sourceSha256": sha, "profilePath": path, "dir": serverDir}, &ignored)
			if _, stderr, err := executeSplit(t, "generate", "-p", path, "--"+flagOutputDir, cliDir); err != nil {
				t.Fatalf("generate: %v; stderr %q", err, stderr)
			}
			for _, name := range bundleFiles(agreementValues) {
				fromServer, fromCLI := readFile(t, filepath.Join(serverDir, name)), readFile(t, filepath.Join(cliDir, name))
				if fromServer != fromCLI {
					t.Errorf("CLI and server %s differ:\ncli\n%s\nserver\n%s", name, fromCLI, fromServer)
				}
			}

			cliProfile := filepath.Join(cliDir, agreementProfile)
			reopened, reSHA := s.open(cliProfile)
			resaved := filepath.Join(t.TempDir(), agreementProfile)
			s.sendJSON(http.MethodPut, "/api/profile",
				map[string]any{"path": resaved, "profile": reopened, "sourceSha256": reSHA}, &ignored)
			if want, got := readFile(t, cliProfile), readFile(t, resaved); got != want {
				t.Errorf("Save writes the CLI bundle's profile differently:\ncli\n%s\nsave\n%s", want, got)
			}
		})
	}
}
