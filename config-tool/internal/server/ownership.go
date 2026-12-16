package server

import (
	"encoding/json"
	"net/http"

	"github.com/FIWARE/data-space-connector/config-tool/internal/detect"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// ownershipRequest is the body of POST /api/ownership; SourceSHA256 names the loaded slot as on render, and Scan is
// the UI's last cluster.Result or names-free lookup, absent or null when there was none (ADR 0038, ADR 0041).
type ownershipRequest struct {
	Profile      profile.Profile `json:"profile"`
	SourceSHA256 string          `json:"sourceSha256"`
	Scan         json.RawMessage `json:"scan,omitempty"`
}

// ownershipResponse is the ownership judgement of a profile; it holds names, versions and codes only, and every
// list and map is non-null. FreeTarget is null when the target is already free or nothing can be suggested.
type ownershipResponse struct {
	OtherReleases []ownership.Release          `json:"otherReleases"`
	Refusals      map[string]ownership.Refusal `json:"refusals"`
	Suggestions   map[string]detect.Suggestion `json:"suggestions"`
	LoadedBundled []string                     `json:"loadedBundled"`
	Collisions    []ownership.TargetCollision  `json:"collisions"`
	FreeTarget    *ownership.Suggestion        `json:"freeTarget"`
}

// handleOwnership judges which cluster-wide dependencies the profile's release may bundle, how its target collides
// with the scanned releases and which names are free. It only computes; the scan is not retained.
func (s *Server) handleOwnership(w http.ResponseWriter, r *http.Request) {
	var req ownershipRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, bodyErrorStatus(err), "invalid ownership request: "+err.Error(), "")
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
	res, ok := s.prepareProfile(w, bundles, &p, req.SourceSHA256)
	if !ok {
		return
	}
	// prepareProfile validated p, so its bundle is shipped.
	b := findBundle(bundles, p.Model.Chart, p.Model.Version)
	cat, err := p.FeatureCatalogue(bundles)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	opts := render.Options{Overrides: overridesFor(res, b.Chart), Catalogue: cat}
	tree, err := render.Render(*b, ownership.Settle(*b, p, opts.Overrides), opts)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	v := render.NewValues(tree, opts.Overrides)
	postgresCluster := ownership.PostgresCluster(b.Chart, v)
	// Suggest sees the unsettled profile, so a stored suggestion that Settle drops comes back as ActionClear.
	body := ownershipResponse{
		OtherReleases: nonNil(ownership.OtherReleases(scan, p.Target)),
		Refusals:      ownership.Refusals(*b, p, scan),
		Suggestions:   ownership.Suggest(b, p, scan, v),
		LoadedBundled: []string{},
		Collisions:    nonNil(ownership.Collisions(scan, p.Target, postgresCluster)),
	}
	for _, d := range b.Infrastructure {
		if mode, origin := ownership.EffectiveMode(d, p, nil, v); d.ClusterWide && mode == model.ModeBundled && origin == ownership.OriginLoaded {
			body.LoadedBundled = append(body.LoadedBundled, d.ID)
		}
	}
	if free, ok := ownership.FreeTarget(*b, p, scan, postgresCluster); ok {
		body.FreeTarget = &free
	}
	writeJSON(w, body)
}

// nonNil is s, or an empty slice for nil, so the response never holds null lists.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// nonNilMap is m, or an empty map when m is nil, so it encodes as {} instead of null.
func nonNilMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}
