package ownership

import (
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/detect"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// operatorsFile is the k3s release that owns the cluster-wide operators.
	operatorsFile = "../../../k3s/operators.yaml"
	// postgresSwitch is postgres's chartDefault switch.
	postgresSwitch         = "decentralizedIam.vcAuthentication.postgres-operator.enabled"
	postgresOff            = "decentralizedIam:\n  vcAuthentication:\n    postgres-operator:\n      enabled: false\n"
	postgresOn             = "decentralizedIam:\n  vcAuthentication:\n    postgres-operator:\n      enabled: true\n"
	certManagerOn          = "cert-manager:\n  enabled: true\n"
	certResourcesOn        = "certManagerResources:\n  enabled: true\n"
	certManagerCRDs        = "cert-manager:\n  crds:\n    enabled: true\n"
	mongoOn                = "mongo-operator:\n  enabled: true\n"
	otelOperatorOn         = "opentelemetry-operator:\n  enabled: true\n"
	setCluster             = "set:cluster"
	keep                   = "keep:"
	clear                  = "clear:"
	unsetMode              = ""
	noOrigin        Origin = ""
)

func dependency(t *testing.T, b model.Bundle, id string) model.Dependency {
	t.Helper()
	i := slices.IndexFunc(b.Infrastructure, func(d model.Dependency) bool { return d.ID == id })
	if i < 0 {
		t.Fatalf("no dependency %s", id)
	}
	return b.Infrastructure[i]
}

func readOperators(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(operatorsFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func loadedResult(t *testing.T, src string) *load.Result {
	t.Helper()
	if src == "" {
		return nil
	}
	doc, err := roundtrip.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return &load.Result{Doc: doc}
}

func choice(mode string, source profile.InfraSource) map[string]profile.InfraChoice {
	return map[string]profile.InfraChoice{certManager: {Mode: mode, Source: source}}
}

func TestEffectiveMode(t *testing.T) {
	b := shipped(t)
	sw, err := roundtrip.ParsePath(postgresSwitch)
	if err != nil {
		t.Fatal(err)
	}
	leaf := func(v bool) []render.Leaf { return []render.Leaf{{Path: sw, Value: v}} }
	tests := []struct {
		name       string
		dep        string
		infra      map[string]profile.InfraChoice
		leaves     []render.Leaf
		loaded     string
		wantMode   string
		wantOrigin Origin
	}{
		{"set mode as is", certManager, choice(model.ModeExternal, ""), nil, "", model.ModeExternal, OriginProfile},
		{"set mode beside a loaded switch", certManager, choice(model.ModeCluster, ""), nil, certManagerOn,
			model.ModeCluster, OriginProfile},
		{"postgres unset, key absent", postgres, nil, nil, "", model.ModeBundled, OriginChartDefault},
		{"postgres unset, key true", postgres, nil, leaf(true), "", model.ModeBundled, OriginChartDefault},
		{"postgres unset, key false", postgres, nil, leaf(false), "", unsetMode, noOrigin},
		{"postgres unset, false only loaded", postgres, nil, nil, postgresOff, unsetMode, noOrigin},
		{"no chartDefault", certManager, nil, nil, "", unsetMode, noOrigin},
		{"cert-manager loaded", certManager, nil, nil, certManagerOn, model.ModeBundled, OriginLoaded},
		{"ClusterIssuers loaded", certManager, nil, nil, certResourcesOn, model.ModeBundled, OriginLoaded},
		{"postgres operator loaded", postgres, nil, nil, postgresOn, model.ModeBundled, OriginLoaded},
		{"mongo operator loaded", mongo, nil, nil, mongoOn, model.ModeBundled, OriginLoaded},
		{"otel operator loaded", otelOperator, nil, nil, otelOperatorOn, model.ModeBundled, OriginLoaded},
		{"detected cluster under a loaded switch", certManager, choice(model.ModeCluster, profile.SourceDetected), nil,
			certManagerOn, model.ModeBundled, OriginLoaded},
		{"refused cluster under a loaded switch", certManager, choice(model.ModeCluster, profile.SourceRefused), nil,
			certManagerOn, model.ModeBundled, OriginLoaded},
		{"detected cluster, nothing loaded", certManager, choice(model.ModeCluster, profile.SourceDetected), nil, "",
			model.ModeCluster, OriginProfile},
		{"CRD switch is no owner switch", certManager, nil, nil, certManagerCRDs, unsetMode, noOrigin},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Infrastructure: tc.infra}
			mode, origin := EffectiveMode(dependency(t, b, tc.dep), p, nil, valuesWith(t, tc.leaves, tc.loaded))
			if mode != tc.wantMode || origin != tc.wantOrigin {
				t.Errorf("EffectiveMode = %q, %q, want %q, %q", mode, origin, tc.wantMode, tc.wantOrigin)
			}
		})
	}
}

func TestEffectiveModeImpliedBy(t *testing.T) {
	const otlp, tracing = "otlp", "obs.tracing"
	b := shipped(t)
	tests := []struct {
		name       string
		mode       string
		on         func(string) bool
		wantMode   string
		wantOrigin Origin
	}{
		{"unset, tracing on", "", func(id string) bool { return id == tracing }, model.ModeBundled, OriginChartDefault},
		{"unset, tracing off", "", func(string) bool { return false }, unsetMode, noOrigin},
		{"unset, no feature state", "", nil, unsetMode, noOrigin},
		{"external, tracing on", model.ModeExternal, func(id string) bool { return id == tracing }, model.ModeExternal, OriginProfile},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Infrastructure: map[string]profile.InfraChoice{otlp: {Mode: tc.mode}}}
			mode, origin := EffectiveMode(dependency(t, b, otlp), p, tc.on, valuesWith(t, nil, ""))
			if mode != tc.wantMode || origin != tc.wantOrigin {
				t.Errorf("EffectiveMode = %q, %q, want %q, %q", mode, origin, tc.wantMode, tc.wantOrigin)
			}
		})
	}
}

func TestSettle(t *testing.T) {
	b := shipped(t)
	operatorsSrc := readOperators(t)
	tests := []struct {
		name   string
		infra  map[string]profile.InfraChoice
		loaded string
		kept   bool
	}{
		{"detected cluster, switch loaded true", choice(model.ModeCluster, profile.SourceDetected), operatorsSrc, false},
		{"refused cluster, switch loaded true", choice(model.ModeCluster, profile.SourceRefused), operatorsSrc, false},
		{"the user's cluster", choice(model.ModeCluster, ""), operatorsSrc, true},
		{"detected cluster, switch loaded false", choice(model.ModeCluster, profile.SourceDetected),
			"cert-manager:\n  enabled: false\n", true},
		{"detected cluster, switch absent", choice(model.ModeCluster, profile.SourceDetected), mongoOn, true},
		{"detected cluster, nothing loaded", choice(model.ModeCluster, profile.SourceDetected), "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Infrastructure: tc.infra}
			got := Settle(b, p, loadedResult(t, tc.loaded))
			if _, ok := got.Infrastructure[certManager]; ok != tc.kept {
				t.Errorf("Settle kept the choice = %v, want %v", ok, tc.kept)
			}
			if _, ok := p.Infrastructure[certManager]; !ok {
				t.Error("Settle changed its argument")
			}
		})
	}
}

// actions renders each cluster-wide dependency's suggestion as action:mode; absent when there is none.
func actions(s map[string]detect.Suggestion) map[string]string {
	out := map[string]string{}
	for _, dep := range []string{certManager, postgres, mongo, otelOperator} {
		if x, ok := s[dep]; ok {
			out[dep] = string(x.Action) + ":" + x.Mode
		}
	}
	return out
}

func each(v string) map[string]string {
	return map[string]string{certManager: v, postgres: v, mongo: v, otelOperator: v}
}

func TestSuggest(t *testing.T) {
	b := shipped(t)
	operatorsSrc := readOperators(t)
	providerTarget := target(provider, provider, connector)
	declared := providerTarget
	declared.SharedCluster = true
	operatorsTarget := target(operators, operators, connector)
	operatorsDeclared := operatorsTarget
	operatorsDeclared.SharedCluster = true
	other := rel(operators, operators, connector)
	unannotated := controller("cert-manager", "", false)
	templatePath := func() *cluster.Result {
		return scanOf(append(eachOperator(cluster.StatusFound, unannotated), releaseProbe())...)
	}
	ownUnannotated := func() *cluster.Result {
		return scanOf(append(eachOperator(cluster.StatusFound, unannotated),
			releaseProbe(other, rel(provider, provider, connector)))...)
	}
	helmOperators := scanOf(append(eachOperator(cluster.StatusFound, controller(operators, operators, true)),
		releaseProbe(rel(operators, operators, connector), rel(provider, provider, connector)))...)
	ownBundled := map[string]profile.InfraChoice{certManager: {Mode: model.ModeBundled, Source: profile.SourceDetected}}
	ownScan := scanOf(releaseProbe(rel(provider, provider, connector)),
		probe(certManager, cluster.StatusFound, controller(provider, provider, true)))
	tests := []struct {
		name   string
		target profile.Target
		infra  map[string]profile.InfraChoice
		scan   *cluster.Result
		loaded string
		want   map[string]string
	}{
		{"new configuration, declared", declared, nil, nil, "", each(setCluster)},
		{"untick drops a refused choice", providerTarget, choice(model.ModeCluster, profile.SourceRefused), nil, "",
			map[string]string{certManager: clear}},
		{"untick keeps the user's choice", providerTarget, choice(model.ModeCluster, ""), nil, "", map[string]string{}},
		{"declared keeps the user's bundled", declared, choice(model.ModeBundled, ""), nil, "",
			map[string]string{certManager: keep, postgres: setCluster, mongo: setCluster, otelOperator: setCluster}},
		{"own controller keeps a detected bundled", providerTarget, ownBundled, ownScan, "",
			map[string]string{certManager: "set:bundled", postgres: keep, mongo: keep, otelOperator: keep}},
		{"unverified refusal pre-selects cluster", providerTarget, nil, templatePath(), "", each(setCluster)},
		{"unverified refusal leaves a loaded bundled", providerTarget, nil, templatePath(), mongoOn,
			map[string]string{certManager: setCluster, postgres: keep, mongo: keep, otelOperator: setCluster}},
		{"operators.yaml, declared, no scan", operatorsDeclared, nil, nil, operatorsSrc,
			map[string]string{certManager: keep, postgres: keep, mongo: keep, otelOperator: setCluster}},
		{"operators.yaml, template path", operatorsTarget, nil, templatePath(), operatorsSrc,
			map[string]string{certManager: keep, postgres: keep, mongo: keep, otelOperator: setCluster}},
		{"operators.yaml, Helm path", operatorsTarget, nil, helmOperators, operatorsSrc,
			map[string]string{certManager: keep, postgres: keep, mongo: keep, otelOperator: "set:bundled"}},
		{"ClusterIssuers loaded alone", declared, nil, nil, certResourcesOn,
			map[string]string{certManager: keep, postgres: keep, mongo: setCluster, otelOperator: setCluster}},
		{"reopened file keeps the chart-default postgres", declared, nil, nil, mongoOn,
			map[string]string{certManager: setCluster, postgres: keep, mongo: keep, otelOperator: setCluster}},
		{"reopened file clears a refused postgres", declared,
			map[string]profile.InfraChoice{postgres: {Mode: model.ModeCluster, Source: profile.SourceRefused}}, nil, mongoOn,
			map[string]string{certManager: setCluster, postgres: clear, mongo: keep, otelOperator: setCluster}},
		{"own release in the scan keeps every unverified refusal", providerTarget, nil, ownUnannotated(),
			"", each(keep)},
		{"own installation applied without Helm keeps every unverified refusal", providerTarget, nil,
			scanOf(append(eachOperator(cluster.StatusFound, unannotated),
				releaseProbe(other, labelled(rel(provider, provider, connector))))...), "", each(keep)},
		{"own release in the scan clears a refused cert-manager", providerTarget,
			choice(model.ModeCluster, profile.SourceRefused), ownUnannotated(), "",
			map[string]string{certManager: clear, postgres: keep, mongo: keep, otelOperator: keep}},
		{"verified refusal pre-selects the chart-default postgres of a loaded file", providerTarget, nil,
			scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(other))...), mongoOn,
			map[string]string{certManager: setCluster, postgres: setCluster, mongo: keep, otelOperator: setCluster}},
		{"postgres operator loaded off", declared, nil, nil, postgresOff, each(setCluster)},
		{"operators.yaml, stored detected cluster", operatorsTarget, choice(model.ModeCluster, profile.SourceDetected),
			templatePath(), operatorsSrc,
			map[string]string{certManager: clear, postgres: keep, mongo: keep, otelOperator: setCluster}},
		{"operators.yaml, stored refused cluster", operatorsDeclared, choice(model.ModeCluster, profile.SourceRefused),
			nil, operatorsSrc, map[string]string{certManager: clear, postgres: keep, mongo: keep, otelOperator: setCluster}},
		{"operators.yaml, the user's cluster", operatorsDeclared, choice(model.ModeCluster, ""), nil, operatorsSrc,
			map[string]string{certManager: keep, postgres: keep, mongo: keep, otelOperator: setCluster}},
		{"another release in the scan", providerTarget, nil,
			scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(other))...), "", each(setCluster)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: tc.target, Infrastructure: tc.infra}
			got := Suggest(&b, p, tc.scan, valuesWith(t, nil, tc.loaded))
			if a := actions(got); !reflect.DeepEqual(a, tc.want) {
				t.Errorf("Suggest = %v, want %v", a, tc.want)
			}
			for dep, s := range got {
				if s.Action == detect.ActionSet && s.Mode == model.ModeCluster && len(s.Refused) == 0 && tc.scan == nil {
					t.Errorf("%s: cluster pre-selected without a reason", dep)
				}
			}
		})
	}
}

// TestDeclaredMatchesScan pins that ticking the Stage 1 checkbox reaches the modes a scan with another release gives.
func TestDeclaredMatchesScan(t *testing.T) {
	b := shipped(t)
	providerTarget := target(provider, provider, connector)
	declared := providerTarget
	declared.SharedCluster = true
	scan := scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(rel(operators, operators, connector)))...)
	v := valuesWith(t, nil, "")
	byHand := actions(Suggest(&b, profile.Profile{Target: declared}, nil, v))
	scanned := actions(Suggest(&b, profile.Profile{Target: providerTarget}, scan, v))
	if !reflect.DeepEqual(byHand, scanned) {
		t.Errorf("declared = %v, scanned = %v, want the same modes", byHand, scanned)
	}
}

// TestSuggestRenderedSwitch pins the server's view: the tree rendered from a stored refused postgres cluster writes
// the operator switch false, and Suggest must still clear that choice for a reopened file.
func TestSuggestRenderedSwitch(t *testing.T) {
	b := shipped(t)
	p := profile.Profile{Target: target(provider, provider, connector),
		Infrastructure: map[string]profile.InfraChoice{postgres: {Mode: model.ModeCluster, Source: profile.SourceRefused}}}
	p.Target.SharedCluster = true
	sw, err := roundtrip.ParsePath(postgresSwitch)
	if err != nil {
		t.Fatal(err)
	}
	v := valuesWith(t, []render.Leaf{{Path: sw, Value: false}}, mongoOn)
	if got := actions(Suggest(&b, p, nil, v))[postgres]; got != clear {
		t.Errorf("postgres = %q, want %q", got, clear)
	}
}
