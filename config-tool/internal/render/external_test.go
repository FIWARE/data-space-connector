package render

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"gopkg.in/yaml.v3"
)

const (
	vault             = "vault"
	otlp              = "otlp"
	keycloakDep       = "keycloak"
	monitoringValues  = "../../../k3s/monitoring.yaml"
	vaultAddress      = "https://vault.example.org:8200"
	vaultSecret       = "vault-token"
	vaultTokenKey     = "root-token"
	defaultTokenKey   = "token"
	otlpEndpoint      = "https://otlp.example.org:4317"
	otlpHTTP          = "http/protobuf"
	otlpHeaders       = "otlp-headers"
	keycloakURL       = "https://keycloak.example.org"
	keycloakRealm     = "issuer"
	edcVault          = "fdsc-edc.common.config.vault.hashicorp."
	otelEndpoint      = "OTEL_EXPORTER_OTLP_ENDPOINT"
	otelProtocol      = "OTEL_EXPORTER_OTLP_PROTOCOL"
	otelInsecure      = "OTEL_EXPORTER_OTLP_INSECURE"
	quarkusEndpoint   = "QUARKUS_OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"
	quarkusProtocol   = "QUARKUS_OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"
	scorpioEnvVars    = "scorpio.additionalEnvVars"
	edcEnvVars        = "fdsc-edc.common.deployment.additionalEnvVars"
	chargingEnvVars   = "marketplace.bizEcosystemChargingBackend.extraEnvVars"
	inClusterEndpoint = "http://" + release + "-opentelemetry-collector:4317"
)

// otlpLists maps each subchart env list the otlp external mode writes to its endpoint and protocol keys.
var otlpLists = map[string][2]string{
	scorpioEnvVars: {quarkusEndpoint, quarkusProtocol},
	"tm-forum-api.defaultConfig.additionalEnvVars": {otelEndpoint, otelProtocol},
	"contract-management.additionalEnvVars":        {otelEndpoint, otelProtocol},
	chargingEnvVars:                                {otelEndpoint, otelProtocol},
	logicProxyEnvVars:                              {otelEndpoint, otelProtocol},
	edcEnvVars:                                     {otelEndpoint, otelProtocol},
}

// renderInfra renders the shipped bundle for release in namespace with dep in mode, over src when not empty.
func renderInfra(t *testing.T, dep, mode string, answers map[string]any, src string) (model.Bundle, Tree) {
	t.Helper()
	b := providerBundle(t)
	p := profile.Profile{Target: profile.Target{ReleaseName: release, Namespace: namespace}}
	if mode != "" {
		p.Infrastructure = map[string]profile.InfraChoice{dep: {Mode: mode, Answers: answers}}
	}
	var opts Options
	if src != "" {
		root := roundtrip.Path{}
		r, err := load.Load([]byte(src), "values.yaml", []model.Bundle{b}, load.Options{Root: &root, Bundle: &b})
		if err != nil {
			t.Fatal(err)
		}
		opts.Overrides = r
	}
	tree, err := Render(b, p, opts)
	if err != nil {
		t.Fatal(err)
	}
	return b, tree
}

// depLeaves splits the leaves dep's foundations own into scalars by path and keyed elements by list=key, the
// latter holding the element's value field.
func depLeaves(tree Tree, dep string) (scalars, elements map[string]any) {
	scalars, elements = map[string]any{}, map[string]any{}
	for _, l := range tree.Leaves {
		if !strings.HasPrefix(l.Provenance.Foundation, model.InfraIDPrefix+dep+".") || l.Provenance.Origin != "" {
			continue
		}
		if l.Provenance.Element == "" {
			scalars[l.Path.String()] = l.Value
			continue
		}
		if k, _ := l.Path[len(l.Path)-1].Key(); k == "value" {
			elements[l.Path[:len(l.Path)-2].String()+"="+l.Provenance.Element] = l.Value
		}
	}
	return scalars, elements
}

// otlpElements is what external writes into the env lists for endpoint, protocol and, unless empty, insecure.
func otlpElements(endpoint, protocol, insecure string) map[string]any {
	out := map[string]any{}
	if insecure != "" {
		out[edcEnvVars+"="+otelInsecure] = insecure
	}
	for list, keys := range otlpLists {
		out[list+"="+keys[0]], out[list+"="+keys[1]] = endpoint, protocol
	}
	return out
}

func vaultExternal(tokenKey string) map[string]any {
	return map[string]any{
		"vault.enabled": false, "vault.hashicorp.url": vaultAddress, "vault.hashicorp.existingSecret": vaultSecret,
		"vault.hashicorp.existingSecretTokenKey": tokenKey, edcVault + "url": vaultAddress,
		edcVault + "existingSecret": vaultSecret, edcVault + "existingSecretTokenKey": tokenKey,
	}
}

func checkLeaves(t *testing.T, kind string, got, want map[string]any) {
	t.Helper()
	for _, p := range slices.Sorted(maps.Keys(want)) {
		if g, ok := got[p]; !ok || g != want[p] {
			t.Errorf("%s %s = %#v (rendered %t), want %#v", kind, p, g, ok, want[p])
		}
	}
	for _, p := range slices.Sorted(maps.Keys(got)) {
		if _, ok := want[p]; !ok {
			t.Errorf("%s %s = %#v is rendered, want nothing", kind, p, got[p])
		}
	}
}

func TestExternalModeKeySets(t *testing.T) {
	otlpAnswers := map[string]any{"endpoint": otlpEndpoint, "protocol": otlpHTTP, "insecure": true, "headersSecret": otlpHeaders}
	tests := []struct {
		name     string
		dep      string
		mode     string
		answers  map[string]any
		scalars  map[string]any
		elements map[string]any
	}{
		{"vault unset", vault, "", nil, nil, nil},
		{"vault bundled", vault, model.ModeBundled, nil, map[string]any{"vault.enabled": true}, nil},
		{"vault external", vault, model.ModeExternal,
			map[string]any{"address": vaultAddress, "secret": vaultSecret, "tokenKey": vaultTokenKey}, vaultExternal(vaultTokenKey), nil},
		{"vault external, default token key", vault, model.ModeExternal,
			map[string]any{"address": vaultAddress, "secret": vaultSecret}, vaultExternal(defaultTokenKey), nil},
		{"otlp unset", otlp, "", nil, nil, nil},
		{"otlp bundled", otlp, model.ModeBundled, nil, nil, nil},
		{"otlp external", otlp, model.ModeExternal, otlpAnswers,
			map[string]any{"opentelemetry-collector.enabled": false, "tracing.exporter.otlp.endpoint": otlpEndpoint,
				"tracing.exporter.otlp.protocol": otlpHTTP, "tracing.exporter.otlp.insecure": true},
			otlpElements(otlpEndpoint, otlpHTTP, "true")},
		{"otlp external, insecure open", otlp, model.ModeExternal, map[string]any{"endpoint": otlpEndpoint},
			map[string]any{"opentelemetry-collector.enabled": false, "tracing.exporter.otlp.endpoint": otlpEndpoint,
				"tracing.exporter.otlp.protocol": "grpc"},
			otlpElements(otlpEndpoint, "grpc", "")},
		{"keycloak unset", keycloakDep, "", nil, nil, nil},
		{"keycloak bundled", keycloakDep, model.ModeBundled, nil, nil, nil},
		{"keycloak external", keycloakDep, model.ModeExternal, map[string]any{"url": keycloakURL, "realm": keycloakRealm},
			map[string]any{"keycloak.enabled": false}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, tree := renderInfra(t, tc.dep, tc.mode, tc.answers, "")
			scalars, elements := depLeaves(tree, tc.dep)
			checkLeaves(t, "leaf", scalars, tc.scalars)
			checkLeaves(t, "element", elements, tc.elements)
			if tc.mode == "" {
				return
			}
			own := pathStrings(ModeTargets(b, tc.dep, tc.mode))
			for p := range scalars {
				if !slices.Contains(own, p) {
					t.Errorf("%s is rendered but not declared by mode %s", p, tc.mode)
				}
			}
		})
	}
}

// TestOTLPElementsReplaceBase pins that the endpoint and protocol elements take their base element's place and
// every other base element stays, so Helm's list replacement drops nothing of the chart's.
func TestOTLPElementsReplaceBase(t *testing.T) {
	b, tree := renderInfra(t, otlp, model.ModeExternal,
		map[string]any{"endpoint": otlpEndpoint, "protocol": otlpHTTP, "insecure": false}, "")
	set := map[string]string{otelEndpoint: otlpEndpoint, otelProtocol: otlpHTTP, quarkusEndpoint: otlpEndpoint,
		quarkusProtocol: otlpHTTP, otelInsecure: "false"}
	for _, list := range slices.Sorted(maps.Keys(otlpLists)) {
		path, err := roundtrip.ParsePath(list)
		if err != nil {
			t.Fatal(err)
		}
		l, ok := b.List(path)
		if !ok {
			t.Fatalf("no lists entry %s", list)
		}
		want := make([]any, 0, len(l.Base))
		for _, e := range l.Base {
			e := maps.Clone(e)
			if v, ok := set[e["name"].(string)]; ok {
				e["value"] = v
			}
			want = append(want, e)
		}
		if got := at(t, tree, list); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", list, got, want)
		}
	}
}

// TestOTLPLoadedLists pins that the endpoint and protocol elements merge into a loaded list, or into the base when
// the file does not hold the list: each takes its namesake's place or is appended, and every other element stays.
func TestOTLPLoadedLists(t *testing.T) {
	monitoring, err := os.ReadFile(monitoringValues)
	if err != nil {
		t.Fatal(err)
	}
	var loaded any
	if err := yaml.Unmarshal(monitoring, &loaded); err != nil {
		t.Fatal(err)
	}
	answers := map[string]any{"endpoint": otlpEndpoint}
	b, tree := renderInfra(t, otlp, model.ModeExternal, answers, string(monitoring))
	if len(tree.Withheld) != 0 {
		t.Errorf("withheld = %v, want none", tree.Withheld)
	}
	for _, l := range tree.Leaves {
		// monitoring.yaml switches the in-cluster collector on, which pins that scalar; the lists merge.
		if l.Provenance.Pinned && l.Provenance.Element != "" {
			t.Errorf("%s is pinned, want every element written", l.Path)
		}
	}
	for _, list := range []string{chargingEnvVars, logicProxyEnvVars} {
		path := mustPath(t, list)
		from, ok := lookupValue(loaded, path)
		if !ok {
			l, _ := b.List(path)
			from = baseElements(l.Base)
		}
		want := slices.Clone(from.([]any))
		for _, e := range []map[string]any{env(otelEndpoint, otlpEndpoint), env(otelProtocol, "grpc")} {
			i := slices.IndexFunc(want, func(w any) bool { return w.(map[string]any)["name"] == e["name"] })
			if i < 0 {
				want = append(want, e)
				continue
			}
			want[i] = e
		}
		if got := at(t, tree, list); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", list, got, want)
		}
	}
}

// baseElements turns a lists: base into the []any a decoded values file holds.
func baseElements(base []map[string]any) []any {
	out := make([]any, 0, len(base))
	for _, e := range base {
		out = append(out, maps.Clone(e))
	}
	return out
}

// TestOTLPLoadedEndpoint pins the hand-edit rule for an owned element: another value is pinned and reported, the
// chart's own base element is not a hand edit.
func TestOTLPLoadedEndpoint(t *testing.T) {
	const list = "contract-management.additionalEnvVars"
	loaded := func(value string) string {
		return "contract-management:\n  additionalEnvVars:\n    - {name: " + otelEndpoint + ", value: \"" + value + "\"}\n"
	}
	tests := []struct {
		name   string
		value  string
		pinned bool
	}{
		{"in-cluster collector", inClusterEndpoint, true},
		{"chart base", "", false},
		{"same as rendered", otlpEndpoint, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, tree := renderInfra(t, otlp, model.ModeExternal, map[string]any{"endpoint": otlpEndpoint}, loaded(tc.value))
			want := []any{env(otelEndpoint, otlpEndpoint), env(otelProtocol, "grpc")}
			if tc.pinned {
				want[0] = env(otelEndpoint, tc.value)
			}
			if got := at(t, tree, list); !reflect.DeepEqual(got, want) {
				t.Errorf("%s = %#v, want %#v", list, got, want)
			}
			var pinned []Change
			for _, g := range Diff(b, Tree{}, tree).Groups {
				for _, c := range g.Changes {
					if c.Status == StatusPinned {
						pinned = append(pinned, c)
					}
				}
			}
			wantPinned := 0
			if tc.pinned {
				wantPinned = 1
			}
			if len(pinned) != wantPinned {
				t.Fatalf("pinned changes = %v, want %d", pinned, wantPinned)
			}
			if tc.pinned && (pinned[0].Path.String() != list || pinned[0].Element != "name="+otelEndpoint) {
				t.Errorf("pinned change = %s %s, want %s name=%s", pinned[0].Path, pinned[0].Element, list, otelEndpoint)
			}
		})
	}
}

// TestExternalTargetPaths pins that every key the three external modes write is one the umbrella or the subchart
// declares, so no chart key is invented.
func TestExternalTargetPaths(t *testing.T) {
	b := providerBundle(t)
	umbrella, fixtures := parseValues(t, umbrellaValues), subchartFixtures(t)
	for _, dep := range []string{vault, otlp, keycloakDep} {
		for _, r := range ModeTargets(b, dep, model.ModeExternal) {
			if _, _, ok := chartDefault(t, umbrella, fixtures, r.Path); !ok {
				t.Errorf("%s external writes %s, which neither the umbrella nor a subchart fixture declares", dep, r.Path)
			}
		}
	}
}

// renderModes renders the shipped bundle with domain.base answered and the given Stage 4 choices.
func renderModes(t *testing.T, infra map[string]profile.InfraChoice) Tree {
	t.Helper()
	p := profile.Profile{
		Target:         profile.Target{ReleaseName: release, Namespace: namespace},
		Answers:        map[string]any{"domain.base": "example.org"},
		Infrastructure: infra,
	}
	tree, err := Render(providerBundle(t), p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// leavesUnder maps every rendered leaf below prefix to its value.
func leavesUnder(tree Tree, prefix string) map[string]any {
	out := map[string]any{}
	for _, l := range tree.Leaves {
		if s := l.Path.String(); strings.HasPrefix(s, prefix) {
			out[s] = l.Value
		}
	}
	return out
}

// TestKeycloakExternalDropsTargets: Keycloak external renders nothing of the removed Keycloak's database and ingress.
func TestKeycloakExternalDropsTargets(t *testing.T) {
	prefixes := []string{"keycloak.database.", "keycloak.ingress."}
	for _, tc := range []struct {
		mode    string
		renders bool
	}{{model.ModeBundled, true}, {model.ModeExternal, false}} {
		t.Run(tc.mode, func(t *testing.T) {
			tree := renderModes(t, map[string]profile.InfraChoice{
				keycloakDep: {Mode: tc.mode, Answers: map[string]any{"url": keycloakURL, "realm": keycloakRealm}},
				"postgres":  {Mode: model.ModeExternal, Answers: map[string]any{"server": "db.example.org"}},
			})
			for _, prefix := range prefixes {
				if got := leavesUnder(tree, prefix); (len(got) > 0) != tc.renders {
					t.Errorf("%s renders %v, want leaves %v", prefix, got, tc.renders)
				}
			}
		})
	}
}

// TestVaultExternalOmitsHost: Vault external drops the Vault host from the shared APISIX ingress, keeping its lists
// contiguous and its alt-names join free of empty parts; bundled leaves the ingress as without a mode.
func TestVaultExternalOmitsHost(t *testing.T) {
	const (
		ingress   = "decentralizedIam.odrlAuthorization.apisix.ingress."
		altNames  = ingress + `annotations."cert-manager.io/alt-names"`
		vaultHost = "vault.example.org"
		// vaultIndex is the Vault element of the chart's APISIX hosts and TLS hosts lists.
		vaultIndex = 9
		hostsBase  = 13
	)
	hosts := func(leaves map[string]any, list, field string) []any {
		var out []any
		for i := 0; ; i++ {
			v, ok := leaves[fmt.Sprintf("%s%s[%d]%s", ingress, list, i, field)]
			if !ok {
				return out
			}
			out = append(out, v)
		}
	}
	vaultAnswers := map[string]any{"address": vaultAddress}
	today := leavesUnder(renderModes(t, nil), ingress)
	bundled := leavesUnder(renderModes(t, map[string]profile.InfraChoice{vault: {Mode: model.ModeBundled}}), ingress)
	if !reflect.DeepEqual(bundled, today) {
		t.Errorf("bundled ingress = %v, want %v", bundled, today)
	}
	external := leavesUnder(renderModes(t, map[string]profile.InfraChoice{vault: {Mode: model.ModeExternal, Answers: vaultAnswers}}), ingress)
	for _, l := range []struct{ list, field string }{{"hosts", ".host"}, {"tls[0].hosts", ""}} {
		before, after := hosts(today, l.list, l.field), hosts(external, l.list, l.field)
		if len(before) != hostsBase || before[vaultIndex] != vaultHost {
			t.Fatalf("%s without a mode = %v, want %d elements with %s at %d", l.list, before, hostsBase, vaultHost, vaultIndex)
		}
		want := slices.Delete(slices.Clone(before), vaultIndex, vaultIndex+1)
		if !reflect.DeepEqual(after, want) {
			t.Errorf("%s under vault external = %v, want %v", l.list, after, want)
		}
		if _, ok := external[fmt.Sprintf("%s%s[%d]%s", ingress, l.list, hostsBase-1, l.field)]; ok {
			t.Errorf("%s keeps an element at %d", l.list, hostsBase-1)
		}
	}
	names, _ := external[altNames].(string)
	parts := strings.Split(names, ",")
	if slices.Contains(parts, vaultHost) || slices.Contains(parts, "") || len(parts) != hostsBase-1 {
		t.Errorf("alt-names = %q, want %d parts without %s and none empty", names, hostsBase-1, vaultHost)
	}
}

// TestVaultExternalTruncated pins Tree.Truncated: Vault external reports both shortened APISIX host lists, bundled
// reports none, and a hand-edited list, pinned whole, is left to the loaded file.
func TestVaultExternalTruncated(t *testing.T) {
	const (
		ingress = "decentralizedIam.odrlAuthorization.apisix.ingress."
		// compacted is the length of the APISIX host lists without the Vault host.
		compacted = 12
	)
	provider, err := os.ReadFile(providerValues)
	if err != nil {
		t.Fatal(err)
	}
	shortened := map[string]int{ingress + "hosts": compacted, ingress + "tls[0].hosts": compacted}
	for _, tc := range []struct {
		name, mode, src string
		want            map[string]int
	}{
		{"bundled", model.ModeBundled, "", nil},
		{"external", model.ModeExternal, "", shortened},
		{"external over a hand-edited list", model.ModeExternal, string(provider), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := providerBundle(t)
			p := profile.Profile{
				Target:         profile.Target{ReleaseName: release, Namespace: namespace},
				Answers:        map[string]any{"domain.base": "example.org"},
				Infrastructure: map[string]profile.InfraChoice{vault: {Mode: tc.mode, Answers: map[string]any{"address": vaultAddress}}},
			}
			var opts Options
			if tc.src != "" {
				root := roundtrip.Path{}
				r, err := load.Load([]byte(tc.src), "values.yaml", []model.Bundle{b}, load.Options{Root: &root, Bundle: &b})
				if err != nil {
					t.Fatal(err)
				}
				opts.Overrides = r
			}
			tree, err := Render(b, p, opts)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]int{}
			for list, n := range tree.Truncated {
				if strings.HasPrefix(list, ingress) {
					got[list] = n
				}
			}
			if len(got) == 0 {
				got = nil
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Truncated = %v, want %v", got, tc.want)
			}
		})
	}
}
