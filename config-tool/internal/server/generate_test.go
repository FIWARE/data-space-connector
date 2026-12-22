package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/atomicfile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/export"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Fixtures of the POST /api/generate tests: the tracing sampler (X) and sampling ratio (Y), sibling leaves an earlier
// generate may have laid as one run (ADR 0051 § 2).
const (
	samplerID       = "obs.tracing.sampler"
	samplerArgID    = "obs.tracing.samplerArg"
	samplerPath     = "tracing.sampler"
	samplerArgPath  = "tracing.samplerArg"
	samplerLine     = "  sampler: always_on\n"
	editedLine      = "  sampler: always_off\n"
	samplerArgLine  = "  samplerArg: \"0.5\"\n"
	editedArgLine   = "  samplerArg: \"0.7\"\n"
	samplerArgRun   = "  " + roundtrip.MarkerLabelPrefix + "Sampling ratio\n  " + roundtrip.MarkerPrefix + samplerArgID + "\n"
	samplerMarker   = roundtrip.MarkerPrefix + samplerID + "\n"
	sharedRunMarker = roundtrip.MarkerPrefix + samplerID + "," + samplerArgID + "\n"
	otherDirName    = "elsewhere"
	// knobValues is a hand-written values file with a key no answer owns.
	knobValues = "scorpio:\n  myKnob: kept\n"
)

// tracingProfile is a custom profile with tracing on and both sampler answers given.
func tracingProfile(t *testing.T) profile.Profile {
	t.Helper()
	p := customProfile(t, tracingFeature)
	p.Answers[samplerID] = "always_on"
	p.Answers[samplerArgID] = "0.5"
	return p
}

// generate posts a generate of p over the load sha to output and decodes a response of want status into out.
func (ps *profileSession) generate(p profile.Profile, sha, profilePath, output string, want int, out any) string {
	ps.t.Helper()
	return ps.send(http.MethodPost, "/api/generate", generateRequest{
		renderRequest: renderRequest{Profile: p, SourceSHA256: sha, ProfilePath: profilePath}, Output: output}, want, out)
}

// renderSaved renders p, saved at profilePath, over the load sha and fails on any status but 200.
func (ps *profileSession) renderSaved(p profile.Profile, sha, profilePath string) renderBody {
	ps.t.Helper()
	var got renderBody
	ps.send(http.MethodPost, "/api/render", renderRequest{Profile: p, SourceSHA256: sha, ProfilePath: profilePath},
		http.StatusOK, &got)
	return got
}

// mustGenerate generates p and fails on any status but 200.
func (ps *profileSession) mustGenerate(p profile.Profile, sha, profilePath, output string) generateResponse {
	ps.t.Helper()
	var got generateResponse
	ps.generate(p, sha, profilePath, output, http.StatusOK, &got)
	return got
}

// mustOpen opens the profile at path and fails on any status but 200.
func (ps *profileSession) mustOpen(path string) profileResponse {
	ps.t.Helper()
	status, raw, got := ps.open(path)
	if status != http.StatusOK {
		ps.t.Fatalf("open status = %d: %s", status, raw)
	}
	return got
}

// generatedSession is a profile saved at path whose generate wrote values next to it and repointed it there.
type generatedSession struct {
	*profileSession
	dir, path, values string
}

// newGeneratedSession saves p in a fresh directory and generates values.yaml next to it.
func newGeneratedSession(t *testing.T, p profile.Profile) (*generatedSession, generateResponse) {
	t.Helper()
	dir := t.TempDir()
	gs := &generatedSession{profileSession: newProfileSession(t), dir: dir, path: filepath.Join(dir, profileName),
		values: filepath.Join(dir, valuesName)}
	gs.mustSave(saveRequest{Path: gs.path, Profile: p})
	got := gs.mustGenerate(p, "", gs.path, gs.values)
	if !got.ProfileUpdated || got.Profile == nil || got.Profile.Source == nil || got.Profile.Source.File != valuesName {
		t.Fatalf("first generate did not repoint the profile: %+v", got)
	}
	return gs, got
}

// edit replaces old by new in the values file on disk.
func (gs *generatedSession) edit(old, new string) {
	gs.t.Helper()
	data := string(readBytes(gs.t, gs.values))
	if !strings.Contains(data, old) {
		gs.t.Fatalf("%s has no %q:\n%s", valuesName, old, data)
	}
	writeBytes(gs.t, gs.values, strings.Replace(data, old, new, 1))
}

// clearAndSave saves p without the answers ids over the load sha and returns the saved profile.
func (gs *generatedSession) clearAndSave(p profile.Profile, sha string, ids ...string) profile.Profile {
	gs.t.Helper()
	p.Answers = maps.Clone(p.Answers)
	for _, id := range ids {
		delete(p.Answers, id)
	}
	return gs.mustSave(saveRequest{Path: gs.path, Overwrite: true, Profile: p, SourceSHA256: sha}).Profile
}

// generate generates p over the load sha onto the values file, which must repoint the profile.
func (gs *generatedSession) generate(p profile.Profile, sha string) generateResponse {
	gs.t.Helper()
	got := gs.mustGenerate(p, sha, gs.path, gs.values)
	if !got.ProfileUpdated || got.Profile == nil {
		gs.t.Fatalf("generate onto the source did not repoint the profile: %+v", got)
	}
	return got
}

// sharedRun joins the sampler and sampling ratio runs of the generated file into one recorded run of both ids, as an
// earlier generate could have laid it, and reopens the profile. It returns the opened profile, its load and the record.
func (gs *generatedSession) sharedRun() (profile.Profile, string, profile.GeneratedRun) {
	gs.t.Helper()
	gs.edit(samplerArgRun, "")
	gs.edit(samplerMarker, sharedRunMarker)
	data := readBytes(gs.t, gs.values)
	d, err := roundtrip.Parse(data)
	if err != nil {
		gs.t.Fatal(err)
	}
	marks := d.OwnedMarkers()
	i := slices.IndexFunc(marks, func(m roundtrip.OwnedMarker) bool { return m.Path.String() == samplerPath })
	if i < 0 || len(marks[i].Scope) != 2 {
		gs.t.Fatalf("no shared run at %s:\n%s", samplerPath, data)
	}
	rec := profile.GeneratedRun{Path: samplerPath, SHA256: render.RunHash(d, marks[i])}
	p, err := profile.ReadFile(gs.path)
	if err != nil {
		gs.t.Fatal(err)
	}
	src := *p.Source
	src.SHA256 = digest(data)
	src.Generated = slices.DeleteFunc(slices.Clone(src.Generated), func(r profile.GeneratedRun) bool {
		return r.Path == samplerPath || r.Path == samplerArgPath
	})
	src.Generated = append(src.Generated, rec)
	slices.SortFunc(src.Generated, func(a, b profile.GeneratedRun) int { return strings.Compare(a.Path, b.Path) })
	p.Source = &src
	if err := profile.WriteFile(gs.path, p, true); err != nil {
		gs.t.Fatal(err)
	}
	opened := gs.mustOpen(gs.path)
	return opened.Profile, opened.Report.SHA256, rec
}

// assertKept checks that got kept the leaf line under the run's old record, reported it retire-kept and did not retire it.
func (gs *generatedSession) assertKept(got generateResponse, line string, rec profile.GeneratedRun) {
	gs.t.Helper()
	data := string(readBytes(gs.t, gs.values))
	if !strings.Contains(data, line) {
		gs.t.Errorf("kept leaf %q lost:\n%s", line, data)
	}
	if slices.Contains(got.Retired, samplerPath) {
		gs.t.Errorf("retired %v holds the kept %s", got.Retired, samplerPath)
	}
	if !hasFinding(got.Findings, overrides.RuleRetireKept, samplerPath) {
		gs.t.Errorf("findings %v, want retire-kept on %s", findingRules(got.Findings), samplerPath)
	}
	if r := runRecord(*got.Profile.Source, samplerPath); r != rec {
		gs.t.Errorf("record of the kept run = %+v, want the old %+v", r, rec)
	}
}

// assertReopen reopens the profile and checks that X stays unanswered and whether open holds it.
func (gs *generatedSession) assertReopen(held bool) (profile.Profile, string) {
	gs.t.Helper()
	opened := gs.mustOpen(gs.path)
	if _, ok := opened.Profile.Answers[samplerID]; ok {
		gs.t.Errorf("reopen seeded %s", samplerID)
	}
	if got := slices.Contains(opened.HeldAnswers, samplerID); got != held {
		gs.t.Errorf("heldAnswers = %v, want %s held = %t", opened.HeldAnswers, samplerID, held)
	}
	return opened.Profile, opened.Report.SHA256
}

// hasFinding reports whether fs holds a finding of rule on path.
func hasFinding(fs []check.Finding, rule, path string) bool {
	return slices.ContainsFunc(fs, func(f check.Finding) bool { return f.Rule == rule && f.Path == path })
}

// runRecord is the record of the run marked at path, zero without one.
func runRecord(s profile.Source, path string) profile.GeneratedRun {
	i := slices.IndexFunc(s.Generated, func(r profile.GeneratedRun) bool { return r.Path == path })
	if i < 0 {
		return profile.GeneratedRun{}
	}
	return s.Generated[i]
}

// TestGenerateWritesRenderedValues pins that POST /api/generate writes the bytes POST /api/render shows, with a diff
// of every line inserted for a new file and the marker runs as owned ranges.
func TestGenerateWritesRenderedValues(t *testing.T) {
	ps := newProfileSession(t)
	dir := t.TempDir()
	path, values := filepath.Join(dir, profileName), filepath.Join(dir, valuesName)
	p := tracingProfile(t)
	ps.mustSave(saveRequest{Path: path, Profile: p})
	shown := ps.mustRender(p, "")
	named := ps.renderSaved(p, "", path)
	got := ps.mustGenerate(p, "", path, values)

	if written := string(readBytes(t, values)); written != named.Values {
		t.Errorf("written file differs from the render's values:\n%s\nrender:\n%s", written, named.Values)
	}
	if shown.Values == named.Values {
		t.Error("an unsaved render names the same profile in its header as a saved one")
	}
	if n := strings.Count(named.Values, "\n"); len(named.ValuesDiff) != n {
		t.Errorf("diff of a new file has %d lines, want %d", len(named.ValuesDiff), n)
	}
	if len(named.Owned) == 0 {
		t.Error("no owned ranges")
	}
	if !got.ProfileUpdated || got.SourceSHA256 != digest(readBytes(t, values)) {
		t.Errorf("response = %+v, want the profile repointed at the written file", got)
	}
	saved, err := profile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Source == nil || saved.Source.File != valuesName || len(saved.Source.Generated) == 0 {
		t.Errorf("profile source = %+v, want %s with its run records", saved.Source, valuesName)
	}
	// The repointed slot is the written file: a render over it shows no change against it.
	again := ps.renderSaved(*got.Profile, got.SourceSHA256, path)
	if again.Values != named.Values {
		t.Errorf("render over the written file differs:\n%s", again.Values)
	}
	for _, l := range again.ValuesDiff {
		if l.Op != export.DiffEqual {
			t.Fatalf("render over the written file has a change: %+v", l)
		}
	}
}

// TestGenerateRefusals pins what POST /api/generate refuses, leaving the disk as it was.
func TestGenerateRefusals(t *testing.T) {
	ps := newProfileSession(t)
	dir := t.TempDir()
	path := filepath.Join(dir, profileName)
	other := filepath.Join(dir, "other.yaml")
	writeBytes(t, other, knobValues)
	report := ps.load(valuesName, knobValues)
	writeBytes(t, filepath.Join(dir, valuesName), knobValues)
	p := tracingProfile(t)
	saved := ps.mustSave(saveRequest{Path: path, Profile: p, SourceSHA256: report.SHA256}).Profile
	blocked := domainProfile(renderDomain)
	blocked.Answers[collidingHost] = derivedHost(renderDomain)

	tests := []struct {
		name, output string
		p            profile.Profile
		want         int
		before       func()
		// unsaved sends no profile path, as the GUI does before the first save.
		unsaved bool
		// wantError is a part of the refusal's message, when the case pins it.
		wantError string
		// wantReason is the refusal's code; only the other-existing-file 409 carries one, as the UI offers Open for it.
		wantReason string
	}{
		{name: "a relative output", output: valuesName, p: saved, want: http.StatusUnprocessableEntity},
		{name: "an unsaved profile onto its loaded file", output: filepath.Join(dir, valuesName), p: p,
			want: http.StatusConflict, unsaved: true, wantError: errUnsavedExisting.Error()},
		{name: "a profile as output", output: filepath.Join(dir, "x"+profile.FileSuffix), p: saved,
			want: http.StatusUnprocessableEntity},
		{name: "an existing file that is not the source", output: other, p: saved, want: http.StatusConflict,
			wantReason: reasonOutputExists},
		{name: "a blocking finding", output: filepath.Join(dir, "new.yaml"), p: blocked, want: http.StatusUnprocessableEntity},
		{name: "a source changed on disk", output: filepath.Join(dir, valuesName), p: saved, want: http.StatusConflict,
			before: func() { writeBytes(t, filepath.Join(dir, valuesName), knobValues+"# edited\n") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.before != nil {
				tc.before()
			}
			before := readBytes(t, path)
			profilePath := path
			if tc.unsaved {
				profilePath = ""
			}
			body := ps.generate(tc.p, report.SHA256, profilePath, tc.output, tc.want, nil)
			if !strings.Contains(body, tc.wantError) {
				t.Errorf("refusal = %s, want it to say %q", body, tc.wantError)
			}
			var refusal errorBody
			if err := json.Unmarshal([]byte(body), &refusal); err != nil {
				t.Fatalf("refusal %s: %v", body, err)
			}
			if refusal.Reason != tc.wantReason {
				t.Errorf("reason = %q, want %q", refusal.Reason, tc.wantReason)
			}
			if _, err := os.Stat(filepath.Join(dir, "new.yaml")); err == nil {
				t.Error("a refused generate wrote new.yaml")
			}
			if string(readBytes(t, path)) != string(before) {
				t.Error("a refused generate changed the profile")
			}
		})
	}
}

// TestGenerateForeignSource pins ADR 0051 § 1: a loaded file of another chart is not the layer the render composed
// over, so a generate onto it is refused and leaves it byte-unchanged.
func TestGenerateForeignSource(t *testing.T) {
	ps := newProfileSession(t)
	dir := t.TempDir()
	anchor := string(readBytes(t, trustAnchorFile))
	report := ps.load(valuesName, anchor)
	output := filepath.Join(dir, valuesName)
	writeBytes(t, output, anchor)

	body := ps.generate(tracingProfile(t), report.SHA256, filepath.Join(dir, profileName), output, http.StatusConflict, nil)
	if !strings.Contains(body, errSourceForeign.Error()) {
		t.Errorf("refusal = %s, want it to say %q", body, errSourceForeign.Error())
	}
	if string(readBytes(t, output)) != anchor {
		t.Error("a refused generate changed the loaded file of another chart")
	}
	if _, err := os.Stat(filepath.Join(dir, profileName)); err == nil {
		t.Error("a refused generate wrote the profile")
	}
}

// TestGenerateSourceChangedDuringGate pins that an editor's save while the gate runs is refused, not replaced: the
// source is hashed again right before the write. The swap runs where the gate asks for the L3 chart directory.
func TestGenerateSourceChangedDuringGate(t *testing.T) {
	const editorSave = "# saved in an editor\n"
	dir := t.TempDir()
	path, values := filepath.Join(dir, profileName), filepath.Join(dir, valuesName)
	var armed atomic.Bool
	srv := newServer(t, builtUI)
	srv.chartDir = func(string) string {
		if armed.CompareAndSwap(true, false) {
			if data, err := os.ReadFile(values); err == nil {
				_ = os.WriteFile(values, append(data, editorSave...), roundtrip.ValuesFileMode)
			}
		}
		return ""
	}
	serve(t, srv)
	ps := &profileSession{t: t, srv: srv, cookie: login(t, srv)}
	p := tracingProfile(t)
	ps.mustSave(saveRequest{Path: path, Profile: p})
	first := ps.mustGenerate(p, "", path, values)
	savedProfile := string(readBytes(t, path))

	armed.Store(true)
	body := ps.generate(*first.Profile, first.SourceSHA256, path, values, http.StatusConflict, nil)
	if !strings.Contains(body, errSourceChanged.Error()) {
		t.Errorf("refusal = %s, want it to say %q", body, errSourceChanged.Error())
	}
	if !strings.HasSuffix(string(readBytes(t, values)), editorSave) {
		t.Error("the generate replaced the editor's save")
	}
	if string(readBytes(t, path)) != savedProfile {
		t.Error("a refused generate changed the profile")
	}
}

// TestGenerateOtherOutput pins ADR 0051 § 6 through the server: a write to a file that is not the profile's source
// leaves the profile file and the loaded slot alone, and a profile without a source is repointed only in its directory.
func TestGenerateOtherOutput(t *testing.T) {
	t.Run("a loaded source stays", func(t *testing.T) {
		ps := newProfileSession(t)
		dir := t.TempDir()
		path := filepath.Join(dir, profileName)
		report := ps.load(valuesName, knobValues)
		writeBytes(t, filepath.Join(dir, valuesName), knobValues)
		saved := ps.mustSave(saveRequest{Path: path, Profile: tracingProfile(t), SourceSHA256: report.SHA256}).Profile
		before := readBytes(t, path)
		output := filepath.Join(t.TempDir(), "out.yaml")

		got := ps.mustGenerate(saved, report.SHA256, path, output)
		if got.ProfileUpdated || got.Profile != nil || got.SourceSHA256 != "" || !strings.Contains(got.Note, valuesName) {
			t.Errorf("response = %+v, want no repoint and a note naming %s", got, valuesName)
		}
		if !strings.Contains(string(readBytes(t, output)), "myKnob: kept") {
			t.Errorf("output does not compose over the loaded file:\n%s", readBytes(t, output))
		}
		if string(readBytes(t, path)) != string(before) {
			t.Error("profile file changed")
		}
		ps.mustRender(saved, report.SHA256) // the loaded slot keeps its sha256
	})
	t.Run("a profile without a source", func(t *testing.T) {
		ps := newProfileSession(t)
		dir := t.TempDir()
		path := filepath.Join(dir, profileName)
		p := tracingProfile(t)
		ps.mustSave(saveRequest{Path: path, Profile: p})
		before := readBytes(t, path)

		elsewhere := filepath.Join(dir, otherDirName)
		if err := os.Mkdir(elsewhere, 0o700); err != nil {
			t.Fatal(err)
		}
		got := ps.mustGenerate(p, "", path, filepath.Join(elsewhere, valuesName))
		if got.ProfileUpdated || got.Note == "" || string(readBytes(t, path)) != string(before) {
			t.Errorf("another directory repointed the profile: %+v", got)
		}
		got = ps.mustGenerate(p, "", path, filepath.Join(dir, valuesName))
		if !got.ProfileUpdated || got.Profile.Source == nil || got.Profile.Source.File != valuesName {
			t.Errorf("its own directory did not repoint the profile: %+v", got)
		}
	})
}

// TestGenerateUnsavedNote pins that a generate of an unsaved profile writes a new file and says nothing records it.
func TestGenerateUnsavedNote(t *testing.T) {
	ps := newProfileSession(t)
	output := filepath.Join(t.TempDir(), valuesName)
	got := ps.mustGenerate(tracingProfile(t), "", "", output)
	if got.ProfileUpdated || got.Note != fmt.Sprintf(noteUnsavedOutput, valuesName) {
		t.Errorf("response = %+v, want no repoint and the unsaved note", got)
	}
	if !strings.Contains(string(readBytes(t, output)), samplerLine) {
		t.Errorf("output lacks the sampler:\n%s", readBytes(t, output))
	}
}

// TestGenerateProfileWriteFails pins that a repoint whose profile write fails still reports the written values file,
// with profileUpdated false and a note, and leaves the loaded slot alone.
func TestGenerateProfileWriteFails(t *testing.T) {
	ps := newProfileSession(t)
	dir := t.TempDir()
	// A directory at the profile path makes the profile write fail after the values file is written.
	path := filepath.Join(dir, profileName)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, valuesName)
	got := ps.mustGenerate(tracingProfile(t), "", path, output)
	if got.Path != output || got.ProfileUpdated || got.Profile != nil || got.SourceSHA256 != "" {
		t.Errorf("response = %+v, want the written path and no repoint", got)
	}
	if !strings.Contains(got.Note, profileName) || !strings.Contains(got.Note, valuesName) ||
		!strings.Contains(got.Note, atomicfile.ErrNotRegular.Error()) {
		t.Errorf("note = %q, want it to name %s and %s", got.Note, profileName, valuesName)
	}
	if !strings.Contains(string(readBytes(t, output)), samplerLine) {
		t.Errorf("values file not written:\n%s", readBytes(t, output))
	}
}

// TestGenerateClearAndReopen pins ADR 0051 § 8: an answer cleared and saved is not seeded back by a reopen, so the next
// generate retires its key.
func TestGenerateClearAndReopen(t *testing.T) {
	gs, first := newGeneratedSession(t, tracingProfile(t))
	gs.clearAndSave(*first.Profile, first.SourceSHA256, samplerID)
	p, sha := gs.assertReopen(false)

	got := gs.generate(p, sha)
	if strings.Contains(string(readBytes(t, gs.values)), "sampler:") {
		t.Errorf("cleared key kept:\n%s", readBytes(t, gs.values))
	}
	if !slices.Contains(got.Retired, samplerPath) {
		t.Errorf("retired = %v, want %s", got.Retired, samplerPath)
	}
}

// TestGenerateSaveAfterEdit pins that a save after an on-disk edit re-stamps source.sha256 and keeps the run records,
// so clearing the edited leaf's answer keeps the leaf as retire-kept.
func TestGenerateSaveAfterEdit(t *testing.T) {
	gs, first := newGeneratedSession(t, tracingProfile(t))
	gs.edit(samplerLine, editedLine)
	opened := gs.mustOpen(gs.path)
	p := opened.Profile
	p.Answers = maps.Clone(p.Answers)
	p.Answers["org.displayName"] = "Unrelated"
	saved := gs.mustSave(saveRequest{Path: gs.path, Overwrite: true, Profile: p, SourceSHA256: opened.Report.SHA256}).Profile
	if saved.Source.SHA256 != digest(readBytes(t, gs.values)) {
		t.Errorf("source.sha256 = %s, want the edited file's", saved.Source.SHA256)
	}
	if !slices.Equal(saved.Source.Generated, first.Profile.Source.Generated) {
		t.Errorf("source.generated = %v, want the generate's %v", saved.Source.Generated, first.Profile.Source.Generated)
	}
	cleared := gs.clearAndSave(saved, opened.Report.SHA256, samplerID)

	got := gs.generate(cleared, opened.Report.SHA256)
	gs.assertKept(got, editedLine, runRecord(*first.Profile.Source, samplerPath))
}

// TestGenerateKeptRunPersists pins ADR 0051 § 2/§ 8 for a run whose cleared answer's own leaf was edited: every
// generate keeps it under its old record and every reopen holds the answer, until Remove deletes the leaf.
func TestGenerateKeptRunPersists(t *testing.T) {
	gs, _ := newGeneratedSession(t, tracingProfile(t))
	_, _, rec := gs.sharedRun()
	gs.edit(samplerLine, editedLine)
	opened := gs.mustOpen(gs.path)
	sha := opened.Report.SHA256
	p := gs.clearAndSave(opened.Profile, sha, samplerID)

	for range 2 {
		got := gs.generate(p, sha)
		gs.assertKept(got, editedLine, rec)
		p, sha = gs.assertReopen(true)
	}

	gs.mustRender(p, sha)
	gs.send(http.MethodDelete, "/api/overrides?"+url.Values{queryPath: {samplerPath}}.Encode(), nil, http.StatusOK, nil)
	got := gs.generate(p, sha)
	if strings.Contains(string(readBytes(t, gs.values)), "sampler:") {
		t.Errorf("removed leaf kept:\n%s", readBytes(t, gs.values))
	}
	if r := runRecord(*got.Profile.Source, samplerPath); r != (profile.GeneratedRun{}) {
		t.Errorf("record of the removed run survives: %+v", r)
	}
	if r := runRecord(*got.Profile.Source, samplerArgPath); r == (profile.GeneratedRun{}) {
		t.Errorf("run of %s not recorded afresh: %v", samplerArgPath, got.Profile.Source.Generated)
	}
	gs.assertReopen(false)
}

// TestGenerateKeptRunEnds pins that a run kept because another of its leaves was edited ends at the next generate:
// the edited leaf is written back, a reopen holds nothing, and the generate after it retires the cleared key.
func TestGenerateKeptRunEnds(t *testing.T) {
	gs, _ := newGeneratedSession(t, tracingProfile(t))
	_, _, rec := gs.sharedRun()
	gs.edit(samplerArgLine, editedArgLine)
	opened := gs.mustOpen(gs.path)
	p := gs.clearAndSave(opened.Profile, opened.Report.SHA256, samplerID)

	got := gs.generate(p, opened.Report.SHA256)
	gs.assertKept(got, samplerLine, rec)
	if data := string(readBytes(t, gs.values)); !strings.Contains(data, samplerArgLine) {
		t.Errorf("%s not written back:\n%s", samplerArgPath, data)
	}

	p, sha := gs.assertReopen(false)
	got = gs.generate(p, sha)
	if !slices.Contains(got.Retired, samplerPath) {
		t.Errorf("retired = %v, want %s", got.Retired, samplerPath)
	}
}

// TestGenerateOverwriteEdited pins ADR 0051 § 9 through the server: a rendered unit edited on disk inside a recorded
// run is written back from the profile and reported overwrite-edited once; the next generate finds the run verified.
func TestGenerateOverwriteEdited(t *testing.T) {
	gs, _ := newGeneratedSession(t, tracingProfile(t))
	gs.edit(samplerLine, editedLine)
	opened := gs.mustOpen(gs.path)
	// Review lists the render's findings, so the warning shows before the write.
	if r := gs.renderSaved(opened.Profile, opened.Report.SHA256, gs.path); !hasFinding(r.Findings, overrides.RuleOverwriteEdited, samplerPath) {
		t.Errorf("render findings %v, want overwrite-edited on %s", findingRules(r.Findings), samplerPath)
	}

	got := gs.generate(opened.Profile, opened.Report.SHA256)
	if !hasFinding(got.Findings, overrides.RuleOverwriteEdited, samplerPath) {
		t.Errorf("findings %v, want overwrite-edited on %s", findingRules(got.Findings), samplerPath)
	}
	if data := string(readBytes(t, gs.values)); !strings.Contains(data, samplerLine) {
		t.Errorf("%s not written back:\n%s", samplerPath, data)
	}
	if again := gs.generate(*got.Profile, got.SourceSHA256); hasFinding(again.Findings, overrides.RuleOverwriteEdited, samplerPath) {
		t.Errorf("second generate still reports overwrite-edited: %v", findingRules(again.Findings))
	}
}
