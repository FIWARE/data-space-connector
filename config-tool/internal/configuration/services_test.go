package configuration

import (
	"reflect"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	policies       = "access.policies"
	verification   = "access.verification"
	services       = "access.policies.services"
	scorpio        = "data.scorpio"
	tmforum        = "contract.tmforum"
	external       = "data.external"
	dataService    = "data-service"
	ownService     = "own-api"
	userCredential = "UserCredential"
	// handRegistration is a hand-written data-service registration, which pins the Scorpio seed.
	handRegistration = `decentralizedIam:
  vcAuthentication:
    vcverifier:
      registration:
        services:
          - id: data-service
            defaultOidcScope: hand-written
`
)

// serviceRow is a table row with one scope default requiring UserCredential.
func serviceRow(id, feature, publicHost string) map[string]any {
	return map[string]any{
		"id": id, "feature": feature, "publicHost": publicHost,
		"address": map[string]any{"host": id, "port": 8080},
		"scopes": []any{map[string]any{"name": "default",
			"credentials": []any{map[string]any{"type": userCredential}}}},
	}
}

// servicesPages renders p over the loaded src (none when empty) and returns its access.policies page.
func servicesPages(t *testing.T, bs []model.Bundle, p profile.Profile, src string) Page {
	t.Helper()
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	b := bundleOf(t, bs, p)
	var res *load.Result
	if src != "" {
		if res, err = load.Load([]byte(src), "values.yaml", bs, load.Options{Bundle: b}); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := render.Render(*b, p, render.Options{Catalogue: cat, Overrides: res})
	if err != nil {
		t.Fatal(err)
	}
	return find(t, pagesOf(t, bs, p, Loaded{Services: tree.Services}, b), policies)
}

// TestPageServices pins the services table on its page (ADR 0046, Decision 4): every effective row with the state
// the render gave it, the question answered by a stored row, kept by a hand-written element and missing while a seed
// has no credential.
func TestPageServices(t *testing.T) {
	bs := shipped(t)
	seeded := ServiceRow{ID: dataService, Feature: scorpio, State: render.ServiceSeeded}
	// A seed of an off feature stays on the page, gated off.
	tmfOff := ServiceRow{ID: "tmf-api", Feature: tmforum, State: RowGatedOff, Off: []string{tmforum}}
	tests := []struct {
		name   string
		set    map[string]bool
		types  bool
		rows   []any
		loaded string
		want   []ServiceRow
		status Status
		// answered, kept and missing say where the services question is classified.
		answered, kept, missing bool
	}{
		{name: "seed renders", types: true, want: []ServiceRow{seeded, tmfOff}, status: StatusDefaults},
		{name: "seed without a credential", want: []ServiceRow{{ID: dataService, Feature: scorpio,
			State: render.ServiceSeeded, Incomplete: true}, tmfOff}, status: StatusIncomplete, missing: true},
		{name: "edited seed", types: true, rows: []any{serviceRow(dataService, scorpio, "host.dataService")},
			want:   []ServiceRow{{ID: dataService, Feature: scorpio, State: render.ServiceEdited}, tmfOff},
			status: StatusConfigured, answered: true},
		{name: "own row", set: map[string]bool{external: true}, types: true,
			rows:   []any{serviceRow(ownService, external, "host.contractManagement")},
			want:   []ServiceRow{seeded, tmfOff, {ID: ownService, Feature: external, State: render.ServiceOwn}},
			status: StatusConfigured, answered: true},
		{name: "removed seed", types: true, rows: []any{map[string]any{"id": dataService, "removed": true}},
			want: []ServiceRow{tmfOff}, status: StatusConfigured, answered: true},
		{name: "verification off", set: map[string]bool{verification: false}, types: true,
			want: []ServiceRow{{ID: dataService, Feature: scorpio, State: RowGatedOff, Off: []string{verification}},
				{ID: "tmf-api", Feature: tmforum, State: RowGatedOff, Off: []string{verification, tmforum}}},
			status: StatusDefaults},
		{name: "hand-written registration", types: true, loaded: handRegistration,
			want: []ServiceRow{{ID: dataService, Feature: scorpio, State: RowKept}, tmfOff}, kept: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			set := map[string]bool{policies: true, verification: true, scorpio: true, tmforum: false, external: false}
			for id, on := range tc.set {
				set[id] = on
			}
			p := preset(t, bs, roleProvider, set)
			p.Answers = map[string]any{domainBase: "example.org", "dataspace.tirAddress": "https://tir.example.org/"}
			if tc.types {
				p.Answers["dataspace.credentialTypes"] = []any{map[string]any{model.CredentialTypeKey: userCredential}}
			}
			if tc.rows != nil {
				p.Answers[services] = tc.rows
			}
			pg := servicesPages(t, bs, p, tc.loaded)
			if !reflect.DeepEqual(pg.Services, tc.want) {
				t.Errorf("Services = %+v, want %+v", pg.Services, tc.want)
			}
			for _, c := range []struct {
				name string
				ids  []string
				want bool
			}{{"Answered", pg.Answered, tc.answered}, {"Kept", pg.Kept, tc.kept}, {"Missing", pg.Missing, tc.missing}} {
				if got := slices.Contains(c.ids, services); got != c.want {
					t.Errorf("%s holds %s = %v, want %v (%v)", c.name, services, got, c.want, c.ids)
				}
			}
			if tc.status != "" && pg.Status != tc.status {
				t.Errorf("Status = %s, want %s", pg.Status, tc.status)
			}
		})
	}
}
