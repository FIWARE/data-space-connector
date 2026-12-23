package server

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket/wsjson"
	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/version"
	fakediscovery "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	metadatafake "k8s.io/client-go/metadata/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/detect"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	scanVersion   = "10.16.0"
	scanContext   = "dev"
	scanRelease   = "dsc"
	scanNamespace = "provider"
	scanID        = "scan-1"
	// fakeServerURL stands for the API server address that client-go puts into its errors.
	fakeServerURL     = "https://secret-api.example.invalid:6443"
	certManagerGV     = "cert-manager.io/v1"
	releaseNameAnno   = "meta.helm.sh/release-name"
	releaseNSAnno     = "meta.helm.sh/release-namespace"
	scanClusterIssuer = "letsencrypt-prod"
)

var (
	clusterIssuersGVR = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "clusterissuers"}
	issuersGVR        = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "issuers"}
)

// scanCluster is the state the fake clients serve.
type scanCluster struct {
	core    []runtime.Object
	dynamic []runtime.Object
	served  map[string][]string
	react   func(*fake.Clientset)
	// reactMetadata adds reactors to the metadata fake the releases probe's labels source lists through.
	reactMetadata func(*metadatafake.FakeMetadataClient)
}

// factory returns a clusterClients func serving c, refusing any context but scanContext.
func (c scanCluster) factory() clusterClientsFunc {
	return func(_, kubeContext string) (cluster.Clients, error) {
		if kubeContext != scanContext {
			return cluster.Clients{}, cluster.ErrNoContext
		}
		core := fake.NewClientset(c.core...)
		dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
			map[schema.GroupVersionResource]string{clusterIssuersGVR: "ClusterIssuerList", issuersGVR: "IssuerList"},
			c.dynamic...)
		disc := core.Discovery().(*fakediscovery.FakeDiscovery)
		disc.FakedServerVersion = &version.Info{GitVersion: "v1.31.0"}
		for gv, resources := range c.served {
			list := &metav1.APIResourceList{GroupVersion: gv}
			for _, r := range resources {
				list.APIResources = append(list.APIResources, metav1.APIResource{Name: r})
			}
			disc.Resources = append(disc.Resources, list)
		}
		if c.react != nil {
			c.react(core)
		}
		scheme := metadatafake.NewTestScheme()
		scheme.AddKnownTypes(metav1.SchemeGroupVersion, &metav1.PartialObjectMetadata{}, &metav1.PartialObjectMetadataList{})
		meta := metadatafake.NewSimpleMetadataClient(scheme)
		if c.reactMetadata != nil {
			c.reactMetadata(meta)
		}
		return cluster.Clients{Core: core, Dynamic: dyn, Discovery: disc, Metadata: meta}, nil
	}
}

func certManagerDeployment(annotations map[string]string) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{
		Namespace: "cert-manager", Name: "cert-manager", Annotations: annotations,
		Labels: map[string]string{"app.kubernetes.io/name": "cert-manager", "app.kubernetes.io/component": "controller"},
	}}
}

func clusterIssuerObject(name string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": certManagerGV, "kind": "ClusterIssuer", "metadata": map[string]any{"name": name},
	}}
}

// certManagerCluster runs cert-manager with one ClusterIssuer; annotations go on its controller.
func certManagerCluster(annotations map[string]string) scanCluster {
	return scanCluster{
		core:    []runtime.Object{certManagerDeployment(annotations)},
		dynamic: []runtime.Object{clusterIssuerObject(scanClusterIssuer)},
		served:  map[string][]string{certManagerGV: {"clusterissuers", "issuers"}},
	}
}

// scanPath builds the scan query; overrides replace or, when empty, drop a parameter.
func scanPath(overrides map[string]string) string {
	q := url.Values{
		queryContext: {scanContext}, queryRelease: {scanRelease}, queryNamespace: {scanNamespace},
		queryChart: {dscChart}, queryVersion: {scanVersion}, queryScanID: {scanID},
	}
	for k, v := range overrides {
		if v == "" {
			q.Del(k)
		} else {
			q.Set(k, v)
		}
	}
	return "/api/cluster/scan?" + q.Encode()
}

// scanServer serves the fake cluster c.
func scanServer(t *testing.T, c scanCluster) *Server {
	t.Helper()
	srv := newServer(t, builtUI)
	srv.clusterClients = c.factory()
	serve(t, srv)
	return srv
}

func getScan(t *testing.T, srv *Server, path string) scanResponse {
	t.Helper()
	resp, body := do(t, srv, request{path: path, bearer: srv.token})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, body)
	}
	if strings.Contains(body, fakeServerURL) {
		t.Errorf("body leaks the server URL: %s", body)
	}
	var got scanResponse
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func probeStatus(t *testing.T, r scanResponse, id string) cluster.Status {
	t.Helper()
	i := slices.IndexFunc(r.Probes, func(p cluster.ProbeResult) bool { return p.ID == id })
	if i < 0 {
		t.Fatalf("probe %q not reported in %+v", id, r.Probes)
	}
	return r.Probes[i].Status
}

func TestScanSuggestions(t *testing.T) {
	tests := []struct {
		name    string
		cluster scanCluster
		want    detect.Suggestion
	}{
		{
			name:    "another release's cert-manager fills the issuer",
			cluster: certManagerCluster(map[string]string{releaseNameAnno: "infra", releaseNSAnno: "cert-manager"}),
			want: detect.Suggestion{
				Action: detect.ActionSet, Mode: modeCluster, Probe: model.ProbeCertManager,
				Answers: map[string]string{"issuer": scanClusterIssuer},
				Options: map[string][]string{"issuer": {scanClusterIssuer}},
			},
		},
		{
			name:    "the target release's cert-manager stays bundled",
			cluster: certManagerCluster(map[string]string{releaseNameAnno: scanRelease, releaseNSAnno: scanNamespace}),
			want: detect.Suggestion{
				Action: detect.ActionSet, Mode: modeBundled, Probe: model.ProbeCertManager,
				Options: map[string][]string{"issuer": {scanClusterIssuer}},
			},
		},
		{
			name:    "no cert-manager clears",
			cluster: scanCluster{},
			want:    detect.Suggestion{Action: detect.ActionClear, Probe: model.ProbeCertManager},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := getScan(t, scanServer(t, tc.cluster), scanPath(nil))
			if !got.Reachable || got.Reason != "" || got.Context != scanContext {
				t.Errorf("reachable %v, reason %q, context %q", got.Reachable, got.Reason, got.Context)
			}
			if len(got.Probes) != len(model.DetectProbes) {
				t.Errorf("%d probes, want %d", len(got.Probes), len(model.DetectProbes))
			}
			s := got.Suggestions[certManager]
			// Options are a display aid; only compare them where the case states them.
			if tc.want.Options == nil {
				s.Options = nil
			}
			if fmt.Sprint(s) != fmt.Sprint(tc.want) {
				t.Errorf("certManager suggestion = %+v, want %+v", s, tc.want)
			}
		})
	}
}

func TestScanDeniedProbeDoesNotStopTheOthers(t *testing.T) {
	c := certManagerCluster(nil)
	deny := func(a k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(a.GetResource().GroupResource(), "", fmt.Errorf("user dev at %s", fakeServerURL))
	}
	// The releases probe is denied only when its Secret, Deployment and ConfigMap lists all are.
	c.react = func(core *fake.Clientset) { core.PrependReactor("list", "secrets", deny) }
	c.reactMetadata = func(meta *metadatafake.FakeMetadataClient) { meta.PrependReactor("list", "*", deny) }
	got := getScan(t, scanServer(t, c), scanPath(nil))
	if s := probeStatus(t, got, model.ProbeReleases); s != cluster.StatusDenied {
		t.Errorf("releases = %q, want denied", s)
	}
	if s := probeStatus(t, got, model.ProbeCertManager); s != cluster.StatusFound {
		t.Errorf("certManager = %q, want found", s)
	}
	if got.Suggestions[certManager].Action != detect.ActionSet {
		t.Errorf("certManager suggestion = %+v, want set", got.Suggestions[certManager])
	}
}

func TestScanNotReachable(t *testing.T) {
	unreachable := scanCluster{react: func(core *fake.Clientset) {
		core.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, &net.OpError{Op: "dial", Net: "tcp", Err: fmt.Errorf("connect to %s refused", fakeServerURL)}
		})
	}}
	tests := []struct {
		name    string
		cluster scanCluster
		path    string
		want    cluster.Category
	}{
		{"unreachable cluster", unreachable, scanPath(nil), cluster.Unreachable},
		{"context the kubeconfig lacks", scanCluster{}, scanPath(map[string]string{queryContext: "prod"}), cluster.Unconfigured},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := getScan(t, scanServer(t, tc.cluster), tc.path)
			assertNotReachable(t, got, tc.want)
		})
	}
}

func assertNotReachable(t *testing.T, got scanResponse, want cluster.Category) {
	t.Helper()
	if got.Reachable || got.Reason != want || got.ReasonText != want.Message() {
		t.Errorf("reachable %v, reason %q (%q), want %q", got.Reachable, got.Reason, got.ReasonText, want)
	}
	if len(got.Probes) != 0 {
		t.Errorf("probes = %+v, want none", got.Probes)
	}
	for dep, s := range got.Suggestions {
		if s.Action != detect.ActionKeep {
			t.Errorf("%s suggestion = %+v, want keep", dep, s)
		}
	}
}

// TestScanThroughConnect runs the default factory: a missing kubeconfig and a closed port both answer 200.
func TestScanThroughConnect(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedServer := "https://" + ln.Addr().String()
	_ = ln.Close()
	kubeconfig := filepath.Join(dir, "config")
	contents := fmt.Sprintf(`clusters:
- name: dev
  cluster: {server: %q}
users:
- name: dev
  user: {token: secret-token}
contexts:
- name: dev
  context: {cluster: dev, user: dev}
`, closedServer)
	if err := os.WriteFile(kubeconfig, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		kubeconfig string
		want       cluster.Category
	}{
		{"missing kubeconfig", filepath.Join(dir, "missing"), cluster.Unconfigured},
		{"closed port", kubeconfig, cluster.Unreachable},
	}
	srv := started(t, builtUI)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := do(t, srv, request{path: scanPath(map[string]string{queryKubeconfig: tc.kubeconfig}), bearer: srv.token})
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", resp.StatusCode, body)
			}
			for _, secret := range []string{closedServer, "secret-token"} {
				if strings.Contains(body, secret) {
					t.Errorf("body leaks %q: %s", secret, body)
				}
			}
			var got scanResponse
			if err := json.Unmarshal([]byte(body), &got); err != nil {
				t.Fatal(err)
			}
			assertNotReachable(t, got, tc.want)
		})
	}
}

func TestScanRequestErrors(t *testing.T) {
	srv := scanServer(t, scanCluster{})
	tests := []struct {
		name   string
		path   string
		bearer string
		want   int
	}{
		{"no token", scanPath(nil), "", http.StatusUnauthorized},
		{"missing id", scanPath(map[string]string{queryScanID: ""}), srv.token, http.StatusBadRequest},
		{"id with a slash", scanPath(map[string]string{queryScanID: "a/b"}), srv.token, http.StatusBadRequest},
		{"overlong id", scanPath(map[string]string{queryScanID: strings.Repeat("a", maxScanIDLength+1)}), srv.token, http.StatusBadRequest},
		{"missing context", scanPath(map[string]string{queryContext: ""}), srv.token, http.StatusBadRequest},
		{"overlong context", scanPath(map[string]string{queryContext: strings.Repeat("c", maxContextLength+1)}), srv.token, http.StatusBadRequest},
		{"missing release", scanPath(map[string]string{queryRelease: ""}), srv.token, http.StatusBadRequest},
		{"invalid release", scanPath(map[string]string{queryRelease: "Not_A_Release"}), srv.token, http.StatusBadRequest},
		{"missing namespace", scanPath(map[string]string{queryNamespace: ""}), srv.token, http.StatusBadRequest},
		{"invalid namespace", scanPath(map[string]string{queryNamespace: "Not_A_Namespace"}), srv.token, http.StatusBadRequest},
		{"names-free lookup", scanPath(map[string]string{queryRelease: "", queryNamespace: ""}), srv.token, http.StatusOK},
		{"valid names", scanPath(nil), srv.token, http.StatusOK},
		{"unknown chart", scanPath(map[string]string{queryChart: "unknown"}), srv.token, http.StatusNotFound},
		{"unknown version", scanPath(map[string]string{queryVersion: "0.0.1"}), srv.token, http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := do(t, srv, request{path: tc.path, bearer: tc.bearer})
			if resp.StatusCode != tc.want {
				t.Errorf("status = %d, want %d: %s", resp.StatusCode, tc.want, body)
			}
		})
	}
}

func TestScanPublishesProgress(t *testing.T) {
	srv := scanServer(t, certManagerCluster(nil))
	conn, _, err := dialWS(srv, login(t, srv), ownOrigin(srv))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	var ready Event
	if err := wsjson.Read(ctx, conn, &ready); err != nil || ready.Type != eventReady {
		t.Fatalf("first event = %+v, %v; want ready", ready, err)
	}

	getScan(t, srv, scanPath(nil))
	type event struct {
		Type    string         `json:"type"`
		Payload scanProbeEvent `json:"payload"`
	}
	var probes []string
	for {
		var ev event
		if err := wsjson.Read(ctx, conn, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Payload.ID != scanID {
			t.Errorf("event %+v does not echo id %q", ev, scanID)
		}
		if ev.Type == eventScanDone {
			break
		}
		if ev.Type != eventScanProbe || ev.Payload.Status == "" {
			t.Errorf("event %+v, want a scanProbe with a status", ev)
		}
		probes = append(probes, ev.Payload.Probe)
	}
	slices.Sort(probes)
	if want := slices.Sorted(maps.Keys(model.DetectProbes)); !slices.Equal(probes, want) {
		t.Errorf("scanProbe events for %v, want one per probe %v", probes, want)
	}
}
