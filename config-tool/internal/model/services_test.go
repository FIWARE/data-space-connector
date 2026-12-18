package model

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"text/template"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	servicesFixture = "testdata/services/valid.yaml"
	servicesAnswer  = "access.policies.services"
	// Lines of servicesFixture the invalid cases replace.
	tableQuestion = "{id: services, label: Protected services, type: serviceTable}"
	tmfSeedHost   = "      publicHost: host.tmfApi\n"
	tmfSeedID     = "    - id: tmf-api\n"
	tmfSeedFeat   = "      feature: contract.tmforum\n"
	sdJWTQuery    = "    dc+sd-jwt: {id: \"{{ .credential.query }}\", meta: {vct_values: [\"{{ .credential.type }}\"]}}\n"
	rewriteLine   = "      proxy-rewrite: {regex_uri: [\"^{{ .row.pathPrefix }}/(.*)\", \"{{ .row.address.path }}/$1\"]}"
	registration  = "element: {id: \"{{ .row.id }}\", defaultOidcScope: \"{{ .row.defaultScope }}\"}"
	hostsLine     = "hosts: [host.dataService, host.tmfApi, host.contractManagement]"
	otherTargets  = "targets: [{path: scorpio.ingress.host, fn: copy, args: [\"{{ .host.other }}\"]}]"
	switchPath    = "decentralizedIam.vcAuthentication.vcverifier.registration.enabled"
	switchLine    = "    enabled: " + switchPath + "\n"
	verifierKeys  = "    keys: [decentralizedIam.vcAuthentication]\n"
	verifierLine  = "verifierHost: host.verifier"
	discoveryURL  = "https://{{ .host.verifier }}/services/"
	rewritePath   = `proxy-rewrite: {uri: "/services/{{ .row.id }}/.well-known/openid-configuration"}`
)

// servicesBundle loads servicesFixture with each old string replaced by its new one.
func servicesBundle(t *testing.T, replace ...string) (Bundle, error) {
	t.Helper()
	data, err := os.ReadFile(servicesFixture)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for i := 0; i < len(replace); i += 2 {
		if !strings.Contains(s, replace[i]) {
			t.Fatalf("fixture has no %q", replace[i])
		}
		s = strings.Replace(s, replace[i], replace[i+1], 1)
	}
	got, err := Versions(fstest.MapFS{fixtureFile: {Data: []byte(s)}})
	if err != nil {
		return Bundle{}, err
	}
	return got[0], nil
}

func TestServicesCompile(t *testing.T) {
	b, err := servicesBundle(t)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := b.Services()
	if !ok {
		t.Fatal("Services() = false")
	}
	if want := []string{"dataspace.tirAddress", "host.verifier"}; !reflect.DeepEqual(c.Refs, want) {
		t.Errorf("Refs = %v, want %v", c.Refs, want)
	}
	if !reflect.DeepEqual(c.RouteOwners, []string{"access.policies"}) || !reflect.DeepEqual(c.RegistrationOwners, []string{"access.verification"}) {
		t.Errorf("owners = %v / %v", c.RouteOwners, c.RegistrationOwners)
	}
	if c.RegistrationSwitch.String() != switchPath {
		t.Errorf("RegistrationSwitch = %s, want %s", c.RegistrationSwitch, switchPath)
	}
	routes, _ := b.List(c.RoutesList)
	if !routes.Table || routes.KeyName() != "host,uri,priority" {
		t.Errorf("routes list = %+v", routes)
	}
	want := ServiceRow{ID: "data-service", Feature: "data.scorpio", Address: ServiceAddress{Host: "data-service-scorpio", Port: 9090},
		Path: DefaultServicePath, PublicHost: "host.dataService", Scopes: []ServiceScope{{Name: "default",
			Credentials: []ServiceCredential{{Type: "UserCredential", Format: FormatJWTVC, Query: "user-query", Issuers: IssuersLocal}}}}}
	if got, _ := c.Seed("data-service"); !reflect.DeepEqual(got, want) {
		t.Errorf("Seed(data-service) = %+v, want %+v", got, want)
	}
	if _, ok := b.Foundation(servicesAnswer); !ok {
		t.Errorf("Foundation(%s) is missing", servicesAnswer)
	}
}

func TestServiceTemplateExpand(t *testing.T) {
	b, err := servicesBundle(t)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := b.Services()
	data := map[string]any{
		RowRef: map[string]any{"id": "orders", "host": "cm.example.org", "path": "/orders/*", "pathPrefix": "/orders",
			"address": map[string]any{"host": "orders.shop", "port": 8080, "path": "/api"}},
		CredentialRef: map[string]any{"type": "UserCredential"},
		"host":        map[string]any{"verifier": "verifier.example.org"},
		"dataspace":   map[string]any{"tirAddress": "https://tir.example.org/"},
	}
	exec := func(t *template.Template) (string, error) {
		var sb strings.Builder
		err := t.Execute(&sb, data)
		return sb.String(), err
	}
	for _, tc := range []struct {
		name string
		tpl  ServiceTemplate
		want string
	}{
		{"protected", c.Protected, `{"host":"cm.example.org","plugins":{"openid-connect":{"client_id":"orders",` +
			`"discovery":"https://verifier.example.org/services/orders/.well-known/openid-configuration"}},` +
			`"upstream":{"nodes":{"orders.shop:8080":1},"type":"roundrobin"},"uri":"/orders/*"}`},
		{"rewrite", c.Rewrite, `{"plugins":{"proxy-rewrite":{"regex_uri":["^/orders/(.*)","/api/$1"]}}}`},
		{"credential", c.Credential, `{"trustedParticipantsLists":["https://tir.example.org"],"type":"UserCredential"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.tpl.Expand(exec)
			if err != nil {
				t.Fatal(err)
			}
			s, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if string(s) != tc.want {
				t.Errorf("Expand = %s\nwant     %s", s, tc.want)
			}
		})
	}
}

func TestServicesValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replace []string
		err     string
	}{
		{"unknown answer ref", []string{"{{ .host.verifier }}", "{{ .host.nowhere }}"}, `references unknown answer "host.nowhere"`},
		{"answer ref renders no text", []string{"trimSlash .dataspace.tirAddress", "trimSlash .dataspace.public"}, "renders no text"},
		{"row field unknown", []string{`uri: "{{ .row.path }}"`, `uri: "{{ .row.nope }}"`}, "row.nope is not available here"},
		{"credential ref outside credentials", []string{"{{ .row.defaultScope }}", "{{ .credential.type }}"}, "credential.type is not available here"},
		{"rewrite reads an answer", []string{"{{ .row.address.path }}/$1", "{{ .host.verifier }}/$1"}, "host.verifier is not available here"},
		{"function other than trimSlash", []string{`uri: "{{ .row.path }}"`, `uri: '{{ printf "%s" .row.path }}'`}, "only {{ .id }} is allowed"},
		{"template does not parse", []string{`uri: "{{ .row.path }}"`, `uri: "{{ .row.path "`}, "routes.protected"},
		{"undeclared list", []string{"    list: decentralizedIam.vcAuthentication.vcverifier.registration.services",
			"    list: decentralizedIam.vcAuthentication.other"}, "is not declared in the lists table"},
		{"registration switch missing", []string{switchLine, ""}, "registration.enabled is missing"},
		{"registration switch inside the list", []string{switchLine, "    enabled: decentralizedIam.vcAuthentication.vcverifier.registration.services.on\n"},
			"overlaps the table list"},
		{"registration switch of another owner", []string{switchLine, "    enabled: decentralizedIam.odrlAuthorization.registration\n"},
			"is owned by [access.policies], the registration list by [access.verification]"},
		{"registration switch also a target", []string{otherTargets, "targets: [{path: " + switchPath + ", fn: copy, args: [\"{{ .host.other }}\"]}]"},
			"is also written by host.other"},
		{"registration switch also a render", []string{verifierKeys, verifierKeys + "    renders: [{path: " + switchPath + ", value: true}]\n"},
			"is also rendered by feature access.verification"},
		{"element without key field", []string{registration, `element: {name: "{{ .row.id }}"}`}, "holds none of its list's key fields id"},
		{"registration sets oidcScopes", []string{registration, `element: {id: "{{ .row.id }}", oidcScopes: {}}`}, "oidcScopes is composed"},
		{"rewrite overwrites the route", []string{rewriteLine, `      openid-connect: {client_id: x}`}, "client_id is already set where it is merged"},
		{"query format missing", []string{sdJWTQuery, ""}, "query: dc+sd-jwt is missing"},
		{"query format unknown", []string{"    dc+sd-jwt:", "    ldp_vc:"}, `query: "ldp_vc" is none of`},
		{"unknown seed feature", []string{tmfSeedFeat, "      feature: contract.nowhere\n"}, "seeds[1].feature"},
		{"seed of the own feature", []string{tmfSeedFeat, "      feature: data.external\n"}, "gates own services"},
		{"seed repeats an id", []string{tmfSeedID, "    - id: data-service\n"}, "repeats seeds[0]"},
		{"seed row invalid", []string{"port: 9090}", "port: 0}"}, "seeds[0].address.port must be an integer"},
		{"seed host off the list", []string{tmfSeedHost, "      publicHost: host.other\n"}, "publicHost must be one of"},
		{"seeds share a host", []string{tmfSeedHost, "      publicHost: host.dataService\n"}, "is already taken by seeded service data-service"},
		{"host not a foundation", []string{hostsLine, "hosts: [host.dataService, host.tmfApi, host.nowhere]"}, `hosts[2]: "host.nowhere" is not a foundation`},
		{"host not an APISIX host", []string{hostsLine, "hosts: [host.dataService, host.tmfApi, host.other]"}, "host.other writes no"},
		{"verifier host missing", []string{verifierLine, ""}, "verifierHost is missing"},
		{"verifier host not an answer", []string{verifierLine, "verifierHost: host.nowhere"}, "the verifierHost"},
		{"discovery off the verifier host", []string{verifierLine, "verifierHost: host.other"}, "want https://{{ .host.other }}/"},
		{"discovery host after a path", []string{discoveryURL, "https://verifier/{{ .host.verifier }}/services/"}, "the verifierHost"},
		{"discovery path drifts", []string{discoveryURL, "https://{{ .host.verifier }}/svc/"}, "the verifierHost and discovery path"},
		{"discovery path without the id", []string{discoveryURL + "{{ .row.id }}",
			discoveryURL + "{{ .row.host }}"}, "the verifierHost and discovery path"},
		{"discovery path suffix drifts", []string{discoveryURL + "{{ .row.id }}/.well-known/openid-configuration",
			discoveryURL + "{{ .row.id }}/.well-known/oidc"}, "the verifierHost and discovery path"},
		{"rewrite path drifts", []string{rewritePath, `proxy-rewrite: {uri: "/svc/{{ .row.id }}/.well-known/openid-configuration"}`},
			"routes.discovery.plugins.proxy-rewrite.uri: want /services/"},
		{"rewrite path missing", []string{rewritePath, `proxy-rewrite: {regex_uri: ["x", "y"]}`}, "routes.discovery.plugins.proxy-rewrite.uri is missing"},
		{"discovery missing", []string{"discovery: \"" + discoveryURL, "issuer: \"" + discoveryURL}, "discovery is missing"},
		{"host repeated", []string{hostsLine, "hosts: [host.dataService, host.tmfApi, host.tmfApi]"}, "is already listed"},
		{"answer not a question", []string{"answer: " + servicesAnswer, "answer: access.policies.nowhere"}, "is not a question"},
		{"answer of another type", []string{"answer: " + servicesAnswer, "answer: dataspace.tirAddress"}, "is a url, not a serviceTable"},
		{"table question with a default", []string{tableQuestion, "{id: services, label: Protected services, type: serviceTable, default: []}"},
			"takes no renders, targets, default or inheritsFrom"},
		{"element target into a table list", []string{otherTargets, "targets: [{path: decentralizedIam.vcAuthentication.vcverifier.registration.services, " +
			"element: {key: x, value: {a: \"{{ .host.other }}\"}}}]"}, "is written by the protected services table"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := servicesBundle(t, tc.replace...)
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("err = %v, want it to contain %q", err, tc.err)
			}
		})
	}
}

func TestServiceTableCheck(t *testing.T) {
	b, err := servicesBundle(t)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := b.Foundation(servicesAnswer)
	const (
		scope = "scopes: [{name: default, credentials: [{type: OperatorCredential}]}]"
		own   = "{id: orders, feature: data.external, address: {host: orders.shop, port: 8080}, publicHost: host.contractManagement, " + scope + "}"
	)
	for _, tc := range []struct {
		name, rows, err string
	}{
		{"empty", "[]", ""},
		{"own service", "[" + own + "]", ""},
		{"edited seed with every field", "[{id: data-service, feature: data.scorpio, address: {host: data-service-scorpio.ns.svc.cluster.local, port: 9090, path: /v2}, " +
			"path: /ngsi-ld/*, publicHost: host.dataService, scopes: [{name: openid legal, credentials: [{type: LegalPersonCredential, format: dc+sd-jwt, " +
			"query: legal, issuers: any}, {type: UserCredential}]}, {name: other, credentials: [{type: OperatorCredential}]}]}]", ""},
		{"own service on a removed seed's host", "[{id: tmf-api, removed: true}, " + strings.Replace(own, "host.contractManagement", "host.tmfApi", 1) + "]", ""},
		{"not a list", "{id: orders}", "must be a list"},
		{"row not a mapping", "[orders]", "[0] must be a mapping"},
		{"id uppercase", "[" + strings.Replace(own, "id: orders", "id: Orders", 1) + "]", "[0].id must be"},
		{"id repeated", "[" + own + ", " + own + "]", "[1].id repeats the id of [0]"},
		{"unknown field", "[" + strings.Replace(own, "id: orders,", "id: orders, extra: 1,", 1) + "]", "has a key other than"},
		{"own row removed", "[{id: orders, removed: true}]", "only a seeded service can be"},
		{"removed with fields", "[{id: tmf-api, removed: true, feature: contract.tmforum}]", "holds only id and removed"},
		{"removed false", "[{id: tmf-api, removed: false}]", "removed may only be true"},
		{"seed edited to another feature", "[{id: tmf-api, feature: data.external, address: {host: a, port: 1}, publicHost: host.tmfApi, " + scope + "}]",
			"must be contract.tmforum"},
		{"own row of a seed's feature", "[" + strings.Replace(own, "data.external", "data.scorpio", 1) + "]", "must be data.external for an own service"},
		{"host off the list", "[" + strings.Replace(own, "host.contractManagement", "host.other", 1) + "]", "publicHost must be one of"},
		{"host of a seed toggled off", "[" + strings.Replace(own, "host.contractManagement", "host.tmfApi", 1) + "]", "already taken by seeded service tmf-api"},
		{"two own rows on one host", "[" + own + ", " + strings.Replace(own, "id: orders", "id: billing", 1) + "]", "already taken by [0]"},
		{"port zero", "[" + strings.Replace(own, "port: 8080", "port: 0", 1) + "]", "port must be an integer from 1 to 65535"},
		{"port too high", "[" + strings.Replace(own, "port: 8080", "port: 65536", 1) + "]", "port must be an integer"},
		{"port fraction", "[" + strings.Replace(own, "port: 8080", "port: 80.5", 1) + "]", "port must be an integer"},
		{"address host underscore", "[" + strings.Replace(own, "orders.shop", "orders_shop", 1) + "]", "address.host must be"},
		{"address host uppercase", "[" + strings.Replace(own, "orders.shop", "Orders.shop", 1) + "]", "address.host must be"},
		{"address path trailing slash", "[" + strings.Replace(own, "port: 8080", "port: 8080, path: /api/", 1) + "]", "address.path must be"},
		{"address path relative", "[" + strings.Replace(own, "port: 8080", "port: 8080, path: api", 1) + "]", "address.path must be"},
		{"path without wildcard", "[" + strings.Replace(own, "publicHost:", "path: /orders, publicHost:", 1) + "]", "[0].path must be"},
		{"path with a space", "[" + strings.Replace(own, "publicHost:", "path: \"/a b/*\", publicHost:", 1) + "]", "[0].path must be"},
		{"no scopes", "[" + strings.Replace(own, scope, "scopes: []", 1) + "]", "scopes must be a non-empty list"},
		{"no credentials", "[" + strings.Replace(own, "credentials: [{type: OperatorCredential}]", "credentials: []", 1) + "]", "credentials must be a non-empty list"},
		{"scope repeated", "[" + strings.Replace(own, scope, "scopes: [{name: a, credentials: [{type: X}]}, {name: a, credentials: [{type: X}]}]", 1) + "]",
			"repeats an earlier scope"},
		{"credential repeated", "[" + strings.Replace(own, "{type: OperatorCredential}", "{type: X}, {type: X}", 1) + "]", "repeats an earlier type"},
		{"query repeated", "[" + strings.Replace(own, "{type: OperatorCredential}", "{type: X, query: q}, {type: Y, query: q}", 1) + "]", "repeats an earlier query id"},
		{"format unknown", "[" + strings.Replace(own, "{type: OperatorCredential}", "{type: X, format: ldp_vc}", 1) + "]", "format must be one of jwt_vc_json, dc+sd-jwt"},
		{"issuers unknown", "[" + strings.Replace(own, "{type: OperatorCredential}", "{type: X, issuers: some}", 1) + "]", "issuers must be one of local, any"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v any
			if err := yaml.Unmarshal([]byte(tc.rows), &v); err != nil {
				t.Fatal(err)
			}
			err := f.Check(v)
			switch {
			case tc.err == "" && err != nil:
				t.Errorf("Check = %v, want nil", err)
			case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
				t.Errorf("Check = %v, want it to contain %q", err, tc.err)
			}
		})
	}
}

func TestDefaultQueryID(t *testing.T) {
	for in, want := range map[string]string{
		"UserCredential":        "user-query",
		"LegalPersonCredential": "legal-person-query",
		"MembershipCredential":  "membership-query",
		"Credential":            "credential-query",
		"VerifiableID":          "verifiable-id-query",
		"eu.europa.ec.PID":      "eu-europa-ec-pid-query",
	} {
		if got := DefaultQueryID(in); got != want {
			t.Errorf("DefaultQueryID(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestCompositeListKey(t *testing.T) {
	var decoded struct {
		One, Many ListKey
	}
	if err := yaml.Unmarshal([]byte("one: id\nmany: [host, uri, priority]\n"), &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded.One, ListKey{"id"}) || !reflect.DeepEqual(decoded.Many, ListKey{"host", "uri", "priority"}) {
		t.Fatalf("decoded = %+v", decoded)
	}
	l := CompiledList{Path: roundtrip.Path{roundtrip.Key("routes")}, Key: decoded.Many}
	for _, tc := range []struct {
		name string
		e    any
		want string
		ok   bool
	}{
		{"every field", map[string]any{"host": "a", "uri": "/*", "priority": 100}, "a /* 100", true},
		{"missing field is empty", map[string]any{"host": "a", "uri": "/*"}, "a /* ", true},
		{"collection field", map[string]any{"host": []any{"a"}, "uri": "/*"}, "", false},
		{"not a mapping", "a", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := l.KeyOf(tc.e); got != tc.want || ok != tc.ok {
				t.Errorf("KeyOf = %q, %v, want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// TestServiceRowAnswer parses rows, writes each back with Answer and parses that again: nothing is lost, and fields at
// their defaults stay out of the answer.
func TestServiceRowAnswer(t *testing.T) {
	for _, tc := range []struct {
		name, rows string
		want       []map[string]any
	}{
		{"defaults left out", "[{id: orders, feature: data.external, address: {host: orders, port: 8080}, path: /*, publicHost: host.tmfApi, " +
			"scopes: [{name: default, credentials: [{type: OperatorCredential, format: jwt_vc_json, query: operator-query, issuers: local}]}]}]",
			[]map[string]any{{"id": "orders", "feature": "data.external", "address": map[string]any{"host": "orders", "port": 8080},
				"publicHost": "host.tmfApi", "scopes": []any{map[string]any{"name": "default", "credentials": []any{map[string]any{"type": "OperatorCredential"}}}}}}},
		{"every field", "[{id: orders, feature: data.external, address: {host: orders, port: 8080, path: /v2}, path: /api/*, publicHost: host.tmfApi, " +
			"scopes: [{name: default, credentials: [{type: LegalPersonCredential, format: dc+sd-jwt, query: legal, issuers: any}]}]}]",
			[]map[string]any{{"id": "orders", "feature": "data.external", "address": map[string]any{"host": "orders", "port": 8080, "path": "/v2"},
				"path": "/api/*", "publicHost": "host.tmfApi", "scopes": []any{map[string]any{"name": "default", "credentials": []any{
					map[string]any{"type": "LegalPersonCredential", "format": FormatSDJWT, "query": "legal", "issuers": IssuersAny}}}}}}},
		{"removed", "[{id: tmf-api, removed: true}]", []map[string]any{{"id": "tmf-api", "removed": true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v any
			if err := yaml.Unmarshal([]byte(tc.rows), &v); err != nil {
				t.Fatal(err)
			}
			rows, err := ParseServiceRows(v)
			if err != nil {
				t.Fatal(err)
			}
			var answers []any
			for i, r := range rows {
				got := r.Answer()
				if !reflect.DeepEqual(got, tc.want[i]) {
					t.Errorf("Answer() = %#v, want %#v", got, tc.want[i])
				}
				answers = append(answers, got)
			}
			again, err := ParseServiceRows(answers)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(again, rows) {
				t.Errorf("reparsed %#v, want %#v", again, rows)
			}
		})
	}
}
