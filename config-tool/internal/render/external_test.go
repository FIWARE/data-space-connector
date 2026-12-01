package render

import (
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

func TestOTLPLoadedLists(t *testing.T) {
	monitoring, err := os.ReadFile(monitoringValues)
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]any{"endpoint": otlpEndpoint}
	_, tree := renderInfra(t, otlp, model.ModeExternal, answers, string(monitoring))
	if len(tree.Withheld) != 0 {
		t.Errorf("withheld = %v, want none", tree.Withheld)
	}
	for _, l := range tree.Leaves {
		// monitoring.yaml switches the in-cluster collector on, which pins that scalar; the lists merge.
		if l.Provenance.Pinned && l.Provenance.Element != "" {
			t.Errorf("%s is pinned, want every element written", l.Path)
		}
	}
	tests := []struct{ list, service string }{
		{chargingEnvVars, "marketplace-charging-backend"},
		{logicProxyEnvVars, "marketplace-logic-proxy"},
	}
	for _, tc := range tests {
		want := []any{env("OTEL_SDK_DISABLED", "false"), env("OTEL_SERVICE_NAME", tc.service),
			env(otelEndpoint, otlpEndpoint), env(otelProtocol, "grpc")}
		if got := at(t, tree, tc.list); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", tc.list, got, want)
		}
	}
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
