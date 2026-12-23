package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/resolve"
)

const (
	scorpioOff     = "scorpio:\n  enabled: false\n"
	scorpioOn      = "scorpio:\n  enabled: true\n"
	featureScorpio = "data.scorpio"
)

func rolesPath(chart, version string) string {
	q := url.Values{}
	if chart != "" {
		q.Set(queryChart, chart)
	}
	if version != "" {
		q.Set(queryVersion, version)
	}
	return "/api/roles?" + q.Encode()
}

func TestRolesEndpoint(t *testing.T) {
	bundles := mustBundles(t, newProfileSession(t).srv)
	taVersion := latestBundle(t, bundles, trustAnchorChart).Version
	catalogueFeatures := len(latestBundle(t, bundles, dscChart).Features)
	tests := []struct {
		name    string
		chart   string
		version string
		unauth  bool
		want    int
	}{
		{name: "latest DSC", chart: dscChart, want: http.StatusOK},
		{name: "DSC version", chart: dscChart, version: latestChart, want: http.StatusOK},
		{name: "trust-anchor falls back to the DSC catalogue", chart: trustAnchorChart, version: taVersion, want: http.StatusOK},
		{name: "unknown chart", chart: "other", want: http.StatusNotFound},
		{name: "unknown version", chart: dscChart, version: "0.0.1", want: http.StatusNotFound},
		{name: "no chart", want: http.StatusNotFound},
		{name: "missing token", chart: dscChart, unauth: true, want: http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			req := request{path: rolesPath(tc.chart, tc.version), cookie: ps.cookie}
			if tc.unauth {
				req.cookie = nil
			}
			resp, raw := do(t, ps.srv, req)
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tc.want, raw)
			}
			if resp.StatusCode != http.StatusOK {
				return
			}
			var got rolesResponse
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatalf("body %q is not a role catalogue: %v", raw, err)
			}
			ids := make([]string, 0, len(got.Roles))
			for _, r := range got.Roles {
				ids = append(ids, r.ID)
				if (r.Floor == nil) != (r.ID == model.RoleCustom) {
					t.Errorf("role %s floor = %+v, want one exactly for the non-custom roles", r.ID, r.Floor)
				}
				if len(r.Features) != catalogueFeatures {
					t.Errorf("role %s offers %d features, want %d", r.ID, len(r.Features), catalogueFeatures)
				}
			}
			if !slices.Equal(ids, model.KnownRoles) {
				t.Errorf("roles = %v, want %v", ids, model.KnownRoles)
			}
			if len(got.Features) != catalogueFeatures || got.Features[0].Title == "" || got.Features[0].Group == "" {
				t.Errorf("features = %+v, want %d with title and group", got.Features, catalogueFeatures)
			}
			if !slices.Equal(got.Groups, model.Groups()) {
				t.Errorf("groups = %v, want %v", got.Groups, model.Groups())
			}
			// A trust-anchor target sees the bodies of its own bundle (ADR 0048).
			merged, err := model.RoleCatalogue(bundles, tc.chart, tc.version)
			if err != nil {
				t.Fatal(err)
			}
			for i, f := range merged.Features {
				if i >= len(got.Features) {
					break
				}
				checkFeatureBody(t, got.Features[i], f, got.Groups)
			}
		})
	}
}

// checkFeatureBody compares the decoded catalogue entry fb with the bundle's feature f.
func checkFeatureBody(t *testing.T, fb featureBody, f model.Feature, groups []model.Group) {
	t.Helper()
	if fb.ID != f.ID || fb.Consequence != f.Consequence || fb.Chart != f.Chart || fb.Docs != f.Docs {
		t.Errorf("feature %s = %+v, want the bundle's id, consequence, chart %q and docs %q", f.ID, fb, f.Chart, f.Docs)
	}
	if !slices.Equal(fb.Keys, f.Keys) || !slices.Equal(fb.Needs, nonNil(f.Needs)) {
		t.Errorf("feature %s keys = %v needs = %v, want %v and %v", f.ID, fb.Keys, fb.Needs, f.Keys, f.Needs)
	}
	if fb.Questions != len(f.Questions) {
		t.Errorf("feature %s questions = %d, want %d", f.ID, fb.Questions, len(f.Questions))
	}
	if !slices.Contains(groups, fb.Group) {
		t.Errorf("feature %s group %q is not among the groups %v", f.ID, fb.Group, groups)
	}
	if len(fb.Renders) != len(f.Renders) {
		t.Fatalf("feature %s renders = %+v, want %d", f.ID, fb.Renders, len(f.Renders))
	}
	for j, r := range f.Renders {
		want, wantOff := model.WhenDisabledOmit, any(nil)
		if r.RendersOff() {
			want, wantOff = model.WhenDisabledRender, r.Off
		}
		got := fb.Renders[j]
		if got.Path != r.Path || fmt.Sprint(got.Value) != fmt.Sprint(r.Value) || got.WhenDisabled != want ||
			fmt.Sprint(got.Off) != fmt.Sprint(wantOff) {
			t.Errorf("feature %s render %d = %+v, want path %s, value %v, whenDisabled %s, off %v",
				f.ID, j, got, r.Path, r.Value, want, wantOff)
		}
	}
}

// TestFeaturesOffersFollowRole pins that the choices carry the offers of the profile's role, so the badges follow it.
func TestFeaturesOffersFollowRole(t *testing.T) {
	ps := newProfileSession(t)
	cat, err := model.RoleCatalogue(mustBundles(t, ps.srv), dscChart, "")
	if err != nil {
		t.Fatal(err)
	}
	offersOf := func(role string) map[string]model.Offer {
		for _, r := range cat.Roles {
			if r.ID == role {
				return r.Features
			}
		}
		t.Fatalf("no role %s", role)
		return nil
	}
	p := profile.Profile{Target: completeTarget()}
	var previous map[string]model.Offer
	for _, role := range []string{model.RoleProvider, model.RoleConsumer} {
		p = ps.mustPreset(p, role).Profile
		status, raw, got := ps.features(featuresRequest{Profile: p}, false)
		if status != http.StatusOK {
			t.Fatalf("%s: features status = %d: %s", role, status, raw)
		}
		offers := map[string]model.Offer{}
		for _, c := range got.Choices {
			offers[c.ID] = c.Offer
			if want := offersOf(role)[c.ID]; c.Offer != want {
				t.Errorf("%s: %s offer = %q, want %q", role, c.ID, c.Offer, want)
			}
		}
		if maps.Equal(offers, previous) {
			t.Errorf("%s: offers did not change with the role: %v", role, offers)
		}
		previous = offers
	}
}

func TestPresetEndpoint(t *testing.T) {
	fresh := profile.Profile{Target: profile.Target{Chart: dscChart}, Model: profile.ModelRef{Chart: dscChart}}
	operator := profile.Profile{Target: profile.Target{Chart: trustAnchorChart}, Role: model.RoleOperator,
		Features: map[string]profile.FeatureState{"ta.registry": {Enabled: true, Source: profile.SourcePreset}}}
	bundles := mustBundles(t, newProfileSession(t).srv)
	dscLatest := refOf(*latestBundle(t, bundles, dscChart))
	taLatest := refOf(*latestBundle(t, bundles, trustAnchorChart))
	tests := []struct {
		name    string
		load    string
		sha     string
		profile profile.Profile
		role    string
		unauth  bool
		want    int
		// wantErr is a substring of the refusal.
		wantErr       string
		wantModel     profile.ModelRef
		wantCatalogue *profile.ModelRef
		wantSwitch    *profile.ChartSwitch
		wantScorpio   *profile.FeatureState
	}{
		{name: "fresh configuration picks provider", profile: fresh, role: model.RoleProvider, want: http.StatusOK,
			wantModel: dscLatest, wantScorpio: &profile.FeatureState{Enabled: true, Source: profile.SourcePreset}},
		{name: "fresh configuration picks operator", profile: fresh, role: model.RoleOperator, want: http.StatusOK,
			wantModel: taLatest, wantCatalogue: &dscLatest,
			wantSwitch: &profile.ChartSwitch{FromChart: dscChart, ToChart: trustAnchorChart, DroppedChoices: []string{}, CarriedAnswers: []string{}, DroppedAnswers: []string{}}},
		{name: "operator drops the chosen version", profile: profile.Profile{Target: completeTarget()}, role: model.RoleOperator,
			want: http.StatusOK, wantModel: taLatest, wantCatalogue: &dscLatest,
			wantSwitch: &profile.ChartSwitch{FromChart: dscChart, FromVersion: latestChart, ToChart: trustAnchorChart, DroppedChoices: []string{}, CarriedAnswers: []string{}, DroppedAnswers: []string{}}},
		{name: "operator back to provider", profile: operator, role: model.RoleProvider, want: http.StatusOK,
			wantModel: dscLatest, wantSwitch: &profile.ChartSwitch{FromChart: trustAnchorChart, ToChart: dscChart, DroppedChoices: []string{}, CarriedAnswers: []string{}, DroppedAnswers: []string{}},
			wantScorpio: &profile.FeatureState{Enabled: true, Source: profile.SourcePreset}},
		{name: "consumer does not offer scorpio", profile: profile.Profile{Target: completeTarget()}, role: model.RoleConsumer,
			want: http.StatusOK, wantModel: dscLatest},
		{name: "unknown role", profile: fresh, role: "admin", want: http.StatusUnprocessableEntity, wantErr: "unknown role"},
		{name: "invalid profile", profile: profile.Profile{Target: completeTarget(), Role: model.RoleOperator},
			role: model.RoleProvider, want: http.StatusUnprocessableEntity, wantErr: "invalid profile"},
		{name: "stale sourceSha256", profile: profile.Profile{Target: completeTarget()}, sha: "0000", role: model.RoleProvider,
			want: http.StatusUnprocessableEntity, wantErr: errSourceMismatch.Error()},
		{name: "loaded toggle wins over the preset", load: scorpioOff, profile: profile.Profile{Target: completeTarget()},
			role: model.RoleProvider, want: http.StatusOK, wantModel: dscLatest,
			wantScorpio: &profile.FeatureState{Enabled: false, Source: profile.SourceLoaded}},
		{name: "loaded toggle the role does not offer is kept", load: scorpioOn, profile: profile.Profile{Target: completeTarget()},
			role: model.RoleConsumer, want: http.StatusOK, wantModel: dscLatest,
			wantScorpio: &profile.FeatureState{Enabled: true, Source: profile.SourceLoaded}},
		{name: "operator with a loaded source", load: scorpioOff, profile: profile.Profile{Target: completeTarget()},
			role: model.RoleOperator, want: http.StatusUnprocessableEntity, wantErr: profile.ErrChartSwitchLoaded.Error()},
		{name: "missing token", profile: fresh, role: model.RoleProvider, unauth: true, want: http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			sha := tc.sha
			if tc.load != "" {
				sha = ps.load(valuesName, tc.load).SHA256
			}
			body, err := json.Marshal(presetRequest{Profile: tc.profile, Role: tc.role, SourceSHA256: sha})
			if err != nil {
				t.Fatal(err)
			}
			req := request{method: http.MethodPost, path: "/api/preset", origin: ownOrigin(ps.srv), cookie: ps.cookie, body: string(body)}
			if tc.unauth {
				req.cookie = nil
			}
			resp, raw := do(t, ps.srv, req)
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tc.want, raw)
			}
			if resp.StatusCode != http.StatusOK {
				if !strings.Contains(raw, tc.wantErr) {
					t.Errorf("body %s does not contain %q", raw, tc.wantErr)
				}
				return
			}
			var got presetResponse
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatalf("body %q is not a preset response: %v", raw, err)
			}
			p := got.Profile
			if p.Role != tc.role || p.Model != tc.wantModel || p.Target.Chart != tc.wantModel.Chart {
				t.Errorf("role, model, chart = %s, %+v, %s, want %s, %+v", p.Role, p.Model, p.Target.Chart, tc.role, tc.wantModel)
			}
			if c := p.Catalogue; (c == nil) != (tc.wantCatalogue == nil) || c != nil && *c != *tc.wantCatalogue {
				t.Errorf("catalogue = %+v, want %+v", c, tc.wantCatalogue)
			}
			if sw := got.ChartSwitch; (sw == nil) != (tc.wantSwitch == nil) || sw != nil && !reflect.DeepEqual(*sw, *tc.wantSwitch) {
				t.Errorf("chartSwitch = %+v, want %+v", sw, tc.wantSwitch)
			}
			if tc.wantSwitch != nil && p.Target.ChartVersion != "" {
				t.Errorf("chartVersion = %q after a switch, want it cleared", p.Target.ChartVersion)
			}
			if f, ok := p.Features[featureScorpio]; ok != (tc.wantScorpio != nil) || ok && f != *tc.wantScorpio {
				t.Errorf("%s = %+v (present %t), want %+v", featureScorpio, f, ok, tc.wantScorpio)
			}
			if (p.Source != nil) != (tc.load != "") {
				t.Errorf("source = %+v, want one exactly when a file is loaded", p.Source)
			}
			if errs := p.Validate(mustBundles(t, ps.srv)); len(errs) > 0 {
				t.Errorf("preset profile does not validate: %v", errs)
			}
		})
	}
}

const (
	featureVerification = "access.verification"
	featureMarket       = "market.local"
	featureRegistry     = "ta.registry"
)

func TestFeaturesEndpoint(t *testing.T) {
	provider := profile.Profile{Target: completeTarget(), Role: model.RoleProvider}
	consumer := profile.Profile{Target: completeTarget(), Role: model.RoleConsumer}
	externalIssuer := provider.SetInfraMode("keycloak", modeExternal)
	tests := []struct {
		name    string
		profile profile.Profile
		toggle  *featureToggle
		unauth  bool
		want    int
		// wantErr is a substring of the refusal.
		wantErr string
		// wantChoice is the choice of toggle.Feature after the call.
		wantChoice *profile.FeatureChoice
	}{
		{name: "choices without a toggle", profile: provider, want: http.StatusOK},
		{name: "recommended feature turned off", profile: provider, toggle: &featureToggle{Feature: featureVerification},
			want: http.StatusOK, wantChoice: &profile.FeatureChoice{ID: featureVerification, Offer: model.OfferRequired,
				Preset: true, Enabled: false, Deliberate: true, Source: profile.SourceUser}},
		{name: "not-offered feature of the chart turned on", profile: consumer, toggle: &featureToggle{Feature: featureMarket, Enabled: true},
			want: http.StatusOK, wantChoice: &profile.FeatureChoice{ID: featureMarket, Offer: model.OfferNotOffered,
				Preset: false, Enabled: true, Deliberate: true, Source: profile.SourceUser}},
		{name: "no role", profile: profile.Profile{Target: completeTarget()}, want: http.StatusUnprocessableEntity,
			wantErr: profile.ErrNoRole.Error()},
		{name: "unknown feature", profile: provider, toggle: &featureToggle{Feature: "no.such", Enabled: true},
			want: http.StatusUnprocessableEntity, wantErr: profile.ErrUnknownFeature.Error()},
		{name: "feature of the other chart", profile: provider, toggle: &featureToggle{Feature: featureRegistry, Enabled: true},
			want: http.StatusUnprocessableEntity, wantErr: profile.ErrFeatureOfOtherChart.Error()},
		{name: "excluded feature names its dependency", profile: externalIssuer, want: http.StatusOK,
			wantChoice: &profile.FeatureChoice{ID: "identity.wallets", Offer: model.OfferNotOffered,
				Enabled: false, Source: profile.SourcePreset, ExcludedBy: "keycloak"}},
		{name: "excluded feature turned on", profile: externalIssuer, toggle: &featureToggle{Feature: "identity.issuer", Enabled: true},
			want: http.StatusConflict, wantErr: profile.ErrFeatureExcluded.Error()},
		{name: "missing token", profile: provider, unauth: true, want: http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			status, raw, got := ps.features(featuresRequest{Profile: tc.profile, Toggle: tc.toggle}, tc.unauth)
			if status != tc.want {
				t.Fatalf("status = %d, want %d: %s", status, tc.want, raw)
			}
			if status != http.StatusOK {
				if !strings.Contains(raw, tc.wantErr) {
					t.Errorf("body %s does not contain %q", raw, tc.wantErr)
				}
				return
			}
			bundles := mustBundles(t, ps.srv)
			if want, err := got.Profile.FeatureChoices(bundles); err != nil || !reflect.DeepEqual(plainChoices(got.Choices), want) {
				t.Errorf("choices = %+v, want the profile's %+v (err %v)", got.Choices, want, err)
			}
			if tc.toggle == nil && got.Resolution != nil {
				t.Errorf("resolution = %+v without a toggle, want null", got.Resolution)
			}
			if slices.ContainsFunc(got.Choices, func(c featureChoiceBody) bool { return c.ID == featureRegistry }) {
				t.Errorf("choices list %s of the other chart", featureRegistry)
			}
			if tc.wantChoice != nil {
				if c := choiceOf(got.Choices, tc.wantChoice.ID); !reflect.DeepEqual(c, *tc.wantChoice) {
					t.Errorf("choice = %+v, want %+v", c, *tc.wantChoice)
				}
			}
			if errs := got.Profile.Validate(bundles); len(errs) > 0 {
				t.Errorf("profile does not validate: %v", errs)
			}
		})
	}
}

// TestDeliberateChoiceSurvivesSaveAndOpen is the acceptance round trip of US-2.2.
func TestDeliberateChoiceSurvivesSaveAndOpen(t *testing.T) {
	ps := newProfileSession(t)
	p := ps.mustPreset(profile.Profile{Target: completeTarget()}, model.RoleProvider).Profile
	p = ps.mustToggle(p, featureVerification, false).Profile
	path := filepath.Join(t.TempDir(), profileName)
	ps.mustSave(saveRequest{Path: path, Profile: p})
	status, raw, opened := ps.open(path)
	if status != http.StatusOK {
		t.Fatalf("open status = %d: %s", status, raw)
	}
	want := profile.FeatureState{Enabled: false, Source: profile.SourceUser}
	if f := opened.Profile.Features[featureVerification]; f != want {
		t.Errorf("opened %s = %+v, want %+v", featureVerification, f, want)
	}
	status, raw, got := ps.features(featuresRequest{Profile: opened.Profile}, false)
	if status != http.StatusOK {
		t.Fatalf("features status = %d: %s", status, raw)
	}
	if c := choiceOf(got.Choices, featureVerification); !c.Deliberate || c.Enabled || c.Source != profile.SourceUser {
		t.Errorf("choice after open = %+v, want a deliberate user choice that is off", c)
	}
}

func TestRoleSwitchKeepsUserChoices(t *testing.T) {
	tests := []struct {
		name string
		role string
		// wantState is the toggled feature's state after the switch; nil when the switch drops it.
		wantState   *profile.FeatureState
		wantDropped []string
	}{
		{name: "same chart keeps the choice", role: model.RoleConsumerProvider,
			wantState: &profile.FeatureState{Enabled: false, Source: profile.SourceUser}},
		{name: "chart switch names the dropped choice", role: model.RoleOperator, wantDropped: []string{featureVerification}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			p := ps.mustPreset(profile.Profile{Target: completeTarget()}, model.RoleProvider).Profile
			p = ps.mustToggle(p, featureVerification, false).Profile
			got := ps.mustPreset(p, tc.role)
			if f, ok := got.Profile.Features[featureVerification]; ok != (tc.wantState != nil) || ok && f != *tc.wantState {
				t.Errorf("%s = %+v (present %t), want %+v", featureVerification, f, ok, tc.wantState)
			}
			var dropped []string
			if got.ChartSwitch != nil {
				dropped = got.ChartSwitch.DroppedChoices
			}
			if !slices.Equal(dropped, tc.wantDropped) {
				t.Errorf("droppedChoices = %v, want %v", dropped, tc.wantDropped)
			}
		})
	}
}

const (
	featureIssuer    = "identity.issuer"
	featureDID       = "identity.did"
	featurePolicies  = "access.policies"
	featureRainbow   = "dsp.rainbow"
	featureAuthority = "consent.authority"
	featureTMForum   = "contract.tmforum"
)

func TestPresetRoleChange(t *testing.T) {
	enabledByProvider := []string{featureVerification, featurePolicies, featureScorpio}
	user := func(id string, enabled bool) profile.KeptFeature {
		return profile.KeptFeature{ID: id, Enabled: enabled, Source: profile.SourceUser}
	}
	tests := []struct {
		name string
		// from is the role set before the change; empty for the first pick.
		from    string
		toggles map[string]bool
		// edit writes records ToggleFeature refuses, e.g. a feature of the other chart.
		edit func(*profile.Profile)
		to   string
		// wantChange is nil when the response must carry change: null.
		wantChange  *profile.RoleChange
		wantDropped []string
	}{
		{name: "first pick", to: model.RoleConsumerProvider},
		{name: "consumer to consumer + provider", from: model.RoleConsumer, to: model.RoleConsumerProvider,
			wantChange: &profile.RoleChange{Enabled: enabledByProvider, Disabled: []string{}, Kept: []profile.KeptFeature{}}},
		{name: "hand toggles kept on the way up", from: model.RoleConsumer, to: model.RoleConsumerProvider,
			toggles: map[string]bool{featureIssuer: false, featureRainbow: true},
			wantChange: &profile.RoleChange{Enabled: enabledByProvider, Disabled: []string{},
				Kept: []profile.KeptFeature{user(featureIssuer, false), user(featureRainbow, true)}}},
		{name: "hand toggles kept on the way down", from: model.RoleConsumerProvider, to: model.RoleConsumer,
			toggles: map[string]bool{featureScorpio: false, featureMarket: true},
			wantChange: &profile.RoleChange{Enabled: []string{}, Disabled: []string{featureVerification, featurePolicies},
				Kept: []profile.KeptFeature{user(featureScorpio, false),
					{ID: featureTMForum, Enabled: true, Source: profile.SourceDependency}, user(featureMarket, true)}}},
		{name: "consumer to operator", from: model.RoleConsumer, to: model.RoleOperator, wantDropped: []string{},
			wantChange: &profile.RoleChange{Enabled: []string{featureRegistry}, Disabled: []string{featureIssuer, featureDID},
				Kept: []profile.KeptFeature{}}},
		{name: "operator carries an in-scope user toggle", from: model.RoleConsumer, to: model.RoleOperator,
			edit: func(p *profile.Profile) {
				p.Features[featureAuthority] = profile.FeatureState{Source: profile.SourceUser}
			},
			wantDropped: []string{},
			wantChange: &profile.RoleChange{Enabled: []string{featureRegistry}, Disabled: []string{featureIssuer, featureDID},
				Kept: []profile.KeptFeature{user(featureAuthority, false)}}},
		{name: "operator drops a user toggle of the old chart", from: model.RoleConsumer, to: model.RoleOperator,
			toggles: map[string]bool{featureRainbow: true}, wantDropped: []string{featureRainbow},
			wantChange: &profile.RoleChange{Enabled: []string{featureRegistry},
				Disabled: []string{featureIssuer, featureDID, featureRainbow}, Kept: []profile.KeptFeature{}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			p := profile.Profile{Target: completeTarget()}
			if tc.from != "" {
				p = ps.mustPreset(p, tc.from).Profile
			}
			for _, id := range slices.Sorted(maps.Keys(tc.toggles)) {
				p = ps.mustToggle(p, id, tc.toggles[id]).Profile
			}
			if tc.edit != nil {
				tc.edit(&p)
			}
			got := ps.mustPreset(p, tc.to)
			if tc.wantChange != nil {
				tc.wantChange.FromRole, tc.wantChange.ToRole = tc.from, tc.to
				if tc.wantChange.Resolved == nil {
					tc.wantChange.Resolved = []resolve.Change{}
				}
			}
			if c := got.Change; (c == nil) != (tc.wantChange == nil) || c != nil && !reflect.DeepEqual(*c, *tc.wantChange) {
				t.Errorf("change = %+v, want %+v", c, tc.wantChange)
			}
			if sw := got.ChartSwitch; (sw != nil) != (tc.wantDropped != nil) || sw != nil && !slices.Equal(sw.DroppedChoices, tc.wantDropped) {
				t.Errorf("chartSwitch = %+v, want droppedChoices %v", sw, tc.wantDropped)
			}
			if !reflect.DeepEqual(got.Profile.Answers, map[string]any{}) {
				t.Errorf("answers = %v, want the request's {}", got.Profile.Answers)
			}
			if got.Change == nil {
				return
			}
			// Kept must hold exactly the user and dependency toggles ApplyPreset carried into the new profile; no
			// dependency entry of these rows changes its state.
			var carried, kept []string
			for id, f := range got.Profile.Features {
				if f.Source == profile.SourceUser || f.Source == profile.SourceDependency {
					carried = append(carried, id)
				}
			}
			for _, k := range got.Change.Kept {
				kept = append(kept, k.ID)
			}
			slices.Sort(carried)
			slices.Sort(kept)
			if !slices.Equal(kept, carried) {
				t.Errorf("kept = %v, want the carried user toggles %v", kept, carried)
			}
		})
	}
}

func TestPresetRoleChangeWithLoadedFileRefusesSwitch(t *testing.T) {
	ps := newProfileSession(t)
	p := ps.mustPreset(profile.Profile{Target: completeTarget()}, model.RoleConsumer).Profile
	sha := ps.load(valuesName, scorpioOff).SHA256
	status, raw, _ := ps.preset(presetRequest{Profile: p, Role: model.RoleOperator, SourceSHA256: sha})
	if status != http.StatusUnprocessableEntity || !strings.Contains(raw, profile.ErrChartSwitchLoaded.Error()) {
		t.Errorf("status = %d, body %s; want %d naming %q", status, raw, http.StatusUnprocessableEntity, profile.ErrChartSwitchLoaded)
	}
}

// TestPresetHasNoSideEffects pins that the preview call writes no server state (ADR 0029).
func TestPresetHasNoSideEffects(t *testing.T) {
	ps := newProfileSession(t)
	p := ps.mustPreset(profile.Profile{Target: completeTarget()}, model.RoleConsumer).Profile
	sha := ps.load(valuesName, scorpioOn).SHA256
	slot := loadedSlot(ps.srv)
	req := presetRequest{Profile: p, Role: model.RoleConsumerProvider, SourceSHA256: sha}
	var raws []string
	for range 2 {
		status, raw, got := ps.preset(req)
		if status != http.StatusOK || got.Change == nil {
			t.Fatalf("status = %d, change = %+v: %s", status, got.Change, raw)
		}
		raws = append(raws, raw)
	}
	if raws[0] != raws[1] {
		t.Errorf("responses differ:\n%s\n%s", raws[0], raws[1])
	}
	if loadedSlot(ps.srv) != slot {
		t.Error("preset replaced the loaded slot")
	}
}

// features posts req to /api/features, without the session cookie when unauth is set.
func (ps *profileSession) features(req featuresRequest, unauth bool) (int, string, featuresResponse) {
	ps.t.Helper()
	data, err := json.Marshal(req)
	if err != nil {
		ps.t.Fatal(err)
	}
	r := request{method: http.MethodPost, path: "/api/features", origin: ownOrigin(ps.srv), cookie: ps.cookie, body: string(data)}
	if unauth {
		r.cookie = nil
	}
	resp, raw := do(ps.t, ps.srv, r)
	var got featuresResponse
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			ps.t.Fatalf("body %q is not a features response: %v", raw, err)
		}
	}
	return resp.StatusCode, raw, got
}

// mustToggle sets feature id through the API and fails the test on any status but 200.
func (ps *profileSession) mustToggle(p profile.Profile, id string, enabled bool) featuresResponse {
	ps.t.Helper()
	status, raw, got := ps.features(featuresRequest{Profile: p, Toggle: &featureToggle{Feature: id, Enabled: enabled}}, false)
	if status != http.StatusOK {
		ps.t.Fatalf("features status = %d: %s", status, raw)
	}
	return got
}

// preset posts req to /api/preset and decodes a 200 response.
func (ps *profileSession) preset(req presetRequest) (int, string, presetResponse) {
	ps.t.Helper()
	data, err := json.Marshal(req)
	if err != nil {
		ps.t.Fatal(err)
	}
	resp, raw := do(ps.t, ps.srv, request{method: http.MethodPost, path: "/api/preset", origin: ownOrigin(ps.srv), cookie: ps.cookie, body: string(data)})
	var got presetResponse
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			ps.t.Fatalf("body %q is not a preset response: %v", raw, err)
		}
	}
	return resp.StatusCode, raw, got
}

// mustPreset applies role through the API and fails the test on any status but 200.
func (ps *profileSession) mustPreset(p profile.Profile, role string) presetResponse {
	ps.t.Helper()
	status, raw, got := ps.preset(presetRequest{Profile: p, Role: role})
	if status != http.StatusOK {
		ps.t.Fatalf("preset status = %d: %s", status, raw)
	}
	return got
}

func choiceOf(choices []featureChoiceBody, id string) profile.FeatureChoice {
	return choiceBodyOf(choices, id).FeatureChoice
}

func choiceBodyOf(choices []featureChoiceBody, id string) featureChoiceBody {
	i := slices.IndexFunc(choices, func(c featureChoiceBody) bool { return c.ID == id })
	if i < 0 {
		return featureChoiceBody{}
	}
	return choices[i]
}

// plainChoices strips the needs, leaving what profile.FeatureChoices returns.
func plainChoices(choices []featureChoiceBody) []profile.FeatureChoice {
	out := []profile.FeatureChoice{}
	for _, c := range choices {
		out = append(out, c.FeatureChoice)
	}
	return out
}

func mustBundles(t *testing.T, srv *Server) []model.Bundle {
	t.Helper()
	bundles, err := model.Versions(srv.models)
	if err != nil {
		t.Fatal(err)
	}
	return bundles
}

// latestBundle returns the shipped Latest bundle of chart, so tests survive revision bumps and catalogue growth.
func latestBundle(t *testing.T, bundles []model.Bundle, chart string) *model.Bundle {
	t.Helper()
	i := slices.IndexFunc(bundles, func(b model.Bundle) bool { return b.Chart == chart && b.Latest })
	if i < 0 {
		t.Fatalf("no latest bundle for chart %s", chart)
	}
	return &bundles[i]
}

const (
	featureExternal    = "data.external"
	featureConsent     = "consent.provider"
	featureManagement  = "contract.management"
	tmforumOff         = "tm-forum-api:\n  enabled: false\n"
	mongoOwnerOn       = "mongo-operator:\n  enabled: true\nmanagedMongo:\n  enabled: true\n"
	answerDIDMethod    = "did.method"
	answerDIDValue     = "did.value"
	methodDIDKey       = "did:key"
	dependencyMongo    = "mongo"
	dependencyPostgres = "postgres"
	dependencyKeycloak = "keycloak"
	featureWallets     = "identity.wallets"
)

// TestFeaturesResolution covers the preview/confirm contract of POST /api/features (ADR 0043): a toggle that needs
// consent and lacks it answers the prepared request profile byte for byte.
func TestFeaturesResolution(t *testing.T) {
	provider := profile.Profile{Target: completeTarget(), Role: model.RoleProvider}
	withDependants := provider
	withDependants.Features = map[string]profile.FeatureState{
		featureExternal: {Enabled: true, Source: profile.SourceUser},
		featureConsent:  {Enabled: true, Source: profile.SourceUser},
	}
	dependantsOff := []resolve.Change{
		{Feature: featureExternal, On: false, Because: featurePolicies, Relation: resolve.RequiredBy},
		{Feature: featureConsent, On: false, Because: featurePolicies, Relation: resolve.RequiredBy},
	}
	tmforumOn := resolve.Change{Feature: featureTMForum, On: true, Because: featureManagement, Relation: resolve.Requires}
	tmforumForMarket := resolve.Change{Feature: featureTMForum, On: true, Because: featureMarket, Relation: resolve.Requires}
	tests := []struct {
		name    string
		load    string
		profile profile.Profile
		toggle  featureToggle
		// wantChanges are the resolution's changes, wantConsent those that need consent.
		wantChanges  []resolve.Change
		wantConsent  []resolve.Change
		wantPending  bool
		wantFeatures map[string]profile.FeatureState
	}{
		{name: "turning off a required feature is previewed", profile: withDependants,
			toggle:      featureToggle{Feature: featurePolicies},
			wantChanges: dependantsOff, wantConsent: dependantsOff, wantPending: true},
		{name: "confirmed turn-off records the dependants", profile: withDependants,
			toggle:      featureToggle{Feature: featurePolicies, Confirm: true},
			wantChanges: dependantsOff, wantConsent: dependantsOff,
			wantFeatures: map[string]profile.FeatureState{
				featurePolicies: {Enabled: false, Source: profile.SourceUser},
				featureExternal: {Enabled: false, Source: profile.SourceDependency},
				featureConsent:  {Enabled: false, Source: profile.SourceDependency},
			}},
		{name: "overriding a loaded toggle is previewed", load: tmforumOff, profile: provider,
			toggle:      featureToggle{Feature: featureManagement, Enabled: true},
			wantChanges: []resolve.Change{tmforumOn}, wantConsent: []resolve.Change{tmforumOn}, wantPending: true},
		{name: "confirmed override records the requirement", load: tmforumOff, profile: provider,
			toggle:      featureToggle{Feature: featureManagement, Enabled: true, Confirm: true},
			wantChanges: []resolve.Change{tmforumOn}, wantConsent: []resolve.Change{tmforumOn},
			wantFeatures: map[string]profile.FeatureState{
				featureManagement: {Enabled: true, Source: profile.SourceUser},
				featureTMForum:    {Enabled: true, Source: profile.SourceDependency},
			}},
		{name: "a pulled-in requirement needs no consent", profile: provider,
			toggle:      featureToggle{Feature: featureMarket, Enabled: true},
			wantChanges: []resolve.Change{tmforumForMarket}, wantConsent: []resolve.Change{},
			wantFeatures: map[string]profile.FeatureState{
				featureMarket:  {Enabled: true, Source: profile.SourceUser},
				featureTMForum: {Enabled: true, Source: profile.SourceDependency},
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			var sha string
			if tc.load != "" {
				sha = ps.load(valuesName, tc.load).SHA256
			}
			_, raw, prepared := ps.features(featuresRequest{Profile: tc.profile, SourceSHA256: sha}, false)
			wantBytes := profileBytes(t, raw)
			toggle := tc.toggle
			status, raw, got := ps.features(featuresRequest{Profile: tc.profile, SourceSHA256: sha, Toggle: &toggle}, false)
			if status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, raw)
			}
			res := got.Resolution
			if res == nil {
				t.Fatalf("resolution = null, want one: %s", raw)
			}
			if !reflect.DeepEqual(res.Changes, tc.wantChanges) || !reflect.DeepEqual(res.Consent, tc.wantConsent) ||
				res.NeedsConsent != tc.wantPending {
				t.Errorf("resolution = %+v, want changes %+v, consent %+v, needsConsent %t", *res, tc.wantChanges, tc.wantConsent, tc.wantPending)
			}
			if tc.wantPending {
				if gotBytes := profileBytes(t, raw); gotBytes != wantBytes {
					t.Errorf("preview profile = %s, want the prepared request profile %s", gotBytes, wantBytes)
				}
				if !reflect.DeepEqual(got.Choices, prepared.Choices) {
					t.Errorf("preview choices = %+v, want the request profile's %+v", got.Choices, prepared.Choices)
				}
				return
			}
			if !reflect.DeepEqual(got.Profile.Features, tc.wantFeatures) {
				t.Errorf("features = %+v, want %+v", got.Profile.Features, tc.wantFeatures)
			}
		})
	}
}

// TestFeatureNeeds pins the needs each choice carries, judged as the needs findings are.
func TestFeatureNeeds(t *testing.T) {
	provider := profile.Profile{Target: completeTarget(), Role: model.RoleProvider}
	walletsExternal := provider.SetInfraMode(dependencyKeycloak, modeExternal)
	walletsExternal.Features = map[string]profile.FeatureState{featureWallets: {Enabled: true, Source: profile.SourceUser}}
	// The DID was edited, then the method switched: the render refuses it, Stage 5 must still open.
	refusedDID := provider
	refusedDID.Answers = map[string]any{answerDIDMethod: methodDIDKey, answerDIDValue: "did:web:example.org"}
	tests := []struct {
		name    string
		load    string
		profile profile.Profile
		toggle  *featureToggle
		feature string
		want    []needBody
	}{
		{name: "local marketplace with mongo unset", profile: provider,
			toggle: &featureToggle{Feature: featureMarket, Enabled: true}, feature: featureMarket,
			want: []needBody{{Dependency: dependencyMongo, Met: false, Reason: model.NeedOff}}},
		{name: "local marketplace with mongo bundled", profile: provider.SetInfraMode(dependencyMongo, model.ModeBundled),
			toggle: &featureToggle{Feature: featureMarket, Enabled: true}, feature: featureMarket,
			want: []needBody{{Dependency: dependencyMongo, Mode: model.ModeBundled, Met: true}}},
		{name: "a mode that excludes a deliberate feature", profile: walletsExternal, feature: featureWallets,
			want: []needBody{{Dependency: dependencyKeycloak, Mode: modeExternal, Met: false, Reason: model.NeedExcluded}}},
		{name: "an off feature needs nothing", profile: provider, feature: featureMarket,
			want: []needBody{{Dependency: dependencyMongo, Met: true}}},
		{name: "postgres met by the chart default", profile: provider, feature: featureVerification,
			want: []needBody{{Dependency: dependencyPostgres, Mode: model.ModeBundled, Met: true}}},
		{name: "a feature without needs", profile: provider, feature: featureManagement, want: []needBody{}},
		// A loaded owner switch shows as bundled in Stage 4, but meets no need, so mode and reason agree on off.
		{name: "a loaded mongo owner switch meets no need", load: mongoOwnerOn, profile: provider,
			toggle: &featureToggle{Feature: featureMarket, Enabled: true}, feature: featureMarket,
			want: []needBody{{Dependency: dependencyMongo, Met: false, Reason: model.NeedOff}}},
		{name: "answers the render refuses", profile: refusedDID,
			toggle: &featureToggle{Feature: featureMarket, Enabled: true}, feature: featureMarket,
			want: []needBody{{Dependency: dependencyMongo, Met: false, Reason: model.NeedOff}}},
		{name: "the chart default without a render", profile: refusedDID, feature: featureVerification,
			want: []needBody{{Dependency: dependencyPostgres, Mode: model.ModeBundled, Met: true}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProfileSession(t)
			var sha string
			if tc.load != "" {
				sha = ps.load(valuesName, tc.load).SHA256
			}
			status, raw, got := ps.features(featuresRequest{Profile: tc.profile, SourceSHA256: sha, Toggle: tc.toggle}, false)
			if status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, raw)
			}
			if c := choiceBodyOf(got.Choices, tc.feature); !reflect.DeepEqual(c.Needs, tc.want) {
				t.Errorf("%s needs = %+v, want %+v", tc.feature, c.Needs, tc.want)
			}
		})
	}
}

// TestPresetCarriesResolved: a re-apply that settles a hand-edited requirement explains it.
func TestPresetCarriesResolved(t *testing.T) {
	ps := newProfileSession(t)
	p := ps.mustPreset(profile.Profile{Target: completeTarget()}, model.RoleCustom).Profile
	p.Features = map[string]profile.FeatureState{featureExternal: {Enabled: true, Source: profile.SourceUser}}
	got := ps.mustPreset(p, model.RoleCustom)
	want := []resolve.Change{{Feature: featurePolicies, On: true, Because: featureExternal, Relation: resolve.Requires}}
	if got.Change == nil || !reflect.DeepEqual(got.Change.Resolved, want) {
		t.Errorf("change = %+v, want resolved %+v", got.Change, want)
	}
}

// profileBytes returns the raw JSON of the profile field of a features response.
func profileBytes(t *testing.T, raw string) string {
	t.Helper()
	var body struct {
		Profile json.RawMessage `json:"profile"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("body %q is not a features response: %v", raw, err)
	}
	return string(body.Profile)
}

// refOf names b at its shipped revision, as a save records it.
func refOf(b model.Bundle) profile.ModelRef {
	return profile.ModelRef{Chart: b.Chart, Version: b.Version, Revision: b.Revision}
}
