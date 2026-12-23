package export

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/atomicfile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/nextsteps"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Kinds of the files in an export bundle, as its report names them (ADR 0052 § 1).
const (
	KindValues    = "values"
	KindProfile   = "profile"
	KindNextSteps = "nextSteps"
)

// Actions a Written reports.
const (
	ActionCreated  = "created"
	ActionReplaced = "replaced"
)

// DefaultValuesName names the values file of a bundle whose profile has no source.
const DefaultValuesName = "values.yaml"

// defaultProfileBase names Save's default profile when the target has no release name.
const defaultProfileBase = "connector"

// writeFile writes one bundle file; tests swap it to fail at a chosen file.
var writeFile = atomicfile.Write

// DefaultProfileName is Save's default profile file name: the release name, else "connector", plus the suffix.
func DefaultProfileName(releaseName string) string {
	if releaseName == "" {
		releaseName = defaultProfileBase
	}
	return releaseName + profile.FileSuffix
}

// BundleNames returns the base names of a bundle's values file and profile (ADR 0052 § 1). sessionProfile is the
// session's profile path ("" while unsaved); p's source, set by the caller, names the values file.
func BundleNames(sessionProfile string, p profile.Profile) (values, prof string) {
	values = DefaultValuesName
	if p.Source != nil && p.Source.File != "" {
		values = filepath.Base(p.Source.File)
	}
	if sessionProfile != "" {
		return values, filepath.Base(sessionProfile)
	}
	return values, DefaultProfileName(p.Target.ReleaseName)
}

// OwnNextSteps reports whether the NEXT_STEPS.md at path belongs to the bundle of profileName (ADR 0052 § 3): its
// first line is that profile's marker and profileOwn holds. A missing file is not own; a read failure is the error.
func OwnNextSteps(path, profileName string, profileOwn bool) (bool, error) {
	if !profileOwn {
		return false, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	first, _, _ := bytes.Cut(data, []byte("\n"))
	return string(bytes.TrimSuffix(first, []byte("\r"))) == nextsteps.Marker(profileName), nil
}

// BundleFile is one file of a bundle. Replace marks a file the session owns (the loaded source, its own profile, its
// own NEXT_STEPS.md), which is replaced without overwrite.
type BundleFile struct {
	Kind, Path string
	Data       []byte
	Replace    bool
}

// Written reports one file WriteBundle wrote.
type Written struct {
	Kind, Path, Action string
}

// ValuesExistsError refuses an existing values file that is not the session's to replace; overwrite does not lift it.
type ValuesExistsError struct{ Path string }

// Error names the refused file.
func (e *ValuesExistsError) Error() string {
	return e.Path + ": a values file exists that is not the loaded source"
}

// Unwrap makes the error an fs.ErrExist.
func (e *ValuesExistsError) Unwrap() error { return fs.ErrExist }

// BundleExistsError lists every existing profile or NEXT_STEPS.md the bundle would replace without overwrite.
type BundleExistsError struct{ Paths []string }

// Error names every refused file.
func (e *BundleExistsError) Error() string {
	return "files exist: " + strings.Join(e.Paths, ", ")
}

// Unwrap makes the error an fs.ErrExist.
func (e *BundleExistsError) Unwrap() error { return fs.ErrExist }

// target is a checked BundleFile with what rollback needs: whether it existed, and its bytes then.
type target struct {
	BundleFile
	exists bool
	prior  []byte
}

// WriteBundle writes files atomically in the given order, all or nothing (ADR 0052 § 3-§ 4). Every target is checked
// first. A failure removes the files created and restores the replaced ones from the bytes read during the check.
func WriteBundle(files []BundleFile, overwrite bool) ([]Written, error) {
	targets, err := checkBundle(files, overwrite)
	if err != nil {
		return nil, err
	}
	written := make([]Written, 0, len(targets))
	for i, t := range targets {
		if err := writeFile(t.Path, t.Data, newFileMode(t.Kind), t.exists); err != nil {
			if errors.Is(err, atomicfile.ErrExists) {
				err = existsError(t.BundleFile)
			}
			return nil, errors.Join(err, rollback(targets[:i]))
		}
		action := ActionCreated
		if t.exists {
			action = ActionReplaced
		}
		written = append(written, Written{Kind: t.Kind, Path: t.Path, Action: action})
	}
	return written, nil
}

// checkBundle checks every file before anything is written: its directory, symlink, regular file and the
// replace rules, and reads each existing file for rollback.
func checkBundle(files []BundleFile, overwrite bool) ([]target, error) {
	targets := make([]target, 0, len(files))
	var foreign []string
	for _, f := range files {
		dir := filepath.Dir(f.Path)
		if info, err := os.Stat(dir); err != nil {
			return nil, fmt.Errorf("directory %s: %w", dir, err)
		} else if !info.IsDir() {
			return nil, fmt.Errorf("directory %s: %w", dir, atomicfile.ErrNotRegular)
		}
		exists, err := Existing(f.Path)
		if err != nil {
			return nil, err
		}
		t := target{BundleFile: f, exists: exists}
		if exists {
			if !f.Replace {
				if f.Kind == KindValues {
					return nil, &ValuesExistsError{Path: f.Path}
				}
				foreign = append(foreign, f.Path)
			}
			if t.prior, err = os.ReadFile(f.Path); err != nil {
				return nil, err
			}
		}
		targets = append(targets, t)
	}
	if len(foreign) > 0 && !overwrite {
		return nil, &BundleExistsError{Paths: foreign}
	}
	return targets, nil
}

// existsError is the typed refusal for f, found to exist only when it was written.
func existsError(f BundleFile) error {
	if f.Kind == KindValues {
		return &ValuesExistsError{Path: f.Path}
	}
	return &BundleExistsError{Paths: []string{f.Path}}
}

// rollback undoes the writes of done, last first: created files are removed, replaced ones get their bytes back.
func rollback(done []target) error {
	var errs []error
	for i := len(done) - 1; i >= 0; i-- {
		t := done[i]
		if t.exists {
			// Not writeFile: the restore must not hit the failure a test injected.
			errs = append(errs, atomicfile.Write(t.Path, t.prior, newFileMode(t.Kind), true))
		} else if err := os.Remove(t.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// newFileMode is the mode a new file of kind gets; a replaced file keeps its own.
func newFileMode(kind string) fs.FileMode {
	if kind == KindProfile {
		return profile.FileMode
	}
	return roundtrip.ValuesFileMode
}

// BundleProfile is the profile file a write records (ADR 0052 § 5): saved shaped by profile.Prepare, with its source
// out.Source named after valuesFile. The values-only repoint and the bundle both write it, so their bytes agree.
func BundleProfile(bundles []model.Bundle, saved profile.Profile, out Output, valuesFile string) profile.Profile {
	p := profile.Prepare(bundles, saved)
	src := out.Source
	src.File = filepath.Base(valuesFile)
	p.Source = &src
	return p
}
