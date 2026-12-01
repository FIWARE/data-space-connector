package profile

import (
	"errors"
	"maps"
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
// recorded states, so leaving the mode restores them.
func TestFeatureChoicesExcluded(t *testing.T) {
	shipped := shippedBundles(t)
	base := preset(t, shipped, model.RoleProvider, nil, map[string]bool{featWallets: true, featEIDAS: true})
	recorded := maps.Clone(base.Features)
	want := map[string]FeatureChoice{
		featIssuer:  {Offer: model.OfferRecommended, Preset: true, Enabled: true, Source: SourcePreset},
		featWallets: {Offer: model.OfferAvailable, Enabled: true, Source: SourceUser, Deliberate: true},
		featEIDAS:   {Offer: model.OfferAvailable, Enabled: true, Source: SourceUser, Deliberate: true},
	}
	tests := []struct {
		name     string
		mode     string
		excluded bool
	}{
		{"no mode", "", false},
		{"bundled", model.ModeBundled, false},
		{"external", modeExternal, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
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
					w.Deliberate = false
				}
				if got := choiceOf(t, choices, id); got != w {
					t.Errorf("%s = %+v, want %+v", id, got, w)
				}
			}
			if !maps.Equal(p.Features, recorded) {
				t.Errorf("recorded features = %v, want %v", p.Features, recorded)
			}
			if got := p.FeatureEnabled(*findBundle(shipped, p.Model.Chart, p.Model.Version), featIssuer); got == tc.excluded {
				t.Errorf("FeatureEnabled(%s) = %v, want %v", featIssuer, got, !tc.excluded)
			}
		})
	}
}

// TestSetFeatureExcluded: an excluded feature cannot be turned on, but can be turned off.
func TestSetFeatureExcluded(t *testing.T) {
	shipped := shippedBundles(t)
	p := preset(t, shipped, model.RoleProvider, nil, nil).SetInfraMode(depKeycloak, modeExternal)
	for _, id := range issuerFamily {
		if _, err := p.SetFeature(shipped, id, true); !errors.Is(err, ErrFeatureExcluded) {
			t.Errorf("SetFeature(%s, on) error = %v, want %v", id, err, ErrFeatureExcluded)
		}
		got, err := p.SetFeature(shipped, id, false)
		if err != nil {
			t.Fatalf("SetFeature(%s, off): %v", id, err)
		}
		if got.Features[id] != userState(false) {
			t.Errorf("%s = %+v, want %+v", id, got.Features[id], userState(false))
		}
	}
}

// TestRoleChangeExcluded: an excluded feature is off on both sides, so a role change reports no change for it.
func TestRoleChangeExcluded(t *testing.T) {
	shipped := shippedBundles(t)
	tests := []struct {
		mode        string
		wantChanged bool
	}{
		{model.ModeBundled, true},
		{modeExternal, false},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			before := preset(t, shipped, model.RoleProvider, nil, nil).SetInfraMode(depKeycloak, tc.mode)
			after, _, err := before.ApplyPreset(shipped, model.RoleOperator, nil)
			if err != nil {
				t.Fatal(err)
			}
			rc, err := before.RoleChangeTo(shipped, after)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(rc.Disabled, featIssuer); got != tc.wantChanged {
				t.Errorf("%s disabled = %v, want %v; change %+v", featIssuer, got, tc.wantChanged, rc)
			}
		})
	}
}
