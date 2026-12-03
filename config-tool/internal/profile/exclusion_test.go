package profile

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	depKeycloak  = "keycloak"
	featWallets  = "identity.wallets"
	featEIDAS    = "identity.eidas"
	modeExternal = model.ModeExternal
)

// issuerFamily is identity.issuer and the features that require it, which Keycloak external excludes together.
var issuerFamily = []string{featIssuer, featWallets, featEIDAS}

// choiceOf returns the choice of feature id.
func choiceOf(t *testing.T, choices []FeatureChoice, id string) FeatureChoice {
	t.Helper()
	i := slices.IndexFunc(choices, func(c FeatureChoice) bool { return c.ID == id })
	if i < 0 {
		t.Fatalf("no choice %s in %+v", id, choices)
	}
	return choices[i]
}

// TestFeatureChoicesExcluded: Keycloak external forces the issuer family off and not offered without touching the
// recorded states, so leaving the mode restores them. A forced-off state is never a deliberate deviation.
func TestFeatureChoicesExcluded(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		name     string
		toggles  map[string]bool
		mode     string
		excluded bool
	}{
		{"no mode", nil, "", false},
		{"bundled", nil, model.ModeBundled, false},
		{"external", nil, modeExternal, true},
		{"user issuer, bundled", map[string]bool{featIssuer: true}, model.ModeBundled, false},
		{"user issuer, external", map[string]bool{featIssuer: true}, modeExternal, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			toggles := map[string]bool{featWallets: true, featEIDAS: true}
			maps.Copy(toggles, tc.toggles)
			base := preset(t, shipped, model.RoleProvider, nil, toggles)
			recorded := maps.Clone(base.Features)
			want := map[string]FeatureChoice{
				featIssuer: {Offer: model.OfferRequired, Preset: true, Enabled: true, Source: SourcePreset,
					RequiredBy: []string{featWallets, featEIDAS}},
				featWallets: {Offer: model.OfferAvailable, Enabled: true, Source: SourceUser, Deliberate: true},
				featEIDAS:   {Offer: model.OfferAvailable, Enabled: true, Source: SourceUser, Deliberate: true},
			}
			if tc.toggles[featIssuer] {
				w := want[featIssuer]
				w.Source = SourceUser
				want[featIssuer] = w
			}
			p := base.SetInfraMode(depKeycloak, modeExternal).SetInfraMode(depKeycloak, tc.mode)
			choices, err := p.FeatureChoices(shipped)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range issuerFamily {
				w := want[id]
				w.ID = id
				if tc.excluded {
					w.Offer, w.Enabled, w.ExcludedBy = model.OfferNotOffered, false, depKeycloak
					w.Deliberate, w.RequiredBy = false, nil
				}
				if got := choiceOf(t, choices, id); !reflect.DeepEqual(got, w) {
					t.Errorf("%s = %+v, want %+v", id, got, w)
				}
			}
			if !maps.Equal(p.Features, recorded) {
				t.Errorf("recorded features = %v, want %v", p.Features, recorded)
			}
			b := *findBundle(shipped, p.Model.Chart, p.Model.Version)
			if got := p.FeatureEnabled(b, b, featIssuer); got == tc.excluded {
				t.Errorf("FeatureEnabled(%s) = %v, want %v", featIssuer, got, !tc.excluded)
			}
		})
	}
}

// TestToggleFeatureExcluded: an excluded feature cannot be turned on, but can be turned off.
func TestToggleFeatureExcluded(t *testing.T) {
	shipped := shippedBundles(t)
	p := preset(t, shipped, model.RoleProvider, nil, nil).SetInfraMode(depKeycloak, modeExternal)
	for _, id := range issuerFamily {
		if _, _, err := p.ToggleFeature(shipped, id, true, true, nil); !errors.Is(err, ErrFeatureExcluded) {
			t.Errorf("ToggleFeature(%s, on) error = %v, want %v", id, err, ErrFeatureExcluded)
		}
		got, _, err := p.ToggleFeature(shipped, id, false, true, nil)
		if err != nil {
			t.Fatalf("ToggleFeature(%s, off): %v", id, err)
		}
		if got.Features[id] != userState(false) {
			t.Errorf("%s = %+v, want %+v", id, got.Features[id], userState(false))
		}
	}
}

// TestRoleChangeExcluded: an excluded feature is off on both sides, so a role change reports no change for it,
// and a user toggle of it is not reported as kept, since the forced-off state is not the user's choice.
func TestRoleChangeExcluded(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		name         string
		toggles      map[string]bool
		mode         string
		to           string
		wantDisabled bool
		wantKept     bool
	}{
		{"preset, bundled", nil, model.ModeBundled, model.RoleOperator, true, false},
		{"preset, external", nil, modeExternal, model.RoleOperator, false, false},
		{"user on, bundled", map[string]bool{featIssuer: true}, model.ModeBundled, model.RoleConsumer, false, true},
		{"user on, external", map[string]bool{featIssuer: true}, modeExternal, model.RoleConsumer, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := preset(t, shipped, model.RoleProvider, nil, tc.toggles).SetInfraMode(depKeycloak, tc.mode)
			after, _, settled, err := before.ApplyPreset(shipped, tc.to, nil)
			if err != nil {
				t.Fatal(err)
			}
			rc, err := before.RoleChangeTo(shipped, after, settled)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(rc.Disabled, featIssuer); got != tc.wantDisabled {
				t.Errorf("%s disabled = %v, want %v; change %+v", featIssuer, got, tc.wantDisabled, rc)
			}
			kept := slices.ContainsFunc(rc.Kept, func(k KeptFeature) bool { return k.ID == featIssuer })
			if kept != tc.wantKept {
				t.Errorf("%s kept = %v, want %v; change %+v", featIssuer, kept, tc.wantKept, rc)
			}
			if after.Features[featIssuer] != before.Features[featIssuer] && tc.toggles[featIssuer] {
				t.Errorf("stored %s = %+v, want %+v", featIssuer, after.Features[featIssuer], before.Features[featIssuer])
			}
		})
	}
}

// TestDependencyGated: the profile's visibility of the keycloak dependency, gated on identity.issuer, ignores the
// exclusion its own chosen mode causes, so the user can switch that mode back.
func TestDependencyGated(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		name   string
		issuer bool
		mode   string
		want   bool
	}{
		{"off, no mode", false, "", true},
		{"off, bundled", false, model.ModeBundled, true},
		{"off, external", false, modeExternal, false},
		{"on, bundled", true, model.ModeBundled, false},
		{"on, external", true, modeExternal, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := preset(t, shipped, model.RoleProvider, nil, map[string]bool{featIssuer: tc.issuer}).
				SetInfraMode(depKeycloak, tc.mode)
			b := *findBundle(shipped, p.Model.Chart, p.Model.Version)
			if got := p.DependencyGated(b, b, depKeycloak); got != tc.want {
				t.Errorf("DependencyGated(%s) = %v, want %v", depKeycloak, got, tc.want)
			}
		})
	}
}
