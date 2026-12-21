package check

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	referenceRule = "keycloak-proxy-mappings"
	// referenceKind replaces the valueSet kind and message of referenceRule; its precondition stays proxy.https set.
	referenceKind = `inClusterReference:
      hosts: ["{{ .target.release }}-keycloak", "{{ .host.keycloak }}"]
      except: ["{{ .proxy.http }}", "{{ .ca.privateSecret }}"]
      skip: [keycloak]
    message: "{{ .path }} names {{ .host }}"
    consequence: C
`
	valueSetKind = `valueSet: {path: keycloak.proxy.spiProxyMappings}
    message: >-
      The loaded file sets keycloak.proxy.spiProxyMappings. Add the proxy to the mappings, or remove them.
    consequence: >-
      Keycloak ignores the proxy settings and follows only those mappings.
`
	shippedFile = shippedVersion + "/bundle.yaml"
	inCluster   = "provider-keycloak"
	kidCheckURL = "identityhub.bootstrap.kidCheck.keycloakUrl"
	kidCheck    = "identityhub:\n  bootstrap:\n    kidCheck:\n      keycloakUrl: "
)

// referenceBundle is the shipped bundle with referenceRule turned into an inClusterReference rule.
func referenceBundle(t *testing.T) model.Bundle {
	t.Helper()
	files := fstest.MapFS{}
	err := fs.WalkDir(bundles.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
			return err
		}
		data, err := fs.ReadFile(bundles.FS, p)
		files[p] = &fstest.MapFile{Data: data}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	src := string(files[shippedFile].Data)
	if n := strings.Count(src, valueSetKind); n != 1 {
		t.Fatalf("fragment %q occurs %d times, want once", valueSetKind, n)
	}
	files[shippedFile].Data = []byte(strings.Replace(src, valueSetKind, referenceKind, 1))
	all, err := model.Versions(files)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(b model.Bundle) bool { return b.Version == shippedVersion })
	return all[i]
}

// TestInClusterReference pins where inClusterReference finds a resolved host and where it does not.
func TestInClusterReference(t *testing.T) {
	b := referenceBundle(t)
	tests := []struct {
		name    string
		answers map[string]any
		loaded  string
		want    []string
	}{
		{name: "string leaf", loaded: kidCheck + inCluster + "\n", want: []string{kidCheckURL + " names " + inCluster}},
		{name: "URL with a port", loaded: kidCheck + "http://" + inCluster + ":8080/realms/a\n",
			want: []string{kidCheckURL + " names " + inCluster}},
		{name: "case differs", loaded: kidCheck + "http://Provider-Keycloak/realms/a\n",
			want: []string{kidCheckURL + " names " + inCluster}},
		{name: "svc.cluster.local form", loaded: kidCheck + "http://" + inCluster + ".provider.svc.cluster.local/x\n",
			want: []string{kidCheckURL + " names " + inCluster}},
		{name: "map key", loaded: "dataSpaceConfig:\n  nodes:\n    " + inCluster + ":8080: 1\n",
			want: []string{"dataSpaceConfig.nodes." + inCluster + ":8080 names " + inCluster}},
		{name: "JSON-encoded string", loaded: "dataSpaceConfig:\n  json: '{\"issuer\":\"" + inCluster + "\"}'\n",
			want: []string{"dataSpaceConfig.json names " + inCluster}},
		{name: "longer name", loaded: kidCheck + "http://" + inCluster + "-postgres:5432\n"},
		{name: "prefixed name", loaded: kidCheck + "http://my" + inCluster + ":5432\n"},
		{name: "skipped subtree", loaded: "keycloak:\n  hostname: " + inCluster + "\n"},
		{name: "unresolved host", loaded: kidCheck + "https://keycloak.example.org\n"},
		{name: "answered host", answers: map[string]any{"host.keycloak": "keycloak.example.org"},
			loaded: kidCheck + "https://keycloak.example.org\n",
			want:   []string{kidCheckURL + " names keycloak.example.org"}},
		{name: "except URL equal in hostname", answers: map[string]any{"proxy.http": "https://" + inCluster + ":3128/proxy"},
			loaded: kidCheck + "http://" + inCluster + ":8080/realms/a\n"},
		{name: "except differs in case", answers: map[string]any{"proxy.http": "http://PROVIDER-KEYCLOAK:3128"},
			loaded: kidCheck + "http://" + inCluster + "\n"},
		{name: "except a bare hostname", answers: map[string]any{caAnswer: inCluster},
			loaded: kidCheck + "http://" + inCluster + "\n"},
		{name: "unresolved except drops nothing", answers: map[string]any{"proxy.http": "http://other.example.org:3128"},
			loaded: kidCheck + inCluster + "\n", want: []string{kidCheckURL + " names " + inCluster}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			answers := map[string]any{httpsAnswer: proxyURL}
			for k, v := range tc.answers {
				answers[k] = v
			}
			findings, err := evaluate(t, b, targetProfile(answers), loadedOptions(t, tc.loaded), ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range only(findings, referenceRule) {
				got = append(got, f.Message)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("findings = %q, want %q", got, tc.want)
			}
		})
	}
}
