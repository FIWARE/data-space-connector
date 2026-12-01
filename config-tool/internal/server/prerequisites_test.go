package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/prerequisites"
)

const pathPrerequisites = "/api/prerequisites"

// foundCertManager is a reachable scan that saw a cert-manager controller outside this release.
func foundCertManager() *cluster.Result {
	return &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{{
		ID: model.ProbeCertManager, Status: cluster.StatusFound,
		Items: []cluster.Finding{{Kind: cluster.KindController, Name: "cert-manager", Namespace: "cert-manager"}},
	}}}
}

func TestPrerequisitesEndpoint(t *testing.T) {
	clusterProfile := certManagerProfile(modeCluster, map[string]any{"issuer": clusterIssuer})
	body := func(scan *cluster.Result) string {
		return mustJSON(t, map[string]any{"profile": clusterProfile, "scan": scan})
	}
	tests := []struct {
		name   string
		body   string
		unauth bool
		want   int
		// wantDeps and wantReasons are the dependencies and reasons listed on 200, in order.
		wantDeps    []string
		wantReasons []prerequisites.Reason
	}{
		{name: "cluster mode without a scan", body: body(nil), want: http.StatusOK,
			wantDeps: []string{certManager}, wantReasons: []prerequisites.Reason{prerequisites.ReasonNotScanned}},
		{name: "controller found", body: body(foundCertManager()), want: http.StatusOK, wantDeps: []string{}},
		{name: "bundled mode", body: mustJSON(t, map[string]any{"profile": certManagerProfile(modeBundled, nil)}),
			want: http.StatusOK, wantDeps: []string{}},
		{name: "malformed body", body: "{", want: http.StatusBadRequest},
		{name: "unknown scan field", body: `{"scan":{"reachable":true,"extra":1}}`, want: http.StatusBadRequest},
		{name: "missing token", body: body(nil), unauth: true, want: http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			req := request{method: http.MethodPost, path: pathPrerequisites, origin: ownOrigin(ps.srv), cookie: ps.cookie, body: tc.body}
			if tc.unauth {
				req.cookie = nil
			}
			resp, raw := do(t, ps.srv, req)
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tc.want, raw)
			}
			if tc.want != http.StatusOK {
				return
			}
			var got struct {
				Prerequisites []prerequisites.Prerequisite `json:"prerequisites"`
			}
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			if got.Prerequisites == nil {
				t.Fatalf("prerequisites is null: %s", raw)
			}
			// Go's decoder matches keys case-insensitively, so the wire names are checked on the raw body.
			if len(tc.wantDeps) > 0 && !strings.Contains(raw, `"repoURL":`) {
				t.Errorf("install spec is not in wire form: %s", raw)
			}
			if len(got.Prerequisites) != len(tc.wantDeps) {
				t.Fatalf("prerequisites = %+v, want %v", got.Prerequisites, tc.wantDeps)
			}
			for i, p := range got.Prerequisites {
				if p.Dependency != tc.wantDeps[i] || p.Reason != tc.wantReasons[i] || len(p.Commands) == 0 {
					t.Errorf("prerequisite %d = %+v, want %s (%s) with commands", i, p, tc.wantDeps[i], tc.wantReasons[i])
				}
			}
		})
	}
}

// mustJSON marshals v or fails t.
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
