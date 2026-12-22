package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// Fixtures of the kept-run tests: the tracing sampler (X) and sampling ratio (Y), joined into one recorded run as an
// earlier generate could have laid them (ADR 0051 § 2).
const (
	keptFeature    = "obs.tracing"
	keptXID        = "obs.tracing.sampler"
	keptYID        = "obs.tracing.samplerArg"
	keptXPath      = "tracing.sampler"
	keptYPath      = "tracing.samplerArg"
	keptXLine      = "  sampler: always_on\n"
	keptXEdited    = "  sampler: always_off\n"
	keptYLine      = "  samplerArg: \"0.5\"\n"
	keptYEdited    = "  samplerArg: \"0.7\"\n"
	keptYRun       = "  " + roundtrip.MarkerLabelPrefix + "Sampling ratio\n  " + roundtrip.MarkerPrefix + keptYID + "\n"
	keptXMarker    = roundtrip.MarkerPrefix + keptXID + "\n"
	keptSharedMark = roundtrip.MarkerPrefix + keptXID + "," + keptYID + "\n"
	// keptWarning is a fragment of the printed retire-kept finding (overrides.KeptFindings).
	keptWarning = keptXPath + " is no longer written by any answer but stays"
	// heldFragment is a fragment of the heldAnswers stderr line.
	heldFragment = "keeps the keys of answers the profile no longer holds"
)

// keptSession is a tracing profile whose first generate wrote values.yaml next to it, with X and Y in one run.
type keptSession struct {
	t            *testing.T
	path, values string
	rec          profile.GeneratedRun
}

// keptProfile is a custom-role profile with tracing on and answers X and Y.
func keptProfile(t *testing.T) profile.Profile {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	p, err := profile.Unmarshal([]byte(validProfile))
	if err != nil {
		t.Fatal(err)
	}
	if p, _, _, err = p.ApplyPreset(bs, model.RoleCustom, nil); err != nil {
		t.Fatal(err)
	}
	if p, _, err = p.ToggleFeature(bs, keptFeature, true, true, nil); err != nil {
		t.Fatal(err)
	}
	p.Answers = map[string]any{keptXID: "always_on", keptYID: "0.5"}
	return p
}

// newKeptSession writes the profile, generates and joins X and Y into one recorded run.
func newKeptSession(t *testing.T) *keptSession {
	t.Helper()
	p := keptProfile(t)
	dir := t.TempDir()
	ks := &keptSession{t: t, path: filepath.Join(dir, "provider.dscprofile.yaml"), values: filepath.Join(dir, "values.yaml")}
	if err := profile.WriteFile(ks.path, p, false); err != nil {
		t.Fatal(err)
	}
	ks.generate()
	ks.joinRuns()
	return ks
}

// generate runs dsc-config generate onto the values file and returns its stderr.
func (ks *keptSession) generate() string {
	ks.t.Helper()
	_, stderr, err := executeSplit(ks.t, "generate", "-p", ks.path, "-o", ks.values)
	if err != nil {
		ks.t.Fatalf("generate: %v; stderr %q", err, stderr)
	}
	return stderr
}

// reopen runs dsc-config validate, which opens the profile as generate does, and returns its stderr.
func (ks *keptSession) reopen() string {
	ks.t.Helper()
	_, stderr, _ := executeSplit(ks.t, "validate", "-p", ks.path)
	return stderr
}

// profile reads the profile file.
func (ks *keptSession) profile() profile.Profile {
	ks.t.Helper()
	p, err := profile.ReadFile(ks.path)
	if err != nil {
		ks.t.Fatal(err)
	}
	return p
}

// edit replaces old by new in the values file.
func (ks *keptSession) edit(old, new string) {
	ks.t.Helper()
	data := readFile(ks.t, ks.values)
	if !strings.Contains(data, old) {
		ks.t.Fatalf("values.yaml has no %q:\n%s", old, data)
	}
	if err := os.WriteFile(ks.values, []byte(strings.Replace(data, old, new, 1)), roundtrip.ValuesFileMode); err != nil {
		ks.t.Fatal(err)
	}
}

// clear deletes X's answer from the profile file, as an editor would.
func (ks *keptSession) clear() {
	ks.t.Helper()
	p := ks.profile()
	delete(p.Answers, keptXID)
	if err := profile.WriteFile(ks.path, p, true); err != nil {
		ks.t.Fatal(err)
	}
}

// joinRuns rewrites the file's X and Y runs as one run and replaces their records by its record.
func (ks *keptSession) joinRuns() {
	ks.t.Helper()
	ks.edit(keptYRun, "")
	ks.edit(keptXMarker, keptSharedMark)
	d, err := roundtrip.Parse([]byte(readFile(ks.t, ks.values)))
	if err != nil {
		ks.t.Fatal(err)
	}
	marks := d.OwnedMarkers()
	i := slices.IndexFunc(marks, func(m roundtrip.OwnedMarker) bool { return m.Path.String() == keptXPath })
	if i < 0 || len(marks[i].Scope) != 2 {
		ks.t.Fatalf("no shared run at %s", keptXPath)
	}
	ks.rec = profile.GeneratedRun{Path: keptXPath, SHA256: render.RunHash(d, marks[i])}
	p := ks.profile()
	src := *p.Source
	src.Generated = slices.DeleteFunc(slices.Clone(src.Generated), func(r profile.GeneratedRun) bool {
		return r.Path == keptXPath || r.Path == keptYPath
	})
	src.Generated = append(src.Generated, ks.rec)
	slices.SortFunc(src.Generated, func(a, b profile.GeneratedRun) int { return strings.Compare(a.Path, b.Path) })
	p.Source = &src
	if err := profile.WriteFile(ks.path, p, true); err != nil {
		ks.t.Fatal(err)
	}
}

// record is the profile's record of the run marked at path, zero without one.
func (ks *keptSession) record(path string) profile.GeneratedRun {
	ks.t.Helper()
	p := ks.profile()
	i := slices.IndexFunc(p.Source.Generated, func(r profile.GeneratedRun) bool { return r.Path == path })
	if i < 0 {
		return profile.GeneratedRun{}
	}
	return p.Source.Generated[i]
}

// assertKept checks that the last generate (stderr) kept line under the run's old record and warned about it.
func (ks *keptSession) assertKept(stderr, line string) {
	ks.t.Helper()
	if data := readFile(ks.t, ks.values); !strings.Contains(data, line) {
		ks.t.Errorf("kept leaf %q lost:\n%s", line, data)
	}
	if !strings.Contains(stderr, keptWarning) {
		ks.t.Errorf("stderr = %q, want %q", stderr, keptWarning)
	}
	if r := ks.record(keptXPath); r != ks.rec {
		ks.t.Errorf("record of the kept run = %+v, want the old %+v", r, ks.rec)
	}
	if _, ok := ks.profile().Answers[keptXID]; ok {
		ks.t.Errorf("profile answers re-seeded %s", keptXID)
	}
}

// assertHeld checks whether stderr of an open holds X.
func (ks *keptSession) assertHeld(stderr string, held bool) {
	ks.t.Helper()
	got := strings.Contains(stderr, heldFragment) && strings.Contains(stderr, keptXID)
	if got != held {
		ks.t.Errorf("stderr = %q, want %s held = %t", stderr, keptXID, held)
	}
}

// TestGenerateKeptRunPersistsCLI pins ADR 0051 § 2/§ 8 on the CLI: a run whose cleared answer's own leaf was edited is
// kept by every generate under its old record and held by every open, until its leaf is deleted.
func TestGenerateKeptRunPersistsCLI(t *testing.T) {
	ks := newKeptSession(t)
	ks.edit(keptXLine, keptXEdited)
	ks.clear()
	for range 2 {
		stderr := ks.generate()
		ks.assertKept(stderr, keptXEdited)
		ks.assertHeld(stderr, true)
		ks.assertHeld(ks.reopen(), true)
	}

	ks.edit(keptXEdited, "")
	ks.generate()
	if data := readFile(t, ks.values); strings.Contains(data, "sampler:") {
		t.Errorf("deleted leaf back:\n%s", data)
	}
	if r := ks.record(keptXPath); r != (profile.GeneratedRun{}) {
		t.Errorf("record of the deleted run survives: %+v", r)
	}
	if r := ks.record(keptYPath); r == (profile.GeneratedRun{}) {
		t.Errorf("run of %s not recorded afresh", keptYPath)
	}
	ks.assertHeld(ks.reopen(), false)
}

// TestGenerateKeptRunEndsCLI pins that a run kept because another of its leaves was edited ends at the next generate:
// the edited leaf is written back, an open holds nothing, and the generate after it retires the cleared key.
func TestGenerateKeptRunEndsCLI(t *testing.T) {
	ks := newKeptSession(t)
	ks.edit(keptYLine, keptYEdited)
	ks.clear()
	ks.assertKept(ks.generate(), keptXLine)
	if data := readFile(t, ks.values); !strings.Contains(data, keptYLine) {
		t.Errorf("%s not written back:\n%s", keptYPath, data)
	}

	ks.assertHeld(ks.reopen(), false)
	stderr := ks.generate()
	ks.assertHeld(stderr, false)
	if data := readFile(t, ks.values); strings.Contains(data, "sampler:") {
		t.Errorf("cleared key kept:\n%s", data)
	}
	if strings.Contains(stderr, keptWarning) {
		t.Errorf("stderr = %q, want %s retired", stderr, keptXPath)
	}
}

// TestGenerateOverwriteEditedCLI pins ADR 0051 § 9 on the CLI: an edited rendered unit of a recorded run is written
// back from the profile with an overwrite-edited warning on stderr, and only once.
func TestGenerateOverwriteEditedCLI(t *testing.T) {
	const overwriteWarning = keptYPath + " sits in a generated block that was changed in the file since the last generate"
	ks := newKeptSession(t)
	ks.edit(keptYLine, keptYEdited)
	if stderr := ks.generate(); !strings.Contains(stderr, overwriteWarning) {
		t.Errorf("stderr = %q, want %q", stderr, overwriteWarning)
	}
	if data := readFile(t, ks.values); !strings.Contains(data, keptYLine) {
		t.Errorf("%s not written back:\n%s", keptYPath, data)
	}
	if stderr := ks.generate(); strings.Contains(stderr, overwriteWarning) {
		t.Errorf("second generate stderr = %q, want no overwrite warning", stderr)
	}
}
