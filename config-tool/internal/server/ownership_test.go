package server

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/detect"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	pathOwnership  = "/api/ownership"
	operatorsFile  = "../../../k3s/operators.yaml"
	trustAnchorRel = "trust-anchor"
	// seededName is the free-name seed of a target without role: the chart name.
	seededName = cluster.ChartConnector
)

// clusterWideDeps are the bundle's cluster-wide dependencies, sorted.
var clusterWideDeps = []string{certManager, "mongo", "otelOperator", postgresDepID}

// releasesScan is a reachable scan whose releases probe found rs.
func releasesScan(rs ...cluster.Finding) *cluster.Result {
	return &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{{
		ID: model.ProbeReleases, Status: cluster.StatusFound, Items: rs,
	}}}
}

// releaseFinding is a deployed release; postgresCluster is whether it renders the CR postgres.
func releaseFinding(name, namespace, chart string, postgresCluster bool) cluster.Finding {
	return cluster.Finding{Kind: cluster.KindRelease, Name: name, Namespace: namespace, Detail: chart,
		Version: latestChart, State: "deployed", PostgresCluster: postgresCluster}
}

func TestOwnershipEndpoint(t *testing.T) {
	base := domainProfile(renderDomain)
	declared := base
	declared.Target.SharedCluster = true
	unnamed := base
	unnamed.Target.Namespace, unnamed.Target.ReleaseName = "", ""
	withRole := base
	withRole.Role = model.RoleProvider
	external := base
	external.Infrastructure = map[string]profile.InfraChoice{postgresDepID: {Mode: modeExternal}}
	tgt := base.Target
	other := releaseFinding(otherRelease, otherRelease, cluster.ChartConnector, true)
	free := func(ns, name string) *ownership.Suggestion {
		return &ownership.Suggestion{Namespace: ns, ReleaseName: name}
	}
	tests := []struct {
		name           string
		profile        profile.Profile
		scan           *cluster.Result
		wantOthers     []string
		wantRefused    []string
		wantReason     ownership.Reason
		wantCollisions []ownership.Collision
		wantFreeTarget *ownership.Suggestion
	}{
		{name: "no scan", profile: base},
		// Pins only that a valid role resolves its catalogue (ownership asserts 200); no output reads a feature switch.
		{name: "role chosen", profile: withRole},
		{name: "other release", profile: base, scan: releasesScan(other), wantOthers: []string{otherRelease},
			wantRefused: clusterWideDeps, wantReason: ownership.ReasonOtherRelease},
		{name: "declared", profile: declared, wantRefused: clusterWideDeps, wantReason: ownership.ReasonDeclared},
		{name: "collision in another namespace", profile: base,
			scan:       releasesScan(releaseFinding(tgt.ReleaseName, otherRelease, cluster.ChartConnector, true)),
			wantOthers: []string{tgt.ReleaseName}, wantRefused: clusterWideDeps, wantReason: ownership.ReasonOtherRelease,
			wantCollisions: []ownership.Collision{ownership.CollisionOtherNamespace},
			wantFreeTarget: free(tgt.Namespace, tgt.ReleaseName+"-2")},
		{name: "default connector beside a Trust Anchor", profile: base,
			scan:       releasesScan(releaseFinding(trustAnchorRel, tgt.Namespace, cluster.ChartTrustAnchor, true)),
			wantOthers: []string{trustAnchorRel}, wantRefused: clusterWideDeps, wantReason: ownership.ReasonOtherRelease,
			wantCollisions: []ownership.Collision{ownership.CollisionNamespaceTaken},
			wantFreeTarget: free(tgt.Namespace+"-2", tgt.ReleaseName)},
		{name: "external Postgres beside a Trust Anchor", profile: external,
			scan:       releasesScan(releaseFinding(trustAnchorRel, tgt.Namespace, cluster.ChartTrustAnchor, true)),
			wantOthers: []string{trustAnchorRel}, wantRefused: clusterWideDeps, wantReason: ownership.ReasonOtherRelease},
		{name: "same release", profile: base,
			scan:           releasesScan(releaseFinding(tgt.ReleaseName, tgt.Namespace, cluster.ChartConnector, true)),
			wantCollisions: []ownership.Collision{ownership.CollisionSameRelease},
			wantFreeTarget: free(tgt.Namespace+"-2", tgt.ReleaseName+"-2")},
		{name: "empty names", profile: unnamed, scan: releasesScan(other), wantOthers: []string{otherRelease},
			wantRefused: clusterWideDeps, wantReason: ownership.ReasonOtherRelease,
			wantFreeTarget: free(seededName, seededName)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			got := ps.ownership(map[string]any{"profile": tc.profile, "scan": tc.scan})
			var others []string
			for _, r := range got.OtherReleases {
				others = append(others, r.Name)
			}
			if !slices.Equal(others, tc.wantOthers) {
				t.Errorf("other releases = %v, want %v", others, tc.wantOthers)
			}
			if refused := slices.Sorted(maps.Keys(got.Refusals)); !slices.Equal(refused, tc.wantRefused) {
				t.Errorf("refused = %v, want %v", refused, tc.wantRefused)
			}
			for dep, r := range got.Refusals {
				if !slices.Contains(r.Reasons, tc.wantReason) || r.Verified {
					t.Errorf("refusal %s = %+v, want unverified with reason %s", dep, r, tc.wantReason)
				}
			}
			var kinds []ownership.Collision
			for _, c := range got.Collisions {
				kinds = append(kinds, c.Kind)
			}
			if !slices.Equal(kinds, tc.wantCollisions) {
				t.Errorf("collisions = %v, want %v", kinds, tc.wantCollisions)
			}
			if (got.FreeTarget == nil) != (tc.wantFreeTarget == nil) ||
				got.FreeTarget != nil && *got.FreeTarget != *tc.wantFreeTarget {
				t.Errorf("free target = %+v, want %+v", got.FreeTarget, tc.wantFreeTarget)
			}
			for _, dep := range clusterWideDeps {
				s, ok := got.Suggestions[dep]
				set := ok && s.Action == detect.ActionSet && s.Mode == modeCluster
				// A refusal pre-selects cluster only for an unset choice; the user's own is kept.
				want := slices.Contains(tc.wantRefused, dep) && tc.profile.Infrastructure[dep].Mode == ""
				if set != want {
					t.Errorf("suggestion %s = %+v (present %v), want cluster set %v", dep, s, ok, want)
				}
			}
			if len(got.LoadedBundled) != 0 {
				t.Errorf("loaded bundled = %v, want none", got.LoadedBundled)
			}
		})
	}
}

// TestOwnershipSources pins that how a release was found reaches the UI on both lists: an installation applied
// without Helm at the target's names is an unmanaged collision, and both carry its sources. With the release Secrets
// unread, the same finding is a sameRelease collision flagged helmUnread, since it may be a Helm release.
func TestOwnershipSources(t *testing.T) {
	tests := []struct {
		name       string
		denied     []string
		wantKind   ownership.Collision
		helmUnread bool
	}{
		{"secrets read", nil, ownership.CollisionUnmanaged, false},
		{"secrets denied", []string{cluster.SecretsResource}, ownership.CollisionSameRelease, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := domainProfile(renderDomain)
			argo := releaseFinding(p.Target.ReleaseName, p.Target.Namespace, cluster.ChartConnector, true)
			argo.State, argo.Sources = "", []string{cluster.SourceLabels}
			other := releaseFinding(otherRelease, otherRelease, cluster.ChartConnector, true)
			other.Sources = []string{cluster.SourceHelm, cluster.SourceLabels}
			scan := releasesScan(argo, other)
			scan.Probes[0].Denied = tc.denied
			ps := newProfileSession(t)
			status, raw := ps.post(pathOwnership, map[string]any{"profile": p, "scan": scan})
			if status != http.StatusOK {
				t.Fatalf("ownership status = %d: %s", status, raw)
			}
			var got struct {
				OtherReleases []struct {
					Name       string   `json:"name"`
					Sources    []string `json:"sources"`
					HelmUnread bool     `json:"helmUnread"`
				} `json:"otherReleases"`
				Collisions []struct {
					Kind    string `json:"kind"`
					Release struct {
						Sources    []string `json:"sources"`
						HelmUnread bool     `json:"helmUnread"`
					} `json:"release"`
				} `json:"collisions"`
			}
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			if len(got.OtherReleases) != 1 || got.OtherReleases[0].Name != otherRelease ||
				!slices.Equal(got.OtherReleases[0].Sources, other.Sources) || got.OtherReleases[0].HelmUnread != tc.helmUnread {
				t.Errorf("otherReleases = %+v, want %s found by %v, helmUnread %v", got.OtherReleases, otherRelease,
					other.Sources, tc.helmUnread)
			}
			if len(got.Collisions) != 1 || got.Collisions[0].Kind != string(tc.wantKind) ||
				!slices.Equal(got.Collisions[0].Release.Sources, argo.Sources) ||
				got.Collisions[0].Release.HelmUnread != tc.helmUnread {
				t.Errorf("collisions = %+v, want one %s found by %v, helmUnread %v", got.Collisions, tc.wantKind,
					argo.Sources, tc.helmUnread)
			}
		})
	}
}

// TestOwnershipLoadedBundled pins that an owner switch of the loaded file counts as a loaded bundled: a stored
// refused choice is listed and cleared, never kept (k3s/operators.yaml turns every operator but OTel on).
func TestOwnershipLoadedBundled(t *testing.T) {
	data, err := os.ReadFile(operatorsFile)
	if err != nil {
		t.Fatal(err)
	}
	ps := newProfileSession(t)
	report := ps.load("operators.yaml", string(data))
	p := domainProfile(renderDomain)
	p.Target.SharedCluster = true
	p.Infrastructure = map[string]profile.InfraChoice{
		certManager: {Mode: modeCluster, Source: profile.SourceRefused, Answers: map[string]any{"issuer": clusterIssuer}},
	}
	got := ps.ownership(map[string]any{"profile": p, "sourceSha256": report.SHA256})
	want := []string{certManager, postgresDepID, "mongo"}
	if !slices.Equal(slices.Sorted(slices.Values(got.LoadedBundled)), slices.Sorted(slices.Values(want))) {
		t.Errorf("loaded bundled = %v, want %v", got.LoadedBundled, want)
	}
	wantActions := map[string]detect.Action{certManager: detect.ActionClear, postgresDepID: detect.ActionKeep,
		"mongo": detect.ActionKeep, "otelOperator": detect.ActionSet}
	for dep, want := range wantActions {
		if s := got.Suggestions[dep]; s.Action != want {
			t.Errorf("suggestion %s = %+v, want %s", dep, s, want)
		}
	}
}

func TestOwnershipRequestErrors(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		unauth bool
		want   int
	}{
		{name: "malformed body", body: "{", want: http.StatusBadRequest},
		{name: "profile of the wrong type", body: `{"profile":[]}`, want: http.StatusBadRequest},
		{name: "unknown scan field", body: `{"scan":{"reachable":true,"extra":1}}`, want: http.StatusBadRequest},
		{name: "unknown source", body: mustJSON(t, map[string]any{"profile": domainProfile(renderDomain), "sourceSha256": "00"}),
			want: http.StatusUnprocessableEntity},
		{name: "missing token", body: mustJSON(t, map[string]any{"profile": domainProfile(renderDomain)}), unauth: true,
			want: http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			req := request{method: http.MethodPost, path: pathOwnership, origin: ownOrigin(ps.srv), cookie: ps.cookie, body: tc.body}
			if tc.unauth {
				req.cookie = nil
			}
			if resp, raw := do(t, ps.srv, req); resp.StatusCode != tc.want {
				t.Errorf("status = %d, want %d: %s", resp.StatusCode, tc.want, raw)
			}
		})
	}
}

// ownership posts body to /api/ownership and decodes the 200 response, failing on null lists or maps.
func (ps *profileSession) ownership(body any) ownershipResponse {
	ps.t.Helper()
	resp, raw := do(ps.t, ps.srv, request{method: http.MethodPost, path: pathOwnership, origin: ownOrigin(ps.srv),
		cookie: ps.cookie, body: mustJSON(ps.t, body)})
	if resp.StatusCode != http.StatusOK {
		ps.t.Fatalf("ownership status = %d: %s", resp.StatusCode, raw)
	}
	var got ownershipResponse
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		ps.t.Fatal(err)
	}
	if got.OtherReleases == nil || got.Refusals == nil || got.Suggestions == nil || got.LoadedBundled == nil ||
		got.Collisions == nil {
		ps.t.Errorf("response holds null: %s", raw)
	}
	return got
}
