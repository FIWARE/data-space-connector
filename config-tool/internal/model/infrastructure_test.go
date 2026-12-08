package model

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	validInfrastructure   = "testdata/infrastructure/valid.yaml"
	invalidInfrastructure = "testdata/infrastructure/invalid.yaml"
	modeAnswer            = "infra.certManager.mode"
	issuerAnnotation      = `annotations."cert-manager.io/cluster-issuer"`
)

func TestInfrastructureCompile(t *testing.T) {
	b := loadFixture(t, validInfrastructure)
	declared := make([]string, len(b.Foundations))
	for i, f := range b.Foundations {
		declared[i] = f.ID
	}
	if want := []string{"domain.base", "host.keycloak"}; !reflect.DeepEqual(declared, want) {
		t.Errorf("declared foundations = %v, want %v: the Stage 3 list must not change", declared, want)
	}
	var compiled []string
	for _, f := range b.CompiledFoundations() {
		compiled = append(compiled, f.ID)
	}
	want := []string{
		"domain.base", "host.keycloak",
		modeAnswer, "infra.certManager.type", "infra.certManager.acmeEmail", "infra.certManager.namespace",
		"infra.certManager.issuer", "infra.certManager.secret.apisix", "infra.certManager.secret.keycloak",
		"infra.database.mode", "infra.database.credentials",
	}
	if !reflect.DeepEqual(compiled, want) {
		t.Errorf("CompiledFoundations = %v, want %v", compiled, want)
	}
	if order := b.FoundationOrder(); len(order) != len(want) ||
		slices.Index(order, "infra.certManager.secret.keycloak") < slices.Index(order, "host.keycloak") {
		t.Errorf("FoundationOrder = %v, want every compiled id, each after its refs", order)
	}
	mode, ok := b.Foundation(modeAnswer)
	if !ok || mode.Type != TypeChoice || mode.Stage != StageInfrastructure || mode.HasDefault() {
		t.Fatalf("Foundation(%s) = %+v, %v; want a choice of stage infrastructure without a default", modeAnswer, mode, ok)
	}
	if got := mode.optionValues(); !reflect.DeepEqual(got, knownModes) {
		t.Errorf("mode options = %v, want %v", got, knownModes)
	}
	dep, ok := b.Dependency("certManager")
	if !ok || len(b.Dependencies()) != 2 {
		t.Fatalf("Dependency(certManager) = %v, Dependencies = %d; want it and two", ok, len(b.Dependencies()))
	}
	if cluster, ok := dep.Mode(ModeCluster); !ok || len(cluster.Questions) != 1 || cluster.Questions[0].ID != "issuer" {
		t.Errorf("Mode(cluster) = %+v, %v; want the one question issuer", cluster, ok)
	}
	if _, ok := dep.Mode("hosted"); ok {
		t.Error("Mode(hosted) found a mode the dependency does not offer")
	}
}

// TestInfrastructureTargets pins the When gating, the per-ingress requires and the replacing Secret names.
func TestInfrastructureTargets(t *testing.T) {
	b := loadFixture(t, validInfrastructure)
	modeIs := func(m string) TargetCondition { return TargetCondition{ID: modeAnswer, Equals: m} }
	tests := []struct {
		id       string
		path     string
		fn       Fn
		when     []TargetCondition
		requires []string
		replaces bool
	}{
		{modeAnswer, "cert-manager.enabled", FnConst, []TargetCondition{modeIs(ModeBundled)}, nil, false},
		{modeAnswer, "apisix.ingress." + issuerAnnotation, FnTpl, []TargetCondition{modeIs(ModeBundled)}, []string{"domain.base"}, false},
		{modeAnswer, "keycloak.ingress." + issuerAnnotation, FnCopy, []TargetCondition{modeIs(ModeCluster)}, []string{"host.keycloak"}, false},
		{"infra.certManager.type", "certManagerResources.type", FnCopy, []TargetCondition{modeIs(ModeBundled)}, nil, false},
		{"infra.certManager.acmeEmail", "certManagerResources.acmeEmail", FnCopy,
			[]TargetCondition{modeIs(ModeBundled), {ID: "infra.certManager.type", Equals: "prod"}}, nil, false},
		{"infra.certManager.secret.apisix", "apisix.ingress.tls[0].secretName", FnCopy, []TargetCondition{modeIs(ModeExternal)}, []string{"domain.base"}, true},
		{"infra.certManager.secret.keycloak", "keycloak.ingress.tls[0].secretName", FnCopy, []TargetCondition{modeIs(ModeExternal)}, []string{"host.keycloak"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.id+" "+tc.path+" "+string(tc.fn), func(t *testing.T) {
			f, _ := b.Foundation(tc.id)
			i := slices.IndexFunc(f.Targets, func(ct CompiledTarget) bool {
				return ct.Path.String() == tc.path && ct.Fn == tc.fn && reflect.DeepEqual(ct.When, tc.when)
			})
			if i < 0 {
				t.Fatalf("no %s target at %s with when %v among %+v", tc.fn, tc.path, tc.when, f.Targets)
			}
			if got := f.Targets[i]; !reflect.DeepEqual(got.Requires, tc.requires) || got.Replaces != tc.replaces {
				t.Errorf("requires %v, replaces %v; want %v, %v", got.Requires, got.Replaces, tc.requires, tc.replaces)
			}
		})
	}
}

// TestInfrastructureReplacedDefaults checks that a replacing question derives today's Secret name, only in its mode.
func TestInfrastructureReplacedDefaults(t *testing.T) {
	b := loadFixture(t, validInfrastructure)
	answers := map[string]any{"domain": map[string]any{"base": "example.org"}, "host": map[string]any{"keycloak": "kc.example.org"}}
	tests := []struct {
		id     string
		refs   []string
		source string
		want   string
	}{
		{"infra.certManager.secret.apisix", []string{modeAnswer}, "apisix-provider-tls", "apisix-provider-tls"},
		{"infra.certManager.secret.keycloak", []string{"host.keycloak", modeAnswer}, "{{.host.keycloak}}-tls", "kc.example.org-tls"},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			f, _ := b.Foundation(tc.id)
			if !f.HasDefault() || !reflect.DeepEqual(f.DefaultRefs(), tc.refs) {
				t.Fatalf("default %v with refs %v, want one with refs %v", firstDefault(f).Template(), f.DefaultRefs(), tc.refs)
			}
			if want := []TargetCondition{{ID: modeAnswer, Equals: ModeExternal}}; !reflect.DeepEqual(f.AskedWhen, want) {
				t.Errorf("AskedWhen = %v, want %v", f.AskedWhen, want)
			}
			if got, err := Execute(firstDefault(f).Template(), answers); err != nil || got != tc.want {
				t.Errorf("default = %q, %v; want %q", got, err, tc.want)
			}
			if got := firstDefault(f).Source(); got != tc.source {
				t.Errorf("default source = %q, want %q", got, tc.source)
			}
		})
	}
}

func TestInfrastructureValidation(t *testing.T) {
	testOverrides(t, validInfrastructure, invalidInfrastructure)
}

// testOverrides runs each case of the file invalid: it replaces top-level sections of the bundle valid and expects
// Versions to refuse the result with an error containing the case's err.
func testOverrides(t *testing.T, validFile, invalidFile string) {
	t.Helper()
	valid, err := os.ReadFile(validFile)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(invalidFile)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string               `yaml:"name"`
		Err      string               `yaml:"err"`
		Override map[string]yaml.Node `yaml:"override"`
	}
	if err := yaml.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			var doc yaml.Node
			if err := yaml.Unmarshal(valid, &doc); err != nil {
				t.Fatal(err)
			}
			root := doc.Content[0]
			for k, v := range tc.Override {
				i := slices.IndexFunc(root.Content, func(n *yaml.Node) bool { return n.Value == k })
				if i < 0 || i%2 != 0 {
					t.Fatalf("override %q is no top-level key of %s", k, validFile)
				}
				root.Content[i+1] = &v
			}
			body, err := yaml.Marshal(&doc)
			if err != nil {
				t.Fatal(err)
			}
			_, err = Versions(fstest.MapFS{fixtureFile: {Data: body}})
			if err == nil || !strings.Contains(err.Error(), fixtureFile) || !strings.Contains(err.Error(), tc.Err) {
				t.Errorf("err = %v, want it to name %s and contain %q", err, fixtureFile, tc.Err)
			}
		})
	}
}

func TestInfraFieldAnswer(t *testing.T) {
	b := loadFixture(t, validInfrastructure)
	tests := []struct {
		field string
		id    string
		ok    bool
	}{
		{"infrastructure.certManager", modeAnswer, true},
		{"infrastructure.certManager.issuer", "infra.certManager.issuer", true},
		{"infrastructure.certManager.secret.keycloak", "infra.certManager.secret.keycloak", true},
		{"infrastructure.database", "infra.database.mode", true},
		{"infrastructure.certManager.mode", "", false},
		{"infrastructure.certManager.secret", "", false},
		{"infrastructure.certManager.nope", "", false},
		{"infrastructure.nope", "", false},
		{"infrastructure.", "", false},
		{"infrastructure.certManager.", "", false},
		{"answers.infra.certManager.issuer", "", false},
		{"answers.domain.base", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.field, func(t *testing.T) {
			id, ok := b.InfraFieldAnswer(tc.field)
			if id != tc.id || ok != tc.ok {
				t.Fatalf("InfraFieldAnswer = %q, %v; want %q, %v", id, ok, tc.id, tc.ok)
			}
			if !ok {
				return
			}
			if field, ok := InfraAnswerField(id); !ok || field != tc.field {
				t.Errorf("InfraAnswerField(%s) = %q, %v; want %q", id, field, ok, tc.field)
			}
		})
	}
	for _, id := range []string{"domain.base", "infra.certManager", "infra.", "infrastructure.certManager"} {
		if field, ok := InfraAnswerField(id); ok {
			t.Errorf("InfraAnswerField(%s) = %q, want false", id, field)
		}
	}
}

// TestConstTargetGating refuses a top-level const unless a list index, requires or a mode condition gates it.
func TestConstTargetGating(t *testing.T) {
	const path = "keycloak.enabled"
	when := []TargetCondition{{ID: modeAnswer, Equals: ModeBundled}}
	tests := []struct {
		name     string
		path     string
		requires []string
		when     []TargetCondition
		ok       bool
	}{
		{"ungated", path, nil, nil, false},
		{"mode condition", path, nil, when, true},
		{"requires", path, []string{"domain.base"}, nil, true},
		{"list index", "keycloak.hosts[0]", nil, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := compileTarget("a", Target{Path: tc.path, Fn: FnConst, Args: []any{true}, Requires: tc.requires}, tc.when, []string{"keycloak"})
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok %v", err, tc.ok)
			}
			if err == nil && !reflect.DeepEqual(c.When, tc.when) {
				t.Errorf("When = %v, want %v", c.When, tc.when)
			}
		})
	}
}

// TestCheckTargetPathsWhen accepts a shared leaf only for exclusive targets or a replacing one over an
// unconditional one.
func TestCheckTargetPathsWhen(t *testing.T) {
	const path = "keycloak.ingress.tls[0].secretName"
	p, err := roundtrip.ParsePath(path)
	if err != nil {
		t.Fatal(err)
	}
	target := func(replaces bool, when ...TargetCondition) CompiledTarget {
		return CompiledTarget{Path: p, Fn: FnConst, When: when, Replaces: replaces}
	}
	mode := func(m string) TargetCondition { return TargetCondition{ID: modeAnswer, Equals: m} }
	plain := CompiledFoundation{ID: "host.keycloak", Targets: []CompiledTarget{target(false)}}
	tests := []struct {
		name string
		fs   []CompiledFoundation
		err  string
	}{
		{"distinct modes", []CompiledFoundation{
			{ID: "x", Targets: []CompiledTarget{target(false, mode(ModeBundled))}},
			{ID: "y", Targets: []CompiledTarget{target(false, mode(ModeCluster))}},
		}, ""},
		{"one mode", []CompiledFoundation{
			{ID: "x", Targets: []CompiledTarget{target(false, mode(ModeBundled))}},
			{ID: "y", Targets: []CompiledTarget{target(false, mode(ModeBundled), TargetCondition{ID: "q", Equals: "a"})}},
		}, "already written by foundations[0] targets[0]"},
		{"conditions on different ids", []CompiledFoundation{
			{ID: "x", Targets: []CompiledTarget{target(false, mode(ModeBundled))}},
			{ID: "y", Targets: []CompiledTarget{target(false, TargetCondition{ID: "q", Equals: "a"})}},
		}, "already written"},
		{"Only against When on the same id", []CompiledFoundation{
			{ID: modeAnswer, Targets: []CompiledTarget{{Path: p, Fn: FnConst, Only: ModeCluster}}},
			{ID: "y", Targets: []CompiledTarget{target(false, mode(ModeBundled))}},
		}, ""},
		{"conditioned beside unconditional", []CompiledFoundation{plain, {ID: "y", Targets: []CompiledTarget{target(false, mode(ModeExternal))}}},
			"already written"},
		{"replacing an unconditional target", []CompiledFoundation{plain, {ID: "y", Targets: []CompiledTarget{target(true, mode(ModeExternal))}}}, ""},
		{"replacing first", []CompiledFoundation{{ID: "y", Targets: []CompiledTarget{target(true, mode(ModeExternal))}}, plain}, ""},
		{"replacing nothing", []CompiledFoundation{{ID: "y", Targets: []CompiledTarget{target(true, mode(ModeExternal))}}},
			"replaces no unconditional foundation target"},
		{"replacing a conditioned target", []CompiledFoundation{
			{ID: "x", Targets: []CompiledTarget{target(false, mode(ModeBundled))}},
			{ID: "y", Targets: []CompiledTarget{target(true, mode(ModeExternal))}},
		}, "replaces no unconditional foundation target"},
		{"two replacing in one mode", []CompiledFoundation{plain,
			{ID: "y", Targets: []CompiledTarget{target(true, mode(ModeExternal))}},
			{ID: "z", Targets: []CompiledTarget{target(true, mode(ModeExternal))}},
		}, "already written by foundations[1] targets[0]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := checkTargetPaths(tc.fs)
			switch {
			case tc.err == "" && err != nil:
				t.Fatalf("err = %v, want none", err)
			case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
				t.Fatalf("err = %v, want it to contain %q", err, tc.err)
			}
		})
	}
}

func TestTargetConditionHolds(t *testing.T) {
	c := TargetCondition{ID: modeAnswer, Equals: ModeCluster}
	tests := []struct {
		name    string
		answers map[string]any
		want    bool
	}{
		{"equal", map[string]any{modeAnswer: ModeCluster}, true},
		{"other value", map[string]any{modeAnswer: ModeExternal}, false},
		{"unset", map[string]any{}, false},
		{"not a string", map[string]any{modeAnswer: true}, false},
	}
	for _, tc := range tests {
		if got := c.Holds(tc.answers); got != tc.want {
			t.Errorf("%s: Holds = %v, want %v", tc.name, got, tc.want)
		}
	}
}

const (
	exclusionsFixture = "testdata/infrastructure/exclusions.yaml"
	exclusionsInvalid = "testdata/infrastructure/exclusions-invalid.yaml"
)

func TestExclusionsValidation(t *testing.T) {
	testOverrides(t, exclusionsFixture, exclusionsInvalid)
}

func TestCloseExcludes(t *testing.T) {
	catalogue := []Feature{{ID: "a"}, {ID: "b", Requires: []string{"a"}}, {ID: "c", Requires: []string{"b"}}, {ID: "d"},
		{ID: "e", Requires: []string{"d", "c"}}}
	tests := []struct {
		name     string
		excludes []string
		want     []string
	}{
		{"none", nil, nil},
		{"no dependents", []string{"d"}, []string{"d", "e"}},
		{"direct and transitive", []string{"a"}, []string{"a", "b", "c", "e"}},
		{"from the middle", []string{"b"}, []string{"b", "c", "e"}},
		{"catalogue order", []string{"c", "a"}, []string{"a", "b", "c", "e"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := closeExcludes(tc.excludes, catalogue); !slices.Equal(got, tc.want) {
				t.Errorf("closeExcludes(%v) = %v, want %v", tc.excludes, got, tc.want)
			}
		})
	}
}

func TestBundleExcludedAndOmitted(t *testing.T) {
	b := loadFixture(t, exclusionsFixture)
	dep, _ := b.Dependency("keycloak")
	if m, _ := dep.Mode(ModeExternal); !slices.Equal(m.Excluded, []string{"issuer", "wallets", "eidas"}) {
		t.Errorf("Excluded = %v, want issuer closed over requires", m.Excluded)
	}
	tests := []struct {
		name         string
		modes        map[string]string
		wantExcluded map[string]string
		wantOmitted  map[string]string
	}{
		{"nothing chosen", nil, map[string]string{}, map[string]string{}},
		{"bundled", map[string]string{"keycloak": ModeBundled, "vault": ModeBundled}, map[string]string{}, map[string]string{}},
		{"external keycloak", map[string]string{"keycloak": ModeExternal},
			map[string]string{"issuer": "keycloak", "wallets": "keycloak", "eidas": "keycloak"}, map[string]string{}},
		{"external vault", map[string]string{"vault": ModeExternal}, map[string]string{}, map[string]string{"host.vault": "vault"}},
		{"unknown mode", map[string]string{"keycloak": "hosted"}, map[string]string{}, map[string]string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := b.Excluded(tc.modes); !reflect.DeepEqual(got, tc.wantExcluded) {
				t.Errorf("Excluded = %v, want %v", got, tc.wantExcluded)
			}
			if got := b.Omitted(tc.modes); !reflect.DeepEqual(got, tc.wantOmitted) {
				t.Errorf("Omitted = %v, want %v", got, tc.wantOmitted)
			}
		})
	}
}

// TestOwnExclusionFeatures pins that a mode's own items carry its dependency's features minus the ones it excludes.
func TestOwnExclusionFeatures(t *testing.T) {
	b := loadFixture(t, exclusionsFixture)
	tracing := []string{"tracing"}
	tracingIssuer := []string{"tracing", "issuer"}
	targets := func(id string) [][]string {
		f, _ := b.Foundation(id)
		var out [][]string
		for _, t := range f.Targets {
			out = append(out, t.Features)
		}
		return out
	}
	features := func(id string) []string {
		f, _ := b.Foundation(id)
		return f.Features
	}
	tests := []struct {
		name      string
		got, want any
	}{
		{"mode answer keeps every feature", features(InfraModeID("keycloak")), []string{"issuer", "tracing"}},
		{"excluding mode's targets", targets(InfraModeID("keycloak")), [][]string{tracing}},
		{"question excluding its own feature", features("infra.keycloak.realm"), tracing},
		{"question", features("infra.keycloak.tokenSecret"), tracing},
		{"declared foundation's targets", targets("host.keycloak"), [][]string{{"issuer"}, {"issuer"}}},
		{"ungated dependency's targets, one with its own feature", targets(InfraModeID("vault")),
			[][]string{{"wallets"}, {"wallets", "tracing"}, {"wallets"}}},
		{"question's targets", targets("infra.vault.tokenKey"), [][]string(nil)},
		{"requirement", b.Requirements()[0].Features, tracing},
		{"per-ingress target carries the owner's features", targets(InfraModeID("certs"))[0], tracingIssuer},
		{"per-ingress question carries the owner's features", features("infra.certs.secret.keycloak"), tracingIssuer},
		{"per-ingress question's target", targets("infra.certs.secret.keycloak"), [][]string{tracingIssuer}},
		{"per-ingress requirement", b.Requirements()[1].Features, tracingIssuer},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if !reflect.DeepEqual(tc.got, tc.want) {
				t.Errorf("features = %v, want %v", tc.got, tc.want)
			}
		})
	}
}

func TestDependencyGated(t *testing.T) {
	b := loadFixture(t, exclusionsFixture)
	all := func(string) bool { return true }
	issuerOff := func(f string) bool { return f != "issuer" }
	tests := []struct {
		name  string
		dep   string
		modes map[string]string
		on    func(string) bool
		want  bool
	}{
		{"feature off, no mode", "keycloak", nil, issuerOff, true},
		{"feature off, excluding mode chosen", "keycloak", map[string]string{"keycloak": ModeExternal}, issuerOff, false},
		{"feature on, another mode", "keycloak", map[string]string{"keycloak": ModeBundled}, all, false},
		{"own mode does not excuse another feature", "keycloak", map[string]string{"keycloak": ModeExternal},
			func(f string) bool { return f != "tracing" }, true},
		{"excluded by another dependency", "vault", map[string]string{"keycloak": ModeExternal}, all, true},
		{"not excluded", "vault", map[string]string{"keycloak": ModeBundled}, all, false},
		{"unknown dependency", "ledger", nil, issuerOff, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := b.DependencyGated(tc.dep, tc.modes, tc.on); got != tc.want {
				t.Errorf("DependencyGated = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestModeQuestionElement pins that a question of each of two modes may write one keyed element over a base element
// (ADR 0040): checkElements accepts the two owners because each is gated on its own mode.
func TestModeQuestionElement(t *testing.T) {
	b := loadFixture(t, "../render/testdata/elements-over-base-mode.yaml")
	for id, mode := range map[string]string{"infra.otlp.endpoint": ModeExternal, "infra.otlp.collector": ModeBundled} {
		f, ok := b.Foundation(id)
		if !ok || len(f.Targets) != 1 {
			t.Fatalf("%s = %+v, want one target", id, f)
		}
		got := f.Targets[0]
		want := []TargetCondition{{ID: InfraModeID("otlp"), Equals: mode}}
		if got.Element == nil || got.Element.Key != "OTEL_ENDPOINT" || got.Element.KeyField != "name" || !reflect.DeepEqual(got.When, want) {
			t.Errorf("%s: target = %+v, want element OTEL_ENDPOINT keyed by name, when %v", id, got, want)
		}
	}
}

func TestShippedOwnerSwitches(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(got, func(b Bundle) bool { return b.Chart == chart && b.Latest })
	if i < 0 {
		t.Fatalf("no latest %s bundle", chart)
	}
	want := map[string][]string{
		"certManager":  {"cert-manager.enabled", "certManagerResources.enabled"},
		"postgres":     {"decentralizedIam.vcAuthentication.postgres-operator.enabled"},
		"mongo":        {"mongo-operator.enabled"},
		"otelOperator": {"opentelemetry-operator.enabled"},
	}
	for _, d := range got[i].Infrastructure {
		var paths []string
		for _, p := range d.OwnerSwitches() {
			paths = append(paths, p.String())
		}
		if !reflect.DeepEqual(paths, want[d.ID]) {
			t.Errorf("%s: OwnerSwitches = %v, want %v", d.ID, paths, want[d.ID])
		}
	}
}

func TestCheckImpliedBy(t *testing.T) {
	const dep, tracer, other, collector = "otlp", "tracing", "logging", "collector.enabled"
	catalogue := []Feature{
		{ID: tracer, Needs: []string{dep}, Renders: []Render{{Path: collector, Value: true}}},
		{ID: other},
	}
	modes := []Mode{{ID: ModeBundled}, {ID: ModeExternal, Targets: []ModeTarget{{Target: Target{Path: collector, Fn: FnConst, Args: []any{false}}}}}}
	tests := []struct {
		name        string
		clusterWide bool
		implied     *ImpliedBy
		err         string
	}{
		{"none", false, nil, ""},
		{"valid", false, &ImpliedBy{Mode: ModeBundled, Features: []string{tracer}}, ""},
		{"cluster-wide", true, &ImpliedBy{Mode: ModeBundled, Features: []string{tracer}}, "cluster-wide"},
		{"unknown mode", false, &ImpliedBy{Mode: ModeCluster, Features: []string{tracer}}, `mode "cluster" is not a mode`},
		{"no features", false, &ImpliedBy{Mode: ModeBundled}, "features is missing"},
		{"unknown feature", false, &ImpliedBy{Mode: ModeBundled, Features: []string{"ledger"}}, `feature "ledger" is unknown`},
		{"feature does not need it", false, &ImpliedBy{Mode: ModeBundled, Features: []string{other}}, `feature "logging" is unknown or does not need`},
		{"mode turns the feature's switch off", false, &ImpliedBy{Mode: ModeExternal, Features: []string{tracer}}, "writes collector.enabled false"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := Dependency{ID: dep, ClusterWide: tc.clusterWide, Modes: modes, ImpliedBy: tc.implied}
			err := checkImpliedBy(d, catalogue)
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Errorf("checkImpliedBy = %v, want %q", err, tc.err)
			}
		})
	}
}
