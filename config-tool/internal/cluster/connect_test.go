package cluster

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	goodToken  = "good-token"
	badToken   = "bad-token"
	gitVersion = "v1.33.0"
	// slowCallTimeout is the caller's deadline on the endpoint that never answers.
	slowCallTimeout = 100 * time.Millisecond
)

// apiServer is a TLS test API server that counts the requests reaching it.
type apiServer struct {
	*httptest.Server
	hits atomic.Int32
	// caData is the PEM of the server certificate, which is its own CA.
	caData []byte
}

func newAPIServer(t *testing.T) *apiServer {
	t.Helper()
	s := &apiServer{}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+goodToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/version":
			_, _ = io.WriteString(w, `{"major":"1","minor":"33","gitVersion":"`+gitVersion+`"}`)
		case "/api/v1/secrets":
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403,`+
				`"message":"secrets is forbidden: User \"alice\" cannot list resource \"secrets\""}`)
		case "/api/v1/configmaps":
			<-r.Context().Done()
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(s.Close)
	s.caData = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})
	return s
}

// kubeconfig fills $SERVER, $CA_DATA, $GOOD and $BAD in each file and writes them to dir.
func (s *apiServer) kubeconfig(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	fill := strings.NewReplacer(
		"$SERVER", s.URL,
		"$CA_DATA", base64.StdEncoding.EncodeToString(s.caData),
		"$GOOD", goodToken,
		"$BAD", badToken,
	)
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(fill.Replace(content)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	clusterWithCAData = `clusters:
- name: dsc
  cluster: {server: $SERVER, certificate-authority-data: $CA_DATA}
`
	contextDSC = `contexts:
- name: dsc
  context: {cluster: dsc, user: admin}
`
	goodUser = `users:
- name: admin
  user: {token: $GOOD}
`
	// shadow redefines the cluster and user under the same names; the first file must win.
	shadow = `clusters:
- name: dsc
  cluster: {server: "https://127.0.0.1:1"}
users:
- name: admin
  user: {token: $BAD}
`
)

func TestConnect(t *testing.T) {
	srv := newAPIServer(t)
	tests := []struct {
		name  string
		files map[string]string
		// explicit is a file name in the test's directory; kubeconfigEnv lists such names.
		explicit      string
		kubeconfigEnv []string
		context       string
		wantErr       error
	}{
		{
			name:     "explicit file",
			files:    map[string]string{"config": clusterWithCAData + contextDSC + goodUser},
			explicit: "config",
			context:  "dsc",
		},
		{
			name: "default precedence with the cluster in one file and the user in another",
			files: map[string]string{
				"clusters": clusterWithCAData + contextDSC,
				"users":    goodUser,
				"shadow":   shadow,
			},
			kubeconfigEnv: []string{"clusters", "users", "shadow"},
			context:       "dsc",
		},
		{
			name: "relative CA path resolves against its file",
			files: map[string]string{
				"conf/ca.crt": string(srv.caData),
				"conf/config": "clusters:\n- name: dsc\n  cluster: {server: $SERVER, certificate-authority: ca.crt}\n" +
					contextDSC + goodUser,
			},
			explicit: "conf/config",
			context:  "dsc",
		},
		{
			name:     "unknown context",
			files:    map[string]string{"config": clusterWithCAData + contextDSC + goodUser},
			explicit: "config",
			context:  "other",
			wantErr:  ErrNoContext,
		},
		{
			name:     "empty context does not fall back to current-context",
			files:    map[string]string{"config": "current-context: dsc\n" + clusterWithCAData + contextDSC + goodUser},
			explicit: "config",
			wantErr:  ErrNoContext,
		},
		{
			name:     "explicit file above the size limit",
			files:    map[string]string{"config": strings.Repeat("#", maxKubeconfigBytes+1)},
			explicit: "config",
			context:  "dsc",
			wantErr:  ErrKubeconfigTooLarge,
		},
		{
			name:          "file in KUBECONFIG above the size limit",
			files:         map[string]string{"config": strings.Repeat("#", maxKubeconfigBytes+1)},
			kubeconfigEnv: []string{"config"},
			context:       "dsc",
			wantErr:       ErrKubeconfigTooLarge,
		},
		{
			name:     "missing explicit file",
			explicit: "missing",
			context:  "dsc",
			wantErr:  ErrKubeconfigNotFound,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			srv.kubeconfig(t, dir, tc.files)
			explicit := ""
			if tc.explicit != "" {
				explicit = filepath.Join(dir, tc.explicit)
			}
			env := make([]string, len(tc.kubeconfigEnv))
			for i, name := range tc.kubeconfigEnv {
				env[i] = filepath.Join(dir, name)
			}
			t.Setenv(clientcmd.RecommendedConfigPathEnvVar, strings.Join(env, string(os.PathListSeparator)))

			clients, err := Connect(explicit, tc.context)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if clients.Core == nil || clients.Dynamic == nil || clients.Discovery == nil {
				t.Fatalf("Connect left a client nil: %+v", clients)
			}
			version, err := clients.Discovery.ServerVersion()
			if err != nil {
				t.Fatal(err)
			}
			if version.GitVersion != gitVersion {
				t.Errorf("GitVersion = %q, want %q", version.GitVersion, gitVersion)
			}
		})
	}
}

// connectTo connects to srv through a kubeconfig whose user carries token.
func connectTo(t *testing.T, srv *apiServer, token string) Clients {
	t.Helper()
	dir := t.TempDir()
	srv.kubeconfig(t, dir, map[string]string{
		"config": clusterWithCAData + contextDSC + "users:\n- name: admin\n  user: {token: " + token + "}\n",
	})
	clients, err := Connect(filepath.Join(dir, "config"), "dsc")
	if err != nil {
		t.Fatal(err)
	}
	return clients
}

func TestConnectSetsTheRequestTimeout(t *testing.T) {
	srv := newAPIServer(t)
	dir := t.TempDir()
	srv.kubeconfig(t, dir, map[string]string{"config": clusterWithCAData + contextDSC + goodUser})
	cfg, err := restConfig(filepath.Join(dir, "config"), "dsc")
	if err != nil {
		t.Fatal(err)
	}
	if got := readOnly(cfg).Timeout; got != requestTimeout {
		t.Errorf("Timeout = %v, want %v", got, requestTimeout)
	}
}

func TestConnectedClientsRefuseWrites(t *testing.T) {
	srv := newAPIServer(t)
	clients := connectTo(t, srv, goodToken)
	_, err := clients.Core.CoreV1().Namespaces().Create(context.Background(),
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "x"}}, metav1.CreateOptions{})
	if !errors.Is(err, ErrWriteRefused) {
		t.Errorf("Create err = %v, want ErrWriteRefused", err)
	}
	if hits := srv.hits.Load(); hits != 0 {
		t.Errorf("server saw %d requests, want 0", hits)
	}
}

// closeTracker records whether the transport closed the request body.
type closeTracker struct {
	io.Reader
	closed bool
}

func (c *closeTracker) Close() error {
	c.closed = true
	return nil
}

func TestReadOnlyTransport(t *testing.T) {
	tests := []struct {
		method  string
		allowed bool
	}{
		{http.MethodGet, true},
		{http.MethodHead, true},
		{http.MethodPost, false},
		{http.MethodPut, false},
		{http.MethodPatch, false},
		{http.MethodDelete, false},
	}
	for _, tc := range tests {
		t.Run(tc.method, func(t *testing.T) {
			srv := newAPIServer(t)
			client := &http.Client{Transport: readOnlyTransport(srv.Client().Transport)}
			body := &closeTracker{Reader: strings.NewReader("{}")}
			req, err := http.NewRequest(tc.method, srv.URL+"/version", body)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Do(req)
			if resp != nil {
				resp.Body.Close()
			}
			wantHits := int32(0)
			if tc.allowed {
				wantHits = 1
				if err != nil {
					t.Fatalf("%s refused: %v", tc.method, err)
				}
			} else {
				if !errors.Is(err, ErrWriteRefused) {
					t.Errorf("err = %v, want ErrWriteRefused", err)
				}
				if !body.closed {
					t.Error("refused request body was not closed")
				}
			}
			if hits := srv.hits.Load(); hits != wantHits {
				t.Errorf("server saw %d requests, want %d", hits, wantHits)
			}
		})
	}
}

// recordingWrapper is a pre-existing WrapTransport that records the methods passing it.
type recordingWrapper struct {
	mu      sync.Mutex
	methods []string
	next    http.RoundTripper
}

func (r *recordingWrapper) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.methods = append(r.methods, req.Method)
	r.mu.Unlock()
	return r.next.RoundTrip(req)
}

func TestReadOnlyGuardIsOutermostWrapper(t *testing.T) {
	srv := newAPIServer(t)
	dir := t.TempDir()
	srv.kubeconfig(t, dir, map[string]string{"config": clusterWithCAData + contextDSC + goodUser})
	cfg, err := restConfig(filepath.Join(dir, "config"), "dsc")
	if err != nil {
		t.Fatal(err)
	}
	recorder := &recordingWrapper{}
	cfg.WrapTransport = func(rt http.RoundTripper) http.RoundTripper {
		recorder.next = rt
		return recorder
	}
	client, err := rest.HTTPClientFor(readOnly(cfg))
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.Get(srv.URL + "/version")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	_, err = client.Post(srv.URL+"/api/v1/namespaces", "application/json", strings.NewReader("{}"))
	if !errors.Is(err, ErrWriteRefused) {
		t.Errorf("POST err = %v, want ErrWriteRefused", err)
	}
	if want := []string{http.MethodGet}; !slices.Equal(recorder.methods, want) {
		t.Errorf("recording wrapper saw %v, want %v", recorder.methods, want)
	}
	if hits := srv.hits.Load(); hits != 1 {
		t.Errorf("server saw %d requests, want 1", hits)
	}
}

// timeoutError is a net.Error that timed out.
type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestClassify(t *testing.T) {
	srv := newAPIServer(t)
	good := connectTo(t, srv, goodToken)
	bad := connectTo(t, srv, badToken)
	closed := newAPIServer(t)
	unreachable := connectTo(t, closed, goodToken)
	closed.Close()
	const serverURL = "https://api.example.internal:6443"

	tests := []struct {
		name string
		err  func() error
		want Category
	}{
		{name: "real 401", want: Unauthorized, err: func() error {
			_, err := bad.Discovery.ServerVersion()
			return err
		}},
		{name: "real 403", want: Forbidden, err: func() error {
			_, err := good.Core.CoreV1().Secrets("").List(context.Background(), metav1.ListOptions{})
			return err
		}},
		{name: "real closed server", want: Unreachable, err: func() error {
			_, err := unreachable.Discovery.ServerVersion()
			return err
		}},
		{name: "real caller deadline", want: Timeout, err: func() error {
			ctx, cancel := context.WithTimeout(context.Background(), slowCallTimeout)
			defer cancel()
			_, err := good.Core.CoreV1().ConfigMaps("").List(ctx, metav1.ListOptions{})
			return err
		}},
		{name: "dial refused", want: Unreachable, err: func() error {
			return &url.Error{Op: "Get", URL: serverURL, Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}
		}},
		{name: "unknown host", want: Unreachable, err: func() error {
			return &url.Error{Op: "Get", URL: serverURL, Err: &net.DNSError{Err: "no such host", Name: "api.example.internal"}}
		}},
		{name: "network timeout", want: Timeout, err: func() error {
			return &url.Error{Op: "Get", URL: serverURL, Err: timeoutError{}}
		}},
		{name: "wrapped deadline", want: Timeout, err: func() error {
			return &url.Error{Op: "Get", URL: serverURL, Err: context.DeadlineExceeded}
		}},
		{name: "API timeout", want: Timeout, err: func() error {
			return apierrors.NewTimeoutError("list timed out", 1)
		}},
		{name: "API server timeout", want: Timeout, err: func() error {
			return apierrors.NewServerTimeout(schema.GroupResource{Resource: "secrets"}, "list", 1)
		}},
		{name: "API unauthorized", want: Unauthorized, err: func() error {
			return apierrors.NewUnauthorized("Unauthorized")
		}},
		{name: "API forbidden", want: Forbidden, err: func() error {
			return apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "", errors.New(`User "alice" cannot list`))
		}},
		{name: "refused write", want: Failed, err: func() error {
			return &url.Error{Op: "Post", URL: serverURL, Err: ErrWriteRefused}
		}},
		{name: "anything else", want: Failed, err: func() error {
			return errors.New("unexpected")
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.err()
			if err == nil {
				t.Fatal("no error")
			}
			got := classify(err)
			if got != tc.want {
				t.Errorf("classify(%v) = %q, want %q", err, got, tc.want)
			}
			for _, leak := range []string{srv.URL, closed.URL, serverURL, "alice"} {
				if strings.Contains(got.Message(), leak) {
					t.Errorf("message %q contains %q", got.Message(), leak)
				}
			}
		})
	}
}

func TestCategoryMessagesAreDistinct(t *testing.T) {
	seen := map[string]Category{}
	for _, c := range []Category{Unreachable, Unauthorized, Forbidden, Timeout, Failed, Unconfigured} {
		msg := c.Message()
		if msg == "" {
			t.Errorf("%q has no message", c)
		}
		if other, ok := seen[msg]; ok {
			t.Errorf("%q and %q share the message %q", c, other, msg)
		}
		seen[msg] = c
	}
}
