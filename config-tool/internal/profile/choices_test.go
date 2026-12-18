package profile

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	featIssuer        = "identity.issuer"
	featDID           = "identity.did"
	featVerification  = "access.verification"
	featScorpio       = "data.scorpio"
	featRainbow       = "dsp.rainbow"
	featMarketLocal   = "market.local"
	featRegistry      = "ta.registry"
	featOnboarding    = "ta.onboarding"
	featTMForum       = "contract.tmforum"
	featManagement    = "contract.management"
	featPolicies      = "access.policies"
	featExternal      = "data.external"
	featMarketCentral = "market.central"
	featConsent       = "consent.provider"
)

// taFeatures are the catalogue features of chart trust-anchor, sorted.
var taFeatures = []string{"consent.authority", featOnboarding, featRegistry}

// preset applies role to a fresh DSC profile, then the user toggles in sorted order.
func preset(t *testing.T, shipped []model.Bundle, role string, loaded, toggles map[string]bool) Profile {
	t.Helper()
	p, _, _, err := dscProfile().ApplyPreset(shipped, role, loaded)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range sortedKeys(toggles) {
		if p, _, err = p.ToggleFeature(shipped, id, toggles[id], true, nil); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func userState(enabled bool) FeatureState { return FeatureState{Enabled: enabled, Source: SourceUser} }

func depState(enabled bool) FeatureState {
	return FeatureState{Enabled: enabled, Source: SourceDependency}
}

func TestToggleFeature(t *testing.T) {
	shipped := shippedBundles(t)
	management := preset(t, shipped, model.RoleProvider, nil, map[string]bool{featManagement: true})
	tests := []struct {
		name    string
		base    Profile
		id      string
		enabled bool
		// wantDeps are the entries the resolution records besides the toggle itself.
		wantDeps map[string]FeatureState
	}{
		{name: "preset on to user off", base: preset(t, shipped, model.RoleProvider, nil, nil), id: featVerification},
		{name: "preset off to user on", base: preset(t, shipped, model.RoleProvider, nil, nil), id: featRainbow, enabled: true},
		{name: "loaded to user", base: preset(t, shipped, model.RoleProvider, map[string]bool{featScorpio: false}, nil), id: featScorpio, enabled: true},
		{name: "user back to the preset value stays user", base: preset(t, shipped, model.RoleProvider, nil, map[string]bool{featVerification: false}), id: featVerification, enabled: true},
		{name: "absent not-offered feature is added with its requirement", base: preset(t, shipped, model.RoleConsumer, nil, nil),
			id: featMarketLocal, enabled: true, wantDeps: map[string]FeatureState{featTMForum: depState(true)}},
		{name: "registry off takes onboarding with it", base: preset(t, shipped, model.RoleOperator, nil, map[string]bool{featOnboarding: true}),
			id: featRegistry, wantDeps: map[string]FeatureState{featOnboarding: depState(false)}},
		{name: "wallets pull in the issuer", base: preset(t, shipped, model.RoleCustom, nil, nil),
			id: featWallets, enabled: true, wantDeps: map[string]FeatureState{featIssuer: depState(true)}},
		{name: "eIDAS pulls in the issuer", base: preset(t, shipped, model.RoleCustom, nil, nil),
			id: featEIDAS, enabled: true, wantDeps: map[string]FeatureState{featIssuer: depState(true)}},
		{name: "external data pulls in policies", base: preset(t, shipped, model.RoleCustom, nil, nil),
			id: featExternal, enabled: true, wantDeps: map[string]FeatureState{featPolicies: depState(true)}},
		{name: "contract management pulls in both requirements", base: preset(t, shipped, model.RoleCustom, nil, nil),
			id: featManagement, enabled: true, wantDeps: map[string]FeatureState{featTMForum: depState(true), featPolicies: depState(true)}},
		{name: "local marketplace pulls in TM Forum", base: preset(t, shipped, model.RoleCustom, nil, nil),
			id: featMarketLocal, enabled: true, wantDeps: map[string]FeatureState{featTMForum: depState(true)}},
		{name: "central marketplace pulls in TM Forum", base: preset(t, shipped, model.RoleCustom, nil, nil),
			id: featMarketCentral, enabled: true, wantDeps: map[string]FeatureState{featTMForum: depState(true)}},
		{name: "consent provider pulls in policies", base: preset(t, shipped, model.RoleCustom, nil, nil),
			id: featConsent, enabled: true, wantDeps: map[string]FeatureState{featPolicies: depState(true)}},
		{name: "a requirement already on stays as recorded", base: preset(t, shipped, model.RoleProvider, nil, nil),
			id: featExternal, enabled: true},
		{name: "turning a requirement off pushes its dependant out", base: management,
			id: featTMForum, wantDeps: map[string]FeatureState{featManagement: depState(false)}},
		{name: "turning policies off pushes out all three dependants",
			base: preset(t, shipped, model.RoleCustom, nil, map[string]bool{featManagement: true, featExternal: true, featConsent: true}),
			id:   featPolicies, wantDeps: map[string]FeatureState{featManagement: depState(false), featExternal: depState(false), featConsent: depState(false)}},
		{name: "turning the issuer off pushes out wallets and eIDAS",
			base: preset(t, shipped, model.RoleCustom, nil, map[string]bool{featWallets: true, featEIDAS: true}),
			id:   featIssuer, wantDeps: map[string]FeatureState{featWallets: depState(false), featEIDAS: depState(false)}},
		{name: "turning TM Forum off pushes out both marketplaces",
			base: preset(t, shipped, model.RoleCustom, nil, map[string]bool{featMarketLocal: true, featMarketCentral: true}),
			id:   featTMForum, wantDeps: map[string]FeatureState{featMarketLocal: depState(false), featMarketCentral: depState(false)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := maps.Clone(tc.base.Features)
			got, _, err := tc.base.ToggleFeature(shipped, tc.id, tc.enabled, true, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := maps.Clone(before)
			want[tc.id] = userState(tc.enabled)
			maps.Copy(want, tc.wantDeps)
			if !maps.Equal(got.Features, want) {
				t.Errorf("features = %v, want %v", got.Features, want)
			}
			if !maps.Equal(tc.base.Features, before) {
				t.Errorf("input features changed to %v", tc.base.Features)
			}
			if errs := got.Validate(shipped); len(errs) != 0 {
				t.Errorf("Validate = %v, want no errors", errs)
			}
		})
	}
}

// TestToggleFeaturePreview: a change that turns a feature off or moves a toggle the values file set is only previewed
// without confirm; the result is the input itself.
func TestToggleFeaturePreview(t *testing.T) {
	shipped := shippedBundles(t)
	tmforumOff := map[string]bool{featTMForum: false}
	policiesOff := map[string]bool{featPolicies: false}
	tests := []struct {
		name   string
		base   Profile
		loaded map[string]bool
		id     string
		on     bool
		// wantConsent is nil when the toggle needs no consent and is applied.
		wantConsent []string
	}{
		{name: "turning off a requirement", base: preset(t, shipped, model.RoleProvider, nil, map[string]bool{featManagement: true, featMarketLocal: true}),
			id: featTMForum, wantConsent: []string{featManagement, featMarketLocal}},
		{name: "pulling in a loaded-off requirement", base: preset(t, shipped, model.RoleProvider, tmforumOff, nil), loaded: tmforumOff,
			id: featManagement, on: true, wantConsent: []string{featTMForum}},
		{name: "pulling in a recorded loaded-off requirement without the file", base: preset(t, shipped, model.RoleProvider, tmforumOff, nil),
			id: featManagement, on: true, wantConsent: []string{featTMForum}},
		// The loaded off of a not-offered feature is never recorded; only the loaded map tells.
		{name: "pulling in an unrecorded loaded-off requirement", base: preset(t, shipped, model.RoleConsumer, policiesOff, nil), loaded: policiesOff,
			id: featExternal, on: true, wantConsent: []string{featPolicies}},
		{name: "requirement loaded on", base: preset(t, shipped, model.RoleProvider, map[string]bool{featTMForum: true}, nil),
			loaded: map[string]bool{featTMForum: true}, id: featManagement, on: true},
		{name: "no loaded file", base: preset(t, shipped, model.RoleProvider, nil, nil), id: featManagement, on: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in, err := Marshal(tc.base)
			if err != nil {
				t.Fatal(err)
			}
			got, res, err := tc.base.ToggleFeature(shipped, tc.id, tc.on, false, tc.loaded)
			if err != nil {
				t.Fatal(err)
			}
			var consent []string
			for _, c := range res.Consent {
				consent = append(consent, c.Feature)
			}
			if !slices.Equal(consent, tc.wantConsent) {
				t.Errorf("consent = %v, want %v", consent, tc.wantConsent)
			}
			if res.Pending != (tc.wantConsent != nil) {
				t.Errorf("pending = %t, want %t", res.Pending, tc.wantConsent != nil)
			}
			out, err := Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if applied := string(out) != string(in); applied != (tc.wantConsent == nil) {
				t.Errorf("applied = %t, want %t", applied, tc.wantConsent == nil)
			}
			if tc.wantConsent == nil {
				return
			}
			confirmed, done, err := tc.base.ToggleFeature(shipped, tc.id, tc.on, true, tc.loaded)
			if err != nil {
				t.Fatal(err)
			}
			if done.Pending {
				t.Error("confirmed toggle is still pending")
			}
			for _, id := range tc.wantConsent {
				if f := confirmed.Features[id]; f.Source != SourceDependency {
					t.Errorf("confirmed %s = %+v, want source %s", id, f, SourceDependency)
				}
			}
		})
	}
}

// TestToggleFeatureKeepsAnswers: toggles never touch answers, open questions or Stage 4 choices, so re-enabling a
// feature finds its configuration again.
func TestToggleFeatureKeepsAnswers(t *testing.T) {
	shipped := shippedBundles(t)
	start := preset(t, shipped, model.RoleProvider, nil, map[string]bool{featMarketLocal: true}).SetInfraMode(depMongo, model.ModeBundled)
	start.Answers = map[string]any{answerMarketHost: "market.example.org"}
	start.Open = []OpenQuestion{{answersFieldPrefix + answerDomain}}
	off, _, err := start.ToggleFeature(shipped, featMarketLocal, false, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	on, _, err := off.ToggleFeature(shipped, featMarketLocal, true, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Profile{off, on} {
		if !reflect.DeepEqual(p.Answers, start.Answers) || !reflect.DeepEqual(p.Open, start.Open) || !reflect.DeepEqual(p.Infrastructure, start.Infrastructure) {
			t.Errorf("answers %v, open %v, infrastructure %v; want them unchanged", p.Answers, p.Open, p.Infrastructure)
		}
	}
	if !maps.Equal(on.Features, start.Features) {
		t.Errorf("features after the round trip = %v, want %v", on.Features, start.Features)
	}
}

func TestToggleFeatureRefuses(t *testing.T) {
	shipped := shippedBundles(t)
	provider := preset(t, shipped, model.RoleProvider, nil, nil)
	tests := []struct {
		name    string
		base    Profile
		id      string
		wantErr error
	}{
		{"no role", dscProfile(), featVerification, ErrNoRole},
		{"unknown feature", provider, "no.such", ErrUnknownFeature},
		{"provider and a trust-anchor feature", provider, featRegistry, ErrFeatureOfOtherChart},
		{"operator and a DSC feature", preset(t, shipped, model.RoleOperator, nil, nil), featVerification, ErrFeatureOfOtherChart},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := tc.base.ToggleFeature(shipped, tc.id, true, true, nil)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if !reflect.DeepEqual(got, tc.base) {
				t.Errorf("profile = %+v, want it unchanged", got)
			}
		})
	}
}

func TestFeatureChoices(t *testing.T) {
	shipped := shippedBundles(t)
	consumer := preset(t, shipped, model.RoleConsumer, map[string]bool{featRainbow: true},
		map[string]bool{featIssuer: false, featMarketLocal: true, featDID: true})
	bare := preset(t, shipped, model.RoleProvider, nil, nil)
	bare.Features = nil
	tests := []struct {
		name string
		p    Profile
		want FeatureChoice
	}{
		{"recommended turned off by the user", consumer,
			FeatureChoice{ID: featIssuer, Offer: model.OfferRequired, Preset: true, Enabled: false, Deliberate: true, Source: SourceUser}},
		{"not-offered turned on by the user", consumer,
			FeatureChoice{ID: featMarketLocal, Offer: model.OfferNotOffered, Enabled: true, Deliberate: true, Source: SourceUser}},
		{"available turned on by the values file", consumer,
			FeatureChoice{ID: featRainbow, Offer: model.OfferAvailable, Enabled: true, Deliberate: true, Source: SourceLoaded}},
		{"user choice equal to the preset", consumer,
			FeatureChoice{ID: featDID, Offer: model.OfferRequired, Preset: true, Enabled: true, Source: SourceUser}},
		{"absent not-offered feature", consumer,
			FeatureChoice{ID: featScorpio, Offer: model.OfferNotOffered, Source: SourcePreset}},
		{"absent recommended feature", bare,
			FeatureChoice{ID: featVerification, Offer: model.OfferRequired, Preset: true, Enabled: true, Source: SourcePreset}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			choices, err := tc.p.FeatureChoices(shipped)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(choices, func(c FeatureChoice) bool { return c.ID == tc.want.ID })
			if i < 0 {
				t.Fatalf("no choice for %s in %v", tc.want.ID, choices)
			}
			if !reflect.DeepEqual(choices[i], tc.want) {
				t.Errorf("choice = %+v, want %+v", choices[i], tc.want)
			}
		})
	}
}

func TestFeatureChoicesScope(t *testing.T) {
	shipped := shippedBundles(t)
	cat, err := model.RoleCatalogue(shipped, dscChart, latest)
	if err != nil {
		t.Fatal(err)
	}
	var dscFeatures []string
	for _, f := range cat.Features {
		if !slices.Contains(taFeatures, f.ID) {
			dscFeatures = append(dscFeatures, f.ID)
		}
	}
	tests := []struct {
		role string
		want []string
	}{
		{model.RoleConsumer, dscFeatures},
		{model.RoleProvider, dscFeatures},
		{model.RoleCustom, dscFeatures},
		// obs.metrics is a catalogue feature with a trust-anchor body (ADR 0048).
		{model.RoleOperator, []string{"consent.authority", "obs.metrics", "ta.onboarding", featRegistry}},
	}
	for _, tc := range tests {
		t.Run(tc.role, func(t *testing.T) {
			choices, err := preset(t, shipped, tc.role, nil, nil).FeatureChoices(shipped)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, c := range choices {
				ids = append(ids, c.ID)
			}
			// Catalogue order for the DSC chart; the trust-anchor list is compared as a set.
			if tc.role == model.RoleOperator {
				slices.Sort(ids)
			}
			if !slices.Equal(ids, tc.want) {
				t.Errorf("choices = %v, want %v", ids, tc.want)
			}
		})
	}
	if _, err := dscProfile().FeatureChoices(shipped); !errors.Is(err, ErrNoRole) {
		t.Errorf("without a role: err = %v, want %v", err, ErrNoRole)
	}
}

func TestValidateFeatureScopeAndSource(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		role    string
		id      string
		source  FeatureSource
		wantErr string
	}{
		{model.RoleConsumer, featScorpio, SourceUser, ""},
		{model.RoleConsumer, featScorpio, SourceLoaded, ""},
		{model.RoleConsumer, featScorpio, SourceDependency, ""},
		{model.RoleConsumer, featScorpio, "magic", `source "magic" is unknown`},
		{model.RoleConsumer, featScorpio, SourcePreset, "cannot come from the preset"},
		{model.RoleProvider, featRegistry, SourcePreset, "sets values of chart trust-anchor"},
		{model.RoleProvider, featRegistry, SourceLoaded, "sets values of chart trust-anchor"},
		{model.RoleProvider, featRegistry, SourceUser, "sets values of chart trust-anchor"},
		{model.RoleOperator, featVerification, SourceUser, "sets values of chart data-space-connector"},
	}
	for _, tc := range tests {
		t.Run(tc.role+"/"+tc.id+"/"+string(tc.source), func(t *testing.T) {
			p := preset(t, shipped, tc.role, nil, nil)
			p.Features = maps.Clone(p.Features)
			p.Features[tc.id] = FeatureState{Enabled: true, Source: tc.source}
			errs := p.Validate(shipped)
			if tc.wantErr == "" {
				if len(errs) != 0 {
					t.Errorf("Validate = %v, want no errors", errs)
				}
				return
			}
			if len(errs) != 1 || errs[0].Field != featuresFieldPrefix+tc.id || !strings.Contains(errs[0].Message, tc.wantErr) {
				t.Errorf("Validate = %v, want one error on %s containing %q", errs, tc.id, tc.wantErr)
			}
		})
	}
}

func TestApplyPresetCarriesUserToggles(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		name    string
		from    string
		toggles map[string]bool
		loaded  map[string]bool
		to      string
		// want lists entries the result must hold; absent lists ids it must not hold.
		want   map[string]FeatureState
		absent []string
		// wantDropped is nil when no chart switch is expected.
		wantDropped []string
	}{
		{name: "recommended off survives provider to consumer-provider", from: model.RoleProvider,
			toggles: map[string]bool{featVerification: false}, to: model.RoleConsumerProvider,
			want: map[string]FeatureState{featVerification: userState(false)}},
		{name: "available on survives provider to consumer, where it is not offered", from: model.RoleProvider,
			toggles: map[string]bool{featMarketLocal: true}, to: model.RoleConsumer,
			want: map[string]FeatureState{featMarketLocal: userState(true)}},
		{name: "user toggle beats a loaded toggle", from: model.RoleProvider,
			toggles: map[string]bool{featScorpio: true}, loaded: map[string]bool{featScorpio: false}, to: model.RoleProvider,
			want: map[string]FeatureState{featScorpio: userState(true)}},
		{name: "chart switch names the dropped user toggles", from: model.RoleProvider,
			toggles: map[string]bool{featVerification: false, featMarketLocal: true}, to: model.RoleOperator,
			absent: []string{featVerification, featMarketLocal}, wantDropped: []string{featVerification, featMarketLocal}},
		{name: "chart switch without user toggles drops nothing", from: model.RoleProvider, to: model.RoleOperator,
			wantDropped: []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := preset(t, shipped, tc.from, nil, tc.toggles)
			got, sw, _, err := p.ApplyPreset(shipped, tc.to, tc.loaded)
			if err != nil {
				t.Fatal(err)
			}
			for id, want := range tc.want {
				if f, ok := got.Features[id]; !ok || f != want {
					t.Errorf("%s = %+v (present %t), want %+v", id, f, ok, want)
				}
			}
			for _, id := range tc.absent {
				if f, ok := got.Features[id]; ok {
					t.Errorf("%s = %+v, want it absent", id, f)
				}
			}
			switch {
			case tc.wantDropped == nil && sw != nil:
				t.Errorf("switch = %+v, want none", sw)
			case tc.wantDropped != nil && (sw == nil || sw.DroppedChoices == nil):
				t.Errorf("switch = %+v, want droppedChoices %v", sw, tc.wantDropped)
			case tc.wantDropped != nil && !slices.Equal(sw.DroppedChoices, slices.Sorted(slices.Values(tc.wantDropped))):
				t.Errorf("droppedChoices = %v, want %v sorted", sw.DroppedChoices, tc.wantDropped)
			}
			if errs := got.Validate(shipped); len(errs) != 0 {
				t.Errorf("Validate = %v, want no errors", errs)
			}
		})
	}
}

func TestUserChoicesRoundTrip(t *testing.T) {
	shipped := shippedBundles(t)
	p := preset(t, shipped, model.RoleConsumer, nil, map[string]bool{featIssuer: false, featMarketLocal: true})
	data, err := Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if errs := got.Validate(shipped); len(errs) != 0 {
		t.Fatalf("Validate = %v, want no errors", errs)
	}
	for id, want := range map[string]FeatureState{featIssuer: userState(false), featMarketLocal: userState(true)} {
		if f := got.Features[id]; f != want {
			t.Errorf("%s = %+v, want %+v", id, f, want)
		}
	}
}

// TestFeaturesOn: with p's role in the catalogue an unrecorded feature takes the role's preset, as in Stage 5 and the
// render (ADR 0042); without one only a recorded state counts.
func TestFeaturesOn(t *testing.T) {
	m := dscProfile().Model
	b := *findBundle(shippedBundles(t), m.Chart, m.Version)
	recorded := map[string]FeatureState{
		featIssuer:  {Enabled: true, Source: SourcePreset},
		featScorpio: {Enabled: false, Source: SourceUser},
	}
	tests := []struct {
		name     string
		role     string
		features map[string]FeatureState
		cat      model.Bundle
		ids      []string
		want     bool
	}{
		{name: "no features", features: recorded, cat: b, want: true},
		{name: "enabled", features: recorded, cat: b, ids: []string{featIssuer}, want: true},
		{name: "disabled", features: recorded, cat: b, ids: []string{featScorpio}},
		{name: "unrecorded, no role", features: recorded, cat: b, ids: []string{featMarketLocal}},
		{name: "one of two off", features: recorded, cat: b, ids: []string{featIssuer, featScorpio}},
		{name: "recorded off beats the preset", role: model.RoleProvider, features: recorded, cat: b, ids: []string{featScorpio}},
		{name: "unrecorded recommended", role: model.RoleProvider, cat: b, ids: []string{featScorpio}, want: true},
		{name: "unrecorded required", role: model.RoleProvider, cat: b, ids: []string{featIssuer}, want: true},
		{name: "unrecorded available", role: model.RoleProvider, cat: b, ids: []string{featMarketLocal}},
		{name: "role without catalogue", role: model.RoleProvider, ids: []string{featScorpio}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := Profile{Role: tc.role, Features: tc.features}
			if got := p.FeaturesOn(tc.cat, b, tc.ids); got != tc.want {
				t.Errorf("FeaturesOn(%v) = %v, want %v", tc.ids, got, tc.want)
			}
		})
	}
}

// TestFeatureStates: the states the render reads equal Enabled of every Stage 5 choice, including unrecorded
// required/recommended features (a profile of an older revision) and an exclusion (ADR 0042, Decision 2).
func TestFeatureStates(t *testing.T) {
	shipped := shippedBundles(t)
	bare := preset(t, shipped, model.RoleProvider, nil, nil)
	bare.Features = nil
	recorded := preset(t, shipped, model.RoleProvider, nil, map[string]bool{featScorpio: false, featRainbow: true})
	external := preset(t, shipped, model.RoleProvider, nil, nil).SetInfraMode(depKeycloak, modeExternal)
	tests := []struct {
		name string
		p    Profile
		want map[string]bool
	}{
		{"unrecorded required and recommended", bare, map[string]bool{featIssuer: true, featScorpio: true, featRainbow: false}},
		{"recorded on and off", recorded, map[string]bool{featScorpio: false, featRainbow: true}},
		{"excluded by an external Keycloak", external, map[string]bool{featIssuer: false, featWallets: false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cat, err := tc.p.FeatureCatalogue(shipped)
			if err != nil {
				t.Fatal(err)
			}
			states, err := tc.p.FeatureStates(cat, *findBundle(shipped, tc.p.Model.Chart, tc.p.Model.Version))
			if err != nil {
				t.Fatal(err)
			}
			for id, on := range tc.want {
				if states[id].Enabled != on {
					t.Errorf("%s enabled = %v, want %v", id, states[id].Enabled, on)
				}
			}
			choices, err := tc.p.FeatureChoices(shipped)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range choices {
				if states[c.ID].Enabled != c.Enabled {
					t.Errorf("%s: FeatureStates enabled = %v, FeatureChoices %v", c.ID, states[c.ID].Enabled, c.Enabled)
				}
			}
		})
	}
}

// TestFeatureStatesWithoutRole: no role means no catalogue and no states; a role the catalogue lacks is an error.
func TestFeatureStatesWithoutRole(t *testing.T) {
	shipped := shippedBundles(t)
	p := dscProfile()
	b := *findBundle(shipped, p.Model.Chart, p.Model.Version)
	cat, err := p.FeatureCatalogue(shipped)
	if err != nil || cat.Chart != "" {
		t.Errorf("FeatureCatalogue = %s@%s, %v; want the zero bundle", cat.Chart, cat.Version, err)
	}
	if states, err := p.FeatureStates(b, b); states != nil || err != nil {
		t.Errorf("FeatureStates = %v, %v; want nil, nil", states, err)
	}
	p.Role = "no-such-role"
	if _, err := p.FeatureStates(b, b); !errors.Is(err, ErrUnknownRole) {
		t.Errorf("FeatureStates error = %v, want %v", err, ErrUnknownRole)
	}
}
