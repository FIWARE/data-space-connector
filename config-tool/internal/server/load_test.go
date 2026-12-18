package server

import (
	"bytes"
	"cmp"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
)

const (
	providerFile = "../../../k3s/provider.yaml"
	// trustAnchorFile is a trust-anchor chart file, which loads against that chart's bundle.
	trustAnchorFile    = "../../../k3s/trust-anchor.yaml"
	trustAnchorVersion = "1.3.6"
	latestChart        = "10.16.0"
	utf8BOM            = "\uFEFF"
	smallValues        = "a: 1\n"
)

// loadPath is the load endpoint with name as its query, unless name is empty.
func loadPath(name string) string {
	if name == "" {
		return "/api/load"
	}
	return "/api/load?" + url.Values{queryName: {name}}.Encode()
}

// postLoad uploads body as name and returns the status, the raw body and, on 200, the report.
func postLoad(t *testing.T, srv *Server, cookie *http.Cookie, name, body string) (int, string, load.Report) {
	t.Helper()
	resp, raw := do(t, srv, request{method: http.MethodPost, path: loadPath(name), origin: ownOrigin(srv), cookie: cookie, body: body})
	var report load.Report
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &report); err != nil {
			t.Fatalf("body %q is not a report: %v", raw, err)
		}
	}
	return resp.StatusCode, raw, report
}

// loadedSlot reads the server's overrides layer under its lock; a change replaces the pointer.
func loadedSlot(srv *Server) *overrides.Layer {
	srv.loadMu.Lock()
	defer srv.loadMu.Unlock()
	return srv.layer
}

func TestLoadEndpoint(t *testing.T) {
	provider, err := os.ReadFile(providerFile)
	if err != nil {
		t.Fatal(err)
	}
	trustAnchor, err := os.ReadFile(trustAnchorFile)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		file string
		// wantChart and wantVersion default to DefaultChart's latest bundle.
		wantChart   string
		wantVersion string
		body        string
		unauth      bool
		models      fstest.MapFS
		want        int
		wantSource  string
	}{
		{name: "k3s provider", file: "provider.yaml", body: string(provider), want: http.StatusOK, wantSource: "provider.yaml"},
		{name: "k3s trust-anchor", file: "trust-anchor.yaml", body: string(trustAnchor), want: http.StatusOK,
			wantSource: "trust-anchor.yaml", wantChart: trustAnchorChart, wantVersion: trustAnchorVersion},
		{name: "posix path reduced", file: "/home/me/k3s/provider.yaml", body: smallValues, want: http.StatusOK, wantSource: "provider.yaml"},
		{name: "windows path reduced", file: `C:\Users\me\my values.yaml`, body: smallValues, want: http.StatusOK, wantSource: "my values.yaml"},
		{name: "no name", body: smallValues, want: http.StatusOK, wantSource: defaultLoadName},
		{name: "directory only", file: "k3s/", body: smallValues, want: http.StatusOK, wantSource: defaultLoadName},
		{name: "parent directory", file: "k3s/..", body: smallValues, want: http.StatusOK, wantSource: defaultLoadName},
		{name: "invalid yaml", body: "a: [1\n", want: http.StatusUnprocessableEntity},
		{name: "multi-document", body: "a: 1\n---\nb: 2\n", want: http.StatusUnprocessableEntity},
		{name: "above the cap", body: oversized, want: http.StatusRequestEntityTooLarge},
		{name: "no token", body: smallValues, unauth: true, want: http.StatusUnauthorized},
		{name: "no bundle", body: smallValues, models: fstest.MapFS{}, want: http.StatusInternalServerError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, builtUI)
			if tc.models != nil {
				srv.models = tc.models
			}
			serve(t, srv)
			var cookie *http.Cookie
			if !tc.unauth {
				cookie = login(t, srv)
			}
			status, raw, report := postLoad(t, srv, cookie, tc.file, tc.body)
			if status != tc.want {
				t.Fatalf("status = %d, want %d: %s", status, tc.want, raw)
			}
			if tc.want != http.StatusOK {
				if got := loadedSlot(srv); got != nil {
					t.Errorf("failed load filled the slot with %q", got.Report().Source)
				}
				return
			}
			wantChart, wantVersion := cmp.Or(tc.wantChart, load.DefaultChart), cmp.Or(tc.wantVersion, latestChart)
			if report.Source != tc.wantSource || report.Chart != wantChart || report.ChartVersion != wantVersion {
				t.Errorf("report = %s %s %s, want %s %s %s", report.Source, report.Chart, report.ChartVersion,
					tc.wantSource, wantChart, wantVersion)
			}
			if report.Counts.Total == 0 {
				t.Error("report counts no leaves")
			}
			if got := loadedSlot(srv); got == nil || got.Report().Source != tc.wantSource {
				t.Errorf("slot = %+v, want the load of %s", got, tc.wantSource)
			}
		})
	}
}

func TestLoadReplacesSlot(t *testing.T) {
	srv := started(t, builtUI)
	cookie := login(t, srv)
	steps := []struct {
		file       string
		body       string
		want       int
		wantSource string
	}{
		{file: "first.yaml", body: smallValues, want: http.StatusOK, wantSource: "first.yaml"},
		{file: "second.yaml", body: "b: 2\n", want: http.StatusOK, wantSource: "second.yaml"},
		{file: "broken.yaml", body: "a: [1\n", want: http.StatusUnprocessableEntity, wantSource: "second.yaml"},
	}
	for _, step := range steps {
		if status, raw, _ := postLoad(t, srv, cookie, step.file, step.body); status != step.want {
			t.Fatalf("%s: status = %d, want %d: %s", step.file, status, step.want, raw)
		}
		if got := loadedSlot(srv); got == nil || got.Report().Source != step.wantSource {
			t.Errorf("after %s: slot = %+v, want the load of %s", step.file, got, step.wantSource)
		}
	}
}

func TestLoadKeepsUploadedBytes(t *testing.T) {
	srv := started(t, builtUI)
	cookie := login(t, srv)
	src := utf8BOM + "# kept\r\nb: 2 # line\r\na:\r\n  c: x\r\n"
	if status, raw, _ := postLoad(t, srv, cookie, "bom.yaml", src); status != http.StatusOK {
		t.Fatalf("status = %d: %s", status, raw)
	}
	got := loadedSlot(srv).Bytes()
	if !bytes.Equal(got, []byte(src)) {
		t.Errorf("Write() = %q, want the uploaded %q", got, src)
	}
}

func TestLoadRoot(t *testing.T) {
	const wrapped = "grafana:\n  enabled: true\ndsc:\n  did:\n    enabled: true\n  tracing:\n    enabled: true\n"
	tests := []struct {
		name     string
		query    url.Values
		want     int
		wantRoot string
		wantFrom load.RootSource
	}{
		{name: "detected", query: url.Values{}, want: http.StatusOK, wantRoot: "dsc", wantFrom: load.RootDetected},
		{name: "requested document root", query: url.Values{queryRoot: {""}}, want: http.StatusOK, wantRoot: "", wantFrom: load.RootRequested},
		{name: "requested wrapper", query: url.Values{queryRoot: {"dsc"}}, want: http.StatusOK, wantRoot: "dsc", wantFrom: load.RootRequested},
		{name: "malformed root", query: url.Values{queryRoot: {"a..b"}}, want: http.StatusUnprocessableEntity},
		{name: "root not a mapping", query: url.Values{queryRoot: {"grafana.enabled"}}, want: http.StatusUnprocessableEntity},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, builtUI)
			serve(t, srv)
			cookie := login(t, srv)
			resp, raw := do(t, srv, request{method: http.MethodPost, path: "/api/load?" + tc.query.Encode(), origin: ownOrigin(srv), cookie: cookie, body: wrapped})
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tc.want, raw)
			}
			if tc.want != http.StatusOK {
				return
			}
			var report load.Report
			if err := json.Unmarshal([]byte(raw), &report); err != nil {
				t.Fatal(err)
			}
			if report.Root != tc.wantRoot || report.RootFrom != tc.wantFrom {
				t.Errorf("root = %q from %s, want %q from %s", report.Root, report.RootFrom, tc.wantRoot, tc.wantFrom)
			}
			if got := loadedSlot(srv); got == nil || got.Root().String() != tc.wantRoot {
				t.Errorf("slot root = %v, want %q", got, tc.wantRoot)
			}
		})
	}
}
