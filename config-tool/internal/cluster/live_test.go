//go:build livecluster

package cluster_test

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/detect"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// The live check's inputs; KUBECONFIG is read by Connect through the default precedence.
const (
	envContext      = "DSC_SCAN_CONTEXT"
	envExpectIssuer = "DSC_SCAN_EXPECT_ISSUER"
	liveChart       = "data-space-connector"
	liveVersion     = "10.16.0"
	// A target release that cannot own the separately installed cert-manager, so the suggestion is mode, not ownRelease.
	liveRelease    = "dsc-live-check"
	liveNamespace  = "dsc-live-check"
	certManagerDep = "certManager"
	issuerQuestion = "issuer"
)

// TestLiveCertManager scans a real cluster with cert-manager and exactly one ClusterIssuer (README "Live check").
func TestLiveCertManager(t *testing.T) {
	kubeContext, wantIssuer := os.Getenv(envContext), os.Getenv(envExpectIssuer)
	if kubeContext == "" || wantIssuer == "" {
		t.Fatalf("set %s and %s", envContext, envExpectIssuer)
	}
	clients, err := cluster.Connect("", kubeContext)
	if err != nil {
		t.Fatal(err)
	}
	result := cluster.Scan(context.Background(), clients, cluster.ScanOptions{
		ReleaseCharts: []string{liveChart},
		Release:       liveRelease,
		Namespace:     liveNamespace,
		OnProbe:       func(p cluster.ProbeResult) { t.Logf("probe %s: %s %s %v", p.ID, p.Status, p.Reason, p.Items) },
	})
	if !result.Reachable {
		t.Fatalf("context %s not reachable: %s", kubeContext, result.Reason)
	}

	i := slices.IndexFunc(result.Probes, func(p cluster.ProbeResult) bool { return p.ID == model.ProbeCertManager })
	if i < 0 {
		t.Fatal("no certManager probe in the result")
	}
	cm := result.Probes[i]
	if cm.Status != cluster.StatusFound || !cm.ControllerSeen() {
		t.Fatalf("certManager = %s (controller seen %v), want found with its controller", cm.Status, cm.ControllerSeen())
	}
	if got := cm.Attributes()[model.AttrClusterIssuer]; !slices.Contains(got, wantIssuer) {
		t.Errorf("ClusterIssuers = %v, want %s among them", got, wantIssuer)
	}

	all, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	b := slices.IndexFunc(all, func(b model.Bundle) bool { return b.Chart == liveChart && b.Version == liveVersion })
	if b < 0 {
		t.Fatalf("no bundle %s %s", liveChart, liveVersion)
	}
	got := detect.Suggest(&all[b], result)[certManagerDep]
	if got.Action != detect.ActionSet || got.Mode != model.ModeCluster || got.Answers[issuerQuestion] != wantIssuer {
		t.Errorf("certManager suggestion = %+v, want set %s with issuer %s", got, model.ModeCluster, wantIssuer)
	}
}
