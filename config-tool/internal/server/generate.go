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
	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/export"
	"github.com/FIWARE/data-space-connector/config-tool/internal/gate"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Notes of a generate that leaves the profile alone (ADR 0051 § 6), worded as the CLI's stderr lines.
const (
	noteSourceStays   = "%s not updated: its source stays %s"
	noteNoSourceStays = "%s not updated: it keeps no source, as %s is not in its directory"
	noteUnsavedOutput = "the profile is not saved, so nothing records %s as its source"
	// noteProfileFailed follows a write whose values landed but whose profile repoint failed: the loaded slot is stale.
	noteProfileFailed = "%s was written, but %s could not be updated (%v); load %s again before the next generate"
	// reasonOutputExists marks the one 409 that opening the output resolves, so the UI offers Open only for it.
	reasonOutputExists = "output-exists"
)

var (
	errOutputNotAbsolute = errors.New("output path must be absolute")
	errOutputIsProfile   = errors.New("output is a profile, not a values file")
	errOutputExists      = errors.New("output exists and is not the loaded values file; choose another path or load it first")
	errUnsavedExisting   = errors.New("output exists; save the profile before writing onto an existing file")
	errSourceChanged     = errors.New("the loaded values file changed on disk since it was loaded; load it again")
	errSourceForeign     = errors.New("the loaded values file belongs to another chart than the profile; load it again for " +
		"its own chart or choose another path")
	errBlocking = errors.New("the configuration has errors; nothing was written")
)

// generateRequest is the body of POST /api/generate: the render request plus the absolute path to write.
type generateRequest struct {
	renderRequest
	Output string `json:"output"`
}

// generateResponse says what POST /api/generate wrote and whether it repointed the profile (ADR 0051 § 6).
type generateResponse struct {
	Path string `json:"path"`
	// Retired are the owned keys the write deleted, as file paths.
	Retired []string `json:"retired"`
	// Findings are the gate's non-blocking findings, retire-kept warnings included.
	Findings       []check.Finding `json:"findings"`
	ProfileUpdated bool            `json:"profileUpdated"`
	// SourceSHA256 and Profile are the new loaded slot and the profile as written; set only when ProfileUpdated.
	SourceSHA256 string           `json:"sourceSha256,omitempty"`
	Profile      *profile.Profile `json:"profile,omitempty"`
	// Note names the source that stays when the profile was left alone.
	Note string `json:"note,omitempty"`
}

// generateRefusal answers a blocked generate with the findings that block it.
type generateRefusal struct {
	Error    string          `json:"error"`
	Findings []check.Finding `json:"findings"`
}

// handleGenerate runs the gate, writes the values file atomically and, when ADR 0051 § 6 allows it, repoints the
// profile and the loaded slot at it. loadMu is held throughout, L3 included, so nothing edits the layer between the
// gate and the write; gate.RenderTimeout bounds the wait.
func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req generateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid generate request: "+err.Error(), "")
		return
	}
	output, profilePath, err := generatePaths(req)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	scan, err := decodeScan(req.Scan)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid scan: "+err.Error(), "")
		return
	}
	pr, ok := s.prepareRender(w, req.renderRequest)
	if !ok {
		return
	}
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	st, ok := s.settleLocked(w, req.SourceSHA256, pr)
	if !ok {
		return
	}
	exists, ok := checkOutput(w, output, profilePath, st.saved, req.SourceSHA256)
	if !ok {
		return
	}
	if exists && st.foreignLayer {
		// The render composed over an empty layer, so writing would replace every key of the loaded file (ADR 0051 § 1).
		writeError(w, http.StatusConflict, fmt.Sprintf("%s: %v", output, errSourceForeign), "")
		return
	}
	res := gate.Validate(r.Context(), gate.Input{
		Bundle: *st.b, Profile: st.p, Options: st.opts, Tree: st.tree, Layer: st.layer,
		Env:   ownership.Env{Scan: scan, Reconfigure: req.Reconfigure},
		Chart: st.chart, ChartDir: s.chartDir(st.b.Chart),
	})
	if res.Blocking {
		w.Header().Set(headerContentType, contentTypeJSON)
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(generateRefusal{Error: errBlocking.Error(), Findings: res.Findings})
		return
	}
	out, err := st.generate(profilePath)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	// L3 may run for seconds: re-check right before the write, so an editor's save meanwhile is refused, not replaced.
	if exists && !sourceUnchanged(w, output, req.SourceSHA256) {
		return
	}
	if !writeValues(w, output, out.Bytes, exists) {
		return
	}
	resp := generateResponse{Path: output, Retired: make([]string, 0, len(out.Retired)), Findings: nonNil(res.Findings)}
	for _, p := range out.Retired {
		resp.Retired = append(resp.Retired, p.String())
	}
	saved := st.saved
	switch {
	case profilePath != "" && export.Repoints(profilePath, saved, output):
		if err := s.repointLocked(pr.bundles, *st.b, profilePath, saved, output, out, &resp); err != nil {
			resp.Note = fmt.Sprintf(noteProfileFailed, filepath.Base(output), filepath.Base(profilePath), err,
				filepath.Base(output))
		}
	case profilePath == "":
		resp.Note = fmt.Sprintf(noteUnsavedOutput, filepath.Base(output))
	case saved.Source != nil:
		resp.Note = fmt.Sprintf(noteSourceStays, filepath.Base(profilePath), saved.Source.File)
	default:
		resp.Note = fmt.Sprintf(noteNoSourceStays, filepath.Base(profilePath), output)
	}
	writeJSON(w, resp)
}

// generatePaths checks req's output and profile paths and returns them cleaned; profilePath stays "" while unsaved.
func generatePaths(req generateRequest) (output, profilePath string, err error) {
	if !filepath.IsAbs(req.Output) {
		return "", "", fmt.Errorf("%q: %w", req.Output, errOutputNotAbsolute)
	}
	output = filepath.Clean(req.Output)
	if req.ProfilePath != "" {
		if profilePath, err = checkProfilePath(req.ProfilePath); err != nil {
			return "", "", err
		}
	}
	if strings.HasSuffix(output, profile.FileSuffix) || profilePath != "" && export.SameFile(profilePath, output) {
		return "", "", fmt.Errorf("%s: %w", output, errOutputIsProfile)
	}
	return output, profilePath, nil
}

// checkOutput refuses with 409 an existing output that is not saved's loaded source, and one sourceUnchanged refuses;
// false after writing the refusal. It reports whether output exists.
func checkOutput(w http.ResponseWriter, output, profilePath string, saved profile.Profile, sha string) (bool, bool) {
	exists, err := export.Existing(output)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return false, false
	}
	if !exists {
		return false, true
	}
	if profilePath == "" {
		writeError(w, http.StatusConflict, fmt.Sprintf("%s: %v", output, errUnsavedExisting), "")
		return false, false
	}
	if !export.IsSource(profilePath, saved, output) {
		writeOutputExists(w, output)
		return false, false
	}
	return true, sourceUnchanged(w, output, sha)
}

// sourceUnchanged refuses with 409 an output whose bytes on disk are no longer sha; false after writing the refusal.
func sourceUnchanged(w http.ResponseWriter, output, sha string) bool {
	data, err := os.ReadFile(output)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return false
	}
	if digest(data) != sha {
		writeError(w, http.StatusConflict, fmt.Sprintf("%s: %v", output, errSourceChanged), "")
		return false
	}
	return true
}

// writeValues writes data to output atomically, replacing it only when it existed; false after writing the refusal.
func writeValues(w http.ResponseWriter, output string, data []byte, exists bool) bool {
	err := export.Write(output, data, exists)
	switch {
	case err == nil:
		return true
	case errors.Is(err, atomicfile.ErrExists):
		writeOutputExists(w, output)
	case errors.Is(err, atomicfile.ErrSymlink), errors.Is(err, atomicfile.ErrNotRegular):
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("directory %s does not exist", filepath.Dir(output)), "")
	default:
		writeError(w, http.StatusInternalServerError, err.Error(), "")
	}
	return false
}

// repointLocked writes saved at profilePath with its source pointed at output, as out records the write, and makes
// the written file the loaded slot with its run records and table evidence. On error the values file is already
// written but the profile and the loaded slot are untouched, so the caller reports it as a note. The caller holds loadMu.
func (s *Server) repointLocked(bundles []model.Bundle, b model.Bundle, profilePath string, saved profile.Profile,
	output string, out export.Output, resp *generateResponse) error {
	src := out.Source
	src.File = filepath.Base(output)
	root, err := roundtrip.ParsePath(src.Root)
	if err != nil {
		return err
	}
	res, err := load.Load(out.Bytes, src.File, bundles, load.Options{Root: &root, Bundle: &b})
	if err != nil {
		return err
	}
	layer, err := loadedLayer(bundles, res, src.Generated, src.Written)
	if err != nil {
		return err
	}
	p := export.BundleProfile(bundles, saved, out, output)
	if err := profile.WriteFile(profilePath, p, true); err != nil {
		return err
	}
	s.layer, s.written, s.generated = layer, src.Written, src.Generated
	s.resetRender()
	resp.ProfileUpdated, resp.SourceSHA256, resp.Profile = true, res.Report.SHA256, &p
	return nil
}

// writeOutputExists refuses with 409 an output that is another existing file, tagged reasonOutputExists.
func writeOutputExists(w http.ResponseWriter, output string) {
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(errorBody{Error: fmt.Sprintf("%s: %v", output, errOutputExists), Reason: reasonOutputExists})
}
