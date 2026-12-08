package server

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/detect"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	queryContext   = "context"
	queryRelease   = "release"
	queryNamespace = "namespace"
	// queryScanID is the client's nonce, echoed by the scan's WebSocket events.
	queryScanID = "id"
	// maxScanIDLength bounds the nonce; a UUID fits.
	maxScanIDLength = 64
	// maxContextLength bounds a kube context name; kubeconfig names have no limit, so this is the DNS-1123 subdomain one.
	maxContextLength = 253
	// scanRequestTimeout bounds a whole scan request, the reachability check and the probes included.
	scanRequestTimeout = 30 * time.Second
	eventScanProbe     = "scanProbe"
	eventScanDone      = "scanDone"
)

var scanIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// clusterClientsFunc builds the read-only clients for a context; Server.clusterClients holds it.
type clusterClientsFunc func(kubeconfig, context string) (cluster.Clients, error)

// scanResponse is a scan plus the suggestions it gives; it holds names, versions, booleans and fixed texts only.
type scanResponse struct {
	Reachable bool             `json:"reachable"`
	Reason    cluster.Category `json:"reason,omitempty"`
	// ReasonText is the fixed message of Reason, never client-go's error text.
	ReasonText  string                       `json:"reasonText,omitempty"`
	Context     string                       `json:"context"`
	Probes      []cluster.ProbeResult        `json:"probes"`
	Suggestions map[string]detect.Suggestion `json:"suggestions"`
}

type scanProbeEvent struct {
	ID     string         `json:"id"`
	Probe  string         `json:"probe"`
	Status cluster.Status `json:"status"`
}

type scanDoneEvent struct {
	ID string `json:"id"`
}

// handleScan scans the queried context read-only and suggests Stage 4 modes. A kubeconfig that cannot be used and an
// unreachable cluster are normal outcomes: 200 with reachable false.
func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, kubeContext, release, namespace := q.Get(queryScanID), q.Get(queryContext), q.Get(queryRelease), q.Get(queryNamespace)
	if msg := checkScanQuery(id, kubeContext, release, namespace); msg != "" {
		writeError(w, http.StatusBadRequest, msg, "")
		return
	}
	bundles, err := model.Versions(s.models)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "")
		return
	}
	b, ok := queriedBundleIn(w, r, bundles)
	if !ok {
		return
	}

	result := cluster.Result{Reason: cluster.Unconfigured, Probes: []cluster.ProbeResult{}}
	if clients, err := s.clusterClients(q.Get(queryKubeconfig), kubeContext); err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), scanRequestTimeout)
		defer cancel()
		result = cluster.Scan(ctx, clients, cluster.ScanOptions{
			ReleaseCharts: chartNames(bundles), Release: release, Namespace: namespace,
			OnProbe: func(p cluster.ProbeResult) {
				s.progress.Publish(Event{Type: eventScanProbe, Payload: scanProbeEvent{ID: id, Probe: p.ID, Status: p.Status}})
			},
		})
	}
	s.progress.Publish(Event{Type: eventScanDone, Payload: scanDoneEvent{ID: id}})

	body := scanResponse{
		Reachable: result.Reachable, Reason: result.Reason, Context: kubeContext,
		Probes: result.Probes, Suggestions: detect.Suggest(&b, result),
	}
	if result.Reason != "" {
		body.ReasonText = result.Reason.Message()
	}
	writeJSON(w, body)
}

// checkScanQuery returns why the scan parameters are refused, or "". Release and namespace follow profile.Target,
// except that both may be empty: Stage 1's names-free lookup, which marks nothing as the target's own (ADR 0041).
func checkScanQuery(id, kubeContext, release, namespace string) string {
	switch {
	case len(id) > maxScanIDLength || !scanIDPattern.MatchString(id):
		return fmt.Sprintf("%s must be 1 to %d letters, digits or '-'", queryScanID, maxScanIDLength)
	case kubeContext == "" || len(kubeContext) > maxContextLength:
		return fmt.Sprintf("%s must be 1 to %d characters", queryContext, maxContextLength)
	case release == "" && namespace == "":
		return ""
	}
	params := map[string]string{profile.FieldReleaseName: queryRelease, profile.FieldNamespace: queryNamespace}
	for _, e := range (profile.Target{ReleaseName: release, Namespace: namespace}).Validate() {
		if param, ok := params[e.Field]; ok {
			return param + " " + e.Message
		}
	}
	return ""
}

// chartNames are the charts the tool has bundles for, the only ones whose releases a scan reports.
func chartNames(bundles []model.Bundle) []string {
	charts := model.Charts(bundles)
	names := make([]string, 0, len(charts))
	for _, c := range charts {
		names = append(names, c.Name)
	}
	return names
}
