package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	scorpioSwitch  = "scorpio.enabled"
	scorpioFeature = "data.scorpio"
	undeclaredRole = "nobody"
)

// presetRenderProfile is domainProfile with role's preset applied and the given user toggles on top.
func presetRenderProfile(t *testing.T, role string, toggles map[string]bool) profile.Profile {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	p := domainProfile(renderDomain)
	p.Model = profile.ModelRef{Chart: load.DefaultChart, Version: latestChart}
	if p, _, _, err = p.ApplyPreset(bs, role, nil); err != nil {
		t.Fatal(err)
	}
	for id, on := range toggles {
		if p, _, err = p.ToggleFeature(bs, id, on, true, nil); err != nil {
			t.Fatalf("ToggleFeature(%s, %t): %v", id, on, err)
		}
	}
	return p
}

// TestRenderFeatureSwitches pins that POST /api/render passes the role catalogue to the render (ADR 0032): the
// feature switches reach the tree with feature provenance, and no role renders none.
func TestRenderFeatureSwitches(t *testing.T) {
	tests := []struct {
		name    string
		profile profile.Profile
		// want is the value at scorpio.enabled; nil wants no leaf there.
		want any
	}{
		{name: "no role", profile: domainProfile(renderDomain)},
		{name: "provider preset", profile: presetRenderProfile(t, model.RoleProvider, nil), want: true},
		{name: "provider with Scorpio off", want: false,
			profile: presetRenderProfile(t, model.RoleProvider, map[string]bool{scorpioFeature: false})},
		{name: "consumer preset", profile: presetRenderProfile(t, model.RoleConsumer, nil), want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := newProfileSession(t).mustRender(tc.profile, "")
			var leaf *renderLeaf
			for i, l := range got.Tree.Leaves {
				if strings.HasPrefix(l.Provenance.Foundation, "feature.") && tc.want == nil {
					t.Errorf("no-role render holds feature leaf %s from %s", l.Path, l.Provenance.Foundation)
				}
				if l.Path == scorpioSwitch {
					leaf = &got.Tree.Leaves[i]
				}
			}
			switch {
			case tc.want == nil && leaf != nil:
				t.Errorf("%s = %v, want no leaf", scorpioSwitch, leaf.Value)
			case tc.want == nil:
			case leaf == nil:
				t.Fatalf("no leaf at %s, want %v", scorpioSwitch, tc.want)
			case leaf.Value != tc.want || leaf.Provenance.Foundation != "feature."+scorpioFeature:
				t.Errorf("%s = %v from %s, want %v from feature.%s", scorpioSwitch, leaf.Value,
					leaf.Provenance.Foundation, tc.want, scorpioFeature)
			}
		})
	}
}

// TestRenderRefusesBrokenRole pins that a role the shipped catalogue cannot resolve for the target is a 422 naming the
// field, so the render never runs without the catalogue the profile's features come from.
func TestRenderRefusesBrokenRole(t *testing.T) {
	unknownRole := domainProfile(renderDomain)
	unknownRole.Role = undeclaredRole
	otherChart := domainProfile(renderDomain)
	otherChart.Role = model.RoleOperator
	tests := []struct {
		name      string
		profile   profile.Profile
		wantField string
	}{
		{name: "unknown role", profile: unknownRole, wantField: profile.FieldRole},
		{name: "role of another chart", profile: otherChart, wantField: profile.FieldRole},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, raw, _ := newProfileSession(t).render(tc.profile, "")
			if status != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want %d: %s", status, http.StatusUnprocessableEntity, raw)
			}
			if !strings.Contains(raw, `"`+tc.wantField+`"`) {
				t.Errorf("body %s does not name field %s", raw, tc.wantField)
			}
		})
	}
}
