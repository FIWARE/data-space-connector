package export

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/FIWARE/data-space-connector/config-tool/internal/atomicfile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/version"
)

// NewInput is the Input both front ends write for saved, the profile as saved, at profilePath ("" while unsaved), so
// the CLI and the server cannot drift (ADR 0051 § 4). tree is the render of saved's settled form over layer.
func NewInput(b, cat model.Bundle, saved profile.Profile, profilePath string, tree render.Tree, layer overrides.Layer) Input {
	var name string
	if profilePath != "" {
		name = filepath.Base(profilePath)
	}
	return Input{Bundle: b, Catalogue: cat, Profile: saved, ProfileName: name, Tree: tree, Layer: layer,
		ToolVersion: version.Version}
}

// Write writes data to path atomically: a new file gets roundtrip.ValuesFileMode, and with replace an existing one
// keeps its own mode. A symlink is refused, and a failed write leaves path as it was.
func Write(path string, data []byte, replace bool) error {
	return atomicfile.Write(path, data, roundtrip.ValuesFileMode, replace)
}

// Existing reports whether the output file exists; a symlink or a non-regular file is refused untouched.
func Existing(path string) (bool, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	case info.Mode()&fs.ModeSymlink != 0:
		return false, fmt.Errorf("%s: %w", path, atomicfile.ErrSymlink)
	case !info.Mode().IsRegular():
		return false, fmt.Errorf("%s: %w", path, atomicfile.ErrNotRegular)
	}
	return true, nil
}

// Repoints reports whether writing output repoints p, the profile at profilePath, at it: output is p's source, or p
// has none and output sits in the profile's directory (ADR 0051 § 6).
func Repoints(profilePath string, p profile.Profile, output string) bool {
	return IsSource(profilePath, p, output) || p.Source == nil && SameFile(filepath.Dir(profilePath), filepath.Dir(output))
}

// IsSource reports whether file is the source of p, the profile at profilePath.
func IsSource(profilePath string, p profile.Profile, file string) bool {
	return p.Source != nil && SameFile(filepath.Join(filepath.Dir(profilePath), p.Source.File), file)
}

// SameFile reports whether a and b name one file: the same file when both exist, else the same absolute path.
func SameFile(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(fa, fb)
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	return errA == nil && errB == nil && absA == absB
}
