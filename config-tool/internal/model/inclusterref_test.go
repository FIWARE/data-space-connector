package model

import (
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// valueSetFragment is the kind of the shipped keycloak-proxy-mappings rule the validation cases replace.
const valueSetFragment = "valueSet: {path: keycloak.proxy.spiProxyMappings}"

// trustAnchorBundleFile is the bundle the shipped roles refer to, so a valid case compiles.
const trustAnchorBundleFile = "1.3.6/bundle.yaml"

// TestInClusterReferenceValidation compiles the shipped bundle with the valueSet kind of one rule replaced by an
// inClusterReference; an empty err accepts it.
func TestInClusterReferenceValidation(t *testing.T) {
	src, err := fs.ReadFile(bundles.FS, shippedBundleFile)
	if err != nil {
		t.Fatal(err)
	}
	anchor, err := fs.ReadFile(bundles.FS, trustAnchorBundleFile)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, kind, err string
	}{
		{"valid", `inClusterReference: {hosts: ["{{ .target.release }}-keycloak", "{{ .host.keycloak }}"], except: ["{{ .host.keycloak }}"], skip: [keycloak]}`, ""},
		{"hosts empty", "inClusterReference: {hosts: []}", "inClusterReference: hosts is empty"},
		{"hosts entry empty", `inClusterReference: {hosts: [""]}`, "inClusterReference: hosts[0]: is empty"},
		{"hosts unknown ref", `inClusterReference: {hosts: ["{{ .host.nope }}"]}`,
			"inClusterReference: hosts[0]: {{ .host.nope }} is neither a foundation nor a reserved ref"},
		{"except unknown ref", `inClusterReference: {hosts: [kc], except: ["{{ .nope }}"]}`,
			"inClusterReference: except[0]: {{ .nope }} is neither a foundation nor a reserved ref"},
		{"skip outside the chart", "inClusterReference: {hosts: [kc], skip: [nope.x]}",
			"inClusterReference: skip[0]"},
		{"skip empty", `inClusterReference: {hosts: [kc], skip: [""]}`, "inClusterReference: skip[0]"},
		{"with distinct", "inClusterReference: {hosts: [kc]}\n    distinct: {prefix: host.}",
			"inClusterReference combines with when only"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if n := strings.Count(string(src), valueSetFragment); n != 1 {
				t.Fatalf("fragment %q occurs %d times, want once", valueSetFragment, n)
			}
			data := strings.Replace(string(src), valueSetFragment, tc.kind, 1)
			_, err := Versions(fstest.MapFS{shippedBundleFile: {Data: []byte(data)}, trustAnchorBundleFile: {Data: anchor}})
			switch {
			case tc.err == "" && err != nil:
				t.Errorf("err = %v, want nil", err)
			case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
				t.Errorf("err = %v, want it to contain %q", err, tc.err)
			}
		})
	}
}

func TestInClusterReferenceResolve(t *testing.T) {
	const (
		release  = "provider"
		inside   = "provider-keycloak"
		external = "keycloak.example.org"
	)
	k := RuleInClusterReference{
		Hosts:  []string{"{{ .target.release }}-keycloak", "{{ .host.keycloak }}"},
		Except: []string{"{{ .keycloak.url }}"},
	}
	reserved := map[string]string{RefTargetRelease: release}
	tests := []struct {
		name     string
		answers  map[string]any
		reserved map[string]string
		want     []string
	}{
		{"both resolve", map[string]any{"host.keycloak": external}, reserved, []string{inside, external}},
		{"unresolved host dropped", map[string]any{}, reserved, []string{inside}},
		{"no release", map[string]any{"host.keycloak": external}, nil, []string{external}},
		{"except URL equal in hostname", map[string]any{"host.keycloak": external,
			"keycloak.url": "http://" + external + ":8443/auth/realms/x"}, reserved, []string{inside}},
		{"except differs in case only", map[string]any{"host.keycloak": external,
			"keycloak.url": "https://KeyCloak.Example.org"}, reserved, []string{inside}},
		{"except a bare hostname", map[string]any{"host.keycloak": external, "keycloak.url": inside}, reserved,
			[]string{external}},
		{"except another host", map[string]any{"host.keycloak": external, "keycloak.url": "https://idp.example.org"},
			reserved, []string{inside, external}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := k.Resolve("r", tc.answers, tc.reserved)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Resolve = %q, want %q", got, tc.want)
			}
		})
	}
}
