package prerequisites

import (
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	shippedChart   = "data-space-connector"
	shippedVersion = "10.16.0"
	certManager    = "certManager"
	postgres       = "postgres"
	mongo          = "mongo"
	otelOperator   = "otelOperator"
	marketLocal    = "market.local"
	obsTracing     = "obs.tracing"
	namespace      = "provider"
	modeUnset      = ""
)

// commands pins the composed lines per dependency, with the target namespace unset and set.
var commands = map[string]map[string][]string{
	certManager: {
		"": {
			"helm repo add jetstack https://charts.jetstack.io",
			"helm install cert-manager jetstack/cert-manager --version v1.21.3 --namespace cert-manager --create-namespace --set crds.enabled=true",
		},
	},
	postgres: {
		"": {
			"helm repo add postgres-operator-charts https://opensource.zalando.com/postgres-operator/charts/postgres-operator",
			"helm install postgres-operator postgres-operator-charts/postgres-operator --version 1.15.1 --namespace postgres-operator --create-namespace",
		},
	},
	// The MongoDB pods run as a service account of the connector chart's own, so the operator's
	// database.namespace does not matter and the command is the same with and without a namespace.
	mongo: {
		"": {
			"helm repo add mongodb https://mongodb.github.io/helm-charts",
			`helm install mongo-operator mongodb/community-operator --version 0.13.0 --namespace mongo-operator --create-namespace --set operator.watchNamespace="*"`,
		},
		namespace: {
			"helm repo add mongodb https://mongodb.github.io/helm-charts",
			`helm install mongo-operator mongodb/community-operator --version 0.13.0 --namespace mongo-operator --create-namespace --set operator.watchNamespace="*"`,
		},
	},
	otelOperator: {
		"": {
			"helm repo add open-telemetry https://open-telemetry.github.io/opentelemetry-helm-charts",
			"helm install opentelemetry-operator open-telemetry/opentelemetry-operator --version 0.128.0 --namespace opentelemetry-operator --create-namespace --set manager.collectorImage.repository=otel/opentelemetry-collector-contrib --set admissionWebhooks.certManager.enabled=false --set admissionWebhooks.autoGenerateCert.enabled=true",
		},
	},
}

// clusterWide are the dependencies with an install entry, in bundle order.
var clusterWide = []string{certManager, postgres, mongo, otelOperator}

var probes = map[string]string{
	certManager:  model.ProbeCertManager,
	postgres:     model.ProbePostgresOperator,
	mongo:        model.ProbeMongoOperator,
	otelOperator: model.ProbeOTel,
}

func shipped(t *testing.T) model.Bundle {
	t.Helper()
	all, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(b model.Bundle) bool { return b.Chart == shippedChart && b.Version == shippedVersion })
	if i < 0 {
		t.Fatalf("no bundle %s %s", shippedChart, shippedVersion)
	}
	return all[i]
}

// withModes returns a profile with market.local and obs.tracing on, the given namespace, and every dependency of modes set.
func withModes(ns string, modes map[string]string) profile.Profile {
	p := profile.Profile{
		Target: profile.Target{Namespace: ns},
		Features: map[string]profile.FeatureState{
			marketLocal: {Enabled: true, Source: profile.SourcePreset},
			obsTracing:  {Enabled: true, Source: profile.SourcePreset},
		},
	}
	for dep, m := range modes {
		p = p.SetInfraMode(dep, m)
	}
	return p
}

func controller(own bool) cluster.Finding {
	return cluster.Finding{Kind: cluster.KindController, Name: "controller", Namespace: "ops", OwnRelease: own}
}

func crd() cluster.Finding {
	return cluster.Finding{Kind: cluster.KindResource, Name: "crd"}
}

// scanAll returns a reachable scan that reports the same probe outcome for every dependency.
func scanAll(status cluster.Status, items ...cluster.Finding) *cluster.Result {
	r := &cluster.Result{Reachable: true}
	for _, dep := range clusterWide {
		r.Probes = append(r.Probes, cluster.ProbeResult{ID: probes[dep], Status: status, Items: items})
	}
	return r
}

// withDenied marks every probe of r as unable to read the denied resources.
func withDenied(r *cluster.Result, denied ...string) *cluster.Result {
	for i := range r.Probes {
		r.Probes[i].Denied = denied
	}
	return r
}

func TestMissingScan(t *testing.T) {
	b := shipped(t)
	tests := []struct {
		name string
		scan *cluster.Result
		// want is the reason; "" means the prerequisite is present.
		want Reason
	}{
		{"no scan", nil, ReasonNotScanned},
		{"unreachable", &cluster.Result{Reason: cluster.Unreachable}, ReasonNotScanned},
		{"probe not reported", &cluster.Result{Reachable: true}, ReasonUnknown},
		{"not found", scanAll(cluster.StatusNotFound), ReasonNotFound},
		{"foreign controller", scanAll(cluster.StatusFound, crd(), controller(false)), ""},
		{"own controller only", scanAll(cluster.StatusFound, crd(), controller(true)), ReasonOwnRelease},
		{"own and foreign controller", scanAll(cluster.StatusFound, controller(true), controller(false)), ""},
		{"no controller", scanAll(cluster.StatusFound, crd()), ReasonNoController},
		{"controller list denied", withDenied(scanAll(cluster.StatusFound, crd()), cluster.DeploymentsResource), ReasonUnknown},
		{"other list denied", withDenied(scanAll(cluster.StatusFound, crd()), "issuers.cert-manager.io"), ReasonNoController},
		{"denied", scanAll(cluster.StatusDenied), ReasonUnknown},
		{"failed", scanAll(cluster.StatusFailed), ReasonUnknown},
	}
	for _, tc := range tests {
		for _, dep := range clusterWide {
			t.Run(tc.name+"/"+dep, func(t *testing.T) {
				got := Missing(b, b, withModes("", map[string]string{dep: model.ModeCluster}), tc.scan)
				want := []Prerequisite{}
				if tc.want != "" {
					d, _ := b.Dependency(dep)
					want = []Prerequisite{{Dependency: dep, Title: d.Title, Reason: tc.want, Probe: probes[dep],
						Install: *d.Install, Commands: commands[dep][""]}}
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("Missing = %+v, want %+v", got, want)
				}
			})
		}
	}
}

func TestMissingModes(t *testing.T) {
	b := shipped(t)
	for _, dep := range clusterWide {
		for _, mode := range []string{model.ModeBundled, model.ModeCluster, model.ModeExternal, modeUnset} {
			t.Run(dep+"/"+mode, func(t *testing.T) {
				got := Missing(b, b, withModes("", map[string]string{dep: mode}), nil)
				wantListed := mode == model.ModeCluster
				if listed := slices.ContainsFunc(got, func(p Prerequisite) bool { return p.Dependency == dep }); listed != wantListed || len(got) > 1 {
					t.Errorf("Missing = %+v, want %s listed: %v", got, dep, wantListed)
				}
			})
		}
	}
}

func TestMissingOrderAndCommands(t *testing.T) {
	b := shipped(t)
	all := map[string]string{}
	for _, dep := range clusterWide {
		all[dep] = model.ModeCluster
	}
	for _, ns := range []string{"", namespace} {
		t.Run("namespace "+ns, func(t *testing.T) {
			got := Missing(b, b, withModes(ns, all), nil)
			var deps []string
			for _, p := range got {
				deps = append(deps, p.Dependency)
				want, ok := commands[p.Dependency][ns]
				if !ok {
					want = commands[p.Dependency][""]
				}
				if !reflect.DeepEqual(p.Commands, want) {
					t.Errorf("%s commands = %q, want %q", p.Dependency, p.Commands, want)
				}
			}
			if want := clusterWide; !reflect.DeepEqual(deps, want) {
				t.Errorf("dependencies = %v, want bundle order %v", deps, want)
			}
		})
	}
}

func TestMissingHiddenByFeature(t *testing.T) {
	b := shipped(t)
	p := withModes("", map[string]string{mongo: model.ModeCluster})
	p.Features = map[string]profile.FeatureState{marketLocal: {Enabled: false, Source: profile.SourceUser}}
	if got := Missing(b, b, p, nil); len(got) != 0 {
		t.Errorf("Missing with %s off = %+v, want none", marketLocal, got)
	}
}

// TestMissingExcludedFeature: a prerequisite gated on a feature that Keycloak external excludes is not missing.
func TestMissingExcludedFeature(t *testing.T) {
	const issuer, keycloak = "identity.issuer", "keycloak"
	b := shipped(t)
	b.Infrastructure = slices.Clone(b.Infrastructure)
	i := slices.IndexFunc(b.Infrastructure, func(d model.Dependency) bool { return d.ID == mongo })
	b.Infrastructure[i].Features = []string{issuer}
	tests := []struct {
		mode string
		want int
	}{
		{model.ModeBundled, 1},
		{model.ModeExternal, 0},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			p := withModes("", map[string]string{mongo: model.ModeCluster, keycloak: tc.mode})
			p.Features = map[string]profile.FeatureState{issuer: {Enabled: true, Source: profile.SourceUser}}
			if got := Missing(b, b, p, nil); len(got) != tc.want {
				t.Errorf("Missing with keycloak %s = %+v, want %d", tc.mode, got, tc.want)
			}
		})
	}
}

// TestMissingIsPure: the inputs are plain values, so equal inputs must give equal output and stay unchanged.
func TestMissingIsPure(t *testing.T) {
	b := shipped(t)
	p := withModes(namespace, map[string]string{certManager: model.ModeCluster, mongo: model.ModeCluster})
	scan := scanAll(cluster.StatusFound, crd(), controller(true))
	before := *scan
	first, second := Missing(b, b, p, scan), Missing(b, b, p, scan)
	if !reflect.DeepEqual(first, second) {
		t.Errorf("Missing is not deterministic: %+v, then %+v", first, second)
	}
	if !reflect.DeepEqual(*scan, before) {
		t.Errorf("Missing modified the scan")
	}
}
