package server

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/prerequisites"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// prerequisitesRequest is the body of POST /api/prerequisites; Scan is the UI's last cluster.Result, absent or
// null when there was none (ADR 0028 keeps the scan session state).
type prerequisitesRequest struct {
	Profile profile.Profile `json:"profile"`
	Scan    json.RawMessage `json:"scan"`
}

// prerequisitesResponse lists the missing cluster-wide prerequisites; never null.
type prerequisitesResponse struct {
	Prerequisites []prerequisites.Prerequisite `json:"prerequisites"`
}

// handlePrerequisites lists the prerequisites the profile needs but the scan did not find. It only computes:
// no kube client, no command and no outbound call.
func (s *Server) handlePrerequisites(w http.ResponseWriter, r *http.Request) {
	var req prerequisitesRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid prerequisites request: "+err.Error(), "")
		return
	}
	scan, err := decodeScan(req.Scan)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid scan: "+err.Error(), "")
		return
	}
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	p := req.Profile
	if _, ok := s.prepareProfile(w, bundles, &p, ""); !ok {
		return
	}
	// prepareProfile validated p, so its bundle is shipped.
	b := findBundle(bundles, p.Model.Chart, p.Model.Version)
	cat, err := p.FeatureCatalogue(bundles)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	writeJSON(w, prerequisitesResponse{Prerequisites: prerequisites.Missing(*b, cat, p, scan)})
}

// decodeScan reads raw strictly, as the UI echoes the server's own scan; nil when raw is absent or null.
func decodeScan(raw json.RawMessage) (*cluster.Result, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var scan cluster.Result
	if err := dec.Decode(&scan); err != nil {
		return nil, err
	}
	return &scan, nil
}
