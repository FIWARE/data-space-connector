package model

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// requirementsFoundation holds the foundations a requirements row may reference in these tests.
const requirementsFoundation = `foundations:
  - id: ca.privateSecret
    stage: foundations
    type: secretName
    label: Private CA Secret
    help: The Secret holding the CA.
    targets:
      - {path: keycloak.ca, fn: copy, args: ["{{ .ca.privateSecret }}"]}
  - id: ca.mode
    stage: foundations
    type: choice
    label: CA mode
    help: Where the CA comes from.
    options: [{value: private, label: Private}, {value: public, label: Public}]
    targets:
      - {path: keycloak.caMode, fn: copy, args: ["{{ .ca.mode }}"]}
  - id: ca.trust
    stage: foundations
    type: bool
    label: Trust the CA
    help: Whether Keycloak trusts the CA.
    targets:
      - {path: keycloak.caTrust, fn: copy, args: ["{{ .ca.trust }}"]}
`

func readRequirements(row string) (Bundle, error) {
	body := foundationsHead + requirementsFoundation + "requirements:\n  - " + row + "\n"
	bs, err := Versions(fstest.MapFS{fixtureFile: {Data: []byte(body)}})
	if err != nil {
		return Bundle{}, err
	}
	return bs[0], nil
}

func TestRequirementsValidation(t *testing.T) {
	tests := []struct{ name, row, err string }{
		{"unknown kind", `{kind: configMap, name: "{{ .ca.privateSecret }}", key: ca.crt, purpose: p}`, `kind "configMap" is unknown`},
		{"empty key", `{kind: secret, name: "{{ .ca.privateSecret }}", purpose: p}`, "key must be non-empty"},
		{"reserved ref in key", `{kind: secret, name: "{{ .ca.privateSecret }}", key: "{{ .target.release }}-key", purpose: p}`,
			`key "{{ .target.release }}-key" references the reserved target.release`},
		{"unknown ref in key", `{kind: secret, name: "{{ .ca.privateSecret }}", keys: [ca.crt, "{{ .proxy.https }}"], purpose: p}`,
			`key "{{ .proxy.https }}" references proxy.https, which is no foundation`},
		{"broken key template", `{kind: secret, name: "{{ .ca.privateSecret }}", key: "{{ .ca.mode", purpose: p}`, `key "{{ .ca.mode"`},
		{"no purpose", `{kind: secret, name: "{{ .ca.privateSecret }}", key: ca.crt}`, "purpose is missing"},
		{"literal name", `{kind: secret, name: private-ca, key: ca.crt, purpose: p}`, "references no answer"},
		{"reserved ref", `{kind: secret, name: "{{ .target.namespace }}-ca", key: ca.crt, purpose: p}`, "reserved"},
		{"key and keys", `{kind: secret, name: "{{ .ca.privateSecret }}", key: ca.crt, keys: [tls.crt], purpose: p}`, "key and keys are exclusive"},
		{"empty keys entry", `{kind: secret, name: "{{ .ca.privateSecret }}", keys: [tls.crt, ""], purpose: p}`, "key must be non-empty"},
		{"repeated key", `{kind: secret, name: "{{ .ca.privateSecret }}", keys: [tls.crt, tls.crt], purpose: p}`, "keys lists a key twice"},
		{"when without equals", `{kind: secret, name: "{{ .ca.privateSecret }}", key: ca.crt, purpose: p, when: [{id: ca.privateSecret}]}`,
			"when: ca.privateSecret: equals is missing"},
		{"when on no foundation", `{kind: secret, name: "{{ .ca.privateSecret }}", key: ca.crt, purpose: p, when: [{id: proxy.https, equals: x}]}`,
			"when: proxy.https is no foundation"},
		{"when equals no option", `{kind: secret, name: "{{ .ca.privateSecret }}", key: ca.crt, purpose: p, when: [{id: ca.mode, equals: privat}]}`,
			`when: "privat" is not an option of ca.mode`},
		{"when on a bool", `{kind: secret, name: "{{ .ca.privateSecret }}", key: ca.crt, purpose: p, when: [{id: ca.trust, equals: "true"}]}`,
			"when: ca.trust is a bool; a condition compares a string answer"},
		{"unknown answer", `{kind: secret, name: "{{ .proxy.https }}", key: ca.crt, purpose: p}`, "proxy.https, which is no foundation"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readRequirements(tc.row)
			if err == nil || !strings.Contains(err.Error(), fixtureFile) || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("err = %v, want it to name %s and contain %q", err, fixtureFile, tc.err)
			}
		})
	}
}

func TestRequirementResolve(t *testing.T) {
	tests := []struct {
		name, row string
		answers   map[string]any
		want      string
		wantKeys  []string
		ok        bool
	}{
		{"answered", `{kind: secret, name: "{{ .ca.privateSecret }}-ca", key: ca.crt, purpose: p}`,
			map[string]any{"ca.privateSecret": "corp"}, "corp-ca", []string{"ca.crt"}, true},
		{"unanswered", `{kind: secret, name: "{{ .ca.privateSecret }}-ca", key: ca.crt, purpose: p}`,
			map[string]any{}, "", nil, false},
		{"templated key", `{kind: secret, name: "{{ .ca.privateSecret }}", keys: [ca.crt, "{{ .ca.mode }}.pem"], purpose: p}`,
			map[string]any{"ca.privateSecret": "corp", "ca.mode": "private"}, "corp", []string{"ca.crt", "private.pem"}, true},
		{"templated key unresolved", `{kind: secret, name: "{{ .ca.privateSecret }}", keys: [ca.crt, "{{ .ca.mode }}.pem"], purpose: p}`,
			map[string]any{"ca.privateSecret": "corp"}, "", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := readRequirements(tc.row)
			if err != nil {
				t.Fatal(err)
			}
			got, keys, ok, err := b.Requirements()[0].Resolve(tc.answers)
			if err != nil || got != tc.want || ok != tc.ok || !slices.Equal(keys, tc.wantKeys) {
				t.Errorf("Resolve = %q, %v, %v, %v; want %q, %v, %v", got, keys, ok, err, tc.want, tc.wantKeys, tc.ok)
			}
		})
	}
}

func TestRequirementCompiled(t *testing.T) {
	b, err := readRequirements(`{kind: secret, name: "{{ .ca.privateSecret }}-ca", keys: [ca.crt, "{{ .ca.mode }}"], purpose: " The CA. "}`)
	if err != nil {
		t.Fatal(err)
	}
	rs := b.Requirements()
	if len(rs) != 1 || rs[0].Purpose != "The CA." || !slices.Equal(rs[0].Keys, []string{"ca.crt", "{{ .ca.mode }}"}) ||
		!slices.Equal(rs[0].Refs, []string{"ca.mode", "ca.privateSecret"}) {
		t.Fatalf("requirements = %+v, want one trimmed row with key sources and both refs", rs)
	}
}

func TestSingleRef(t *testing.T) {
	tests := []struct {
		src    string
		want   string
		wantOK bool
	}{
		{src: "{{ .infra.vault.tokenKey }}", want: "infra.vault.tokenKey", wantOK: true},
		{src: "{{.ca.privateSecret}}", want: "ca.privateSecret", wantOK: true},
		{src: "ca.crt"},
		{src: "{{ .a }}-{{ .b }}"},
		{src: "prefix-{{ .a }}"},
		{src: `{{ fullname .a "chart" }}`},
		{src: "{{ broken"},
	}
	for _, tc := range tests {
		t.Run(tc.src, func(t *testing.T) {
			got, ok := SingleRef(tc.src)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("SingleRef(%q) = %q, %t, want %q, %t", tc.src, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
