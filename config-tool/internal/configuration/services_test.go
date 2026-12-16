package configuration

import (
	"os"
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
	providerValues = "../../../k3s/provider.yaml"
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

// readProvider returns k3s/provider.yaml.
func readProvider(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(providerValues)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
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
	seeded := ServiceRow{ID: dataService, Feature: scorpio, Kind: render.ServiceSeeded, Status: render.ServiceRendered}
	// A seed of an off feature stays on the page, gated off.
	tmfOff := ServiceRow{ID: "tmf-api", Feature: tmforum, Kind: render.ServiceSeeded, Status: render.ServiceGatedOff,
		Off: []string{tmforum}}
	edited := []any{serviceRow(dataService, scorpio, "host.dataService")}
	// k3sHosts are the hosts k3s/provider.yaml routes and discovers on, as a load derives them.
	k3sHosts := map[string]any{"host.dataService": "mp-data-service.127.0.0.1.nip.io",
		"host.verifier": "verifier.mp-operations.org"}
	tests := []struct {
		name  string
		set   map[string]bool
		types bool
		// answers are set over the base answers; a nil value deletes one.
		answers map[string]any
		rows    []any
		loaded  string
		want    []ServiceRow
		status  Status
		// answered, kept and missing say where the services question is classified.
		answered, kept, missing bool
	}{
		{name: "seed renders", types: true, want: []ServiceRow{seeded, tmfOff}, status: StatusDefaults},
		{name: "seed without a credential", want: []ServiceRow{{ID: dataService, Feature: scorpio,
			Kind: render.ServiceSeeded, Status: render.ServiceIncomplete}, tmfOff}, status: StatusIncomplete, missing: true},
		{name: "seed without a credential, served by the loaded file", answers: k3sHosts, loaded: readProvider(t),
			want: []ServiceRow{{ID: dataService, Feature: scorpio, Kind: render.ServiceSeeded, Status: render.ServiceKept},
				tmfOff}, kept: true},
		{name: "edited seed", types: true, rows: edited,
			want: []ServiceRow{{ID: dataService, Feature: scorpio, Kind: render.ServiceEdited,
				Status: render.ServiceRendered}, tmfOff},
			status: StatusConfigured, answered: true},
		{name: "edited seed gated off", set: map[string]bool{scorpio: false}, types: true, rows: edited,
			want: []ServiceRow{{ID: dataService, Feature: scorpio, Kind: render.ServiceEdited,
				Status: render.ServiceGatedOff, Off: []string{scorpio}}, tmfOff},
			answered: true},
		{name: "unready seed", types: true, answers: map[string]any{"dataspace.tirAddress": nil},
			want: []ServiceRow{{ID: dataService, Feature: scorpio, Kind: render.ServiceSeeded,
				Status: render.ServiceUnready}, tmfOff}},
		{name: "own row", set: map[string]bool{external: true}, types: true,
			rows: []any{serviceRow(ownService, external, "host.contractManagement")},
			want: []ServiceRow{seeded, tmfOff, {ID: ownService, Feature: external, Kind: render.ServiceOwn,
				Status: render.ServiceRendered}},
			status: StatusConfigured, answered: true},
		{name: "removed seed", types: true, rows: []any{map[string]any{"id": dataService, "removed": true}},
			want: []ServiceRow{tmfOff}, status: StatusConfigured, answered: true},
		{name: "verification off", set: map[string]bool{verification: false}, types: true,
			want: []ServiceRow{{ID: dataService, Feature: scorpio, Kind: render.ServiceSeeded,
				Status: render.ServiceGatedOff, Off: []string{verification}},
				{ID: "tmf-api", Feature: tmforum, Kind: render.ServiceSeeded, Status: render.ServiceGatedOff,
					Off: []string{verification, tmforum}}},
			status: StatusDefaults},
		{name: "hand-written registration", types: true, loaded: handRegistration,
			want: []ServiceRow{{ID: dataService, Feature: scorpio, Kind: render.ServiceSeeded, Status: render.ServiceKept},
				tmfOff}, kept: true},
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
			for id, v := range tc.answers {
				if v == nil {
					delete(p.Answers, id)
				} else {
					p.Answers[id] = v
				}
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
