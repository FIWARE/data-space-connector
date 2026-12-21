package check

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"

	"gopkg.in/yaml.v3"
)

const (
	keycloakDep  = "keycloak"
	otlp         = "otlp"
	vault        = "vault"
	keycloakRefs = "keycloak-external-references"
	otlpRefs     = "otlp-external-references"
	vaultRefs    = "vault-external-references"
	providerFile = "../../../k3s/provider.yaml"
	monitorFile  = "../../../k3s/monitoring.yaml"
	// providerKeycloakHost is the Keycloak host k3s/provider.yaml publishes.
	providerKeycloakHost = "keycloak-provider.127.0.0.1.nip.io"
	externalKeycloak     = "https://sso.example.org"
	nipBase              = "127.0.0.1.nip.io"
	// inClusterToken is the tokenURL k3s/provider.yaml sets, which names the in-cluster Keycloak Service.
	inClusterToken = "http://provider-keycloak:8080/realms/test-realm/protocol/openid-connect/token"
	consentPlugin  = "decentralizedIam.odrlAuthorization.apisix.routes[7].plugins."
)

// externalProfile chooses mode for dep, with answers as the dependency's and given as the Stage 3 answers.
func externalProfile(dep, mode string, answers, given map[string]any) profile.Profile {
	p := targetProfile(given)
	if mode != "" {
		p.Infrastructure = map[string]profile.InfraChoice{dep: {Mode: mode, Answers: answers}}
	}
	return p
}

// readCorpus returns a k3s file, with each old string of edits replaced by the next.
func readCorpus(t *testing.T, file string, edits ...string) string {
	t.Helper()
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	for i := 0; i+1 < len(edits); i += 2 {
		if !strings.Contains(s, edits[i]) {
			t.Fatalf("%s does not hold %q", file, edits[i])
		}
		s = strings.ReplaceAll(s, edits[i], edits[i+1])
	}
	return s
}

// TestExternalReferences pins the three inClusterReference warnings of US-4.5 over the loaded corpus: each fires
// only in its dependency's external mode, at the paths that still name the in-cluster component.
func TestExternalReferences(t *testing.T) {
	b := shipped(t)
	pinned := map[string]any{"host.keycloak": providerKeycloakHost}
	derivedBase := map[string]any{"domain.base": nipBase}
	// publishedAtDerived moves the dashboard's issuer to the host.keycloak domain.base derives.
	publishedAtDerived := []string{"https://" + providerKeycloakHost + "/realms", "https://keycloak." + nipBase + "/realms"}
	deps := map[string]string{keycloakRefs: keycloakDep, otlpRefs: otlp, vaultRefs: vault}
	tests := []struct {
		name  string
		rule  string
		p     profile.Profile
		file  string
		edits []string
		want  []string
	}{
		{name: "keycloak external", rule: keycloakRefs, file: providerFile,
			p: externalProfile(keycloakDep, model.ModeExternal, nil, pinned),
			want: []string{"fdsc-dashboard.auth.config.providers[0].issuer", "fdsc-dashboard.keycloak.url",
				"vcCredentials.issuers[0].issuerURL", "vcCredentials.issuers[0].tokenURL"}},
		{name: "keycloak bundled", rule: keycloakRefs, file: providerFile,
			p: externalProfile(keycloakDep, model.ModeBundled, nil, pinned)},
		{name: "keycloak unset", rule: keycloakRefs, file: providerFile, p: externalProfile(keycloakDep, "", nil, pinned)},
		{name: "keycloak reference edited to the existing one", rule: keycloakRefs, file: providerFile,
			edits: []string{inClusterToken, externalKeycloak + "/realms/test-realm/protocol/openid-connect/token"},
			p:     externalProfile(keycloakDep, model.ModeExternal, nil, pinned),
			want: []string{"fdsc-dashboard.auth.config.providers[0].issuer", "fdsc-dashboard.keycloak.url",
				"vcCredentials.issuers[0].issuerURL"}},
		{name: "existing keycloak at the published host", rule: keycloakRefs, file: providerFile,
			p: externalProfile(keycloakDep, model.ModeExternal, map[string]any{"url": "https://" + providerKeycloakHost}, pinned),
			want: []string{"fdsc-dashboard.keycloak.url", "vcCredentials.issuers[0].issuerURL",
				"vcCredentials.issuers[0].tokenURL"}},
		{name: "derived keycloak host", rule: keycloakRefs, file: providerFile, edits: publishedAtDerived,
			p: externalProfile(keycloakDep, model.ModeExternal, nil, derivedBase),
			want: []string{"fdsc-dashboard.auth.config.providers[0].issuer", "fdsc-dashboard.keycloak.url",
				"vcCredentials.issuers[0].issuerURL", "vcCredentials.issuers[0].tokenURL"}},
		{name: "existing keycloak at the derived host", rule: keycloakRefs, file: providerFile, edits: publishedAtDerived,
			p: externalProfile(keycloakDep, model.ModeExternal, map[string]any{"url": "https://keycloak." + nipBase}, derivedBase),
			want: []string{"fdsc-dashboard.keycloak.url", "vcCredentials.issuers[0].issuerURL",
				"vcCredentials.issuers[0].tokenURL"}},
		{name: "otlp external", rule: otlpRefs, file: providerFile, p: externalProfile(otlp, model.ModeExternal, nil, nil),
			want: []string{consentPlugin + "ext-plugin-post-resp.conf[0].value", consentPlugin + "ext-plugin-pre-req.conf[0].value"}},
		{name: "otlp external, monitoring", rule: otlpRefs, file: monitorFile, p: externalProfile(otlp, model.ModeExternal, nil, nil),
			want: []string{"decentralizedIam.odrlAuthorization.apisix.apisix.pluginAttrs.opentelemetry.collector.address"}},
		{name: "otlp bundled", rule: otlpRefs, file: providerFile, p: externalProfile(otlp, model.ModeBundled, nil, nil)},
		{name: "otlp unset, monitoring", rule: otlpRefs, file: monitorFile, p: externalProfile(otlp, "", nil, nil)},
		{name: "vault external", rule: vaultRefs, file: providerFile, p: externalProfile(vault, model.ModeExternal, nil, nil),
			want: []string{"decentralizedIam.odrlAuthorization.apisix.routes[18].upstream.nodes.provider-vault:8200"}},
		{name: "vault bundled", rule: vaultRefs, file: providerFile, p: externalProfile(vault, model.ModeBundled, nil, nil)},
		{name: "vault route removed", rule: vaultRefs, file: providerFile, edits: []string{"provider-vault:8200", "vault.example.org:8200"},
			p: externalProfile(vault, model.ModeExternal, nil, nil)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			findings, err := evaluate(t, b, tc.p, loadedOptions(t, readCorpus(t, tc.file, tc.edits...)), ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range only(findings, tc.rule) {
				if f.Severity != model.SeverityWarning || f.Field != model.InfrastructureFieldPrefix+deps[tc.rule] {
					t.Errorf("%s: severity %s at %s, want a warning at the dependency", f.Rule, f.Severity, f.Field)
				}
				path, _, _ := strings.Cut(f.Message, " still names ")
				got = append(got, path)
				if strings.HasPrefix(path, keycloakDep+".") {
					t.Errorf("%s warns inside the skipped subtree", path)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("paths = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestExternalCoverage pins how an external switch reaches no-proxy-coverage and ca-coverage: a component the mode
// switches off is neither a service to cover nor a CA consumer.
func TestExternalCoverage(t *testing.T) {
	b := shipped(t)
	derived, err := render.Answers(b, targetProfile(map[string]any{httpsAnswer: proxyURL}))
	if err != nil {
		t.Fatal(err)
	}
	def, _ := derived[noProxyAnswer].(string)
	noCollector := strings.TrimSuffix(def, ",provider-opentelemetry-collector")
	tests := []struct {
		name   string
		rule   string
		dep    string
		mode   string
		loaded string
		// noCollector gives proxy.no without the in-cluster collector.
		noCollector bool
		// want holds the message prefixes the rule reports.
		want []string
	}{
		{name: "renamed keycloak, bundled", rule: noProxyRule, dep: keycloakDep, mode: model.ModeBundled, loaded: keycloakIdp,
			want: []string{"The loaded file renames an in-cluster service to idp (keycloak.fullnameOverride)"}},
		{name: "renamed keycloak, external", rule: noProxyRule, dep: keycloakDep, mode: model.ModeExternal, loaded: keycloakIdp},
		{name: "collector loaded on, otlp unset", rule: noProxyRule, dep: otlp, loaded: enableTracing, noCollector: true,
			want: []string{"No proxy does not cover the in-cluster service provider-opentelemetry-collector"}},
		// A loaded switch pins over the mode's false, so the collector still deploys and still needs covering.
		{name: "collector loaded on, otlp external", rule: noProxyRule, dep: otlp, mode: model.ModeExternal,
			loaded: enableTracing, noCollector: true,
			want: []string{"No proxy does not cover the in-cluster service provider-opentelemetry-collector"}},
		{name: "otlp external", rule: noProxyRule, dep: otlp, mode: model.ModeExternal, noCollector: true},
		{name: "keycloak CA pinned away, bundled", rule: caRule, dep: keycloakDep, mode: model.ModeBundled,
			loaded: keycloakEnv + "/other\n", want: []string{notReached + "Keycloak:"}},
		{name: "keycloak CA pinned away, external", rule: caRule, dep: keycloakDep, mode: model.ModeExternal,
			loaded: keycloakEnv + "/other\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			given := map[string]any{httpsAnswer: proxyURL, caAnswer: caSecret}
			if tc.noCollector {
				given[noProxyAnswer] = noCollector
			}
			p := externalProfile(tc.dep, tc.mode, nil, given)
			findings, err := evaluate(t, b, p, loadedOptions(t, tc.loaded), ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range only(findings, tc.rule) {
				got = append(got, f.Message)
			}
			wantPrefixes(t, tc.rule, got, tc.want)
		})
	}
}

// TestExternalUnset pins the rules that refuse an external mode whose endpoint or Secret is unanswered, so the
// chart's defaults would name the in-cluster component that mode switches off.
func TestExternalUnset(t *testing.T) {
	b := shipped(t)
	const (
		edcFeature     = "dsp.edc"
		tracingFeature = "obs.tracing"
	)
	rules := []string{"vault-address-unset", "vault-secret-unset", "otlp-endpoint-unset", "otlp-insecure-unset",
		"keycloak-url-unset", "keycloak-realm-unset"}
	vaultAnswered := map[string]any{"address": "https://vault.example.org:8200", "secret": "vault-token"}
	otlpAnswered := map[string]any{"endpoint": "https://otlp.example.org:4317", "insecure": false}
	keycloakAnswered := map[string]any{"url": externalKeycloak, "realm": "issuer"}
	tests := []struct {
		name    string
		dep     string
		mode    string
		feature string
		answers map[string]any
		// want holds "<rule> <severity>" per finding.
		want []string
	}{
		{"vault external, unanswered", vault, model.ModeExternal, edcFeature, nil,
			[]string{"vault-address-unset error", "vault-secret-unset error"}},
		{"vault external, address only", vault, model.ModeExternal, edcFeature,
			map[string]any{"address": "https://vault.example.org:8200"}, []string{"vault-secret-unset error"}},
		{"vault external, answered", vault, model.ModeExternal, edcFeature, vaultAnswered, nil},
		{"vault external, edc off", vault, model.ModeExternal, "", nil, nil},
		{"vault bundled", vault, model.ModeBundled, edcFeature, nil, nil},
		{"otlp external, unanswered", otlp, model.ModeExternal, tracingFeature, nil,
			[]string{"otlp-endpoint-unset error", "otlp-insecure-unset warning"}},
		{"otlp external, insecure open", otlp, model.ModeExternal, tracingFeature,
			map[string]any{"endpoint": "https://otlp.example.org:4317"}, []string{"otlp-insecure-unset warning"}},
		{"otlp external, answered", otlp, model.ModeExternal, tracingFeature, otlpAnswered, nil},
		{"otlp external, tracing off", otlp, model.ModeExternal, "", nil, nil},
		{"otlp bundled", otlp, model.ModeBundled, tracingFeature, nil, nil},
		{"keycloak external, unanswered", keycloakDep, model.ModeExternal, "", nil,
			[]string{"keycloak-url-unset warning", "keycloak-realm-unset warning"}},
		{"keycloak external, answered", keycloakDep, model.ModeExternal, "", keycloakAnswered, nil},
		{"keycloak bundled", keycloakDep, model.ModeBundled, "", nil, nil},
		{"no mode", vault, "", edcFeature, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := externalProfile(tc.dep, tc.mode, tc.answers, nil)
			if tc.feature != "" {
				p.Features = map[string]profile.FeatureState{tc.feature: {Enabled: true}}
			}
			findings, err := evaluate(t, b, p, render.Options{}, ownership.Env{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range findings {
				if slices.Contains(rules, f.Rule) {
					got = append(got, f.Rule+" "+string(f.Severity))
				}
			}
			slices.Sort(got)
			want := slices.Sorted(slices.Values(tc.want))
			if !slices.Equal(got, want) {
				t.Errorf("findings = %v, want %v", got, want)
			}
		})
	}
}

// TestVaultExternalTruncatesOwnedList pins that an owned list Vault external shortens drops its loaded tail: over a
// tool-generated file holding today's APISIX ingress, the final values hold each host once, one fewer than loaded.
func TestVaultExternalTruncatesOwnedList(t *testing.T) {
	const (
		apisix      = "decentralizedIam.odrlAuthorization.apisix"
		ownedMarker = "# dsc-config:owned domain.base"
		indent      = "      "
		// loadedHosts is the length of the APISIX hosts lists the render writes without a Vault mode.
		loadedHosts = 13
	)
	b := shipped(t)
	given := map[string]any{"domain.base": "example.org"}
	before, err := render.Render(b, targetProfile(given), render.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ingress := before.Nested()["decentralizedIam"].(map[string]any)["odrlAuthorization"].(map[string]any)["apisix"].(map[string]any)["ingress"]
	body, err := yaml.Marshal(map[string]any{"ingress": ingress})
	if err != nil {
		t.Fatal(err)
	}
	src := roundtrip.HeaderPrefix + "v0.2.0 for chart " + b.Version + "\n" + roundtrip.HeaderOwnedLine + "\n\n" +
		"decentralizedIam:\n  odrlAuthorization:\n    apisix:\n" + indent + ownedMarker + "\n" +
		indent + strings.ReplaceAll(strings.TrimSuffix(string(body), "\n"), "\n", "\n"+indent) + "\n"
	opts := loadedOptions(t, src)
	tree, err := render.Render(b, externalProfile(vault, model.ModeExternal, map[string]any{"address": "https://vault.example.org"}, given), opts)
	if err != nil {
		t.Fatal(err)
	}
	values := newChartValues(tree, opts.Overrides)
	for _, list := range []string{apisix + ".ingress.hosts", apisix + ".ingress.tls[0].hosts"} {
		t.Run(list, func(t *testing.T) {
			path, err := roundtrip.ParsePath(list)
			if err != nil {
				t.Fatal(err)
			}
			if got := tree.Truncated[list]; got != loadedHosts-1 {
				t.Errorf("Truncated[%s] = %d, want %d", list, got, loadedHosts-1)
			}
			if got := values.indices(path); len(got) != loadedHosts-1 {
				t.Errorf("indices = %v, want %d", got, loadedHosts-1)
			}
			seen := map[string]string{}
			values.walkFinal(b, func(p roundtrip.Path, s string) {
				if len(p) <= len(path) || !slices.Equal(p[:len(path)], path) {
					return
				}
				if _, ok := p[len(path)].Index(); !ok || !strings.Contains(s, "example.org") {
					return
				}
				if at, dup := seen[s]; dup && at != p.String() {
					t.Errorf("%s at %s and %s", s, at, p)
				}
				seen[s] = p.String()
			})
			if len(seen) != loadedHosts-1 {
				t.Errorf("final hosts = %v, want %d", seen, loadedHosts-1)
			}
		})
	}
	for _, l := range tree.Leaves {
		if l.Provenance.Pinned && strings.HasPrefix(l.Path.String(), apisix+".ingress") {
			t.Errorf("%s pinned, want the owned ingress re-rendered", l.Path)
		}
	}
}
