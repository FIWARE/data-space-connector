package export

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/nextsteps"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// Names and modes of the bundle tests' files.
const (
	bundleValues   = "values.yaml"
	bundleProfile  = "provider" + profile.FileSuffix
	otherProfile   = "other" + profile.FileSuffix
	keptMode       = fs.FileMode(0o600)
	newContent     = "new\n"
	oldContent     = "old\n"
	sourceFileName = "my-values.yaml"
)

// existing is a file a bundle test lays out before writing.
type existing struct {
	name string
	mode fs.FileMode
}

// dirFile is one file of a snapshot.
type dirFile struct {
	data string
	mode fs.FileMode
}

// layout writes each existing file with oldContent and its mode into a new directory.
func layout(t *testing.T, files []existing) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		path := filepath.Join(dir, f.name)
		if err := os.WriteFile(path, []byte(oldContent), f.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, f.mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// snapshot reads every file in dir with its bytes and mode.
func snapshot(t *testing.T, dir string) map[string]dirFile {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]dirFile{}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		m[e.Name()] = dirFile{data: string(readFile(t, filepath.Join(dir, e.Name()))), mode: info.Mode().Perm()}
	}
	return m
}

// bundleFiles is the three files of a bundle in dir, in the ADR 0052 § 4 order; replace names the session's own.
func bundleFiles(dir string, replace ...string) []BundleFile {
	files := []BundleFile{
		{Kind: KindNextSteps, Path: filepath.Join(dir, nextsteps.FileName)},
		{Kind: KindValues, Path: filepath.Join(dir, bundleValues)},
		{Kind: KindProfile, Path: filepath.Join(dir, bundleProfile)},
	}
	for i := range files {
		files[i].Data = []byte(newContent)
		files[i].Replace = slices.Contains(replace, filepath.Base(files[i].Path))
	}
	return files
}

func TestWriteBundle(t *testing.T) {
	all := []string{nextsteps.FileName, bundleValues, bundleProfile}
	tests := []struct {
		name      string
		existing  []existing
		replace   []string
		overwrite bool
		// wantActions maps a written file to its action; nil means the write is refused.
		wantActions map[string]string
		wantValues  bool
		wantForeign []string
	}{
		{name: "all new",
			wantActions: map[string]string{nextsteps.FileName: ActionCreated, bundleValues: ActionCreated, bundleProfile: ActionCreated}},
		{name: "all replaced", existing: []existing{{nextsteps.FileName, keptMode}, {bundleValues, keptMode}, {bundleProfile, keptMode}},
			replace:     all,
			wantActions: map[string]string{nextsteps.FileName: ActionReplaced, bundleValues: ActionReplaced, bundleProfile: ActionReplaced}},
		{name: "a mix", existing: []existing{{bundleValues, keptMode}}, replace: all,
			wantActions: map[string]string{nextsteps.FileName: ActionCreated, bundleValues: ActionReplaced, bundleProfile: ActionCreated}},
		{name: "foreign profile and next steps without overwrite",
			existing:    []existing{{nextsteps.FileName, keptMode}, {bundleProfile, keptMode}},
			wantForeign: []string{nextsteps.FileName, bundleProfile}},
		{name: "foreign profile and next steps with overwrite", overwrite: true,
			existing:    []existing{{nextsteps.FileName, keptMode}, {bundleProfile, keptMode}},
			wantActions: map[string]string{nextsteps.FileName: ActionReplaced, bundleValues: ActionCreated, bundleProfile: ActionReplaced}},
		{name: "foreign values without overwrite", existing: []existing{{bundleValues, keptMode}}, wantValues: true},
		{name: "foreign values with overwrite", existing: []existing{{bundleValues, keptMode}}, overwrite: true, wantValues: true},
		{name: "foreign values beside foreign next steps", overwrite: true,
			existing: []existing{{nextsteps.FileName, keptMode}, {bundleValues, keptMode}}, wantValues: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := layout(t, tc.existing)
			before := snapshot(t, dir)
			got, err := WriteBundle(bundleFiles(dir, tc.replace...), tc.overwrite)
			if tc.wantActions == nil {
				assertRefused(t, err, dir, tc.wantValues, tc.wantForeign)
				if after := snapshot(t, dir); !reflect.DeepEqual(after, before) {
					t.Errorf("a refused write changed the directory:\n%v\nwant\n%v", after, before)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var want []Written
			for _, f := range bundleFiles(dir) {
				want = append(want, Written{Kind: f.Kind, Path: f.Path, Action: tc.wantActions[filepath.Base(f.Path)]})
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("written = %+v, want %+v", got, want)
			}
			after := snapshot(t, dir)
			for _, w := range got {
				name := filepath.Base(w.Path)
				wantMode := newFileMode(w.Kind)
				if w.Action == ActionReplaced {
					wantMode = before[name].mode
				}
				if f := after[name]; f.data != newContent || runtime.GOOS != "windows" && f.mode != wantMode {
					t.Errorf("%s = %q mode %v, want %q mode %v", name, f.data, f.mode, newContent, wantMode)
				}
			}
		})
	}
}

// assertRefused checks err is the ValuesExistsError for the values file, or the BundleExistsError naming foreign.
func assertRefused(t *testing.T, err error, dir string, values bool, foreign []string) {
	t.Helper()
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("err = %v, want fs.ErrExist", err)
	}
	if values {
		var ve *ValuesExistsError
		if !errors.As(err, &ve) || ve.Path != filepath.Join(dir, bundleValues) {
			t.Errorf("err = %#v, want a ValuesExistsError for %s", err, bundleValues)
		}
		return
	}
	var be *BundleExistsError
	if !errors.As(err, &be) {
		t.Fatalf("err = %#v, want a BundleExistsError", err)
	}
	var want []string
	for _, name := range foreign {
		want = append(want, filepath.Join(dir, name))
	}
	if !slices.Equal(be.Paths, want) {
		t.Errorf("paths = %q, want %q", be.Paths, want)
	}
}

func TestWriteBundleRefusesTargets(t *testing.T) {
	t.Run("symlink", func(t *testing.T) {
		dir := layout(t, []existing{{otherProfile, keptMode}})
		if err := os.Symlink(filepath.Join(dir, otherProfile), filepath.Join(dir, bundleProfile)); err != nil {
			t.Skip("no symlinks:", err)
		}
		before := snapshot(t, dir)
		if _, err := WriteBundle(bundleFiles(dir, bundleProfile), true); err == nil {
			t.Fatal("a symlink target was written")
		}
		if after := snapshot(t, dir); !reflect.DeepEqual(after, before) {
			t.Errorf("directory changed:\n%v\nwant\n%v", after, before)
		}
	})
	t.Run("missing directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "missing")
		if _, err := WriteBundle(bundleFiles(dir), false); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("err = %v, want fs.ErrNotExist", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the directory was created: %v", err)
		}
	})
}

func TestWriteBundleRollsBack(t *testing.T) {
	errInjected := errors.New("injected write failure")
	layouts := map[string][]existing{
		"values replaced, others created": {{bundleValues, keptMode}},
		"values created, others replaced": {{nextsteps.FileName, keptMode}, {bundleProfile, fs.FileMode(0o640)}},
	}
	const files = 3
	for name, ex := range layouts {
		for failAt := 1; failAt <= files; failAt++ {
			t.Run(fmt.Sprintf("%s, failing at file %d", name, failAt), func(t *testing.T) {
				dir := layout(t, ex)
				before := snapshot(t, dir)
				restore := FailWriteAt(failAt, errInjected)
				defer restore()
				written, err := WriteBundle(bundleFiles(dir, nextsteps.FileName, bundleValues, bundleProfile), false)
				if !errors.Is(err, errInjected) || written != nil {
					t.Fatalf("WriteBundle failing at file %d = %v, %v; want the injected error", failAt, written, err)
				}
				if after := snapshot(t, dir); !reflect.DeepEqual(after, before) {
					t.Errorf("failing at file %d left\n%v\nwant\n%v", failAt, after, before)
				}
			})
		}
	}
}

func TestOwnNextSteps(t *testing.T) {
	tests := []struct {
		name        string
		content     string // "" means no file
		profileName string // "" means bundleProfile
		profileOwn  bool
		want        bool
	}{
		{name: "marker naming the profile", content: nextsteps.Marker(bundleProfile) + "\n# Next steps\n", profileOwn: true, want: true},
		{name: "marker with CRLF", content: nextsteps.Marker(bundleProfile) + "\r\n", profileOwn: true, want: true},
		{name: "marker only, no newline", content: nextsteps.Marker(bundleProfile), profileOwn: true, want: true},
		{name: "no marker", content: "# Next steps\n", profileOwn: true},
		{name: "marker naming another profile", content: nextsteps.Marker(otherProfile) + "\n", profileOwn: true},
		{name: "marker on a later line", content: "# Notes\n" + nextsteps.Marker(bundleProfile) + "\n", profileOwn: true},
		{name: "marker beside a foreign profile", content: nextsteps.Marker(bundleProfile) + "\n"},
		{name: "marker naming a missing profile, no session profile path",
			content: nextsteps.Marker(DefaultProfileName("")) + "\n", profileName: DefaultProfileName("")},
		{name: "no file", profileOwn: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), nextsteps.FileName)
			if tc.content != "" {
				if err := os.WriteFile(path, []byte(tc.content), keptMode); err != nil {
					t.Fatal(err)
				}
			}
			name := tc.profileName
			if name == "" {
				name = bundleProfile
			}
			got, err := OwnNextSteps(path, name, tc.profileOwn)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("OwnNextSteps = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBundleNames(t *testing.T) {
	const session = "/home/me/dsc/" + bundleProfile
	withSource := func(file, release string) profile.Profile {
		p := profile.Profile{Target: profile.Target{ReleaseName: release}}
		if file != "" {
			p.Source = &profile.Source{File: file}
		}
		return p
	}
	tests := []struct {
		name       string
		session    string
		p          profile.Profile
		wantValues string
		wantProf   string
	}{
		{name: "source not named values.yaml", session: session, p: withSource(sourceFileName, ""), wantValues: sourceFileName, wantProf: bundleProfile},
		{name: "no source", session: session, p: withSource("", ""), wantValues: DefaultValuesName, wantProf: bundleProfile},
		{name: "session profile wins over the release name", session: session, p: withSource("", "dsc"),
			wantValues: DefaultValuesName, wantProf: bundleProfile},
		{name: "unsaved with a release name", p: withSource(sourceFileName, "dsc"), wantValues: sourceFileName, wantProf: "dsc" + profile.FileSuffix},
		{name: "unsaved without a release name", p: withSource("", ""), wantValues: DefaultValuesName, wantProf: "connector" + profile.FileSuffix},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			values, prof := BundleNames(tc.session, tc.p)
			if values != tc.wantValues || prof != tc.wantProf {
				t.Errorf("BundleNames = %q, %q; want %q, %q", values, prof, tc.wantValues, tc.wantProf)
			}
		})
	}
}

func TestBundleProfile(t *testing.T) {
	e := providerEnv(t)
	saved := readProfile(t, providerProfile)
	src := readFile(t, providerValues)
	out, _ := e.generate(t, saved, src)
	got := BundleProfile(e.shipped, saved, out, filepath.Join(t.TempDir(), sourceFileName))

	want := profile.Prepare(e.shipped, saved)
	s := out.Source
	s.File = sourceFileName
	want.Source = &s
	gotBytes, err := profile.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	wantBytes, err := profile.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(wantBytes) {
		t.Errorf("BundleProfile bytes differ from Prepare's:\n%s", lineDiff(wantBytes, gotBytes))
	}
	wantModel := profile.ModelRef{Chart: e.b.Chart, Version: e.b.Version, Revision: e.b.Revision}
	if got.Model != wantModel || got.Target.ChartVersion != e.b.Version {
		t.Errorf("model = %+v, chartVersion = %q; want %+v, %q", got.Model, got.Target.ChartVersion, wantModel, e.b.Version)
	}
}
