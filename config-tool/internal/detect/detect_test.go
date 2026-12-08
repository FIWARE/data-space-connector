package detect

import (
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	shippedChart   = "data-space-connector"
	shippedVersion = "10.16.0"
	certManager    = "certManager"
	postgres       = "postgres"
	mongo          = "mongo"
	otel           = "otelOperator"
	issuer         = "issuer"
	issuerA        = "letsencrypt"
	issuerB        = "self-signed"
)

func shipped(t *testing.T) *model.Bundle {
	t.Helper()
	all, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(b model.Bundle) bool { return b.Chart == shippedChart && b.Version == shippedVersion })
	if i < 0 {
		t.Fatalf("no bundle %s %s", shippedChart, shippedVersion)
	}
	return &all[i]
}

// TestShippedDetect pins the four detect: entries of the shipped bundle, decoded with KnownFields.
func TestShippedDetect(t *testing.T) {
	b := shipped(t)
	want := map[string]model.Detect{
		certManager: {Probe: model.ProbeCertManager, Mode: model.ModeCluster, OwnRelease: model.ModeBundled,
			Answers: map[string]string{issuer: model.AttrClusterIssuer}},
		postgres: {Probe: model.ProbePostgresOperator, Mode: model.ModeCluster, OwnRelease: model.ModeBundled},
		mongo:    {Probe: model.ProbeMongoOperator, Mode: model.ModeCluster, OwnRelease: model.ModeBundled},
		otel:     {Probe: model.ProbeOTel, Mode: model.ModeCluster, OwnRelease: model.ModeBundled},
	}
	got := map[string]model.Detect{}
	for _, d := range b.Infrastructure {
		if d.Detect != nil {
			got[d.ID] = *d.Detect
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("detect entries = %+v, want %+v", got, want)
	}
}

func controller(own bool) cluster.Finding {
	return cluster.Finding{Kind: cluster.KindController, Name: "controller", Namespace: "ops", OwnRelease: own}
}

// otelCRD is a resource the opentelemetry.io group serves, which is no controller.
var otelCRD = cluster.Finding{Kind: cluster.KindResource, Name: "instrumentations", Version: "v1alpha1"}

func clusterIssuer(name string) cluster.Finding {
	return cluster.Finding{Kind: cluster.KindClusterIssuer, Name: name}
}

func TestSuggest(t *testing.T) {
	b := shipped(t)
	keepAll := map[string]Suggestion{
		certManager: {Action: ActionKeep, Probe: model.ProbeCertManager},
		postgres:    {Action: ActionKeep, Probe: model.ProbePostgresOperator},
		mongo:       {Action: ActionKeep, Probe: model.ProbeMongoOperator},
		otel:        {Action: ActionKeep, Probe: model.ProbeOTel},
	}
	tests := []struct {
		name   string
		result cluster.Result
		dep    string
		want   Suggestion
	}{
		{
			name: "foreign controller with one issuer",
			result: reachable(cluster.ProbeResult{ID: model.ProbeCertManager, Status: cluster.StatusFound,
				Items: []cluster.Finding{controller(false), clusterIssuer(issuerA)}}),
			dep: certManager,
			want: Suggestion{Action: ActionSet, Mode: model.ModeCluster, Probe: model.ProbeCertManager,
				Answers: map[string]string{issuer: issuerA}, Options: map[string][]string{issuer: {issuerA}}},
		},
		{
			name: "foreign controller with two issuers",
			result: reachable(cluster.ProbeResult{ID: model.ProbeCertManager, Status: cluster.StatusFound,
				Items: []cluster.Finding{clusterIssuer(issuerB), controller(false), clusterIssuer(issuerA)}}),
			dep: certManager,
			want: Suggestion{Action: ActionSet, Mode: model.ModeCluster, Probe: model.ProbeCertManager,
				Options: map[string][]string{issuer: {issuerA, issuerB}}},
		},
		{
			name: "foreign controller without issuers",
			result: reachable(cluster.ProbeResult{ID: model.ProbeCertManager, Status: cluster.StatusFound,
				Items: []cluster.Finding{controller(false)}}),
			dep:  certManager,
			want: Suggestion{Action: ActionSet, Mode: model.ModeCluster, Probe: model.ProbeCertManager},
		},
		{
			name: "own-release controller fills no issuer",
			result: reachable(cluster.ProbeResult{ID: model.ProbeCertManager, Status: cluster.StatusFound,
				Items: []cluster.Finding{controller(false), controller(true), clusterIssuer(issuerA)}}),
			dep: certManager,
			want: Suggestion{Action: ActionSet, Mode: model.ModeBundled, Probe: model.ProbeCertManager,
				Options: map[string][]string{issuer: {issuerA}}},
		},
		{
			name: "CRD served but controller not seen",
			result: reachable(cluster.ProbeResult{ID: model.ProbeCertManager, Status: cluster.StatusFound,
				Items: []cluster.Finding{clusterIssuer(issuerA)}}),
			dep: certManager,
			want: Suggestion{Action: ActionKeep, Probe: model.ProbeCertManager,
				Options: map[string][]string{issuer: {issuerA}}},
		},
		{
			name: "operator controller found",
			result: reachable(cluster.ProbeResult{ID: model.ProbePostgresOperator, Status: cluster.StatusFound,
				Items: []cluster.Finding{controller(false)}}),
			dep:  postgres,
			want: Suggestion{Action: ActionSet, Mode: model.ModeCluster, Probe: model.ProbePostgresOperator},
		},
		{
			name:   "not found",
			result: reachable(cluster.ProbeResult{ID: model.ProbeMongoOperator, Status: cluster.StatusNotFound}),
			dep:    mongo,
			want:   Suggestion{Action: ActionClear, Probe: model.ProbeMongoOperator},
		},
		{
			name: "denied",
			result: reachable(cluster.ProbeResult{ID: model.ProbeMongoOperator, Status: cluster.StatusDenied,
				Reason: cluster.Forbidden}),
			dep:  mongo,
			want: Suggestion{Action: ActionKeep, Probe: model.ProbeMongoOperator},
		},
		{
			name: "failed on timeout",
			result: reachable(cluster.ProbeResult{ID: model.ProbePostgresOperator, Status: cluster.StatusFailed,
				Reason: cluster.Timeout}),
			dep:  postgres,
			want: Suggestion{Action: ActionKeep, Probe: model.ProbePostgresOperator},
		},
		{
			name: "OTel operator of this release",
			result: reachable(cluster.ProbeResult{ID: model.ProbeOTel, Status: cluster.StatusFound,
				Items: []cluster.Finding{otelCRD, controller(true)}}),
			dep:  otel,
			want: Suggestion{Action: ActionSet, Mode: model.ModeBundled, Probe: model.ProbeOTel},
		},
		{
			name: "OTel operator of another release",
			result: reachable(cluster.ProbeResult{ID: model.ProbeOTel, Status: cluster.StatusFound,
				Items: []cluster.Finding{otelCRD, controller(false)}}),
			dep:  otel,
			want: Suggestion{Action: ActionSet, Mode: model.ModeCluster, Probe: model.ProbeOTel},
		},
		{
			name: "OTel CRDs only",
			result: reachable(cluster.ProbeResult{ID: model.ProbeOTel, Status: cluster.StatusFound,
				Items: []cluster.Finding{otelCRD}}),
			dep:  otel,
			want: Suggestion{Action: ActionKeep, Probe: model.ProbeOTel},
		},
		{
			name:   "probe not reported",
			result: reachable(),
			dep:    postgres,
			want:   Suggestion{Action: ActionKeep, Probe: model.ProbePostgresOperator},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Suggest(b, tc.result)
			if len(got) != len(keepAll) {
				t.Errorf("Suggest gave %d suggestions, want one per detect entry (%d)", len(got), len(keepAll))
			}
			if !reflect.DeepEqual(got[tc.dep], tc.want) {
				t.Errorf("Suggest[%s] = %+v, want %+v", tc.dep, got[tc.dep], tc.want)
			}
		})
	}
	t.Run("unreachable keeps everything", func(t *testing.T) {
		r := cluster.Result{Reason: cluster.Unreachable, Probes: []cluster.ProbeResult{
			{ID: model.ProbeMongoOperator, Status: cluster.StatusNotFound},
		}}
		if got := Suggest(b, r); !reflect.DeepEqual(got, keepAll) {
			t.Errorf("Suggest(unreachable) = %+v, want %+v", got, keepAll)
		}
	})
}

func reachable(probes ...cluster.ProbeResult) cluster.Result {
	return cluster.Result{Reachable: true, Probes: probes}
}
