package configuration

import (
	"maps"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	providerChart   = "data-space-connector"
	providerVersion = "10.16.0"
	taChart         = "trust-anchor"
	roleProvider    = "provider"
	roleCustom      = "custom"
	roleOperator    = "operator"
	release         = "dsc"
	namespace       = "dsc"

	tracing        = "obs.tracing"
	sampler        = "obs.tracing.sampler"
	samplerArg     = "obs.tracing.samplerArg"
	propagators    = "obs.tracing.propagators"
	samplerPath    = "tracing.sampler"
	samplerArgPath = "tracing.samplerArg"
	dsConfig       = "dsp.config"
	models         = "dsp.config.supportedModels"
	modelsItemPath = "dataSpaceConfig.supportedModels[0]"
	issuer         = "identity.issuer"
	keycloak       = "keycloak"
	externalMode   = "external"
	statusList     = "identity.statuslist"
	serverDomain   = "identity.statuslist.serverDomain"
	serverPath     = "statusListServer.env.serverDomain"
	domainBase     = "domain.base"
)

var (
	samplerValue = "always_on"
	modelsValue  = []any{"https://example.org/schemas/a.json"}
	tracingAll   = []string{sampler, samplerArg, propagators}
	modelsAll    = []string{models, "dsp.config.supportedProtocols", "dsp.config.authenticationProtocols"}
	statusAll    = []string{"identity.statuslist.signing", "identity.statuslist.signingSecret", serverDomain}
	withDomain   = map[string]any{domainBase: "example.org"}
	overridden   = map[string]any{domainBase: "example.org", serverDomain: "status.example.net"}
)

func shipped(t *testing.T) []model.Bundle {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	return bs
}

// emptyProfile is a data-space-connector profile without a role.
func emptyProfile() profile.Profile {
	return profile.Profile{
		Model:  profile.ModelRef{Chart: providerChart, Version: providerVersion},
		Target: profile.Target{Chart: providerChart, ReleaseName: release, Namespace: namespace},
	}
}

// preset applies role to emptyProfile and then the toggles of set, each as a confirmed user toggle.
func preset(t *testing.T, bs []model.Bundle, role string, set map[string]bool) profile.Profile {
	t.Helper()
	p, _, _, err := emptyProfile().ApplyPreset(bs, role, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, on := range set {
		if p, _, err = p.ToggleFeature(bs, id, on, true, nil); err != nil {
			t.Fatalf("ToggleFeature(%s, %t): %v", id, on, err)
		}
	}
	return p
}

// pagesOf runs Pages over p's catalogue and model bundle among bs, with b replacing the model bundle when given.
func pagesOf(t *testing.T, bs []model.Bundle, p profile.Profile, loaded Loaded, b *model.Bundle) []Page {
	t.Helper()
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	if b == nil {
		b = bundleOf(t, bs, p)
	}
	pages, err := Pages(cat, *b, p, loaded)
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

// bundleOf returns p's model bundle among bs.
func bundleOf(t *testing.T, bs []model.Bundle, p profile.Profile) *model.Bundle {
	t.Helper()
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == p.Model.Chart && b.Version == p.Model.Version })
	if i < 0 {
		t.Fatalf("no bundle %s@%s", p.Model.Chart, p.Model.Version)
	}
	return &bs[i]
}

func features(pages []Page) []string {
	var out []string
	for _, pg := range pages {
		out = append(out, pg.Feature)
	}
	return out
}

func find(t *testing.T, pages []Page, feature string) Page {
	t.Helper()
	i := slices.IndexFunc(pages, func(pg Page) bool { return pg.Feature == feature })
	if i < 0 {
		t.Fatalf("no page %s among %v", feature, features(pages))
	}
	return pages[i]
}

// withRequired returns a copy of the shipped provider bundle where question id of feature is required; the shipped
// data declares no required question.
func withRequired(t *testing.T, bs []model.Bundle, feature, id string) *model.Bundle {
	t.Helper()
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == providerChart && b.Version == providerVersion })
	if i < 0 {
		t.Fatalf("no bundle %s@%s", providerChart, providerVersion)
	}
	b := bs[i]
	b.Features = slices.Clone(b.Features)
	f := slices.IndexFunc(b.Features, func(f model.Feature) bool { return f.ID == feature })
	if f < 0 {
		t.Fatalf("no feature %s", feature)
	}
	b.Features[f].Questions = slices.Clone(b.Features[f].Questions)
	q := slices.IndexFunc(b.Features[f].Questions, func(q model.FeatureQuestion) bool { return model.QuestionID(feature, q.ID) == id })
	if q < 0 {
		t.Fatalf("no question %s", id)
	}
	b.Features[f].Questions[q].Required = true
	return &b
}

// TestPagesOrder: the enabled features get exactly one page each, a feature after the ones it requires, also when
// the catalogue lists a dependant before its requirements.
func TestPagesOrder(t *testing.T) {
	const management = "contract.management"
	bs := shipped(t)
	p := preset(t, bs, roleCustom, map[string]bool{management: true})
	want := []string{"access.policies", "contract.tmforum", management}
	cases := []struct {
		name  string
		first string // moved to the front of the catalogue; empty keeps the shipped order
	}{
		{name: "shipped catalogue"},
		{name: "dependant listed first", first: management},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cat, err := p.FeatureCatalogue(bs)
			if err != nil {
				t.Fatal(err)
			}
			if tc.first != "" {
				i := slices.IndexFunc(cat.Features, func(f model.Feature) bool { return f.ID == tc.first })
				if i < 0 {
					t.Fatalf("no feature %s", tc.first)
				}
				moved := cat.Features[i]
				cat.Features = slices.Insert(slices.Delete(slices.Clone(cat.Features), i, i+1), 0, moved)
			}
			pages, err := Pages(cat, *bundleOf(t, bs, p), p, Loaded{})
			if err != nil {
				t.Fatal(err)
			}
			if got := features(pages); !slices.Equal(got, want) {
				t.Errorf("pages = %v, want %v", got, want)
			}
		})
	}
}

// TestPagesOff: a feature switched off or excluded by a chosen mode has no page.
func TestPagesOff(t *testing.T) {
	bs := shipped(t)
	cases := []struct {
		name    string
		feature string
		set     map[string]bool
		infra   map[string]profile.InfraChoice
	}{
		{name: "disabled", feature: tracing, set: map[string]bool{tracing: false}},
		{name: "excluded", feature: issuer, set: map[string]bool{issuer: true}, infra: map[string]profile.InfraChoice{keycloak: {Mode: externalMode}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if on := features(pagesOf(t, bs, preset(t, bs, roleProvider, map[string]bool{tc.feature: true}), Loaded{}, nil)); !slices.Contains(on, tc.feature) {
				t.Fatalf("control: pages %v lack %s while it is on", on, tc.feature)
			}
			p := preset(t, bs, roleProvider, tc.set)
			p.Infrastructure = tc.infra
			if got := features(pagesOf(t, bs, p, Loaded{}, nil)); slices.Contains(got, tc.feature) {
				t.Errorf("pages %v hold %s", got, tc.feature)
			}
		})
	}
}

// TestPageStatus classifies the questions of one page and derives its status (Decision 5 and 7).
func TestPageStatus(t *testing.T) {
	bs := shipped(t)
	base := preset(t, bs, roleProvider, map[string]bool{tracing: true, dsConfig: true, statusList: true})
	required := withRequired(t, bs, tracing, samplerArg)
	requiredInherited := withRequired(t, bs, statusList, serverDomain)
	cases := []struct {
		name    string
		feature string
		answers map[string]any
		loaded  Loaded
		bundle  *model.Bundle
		want    Page
	}{
		{
			name: "untouched", feature: tracing,
			want: Page{Questions: tracingAll, Status: StatusDefaults},
		},
		{
			name: "one answered", feature: tracing, answers: map[string]any{sampler: samplerValue},
			want: Page{Questions: tracingAll, Answered: []string{sampler}, Status: StatusConfigured},
		},
		{
			name: "required untouched", feature: tracing, bundle: required,
			want: Page{Questions: tracingAll, Missing: []string{samplerArg}, Status: StatusIncomplete},
		},
		{
			name: "required unanswered", feature: tracing, bundle: required, answers: map[string]any{sampler: samplerValue},
			want: Page{Questions: tracingAll, Answered: []string{sampler}, Missing: []string{samplerArg}, Status: StatusIncomplete},
		},
		{
			name: "required answered", feature: tracing, bundle: required, answers: map[string]any{samplerArg: "0.5"},
			want: Page{Questions: tracingAll, Answered: []string{samplerArg}, Status: StatusConfigured},
		},
		{
			name: "required kept", feature: tracing, bundle: required, loaded: Loaded{Pinned: []string{samplerArgPath}},
			want: Page{Questions: tracingAll, Kept: []string{samplerArg}, Status: StatusConfigured},
		},
		{
			name: "kept", feature: tracing, loaded: Loaded{Pinned: []string{samplerPath}},
			want: Page{Questions: tracingAll, Kept: []string{sampler}, Status: StatusConfigured},
		},
		{
			name: "kept wins over an answer", feature: tracing, answers: map[string]any{sampler: samplerValue}, loaded: Loaded{Pinned: []string{samplerPath}},
			want: Page{Questions: tracingAll, Kept: []string{sampler}, Status: StatusConfigured},
		},
		{
			name: "list kept by a pinned item", feature: dsConfig, loaded: Loaded{Pinned: []string{modelsItemPath}},
			want: Page{Questions: modelsAll, Kept: []string{models}, Status: StatusConfigured},
		},
		{
			name: "list underived", feature: dsConfig, loaded: Loaded{Underived: []string{models}},
			want: Page{Questions: modelsAll, Underived: []string{models}, Status: StatusDefaults},
		},
		{
			name: "list underived then answered", feature: dsConfig, answers: map[string]any{models: modelsValue}, loaded: Loaded{Underived: []string{models}},
			want: Page{Questions: modelsAll, Answered: []string{models}, Status: StatusConfigured},
		},
		{
			name: "inherited source unresolved", feature: statusList,
			want: Page{Questions: statusAll, Status: StatusDefaults},
		},
		{
			name: "inherited", feature: statusList, answers: withDomain,
			want: Page{Questions: statusAll, Inherited: []string{serverDomain}, Status: StatusDefaults},
		},
		{
			name: "required inherited", feature: statusList, bundle: requiredInherited, answers: withDomain,
			want: Page{Questions: statusAll, Inherited: []string{serverDomain}, Status: StatusDefaults},
		},
		{
			name: "required inherited source unresolved", feature: statusList, bundle: requiredInherited,
			want: Page{Questions: statusAll, Missing: []string{serverDomain}, Status: StatusIncomplete},
		},
		{
			name: "overridden", feature: statusList, answers: overridden,
			want: Page{Questions: statusAll, Answered: []string{serverDomain}, Overridden: []string{serverDomain}, Status: StatusConfigured},
		},
		{
			name: "kept wins over inherited", feature: statusList, answers: withDomain, loaded: Loaded{Pinned: []string{serverPath}},
			want: Page{Questions: statusAll, Kept: []string{serverDomain}, Status: StatusConfigured},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := base
			p.Answers = tc.answers
			got := find(t, pagesOf(t, bs, p, tc.loaded, tc.bundle), tc.feature)
			tc.want.Feature = tc.feature
			if !equalPage(got, tc.want) {
				t.Errorf("page = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// equalPage compares pages, a nil list equal to an empty one.
func equalPage(a, b Page) bool {
	return a.Feature == b.Feature && a.Status == b.Status && slices.Equal(a.Questions, b.Questions) &&
		slices.Equal(a.Answered, b.Answered) && slices.Equal(a.Kept, b.Kept) &&
		slices.Equal(a.Underived, b.Underived) && slices.Equal(a.Missing, b.Missing) &&
		slices.Equal(a.Inherited, b.Inherited) && slices.Equal(a.Overridden, b.Overridden)
}

// TestPagesWithoutRole: nothing is gated, so a page is a recorded-on feature or one whose question renders.
func TestPagesWithoutRole(t *testing.T) {
	bs := shipped(t)
	cases := []struct {
		name     string
		features map[string]profile.FeatureState
		answers  map[string]any
		loaded   Loaded
		want     []string
	}{
		{name: "nothing recorded"},
		{name: "recorded off", features: map[string]profile.FeatureState{tracing: {Enabled: false, Source: profile.SourceUser}}},
		{name: "recorded on", features: map[string]profile.FeatureState{tracing: {Enabled: true, Source: profile.SourceUser}}, want: []string{tracing}},
		{name: "answered question", answers: map[string]any{models: modelsValue}, want: []string{dsConfig}},
		{name: "kept question", loaded: Loaded{Pinned: []string{samplerPath}}, want: []string{tracing}},
		{name: "underived question", loaded: Loaded{Underived: []string{models}}},
		{name: "inherited question", answers: withDomain},
		{name: "overridden question", answers: overridden, want: []string{statusList}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := emptyProfile()
			p.Features, p.Answers = tc.features, tc.answers
			if got := features(pagesOf(t, bs, p, tc.loaded, nil)); !slices.Equal(got, tc.want) {
				t.Errorf("pages = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestPagesTrustAnchor: an Operator gets pages for trust-anchor features only, in graph order, and the consent
// authority's required questions decide its status.
func TestPagesTrustAnchor(t *testing.T) {
	const (
		registry  = "ta.registry"
		onboard   = "ta.onboarding"
		authority = "consent.authority"
		metrics   = "obs.metrics"
		holder    = "did:web:dataspace-authority.org"
	)
	bs := shipped(t)
	identity := map[string]any{
		authority + ".issuer":       "https://verifier.example.org",
		authority + ".discoveryUrl": "https://verifier.example.org/.well-known/openid-configuration",
		authority + ".holderDid":    holder,
	}
	// OID4VP is on only with the holder key and the credential, so both Secrets are required too.
	required := maps.Clone(identity)
	required[authority+".signingKeySecret"] = "dataspace-authority.org-tls"
	required[authority+".operatorCredentialSecret"] = "vc-operator-credential"
	all := map[string]bool{onboard: true, authority: true, metrics: true}
	tests := []struct {
		name    string
		set     map[string]bool
		answers map[string]any
		want    map[string]Status
		order   []string
	}{
		{name: "the preset", want: map[string]Status{registry: StatusDefaults}, order: []string{registry}},
		{name: "every feature, nothing answered", set: all,
			want: map[string]Status{registry: StatusDefaults, onboard: StatusDefaults, authority: StatusIncomplete,
				metrics: StatusDefaults},
			order: []string{authority, registry, onboard, metrics}},
		{name: "every feature, holder DID without its Secrets", set: all, answers: identity,
			want: map[string]Status{registry: StatusDefaults, onboard: StatusDefaults, authority: StatusIncomplete,
				metrics: StatusDefaults},
			order: []string{authority, registry, onboard, metrics}},
		{name: "every feature, required answered", set: all, answers: required,
			want: map[string]Status{registry: StatusDefaults, onboard: StatusDefaults, authority: StatusConfigured,
				metrics: StatusDefaults},
			order: []string{authority, registry, onboard, metrics}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := preset(t, bs, roleOperator, tc.set)
			if p.Target.Chart != taChart {
				t.Fatalf("role %s targets %s, want %s", roleOperator, p.Target.Chart, taChart)
			}
			p.Answers = tc.answers
			cat, err := p.FeatureCatalogue(bs)
			if err != nil {
				t.Fatal(err)
			}
			pages := pagesOf(t, bs, p, Loaded{}, nil)
			for _, pg := range pages {
				i := slices.IndexFunc(cat.Features, func(f model.Feature) bool { return f.ID == pg.Feature })
				if i < 0 || cat.Features[i].Chart != taChart {
					t.Errorf("page %s is not a %s feature", pg.Feature, taChart)
				}
				if pg.Status != tc.want[pg.Feature] {
					t.Errorf("page %s status = %s, want %s (missing %v)", pg.Feature, pg.Status, tc.want[pg.Feature], pg.Missing)
				}
			}
			if got := features(pages); !slices.Equal(got, tc.order) {
				t.Errorf("pages = %v, want %v", got, tc.order)
			}
		})
	}
}

func TestNeedConfiguration(t *testing.T) {
	questions := []string{sampler}
	cases := []struct {
		name  string
		pages []Page
		want  int
	}{
		{name: "none"},
		{name: "no questions", pages: []Page{{Status: StatusDefaults}}},
		{name: "defaults", pages: []Page{{Questions: questions, Status: StatusDefaults}}, want: 1},
		{name: "incomplete", pages: []Page{{Questions: questions, Status: StatusIncomplete}}, want: 1},
		{name: "configured", pages: []Page{{Questions: questions, Status: StatusConfigured}}},
		{name: "mixed", pages: []Page{
			{Questions: questions, Status: StatusDefaults},
			{Status: StatusDefaults},
			{Questions: questions, Status: StatusConfigured},
			{Questions: questions, Status: StatusIncomplete},
		}, want: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NeedConfiguration(tc.pages); got != tc.want {
				t.Errorf("NeedConfiguration = %d, want %d", got, tc.want)
			}
		})
	}
}
