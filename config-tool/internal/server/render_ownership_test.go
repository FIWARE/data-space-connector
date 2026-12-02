package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	ownerRuleID      = "cluster-wide-owner"
	unverifiedRuleID = "cluster-wide-owner-unverified"
	collisionRuleID  = "release-collision"
	otherRelease     = "operators"
	postgresDepID    = "postgres"
)

// renderWithScan posts p with scan and reconfigure to /api/render and returns the decoded body.
func (ps *profileSession) renderWithScan(p profile.Profile, scan *cluster.Result, reconfigure bool) renderBody {
	ps.t.Helper()
	raw, err := json.Marshal(scan)
	if err != nil {
		ps.t.Fatal(err)
	}
	data, err := json.Marshal(renderRequest{Profile: p, Scan: raw, Reconfigure: reconfigure})
	if err != nil {
		ps.t.Fatal(err)
	}
	resp, body := do(ps.t, ps.srv, request{method: http.MethodPost, path: "/api/render", origin: ownOrigin(ps.srv), cookie: ps.cookie, body: string(data)})
	if resp.StatusCode != http.StatusOK {
		ps.t.Fatalf("render status = %d: %s", resp.StatusCode, body)
	}
	var got renderBody
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		ps.t.Fatalf("body %q is not a render response: %v", body, err)
	}
	return got
}

// TestRenderClusterWideOwner pins that /api/render judges the posted scan: another release blocks a bundled
// Postgres operator only when the scan shows the target does not run it, and otherwise warns.
func TestRenderClusterWideOwner(t *testing.T) {
	other := cluster.Finding{Kind: cluster.KindRelease, Name: otherRelease, Namespace: otherRelease,
		Detail: cluster.ChartConnector, State: "deployed", PostgresCluster: true}
	releases := cluster.ProbeResult{ID: model.ProbeReleases, Status: cluster.StatusFound, Items: []cluster.Finding{other}}
	operator := func(status cluster.Status, items ...cluster.Finding) *cluster.Result {
		return &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{releases,
			{ID: model.ProbePostgresOperator, Status: status, Items: items}}}
	}
	controller := func(release string) cluster.Finding {
		return cluster.Finding{Kind: cluster.KindController, Name: "postgres-operator", Namespace: otherRelease,
			ReleaseName: release, ReleaseNamespace: otherRelease}
	}
	tests := []struct {
		name string
		scan *cluster.Result
		want string
	}{
		{name: "CRD not served", scan: operator(cluster.StatusNotFound), want: ownerRuleID},
		{name: "controller of another release", scan: operator(cluster.StatusFound, controller(otherRelease)), want: ownerRuleID},
		{name: "CRD served, no controller", scan: operator(cluster.StatusFound), want: unverifiedRuleID},
		{name: "unannotated controller", scan: operator(cluster.StatusFound, controller("")), want: unverifiedRuleID},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			p := domainProfile(renderDomain)
			p.Infrastructure = map[string]profile.InfraChoice{postgresDepID: {Mode: model.ModeBundled}}
			var got []string
			for _, f := range ps.renderWithScan(p, tc.scan, false).Findings {
				if f.Rule == ownerRuleID || f.Rule == unverifiedRuleID {
					got = append(got, f.Rule)
					if f.Field != model.InfrastructureFieldPrefix+postgresDepID {
						t.Errorf("finding %s on %s", f.Rule, f.Field)
					}
				}
			}
			if len(got) != 1 || got[0] != tc.want {
				t.Errorf("ownership findings = %v, want [%s]", got, tc.want)
			}
		})
	}
}

// TestRenderReconfigure pins that the posted reconfigure confirmation clears the collision with the same release.
func TestRenderReconfigure(t *testing.T) {
	p := domainProfile(renderDomain)
	same := cluster.Finding{Kind: cluster.KindRelease, Name: p.Target.ReleaseName, Namespace: p.Target.Namespace,
		Detail: cluster.ChartConnector, State: "deployed", PostgresCluster: true}
	scan := &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{{ID: model.ProbeReleases,
		Status: cluster.StatusFound, Items: []cluster.Finding{same}}}}
	for _, reconfigure := range []bool{false, true} {
		ps := newProfileSession(t)
		n := 0
		for _, f := range ps.renderWithScan(p, scan, reconfigure).Findings {
			if f.Rule == collisionRuleID {
				n++
			}
		}
		if want := map[bool]int{false: 1, true: 0}[reconfigure]; n != want {
			t.Errorf("reconfigure %v: %d collisions, want %d", reconfigure, n, want)
		}
	}
}
