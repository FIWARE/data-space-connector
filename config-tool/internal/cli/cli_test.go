package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/atomicfile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/trial"
	"github.com/FIWARE/data-space-connector/config-tool/internal/version"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
	trialdata "github.com/FIWARE/data-space-connector/config-tool/trial"
)

// validProfile is a complete profile against the shipped 10.16.0 bundle.
const validProfile = `format: 1
model: {chart: data-space-connector, version: 10.16.0, revision: 1}
target:
  type: file
  namespace: provider
  createNamespace: true
  releaseName: provider
  chart: data-space-connector
  chartVersion: 10.16.0
  environment: production
answers: {}
open: []
secrets: {}
`

// writeProfile writes content to a profile file in a temp dir and returns its path.
func writeProfile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "provider.dscprofile.yaml")
	if err := os.WriteFile(path, []byte(content), roundtrip.ValuesFileMode); err != nil {
		t.Fatal(err)
	}
	return path
}

var errFakeGUI = errors.New("fake GUI")

func fakeGUI(context.Context, GUIOptions) error {
	return errFakeGUI
}

func execute(t *testing.T, runGUI GUIRunner, args ...string) (string, error) {
	t.Helper()
	root := NewRootCommand(runGUI)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), err
}

func TestCommands(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantErr    error
		wantOutput []string
	}{
		{
			name:       "version",
			args:       []string{"--version"},
			wantOutput: []string{"dsc-config " + version.Version + " (" + version.Commit + ")\n"},
		},
		{
			name:       "generate help documents its flags",
			args:       []string{"generate", "--help"},
			wantOutput: []string{"-p, --profile", "-o, --output", "--" + flagTrial, "--" + flagOutputDir, "--" + flagOverwrite},
		},
		{
			name: "generate writes the values file",
			args: []string{"generate", "-p", writeProfile(t, validProfile), "-o", filepath.Join(t.TempDir(), "values.yaml")},
		},
		{
			name:       "generate renders foundation answers to stdout",
			args:       []string{"generate", "-p", writeProfile(t, strings.Replace(validProfile, "answers: {}", "answers: {domain.base: example.org}", 1))},
			wantOutput: []string{"example.org"},
		},
		{
			name:       "generate takes a trust-anchor profile's chart and version from the profile",
			args:       []string{"generate", "-p", "testdata/trust-anchor.dscprofile.yaml"},
			wantOutput: []string{"for chart 1.3.6 from trust-anchor.dscprofile.yaml"},
		},
		{
			name:       "help names no single chart",
			args:       []string{"--help"},
			wantOutput: []string{"values.yaml for a chart of the FIWARE Data Space Connector"},
		},
		{
			name:    "no subcommand starts the GUI",
			wantErr: errFakeGUI,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := execute(t, fakeGUI, tc.args...)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			for _, want := range tc.wantOutput {
				if !strings.Contains(out, want) {
					t.Errorf("output does not contain %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestGenerateRefusesProfile(t *testing.T) {
	tests := []struct {
		name string
		// content is written to a temp profile; "" leaves the path missing.
		content string
		path    string
		wantErr error
		want    []string
	}{
		{name: "missing profile", wantErr: fs.ErrNotExist},
		{name: "wrong suffix", path: "values.yaml", wantErr: profile.ErrSuffix},
		{name: "not a profile", content: "global: {}\n", want: []string{"field global not found"}},
		{
			name:    "unknown bundle",
			content: strings.ReplaceAll(validProfile, "10.16.0", "0.0.1"),
			want:    []string{"invalid profile", "model: bundle data-space-connector@0.0.1 is not shipped", "target.chartVersion"},
		},
		{
			name:    "malformed target",
			content: strings.Replace(validProfile, "namespace: provider", "namespace: Prod_NS", 1),
			want:    []string{"invalid profile", "target.namespace: must consist of lowercase"},
		},
		{
			name:    "unanswered target",
			content: strings.Replace(validProfile, "  type: file\n", "", 1),
			want:    []string{"target.type: is required"},
		},
		{
			name:    "structural error",
			content: strings.Replace(validProfile, "answers: {}", "answers: {db.password: x}", 1),
			want:    []string{"answers.db.password: is not a known answer id"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "absent.dscprofile.yaml")
			switch {
			case tc.path != "":
				path = tc.path
			case tc.content != "":
				path = writeProfile(t, tc.content)
			}
			_, err := execute(t, fakeGUI, "generate", "-p", path)
			if err == nil {
				t.Fatal("generate succeeded, want an error")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("error = %v, want %v", err, tc.wantErr)
			}
			for _, want := range append(tc.want, path) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestGenerateRequiresProfile(t *testing.T) {
	_, err := execute(t, fakeGUI, "generate")
	if err == nil || !strings.Contains(err.Error(), flagProfile) {
		t.Errorf("error = %v, want a missing --%s error", err, flagProfile)
	}
}

// executeSplit runs args like executeRaw, without the info block of the L3 a test without --chart-dir skips.
func executeSplit(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	stdout, stderr, err = executeRaw(t, args...)
	return stdout, dropSkipped(stderr), err
}

// dropSkipped is stderr without the render-skipped info block.
func dropSkipped(stderr string) string {
	var kept []string
	for _, block := range findingBlocks(stderr) {
		if !strings.HasPrefix(block, renderSkippedPrefix) {
			kept = append(kept, block)
		}
	}
	return strings.Join(kept, "")
}

// findingBlocks splits printed output into one block per unindented line, each with the indented lines below it.
func findingBlocks(out string) []string {
	var blocks []string
	for _, line := range strings.SplitAfter(out, "\n") {
		switch {
		case line == "":
		case strings.HasPrefix(line, detailIndent) && len(blocks) > 0:
			blocks[len(blocks)-1] += line
		default:
			blocks = append(blocks, line)
		}
	}
	return blocks
}

// executeRaw runs the command tree like execute but keeps stdout and stderr apart.
func executeRaw(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := NewRootCommand(fakeGUI)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err = root.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

func TestGenerateReportsFindings(t *testing.T) {
	const productionDIDKey = "testdata/production-did-key.dscprofile.yaml"
	tests := []struct {
		name       string
		path       string
		wantStderr string
	}{
		{name: "no finding", path: writeProfile(t, validProfile)},
		{
			name: "a warning goes to stderr and does not block",
			path: productionDIDKey,
			wantStderr: "warning [rules] Stage 3 Foundations › DID method (answers.did.method)\n" +
				"  A did:key in production. Production data spaces usually expect did:web; choose it as the DID method.\n" +
				"  Consequence: Other participants cannot resolve the DID over the web, and its key cannot be rotated " +
				"without a new identity.\n" +
				"  Read more: doc/deployment-integration/roles/provider/README.md#did-and-key-management\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, err := executeSplit(t, "generate", "-p", tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if stderr != tc.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr, tc.wantStderr)
			}
		})
	}
}

func TestGenerateBlocksOnErrorFinding(t *testing.T) {
	const bundle = `chart: data-space-connector
version: 1.0.0
revision: 1
foundations:
  - {id: domain.base, stage: foundations, type: domain, label: Base domain}
rules:
  - {id: an-error, severity: error, stage: target, field: target.environment,
     when: [{field: target.environment, equals: production}], message: Not here., consequence: C, doc: doc/e.md}
`
	models := fstest.MapFS{"1.0.0/bundle.yaml": {Data: []byte(bundle)}}
	path := writeProfile(t, strings.ReplaceAll(validProfile, "10.16.0", "1.0.0"))
	var stdout, stderr bytes.Buffer
	err := generateProfile(context.Background(), &stdout, &stderr, path, stdoutPath, models, noChart)
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing written", stdout.String())
	}
	if !errors.Is(err, errBlockingFindings) {
		t.Fatalf("error = %v, want %v", err, errBlockingFindings)
	}
	const want = "error   [rules] Stage 1 Target › Environment (target.environment)\n  Not here.\n  Consequence: C\n  Read more: doc/e.md\n"
	if dropSkipped(stderr.String()) != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

// TestGenerateTIRAddressForVerification pins the CLI side of ADR 0032: generate sees a loaded TIR address only once
// it is saved in the profile, and names the field when it is not.
func TestGenerateTIRAddressForVerification(t *testing.T) {
	const tirField = "answers.dataspace.tirAddress"
	tests := []struct {
		name    string
		path    string
		wantErr error
		// wantStderr is a fragment of stderr; "" wants it empty.
		wantStderr string
	}{
		{name: "seeded answer", path: "testdata/tir-address-seeded.dscprofile.yaml"},
		{name: "answer missing", path: "testdata/tir-address-missing.dscprofile.yaml", wantErr: errBlockingFindings,
			wantStderr: "error   [rules] Stage 3 Foundations › Trust Anchor TIR address (" + tirField + ")\n" +
				"  Credential verification is on, but the TIR address is not set."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, err := executeSplit(t, "generate", "-p", tc.path)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantStderr == "" && stderr != "" || !strings.Contains(stderr, tc.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tc.wantStderr)
			}
		})
	}
}

// TestGenerateJavaMemoryLimit pins that the java-memory-limit warning reaches stderr and does not block generate.
func TestGenerateJavaMemoryLimit(t *testing.T) {
	const want = "warning [rules] Stage 3 Foundations › Resource profile (answers.resources.profile)\n  No memory limit is set for " +
		"Scorpio, TMForum API, Trusted Issuers List, contract-management. Choose a resources profile that sets one, or set it yourself."
	_, stderr, err := executeSplit(t, "generate", "-p", "testdata/java-memory-limit.dscprofile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
}

// TestGenerateFeatureSwitches pins that generate renders the role's feature switches before it evaluates the
// findings (ADR 0042, Decision 5): Scorpio counts as deployed by the chart default, by the preset, and not once off.
func TestGenerateFeatureSwitches(t *testing.T) {
	const (
		profilePath = "testdata/java-memory-limit.dscprofile.yaml"
		roleLines   = "role: provider\n"
		scorpioOff  = "features:\n  data.scorpio: {enabled: false, source: user}\n"
		scorpio     = "Scorpio"
	)
	base, err := os.ReadFile(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name        string
		extra       string
		wantScorpio bool
	}{
		{name: "no role", wantScorpio: true},
		{name: "provider preset", extra: roleLines, wantScorpio: true},
		{name: "provider with Scorpio off", extra: roleLines + scorpioOff},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, err := executeSplit(t, "generate", "-p", writeProfile(t, string(base)+tc.extra))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(stderr, scorpio); got != tc.wantScorpio {
				t.Errorf("stderr names %s = %t, want %t: %q", scorpio, got, tc.wantScorpio, stderr)
			}
		})
	}
}

// TestGenerateHostCollision pins that host-collision blocks generate whatever the profile's role and features.
func TestGenerateHostCollision(t *testing.T) {
	const want = "error   [rules] Stage 3 Foundations › Marketplace host (answers.host.marketplace)\n" +
		"  Keycloak host and Marketplace host both resolve to keycloak.example.org."
	tests := []struct {
		name string
		path string
	}{
		{"provider role", "testdata/host-collision.dscprofile.yaml"},
		{"no role and no features", "testdata/host-collision-no-role.dscprofile.yaml"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, err := executeSplit(t, "generate", "-p", tc.path)
			if !errors.Is(err, errBlockingFindings) {
				t.Fatalf("error = %v, want %v", err, errBlockingFindings)
			}
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, want)
			}
		})
	}
}

// trialOutputs renders the embedded trial as generate --trial does.
func trialOutputs(t *testing.T) []trial.Output {
	t.Helper()
	tr, err := trial.Load(trialdata.FS)
	if err != nil {
		t.Fatal(err)
	}
	outs, err := trial.Render(tr, trialdata.FS, version.Version)
	if err != nil {
		t.Fatal(err)
	}
	return outs
}

func TestGenerateTrial(t *testing.T) {
	dir := t.TempDir()
	stdout, stderr, err := executeSplit(t, "generate", "--"+flagTrial, "--"+flagOutputDir, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range trialOutputs(t) {
		path := filepath.Join(dir, o.File)
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, o.Values) {
			t.Errorf("%s differs from the rendered trial output", o.File)
		}
		if !strings.Contains(stdout, path+"\n") {
			t.Errorf("stdout does not list %s:\n%s", path, stdout)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != len(trialOutputs(t)) {
		t.Errorf("dir holds %d entries, want %d", len(entries), len(trialOutputs(t)))
	}
	if !strings.Contains(stdout, quickStartURL) {
		t.Errorf("stdout does not point to the Quick Start:\n%s", stdout)
	}
	assertTrialWarnings(t, stderr)
}

// assertTrialWarnings fails t unless stderr carries every production warning.
func assertTrialWarnings(t *testing.T, stderr string) {
	t.Helper()
	for _, w := range trial.Warnings() {
		if !strings.Contains(stderr, warningPrefix+w.Message) {
			t.Errorf("stderr does not carry warning %s:\n%s", w.ID, stderr)
		}
	}
}

func TestGenerateTrialRefusesFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"trial with profile", []string{"--" + flagTrial, "--" + flagProfile, "x.dscprofile.yaml"}, []string{flagTrial, flagProfile}},
		{"trial with output", []string{"--" + flagTrial, "--" + flagOutput, "values.yaml"}, []string{flagTrial, flagOutput}},
		{"output with output dir", []string{"--" + flagProfile, "x.dscprofile.yaml", "--" + flagOutput, "values.yaml", "--" + flagOutputDir, "."},
			[]string{flagOutput, flagOutputDir}},
		{"trial with overwrite", []string{"--" + flagTrial, "--" + flagOverwrite}, []string{flagTrial, flagOverwrite}},
		{"overwrite without output dir", []string{"--" + flagProfile, "x.dscprofile.yaml", "--" + flagOverwrite},
			[]string{flagOverwrite, flagProfile, flagOutputDir}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			_, err := execute(t, fakeGUI, append([]string{"generate"}, tc.args...)...)
			if err == nil {
				t.Fatal("generate succeeded, want the flags refused")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Errorf("generate wrote %d entries, want none", len(entries))
			}
		})
	}
}

func TestGenerateTrialKeepsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	args := []string{"generate", "--" + flagTrial, "--" + flagOutputDir, dir}
	if _, _, err := executeSplit(t, args...); err != nil {
		t.Fatal(err)
	}
	first := make(map[string][]byte)
	for _, o := range trialOutputs(t) {
		// Mark each file so a rewrite with the same bytes would still show.
		path := filepath.Join(dir, o.File)
		marked := append(slices.Clone(o.Values), "# edited\n"...)
		if err := os.WriteFile(path, marked, roundtrip.ValuesFileMode); err != nil {
			t.Fatal(err)
		}
		first[path] = marked
	}
	stdout, stderr, err := executeSplit(t, args...)
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("error = %v, want %v", err, fs.ErrExist)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing written", stdout)
	}
	assertTrialWarnings(t, stderr)
	for path, want := range first {
		if !strings.Contains(err.Error(), path) {
			t.Errorf("error %q does not list %s", err, path)
		}
		if got, _ := os.ReadFile(path); !bytes.Equal(got, want) {
			t.Errorf("%s changed", path)
		}
	}
}

func TestRootPassesContextToGUI(t *testing.T) {
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, true)
	var got bool
	root := NewRootCommand(func(ctx context.Context, _ GUIOptions) error {
		got, _ = ctx.Value(key{}).(bool)
		return nil
	})
	if code := run(ctx, root, nil, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !got {
		t.Error("GUI runner did not receive the command context")
	}
}

func TestNoBrowserFlag(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{"default opens a browser", nil, false},
		{"--no-browser only prints the URL", []string{"--" + flagNoBrowser}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got GUIOptions
			_, err := execute(t, func(_ context.Context, opts GUIOptions) error {
				got = opts
				return nil
			}, tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			if got.NoBrowser != tc.want {
				t.Errorf("NoBrowser = %v, want %v", got.NoBrowser, tc.want)
			}
		})
	}
}

func TestRunGUIPrintsLoopbackURL(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	if err := runGUI(ctx, GUIOptions{NoBrowser: true, Stdout: &stdout, Stderr: &stderr}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stdout.String(), "http://127.0.0.1:") || !strings.Contains(stdout.String(), "/?token=") {
		t.Errorf("stdout = %q, want the loopback token URL", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want nothing", stderr.String())
	}
}

func TestRunReportsErrors(t *testing.T) {
	var stderr bytes.Buffer
	missing := filepath.Join(t.TempDir(), "absent.dscprofile.yaml")
	code := run(context.Background(), NewRootCommand(fakeGUI), []string{"generate", "-p", missing}, &stderr)
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
	if !strings.Contains(stderr.String(), "generate: ") || !strings.Contains(stderr.String(), missing) {
		t.Errorf("stderr = %q, want the generate error naming the profile", stderr.String())
	}
}

func TestWriteOutput(t *testing.T) {
	const (
		content  = "global: {}\n"
		existing = "kept: true\n"
		readOnly = 0o444
	)
	writeExisting := func(mode os.FileMode) func(t *testing.T, path string) {
		return func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte(existing), mode); err != nil {
				t.Fatal(err)
			}
		}
	}
	symlink := func(withTarget bool) func(t *testing.T, path string) {
		return func(t *testing.T, path string) {
			target := filepath.Join(filepath.Dir(path), "target.yaml")
			if withTarget {
				writeExisting(roundtrip.ValuesFileMode)(t, target)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
		}
	}
	// An empty wantFile means nothing may be readable at the path afterwards; wantMode 0 skips the mode check.
	tests := []struct {
		name     string
		setup    func(t *testing.T, path string)
		sub      string
		replace  bool
		wantErr  error
		wantFile string
		wantMode os.FileMode
	}{
		{"new file", func(*testing.T, string) {}, "", false, nil, content, roundtrip.ValuesFileMode},
		{"existing file is replaced keeping its mode", writeExisting(readOnly), "", true, nil, content, readOnly},
		{"existing file is kept without replace", writeExisting(roundtrip.ValuesFileMode), "", false, atomicfile.ErrExists, existing, 0},
		{"symlink is kept", symlink(true), "", true, atomicfile.ErrSymlink, existing, 0},
		{"dangling symlink is kept", symlink(false), "", true, atomicfile.ErrSymlink, "", 0},
		{"missing directory", func(*testing.T, string) {}, "absent", false, fs.ErrNotExist, "", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.sub, "values.yaml")
			tc.setup(t, path)
			err := writeOutput(&bytes.Buffer{}, path, []byte(content), tc.replace)
			if (tc.wantErr == nil) != (err == nil) || !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			got, err := os.ReadFile(path)
			if tc.wantFile == "" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("read %q (err %v), want nothing at the path", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.wantFile {
				t.Errorf("file = %q, want %q", got, tc.wantFile)
			}
			if tc.wantMode == 0 {
				return
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != tc.wantMode {
				t.Errorf("mode = %v, want %v", info.Mode().Perm(), tc.wantMode)
			}
		})
	}
}

func TestWriteOutputStdout(t *testing.T) {
	var out bytes.Buffer
	if err := writeOutput(&out, stdoutPath, []byte("a: 1\n"), false); err != nil {
		t.Fatal(err)
	}
	if out.String() != "a: 1\n" {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestReplaceOutput(t *testing.T) {
	const (
		original = "# kept header comment\nglobal:\n  # kept comment\n  domain: old.example # kept line comment\nother: [1, 2]\n"
		edited   = "# kept header comment\nglobal:\n  # kept comment\n  domain: new.example # kept line comment\nother: [1, 2]\n"
		mode     = 0o600
	)
	errEdit := errors.New("edit failed")
	setDomain := func(doc *roundtrip.Document) error {
		return doc.Set(roundtrip.Path{roundtrip.Key("global"), roundtrip.Key("domain")}, "new.example")
	}
	failEdit := func(*roundtrip.Document) error { return errEdit }
	writeFile := func(t *testing.T, path string) {
		if err := os.WriteFile(path, []byte(original), mode); err != nil {
			t.Fatal(err)
		}
	}
	symlink := func(t *testing.T, path string) {
		target := filepath.Join(filepath.Dir(path), "target.yaml")
		writeFile(t, target)
		if err := os.Symlink(target, path); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	tests := []struct {
		name     string
		setup    func(t *testing.T, path string)
		edit     func(*roundtrip.Document) error
		wantErr  error
		wantFile string
	}{
		{"edit keeps untouched bytes", writeFile, setDomain, nil, edited},
		{"failing edit leaves the file", writeFile, failEdit, errEdit, original},
		{"symlink is refused", symlink, setDomain, atomicfile.ErrSymlink, original},
		{"missing file", func(*testing.T, string) {}, setDomain, fs.ErrNotExist, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "values.yaml")
			tc.setup(t, path)
			err := replaceOutput(path, tc.edit)
			if (tc.wantErr == nil) != (err == nil) || !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantFile != "" {
				got, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != tc.wantFile {
					t.Errorf("file = %q, want %q", got, tc.wantFile)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != mode {
					t.Errorf("mode = %v, want %v", info.Mode().Perm(), os.FileMode(mode))
				}
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") {
					t.Errorf("temp file %q left behind", e.Name())
				}
			}
		})
	}
}

// TestGenerateCertManagerModes pins that generate validates and checks a profile's Stage 4 cert-manager choice.
func TestGenerateCertManagerModes(t *testing.T) {
	const (
		acmeEmailRule    = "error   [rules] Stage 4 Infrastructure › ACME contact (infrastructure.certManager.acmeEmail)\n"
		ingressClassRule = "error   [rules] Stage 4 Infrastructure › Ingress class (infrastructure.certManager.ingressClass)\n"
		// selfsignedRule warns because validProfile targets production and the type defaults to selfsigned.
		selfsignedRule = "warning [rules] Stage 4 Infrastructure › Issuer (infrastructure.certManager.type)\n"
	)
	tests := []struct {
		name string
		// infrastructure is the profile's infrastructure block, in flow style.
		infrastructure string
		wantErr        error
		// wantMsg is a fragment of the error, wantStderr of stderr; wantAbsent must not be in stderr.
		wantMsg, wantStderr, wantAbsent string
	}{
		{name: "bundled", infrastructure: "{certManager: {mode: bundled}}", wantStderr: selfsignedRule},
		{name: "bundled prod answered",
			infrastructure: "{certManager: {mode: bundled, answers: {type: prod, acmeEmail: ops@fiware.org, ingressClass: traefik}}}"},
		{name: "cluster", infrastructure: "{certManager: {mode: cluster, answers: {issuer: letsencrypt}}}"},
		{name: "external", infrastructure: "{certManager: {mode: external, answers: {secret.keycloak: kc-tls}}}"},
		{name: "invalid mode", infrastructure: "{certManager: {mode: operator}}", wantMsg: "infrastructure.certManager: "},
		{name: "prod without ACME email", wantErr: errBlockingFindings, wantStderr: acmeEmailRule, wantAbsent: ingressClassRule,
			infrastructure: "{certManager: {mode: bundled, answers: {type: prod, ingressClass: traefik}}}"},
		{name: "prod without ingress class", wantErr: errBlockingFindings, wantStderr: ingressClassRule, wantAbsent: acmeEmailRule,
			infrastructure: "{certManager: {mode: bundled, answers: {type: prod, acmeEmail: ops@fiware.org}}}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeProfile(t, validProfile+"infrastructure: "+tc.infrastructure+"\n")
			_, stderr, err := executeSplit(t, "generate", "-p", path)
			if tc.wantMsg == "" && !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v; stderr %q", err, tc.wantErr, stderr)
			}
			if tc.wantMsg != "" && (err == nil || !strings.Contains(err.Error(), tc.wantMsg)) {
				t.Fatalf("error = %v, want the profile refused naming %q", err, tc.wantMsg)
			}
			if !strings.Contains(stderr, tc.wantStderr) || tc.wantStderr == "" && stderr != "" {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tc.wantStderr)
			}
			if tc.wantAbsent != "" && strings.Contains(stderr, tc.wantAbsent) {
				t.Errorf("stderr = %q, want no %q", stderr, tc.wantAbsent)
			}
		})
	}
}

// TestGenerateClusterWideOwner pins the CLI side of ADR 0041: without a scan only the declared shared cluster
// refuses, so a bundled operator, stored, defaulted by the chart or loaded, only ever warns.
func TestGenerateClusterWideOwner(t *testing.T) {
	const (
		unverified = "warning [rules] Stage 4 Infrastructure › %s (infrastructure.%s)\n"
		// operatorsFile is the k3s release that owns the operators; its unset choices are loaded bundled ones.
		operatorsFile = "../../../k3s/operators.yaml"
		shared        = "  sharedCluster: true\n"
	)
	operators, err := os.ReadFile(operatorsFile)
	if err != nil {
		t.Fatal(err)
	}
	depTitles := map[string]string{"certManager": "TLS certificates (cert-manager)", "mongo": "MongoDB", "postgres": "PostgreSQL"}
	sum := sha256.Sum256(operators)
	source := "source: {file: operators.yaml, root: \"\", sha256: " + hex.EncodeToString(sum[:]) + "}\n"
	sharedProfile := strings.Replace(validProfile, "  environment: production\n", "  environment: production\n"+shared, 1)
	refusedAll := "infrastructure: {certManager: {mode: cluster, source: refused}, postgres: {mode: cluster, source: refused}, " +
		"mongo: {mode: cluster, source: refused}}\n"
	tests := []struct {
		name    string
		profile string
		// operators writes k3s/operators.yaml next to the profile.
		operators bool
		wantDeps  []string
	}{
		{name: "bundled postgres", profile: sharedProfile + "infrastructure: {postgres: {mode: bundled}}\n", wantDeps: []string{"postgres"}},
		{name: "no choice, the chart default", profile: sharedProfile, wantDeps: []string{"postgres"}},
		{name: "not shared", profile: validProfile + "infrastructure: {postgres: {mode: bundled}}\n"},
		{name: "operators.yaml loaded", profile: sharedProfile + source, operators: true,
			wantDeps: []string{"certManager", "mongo", "postgres"}},
		{name: "operators.yaml loaded, stored refusals settled away", profile: sharedProfile + source + refusedAll, operators: true,
			wantDeps: []string{"certManager", "mongo", "postgres"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeProfile(t, tc.profile)
			if tc.operators {
				if err := os.WriteFile(filepath.Join(filepath.Dir(path), "operators.yaml"), operators, roundtrip.ValuesFileMode); err != nil {
					t.Fatal(err)
				}
			}
			_, stderr, err := executeSplit(t, "generate", "-p", path)
			if err != nil {
				t.Fatalf("error = %v; stderr %q", err, stderr)
			}
			if got := len(findingBlocks(stderr)); got != len(tc.wantDeps) {
				t.Errorf("stderr = %q, want %d warnings", stderr, len(tc.wantDeps))
			}
			for _, dep := range tc.wantDeps {
				if !strings.Contains(stderr, fmt.Sprintf(unverified, depTitles[dep], dep)) {
					t.Errorf("stderr = %q, want the unverified warning on %s", stderr, dep)
				}
			}
		})
	}
}

// TestGenerateWarnsOnSource renders a profile whose values file changed or went missing, as reopening it in the GUI does.
func TestGenerateWarnsOnSource(t *testing.T) {
	path := writeProfile(t, validProfile+"source: {file: values.yaml, root: \"\", sha256: "+strings.Repeat("0", sha256.Size*2)+"}\n")
	name := filepath.Join(filepath.Dir(path), "values.yaml")
	// The load error that follows " (" depends on the platform and the parser.
	notLoaded := fmt.Sprintf(strings.Split(sourceNotLoaded, " (%v)")[0], name)
	tests := []struct {
		name string
		// values is written as the profile's source file; nil leaves it missing.
		values []byte
		want   string
	}{
		{name: "changed", values: []byte("keycloak: {}\n"), want: fmt.Sprintf(sourceChanged, name)},
		{name: "missing", want: notLoaded},
		{name: "broken", values: []byte("keycloak: [\n"), want: notLoaded},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(name)
			if tc.values != nil {
				if err := os.WriteFile(name, tc.values, roundtrip.ValuesFileMode); err != nil {
					t.Fatal(err)
				}
			}
			_, stderr, err := executeSplit(t, "generate", "-p", path)
			if err != nil {
				t.Fatalf("error = %v; stderr %q", err, stderr)
			}
			if !strings.Contains(stderr, warningPrefix+tc.want) {
				t.Errorf("stderr = %q, want the warning %q", stderr, tc.want)
			}
		})
	}
}

// TestGenerateBlocksOnSchemaError: an invalid loaded override fails the chart schema and blocks generate (ADR 0047).
func TestGenerateBlocksOnSchemaError(t *testing.T) {
	trustAnchorProfile, err := os.ReadFile("testdata/trust-anchor.dscprofile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, profile, values, want string
	}{
		{"data-space-connector", validProfile, "identityhub:\n  autoscaling:\n    maxReplicas: many\n",
			"overrides.identityhub.autoscaling.maxReplicas"},
		{"trust-anchor unknown own key", string(trustAnchorProfile), "consentManagement:\n  smtp:\n    existingSecert: x\n",
			"overrides.consentManagement.smtp.existingSecert"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			values := []byte(tc.values)
			sum := sha256.Sum256(values)
			profile := strings.TrimRight(tc.profile, "\n") + "\n"
			path := writeProfile(t, profile+"source: {file: values.yaml, root: \"\", sha256: "+hex.EncodeToString(sum[:])+"}\n")
			if err := os.WriteFile(filepath.Join(filepath.Dir(path), "values.yaml"), values, roundtrip.ValuesFileMode); err != nil {
				t.Fatal(err)
			}
			_, stderr, err := executeSplit(t, "generate", "-p", path)
			if !errors.Is(err, errBlockingFindings) {
				t.Fatalf("error = %v, want %v; stderr %q", err, errBlockingFindings, stderr)
			}
			if !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr = %q, want an error at %s", stderr, tc.want)
			}
		})
	}
}

// TestGenerateLayers pins that generate runs the gate (ADR 0049): an error of any layer blocks, a warning does not,
// and each finding names its layer, an L3 one also its template and line.
func TestGenerateLayers(t *testing.T) {
	const (
		schemaValues = "identityhub:\n  autoscaling:\n    maxReplicas: many\n"
		// failValues makes the fixture chart's template fail; the DSC schema refuses the key too.
		failValues = "fail: \"yes\"\n"
	)
	fixtureChart := filepath.Join("..", "helmrender", "testdata", "data-space-connector")
	tests := []struct {
		name, values, chartDir string
		wantErr                error
		want                   []string
	}{
		{name: "no chart skips L3 with an info line", want: []string{renderSkippedPrefix}},
		{name: "a schema error blocks", values: schemaValues, wantErr: errBlockingFindings,
			want: []string{"error   [schema] Stage 7 Review › overrides.identityhub.autoscaling.maxReplicas\n"}},
		{name: "a template failure blocks with template and line", values: failValues, chartDir: fixtureChart,
			wantErr: errBlockingFindings,
			want: []string{"error   [render] Stage 7 Review\n", "  Template: data-space-connector/templates/configmap.yaml:8\n",
				"error   [schema] "}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			profile := validProfile
			if tc.values != "" {
				sum := sha256.Sum256([]byte(tc.values))
				profile = strings.TrimRight(validProfile, "\n") +
					"\nsource: {file: values.yaml, root: \"\", sha256: " + hex.EncodeToString(sum[:]) + "}\n"
			}
			path := writeProfile(t, profile)
			if tc.values != "" {
				if err := os.WriteFile(filepath.Join(filepath.Dir(path), "values.yaml"), []byte(tc.values), roundtrip.ValuesFileMode); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"generate", "-p", path}
			if tc.chartDir != "" {
				args = append(args, "--"+flagChartDir, tc.chartDir)
			}
			_, stderr, err := executeRaw(t, args...)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v; stderr %q", err, tc.wantErr, stderr)
			}
			for _, w := range tc.want {
				if !strings.Contains(stderr, w) {
					t.Errorf("stderr = %q, want %q", stderr, w)
				}
			}
		})
	}
}

// TestPrintFinding pins the block generate and validate print per finding (golden): the heading labels the field from
// the bundle, falling back to its id, and every detail line is left out when its part is empty.
func TestPrintFinding(t *testing.T) {
	const (
		template = "c/templates/a.yaml"
		doc      = "doc/x.md#y"
	)
	shipped, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	b := shipped[slices.IndexFunc(shipped, func(b model.Bundle) bool { return b.Version == dscVersion })]
	tests := []struct {
		name string
		f    check.Finding
		want string
	}{
		{name: "rule finding on a foundation",
			f: check.Finding{Severity: model.SeverityWarning, Layer: model.LayerRules, Stage: model.StageFoundations,
				Field: "answers.host.marketplace", Message: "M.", Consequence: "C.", Doc: doc},
			want: "warning [rules] Stage 3 Foundations › Marketplace host (answers.host.marketplace)\n  M.\n  Consequence: C.\n" +
				"  Read more: " + doc + "\n"},
		{name: "schema finding attributed to an answer",
			f: check.Finding{Severity: model.SeverityError, Layer: model.LayerSchema, Stage: model.StageFoundations,
				Field: "answers.host.marketplace", Message: "M.", Consequence: "C.", Doc: doc, Path: "a.host", PathLine: 7},
			want: "error   [schema] Stage 3 Foundations › Marketplace host (answers.host.marketplace)\n  M.\n  Consequence: C.\n" +
				"  Key: a.host (line 7)\n  Read more: " + doc + "\n"},
		{name: "unattributed schema finding names the override and its line",
			f: check.Finding{Severity: model.SeverityError, Layer: model.LayerSchema, Stage: model.StageReview,
				Field: "overrides.a.b", Message: "M.", Path: "a.b", PathLine: 3},
			want: "error   [schema] Stage 7 Review › overrides.a.b\n  M.\n  Key: a.b (line 3)\n"},
		{name: "render finding with template and line",
			f: check.Finding{Severity: model.SeverityError, Layer: model.LayerRender, Stage: model.StageReview,
				Message: "M.", Template: template, Line: 8},
			want: "error   [render] Stage 7 Review\n  M.\n  Template: " + template + ":8\n"},
		{name: "a template without a line prints no :0",
			f:    check.Finding{Severity: model.SeverityInfo, Layer: model.LayerRender, Stage: model.StageReview, Template: template},
			want: "info    [render] Stage 7 Review\n  Template: " + template + "\n"},
		{name: "a dependency's mode is labelled with its title",
			f:    check.Finding{Severity: model.SeverityError, Layer: model.LayerRules, Stage: model.StageInfrastructure, Field: "infrastructure.mongo"},
			want: "error   [rules] Stage 4 Infrastructure › MongoDB (infrastructure.mongo)\n"},
		{name: "a feature is labelled with its title",
			f:    check.Finding{Severity: model.SeverityError, Layer: model.LayerRules, Stage: model.StageFeatures, Field: "features.market.local"},
			want: "error   [rules] Stage 5 Features › Local marketplace (features.market.local)\n"},
		{name: "the release name is labelled as on Target",
			f:    check.Finding{Severity: model.SeverityError, Layer: model.LayerRules, Stage: model.StageTarget, Field: model.FieldTargetReleaseName},
			want: "error   [rules] Stage 1 Target › Release name (" + model.FieldTargetReleaseName + ")\n"},
		{name: "the chart version is labelled as on Target",
			f:    check.Finding{Severity: model.SeverityWarning, Layer: model.LayerRender, Stage: model.StageTarget, Field: model.FieldTargetChartVersion},
			want: "warning [render] Stage 1 Target › Chart version (" + model.FieldTargetChartVersion + ")\n"},
		{name: "a multi-line message stays indented",
			f:    check.Finding{Severity: model.SeverityError, Layer: model.LayerRender, Stage: model.StageReview, Message: "one\ntwo"},
			want: "error   [render] Stage 7 Review\n  one\n  two\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			printFinding(&out, b, model.Bundle{}, tc.f)
			if out.String() != tc.want {
				t.Errorf("printFinding =\n%s\nwant\n%s", out.String(), tc.want)
			}
		})
	}
}
