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
				findings, err := evaluate(t, b, p, render.Options{}, ownership.Env{})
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

// TestTrustAnchorPostgresHostUnresolved pins that an external PostgreSQL without the TIL's host is an error, and that
// the row is gated on ta.registry.
func TestTrustAnchorPostgresHostUnresolved(t *testing.T) {
	const (
		rule       = "postgres-host-unresolved"
		taRegistry = "ta.registry"
		tilHost    = "pg.example.org"
	)
	b := shippedOf(t, trustAnchorChart, trustAnchorVersion)
	tilHostField := model.InfrastructureFieldPrefix + postgresDep + ".host.til"
	tests := []struct {
		name     string
		mode     string
		answers  map[string]any
		registry bool
		want     bool
	}{
		{name: "external without host", mode: model.ModeExternal, registry: true, want: true},
		{name: "external with host", mode: model.ModeExternal, registry: true, answers: map[string]any{"host.til": tilHost}},
		{name: "external, registry off", mode: model.ModeExternal},
		{name: "cluster without host", mode: model.ModeCluster, registry: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{
				Target:         profile.Target{Chart: trustAnchorChart},
				Role:           model.RoleOperator,
				Features:       map[string]profile.FeatureState{taRegistry: {Enabled: tc.registry, Source: profile.SourceUser}},
				Infrastructure: map[string]profile.InfraChoice{postgresDep: {Mode: tc.mode, Answers: tc.answers}},
			}
			findings, err := evaluate(t, b, p, render.Options{}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			got := only(findings, rule)
			if (len(got) > 0) != tc.want {
				t.Fatalf("findings %+v, want error %v", got, tc.want)
			}
			for _, f := range got {
				if f.Field != tilHostField || f.Severity != model.SeverityError {
					t.Errorf("finding %+v, want an error at %s", f, tilHostField)
				}
			}
		})
	}
}
