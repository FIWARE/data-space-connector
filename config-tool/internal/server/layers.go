package server

import (
	"net/http"

	"github.com/FIWARE/data-space-connector/config-tool/internal/gate"
	"github.com/FIWARE/data-space-connector/config-tool/internal/helmrender"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
)

// Option configures a Server at New.
type Option func(*Server)

// WithChartDir makes L3 render dir; without it L3 renders charts/<chart> above the working directory, if any.
func WithChartDir(dir string) Option {
	return func(s *Server) { s.chartDir = helmrender.Finder(dir) }
}

// handleValidateLayers runs the gate (ADR 0049) over the render request: L1 schema, L2 rules and L3 helm render, each
// independently. The layers' state is read under loadMu; the render runs after releasing it, bounded by
// gate.RenderTimeout, so a slow chart never blocks other requests.
func (s *Server) handleValidateLayers(w http.ResponseWriter, r *http.Request) {
	var req renderRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid validate request: "+err.Error(), "")
		return
	}
	scan, err := decodeScan(req.Scan)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid scan: "+err.Error(), "")
		return
	}
	pr, ok := s.prepareRender(w, req)
	if !ok {
		return
	}
	s.loadMu.Lock()
	st, ok := s.settleLocked(w, req.SourceSHA256, pr)
	s.loadMu.Unlock()
	if !ok {
		return
	}
	writeJSON(w, gate.Validate(r.Context(), gate.Input{
		Bundle: *st.b, Profile: st.p, Options: st.opts, Tree: st.tree, Layer: st.layer,
		Env:   ownership.Env{Scan: scan, Reconfigure: req.Reconfigure},
		Chart: st.chart, ChartDir: s.chartDir(st.b.Chart),
	}))
}
