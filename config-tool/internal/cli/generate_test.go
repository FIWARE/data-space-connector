package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Fixtures of TestGenerateWritesValuesFile: a hand-written file with an unknown key, and one whose TIR address an open
// seeds as an answer.
const (
	handValues   = "scorpio:\n  myKnob: kept\n"
	tirAddress   = "https://tir.example.org"
	seededValues = "decentralizedIam:\n  vcAuthentication:\n    vcverifier:\n      deployment:\n        verifier:\n" +
		"          tirAddress: " + tirAddress + "\n" + handValues
	blockingInfra = "infrastructure: {certManager: {mode: bundled, answers: {type: prod, ingressClass: traefik}}}\n"
	// generatedValues is the body of a file an earlier generate wrote (generatedFile) with the TIR address, which no
	// answer holds any more.
	generatedValues = "decentralizedIam:\n  vcAuthentication:\n    vcverifier:\n      deployment:\n        verifier:\n" +
		"          " + roundtrip.MarkerPrefix + "dataspace.tirAddress\n          tirAddress: " + tirAddress + "\n"
	// detectedPostgres is a stored scan suggestion that ownershipValues' loaded owner switch settles away for the render.
	detectedPostgres = "infrastructure: {postgres: {mode: cluster, source: detected}}\n"
	ownershipValues  = "decentralizedIam:\n  vcAuthentication:\n    postgres-operator:\n      enabled: true\n"
	// wrapperKey holds wrappedValues' chart values, as a parent chart's values file does.
	wrapperKey    = "dsc"
	wrappedValues = wrapperKey + ":\n  decentralizedIam:\n    vcAuthentication:\n      vcverifier:\n        deployment:\n" +
		"          verifier:\n            tirAddress: " + tirAddress + "\n"
	// brokenValues is a file load refuses (roundtrip.ErrMultiDocument).
	brokenValues = "scorpio: {}\n---\nscorpio: {}\n"
)

// generatedFile is generatedValues under a generated header, without which load ignores its marker.
func generatedFile() string {
	h := roundtrip.Header{ToolVersion: "dev", ChartVersion: "10.16.0", Profile: "earlier.dscprofile.yaml"}
	return string(h.Render()) + generatedValues
}

// withSource returns content with a source pointing at file in dir under root, hashed as it is now.
func withSource(t *testing.T, content, dir, file, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return content + "source: {file: " + file + ", root: \"" + root + "\", sha256: " + hex.EncodeToString(sum[:]) + "}\n"
}

// TestGenerateWritesValuesFile pins the CLI side of ADR 0051: generate writes a new or an existing file through one
// path, writes nothing on a blocking finding, and repoints the profile only at its own source or, without one, a file
// in its directory.
func TestGenerateWritesValuesFile(t *testing.T) {
	tests := []struct {
		name string
		// files are written to the profile's directory first; source names the one the profile points at, "" none,
		// and sourceRoot its root.
		files      map[string]string
		source     string
		sourceRoot string
		extra      string
		output     string
		wantErr    error
		// wantKept and wantAbsent are fragments the written file has and lacks; wantStderr are fragments of stderr
		// after the first run.
		wantKept   []string
		wantAbsent []string
		wantStderr []string
		// wantUpdated wants the profile pointed at output; otherwise it must stay byte-unchanged.
		wantUpdated bool
		wantAnswers map[string]any
		wantRoot    string
	}{
		{name: "a new file", output: "values.yaml", wantUpdated: true,
			wantStderr: []string{"updated: its source is now values.yaml"}},
		{name: "an existing hand-written file keeps its unknown keys", files: map[string]string{"values.yaml": handValues},
			output: "values.yaml", wantKept: []string{"myKnob: kept"}, wantUpdated: true},
		{name: "an existing file a profile without a source adopts seeds the answers it holds",
			files: map[string]string{"values.yaml": seededValues}, output: "values.yaml",
			wantKept:    []string{"myKnob: kept", roundtrip.MarkerPrefix + "dataspace.tirAddress", "tirAddress: " + tirAddress},
			wantUpdated: true, wantAnswers: map[string]any{"dataspace.tirAddress": tirAddress}},
		{name: "an existing file a profile without a source adopts keeps its detected root",
			files: map[string]string{"values.yaml": wrappedValues}, output: "values.yaml",
			wantKept: []string{"\n            " + roundtrip.MarkerPrefix + "dataspace.tirAddress\n            tirAddress: " +
				tirAddress}, wantAbsent: []string{"\ndecentralizedIam:"},
			wantUpdated: true, wantAnswers: map[string]any{"dataspace.tirAddress": tirAddress}, wantRoot: wrapperKey},
		{name: "a broken existing source is refused, not replaced", files: map[string]string{"values.yaml": brokenValues},
			source: "values.yaml", output: "values.yaml", wantErr: roundtrip.ErrMultiDocument,
			wantStderr: []string{"cannot be loaded"}},
		{name: "blocking findings write nothing", extra: blockingInfra, output: "values.yaml", wantErr: errBlockingFindings},
		{name: "a hand-written source seeds the answers it holds", files: map[string]string{"hand.yaml": seededValues},
			source: "hand.yaml", output: "hand.yaml", wantKept: []string{"myKnob: kept", "tirAddress: " + tirAddress},
			wantUpdated: true, wantAnswers: map[string]any{"dataspace.tirAddress": tirAddress}},
		{name: "another file leaves the profile on its source", files: map[string]string{"hand.yaml": seededValues},
			source: "hand.yaml", output: "other.yaml", wantKept: []string{"tirAddress: " + tirAddress},
			wantStderr: []string{"not updated: its source stays hand.yaml"}},
		{name: "an existing other file is only the merge target and retires nothing",
			files:  map[string]string{"hand.yaml": handValues, "other.yaml": generatedFile()},
			source: "hand.yaml", output: "other.yaml",
			wantKept: []string{roundtrip.MarkerPrefix + "dataspace.tirAddress", "tirAddress: " + tirAddress},
			wantStderr: []string{"other.yaml is not the profile's source hand.yaml", "no longer written by any answer but stays",
				"not updated: its source stays hand.yaml"}},
		{name: "an existing other file keeps its own wrapped root, not the flat source's",
			files:  map[string]string{"hand.yaml": handValues, "other.yaml": wrappedValues},
			source: "hand.yaml", output: "other.yaml",
			wantKept:   []string{"\n          verifier:\n            tirAddress: " + tirAddress},
			wantAbsent: []string{"\ndecentralizedIam:", "\nscorpio:"},
			wantStderr: []string{"other.yaml is not the profile's source hand.yaml", "not updated: its source stays hand.yaml"}},
		{name: "an existing other file keeps its own flat root, not the wrapped source's",
			files:  map[string]string{"hand.yaml": wrappedValues, "other.yaml": handValues},
			source: "hand.yaml", sourceRoot: wrapperKey, output: "other.yaml",
			wantKept: []string{"\nscorpio:\n  myKnob: kept"}, wantAbsent: []string{"\n" + wrapperKey + ":"},
			wantStderr: []string{"other.yaml is not the profile's source hand.yaml", "not updated: its source stays hand.yaml"}},
		{name: "a profile without a source keeps none for another directory", output: filepath.Join("sub", "values.yaml"),
			wantStderr: []string{"not updated: it keeps no source"}},
		{name: "a repoint keeps a suggestion the render settles away", files: map[string]string{"hand.yaml": ownershipValues},
			source: "hand.yaml", extra: detectedPostgres, output: "hand.yaml", wantUpdated: true},
		{name: "the profile itself is refused", output: "provider.dscprofile.yaml", wantErr: errOutputIsProfile},
		{name: "another profile file is refused", files: map[string]string{"other.dscprofile.yaml": validProfile},
			output: "other.dscprofile.yaml", wantErr: errOutputIsProfile},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), roundtrip.ValuesFileMode); err != nil {
					t.Fatal(err)
				}
			}
			content := validProfile + tc.extra
			if tc.source != "" {
				content = withSource(t, content, dir, tc.source, tc.sourceRoot)
			}
			path := filepath.Join(dir, "provider.dscprofile.yaml")
			if err := os.WriteFile(path, []byte(content), roundtrip.ValuesFileMode); err != nil {
				t.Fatal(err)
			}
			output := filepath.Join(dir, tc.output)
			if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
				t.Fatal(err)
			}
			before, beforeErr := os.ReadFile(output)
			_, stderr, err := executeSplit(t, "generate", "-p", path, "-o", output)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v; stderr %q", err, tc.wantErr, stderr)
			}
			for _, want := range tc.wantStderr {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr = %q, want %q", stderr, want)
				}
			}
			if tc.wantErr != nil {
				if errors.Is(beforeErr, fs.ErrNotExist) {
					if _, err := os.Stat(output); !errors.Is(err, fs.ErrNotExist) {
						t.Errorf("stat %s = %v, want nothing written", output, err)
					}
				} else {
					assertFile(t, output, string(before))
				}
				assertFile(t, path, content)
				return
			}
			first := readFile(t, output)
			for _, kept := range tc.wantKept {
				if !strings.Contains(first, kept) {
					t.Errorf("output lacks %q:\n%s", kept, first)
				}
			}
			for _, absent := range tc.wantAbsent {
				if strings.Contains(first, absent) {
					t.Errorf("output has %q:\n%s", absent, first)
				}
			}
			if !tc.wantUpdated {
				assertFile(t, path, content)
			} else {
				assertRepointed(t, path, tc.output, tc.wantRoot, first, tc.wantAnswers)
				assertInfrastructure(t, path, content)
			}
			// Generating again over the output, with the profile as the first run left it, changes and retires nothing.
			if _, stderr, err := executeSplit(t, "generate", "-p", path, "-o", output); err != nil {
				t.Fatalf("second generate: %v; stderr %q", err, stderr)
			}
			if second := readFile(t, output); second != first {
				t.Errorf("second output differs:\n%s\nwant\n%s", second, first)
			}
		})
	}
}

// assertRepointed checks that the profile at path points at output, whose content is written, with the evidence of the
// write under root, holds wantAnswers, and hashes to the header's profile hash.
func assertRepointed(t *testing.T, path, output, root, written string, wantAnswers map[string]any) {
	t.Helper()
	p, err := profile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(written))
	if p.Source == nil || p.Source.File != output || p.Source.Root != root || p.Source.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("source = %+v, want %s under root %q at sha256 %x", p.Source, output, root, sum)
	}
	if len(p.Source.Generated) == 0 {
		t.Error("source records no generated run")
	}
	if !maps.Equal(p.Answers, wantAnswers) {
		t.Errorf("answers = %v, want %v", p.Answers, wantAnswers)
	}
	hash, err := profile.Hash(p)
	if err != nil {
		t.Fatal(err)
	}
	d, err := roundtrip.Parse([]byte(written))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Header().ProfileHash; got != hash {
		t.Errorf("header profile hash = %s, want the written profile's %s", got, hash)
	}
}

// assertInfrastructure checks that the profile at path still holds the infrastructure choices of content, the profile
// before the write: the profile is written as saved, not as settled for the render.
func assertInfrastructure(t *testing.T, path, content string) {
	t.Helper()
	want, err := profile.Unmarshal([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	got, err := profile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Infrastructure, want.Infrastructure) {
		t.Errorf("infrastructure = %v, want %v", got.Infrastructure, want.Infrastructure)
	}
}

// TestGenerateStdoutEqualsFile pins that stdout gets the bytes a file output gets.
func TestGenerateStdoutEqualsFile(t *testing.T) {
	path := writeProfile(t, strings.Replace(validProfile, "answers: {}", "answers: {domain.base: example.org}", 1))
	stdout, stderr, err := executeSplit(t, "generate", "-p", path)
	if err != nil {
		t.Fatalf("%v; stderr %q", err, stderr)
	}
	output := filepath.Join(filepath.Dir(path), "values.yaml")
	if _, stderr, err := executeSplit(t, "generate", "-p", path, "-o", output); err != nil {
		t.Fatalf("%v; stderr %q", err, stderr)
	}
	if got := readFile(t, output); got != stdout {
		t.Errorf("file differs from stdout:\n%s\nwant\n%s", got, stdout)
	}
}

// TestGenerateRefusesSymlinkOutput pins that a symlinked output is refused and left as it was.
func TestGenerateRefusesSymlinkOutput(t *testing.T) {
	path := writeProfile(t, validProfile)
	dir := filepath.Dir(path)
	target, output := filepath.Join(dir, "target.yaml"), filepath.Join(dir, "values.yaml")
	if err := os.WriteFile(target, []byte(handValues), roundtrip.ValuesFileMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, output); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, _, err := executeSplit(t, "generate", "-p", path, "-o", output); err == nil {
		t.Fatal("generate succeeded, want the symlink refused")
	}
	assertFile(t, target, handValues)
	assertFile(t, path, validProfile)
}

// readFile returns the content of path.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// assertFile checks that path holds want.
func assertFile(t *testing.T, path, want string) {
	t.Helper()
	if got := readFile(t, path); got != want {
		t.Errorf("%s = %q, want %q", filepath.Base(path), got, want)
	}
}
