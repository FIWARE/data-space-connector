package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/export"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/nextsteps"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// Fixtures of the bundle tests (ADR 0052).
const (
	bundleProfileName = "provider.dscprofile.yaml"
	otherProfileName  = "other.dscprofile.yaml"
	handNextSteps     = "# my notes\n"
	// handEditedProfile is a trust-anchor profile edited by hand: an older model revision, a stale catalogue of the
	// Operator role and unsorted open questions.
	handEditedProfile = `format: 1
model: {chart: trust-anchor, version: 1.3.6, revision: 1}
catalogue: {chart: data-space-connector, version: 10.16.0, revision: 1}
target:
  type: file
  namespace: trust-anchor
  createNamespace: true
  releaseName: trust-anchor
  chart: trust-anchor
  chartVersion: 1.3.6
  environment: production
role: operator
answers: {}
open: [{field: target.namespace}, {field: target.environment}]
secrets: {}
`
)

// bundleSetup is a profile directory and the directory a bundle is written to.
type bundleSetup struct {
	path, out string
}

// newBundleSetup writes content as the profile, plus files beside it; ownDir writes the bundle into the profile's
// directory, else into a fresh one holding outFiles.
func newBundleSetup(t *testing.T, content string, files, outFiles map[string]string, ownDir bool) bundleSetup {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	s := bundleSetup{path: filepath.Join(dir, bundleProfileName), out: dir}
	if !ownDir {
		s.out = t.TempDir()
	}
	writeFiles(t, s.out, outFiles)
	if err := os.WriteFile(s.path, []byte(content), roundtrip.ValuesFileMode); err != nil {
		t.Fatal(err)
	}
	return s
}

// writeFiles writes each name/content pair into dir with the values file mode.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), roundtrip.ValuesFileMode); err != nil {
			t.Fatal(err)
		}
	}
}

// generateBundleArgs runs generate -p path --output-dir out, with --overwrite when asked.
func generateBundleArgs(s bundleSetup, overwrite bool) []string {
	args := []string{"generate", "-p", s.path, "--" + flagOutputDir, s.out}
	if overwrite {
		args = append(args, "--"+flagOverwrite)
	}
	return args
}

// snapshot is every regular file of dir by name.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		files[e.Name()] = readFile(t, filepath.Join(dir, e.Name()))
	}
	return files
}

// shippedBundle is the shipped bundle of chart at version.
func shippedBundle(t *testing.T, chart, version string) model.Bundle {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == chart && b.Version == version })
	if i < 0 {
		t.Fatalf("bundle %s %s not shipped", chart, version)
	}
	return bs[i]
}

// TestGenerateBundle pins ADR 0052 § 2-§ 4 on the CLI: the bundle's three files, written all or nothing, which
// existing files it replaces, and the profile it writes beside the values.
func TestGenerateBundle(t *testing.T) {
	created, replaced := export.ActionCreated, export.ActionReplaced
	tests := []struct {
		name string
		// source is a values file beside the profile that the profile points at; "" none.
		source    string
		ownDir    bool
		outFiles  map[string]string
		extra     string
		overwrite bool
		wantErr   error
		// wantActions are the actions of NEXT_STEPS.md, values and profile, in the order they are written.
		wantActions [3]string
		// rerun generates a second time without --overwrite and wants every file replaced by equal bytes.
		rerun bool
	}{
		{name: "a new directory", wantActions: [3]string{created, created, created}},
		{name: "a save-as composes over the source", source: "hand.yaml", wantActions: [3]string{created, created, created}},
		{name: "the profile's own directory onto its source, regenerated without --overwrite", source: "hand.yaml",
			ownDir: true, wantActions: [3]string{created, replaced, replaced}, rerun: true},
		{name: "a NEXT_STEPS.md naming this profile beside no profile is the bundle's own",
			outFiles:    map[string]string{nextsteps.FileName: nextsteps.Marker(bundleProfileName) + "\n"},
			wantActions: [3]string{replaced, created, created}},
		{name: "a NEXT_STEPS.md without a marker is refused",
			outFiles: map[string]string{nextsteps.FileName: handNextSteps}, wantErr: fs.ErrExist},
		{name: "a NEXT_STEPS.md without a marker is replaced with --overwrite",
			outFiles: map[string]string{nextsteps.FileName: handNextSteps}, overwrite: true,
			wantActions: [3]string{replaced, created, created}},
		{name: "a NEXT_STEPS.md of another profile is refused",
			outFiles: map[string]string{nextsteps.FileName: nextsteps.Marker(otherProfileName) + "\n"}, wantErr: fs.ErrExist},
		{name: "a NEXT_STEPS.md of another profile is replaced with --overwrite",
			outFiles:  map[string]string{nextsteps.FileName: nextsteps.Marker(otherProfileName) + "\n"},
			overwrite: true, wantActions: [3]string{replaced, created, created}},
		{name: "a foreign profile is refused", outFiles: map[string]string{bundleProfileName: validProfile}, wantErr: fs.ErrExist},
		{name: "a foreign profile is replaced with --overwrite", outFiles: map[string]string{bundleProfileName: validProfile},
			overwrite: true, wantActions: [3]string{created, created, replaced}},
		{name: "a foreign values file is refused", outFiles: map[string]string{export.DefaultValuesName: handValues},
			wantErr: errForeignValues},
		{name: "a foreign values file is refused even with --overwrite",
			outFiles: map[string]string{export.DefaultValuesName: handValues}, overwrite: true, wantErr: errForeignValues},
		{name: "blocking findings write nothing", extra: blockingInfra, wantErr: errBlockingFindings},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var files map[string]string
			content := validProfile + tc.extra
			if tc.source != "" {
				files = map[string]string{tc.source: handValues}
			}
			s := newBundleSetup(t, content, files, tc.outFiles, tc.ownDir)
			if tc.source != "" {
				content = withSource(t, content, filepath.Dir(s.path), tc.source, "")
				if err := os.WriteFile(s.path, []byte(content), roundtrip.ValuesFileMode); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, s.out)
			stdout, stderr, err := executeSplit(t, generateBundleArgs(s, tc.overwrite)...)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v; stderr %q", err, tc.wantErr, stderr)
			}
			if tc.wantErr != nil {
				if after := snapshot(t, s.out); !maps.Equal(after, before) {
					t.Errorf("a refused bundle changed %s:\nbefore %q\nafter  %q", s.out, before, after)
				}
				for name := range tc.outFiles {
					if errors.Is(tc.wantErr, fs.ErrExist) && !strings.Contains(err.Error(), filepath.Join(s.out, name)) {
						t.Errorf("error %q does not list %s", err, name)
					}
				}
				assertFile(t, s.path, content)
				return
			}
			valuesName := export.DefaultValuesName
			if tc.source != "" {
				valuesName = tc.source
			}
			paths := [3]string{filepath.Join(s.out, nextsteps.FileName), filepath.Join(s.out, valuesName),
				filepath.Join(s.out, bundleProfileName)}
			assertWritten(t, stdout, paths, tc.wantActions)
			assertBundle(t, paths)
			if saveAs := fmt.Sprintf(savedAs, s.path, paths[2]); tc.ownDir == strings.Contains(stderr, saveAs) {
				t.Errorf("stderr = %q, want the save-as line %q iff the bundle is in another directory", stderr, saveAs)
			}
			if !tc.ownDir {
				assertFile(t, s.path, content)
			}
			if tc.source != "" && !strings.Contains(readFile(t, paths[1]), "myKnob: kept") {
				t.Errorf("%s lost the source's unknown key:\n%s", paths[1], readFile(t, paths[1]))
			}
			if !tc.rerun {
				return
			}
			first := snapshot(t, s.out)
			stdout, stderr, err = executeSplit(t, generateBundleArgs(s, false)...)
			if err != nil {
				t.Fatalf("second generate: %v; stderr %q", err, stderr)
			}
			assertWritten(t, stdout, paths, [3]string{replaced, replaced, replaced})
			if second := snapshot(t, s.out); !maps.Equal(second, first) {
				t.Errorf("regenerating changed the bundle:\nfirst  %q\nsecond %q", first, second)
			}
		})
	}
}

// assertWritten wants stdout to report paths, in order, with actions.
func assertWritten(t *testing.T, stdout string, paths, actions [3]string) {
	t.Helper()
	var want string
	for i, p := range paths {
		want += fmt.Sprintf(writtenLine, actions[i], p)
	}
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

// assertBundle checks the written bundle at paths (NEXT_STEPS.md, values, profile): the profile records the model,
// the chart version and the values beside it, and the values header hashes that profile.
func assertBundle(t *testing.T, paths [3]string) {
	t.Helper()
	next, values := readFile(t, paths[0]), readFile(t, paths[1])
	if first, _, _ := strings.Cut(next, "\n"); first != nextsteps.Marker(bundleProfileName) {
		t.Errorf("%s starts with %q, want the marker of %s", nextsteps.FileName, first, bundleProfileName)
	}
	p, err := profile.ReadFile(paths[2])
	if err != nil {
		t.Fatal(err)
	}
	b := shippedBundle(t, "data-space-connector", "10.16.0")
	if want := (profile.ModelRef{Chart: b.Chart, Version: b.Version, Revision: b.Revision}); p.Model != want {
		t.Errorf("model = %+v, want %+v", p.Model, want)
	}
	if p.Target.ChartVersion != b.Version {
		t.Errorf("target.chartVersion = %q, want %q", p.Target.ChartVersion, b.Version)
	}
	sum := sha256.Sum256([]byte(values))
	if p.Source == nil || p.Source.File != filepath.Base(paths[1]) || p.Source.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("source = %+v, want %s at sha256 %x", p.Source, filepath.Base(paths[1]), sum)
	}
	doc, err := roundtrip.Parse([]byte(values))
	if err != nil {
		t.Fatal(err)
	}
	hash, err := profile.Hash(p)
	if err != nil {
		t.Fatal(err)
	}
	if h := doc.Header(); h.ProfileHash != hash || h.Profile != bundleProfileName {
		t.Errorf("values header = %+v, want profile %s hashed %s", h, bundleProfileName, hash)
	}
}

// TestGenerateBundleAfterSaveAs pins the hint of a second save-as into the same directory: its values file belongs
// to the profile beside it, so generate refuses it, even with --overwrite, and names that profile.
func TestGenerateBundleAfterSaveAs(t *testing.T) {
	s := newBundleSetup(t, validProfile, nil, nil, false)
	if _, stderr, err := executeSplit(t, generateBundleArgs(s, false)...); err != nil {
		t.Fatalf("first generate: %v; stderr %q", err, stderr)
	}
	newProfile := filepath.Join(s.out, bundleProfileName)
	for _, overwrite := range []bool{false, true} {
		t.Run(fmt.Sprintf("overwrite=%t", overwrite), func(t *testing.T) {
			before := snapshot(t, s.out)
			_, stderr, err := executeSplit(t, generateBundleArgs(s, overwrite)...)
			if !errors.Is(err, errBesideProfile) {
				t.Fatalf("error = %v, want %v; stderr %q", err, errBesideProfile, stderr)
			}
			if hint := "--" + flagProfile + " " + newProfile; !strings.Contains(err.Error(), hint) {
				t.Errorf("error %q does not suggest %q", err, hint)
			}
			if after := snapshot(t, s.out); !maps.Equal(after, before) {
				t.Errorf("a refused bundle changed %s:\nbefore %q\nafter  %q", s.out, before, after)
			}
		})
	}
	if _, stderr, err := executeSplit(t, "generate", "-p", newProfile, "--"+flagOutputDir, s.out); err != nil {
		t.Fatalf("generate from the new profile: %v; stderr %q", err, stderr)
	}
}

// TestGenerateBundleProfileShapedAsSave pins ADR 0052 § 5 on the CLI: a hand-edited profile is written into the
// bundle as Save shapes it, at the shipped revisions.
func TestGenerateBundleProfileShapedAsSave(t *testing.T) {
	s := newBundleSetup(t, handEditedProfile, nil, nil, false)
	if _, stderr, err := executeSplit(t, generateBundleArgs(s, false)...); err != nil {
		t.Fatalf("generate: %v; stderr %q", err, stderr)
	}
	path := filepath.Join(s.out, bundleProfileName)
	written := readFile(t, path)
	p, err := profile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ta, dsc := shippedBundle(t, "trust-anchor", "1.3.6"), shippedBundle(t, "data-space-connector", "10.16.0")
	if want := (profile.ModelRef{Chart: dsc.Chart, Version: dsc.Version, Revision: dsc.Revision}); p.Catalogue == nil ||
		*p.Catalogue != want {
		t.Errorf("catalogue = %+v, want %+v", p.Catalogue, want)
	}
	if p.Model.Revision != ta.Revision {
		t.Errorf("model.revision = %d, want the shipped %d", p.Model.Revision, ta.Revision)
	}
	if !slices.IsSortedFunc(p.Open, func(a, b profile.OpenQuestion) int { return strings.Compare(a.Field, b.Field) }) {
		t.Errorf("open = %v, want it sorted", p.Open)
	}
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	resaved, err := profile.Marshal(profile.Prepare(bs, p))
	if err != nil {
		t.Fatal(err)
	}
	if string(resaved) != written {
		t.Errorf("the written profile is not as Save shapes it:\nwritten\n%s\nsaved\n%s", written, resaved)
	}
}

// TestGenerateBundleRefusesInvalidProfile pins that a profile Open refuses writes nothing, before dir is looked at.
func TestGenerateBundleRefusesInvalidProfile(t *testing.T) {
	tests := []struct{ name, from, to string }{
		{"a chart version the model does not name", "chartVersion: 10.16.0", "chartVersion: 10.15.0"},
		{"a secrets entry", "secrets: {}", "secrets: {x: {}}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			content := strings.Replace(validProfile, tc.from, tc.to, 1)
			// A foreign values file is refused too; the profile's refusal comes first.
			s := newBundleSetup(t, content, nil, map[string]string{export.DefaultValuesName: handValues}, false)
			before := snapshot(t, s.out)
			_, _, err := executeSplit(t, generateBundleArgs(s, true)...)
			var invalid *invalidProfileError
			if !errors.As(err, &invalid) {
				t.Fatalf("error = %v, want an invalid profile", err)
			}
			if after := snapshot(t, s.out); !maps.Equal(after, before) {
				t.Errorf("a refused profile changed %s: %q", s.out, after)
			}
		})
	}
}

// TestGenerateBundleReopens pins the bundle's round trip: its profile reopens with the values beside it as its layer,
// so generating that profile again prints the same bytes, k3s/provider.yaml's unknown keys included.
func TestGenerateBundleReopens(t *testing.T) {
	provider, err := os.ReadFile(providerFile)
	if err != nil {
		t.Fatal(err)
	}
	const sourceName = "provider.yaml"
	s := newBundleSetup(t, validProfile, map[string]string{sourceName: string(provider)}, nil, false)
	content := withSource(t, validProfile, filepath.Dir(s.path), sourceName, "")
	if err := os.WriteFile(s.path, []byte(content), roundtrip.ValuesFileMode); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := executeSplit(t, generateBundleArgs(s, false)...); err != nil {
		t.Fatalf("generate: %v; stderr %q", err, stderr)
	}
	written := readFile(t, filepath.Join(s.out, sourceName))
	stdout, stderr, err := executeSplit(t, "generate", "-p", filepath.Join(s.out, bundleProfileName), "-o", stdoutPath)
	if err != nil {
		t.Fatalf("generate the bundle's profile: %v; stderr %q", err, stderr)
	}
	if stdout != written {
		t.Errorf("reopened profile generates other bytes:\nbundle\n%s\nreopened\n%s", written, stdout)
	}
	want := unknownPaths(t, provider)
	if len(want) == 0 {
		t.Fatalf("%s has no unknown keys to carry", providerFile)
	}
	if got := unknownPaths(t, []byte(written)); !slices.Equal(got, want) {
		t.Errorf("unknown keys of the bundle's values = %v, want those of %s: %v", got, providerFile, want)
	}
}

// unknownPaths are the sorted paths of the leaves a load of src against the shipped bundle classifies unknown.
func unknownPaths(t *testing.T, src []byte) []string {
	t.Helper()
	b := shippedBundle(t, "data-space-connector", "10.16.0")
	res, err := load.Load(src, "values.yaml", []model.Bundle{b}, load.Options{Bundle: &b})
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, len(res.Report.Unknown))
	for i, e := range res.Report.Unknown {
		paths[i] = e.Path
	}
	slices.Sort(paths)
	return paths
}

// TestGenerateOutputWritesValuesOnly pins ADR 0052 § 7: -o still writes the values file alone.
func TestGenerateOutputWritesValuesOnly(t *testing.T) {
	s := newBundleSetup(t, validProfile, nil, nil, true)
	output := filepath.Join(s.out, export.DefaultValuesName)
	if _, stderr, err := executeSplit(t, "generate", "-p", s.path, "-o", output); err != nil {
		t.Fatalf("generate: %v; stderr %q", err, stderr)
	}
	got := slices.Sorted(maps.Keys(snapshot(t, s.out)))
	if want := []string{bundleProfileName, export.DefaultValuesName}; !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}
