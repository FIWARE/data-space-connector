package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/atomicfile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/export"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/recent"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Notes returned next to a saved, opened or listed profile (ADR 0025).
const (
	noteNotNext        = "overrides will not be restored on reopen: %s is not next to the profile"
	noteDiffers        = "overrides will not be restored on reopen: %s differs from the loaded one"
	noteNeighbourError = "overrides may not be restored on reopen: %s cannot be read: %v"
	noteSourceMissing  = "overrides not restored: %s is not next to the profile; saving again drops the reference to it"
	noteSourceBroken   = "overrides not restored: %s cannot be loaded (%v); saving again drops the reference to it"
	noteSourceChanged  = "overrides restored from %s, which has changed since the profile was saved"
	noteRecentReset    = "the recent list was corrupt and has been reset"
	noteRecentFailed   = "the recent list was not updated: %v"
	noteRecentRead     = "the recent list cannot be read: %v"
	noteWrittenKept    = "table elements of %s: only the stored evidence was kept, because the profile cannot be rendered: %v"
	noteWrittenNoModel = "table elements of %s: no evidence was recorded, because no model %s %s is shipped"
	noteHandOverrides  = "%d hand-made overrides live only in this session until the values file is written"
	noteNoRecent       = "the recent list is not available: no user config directory (set " + recent.ConfigHomeEnv + ")"
)

var (
	errPathNotAbsolute = errors.New("profile path must be absolute")
	errSourceMismatch  = errors.New("sourceSha256 does not match the loaded values file; load it again")
)

// saveRequest is the body of PUT /api/profile. Profile.Model is only read while the chart version is empty.
type saveRequest struct {
	Path      string          `json:"path"`
	Overwrite bool            `json:"overwrite"`
	Profile   profile.Profile `json:"profile"`
	// SourceSHA256 names the load the UI holds; empty saves no source, whatever the server holds.
	SourceSHA256 string `json:"sourceSha256"`
}

type openRequest struct {
	Path string `json:"path"`
}

// profileResponse answers save and open; Report is set when open restored the source.
type profileResponse struct {
	Path    string          `json:"path"`
	Profile profile.Profile `json:"profile"`
	Report  *load.Report    `json:"report,omitempty"`
	Notes   []string        `json:"notes"`
	// HeldAnswers are the cleared answers open did not seed back, because an edited run keeps their keys (ADR 0051 § 8).
	HeldAnswers []string `json:"heldAnswers,omitempty"`
}

type recentResponse struct {
	Entries    []recent.Entry `json:"entries"`
	DefaultDir string         `json:"defaultDir"`
	// DefaultName is Save's default profile name for the releaseName query parameter (ADR 0052 § 1).
	DefaultName string   `json:"defaultName"`
	Notes       []string `json:"notes"`
}

// queryReleaseName is the target release name GET /api/profile/recent derives defaultName from.
const queryReleaseName = "releaseName"

// handleSaveProfile writes the profile to the requested path (ADR 0025 §2, §3, §5).
func (s *Server) handleSaveProfile(w http.ResponseWriter, r *http.Request) {
	var req saveRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid request: "+err.Error(), "")
		return
	}
	path, err := checkProfilePath(req.Path)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	p := req.Profile
	res, ok := s.prepareProfile(w, bundles, &p, req.SourceSHA256)
	if !ok {
		return
	}
	err = profile.WriteFile(path, p, req.Overwrite)
	switch {
	case errors.Is(err, atomicfile.ErrExists):
		writeError(w, http.StatusConflict, err.Error(), "")
		return
	case errors.Is(err, atomicfile.ErrSymlink), errors.Is(err, atomicfile.ErrNotRegular):
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("directory %s does not exist", filepath.Dir(path)), "")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	notes := []string{}
	if res != nil && len(res.Hand) > 0 {
		notes = append(notes, fmt.Sprintf(noteHandOverrides, len(res.Hand)))
	}
	if p.Source != nil {
		if note := neighbourNote(filepath.Dir(path), p.Source); note != "" {
			notes = append(notes, note)
		}
	}
	notes = append(notes, s.addRecent(path, p)...)
	writeJSON(w, profileResponse{Path: path, Profile: p, Notes: notes})
}

// handleOpenProfile reads a profile and restores its source as the loaded slot, or clears the slot.
func (s *Server) handleOpenProfile(w http.ResponseWriter, r *http.Request) {
	var req openRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid request: "+err.Error(), "")
		return
	}
	path, err := checkProfilePath(req.Path)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, err.Error(), "")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	p, err := profile.Unmarshal(data)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("%s: %v", path, err), "")
		return
	}
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	if errs := p.Validate(bundles); len(errs) > 0 {
		writeFieldErrors(w, errs)
		return
	}
	p = profile.Normalize(p)
	notes := append([]string{}, p.RevisionNotes(bundles)...)
	// Validate guarantees the bundle is shipped and not newer than this build's revision.
	bundle := findBundle(bundles, p.Model.Chart, p.Model.Version)
	res, note := restoreSource(filepath.Dir(path), p.Source, bundles, bundle)
	if note != "" {
		notes = append(notes, note)
	}
	var report *load.Report
	var written []profile.WrittenElement
	var generated []profile.GeneratedRun
	var held []string
	if res != nil {
		report = &res.Report
		generated = p.Source.Generated
		opened := render.OpenAnswers(*bundle, p, res)
		p.Answers, held = opened.Answers, opened.HeldAnswers
		var note string
		written, note = attachWritten(bundles, &p, res)
		p.Source.Written = written
		if note != "" {
			notes = append(notes, note)
		}
	}
	layer, err := loadedLayer(bundles, res, generated, written)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	s.loadMu.Lock()
	s.layer, s.written, s.generated = layer, written, generated
	s.resetRender()
	s.loadMu.Unlock()
	resp := profileResponse{Path: path, Profile: p, Report: report, HeldAnswers: held}
	resp.Notes = append(notes, s.addRecent(path, p)...)
	writeJSON(w, resp)
}

// handleRecentProfiles lists the recent profiles; a failing store is a note, never an error status.
func (s *Server) handleRecentProfiles(w http.ResponseWriter, r *http.Request) {
	resp := recentResponse{Entries: []recent.Entry{}, Notes: []string{},
		DefaultName: export.DefaultProfileName(r.URL.Query().Get(queryReleaseName))}
	if s.recent == nil {
		resp.Notes = append(resp.Notes, noteNoRecent)
	} else if entries, err := s.recent.List(); err != nil {
		resp.Notes = append(resp.Notes, fmt.Sprintf(noteRecentRead, err))
	} else if entries != nil {
		resp.Entries = entries
	}
	resp.DefaultDir = defaultDir(resp.Entries)
	writeJSON(w, resp)
}

// checkProfilePath refuses a relative path or one without profile.FileSuffix and returns it cleaned.
func checkProfilePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%q: %w", path, errPathNotAbsolute)
	}
	path = filepath.Clean(path)
	if !strings.HasSuffix(path, profile.FileSuffix) {
		return "", fmt.Errorf("%s: %w", path, profile.ErrSuffix)
	}
	return path, nil
}

func findBundle(bundles []model.Bundle, chart, version string) *model.Bundle {
	i := slices.IndexFunc(bundles, func(b model.Bundle) bool { return b.Chart == chart && b.Version == version })
	if i < 0 {
		return nil
	}
	return &bundles[i]
}

// prepareProfile sets the fields a save owns (ADR 0025 §5) and validates p, as save and preset share it.
// It returns the loaded slot sha names, or writes the refusal and returns false.
func (s *Server) prepareProfile(w http.ResponseWriter, bundles []model.Bundle, p *profile.Profile, sha string) (*load.Result, bool) {
	*p = profile.Prepare(bundles, *p)
	sl, err := s.slot(sha)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return nil, false
	}
	res := sl.res
	p.Source = nil
	if res != nil && sha != "" {
		p.Source = &profile.Source{File: res.Report.Source, Root: res.Root.String(), SHA256: sha, Written: sl.written,
			Generated: sl.generated}
	}
	if errs := p.Validate(bundles); len(errs) > 0 {
		writeFieldErrors(w, errs)
		return nil, false
	}
	return res, true
}

// slotState is what slot returns: the overrides a render reads and, for the loaded file, its evidence and run records.
type slotState struct {
	res       *load.Result
	written   []profile.WrittenElement
	generated []profile.GeneratedRun
}

// slot returns the overrides a render reads and the loaded file's evidence and run records when sha names the loaded
// file. An empty sha names no file (ADR 0025 §2), so it returns the session's hand edits of a layer without one, or
// nothing.
func (s *Server) slot(sha string) (slotState, error) {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	return s.slotLocked(sha)
}

// slotLocked is slot for a caller that holds loadMu.
func (s *Server) slotLocked(sha string) (slotState, error) {
	switch {
	case sha != "" && s.loadedSHA() != sha:
		return slotState{}, errSourceMismatch
	case sha != "":
		return slotState{res: s.layer.Result(), written: slices.Clone(s.written),
			generated: slices.Clone(s.generated)}, nil
	case s.layer == nil || s.layer.Report() != nil || len(s.layer.Hand()) == 0:
		return slotState{}, nil
	}
	res := s.layer.Result()
	res.Report.Chart = s.handChart
	return slotState{res: res}, nil
}

// loadedSHA is the SHA-256 of the file the layer holds; "" without one. The caller holds loadMu.
func (s *Server) loadedSHA() string {
	if s.layer == nil || s.layer.Report() == nil {
		return ""
	}
	return s.layer.Report().SHA256
}

// loadedLayer is the overrides layer of res, guarded by its bundle's override guard; nil for a nil res. It retires
// under generated, the file's run records, and written, its table evidence, so every session path (render, Expert,
// Review's list) composes alike.
func loadedLayer(bundles []model.Bundle, res *load.Result, generated []profile.GeneratedRun,
	written []profile.WrittenElement) (*overrides.Layer, error) {
	if res == nil {
		return nil, nil
	}
	b := findBundle(bundles, res.Report.Chart, res.Report.ChartVersion)
	var guard model.Guard
	if b != nil {
		guard = b.Guard()
	}
	l, err := overrides.FromLoad(res, guard)
	if err != nil {
		return nil, err
	}
	if b != nil {
		l = l.Retiring(*b, generated, written)
	}
	return &l, nil
}

// attachWritten is the evidence of attaching res to p (ADR 0046, Decision 3): p's stored entries still in the file plus
// the elements equal to p's attach render. Nil without p or for another chart. When p cannot be rendered only the
// stored entries still in the file are kept, and the note says why; an unshipped model records none, with a note.
func attachWritten(bundles []model.Bundle, p *profile.Profile, res *load.Result) ([]profile.WrittenElement, string) {
	if p == nil || res == nil || p.Model.Chart != res.Report.Chart {
		return nil, ""
	}
	b := findBundle(bundles, p.Model.Chart, p.Model.Version)
	if b == nil {
		return nil, fmt.Sprintf(noteWrittenNoModel, res.Report.Source, p.Model.Chart, p.Model.Version)
	}
	cat, err := p.FeatureCatalogue(bundles)
	if err == nil {
		var written []profile.WrittenElement
		if written, err = render.Written(*b, *p, cat, res); err == nil {
			return written, ""
		}
	}
	var prior []profile.WrittenElement
	if p.Source != nil {
		prior = p.Source.Written
	}
	return render.Held(*b, res, prior), fmt.Sprintf(noteWrittenKept, res.Report.Source, err)
}

// neighbourNote says why reopening a profile in dir will not restore src, or "" when it will.
func neighbourNote(dir string, src *profile.Source) string {
	data, err := os.ReadFile(filepath.Join(dir, src.File))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf(noteNotNext, src.File)
	case err != nil:
		return fmt.Sprintf(noteNeighbourError, src.File, err)
	case digest(data) != src.SHA256:
		return fmt.Sprintf(noteDiffers, src.File)
	}
	return ""
}

// restoreSource re-loads src from dir against the profile's bundle and recorded root. A nil result
// means there is no overrides layer; the note says why when src was set.
func restoreSource(dir string, src *profile.Source, bundles []model.Bundle, bundle *model.Bundle) (*load.Result, string) {
	if src == nil {
		return nil, ""
	}
	data, err := os.ReadFile(filepath.Join(dir, src.File))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Sprintf(noteSourceMissing, src.File)
	}
	if err != nil {
		return nil, fmt.Sprintf(noteSourceBroken, src.File, err)
	}
	root, err := roundtrip.ParsePath(src.Root)
	if err != nil {
		return nil, fmt.Sprintf(noteSourceBroken, src.File, err)
	}
	res, err := load.Load(data, src.File, bundles, load.Options{Root: &root, Bundle: bundle})
	if err != nil {
		return nil, fmt.Sprintf(noteSourceBroken, src.File, err)
	}
	if res.Report.SHA256 != src.SHA256 {
		return res, fmt.Sprintf(noteSourceChanged, src.File)
	}
	return res, ""
}

// addRecent records path in the recent list and returns the notes its failure gives.
func (s *Server) addRecent(path string, p profile.Profile) []string {
	if s.recent == nil {
		return []string{noteNoRecent}
	}
	err := s.recent.Add(recent.Entry{Path: path, ChartVersion: p.Model.Version, Role: p.Role})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, recent.ErrReset):
		return []string{noteRecentReset}
	default:
		return []string{fmt.Sprintf(noteRecentFailed, err)}
	}
}

// defaultDir is where the UI proposes to save: the newest entry's directory, else the home
// directory, else the working directory, which for a GUI launcher is often / (ADR 0025 §3).
func defaultDir(entries []recent.Entry) string {
	if len(entries) > 0 {
		return filepath.Dir(entries[0].Path)
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	wd, _ := os.Getwd()
	return wd
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
