package server

import (
	"bytes"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/export"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/nextsteps"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
)

// Fixtures of the bundle tests (ADR 0052).
const (
	providerValuesName = "provider.yaml"
	defaultBundleName  = "provider" + profile.FileSuffix
	copyProfileName    = "copy" + profile.FileSuffix
	foreignContent     = "# not this session's\n"
	// bundleFileCount is the number of files in an export bundle: values, profile and NEXT_STEPS.md.
	bundleFileCount = 3
)

var errInjected = errors.New("injected write failure")

// bundleRequest is a POST /api/generate {dir} of p over the load sha, saved at profilePath ("" while unsaved).
func bundleRequest(p profile.Profile, sha, profilePath, dir string, overwrite bool) generateRequest {
	return generateRequest{renderRequest: renderRequest{Profile: p, SourceSHA256: sha, ProfilePath: profilePath},
		Dir: dir, Overwrite: overwrite}
}

// mustBundle writes the bundle of p into dir and fails on any status but 200.
func (ps *profileSession) mustBundle(p profile.Profile, sha, profilePath, dir string) generateResponse {
	ps.t.Helper()
	var got generateResponse
	ps.send(http.MethodPost, "/api/generate", bundleRequest(p, sha, profilePath, dir, false), http.StatusOK, &got)
	return got
}

// providerSession is a session that loaded k3s/provider.yaml from dir and saved its profile beside it.
type providerSession struct {
	*profileSession
	dir, path, values string
	p                 profile.Profile
	sha               string
	// unknown are the paths of the source's unknown keys, which every bundle keeps.
	unknown []string
}

// newProviderSession loads provider.yaml into a fresh directory, saves the profile there and reopens it, so its
// answers are seeded from the file as the UI holds them.
func newProviderSession(t *testing.T) *providerSession {
	t.Helper()
	src := readBytes(t, filepath.Clean(providerFile))
	ps := newProfileSession(t)
	dir := t.TempDir()
	s := &providerSession{profileSession: ps, dir: dir, path: filepath.Join(dir, profileName),
		values: filepath.Join(dir, providerValuesName)}
	writeBytes(t, s.values, string(src))
	report := ps.load(providerValuesName, string(src))
	sha := report.SHA256
	s.unknown = entryPaths(report.Unknown)
	ps.mustSave(saveRequest{Path: s.path, SourceSHA256: sha, Profile: profile.Profile{Target: completeTarget()}})
	opened := ps.mustOpen(s.path)
	if opened.Report == nil {
		t.Fatalf("open restored no source: %v", opened.Notes)
	}
	s.p, s.sha = opened.Profile, opened.Report.SHA256
	// The UI's toProfile sends no source; only prepareProfile fills it from the loaded slot.
	s.p.Source = nil
	return s
}

// snapshot reads every file in dir by name.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		files[e.Name()] = string(readBytes(t, filepath.Join(dir, e.Name())))
	}
	return files
}

// assertUnchanged fails when dir no longer holds exactly before.
func assertUnchanged(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	if after := snapshot(t, dir); !maps.Equal(after, before) {
		t.Errorf("%s changed: before %v, after %v", dir, slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
	}
}

// allActions expects action for every file of a bundle.
func allActions(action string) map[string]string {
	return map[string]string{export.KindValues: action, export.KindProfile: action, export.KindNextSteps: action}
}

// assertFiles checks that the report names the three bundle files in dir, each with its kind's action.
func assertFiles(t *testing.T, got generateResponse, dir string, names bundleNamesBody, actions map[string]string) {
	t.Helper()
	want := map[string]string{export.KindValues: names.Values, export.KindProfile: names.Profile,
		export.KindNextSteps: names.NextSteps}
	if len(got.Files) != bundleFileCount {
		t.Fatalf("files = %+v, want %d", got.Files, bundleFileCount)
	}
	for _, f := range got.Files {
		if f.Path != filepath.Join(dir, want[f.Kind]) || f.Action != actions[f.Kind] {
			t.Errorf("file %+v, want %s in %s %s", f, want[f.Kind], dir, actions[f.Kind])
		}
		if _, err := os.Stat(f.Path); err != nil {
			t.Errorf("reported file not on disk: %v", err)
		}
	}
	if got.ProfilePath != filepath.Join(dir, names.Profile) || !got.ProfileUpdated || got.Profile == nil {
		t.Errorf("profilePath = %q, profileUpdated = %t, want %s updated", got.ProfilePath, got.ProfileUpdated, names.Profile)
	}
}

// recentPaths lists the recent profile paths GET /api/profile/recent returns.
func (ps *profileSession) recentPaths() []string {
	ps.t.Helper()
	var got recentResponse
	ps.send(http.MethodGet, "/api/profile/recent", nil, http.StatusOK, &got)
	paths := make([]string, 0, len(got.Entries))
	for _, e := range got.Entries {
		paths = append(paths, e.Path)
	}
	return paths
}

// TestBundleProfileIsSaveIdentical pins the acceptance criterion: the profile a bundle writes is byte-identical to
// what Save writes for the returned profile and load, fresh or with a loaded source.
func TestBundleProfileIsSaveIdentical(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T) (*profileSession, profile.Profile, string, string)
	}{
		{"fresh", func(t *testing.T) (*profileSession, profile.Profile, string, string) {
			ps := newProfileSession(t)
			p := tracingProfile(t)
			path := filepath.Join(t.TempDir(), profileName)
			ps.mustSave(saveRequest{Path: path, Profile: p})
			return ps, p, "", path
		}},
		{"loaded source", func(t *testing.T) (*profileSession, profile.Profile, string, string) {
			s := newProviderSession(t)
			return s.profileSession, s.p, s.sha, s.path
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps, p, sha, path := tc.setup(t)
			got := ps.mustBundle(p, sha, path, filepath.Dir(path))
			cp := filepath.Join(t.TempDir(), copyProfileName)
			ps.mustSave(saveRequest{Path: cp, SourceSHA256: got.SourceSHA256, Profile: *got.Profile})
			if a, b := readBytes(t, got.ProfilePath), readBytes(t, cp); !bytes.Equal(a, b) {
				t.Errorf("bundle profile differs from Save's:\nbundle\n%s\nsave\n%s", a, b)
			}
		})
	}
}

// TestBundleReopenRestores pins the second acceptance criterion: reopening the bundle's profile restores its values
// file as the loaded slot, unknown keys included, and renders the written bytes.
func TestBundleReopenRestores(t *testing.T) {
	s := newProviderSession(t)
	dir := t.TempDir()
	got := s.mustBundle(s.p, s.sha, s.path, dir)
	written := readBytes(t, got.Path)

	opened := s.mustOpen(got.ProfilePath)
	if len(opened.Notes) != 0 {
		t.Errorf("open notes = %q, want none", opened.Notes)
	}
	if opened.Report == nil || opened.Report.SHA256 != got.SourceSHA256 {
		t.Fatalf("open report = %+v, want the bundle's values at %s", opened.Report, got.SourceSHA256)
	}
	if slot := loadedSlot(s.srv); slot == nil || !bytes.Equal(slot.Loaded(), written) {
		t.Error("the loaded slot is not the bundle's values file")
	}
	if got := entryPaths(opened.Report.Unknown); len(s.unknown) == 0 || !slices.Equal(got, s.unknown) {
		t.Errorf("unknown keys after reopen = %v, want %v", got, s.unknown)
	}
	p := opened.Profile
	p.Source = nil
	if r := s.renderSaved(p, opened.Report.SHA256, got.ProfilePath); r.Values != string(written) {
		t.Errorf("render values differ from the written file:\nrender\n%s\nwritten\n%s", r.Values, written)
	}
}

// entryPaths lists the paths of a load report's entries, sorted.
func entryPaths(entries []load.Entry) []string {
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	slices.Sort(paths)
	return paths
}

// TestBundleReport pins the report: three files in dir, created first and replaced, without a confirm, by a second
// Generate into the same directory, NEXT_STEPS.md included.
func TestBundleReport(t *testing.T) {
	ps := newProfileSession(t)
	p := tracingProfile(t)
	dir := t.TempDir()
	path := filepath.Join(dir, profileName)
	ps.mustSave(saveRequest{Path: path, Profile: p})
	names := bundleNamesBody{Values: valuesName, Profile: profileName, NextSteps: nextsteps.FileName}

	first := ps.mustBundle(p, "", path, dir)
	// The saved profile is the session's own, so even the first bundle replaces it.
	created := allActions(export.ActionCreated)
	created[export.KindProfile] = export.ActionReplaced
	assertFiles(t, first, dir, names, created)
	if first.Note != "" {
		t.Errorf("note = %q, want none in the profile's own directory", first.Note)
	}
	second := ps.mustBundle(*first.Profile, first.SourceSHA256, path, dir)
	assertFiles(t, second, dir, names, allActions(export.ActionReplaced))
}

// TestBundleRefusals pins the 409s of ADR 0052 § 3: nothing is written, and only bundle-exists yields to overwrite.
func TestBundleRefusals(t *testing.T) {
	foreignNext := map[string]string{nextsteps.FileName: foreignContent}
	tests := []struct {
		name  string
		saved bool
		files map[string]string
		// wantPaths are the file names bundle-exists lists; nil for another refusal.
		wantPaths []string
		// wantError is a part of the refusal's error; with it, overwrite is refused the same way.
		wantError  string
		wantReason string
	}{
		{name: "foreign profile", saved: true, files: map[string]string{profileName: foreignContent},
			wantPaths: []string{profileName}},
		{name: "foreign next steps", saved: true, files: foreignNext, wantPaths: []string{nextsteps.FileName}},
		{name: "foreign profile and next steps", saved: true,
			files:     map[string]string{profileName: foreignContent, nextsteps.FileName: foreignContent},
			wantPaths: []string{nextsteps.FileName, profileName}},
		{name: "foreign values", saved: true, files: map[string]string{valuesName: knobValues},
			wantError: errOutputExists.Error(), wantReason: reasonOutputExists},
		{name: "unsaved onto values", files: map[string]string{valuesName: knobValues},
			wantError: errUnsavedExisting.Error()},
		{name: "unsaved next steps of the default profile",
			files:     map[string]string{nextsteps.FileName: nextsteps.Marker(defaultBundleName) + "\n"},
			wantPaths: []string{nextsteps.FileName}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			p := tracingProfile(t)
			var session string
			if tc.saved {
				session = filepath.Join(t.TempDir(), profileName)
				ps.mustSave(saveRequest{Path: session, Profile: p})
			}
			dir := t.TempDir()
			for name, data := range tc.files {
				writeBytes(t, filepath.Join(dir, name), data)
			}
			before := snapshot(t, dir)
			for _, overwrite := range []bool{false, true} {
				if overwrite && tc.wantPaths != nil {
					continue
				}
				var refused bundleExistsBody
				ps.send(http.MethodPost, "/api/generate", bundleRequest(p, "", session, dir, overwrite), http.StatusConflict,
					&refused)
				assertUnchanged(t, dir, before)
				if tc.wantPaths == nil {
					if !strings.Contains(refused.Error, tc.wantError) || refused.Reason != tc.wantReason {
						t.Errorf("overwrite %t: refusal = %+v, want %q reason %q", overwrite, refused, tc.wantError, tc.wantReason)
					}
					continue
				}
				var want []string
				for _, n := range tc.wantPaths {
					want = append(want, filepath.Join(dir, n))
				}
				if refused.Reason != reasonBundleExists || !slices.Equal(slices.Sorted(slices.Values(refused.Paths)), want) {
					t.Errorf("refusal = %+v, want %s for %v", refused, reasonBundleExists, want)
				}
			}
			if tc.wantPaths == nil {
				return
			}
			// bundle-exists comes before the gate, so a blocking profile gets it too and Replace renders only once.
			blocked := domainProfile(renderDomain)
			blocked.Answers[collidingHost] = derivedHost(renderDomain)
			var early bundleExistsBody
			ps.send(http.MethodPost, "/api/generate", bundleRequest(blocked, "", session, dir, false), http.StatusConflict,
				&early)
			if early.Reason != reasonBundleExists {
				t.Errorf("blocking profile: refusal = %+v, want %s before the gate", early, reasonBundleExists)
			}
			ps.send(http.MethodPost, "/api/generate", bundleRequest(blocked, "", session, dir, true),
				http.StatusUnprocessableEntity, nil)
			assertUnchanged(t, dir, before)
			var got generateResponse
			ps.send(http.MethodPost, "/api/generate", bundleRequest(p, "", session, dir, true), http.StatusOK, &got)
			if len(got.Files) != bundleFileCount {
				t.Errorf("overwrite wrote %+v, want %d files", got.Files, bundleFileCount)
			}
		})
	}
}

// TestBundleUnsavedWrites pins that an unsaved session writes into an empty directory and adopts the profile written.
func TestBundleUnsavedWrites(t *testing.T) {
	ps := newProfileSession(t)
	dir := t.TempDir()
	got := ps.mustBundle(tracingProfile(t), "", "", dir)
	assertFiles(t, got, dir, bundleNamesBody{Values: valuesName, Profile: defaultBundleName, NextSteps: nextsteps.FileName},
		allActions(export.ActionCreated))
	if !slices.Contains(ps.recentPaths(), got.ProfilePath) {
		t.Errorf("recent list misses %s", got.ProfilePath)
	}
}

// TestGenerateTargetRule pins that POST /api/generate takes exactly one absolute target and writes nothing otherwise.
func TestGenerateTargetRule(t *testing.T) {
	ps := newProfileSession(t)
	dir := t.TempDir()
	output := filepath.Join(dir, valuesName)
	missing := filepath.Join(dir, "missing")
	file := filepath.Join(t.TempDir(), valuesName)
	writeBytes(t, file, knobValues)
	for _, tc := range []struct {
		name, output, dir string
		wantError         string
	}{
		{name: "neither", wantError: errOneTarget.Error()},
		{name: "both", output: output, dir: dir, wantError: errOneTarget.Error()},
		{name: "a relative dir", dir: "bundle", wantError: errBundleDirNotAbsolute.Error()},
		// The stat error itself, so a typo reads as a missing directory rather than a file.
		{name: "a missing dir", dir: missing, wantError: "stat " + missing + ":"},
		{name: "a file as dir", dir: file, wantError: errNotDir.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := bundleRequest(tracingProfile(t), "", "", tc.dir, false)
			req.Output = tc.output
			body := ps.send(http.MethodPost, "/api/generate", req, http.StatusUnprocessableEntity, nil)
			if !strings.Contains(body, tc.wantError) {
				t.Errorf("refusal = %s, want it to say %q", body, tc.wantError)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Errorf("a refused generate wrote %v (%v)", entries, err)
			}
		})
	}
}

// TestBundleNames pins that POST /api/render's bundleNames are the files POST /api/generate {dir} writes, named from
// the prepared profile, so a loaded source keeps its own file name although the request carries no source.
func TestBundleNames(t *testing.T) {
	noRelease := tracingProfile(t)
	noRelease.Target.ReleaseName = ""
	tests := []struct {
		name  string
		setup func(t *testing.T) (*profileSession, profile.Profile, string, string)
		want  bundleNamesBody
		// generate is false when the profile is not complete enough to pass the gate.
		generate bool
	}{
		{"saved", func(t *testing.T) (*profileSession, profile.Profile, string, string) {
			ps := newProfileSession(t)
			path := filepath.Join(t.TempDir(), profileName)
			ps.mustSave(saveRequest{Path: path, Profile: tracingProfile(t)})
			return ps, tracingProfile(t), "", path
		}, bundleNamesBody{valuesName, profileName, nextsteps.FileName}, true},
		{"unsaved", func(t *testing.T) (*profileSession, profile.Profile, string, string) {
			return newProfileSession(t), tracingProfile(t), "", ""
		}, bundleNamesBody{valuesName, defaultBundleName, nextsteps.FileName}, true},
		{"unsaved without release", func(t *testing.T) (*profileSession, profile.Profile, string, string) {
			return newProfileSession(t), noRelease, "", ""
		}, bundleNamesBody{valuesName, "connector" + profile.FileSuffix, nextsteps.FileName}, false},
		{"loaded source", func(t *testing.T) (*profileSession, profile.Profile, string, string) {
			s := newProviderSession(t)
			return s.profileSession, s.p, s.sha, s.path
		}, bundleNamesBody{providerValuesName, profileName, nextsteps.FileName}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps, p, sha, path := tc.setup(t)
			if got := ps.renderSaved(p, sha, path).BundleNames; got != tc.want {
				t.Errorf("bundleNames = %+v, want %+v", got, tc.want)
			}
			if !tc.generate {
				return
			}
			dir := t.TempDir()
			if path != "" {
				dir = filepath.Dir(path)
			}
			got := ps.mustBundle(p, sha, path, dir)
			names := snapshot(t, dir)
			for _, n := range []string{tc.want.Values, tc.want.Profile, tc.want.NextSteps} {
				if _, ok := names[n]; !ok {
					t.Errorf("%s not written: %v", n, slices.Sorted(maps.Keys(names)))
				}
			}
			if tc.want.Values != valuesName {
				if _, ok := names[valuesName]; ok {
					t.Errorf("a new %s was written beside %s", valuesName, tc.want.Values)
				}
				if i := slices.IndexFunc(got.Files, func(f writtenFile) bool { return f.Kind == export.KindValues }); i < 0 ||
					got.Files[i].Action != export.ActionReplaced {
					t.Errorf("files = %+v, want %s replaced", got.Files, tc.want.Values)
				}
			}
		})
	}
}

// TestRecentDefaultName pins Save's default profile name from the releaseName query parameter.
func TestRecentDefaultName(t *testing.T) {
	ps := newProfileSession(t)
	for _, tc := range []struct{ release, want string }{
		{"", "connector" + profile.FileSuffix},
		{"provider", defaultBundleName},
	} {
		path := "/api/profile/recent"
		if tc.release != "" {
			path += "?" + url.Values{queryReleaseName: {tc.release}}.Encode()
		}
		var got recentResponse
		ps.send(http.MethodGet, path, nil, http.StatusOK, &got)
		if got.DefaultName != tc.want {
			t.Errorf("releaseName %q: defaultName = %q, want %q", tc.release, got.DefaultName, tc.want)
		}
	}
}

// TestBundleSaveAs pins ADR 0052 § 2: a bundle outside the profile's directory leaves the old profile alone, adopts
// the new one, lists it as recent and says so in a note.
func TestBundleSaveAs(t *testing.T) {
	ps := newProfileSession(t)
	p := tracingProfile(t)
	old := filepath.Join(t.TempDir(), profileName)
	ps.mustSave(saveRequest{Path: old, Profile: p})
	before := readBytes(t, old)
	dir := t.TempDir()

	got := ps.mustBundle(p, "", old, dir)
	if !bytes.Equal(readBytes(t, old), before) {
		t.Error("save-as changed the old profile")
	}
	if want := filepath.Join(dir, profileName); got.ProfilePath != want {
		t.Errorf("profilePath = %s, want %s", got.ProfilePath, want)
	}
	if !strings.Contains(got.Note, old) {
		t.Errorf("note = %q, want it to name %s", got.Note, old)
	}
	if paths := ps.recentPaths(); len(paths) == 0 || paths[0] != got.ProfilePath {
		t.Errorf("recent = %v, want %s first", paths, got.ProfilePath)
	}
}

// TestBundleRollback pins ADR 0052 § 4: a failed profile write or slot build leaves dir and the session as they were.
func TestBundleRollback(t *testing.T) {
	failSlot := func(t *testing.T) {
		prev := buildSlot
		buildSlot = func([]model.Bundle, model.Bundle, profile.Source, []byte) (*overrides.Layer, string, error) {
			return nil, "", errInjected
		}
		t.Cleanup(func() { buildSlot = prev })
	}
	const profileWrite = 3
	failProfileWrite := func(t *testing.T) { t.Cleanup(export.FailWriteAt(profileWrite, errInjected)) }
	tests := []struct {
		name   string
		fail   func(t *testing.T)
		ownDir bool
	}{
		{"profile write into own dir", failProfileWrite, true},
		{"profile write into another dir", failProfileWrite, false},
		{"slot build", failSlot, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newProviderSession(t)
			dir := t.TempDir()
			if tc.ownDir {
				dir = s.dir
			}
			before, recent, slot := snapshot(t, dir), s.recentPaths(), loadedSlot(s.srv)
			tc.fail(t)
			s.send(http.MethodPost, "/api/generate", bundleRequest(s.p, s.sha, s.path, dir, false),
				http.StatusInternalServerError, nil)
			assertUnchanged(t, dir, before)
			if loadedSlot(s.srv) != slot {
				t.Error("a failed bundle replaced the loaded slot")
			}
			if got := s.recentPaths(); !slices.Equal(got, recent) {
				t.Errorf("recent = %v, want %v", got, recent)
			}
		})
	}
}

// TestBundleHoldsNoSecret pins that a bundle adds no secret material: a fresh values file holds no guarded value, a
// loaded one only the source's own, and neither the profile nor NEXT_STEPS.md holds any of the source's.
func TestBundleHoldsNoSecret(t *testing.T) {
	ps := newProfileSession(t)
	bundles, err := model.Versions(ps.srv.models)
	if err != nil {
		t.Fatal(err)
	}
	guard := findBundle(bundles, dscChart, latestChart).Guard()
	decode := func(t *testing.T, path string) []string {
		t.Helper()
		v, err := validate.Decode(readBytes(t, path))
		if err != nil {
			t.Fatal(err)
		}
		return guardedStrings(guard, v)
	}
	t.Run("fresh", func(t *testing.T) {
		got := ps.mustBundle(tracingProfile(t), "", "", t.TempDir())
		if secrets := decode(t, got.Path); len(secrets) != 0 {
			t.Errorf("values hold guarded strings %q", secrets)
		}
	})
	t.Run("loaded source", func(t *testing.T) {
		s := newProviderSession(t)
		got := s.mustBundle(s.p, s.sha, s.path, t.TempDir())
		source := decode(t, filepath.Clean(providerFile))
		if len(source) == 0 {
			t.Fatalf("%s holds no guarded value to look for", providerFile)
		}
		for _, v := range decode(t, got.Path) {
			if !slices.Contains(source, v) {
				t.Errorf("values hold guarded string %q the source does not", v)
			}
		}
		for _, f := range got.Files {
			if f.Kind == export.KindValues {
				continue
			}
			data := string(readBytes(t, f.Path))
			for _, v := range source {
				if strings.Contains(data, v) {
					t.Errorf("%s holds the source's guarded value %q", f.Kind, v)
				}
			}
		}
	})
}

// guardedStrings lists the non-empty string leaves of values whose path or env entry the guard refuses.
func guardedStrings(g model.Guard, values any) []string {
	var out []string
	var walk func(p roundtrip.Path, v any, env string)
	walk = func(p roundtrip.Path, v any, env string) {
		switch t := v.(type) {
		case map[string]any:
			name, _ := t["name"].(string)
			for k, c := range t {
				walk(append(slices.Clip(p), roundtrip.Key(k)), c, name)
			}
		case []any:
			for i, c := range t {
				walk(append(slices.Clip(p), roundtrip.Index(i)), c, "")
			}
		case string:
			if t != "" && (g.Refuses(p) || g.RefusesEnv(p, env)) {
				out = append(out, t)
			}
		}
	}
	walk(nil, values, "")
	return out
}
