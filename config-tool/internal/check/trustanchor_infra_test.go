package check

import (
	"fmt"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	consentExternalRule = "consent-authority-external-postgres"
	consentAuthority    = "consent.authority"
)

// TestTrustAnchorPostgresOwner pins that a scan showing another connector or Trust Anchor refuses the trust anchor's
// bundled PostgreSQL operator, and that cert-manager, which has no bundled mode there, is never refused.
func TestTrustAnchorPostgresOwner(t *testing.T) {
	b := shippedOf(t, trustAnchorChart, trustAnchorVersion)
	otherConnector := releaseOf(operators, operators, cluster.ChartConnector)
	otherAnchor := releaseOf(consumer, consumer, cluster.ChartTrustAnchor)
	deps := []string{postgresDep, certManagerDep}
	byOperators := annotatedController(operators, operators)
	bundled := map[string]profile.InfraChoice{postgresDep: {Mode: model.ModeBundled}}
	inCluster := map[string]profile.InfraChoice{postgresDep: {Mode: model.ModeCluster}}
	tests := []struct {
		name      string
		infra     map[string]profile.InfraChoice
		scan      *cluster.Result
		wantError bool
	}{
		{name: "other connector, bundled", infra: bundled, scan: scanWith([]cluster.Finding{otherConnector}, deps, byOperators), wantError: true},
		{name: "other Trust Anchor, bundled", infra: bundled, scan: scanWith([]cluster.Finding{otherAnchor}, deps, byOperators), wantError: true},
		{name: "other connector, chart default", scan: scanWith([]cluster.Finding{otherConnector}, deps, byOperators), wantError: true},
		{name: "other connector, cluster", infra: inCluster, scan: scanWith([]cluster.Finding{otherConnector}, deps, byOperators)},
		{name: "empty cluster, bundled", infra: bundled, scan: &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{releasesProbe()}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			target := clusterTarget(namespace, release, false)
			target.Chart = cluster.ChartTrustAnchor
			p := profile.Profile{Target: target, Infrastructure: tc.infra}
			errs, warns := ownershipFindings(t, b, p, render.Options{}, ownership.Env{Scan: tc.scan})
			if slices.Contains(errs, postgresDep) != tc.wantError {
				t.Errorf("errors %v, want postgres error %v", errs, tc.wantError)
			}
			if slices.Contains(errs, certManagerDep) || slices.Contains(warns, certManagerDep) {
				t.Errorf("cert-manager refused: errors %v, warnings %v", errs, warns)
			}
		})
	}
}

// TestConsentAuthorityExternalPostgres pins that only the consent authority on an external PostgreSQL is an error.
func TestConsentAuthorityExternalPostgres(t *testing.T) {
	b := shippedOf(t, trustAnchorChart, trustAnchorVersion)
	for _, on := range []bool{true, false} {
		for _, mode := range []string{model.ModeBundled, model.ModeCluster, model.ModeExternal} {
			t.Run(fmt.Sprintf("authority %v, %s", on, mode), func(t *testing.T) {
				p := profile.Profile{
					Target:         profile.Target{Chart: trustAnchorChart},
					Features:       map[string]profile.FeatureState{consentAuthority: {Enabled: on}},
					Infrastructure: map[string]profile.InfraChoice{postgresDep: {Mode: mode}},
				}
				findings, err := Evaluate(b, p, render.Options{}, ownership.Env{})
				if err != nil {
					t.Fatal(err)
				}
				got := only(findings, consentExternalRule)
				if want := on && mode == model.ModeExternal; (len(got) > 0) != want {
					t.Errorf("consent authority %v: findings %+v, want error %v", on, got, want)
				}
				for _, f := range got {
					if f.Severity != model.SeverityError {
						t.Errorf("severity %s, want %s", f.Severity, model.SeverityError)
					}
				}
			})
		}
	}
}
