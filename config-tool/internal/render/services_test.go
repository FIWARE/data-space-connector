package render

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	servicesAnswer      = "access.policies.services"
	credentialTypesID   = "dataspace.credentialTypes"
	routesPath          = "decentralizedIam.odrlAuthorization.apisix.routes"
	registrationsPath   = "decentralizedIam.vcAuthentication.vcverifier.registration.services"
	scorpioFeature      = "data.scorpio"
	tmforumFeature      = "contract.tmforum"
	externalFeature     = "data.external"
	policiesFeature     = "access.policies"
	verificationFeature = "access.verification"
	dataServiceID       = "data-service"
	tmfAPIID            = "tmf-api"
	ownServiceID        = "contract-management"
	userCredential      = "UserCredential"
	legalCredential     = "LegalPersonCredential"
	operatorCredential  = "OperatorCredential"
	marketCredential    = "MarketplaceCredential"
	discoveryURI        = "/.well-known/openid-configuration"
)

// tableFeatures are the features every row of the provider fixture needs on.
var tableFeatures = map[string]bool{
	scorpioFeature: true, tmforumFeature: true, externalFeature: true, policiesFeature: true, verificationFeature: true,
}

// credentialTypes is a dataspace.credentialTypes answer defining types.
func credentialTypes(types ...string) []any {
	out := []any{}
	for _, t := range types {
		out = append(out, map[string]any{"type": t, "description": t})
	}
	return out
}

// scope is a row scope requiring creds, each {type} or {type, format, query, issuers}.
func scope(name string, creds ...map[string]any) map[string]any {
	cs := []any{}
	for _, c := range creds {
		cs = append(cs, c)
	}
	return map[string]any{"name": name, "credentials": cs}
}

// dataServiceRow is the edited data-service seed of provider.yaml: default, legal (SD-JWT) and operator scopes.
func dataServiceRow() map[string]any {
	return map[string]any{
		"id": dataServiceID, "feature": scorpioFeature, "publicHost": "host.dataService",
		"address": map[string]any{"host": "data-service-scorpio", "port": 9090},
		"scopes": []any{
			scope("default", map[string]any{"type": userCredential}),
			scope("legal", map[string]any{"type": legalCredential, "format": model.FormatSDJWT}),
			scope("operator", map[string]any{"type": operatorCredential}),
		},
	}
}

// ownServiceRow is provider.yaml's contract-management service as an own row.
func ownServiceRow() map[string]any {
	return map[string]any{
		"id": ownServiceID, "feature": externalFeature, "publicHost": "host.contractManagement",
		"address": map[string]any{"host": "contract-management", "port": 8080},
		"scopes": []any{scope("external-marketplace",
			map[string]any{"type": marketCredential, "query": "mc-query", "issuers": model.IssuersAny})},
	}
}

// servicesProfile is the provider preset with every table feature on over the provider fixture's answers, plus the
// data space's credential types and rows as the table answer.
func servicesProfile(t *testing.T, bs []model.Bundle, rows ...map[string]any) profile.Profile {
	t.Helper()
	fixture, err := profile.ReadFile(providerProfile)
	if err != nil {
		t.Fatal(err)
	}
	p := toggled(t, bs, presetProfile(t, bs, roleProvider), tableFeatures)
	p.Answers = maps.Clone(fixture.Answers)
	p.Answers[credentialTypesID] = credentialTypes(userCredential, legalCredential, operatorCredential, marketCredential)
	if len(rows) > 0 {
		table := []any{}
		for _, r := range rows {
			table = append(table, r)
		}
		p.Answers[servicesAnswer] = table
	}
	return p
}

// renderTable renders p with its catalogue over loaded, which may be nil.
func renderTable(t *testing.T, bs []model.Bundle, p profile.Profile, loaded *load.Result) Tree {
	t.Helper()
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := Render(providerBundle(t), p, Options{Catalogue: cat, Overrides: loaded})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// loadSource loads src as a provider values file.
func loadSource(t *testing.T, src []byte) *load.Result {
	t.Helper()
	b := providerBundle(t)
	root := roundtrip.Path{}
	res, err := load.Load(src, "values.yaml", []model.Bundle{b}, load.Options{Root: &root, Bundle: &b})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// output is the values file tree writes, with nothing loaded.
func output(t *testing.T, tree Tree) []byte {
	t.Helper()
	out, err := yaml.Marshal(tree.Nested())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// composedList returns the composed list at path in tree, nil when the render writes none.
func composedList(t *testing.T, tree Tree, path string) []any {
	t.Helper()
	l, _ := subtree(tree.Nested(), mustPath(t, path)).([]any)
	return l
}

// keyed indexes the elements of the list at path in tree by their list key.
func keyed(t *testing.T, tree Tree, path string) map[string]map[string]any {
	t.Helper()
	l, ok := providerBundle(t).List(mustPath(t, path))
	if !ok {
		t.Fatalf("no lists row %s", path)
	}
	out := map[string]map[string]any{}
	for _, e := range composedList(t, tree, path) {
		k, _ := l.KeyOf(e)
		out[k], _ = e.(map[string]any)
	}
	return out
}

// routeKey is the lists key of a route without priority.
func routeKey(t *testing.T, host, uri string) string {
	t.Helper()
	l, _ := providerBundle(t).List(mustPath(t, routesPath))
	k, _ := l.KeyOf(map[string]any{"host": host, "uri": uri})
	return k
}

// resultOf returns the row result of id in tree.
func resultOf(tree Tree, id string) (ServiceResult, bool) {
	i := slices.IndexFunc(tree.Services, func(r ServiceResult) bool { return r.ID == id })
	if i < 0 {
		return ServiceResult{}, false
	}
	return tree.Services[i], true
}

const (
	hostDataServiceID = "host.dataService"
	hostTPPDataID     = "host.tppDataService"
	hostConsentID     = "host.consentDataService"
	renamedServiceID  = "data-service-v2"
	protectedURI      = "/*"
	clientSecretField = "client_secret"
	// clientSecretPlaceholder is the bundle's client_secret: bearer_only routes need none, so no secret is written.
	clientSecretPlaceholder = "unused"
)

// defaultOnlyRow is the data-service seed edited down to its default scope.
func defaultOnlyRow() map[string]any {
	r := dataServiceRow()
	r["scopes"] = []any{scope("default", map[string]any{"type": userCredential})}
	return r
}

// setRows replaces p's table answer by rows.
func setRows(p profile.Profile, rows ...map[string]any) profile.Profile {
	p.Answers = maps.Clone(p.Answers)
	table := []any{}
	for _, r := range rows {
		table = append(table, r)
	}
	p.Answers[servicesAnswer] = table
	return p
}

// outputList is the list at path the chart receives from tree over loaded, read through Values as the checks and
// the server read it.
func outputList(t *testing.T, tree Tree, loaded *load.Result, path string) []any {
	t.Helper()
	l, _ := finalValue(NewValues(tree, loaded), mustPath(t, path)).([]any)
	return l
}

// finalValue assembles the value at p from v alone: the rendered leaf, else the children the tree and the loaded file
// hold below p, else the loaded node.
func finalValue(v Values, p roundtrip.Path) any {
	if r, ok := v.Rendered(p); ok {
		return r
	}
	keys, indices := map[string]bool{}, map[int]bool{}
	for _, l := range v.Leaves() {
		if len(l.Path) > len(p) && slices.Equal(l.Path[:len(p)], p) {
			if i, ok := l.Path[len(p)].Index(); ok {
				indices[i] = true
			} else {
				k, _ := l.Path[len(p)].Key()
				keys[k] = true
			}
		}
	}
	n, loaded := v.Loaded(p)
	switch {
	case loaded && n.Kind == yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			keys[n.Content[i].Value] = true
		}
	case loaded && n.Kind == yaml.SequenceNode:
		for i := range n.Content {
			if !v.Cut(append(slices.Clone(p), roundtrip.Index(i))) {
				indices[i] = true
			}
		}
	}
	switch {
	case len(indices) > 0:
		out := make([]any, slices.Max(slices.Collect(maps.Keys(indices)))+1)
		for i := range indices {
			out[i] = finalValue(v, append(slices.Clone(p), roundtrip.Index(i)))
		}
		return out
	case len(keys) > 0:
		out := map[string]any{}
		for k := range keys {
			out[k] = finalValue(v, append(slices.Clone(p), roundtrip.Key(k)))
		}
		return out
	case loaded:
		var out any
		if err := n.Decode(&out); err == nil {
			return out
		}
	}
	return nil
}

// finalKeyed indexes outputList by list key.
func finalKeyed(t *testing.T, tree Tree, loaded *load.Result, path string) map[string]map[string]any {
	t.Helper()
	l, _ := providerBundle(t).List(mustPath(t, path))
	out := map[string]map[string]any{}
	for _, e := range outputList(t, tree, loaded, path) {
		k, _ := l.KeyOf(e)
		out[k], _ = e.(map[string]any)
	}
	return out
}

// retiredKeys are tree's retired elements as "<list> <key>".
func retiredKeys(tree Tree) []string {
	var out []string
	for _, r := range tree.Retired {
		out = append(out, r.List+" "+r.Key)
	}
	slices.Sort(out)
	return out
}

// pinnedPaths are the paths of tree's pinned leaves in the table's lists; a reloaded render pins the leaves load
// does not recognize elsewhere (feature switches, for one), which the table does not decide.
func pinnedPaths(tree Tree) []string {
	var out []string
	for _, l := range tree.Leaves {
		p := l.Path.String()
		if l.Provenance.Pinned && (strings.HasPrefix(p, routesPath+"[") || strings.HasPrefix(p, registrationsPath+"[")) {
			out = append(out, l.Path.String())
		}
	}
	return out
}

// statusOf is the status the render gave row id, "" when it lists none.
func statusOf(tree Tree, id string) string {
	r, _ := resultOf(tree, id)
	return r.Status
}

// rowKeys are the routes and registration keys of a row on host, as "<list> <key>", sorted.
func rowKeys(t *testing.T, host, id string) []string {
	t.Helper()
	out := []string{
		routesPath + " " + routeKey(t, host, discoveryURI), routesPath + " " + routeKey(t, host, protectedURI),
		registrationsPath + " " + id,
	}
	slices.Sort(out)
	return out
}

// TestServiceSeeds checks that a seed renders while its feature is on and is gated off, writing nothing, while not.
func TestServiceSeeds(t *testing.T) {
	bs := shippedBundles(t)
	for _, tc := range []struct {
		name    string
		set     map[string]bool
		id      string
		status  string
		written bool
	}{
		{"scorpio on", nil, dataServiceID, ServiceRendered, true},
		{"tmforum on", nil, tmfAPIID, ServiceRendered, true},
		{"scorpio off", map[string]bool{scorpioFeature: false}, dataServiceID, ServiceGatedOff, false},
		{"tmforum off", map[string]bool{tmforumFeature: false}, tmfAPIID, ServiceGatedOff, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := toggled(t, bs, servicesProfile(t, bs), tc.set)
			tree := renderTable(t, bs, p, nil)
			if got := statusOf(tree, tc.id); got != tc.status {
				t.Errorf("status = %q, want %q", got, tc.status)
			}
			if _, got := keyed(t, tree, registrationsPath)[tc.id]; got != tc.written {
				t.Errorf("registration %s written = %t, want %t", tc.id, got, tc.written)
			}
		})
	}
}

// TestSeedToggleKeepsEdit checks the ticket's acceptance: toggling data.scorpio off and on keeps the edited row.
func TestSeedToggleKeepsEdit(t *testing.T) {
	bs := shippedBundles(t)
	p := servicesProfile(t, bs, dataServiceRow())
	before := p.Answers[servicesAnswer]
	off := toggled(t, bs, p, map[string]bool{scorpioFeature: false})
	if !reflect.DeepEqual(off.Answers[servicesAnswer], before) {
		t.Errorf("toggling off changed the table to %v", off.Answers[servicesAnswer])
	}
	if _, ok := keyed(t, renderTable(t, bs, off, nil), registrationsPath)[dataServiceID]; ok {
		t.Error("data-service registered while data.scorpio is off")
	}
	on := toggled(t, bs, off, map[string]bool{scorpioFeature: true})
	if !reflect.DeepEqual(on.Answers[servicesAnswer], before) {
		t.Errorf("toggling on changed the table to %v", on.Answers[servicesAnswer])
	}
	reg := keyed(t, renderTable(t, bs, on, nil), registrationsPath)[dataServiceID]
	scopes, _ := reg[model.OidcScopesKey].(map[string]any)
	if _, ok := scopes["legal"]; !ok {
		t.Errorf("data-service scopes after toggling on = %v, want the edited legal scope", slices.Sorted(maps.Keys(scopes)))
	}
}

// TestServiceRowGates checks removed seeds, own rows behind data.external and rows behind access.verification.
func TestServiceRowGates(t *testing.T) {
	bs := shippedBundles(t)
	for _, tc := range []struct {
		name   string
		rows   []map[string]any
		set    map[string]bool
		id     string
		status string
		off    []string
	}{
		{name: "removed seed", rows: []map[string]any{{"id": dataServiceID, "removed": true}}, id: dataServiceID},
		{name: "own row with data.external on", rows: []map[string]any{ownServiceRow()}, id: ownServiceID, status: ServiceRendered},
		{name: "own row with data.external off", rows: []map[string]any{ownServiceRow()}, set: map[string]bool{externalFeature: false},
			id: ownServiceID, status: ServiceGatedOff, off: []string{externalFeature}},
		{name: "verification off", set: map[string]bool{verificationFeature: false},
			id: dataServiceID, status: ServiceGatedOff, off: []string{verificationFeature}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := toggled(t, bs, servicesProfile(t, bs, tc.rows...), tc.set)
			tree := renderTable(t, bs, p, nil)
			r, listed := resultOf(tree, tc.id)
			if tc.status == "" {
				if listed {
					t.Errorf("%s listed as %+v, want not in effect", tc.id, r)
				}
			} else if r.Status != tc.status || !slices.Equal(r.Off, tc.off) {
				t.Errorf("%s = %+v, want status %s off %v", tc.id, r, tc.status, tc.off)
			}
			_, registered := keyed(t, tree, registrationsPath)[tc.id]
			host := p.Answers[mustRow(t, providerBundle(t), p, tc.id)].(string)
			routes := keyed(t, tree, routesPath)
			_, routed := routes[routeKey(t, host, protectedURI)]
			if want := tc.status == ServiceRendered; registered != want || routed != want {
				t.Errorf("%s registered %t, routed %t, want %t", tc.id, registered, routed, want)
			}
		})
	}
}

// mustRow returns the publicHost id of row id, from p's stored rows or the bundle's seeds.
func mustRow(t *testing.T, b model.Bundle, p profile.Profile, id string) string {
	t.Helper()
	c, _ := b.Services()
	if v, ok := p.Answers[servicesAnswer]; ok {
		rows, err := model.ParseServiceRows(v)
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(rows, func(r model.ServiceRow) bool { return r.ID == id && !r.Removed }); i >= 0 {
			return rows[i].PublicHost
		}
	}
	seed, ok := c.Seed(id)
	if !ok {
		t.Fatalf("no row %s", id)
	}
	return seed.PublicHost
}

// TestServiceRewrite checks that address.path rewrites the protected route onto the in-cluster prefix.
func TestServiceRewrite(t *testing.T) {
	bs := shippedBundles(t)
	for _, tc := range []struct {
		name, addressPath, path, uri string
		want                         []any
	}{
		{"root path", "/api", "", protectedURI, []any{"^/(.*)", "/api/$1"}},
		{"sub path", "/api", "/v1/*", "/v1/*", []any{"^/v1/(.*)", "/api/$1"}},
		{"no address path", "", "", protectedURI, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := ownServiceRow()
			addr := row["address"].(map[string]any)
			if tc.addressPath != "" {
				addr["path"] = tc.addressPath
			}
			if tc.path != "" {
				row["path"] = tc.path
			}
			p := servicesProfile(t, bs, row)
			tree := renderTable(t, bs, p, nil)
			route, ok := keyed(t, tree, routesPath)[routeKey(t, p.Answers["host.contractManagement"].(string), tc.uri)]
			if !ok {
				t.Fatalf("no protected route at %s", tc.uri)
			}
			plugins, _ := route[routePlugins].(map[string]any)
			rw, has := plugins[proxyRewrite].(map[string]any)
			if tc.want == nil {
				if has {
					t.Errorf("proxy-rewrite = %v, want none", rw)
				}
				return
			}
			if got := rw["regex_uri"]; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("regex_uri = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// TestOwnRowSeedHost checks that a seed's host stays reserved to it, toggled off included, until it is removed.
func TestOwnRowSeedHost(t *testing.T) {
	c, _ := providerBundle(t).Services()
	own := ownServiceRow()
	own["publicHost"] = hostDataServiceID
	for _, tc := range []struct {
		name string
		rows []any
		ok   bool
	}{
		{"seed in effect", []any{own}, false},
		{"seed edited", []any{dataServiceRow(), own}, false},
		{"seed removed", []any{map[string]any{"id": dataServiceID, "removed": true}, own}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := c.CheckTable(tc.rows); (err == nil) != tc.ok {
				t.Errorf("CheckTable = %v, want ok %t", err, tc.ok)
			}
		})
	}
}

// TestSeedCredentialTypes checks that a seed renders nothing while the data space lacks its preferred type, with no
// fallback to another type.
func TestSeedCredentialTypes(t *testing.T) {
	bs := shippedBundles(t)
	for _, tc := range []struct {
		name  string
		types []any
	}{
		{"unanswered", nil},
		{"none defined", credentialTypes()},
		{"other types only", credentialTypes(legalCredential, marketCredential)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := servicesProfile(t, bs)
			if tc.types == nil {
				delete(p.Answers, credentialTypesID)
			} else {
				p.Answers[credentialTypesID] = tc.types
			}
			tree := renderTable(t, bs, p, nil)
			for _, id := range []string{dataServiceID, tmfAPIID} {
				if got := statusOf(tree, id); got != ServiceIncomplete {
					t.Errorf("%s status = %q, want %q", id, got, ServiceIncomplete)
				}
			}
			if regs := composedList(t, tree, registrationsPath); len(regs) != 0 {
				t.Errorf("registrations = %v, want none", regs)
			}
		})
	}
}

// proxied sets the proxy and private-CA answers on p, so routes carry proxy_opts and ssl_verify: true.
func proxied(p profile.Profile, on bool) profile.Profile {
	p.Answers = maps.Clone(p.Answers)
	for _, id := range []string{proxyHTTPSID, proxyHTTPID, proxyNoID, caSecretID} {
		delete(p.Answers, id)
	}
	if on {
		p.Answers[proxyHTTPSID] = referenceProxy
		p.Answers[caSecretID] = privateCASecret
	}
	return p
}

// attach renders p, loads the output as p's source, records the written elements and saves and reopens p, as the
// server does on attach and save; mutate may edit the output's nested values before it is loaded.
func attach(t *testing.T, bs []model.Bundle, p profile.Profile, mutate func(map[string]any)) (profile.Profile, *load.Result) {
	t.Helper()
	nested := renderTable(t, bs, p, nil).Nested()
	if mutate != nil {
		mutate(nested)
	}
	src, err := yaml.Marshal(nested)
	if err != nil {
		t.Fatal(err)
	}
	loaded := loadSource(t, src)
	cat, err := p.FeatureCatalogue(bs)
	if err != nil {
		t.Fatal(err)
	}
	written, err := Written(providerBundle(t), p, cat, loaded)
	if err != nil {
		t.Fatal(err)
	}
	p.Source = &profile.Source{File: "values.yaml", SHA256: ElementHash(string(src)), Written: written}
	data, err := profile.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := profile.Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return reopened, loaded
}

// TestServiceRoundTrip renders the data-service row, attaches the output as the profile's source, saves and reopens the
// profile and applies one change: the change takes effect, nothing is pinned and the row is never kept (ADR 0046).
func TestServiceRoundTrip(t *testing.T) {
	bs := shippedBundles(t)
	const newVerifier, newDataHost = "verifier.example.org", "data.example.org"
	for _, tc := range []struct {
		name    string
		change  func(t *testing.T, p profile.Profile) profile.Profile
		retired func(t *testing.T, p profile.Profile) []string
		check   func(t *testing.T, tree Tree, loaded *load.Result, p profile.Profile)
	}{
		{name: "add the legal scope",
			change: func(t *testing.T, p profile.Profile) profile.Profile { return setRows(p, dataServiceRow()) },
			check: func(t *testing.T, tree Tree, loaded *load.Result, p profile.Profile) {
				scopes, _ := finalKeyed(t, tree, loaded, registrationsPath)[dataServiceID][model.OidcScopesKey].(map[string]any)
				if _, ok := scopes["legal"]; !ok {
					t.Errorf("data-service scopes = %v, want legal", slices.Sorted(maps.Keys(scopes)))
				}
			}},
		{name: "change host.verifier",
			change: func(t *testing.T, p profile.Profile) profile.Profile {
				p.Answers = maps.Clone(p.Answers)
				p.Answers[hostVerifierID] = newVerifier
				return p
			},
			check: func(t *testing.T, tree Tree, loaded *load.Result, p profile.Profile) {
				route := finalKeyed(t, tree, loaded, routesPath)[routeKey(t, p.Answers[hostDataServiceID].(string), protectedURI)]
				refs := ServiceReferences([]any{route}, newVerifier)
				if len(refs) != 1 || refs[0].Service != dataServiceID {
					t.Errorf("protected route references %v on %s, want data-service", refs, newVerifier)
				}
			}},
		{name: "change host.dataService",
			change: func(t *testing.T, p profile.Profile) profile.Profile {
				p.Answers = maps.Clone(p.Answers)
				p.Answers[hostDataServiceID] = newDataHost
				return p
			},
			// The registration is keyed by id, so only the two routes of the old host retire.
			retired: func(t *testing.T, p profile.Profile) []string {
				return rowKeys(t, p.Answers[hostDataServiceID].(string), dataServiceID)[:2]
			},
			check: func(t *testing.T, tree Tree, loaded *load.Result, p profile.Profile) {
				if _, ok := finalKeyed(t, tree, loaded, routesPath)[routeKey(t, newDataHost, protectedURI)]; !ok {
					t.Errorf("no protected route on %s", newDataHost)
				}
			}},
		{name: "rename the row",
			change: func(t *testing.T, p profile.Profile) profile.Profile {
				own := defaultOnlyRow()
				own["id"], own["feature"] = renamedServiceID, externalFeature
				return setRows(p, map[string]any{"id": dataServiceID, "removed": true}, own)
			},
			retired: func(t *testing.T, p profile.Profile) []string {
				return []string{registrationsPath + " " + dataServiceID}
			},
			check: func(t *testing.T, tree Tree, loaded *load.Result, p profile.Profile) {
				if _, ok := finalKeyed(t, tree, loaded, registrationsPath)[renamedServiceID]; !ok {
					t.Errorf("no registration %s", renamedServiceID)
				}
			}},
		{name: "delete the seed",
			change: func(t *testing.T, p profile.Profile) profile.Profile {
				return setRows(p, map[string]any{"id": dataServiceID, "removed": true})
			},
			retired: func(t *testing.T, p profile.Profile) []string {
				return rowKeys(t, p.Answers[hostDataServiceID].(string), dataServiceID)
			}},
		{name: "toggle data.scorpio off",
			change: func(t *testing.T, p profile.Profile) profile.Profile {
				return toggled(t, bs, p, map[string]bool{scorpioFeature: false})
			},
			retired: func(t *testing.T, p profile.Profile) []string {
				return rowKeys(t, p.Answers[hostDataServiceID].(string), dataServiceID)
			}},
		{name: "toggle data.scorpio off and on",
			change: func(t *testing.T, p profile.Profile) profile.Profile {
				return toggled(t, bs, toggled(t, bs, setRows(p, dataServiceRow()), map[string]bool{scorpioFeature: false}), map[string]bool{scorpioFeature: true})
			},
			check: func(t *testing.T, tree Tree, loaded *load.Result, p profile.Profile) {
				scopes, _ := finalKeyed(t, tree, loaded, registrationsPath)[dataServiceID][model.OidcScopesKey].(map[string]any)
				if _, ok := scopes["legal"]; !ok {
					t.Errorf("data-service scopes = %v, want the edited legal scope back", slices.Sorted(maps.Keys(scopes)))
				}
			}},
		{name: "turn access.verification off",
			change: func(t *testing.T, p profile.Profile) profile.Profile {
				return toggled(t, bs, p, map[string]bool{verificationFeature: false})
			},
			retired: func(t *testing.T, p profile.Profile) []string {
				return slices.Sorted(slices.Values(slices.Concat(
					rowKeys(t, p.Answers[hostDataServiceID].(string), dataServiceID),
					rowKeys(t, p.Answers["host.tmfApi"].(string), tmfAPIID))))
			}},
	} {
		for _, withProxy := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/proxied=%t", tc.name, withProxy), func(t *testing.T) {
				p, loaded := attach(t, bs, proxied(servicesProfile(t, bs, defaultOnlyRow()), withProxy), nil)
				if len(p.Source.Written) == 0 {
					t.Fatal("attach recorded no written elements")
				}
				changed := tc.change(t, p)
				tree := renderTable(t, bs, changed, loaded)
				var want []string
				if tc.retired != nil {
					want = tc.retired(t, p)
				}
				if got := retiredKeys(tree); !slices.Equal(got, want) {
					t.Errorf("retired = %v, want %v", got, want)
				}
				if pins := pinnedPaths(tree); len(pins) > 0 {
					t.Errorf("pinned %v, want none", pins)
				}
				for _, r := range tree.Services {
					if r.Status == ServiceKept {
						t.Errorf("row %s kept", r.ID)
					}
				}
				if tc.check != nil {
					tc.check(t, tree, loaded, changed)
				}
			})
		}
	}
}

// TestServiceValuesOverlay reads a changed render over its attached source through Values, as the checks and the
// server do: a retired element shifts the list and an adopted one loses keys, and no loaded key of the old element at
// an index survives the overlay; the result equals a render with nothing loaded.
func TestServiceValuesOverlay(t *testing.T) {
	bs := shippedBundles(t)
	for _, tc := range []struct {
		name   string
		change func(profile.Profile) profile.Profile
	}{
		{"seed deleted, tmf-api shifts down", func(p profile.Profile) profile.Profile {
			return setRows(p, map[string]any{"id": dataServiceID, "removed": true})
		}},
		{"legal and operator scopes removed", func(p profile.Profile) profile.Profile {
			return setRows(p, defaultOnlyRow())
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, loaded := attach(t, bs, servicesProfile(t, bs, dataServiceRow()), nil)
			changed := tc.change(p)
			tree := renderTable(t, bs, changed, loaded)
			fresh := renderTable(t, bs, changed, nil)
			for _, list := range []string{routesPath, registrationsPath} {
				if got, want := outputList(t, tree, loaded, list), composedList(t, fresh, list); !reflect.DeepEqual(got, want) {
					t.Errorf("%s through Values = %v, want %v", list, got, want)
				}
			}
			v := NewValues(tree, loaded)
			for i := range outputList(t, tree, loaded, registrationsPath) {
				legal := mustPath(t, fmt.Sprintf("%s[%d].%s.legal", registrationsPath, i, model.OidcScopesKey))
				if n, ok := v.Loaded(legal); ok {
					t.Errorf("loaded %s survives the overlay: %v", legal, n.Value)
				}
			}
		})
	}
}

// opaPolicyField is the protected route's OPA policy, the field the hand-edit tests change.
const opaPolicyField = "policy"

// editRoute sets the OPA policy of the route at host and uri in a nested render to a hand-written value.
func editRoute(t *testing.T, host, uri string) func(map[string]any) {
	return func(nested map[string]any) {
		t.Helper()
		routes, _ := subtree(nested, mustPath(t, routesPath)).([]any)
		for _, e := range routes {
			r := e.(map[string]any)
			if r["host"] == host && r["uri"] == uri {
				r["plugins"].(map[string]any)["opa"].(map[string]any)[opaPolicyField] = "policy/hand-written"
				return
			}
		}
		t.Fatalf("no route %s %s", host, uri)
	}
}

// repeatRoute appends a second copy of the route at host and uri to a nested render, a key the file then repeats.
func repeatRoute(t *testing.T, host, uri string) func(map[string]any) {
	return func(nested map[string]any) {
		t.Helper()
		routes := mustPath(t, routesPath)
		parent := subtree(nested, routes[:len(routes)-1]).(map[string]any)
		for _, e := range parent["routes"].([]any) {
			if r := e.(map[string]any); r["host"] == host && r["uri"] == uri {
				parent["routes"] = append(parent["routes"].([]any), deepCopy(r))
				return
			}
		}
		t.Fatalf("no route %s %s", host, uri)
	}
}

// addRoute appends an out-of-table openid-connect route on host whose discovery names service on verifier.
func addRoute(t *testing.T, host, verifier, service string) func(map[string]any) {
	return func(nested map[string]any) {
		t.Helper()
		routes := mustPath(t, routesPath)
		parent := subtree(nested, routes[:len(routes)-1]).(map[string]any)
		parent["routes"] = append(parent["routes"].([]any), map[string]any{
			"host": host, "uri": protectedURI,
			"plugins": map[string]any{"openid-connect": map[string]any{
				"bearer_only": true, "use_jwks": true, "client_id": "hand-written",
				"discovery": "https://" + verifier + "/services/" + service + discoveryURI,
			}},
		})
	}
}

// loadedElement is the element of the loaded list at path with key k, nil when there is none.
func loadedElement(t *testing.T, loaded *load.Result, path, k string) any {
	t.Helper()
	l, _ := providerBundle(t).List(mustPath(t, path))
	_, elems := loadedList(loaded, mustPath(t, path))
	for _, e := range elems {
		if got, _ := l.KeyOf(e); got == k {
			return e
		}
	}
	return nil
}

// pinReasons maps the pinned table leaves of tree to their reasons.
func pinReasons(tree Tree) map[string]string {
	out := map[string]string{}
	for _, l := range tree.Leaves {
		if p := l.Path.String(); l.Provenance.Pinned && (strings.HasPrefix(p, routesPath+"[") || strings.HasPrefix(p, registrationsPath+"[")) {
			out[p] = l.Provenance.Reason
		}
	}
	return out
}

// answer is p's given or derived answer id.
func answer(t *testing.T, p profile.Profile, id string) string {
	t.Helper()
	a, err := Answers(providerBundle(t), p)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := a[id].(string)
	return s
}

// TestServiceHandEdits keeps hand-edited loaded elements verbatim: one at a row key pins it and keeps the row, one at
// a key the table no longer writes stays as a pin and is not retired (ADR 0046, Decision 3).
func TestServiceHandEdits(t *testing.T) {
	bs := shippedBundles(t)
	base := servicesProfile(t, bs, defaultOnlyRow())
	host := answer(t, base, hostDataServiceID)
	for _, tc := range []struct {
		name string
		// recorded attaches the clean render first, so written lists the route before the file is hand-edited.
		recorded bool
		change   func(profile.Profile) profile.Profile
		status   string
		reason   string
	}{
		{name: "edited route of a rendered row", status: ServiceKept},
		{name: "edited route at a retired key", recorded: true, status: "",
			change: func(p profile.Profile) profile.Profile {
				return setRows(p, map[string]any{"id": dataServiceID, "removed": true})
			}, reason: ReasonHandEdited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, loaded := attach(t, bs, base, editRoute(t, host, protectedURI))
			if tc.recorded {
				clean, _ := attach(t, bs, base, nil)
				p.Source = clean.Source
			}
			if tc.change != nil {
				p = tc.change(p)
			}
			tree := renderTable(t, bs, p, loaded)
			k := routeKey(t, host, protectedURI)
			want := loadedElement(t, loaded, routesPath, k)
			if got := finalKeyed(t, tree, loaded, routesPath)[k]; !reflect.DeepEqual(got, want) {
				t.Errorf("route %s = %v, want verbatim %v", k, got, want)
			}
			if got := statusOf(tree, dataServiceID); got != tc.status {
				t.Errorf("status = %q, want %q", got, tc.status)
			}
			if slices.Contains(retiredKeys(tree), routesPath+" "+k) {
				t.Errorf("hand-edited route %s retired", k)
			}
			if tc.status == ServiceKept {
				clean := keyed(t, renderTable(t, bs, p, nil), routesPath)[k]
				for _, l := range tree.Leaves {
					if !l.Provenance.Pinned || l.Provenance.Element != k {
						continue
					}
					want := valueAt(clean, l.Path[len(mustPath(t, routesPath))+1:])
					if !reflect.DeepEqual(l.Provenance.Rendered, want) {
						t.Errorf("pinned %s rendered = %v, want %v", l.Path, l.Provenance.Rendered, want)
					}
				}
			}
			reasons := pinReasons(tree)
			if len(reasons) == 0 {
				t.Fatal("no table pin")
			}
			for path, r := range reasons {
				if strings.HasPrefix(path, routesPath+"[") && r != tc.reason {
					t.Errorf("pin %s reason = %q, want %q", path, r, tc.reason)
				}
			}
		})
	}
}

// TestServiceDiffPinned diffs renders of a kept table route: a pinned or kept-loaded element is one change, reported
// only when what the render would write there changes, with the whole old and new rendered route.
func TestServiceDiffPinned(t *testing.T) {
	bs := shippedBundles(t)
	base := servicesProfile(t, bs, defaultOnlyRow())
	host := answer(t, base, hostDataServiceID)
	k := routeKey(t, host, protectedURI)
	same := func(p profile.Profile) profile.Profile { return p }
	withVerifier := func(p profile.Profile) profile.Profile {
		p.Answers = maps.Clone(p.Answers)
		p.Answers[hostVerifierID] = "verifier.example.org"
		return p
	}
	removed := func(p profile.Profile) profile.Profile {
		return setRows(p, map[string]any{"id": dataServiceID, "removed": true})
	}
	for _, tc := range []struct {
		name string
		// prev and next change the attached profile before each render; empty diffs next against an empty tree, as
		// the server does on its first render.
		prev, next func(profile.Profile) profile.Profile
		empty      bool
		// identical wants an empty diff.
		identical bool
		// before and after give the profile whose clean route is the change's value; nil wants no route change, and
		// a nil after a change whose element the render no longer writes.
		before, after func(profile.Profile) profile.Profile
	}{
		{name: "identical renders of a kept row", prev: same, next: same, identical: true},
		{name: "kept row, verifier changed", prev: same, next: withVerifier, before: same, after: withVerifier},
		{name: "identical renders of a kept-loaded route", prev: removed, next: removed, identical: true},
		{name: "kept-loaded route, first render", next: removed, empty: true},
		{name: "kept row turns kept-loaded", prev: same, next: removed, before: same},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, loaded := attach(t, bs, base, editRoute(t, host, protectedURI))
			clean, _ := attach(t, bs, base, nil)
			p.Source = clean.Source
			var prev Tree
			if !tc.empty {
				prev = renderTable(t, bs, tc.prev(p), loaded)
			}
			d := Diff(providerBundle(t), prev, renderTable(t, bs, tc.next(p), loaded))
			var changes []Change
			for _, g := range d.Groups {
				for _, c := range g.Changes {
					if c.Status == StatusPinned && c.Path.String() == routesPath {
						changes = append(changes, c)
					}
				}
			}
			if tc.identical {
				for _, g := range d.Groups {
					if len(g.Changes) != 0 {
						t.Errorf("identical renders: %s changes %+v", g.Foundation, g.Changes)
					}
				}
			}
			if tc.before == nil {
				if len(changes) != 0 {
					t.Fatalf("route changes = %+v, want none", changes)
				}
				return
			}
			if len(changes) != 1 {
				t.Fatalf("route changes = %+v, want one", changes)
			}
			c := changes[0]
			if !strings.HasSuffix(c.Element, elementKeySep+k) {
				t.Errorf("change of element %s, want %s", c.Element, k)
			}
			if want := keyed(t, renderTable(t, bs, tc.before(p), nil), routesPath)[k]; !c.HasBefore || !reflect.DeepEqual(c.Before, want) {
				t.Errorf("before = %v, want the whole rendered route %v", c.Before, want)
			}
			if tc.after == nil {
				if c.HasAfter {
					t.Errorf("after = %v, want none", c.After)
				}
			} else if want := keyed(t, renderTable(t, bs, tc.after(p), nil), routesPath)[k]; !c.HasAfter || !reflect.DeepEqual(c.After, want) {
				t.Errorf("after = %v, want the whole rendered route %v", c.After, want)
			}
			if want := loadedElement(t, loaded, routesPath, k); !reflect.DeepEqual(c.Kept, want) {
				t.Errorf("kept = %v, want the loaded route %v", c.Kept, want)
			}
		})
	}
}

// TestServiceNoEvidence loads a file with an empty written: an element equal to the seed render is adopted, an edited
// one is pinned, and nothing is ever retired (ADR 0046, Decision 3).
func TestServiceNoEvidence(t *testing.T) {
	bs := shippedBundles(t)
	seedOnly := servicesProfile(t, bs)
	host := answer(t, seedOnly, hostDataServiceID)
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
		status string
		// reason is a pin reason the render must give.
		reason string
	}{
		{name: "unedited seed elements are adopted", status: ServiceRendered},
		// Only the route is pinned; the unedited registration is still adopted.
		{name: "an edited seed route is pinned", mutate: editRoute(t, host, protectedURI), status: ServiceKept},
		{name: "a repeated seed route stays", mutate: repeatRoute(t, host, protectedURI), status: ServiceRendered, reason: ReasonDuplicate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, loaded := attach(t, bs, seedOnly, tc.mutate)
			p := servicesProfile(t, bs, dataServiceRow())
			p.Source = nil
			tree := renderTable(t, bs, p, loaded)
			if got := statusOf(tree, dataServiceID); got != tc.status {
				t.Errorf("status = %q, want %q", got, tc.status)
			}
			reg := finalKeyed(t, tree, loaded, registrationsPath)[dataServiceID]
			scopes, _ := reg["oidcScopes"].(map[string]any)
			if _, ok := scopes["legal"]; !ok {
				t.Error("registration not adopted: no legal scope")
			}
			if len(tree.Retired) > 0 {
				t.Errorf("retired %v without evidence", retiredKeys(tree))
			}
			if reasons := pinReasons(tree); tc.reason != "" && !slices.Contains(slices.Collect(maps.Values(reasons)), tc.reason) {
				t.Errorf("pin reasons %v, want one %q", reasons, tc.reason)
			}
		})
	}
	src, err := os.ReadFile(providerValues)
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []string{tmforumFeature, verificationFeature} {
		t.Run("provider.yaml with "+off+" off", func(t *testing.T) {
			loaded := loadSource(t, src)
			// Without proxy answers no US-3.6 each leaf touches the loaded routes.
			p := toggled(t, bs, proxied(servicesProfile(t, bs, dataServiceRow(), ownServiceRow()), false), map[string]bool{off: false})
			tree := renderTable(t, bs, p, loaded)
			if len(tree.Retired) > 0 {
				t.Errorf("retired %v without evidence", retiredKeys(tree))
			}
			tmfHost := answer(t, p, "host.tmfApi")
			for list, keys := range map[string][]string{
				registrationsPath: {tmfAPIID},
				routesPath:        {routeKey(t, tmfHost, discoveryURI), routeKey(t, tmfHost, protectedURI)},
			} {
				final := finalKeyed(t, tree, loaded, list)
				for _, k := range keys {
					if want := loadedElement(t, loaded, list, k); !reflect.DeepEqual(any(final[k]), want) {
						t.Errorf("%s %s = %v, want verbatim %v", list, k, final[k], want)
					}
				}
			}
		})
	}
}

// TestReferencedRegistrationKept keeps a registration the table no longer writes while a kept route's discovery names
// it: listed as a pin naming the route, never retired, while the row's own routes retire (ADR 0046, Decision 3).
func TestReferencedRegistrationKept(t *testing.T) {
	bs := shippedBundles(t)
	base := servicesProfile(t, bs, defaultOnlyRow())
	verifier := answer(t, base, "host.verifier")
	for _, tc := range []struct {
		name, refHost, service string
		// routesRetire: the row's routes leave; a rename on the same host adopts them instead.
		routesRetire bool
		change       func(profile.Profile) profile.Profile
	}{
		{"tmforum off, TPP route", hostTPPDataID, tmfAPIID, true, func(p profile.Profile) profile.Profile {
			return toggled(t, bs, p, map[string]bool{tmforumFeature: false})
		}},
		{"data-service deleted, consent route", hostConsentID, dataServiceID, true, func(p profile.Profile) profile.Profile {
			return setRows(p, map[string]any{"id": dataServiceID, "removed": true})
		}},
		{"data-service renamed, consent route", hostConsentID, dataServiceID, false, func(p profile.Profile) profile.Profile {
			own := defaultOnlyRow()
			own["id"], own["feature"] = renamedServiceID, externalFeature
			return setRows(p, map[string]any{"id": dataServiceID, "removed": true}, own)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refHost := answer(t, base, tc.refHost)
			p, loaded := attach(t, bs, base, addRoute(t, refHost, verifier, tc.service))
			tree := renderTable(t, bs, tc.change(p), loaded)
			retired := retiredKeys(tree)
			if slices.Contains(retired, registrationsPath+" "+tc.service) {
				t.Errorf("referenced registration %s retired", tc.service)
			}
			rowHost := answer(t, base, mustRow(t, providerBundle(t), base, tc.service))
			if k := routeKey(t, rowHost, protectedURI); slices.Contains(retired, routesPath+" "+k) != tc.routesRetire {
				t.Errorf("route %s retired = %t, want %t", k, !tc.routesRetire, tc.routesRetire)
			}
			if want := loadedElement(t, loaded, registrationsPath, tc.service); !reflect.DeepEqual(any(finalKeyed(t, tree, loaded, registrationsPath)[tc.service]), want) {
				t.Errorf("registration %s not kept verbatim", tc.service)
			}
			wantReason := ReasonReferenced + refHost + " " + protectedURI
			reasons := pinReasons(tree)
			if !slices.Contains(slices.Collect(maps.Values(reasons)), wantReason) {
				t.Errorf("pin reasons %v, want one %q", reasons, wantReason)
			}
		})
	}
}

// TestServiceReferences names a service only for an openid-connect discovery URL on the verifier host.
func TestServiceReferences(t *testing.T) {
	const verifier = "verifier.example.org"
	route := func(oidc map[string]any) any {
		r := map[string]any{"host": "a.example.org", "uri": protectedURI}
		if oidc != nil {
			r["plugins"] = map[string]any{"openid-connect": oidc}
		}
		return r
	}
	for _, tc := range []struct {
		name  string
		route any
		want  []ServiceReference
	}{
		{"discovery on the verifier", route(map[string]any{"discovery": "https://" + verifier + "/services/svc" + discoveryURI}),
			[]ServiceReference{{Host: "a.example.org", URI: protectedURI, Service: "svc"}}},
		{"discovery on another host", route(map[string]any{"discovery": "https://other.example.org/services/svc" + discoveryURI}), nil},
		{"client_id alone", route(map[string]any{"client_id": "svc"}), nil},
		{"no openid-connect", route(nil), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ServiceReferences([]any{tc.route}, verifier); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ServiceReferences = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// roleless strips p's role and feature states, as a profile from before E2.
func roleless(p profile.Profile) profile.Profile {
	p.Role, p.Features = "", nil
	return p
}

// TestServicesNoRole renders no row without a role and leaves a loaded provider.yaml's table verbatim (Decision 4).
func TestServicesNoRole(t *testing.T) {
	bs := shippedBundles(t)
	// Without proxy answers no US-3.6 each leaf touches the loaded routes.
	p := roleless(proxied(servicesProfile(t, bs, dataServiceRow(), ownServiceRow()), false))
	tree := renderTable(t, bs, p, nil)
	if len(tree.Services) > 0 || composedList(t, tree, routesPath) != nil || composedList(t, tree, registrationsPath) != nil {
		t.Errorf("role-less render wrote the table: %+v", tree.Services)
	}
	src, err := os.ReadFile(providerValues)
	if err != nil {
		t.Fatal(err)
	}
	loaded := loadSource(t, src)
	tree = renderTable(t, bs, p, loaded)
	if len(tree.Retired) > 0 {
		t.Errorf("retired %v", retiredKeys(tree))
	}
	for _, list := range []string{routesPath, registrationsPath} {
		_, want := loadedList(loaded, mustPath(t, list))
		if got := outputList(t, tree, loaded, list); !reflect.DeepEqual(got, want) {
			t.Errorf("%s changed without a role", list)
		}
	}
	written, err := Written(providerBundle(t), p, model.Bundle{}, loaded)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) > 0 {
		t.Errorf("role-less attach recorded %v", written)
	}
}

// TestWritten records the attach render's elements and the prior entries whose elements are still in the file.
func TestWritten(t *testing.T) {
	bs := shippedBundles(t)
	base := servicesProfile(t, bs, defaultOnlyRow())
	host := answer(t, base, hostDataServiceID)
	protected := routeKey(t, host, protectedURI)
	_, edited := attach(t, bs, base, editRoute(t, host, protectedURI))
	editedHash := ElementHash(loadedElement(t, edited, routesPath, protected))
	// Unedited, the protected route equals the attach render.
	_, clean := attach(t, bs, base, nil)
	cleanHash := ElementHash(loadedElement(t, clean, routesPath, protected))
	stale := strings.Repeat("0", len(editedHash))
	for _, tc := range []struct {
		name  string
		p     profile.Profile
		prior []profile.WrittenElement
		// clean attaches the unedited render instead of the file with the hand-edited route.
		clean bool
		want  string
	}{
		{name: "an element equal to the attach render", p: base, clean: true, want: cleanHash},
		{name: "a prior entry still in the file", p: base, want: editedHash,
			prior: []profile.WrittenElement{{List: profile.WrittenRoutes, Key: protected, SHA256: editedHash}}},
		{name: "a prior entry whose element changed", p: base,
			prior: []profile.WrittenElement{{List: profile.WrittenRoutes, Key: protected, SHA256: stale}}},
		{name: "a role-less profile", p: roleless(base)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.p
			p.Source = &profile.Source{File: "values.yaml", SHA256: stale, Written: tc.prior}
			cat, err := p.FeatureCatalogue(bs)
			if err != nil {
				t.Fatal(err)
			}
			loaded := edited
			if tc.clean {
				loaded = clean
			}
			written, err := Written(providerBundle(t), p, cat, loaded)
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			for _, w := range written {
				if w.List == profile.WrittenRoutes && w.Key == protected {
					got = w.SHA256
				}
			}
			if got != tc.want {
				t.Errorf("written %s = %q, want %q", protected, got, tc.want)
			}
			if tc.p.Role == "" && len(written) > 0 {
				t.Errorf("role-less attach recorded %v", written)
			}
		})
	}
}

// TestServicesNoSecret writes only the bundle's client_secret placeholder: bearer_only routes need no secret.
func TestServicesNoSecret(t *testing.T) {
	bs := shippedBundles(t)
	tree := renderTable(t, bs, servicesProfile(t, bs, dataServiceRow(), ownServiceRow()), nil)
	for _, e := range composedList(t, tree, routesPath) {
		oidc, ok := e.(map[string]any)["plugins"].(map[string]any)["openid-connect"].(map[string]any)
		if ok && oidc[clientSecretField] != clientSecretPlaceholder {
			t.Errorf("route %v writes %s %v", elementName(routesPath, e.(map[string]any)), clientSecretField, oidc[clientSecretField])
		}
	}
}
