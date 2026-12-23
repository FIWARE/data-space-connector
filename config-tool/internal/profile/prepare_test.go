package profile

import (
	"reflect"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

func TestPreparedModel(t *testing.T) {
	olderRef := ModelRef{Chart: dscChart, Version: older, Revision: 1}
	latestRef := ModelRef{Chart: dscChart, Version: latest, Revision: shippedRev}
	tests := []struct {
		name         string
		chart        string
		chartVersion string
		held         ModelRef
		want         ModelRef
	}{
		{name: "chart version wins over the held model", chart: dscChart, chartVersion: latest, held: olderRef, want: latestRef},
		{name: "unshipped chart version", chart: dscChart, chartVersion: unshipped, want: ModelRef{Chart: dscChart, Version: unshipped}},
		{name: "held model keeps its version, with the shipped revision", chart: dscChart,
			held: ModelRef{Chart: dscChart, Version: older, Revision: 7}, want: olderRef},
		{name: "held model of another chart", chart: dscChart, held: ModelRef{Chart: "other", Version: older}, want: latestRef},
		{name: "held model not shipped", chart: dscChart, held: ModelRef{Chart: dscChart, Version: unshipped}, want: latestRef},
		{name: "nothing held", chart: dscChart, want: latestRef},
		{name: "unshipped chart", chart: "other", want: ModelRef{Chart: "other"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := preparedModel(testBundles, Target{Chart: tc.chart, ChartVersion: tc.chartVersion}, tc.held); got != tc.want {
				t.Errorf("preparedModel = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPreparedCatalogue(t *testing.T) {
	const (
		newerRev   = 3
		rolelessV  = "0.9.0"
		heldRevOld = 5
	)
	roles := []model.Role{{ID: model.RoleOperator, Chart: taChart}}
	bundles := []model.Bundle{
		{Chart: dscChart, Version: latest, Revision: newerRev, Latest: true, Roles: roles},
		{Chart: dscChart, Version: older, Revision: 1, Roles: roles},
		{Chart: dscChart, Version: rolelessV, Revision: 1},
		{Chart: taChart, Version: taVersion, Revision: 1, Latest: true},
	}
	ta := ModelRef{Chart: taChart, Version: taVersion, Revision: 1}
	newer := &ModelRef{Chart: dscChart, Version: latest, Revision: newerRev}
	olderRef := &ModelRef{Chart: dscChart, Version: older, Revision: 1}
	tests := []struct {
		name  string
		model ModelRef
		role  string
		held  *ModelRef
		want  *ModelRef
	}{
		{name: "no role", model: ta, held: newer},
		{name: "model declares the roles", model: *newer, role: model.RoleProvider, held: olderRef},
		{name: "fallback when nothing is held", model: ta, role: model.RoleOperator, want: newer},
		{name: "older held catalogue is kept, with the shipped revision", model: ta, role: model.RoleOperator,
			held: &ModelRef{Chart: dscChart, Version: older, Revision: heldRevOld}, want: olderRef},
		{name: "held catalogue not shipped", model: ta, role: model.RoleOperator, held: &ModelRef{Chart: dscChart, Version: unshipped}, want: newer},
		{name: "held catalogue without roles", model: ta, role: model.RoleOperator, held: &ModelRef{Chart: dscChart, Version: rolelessV}, want: newer},
		{name: "held catalogue of another chart", model: ta, role: model.RoleOperator, held: &ta, want: newer},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := preparedCatalogue(bundles, tc.model, tc.role, tc.held)
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Errorf("preparedCatalogue = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPrepare(t *testing.T) {
	const staleRev = 1
	latestRef := ModelRef{Chart: dscChart, Version: latest, Revision: shippedRev}
	taRef := ModelRef{Chart: taChart, Version: taVersion, Revision: 1}
	base := func() Profile {
		p := Profile{Model: latestRef, Target: validTarget()}
		p.Target.ChartVersion = latest
		return p
	}
	want := func(edit func(*Profile)) Profile {
		p := base()
		p.Format, p.Answers, p.Secrets = FormatVersion, map[string]any{}, map[string]SecretRef{}
		if edit != nil {
			edit(&p)
		}
		return p
	}
	operator := func(p *Profile) {
		p.Role = model.RoleOperator
		p.Target.Chart, p.Target.ChartVersion = taChart, ""
		p.Model = taRef
	}
	tests := []struct {
		name string
		in   func(*Profile)
		want Profile
	}{
		{name: "unsorted open", in: func(p *Profile) { p.Open = []OpenQuestion{{Field: "b"}, {Field: "a"}} },
			want: want(func(p *Profile) { p.Open = []OpenQuestion{{Field: "a"}, {Field: "b"}} })},
		{name: "nil answers", in: func(p *Profile) { p.Answers = nil }, want: want(nil)},
		{name: "stale secrets", in: func(p *Profile) { p.Secrets = map[string]SecretRef{"x": {}} }, want: want(nil)},
		{name: "stale catalogue gets the shipped revision", in: func(p *Profile) {
			operator(p)
			p.Catalogue = &ModelRef{Chart: dscChart, Version: latest, Revision: staleRev}
		}, want: want(func(p *Profile) {
			operator(p)
			p.Catalogue = &latestRef
		})},
		{name: "catalogue equal to the model", in: func(p *Profile) {
			p.Role = model.RoleProvider
			p.Catalogue = &latestRef
		}, want: want(func(p *Profile) { p.Role = model.RoleProvider })},
		{name: "no role drops the catalogue", in: func(p *Profile) { p.Catalogue = &latestRef }, want: want(nil)},
		{name: "model follows the target's chart version", in: func(p *Profile) {
			p.Model = ModelRef{Chart: dscChart, Version: older, Revision: staleRev}
		}, want: want(nil)},
		{name: "unshipped version records revision 0", in: func(p *Profile) { p.Target.ChartVersion = unshipped },
			want: want(func(p *Profile) {
				p.Target.ChartVersion = unshipped
				p.Model = ModelRef{Chart: dscChart, Version: unshipped}
			})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.in(&in)
			got := Prepare(testBundles, in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Prepare =\n%+v\nwant\n%+v", got, tc.want)
			}
			if again := Prepare(testBundles, got); !reflect.DeepEqual(again, got) {
				t.Errorf("Prepare is not idempotent:\n%+v\nthen\n%+v", got, again)
			}
		})
	}
}
