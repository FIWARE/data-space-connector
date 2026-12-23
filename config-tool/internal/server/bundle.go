package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/atomicfile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/export"
	"github.com/FIWARE/data-space-connector/config-tool/internal/nextsteps"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
	"github.com/FIWARE/data-space-connector/config-tool/internal/version"
)

const (
	// reasonBundleExists marks the 409 a confirmed retry with overwrite resolves, so the UI offers Replace only for it.
	reasonBundleExists = "bundle-exists"
	// noteSavedAs follows a bundle written outside the session profile's directory (ADR 0052 § 2).
	noteSavedAs = "%s and its values are unchanged; the profile in use is now %s, beside the values written"
	// notesSeparator joins the notes of one bundle write into the response's note.
	notesSeparator = "; "
)

var (
	errOneTarget            = errors.New("give exactly one of output and dir")
	errBundleDirNotAbsolute = errors.New("bundle directory must be absolute")
	errNotDir               = errors.New("is not a directory")
)

// bundleNamesBody is export.BundleNames for the UI, so the naming rule lives only in Go (ADR 0052 § 1).
type bundleNamesBody struct {
	Values    string `json:"values"`
	Profile   string `json:"profile"`
	NextSteps string `json:"nextSteps"`
}

// newBundleNames names the bundle of p, the prepared profile, saved at sessionProfile ("" while unsaved).
func newBundleNames(sessionProfile string, p profile.Profile) bundleNamesBody {
	values, prof := export.BundleNames(sessionProfile, p)
	return bundleNamesBody{Values: values, Profile: prof, NextSteps: nextsteps.FileName}
}

// writtenFile is one export.Written as the response reports it.
type writtenFile struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Action string `json:"action"`
}

// bundleExistsBody is the bundle-exists 409: every existing file overwrite would replace.
type bundleExistsBody struct {
	errorBody
	Paths []string `json:"paths"`
}

// bundlePaths checks req's dir and profile path and returns them cleaned; profilePath stays "" while unsaved.
func bundlePaths(req generateRequest) (dir, profilePath string, err error) {
	if !filepath.IsAbs(req.Dir) {
		return "", "", fmt.Errorf("%q: %w", req.Dir, errBundleDirNotAbsolute)
	}
	if req.ProfilePath != "" {
		if profilePath, err = checkProfilePath(req.ProfilePath); err != nil {
			return "", "", err
		}
	}
	return filepath.Clean(req.Dir), profilePath, nil
}

// writeBundleLocked writes the export bundle into dir, all or nothing, and makes its profile and values the
// session's profile and loaded slot (ADR 0052 § 2-§ 4). session is the session's profile path, "" while unsaved.
// Everything that can fail runs before the write, so the disk and the session never disagree. The caller holds loadMu.
func (s *Server) writeBundleLocked(w http.ResponseWriter, r *http.Request, req generateRequest, scan *cluster.Result,
	pr preparedRender, st settledRender, dir, session string) {
	if info, err := os.Stat(dir); err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("directory %s: %v", dir, err), "")
		return
	} else if !info.IsDir() {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("directory %s: %v", dir, errNotDir), "")
		return
	}
	valuesName, profileName := export.BundleNames(session, st.saved)
	valuesPath, profilePath := filepath.Join(dir, valuesName), filepath.Join(dir, profileName)
	nextPath := filepath.Join(dir, nextsteps.FileName)
	valuesExists, ok := checkOutput(w, valuesPath, session, st.saved, req.SourceSHA256)
	if !ok {
		return
	}
	if valuesExists && st.foreignLayer {
		writeError(w, http.StatusConflict, fmt.Sprintf("%s: %v", valuesPath, errSourceForeign), "")
		return
	}
	profileExists, err := export.Existing(profilePath)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	ownProfile := session != "" && export.SameFile(session, profilePath)
	// Without a session profile nothing in dir is the session's, so no NEXT_STEPS.md is its own (ADR 0052 § 3).
	ownNext, err := export.OwnNextSteps(nextPath, profileName, session != "" && (ownProfile || !profileExists))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	// Refuse foreign files before the gate's render, so a confirmed Replace costs one render, not two.
	// WriteBundle checks again, for files that appear meanwhile.
	if !req.Overwrite {
		foreign, err := foreignBundleFiles(profilePath, profileExists && !ownProfile, nextPath, ownNext)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
			return
		}
		if len(foreign) > 0 {
			writeBundleExists(w, &export.BundleExistsError{Paths: foreign})
			return
		}
	}
	res, ok := s.gateLocked(w, r, st, scan, req.Reconfigure)
	if !ok {
		return
	}
	out, err := st.generate(profilePath)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	values, err := validate.Coalesced(st.chart, out.Bytes, st.layer.Root())
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	next, err := nextsteps.Render(nextsteps.Input{Bundle: *st.b, Catalogue: st.cat, Profile: st.p,
		ProfileName: profilePath, ValuesFile: valuesPath, Values: values, Scan: scan, ToolVersion: version.Version})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	// L3 may run for seconds: re-check right before the write, so an editor's save meanwhile is refused, not replaced.
	if valuesExists && !sourceUnchanged(w, valuesPath, req.SourceSHA256) {
		return
	}
	p := export.BundleProfile(pr.bundles, st.saved, out, valuesPath)
	layer, sha, err := buildSlot(pr.bundles, *st.b, *p.Source, out.Bytes)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	data, err := profile.Marshal(p)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	written, err := export.WriteBundle([]export.BundleFile{
		{Kind: export.KindNextSteps, Path: nextPath, Data: next, Replace: ownNext},
		{Kind: export.KindValues, Path: valuesPath, Data: out.Bytes, Replace: valuesExists},
		{Kind: export.KindProfile, Path: profilePath, Data: data, Replace: ownProfile},
	}, req.Overwrite)
	if err != nil {
		writeBundleError(w, err, session)
		return
	}
	// Only steps that cannot fail remain, so the session follows the disk.
	s.layer, s.written, s.generated = layer, p.Source.Written, p.Source.Generated
	s.resetRender()
	var notes []string
	if session != "" && !ownProfile {
		notes = append(notes, fmt.Sprintf(noteSavedAs, session, profilePath))
	}
	notes = append(notes, s.addRecent(profilePath, p)...)
	resp := generateResponse{Path: valuesPath, Retired: retiredPaths(out), Findings: nonNil(res.Findings),
		ProfileUpdated: true, SourceSHA256: sha, Profile: &p, Note: strings.Join(notes, notesSeparator),
		Files: make([]writtenFile, 0, len(written)), ProfilePath: profilePath}
	for _, f := range written {
		resp.Files = append(resp.Files, writtenFile{Kind: f.Kind, Path: f.Path, Action: f.Action})
	}
	writeJSON(w, resp)
}

// writeBundleError answers a refused or failed export.WriteBundle; session is "" while unsaved.
func writeBundleError(w http.ResponseWriter, err error, session string) {
	var foreignValues *export.ValuesExistsError
	var foreign *export.BundleExistsError
	switch {
	case errors.As(err, &foreignValues) && session == "":
		writeError(w, http.StatusConflict, fmt.Sprintf("%s: %v", foreignValues.Path, errUnsavedExisting), "")
	case errors.As(err, &foreignValues):
		writeOutputExists(w, foreignValues.Path)
	case errors.As(err, &foreign):
		writeBundleExists(w, foreign)
	// WriteBundle's errors name the failing file or directory themselves.
	case errors.Is(err, atomicfile.ErrSymlink), errors.Is(err, atomicfile.ErrNotRegular), errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
	default:
		writeError(w, http.StatusInternalServerError, err.Error(), "")
	}
}

// writeBundleExists answers the bundle-exists 409, which a confirmed retry with overwrite resolves.
func writeBundleExists(w http.ResponseWriter, foreign *export.BundleExistsError) {
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(bundleExistsBody{
		errorBody: errorBody{Error: foreign.Error(), Reason: reasonBundleExists}, Paths: foreign.Paths})
}

// foreignBundleFiles lists the existing files overwrite would have to replace, in WriteBundle's order.
func foreignBundleFiles(profilePath string, foreignProfile bool, nextPath string, ownNext bool) ([]string, error) {
	var foreign []string
	if !ownNext {
		exists, err := export.Existing(nextPath)
		if err != nil {
			return nil, err
		}
		if exists {
			foreign = append(foreign, nextPath)
		}
	}
	if foreignProfile {
		foreign = append(foreign, profilePath)
	}
	return foreign, nil
}
