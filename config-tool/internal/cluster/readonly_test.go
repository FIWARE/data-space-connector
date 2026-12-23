package cluster

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	metadatafake "k8s.io/client-go/metadata/fake"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// writeMethods are the client-go method names no non-test file of this package may call.
var writeMethods = []string{"Create", "Update", "UpdateStatus", "Patch", "Apply", "Delete", "DeleteCollection", "Watch"}

func TestProbesOnlyGetAndList(t *testing.T) {
	for _, tc := range probeCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			clients, core, dyn := tc.world.fakes()
			Scan(context.Background(), clients, scanOptions())
			meta, ok := clients.Metadata.(*metadatafake.FakeMetadataClient)
			if !ok {
				t.Fatalf("Metadata is %T, want the metadata fake", clients.Metadata)
			}
			for _, a := range slices.Concat(core.Actions(), dyn.Actions(), meta.Actions()) {
				if verb := a.GetVerb(); verb != "get" && verb != "list" {
					t.Errorf("action %s on %s", verb, a.GetResource())
				}
			}
		})
	}
}

func TestNoWriteCallsInPackage(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && slices.Contains(writeMethods, sel.Sel.Name) {
				t.Errorf("%s: call to %s", fset.Position(call.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}

// sentinelPassword sits in the values of the served release; no Result may carry it.
const sentinelPassword = "s3ntinel-db-password"

// request is one call the canned API server received.
type request struct {
	method, path, selector, accept string
	watch                          bool
}

// cannedServer serves discovery and list JSON for the scan and records every request.
type cannedServer struct {
	*apiServer
	mu       sync.Mutex
	requests []request
}

func newCannedServer(t *testing.T, routes map[string]any) *cannedServer {
	t.Helper()
	s := &cannedServer{apiServer: &apiServer{}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, request{r.Method, r.URL.Path, r.URL.Query().Get("labelSelector"), r.Header.Get("Accept"),
			r.URL.Query().Get("watch") == "true"})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		key := r.URL.Path
		if sel := r.URL.Query().Get("labelSelector"); sel != "" {
			key += "?" + sel
		}
		body, ok := routes[key]
		if !ok {
			body = routes[r.URL.Path]
		}
		switch b := body.(type) {
		case nil:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		case statusResponse:
			w.WriteHeader(b.code)
			_, _ = io.WriteString(w, b.body)
		default:
			if err := json.NewEncoder(w).Encode(b); err != nil {
				t.Error(err)
			}
		}
	}))
	t.Cleanup(s.Close)
	s.caData = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})
	return s
}

// statusResponse is a canned non-200 answer.
type statusResponse struct {
	code int
	body string
}

func list(apiVersion, kind string, items ...any) map[string]any {
	if items == nil {
		items = []any{}
	}
	return map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": map[string]any{}, "items": items}
}

func resourceList(groupVersion string, resources ...string) map[string]any {
	var rs []map[string]any
	for _, r := range resources {
		rs = append(rs, map[string]any{"name": r, "namespaced": false, "kind": r, "verbs": []string{"get", "list"}})
	}
	return map[string]any{"kind": "APIResourceList", "apiVersion": "v1", "groupVersion": groupVersion, "resources": rs}
}

// metadataAccept is in the media type the metadata client asks for; a full object is never requested.
const metadataAccept = "as=PartialObjectMetadataList"

// statusForbidden is a canned 403 for listing resource.
func statusForbidden(resource string) statusResponse {
	return statusResponse{http.StatusForbidden, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403,` +
		`"message":"` + resource + ` is forbidden: User \"alice\" cannot list resource \"` + resource + `\""}`}
}

func TestScanThroughConnectIsReadOnlyAndPrivate(t *testing.T) {
	release := releaseSecret(t, targetNamespace, targetRelease, 1, dscChart, "10.16.0",
		map[string]any{"postgres": map[string]any{"password": sentinelPassword}})
	dsconfig := objectMeta(kindConfigMap, targetNamespace, "dsconfig", chartLabels(connectorLabel, targetRelease, dscChart))
	labelled := list("meta.k8s.io/v1", "PartialObjectMetadataList", dsconfig)
	none := list("meta.k8s.io/v1", "PartialObjectMetadataList")
	tests := []struct {
		name                          string
		secrets, deployments, cfgMaps any
		wantReleases                  Status
	}{
		{"release secrets readable", list("v1", "SecretList", release), none, labelled, StatusFound},
		{"release secrets forbidden, labels found", statusForbidden("secrets"), none, labelled, StatusFound},
		{"every list forbidden", statusForbidden("secrets"), statusForbidden("deployments"), statusForbidden("configmaps"), StatusDenied},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newCannedServer(t, map[string]any{
				"/version":                         map[string]any{"major": "1", "minor": "33", "gitVersion": gitVersion},
				"/apis/" + certManagerGroupVersion: resourceList(certManagerGroupVersion, clusterIssuersResource, issuersResource),
				"/apis/apps/v1/deployments?" + certManagerSelector: list("apps/v1", "DeploymentList",
					certManagerController(owned(targetRelease, targetNamespace))),
				"/apis/apps/v1/deployments?" + labelsSelector: tc.deployments,
				"/api/v1/configmaps?" + labelsSelector:        tc.cfgMaps,
				"/apis/apps/v1/deployments":                   list("apps/v1", "DeploymentList"),
				"/apis/cert-manager.io/v1/clusterissuers":     list(certManagerGroupVersion, "ClusterIssuerList", issuer("ClusterIssuer", "", "letsencrypt", "True")),
				"/apis/cert-manager.io/v1/issuers":            list(certManagerGroupVersion, "IssuerList"),
				"/apis/networking.k8s.io/v1/ingressclasses":   list("networking.k8s.io/v1", "IngressClassList", ingressClass("nginx", "k8s.io/ingress-nginx", true)),
				"/apis/storage.k8s.io/v1/storageclasses":      list("storage.k8s.io/v1", "StorageClassList", storageClass("local-path", "rancher.io/local-path", "true")),
				"/api/v1/secrets":                             tc.secrets,
			})
			dir := t.TempDir()
			s.kubeconfig(t, dir, map[string]string{"config": clusterWithCAData + contextDSC + goodUser})
			clients, err := Connect(filepath.Join(dir, "config"), "dsc")
			if err != nil {
				t.Fatal(err)
			}

			result := Scan(context.Background(), clients, scanOptions())

			if !result.Reachable {
				t.Fatalf("unreachable: %s", result.Reason)
			}
			for id, want := range map[string]Status{
				model.ProbeCertManager:      StatusFound,
				model.ProbePostgresOperator: StatusNotFound,
				model.ProbeIngressClasses:   StatusFound,
				model.ProbeReleases:         tc.wantReleases,
			} {
				if got := probeByID(t, result, id); got.Status != want {
					t.Errorf("probe %s: status %s, want %s (%+v)", id, got.Status, want, got)
				}
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			labelsRequests := 0
			for _, r := range s.requests {
				if r.method != http.MethodGet || r.watch {
					t.Errorf("request %s %s (watch=%t)", r.method, r.path, r.watch)
				}
				// The labels source must never download a ConfigMap's data or a Deployment's spec.
				if r.selector == labelsSelector || r.path == "/api/v1/configmaps" {
					labelsRequests++
					if !strings.Contains(r.accept, metadataAccept) {
						t.Errorf("request %s?%s accepts %q, want metadata only", r.path, r.selector, r.accept)
					}
				}
			}
			if labelsRequests != len(labelledLists) {
				t.Errorf("%d labels-source requests, want %d", labelsRequests, len(labelledLists))
			}
			out, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{sentinelPassword, s.URL, strings.TrimPrefix(s.URL, "https://"), "alice"} {
				if strings.Contains(string(out), secret) {
					t.Errorf("result leaks %q: %s", secret, out)
				}
			}
		})
	}
}
