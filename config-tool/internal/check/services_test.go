package check

import (
	"os"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/dataspace"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	credentialUnknown   = "service-credential-unknown"
	credentialMissing   = "service-credential-missing"
	routeUnregistered   = "route-service-unregistered"
	servicesAnswer      = "access.policies.services"
	verificationFeature = "access.verification"
	hostVerifier        = "host.verifier"
	hostDataService     = "host.dataService"
	dataServiceID       = "data-service"
	tmfAPIID            = "tmf-api"
	ownServiceID        = "contract-management"
	userCredential      = "UserCredential"
	memberCredential    = "MembershipCredential"
	operatorCredential  = "OperatorCredential"
	marketCredential    = "MarketplaceCredential"
	providerValues      = "../../../k3s/provider.yaml"
	// k3sVerifier is the verifier host the discovery URLs of k3s/provider.yaml name.
	k3sVerifier = "verifier.mp-operations.org"
	// tppRoute is a hand-written TPP-style route whose discovery names tmf-api on k3sVerifier.
	tppRoute = `decentralizedIam:
  odrlAuthorization:
    apisix:
      routes:
        - uri: /*
          host: tpp-data-service.example.org
          plugins:
            openid-connect:
              discovery: https://` + k3sVerifier + `/services/tmf-api/.well-known/openid-configuration
`
	// tmfRegistration registers tmf-api by hand.
	tmfRegistration = `  vcAuthentication:
    vcverifier:
      registration:
        services:
          - id: tmf-api
            defaultOidcScope: default
`
	// k3sDataService is the public host of the data-service routes in k3s/provider.yaml.
	k3sDataService = "mp-data-service.127.0.0.1.nip.io"
	// dataServiceRegistration registers data-service by hand, with no route referencing it.
	dataServiceRegistration = `decentralizedIam:
  vcAuthentication:
    vcverifier:
      registration:
        services:
          - id: data-service
            defaultOidcScope: default
`
)

// servicesProfile is a role's profile with the table gates on and the switches of on applied (other features keep the
// preset's state), with the data space defining types (none: unanswered).
func servicesProfile(role string, types []string, on map[string]bool, rows ...map[string]any) profile.Profile {
	states := map[string]bool{policiesFeature: true, verificationFeature: true}
	for id, v := range on {
		states[id] = v
	}
	p := profile.Profile{Role: role, Features: features(profile.SourceUser, states),
		Answers: map[string]any{domainBase: domain, hostVerifier: k3sVerifier, tirAnswer: tirAddress}}
	if types != nil {
		ts := []any{}
		for _, t := range types {
			ts = append(ts, map[string]any{model.CredentialTypeKey: t})
		}
		p.Answers[dataspace.CredentialTypesID] = ts
	}
	if len(rows) > 0 {
		table := []any{}
		for _, r := range rows {
			table = append(table, r)
		}
		p.Answers[servicesAnswer] = table
	}
	return p
}

// row is a table row with one scope default requiring typ.
func row(id, feature, publicHost, typ string) map[string]any {
	return map[string]any{
		"id": id, "feature": feature, "publicHost": publicHost,
		"address": map[string]any{"host": id, "port": 8080},
		"scopes":  []any{map[string]any{"name": "default", "credentials": []any{map[string]any{"type": typ}}}},
	}
}

// readProvider returns k3s/provider.yaml.
func readProvider(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(providerValues)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestCredentialType pins both credentialType cases (ADR 0046, Decision 7) over the rows whose gates are on: an
// unknown type of a rendered row, and an enabled seed without a credential unless the output already serves it.
func TestCredentialType(t *testing.T) {
	b := shipped(t)
	own := row(ownServiceID, externalFeature, "host.contractManagement", marketCredential)
	picked := row(dataServiceID, scorpioFeature, hostDataService, memberCredential)
	removed := map[string]any{"id": dataServiceID, "removed": true}
	scorpioOn := map[string]bool{scorpioFeature: true}
	ownOn := map[string]bool{externalFeature: true}
	both := map[string]bool{scorpioFeature: true, externalFeature: true}
	userMember := []string{memberCredential, userCredential}
	// k3sHosts is a Scorpio profile whose data service host is the one k3s/provider.yaml routes, as a load derives it.
	k3sHosts := servicesProfile(providerRole, nil, scorpioOn)
	k3sHosts.Answers[hostDataService] = k3sDataService
	// consentOnly registers data-service and references it from a consent-style route only, not from its own host.
	consentOnly := strings.NewReplacer("tpp-data-service.", "mp-data-service-consent.", "/services/tmf-api/",
		"/services/data-service/").Replace(tppRoute) + strings.TrimPrefix(dataServiceRegistration, "decentralizedIam:\n")
	// missingData names the Scorpio seed's preferred type.
	missingData := "service data-service has no credential: the data space does not define " + userCredential
	tests := []struct {
		name   string
		p      profile.Profile
		loaded string
		rule   string
		// want is the message substring of each finding of rule, in order.
		want []string
	}{
		{"own row requires an undefined type", servicesProfile(providerRole, userMember, both, own), "", credentialUnknown,
			[]string{"Service contract-management requires " + marketCredential}},
		{"the type is added", servicesProfile(providerRole, append(userMember, marketCredential), both, own), "",
			credentialUnknown, nil},
		{"the row's feature is off", servicesProfile(providerRole, userMember, scorpioOn, own), "", credentialUnknown, nil},
		{"credential types unanswered", servicesProfile(providerRole, nil, ownOn, own), "", credentialUnknown, nil},
		{"seed, credential types unanswered", servicesProfile(providerRole, nil, scorpioOn), "", credentialMissing,
			[]string{missingData}},
		{"seed, data space lacks its type", servicesProfile(providerRole, []string{memberCredential}, scorpioOn), "",
			credentialMissing, []string{missingData}},
		{"seed, type picked", servicesProfile(providerRole, []string{memberCredential}, scorpioOn, picked), "",
			credentialMissing, nil},
		{"seed, type picked is defined", servicesProfile(providerRole, []string{memberCredential}, scorpioOn, picked), "",
			credentialUnknown, nil},
		{"seed removed", servicesProfile(providerRole, nil, scorpioOn, removed), "", credentialMissing, nil},
		{"seed's feature off", servicesProfile(providerRole, nil, map[string]bool{scorpioFeature: false}), "",
			credentialMissing, nil},
		{"verification off", servicesProfile(providerRole, nil, map[string]bool{scorpioFeature: true, verificationFeature: false}), "",
			credentialMissing, nil},
		{"no role", servicesProfile("", nil, scorpioOn, own), "", credentialMissing, nil},
		{"no role, unknown", servicesProfile("", userMember, both, own), "", credentialUnknown, nil},
		{"loaded provider.yaml serves the seed", k3sHosts, readProvider(t), credentialMissing, nil},
		{"loaded provider.yaml routes another host", servicesProfile(providerRole, nil, scorpioOn), readProvider(t),
			credentialMissing, []string{missingData}},
		{"registration referenced from another host only", servicesProfile(providerRole, nil, scorpioOn), consentOnly,
			credentialMissing, []string{missingData}},
		{"loaded registration without a route", servicesProfile(providerRole, nil, scorpioOn), dataServiceRegistration,
			credentialMissing, []string{missingData}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			opts := loadedOptions(t, tc.loaded)
			if tc.p.Role != "" {
				opts.Catalogue = b
			}
			findings, err := evaluate(t, b, tc.p, opts, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			got := only(findings, tc.rule)
			if len(got) != len(tc.want) {
				t.Fatalf("%s findings = %+v, want %d", tc.rule, got, len(tc.want))
			}
			for i, f := range got {
				if !strings.Contains(f.Message, tc.want[i]) || f.Field != field(servicesAnswer) {
					t.Errorf("finding %d = %+v, want message with %q on %s", i, f, tc.want[i], field(servicesAnswer))
				}
			}
			if blocks := Blocking(findings); len(tc.want) > 0 && !blocks {
				t.Errorf("Blocking = false, want true: %s is an error", tc.rule)
			}
		})
	}
}

// TestServiceReference pins route-service-unregistered: a route of the output whose discovery names a service the
// output does not register warns and never blocks generate.
func TestServiceReference(t *testing.T) {
	b := shipped(t)
	// The Scorpio seed stays off, so service-credential-missing never interferes.
	scorpioOff := map[string]bool{scorpioFeature: false}
	tmforumOn := map[string]bool{scorpioFeature: false, tmforumFeature: true}
	otherHost := strings.Replace(tppRoute, k3sVerifier, "verifier.example.net", 1)
	tests := []struct {
		name   string
		p      profile.Profile
		loaded string
		// want are the warnings' messages substrings.
		want []string
	}{
		{"route without registration", servicesProfile(providerRole, nil, scorpioOff), tppRoute,
			[]string{"tpp-data-service.example.org /* checks credentials against verifier service tmf-api"}},
		{"route without registration, no role", servicesProfile("", nil, scorpioOff), tppRoute,
			[]string{"verifier service tmf-api"}},
		{"registration written by the table", servicesProfile(providerRole, []string{operatorCredential}, tmforumOn), tppRoute, nil},
		{"registration kept as loaded", servicesProfile(providerRole, nil, scorpioOff), tppRoute + tmfRegistration, nil},
		{"discovery on another host", servicesProfile(providerRole, nil, scorpioOff), otherHost, nil},
		{"nothing loaded", servicesProfile(providerRole, nil, scorpioOff), "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			opts := loadedOptions(t, tc.loaded)
			if tc.p.Role != "" {
				opts.Catalogue = b
			}
			findings, err := evaluate(t, b, tc.p, opts, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			got := only(findings, routeUnregistered)
			if len(got) != len(tc.want) {
				t.Fatalf("warnings = %+v, want %d", got, len(tc.want))
			}
			for i, f := range got {
				if !strings.Contains(f.Message, tc.want[i]) || f.Severity != model.SeverityWarning {
					t.Errorf("warning %d = %+v, want a warning with %q", i, f, tc.want[i])
				}
			}
			if len(only(findings, credentialMissing)) > 0 {
				t.Errorf("unexpected %s: %+v", credentialMissing, only(findings, credentialMissing))
			}
			if len(tc.want) > 0 && Blocking(got) {
				t.Error("route-service-unregistered blocks generate")
			}
		})
	}
}
