package render

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/FIWARE/data-space-connector/config-tool/internal/dataspace"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Kinds of a row of the effective services table (ADR 0046, Decision 4).
const (
	// ServiceSeeded is a bundle seed no stored row replaces.
	ServiceSeeded = "seeded"
	// ServiceEdited is a stored row with a seed's id.
	ServiceEdited = "edited"
	// ServiceOwn is a stored row that is no seed's.
	ServiceOwn = "own"
)

// Statuses of a row in a render.
const (
	// ServiceRendered: the row's routes and registration are written.
	ServiceRendered = "rendered"
	// ServiceKept: the loaded file holds a hand-written version of one of the row's elements, which stays verbatim.
	ServiceKept = "kept"
	// ServiceGatedOff: a feature the row needs is off (Off names them); nothing is written.
	ServiceGatedOff = "gatedOff"
	// ServiceIncomplete: a seed whose credential type the data space does not define; nothing is written.
	ServiceIncomplete = "incomplete"
	// ServiceUnready: an answer the templates read is unresolved; nothing is written.
	ServiceUnready = "unready"
)

// FnServices is the Fn of a leaf the services table writes.
const FnServices = "services"

// ReasonReferenced prefixes the reason a registration the table no longer writes stays: a kept route uses it.
const ReasonReferenced = "referenced by route "

// ReasonDuplicate is the reason a second loaded element at a key the table writes stays: nothing says the tool wrote it.
const ReasonDuplicate = "a second element at a key the table writes"

// ReasonHandEdited is the reason a loaded element at a key the table once wrote stays verbatim.
const ReasonHandEdited = "hand-edited at a key the table no longer writes"

// discoveryPath matches the path of a verifier service's discovery document and captures the service id.
var discoveryPath = regexp.MustCompile("^" + regexp.QuoteMeta(model.DiscoveryPathPrefix) + "([^/]+)" +
	regexp.QuoteMeta(model.DiscoveryPathSuffix) + "$")

// openIDConnect is the APISIX plugin whose discovery URL names a verifier service; discoveryField is that URL.
const (
	routePlugins   = model.RoutePlugins
	openIDConnect  = model.OpenIDConnectPlugin
	discoveryField = model.DiscoveryField
	proxyRewrite   = model.ProxyRewritePlugin
	rewriteURI     = model.RewriteURIField
	routeHost      = "host"
	routeURI       = "uri"
)

// Service is one row of the effective services table: a seed of the bundle or a stored row.
type Service struct {
	Row  model.ServiceRow
	Kind string
	// Gates are the features that must all be on for the row to render, sorted.
	Gates []string
}

// ServiceResult is what a render did with one row of the effective table.
type ServiceResult struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	// Off are the gating features that are off; set for ServiceGatedOff only.
	Off []string `json:"off,omitempty"`
	// Served marks a ServiceIncomplete seed the output serves anyway: a loaded registration of its id stays and a route
	// on its own public host references it (ADR 0046, Decision 7).
	Served bool `json:"served,omitempty"`
}

// Retired is a tool-written element of the loaded file that the render drops, because the table no longer writes
// its key (ADR 0046, Decision 3).
type Retired struct {
	// Service is the verifier service id the element belonged to; empty when the element names none.
	Service string `json:"service"`
	List    string `json:"list"`
	Key     string `json:"key"`
}

// ServiceReference is an openid-connect route whose discovery URL names a verifier service.
type ServiceReference struct {
	Host    string `json:"host"`
	URI     string `json:"uri"`
	Service string `json:"service"`
}

// EffectiveServices returns the rows in effect in bundle order: every seed overlaid by the stored row of its id,
// minus removed seeds, then the stored own rows. Feature gates are not applied, so a row of a feature that is off is
// listed too; nil when b has no services table. It errors on a stored answer that is no valid table.
func EffectiveServices(b model.Bundle, p profile.Profile) ([]Service, error) {
	c, ok := b.Services()
	if !ok {
		return nil, nil
	}
	var stored []model.ServiceRow
	if v, set := p.Answers[c.Answer]; set {
		var err error
		if stored, err = model.ParseServiceRows(v); err != nil {
			return nil, fmt.Errorf("render: %s%w", c.Answer, err)
		}
	}
	var out []Service
	for _, seed := range c.Seeds {
		i := slices.IndexFunc(stored, func(r model.ServiceRow) bool { return r.ID == seed.ID })
		switch {
		case i < 0:
			out = append(out, service(c, seed, ServiceSeeded))
		case !stored[i].Removed:
			out = append(out, service(c, stored[i], ServiceEdited))
		}
	}
	for _, r := range stored {
		if _, isSeed := c.Seed(r.ID); !isSeed {
			out = append(out, service(c, r, ServiceOwn))
		}
	}
	return out, nil
}

func service(c model.CompiledServices, r model.ServiceRow, kind string) Service {
	gates := slices.Concat(c.RouteOwners, c.RegistrationOwners, []string{r.Feature})
	slices.Sort(gates)
	return Service{Row: r, Kind: kind, Gates: slices.Compact(gates)}
}

// ServiceReferences lists the openid-connect routes among routes whose discovery URL is on verifierHost and names a
// service by its /services/<id>/ path; a route with another discovery host, or a client_id alone, is none.
func ServiceReferences(routes []any, verifierHost string) []ServiceReference {
	var out []ServiceReference
	for _, e := range routes {
		route, _ := e.(map[string]any)
		plugins, _ := route[routePlugins].(map[string]any)
		oidc, _ := plugins[openIDConnect].(map[string]any)
		d, _ := oidc[discoveryField].(string)
		u, err := url.Parse(d)
		if err != nil || d == "" || !strings.EqualFold(u.Host, verifierHost) {
			continue
		}
		m := discoveryPath.FindStringSubmatch(u.Path)
		if m == nil {
			continue
		}
		host, _ := route[routeHost].(string)
		uri, _ := route[routeURI].(string)
		out = append(out, ServiceReference{Host: host, URI: uri, Service: m[1]})
	}
	return out
}

// markServed sets Served on the incomplete seeds of results whose id the output registers and a route on the seed's
// resolved public host references; a reference from another host (a consent or TPP route) exposes another route.
func markServed(b model.Bundle, p profile.Profile, results []ServiceResult, v Values, answers map[string]any) error {
	c, ok := b.Services()
	if !ok || !slices.ContainsFunc(results, func(r ServiceResult) bool { return r.Status == ServiceIncomplete }) {
		return nil
	}
	services, err := EffectiveServices(b, p)
	if err != nil {
		return err
	}
	registered := RegisteredServices(b, v)
	routes, _ := v.Final(c.RoutesList).([]any)
	verifier, _ := answers[c.VerifierHost].(string)
	refs := ServiceReferences(routes, verifier)
	for i, res := range results {
		j := slices.IndexFunc(services, func(s Service) bool { return s.Row.ID == res.ID })
		if res.Status != ServiceIncomplete || j < 0 || !registered[res.ID] {
			continue
		}
		host, _ := answers[services[j].Row.PublicHost].(string)
		results[i].Served = host != "" && slices.ContainsFunc(refs, func(r ServiceReference) bool {
			return r.Service == res.ID && strings.EqualFold(r.Host, host)
		})
	}
	return nil
}

// RegisteredServices are the ids of the verifier service registrations in v: their keys in b's lists table.
func RegisteredServices(b model.Bundle, v Values) map[string]bool {
	c, ok := b.Services()
	if !ok {
		return nil
	}
	l, _ := b.List(c.RegistrationList)
	regs, _ := v.Final(c.RegistrationList).([]any)
	out := map[string]bool{}
	for _, e := range regs {
		if id, ok := l.KeyOf(e); ok {
			out[id] = true
		}
	}
	return out
}

// ElementHash is the SHA-256 of v's canonical JSON (sorted keys), hex: the evidence profile.Source.Written records.
func ElementHash(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		data = fmt.Appendf(nil, "%#v", v)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Written returns the table elements of loaded that p's source may list as tool-written after an attach (ADR 0046,
// Decision 3): every element whose hash p.Source.Written already holds at its key, and every element equal to the
// attach render, p's rows rendered over its answers with catalogue cat. Nil without a role, a table or loaded.
func Written(b model.Bundle, p profile.Profile, cat model.Bundle, loaded *load.Result) ([]profile.WrittenElement, error) {
	c, ok := b.Services()
	if !ok || loaded == nil || p.Role == "" || cat.Chart == "" {
		return nil, nil
	}
	r, err := resolveGated(b, p, cat)
	if err != nil {
		return nil, err
	}
	each, err := routeEach(b, c, r)
	if err != nil {
		return nil, err
	}
	rows, _, err := renderRows(b, c, p, r, cat, each)
	if err != nil {
		return nil, err
	}
	var out []profile.WrittenElement
	for _, tl := range tableLists(c) {
		l, _ := b.List(tl.path)
		attach := map[string]string{}
		for _, row := range rows {
			for _, e := range row.elements(tl.name) {
				k, _ := l.KeyOf(e)
				attach[k] = ElementHash(e)
			}
		}
		_, elems := loadedList(loaded, tl.path)
		for _, e := range elems {
			k, ok := l.KeyOf(e)
			if !ok || slices.ContainsFunc(out, func(w profile.WrittenElement) bool { return w.List == tl.name && w.Key == k }) {
				continue
			}
			h := ElementHash(e)
			if p.Source.Holds(tl.name, k, h) || attach[k] == h {
				out = append(out, profile.WrittenElement{List: tl.name, Key: k, SHA256: h})
			}
		}
	}
	return out, nil
}

// Held returns the entries of prior whose element loaded still holds at the same key and hash: the evidence that
// survives a re-read of the same file, or an attach whose render fails, without consulting any profile.
func Held(b model.Bundle, loaded *load.Result, prior []profile.WrittenElement) []profile.WrittenElement {
	c, ok := b.Services()
	if !ok || loaded == nil || len(prior) == 0 {
		return nil
	}
	src := profile.Source{Written: prior}
	var out []profile.WrittenElement
	for _, tl := range tableLists(c) {
		l, _ := b.List(tl.path)
		_, elems := loadedList(loaded, tl.path)
		for _, e := range elems {
			k, ok := l.KeyOf(e)
			if !ok {
				continue
			}
			w := profile.WrittenElement{List: tl.name, Key: k, SHA256: ElementHash(e)}
			if src.Holds(w.List, w.Key, w.SHA256) && !slices.Contains(out, w) {
				out = append(out, w)
			}
		}
	}
	return out
}

// tableList is one of the table's two lists with its name in profile.Source.Written.
type tableList struct {
	name string
	path roundtrip.Path
}

func tableLists(c model.CompiledServices) []tableList {
	return []tableList{{profile.WrittenRoutes, c.RoutesList}, {profile.WrittenServices, c.RegistrationList}}
}

// renderedRow is the elements one row renders, each targets applied to its routes.
type renderedRow struct {
	service      Service
	refs         []string
	routes       []map[string]any
	registration map[string]any
	// marks are the each leaves written into routes, by route index.
	marks map[int][]eachMark
}

// elements returns the row's elements of the named list.
func (r renderedRow) elements(list string) []map[string]any {
	if list == profile.WrittenRoutes {
		return r.routes
	}
	return []map[string]any{r.registration}
}

// renderRows renders every row of p's effective table whose gates are on over r, each targets applied, and reports
// every row's status before composition; nothing renders without a role or a catalogue (ADR 0046, Decision 4).
func renderRows(b model.Bundle, c model.CompiledServices, p profile.Profile, r resolution, cat model.Bundle, each []eachTarget) ([]renderedRow, []ServiceResult, error) {
	if p.Role == "" || cat.Chart == "" {
		return nil, nil, nil
	}
	services, err := EffectiveServices(b, p)
	if err != nil {
		return nil, nil, err
	}
	on := p.FeatureOn(cat, b)
	defined := map[string]bool{}
	for _, t := range dataspace.CredentialTypes(b, p) {
		defined[t.Type] = true
	}
	var rows []renderedRow
	var results []ServiceResult
	for _, s := range services {
		res := ServiceResult{ID: s.Row.ID, Kind: s.Kind, Status: ServiceRendered}
		for _, g := range s.Gates {
			if !on(g) {
				res.Off = append(res.Off, g)
			}
		}
		switch {
		case len(res.Off) > 0:
			res.Status = ServiceGatedOff
		case s.Kind == ServiceSeeded && !credentialsDefined(s.Row, defined):
			res.Status = ServiceIncomplete
		default:
			row, ok, err := renderRow(c, r, s, each)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				rows = append(rows, row)
			} else {
				res.Status = ServiceUnready
			}
		}
		results = append(results, res)
	}
	return rows, results, nil
}

// credentialsDefined reports whether the data space defines every credential type row requires; a seed falls back
// to no other type, since which credential protects a service is the user's choice.
func credentialsDefined(row model.ServiceRow, defined map[string]bool) bool {
	for _, s := range row.Scopes {
		for _, cr := range s.Credentials {
			if !defined[cr.Type] {
				return false
			}
		}
	}
	return true
}

// renderRow expands s's templates over r; false when an answer they read, or the row's public host, is unresolved.
func renderRow(c model.CompiledServices, r resolution, s Service, each []eachTarget) (renderedRow, bool, error) {
	row := s.Row
	host, ok := r.answers[row.PublicHost].(string)
	if !ok || !all(r.answers, c.Refs) {
		return renderedRow{}, false, nil
	}
	ns := maps.Clone(r.ns)
	scopeName := ""
	if len(row.Scopes) > 0 {
		scopeName = row.Scopes[0].Name
	}
	ns[model.RowRef] = map[string]any{
		"id": row.ID, "host": host, "path": row.Path, "pathPrefix": row.PathPrefix(), "defaultScope": scopeName,
		"address": map[string]any{"host": row.Address.Host, "port": row.Address.Port, "path": row.Address.Path},
	}
	exec := func(t *template.Template) (string, error) { return model.Execute(t, ns) }
	fail := func(what string, err error) (renderedRow, bool, error) {
		return renderedRow{}, false, fmt.Errorf("render: %s row %s: %s: %w", c.Answer, row.ID, what, err)
	}
	out := renderedRow{service: s, refs: rowRefs(c, row), marks: map[int][]eachMark{}}
	discovery, err := c.Discovery.Expand(exec)
	if err != nil {
		return fail("discovery route", err)
	}
	protected, err := c.Protected.Expand(exec)
	if err != nil {
		return fail("protected route", err)
	}
	if row.Address.Path != "" {
		rw, err := c.Rewrite.Expand(exec)
		if err != nil {
			return fail("rewrite", err)
		}
		mergeInto(protected, rw)
	}
	out.routes = []map[string]any{discovery, protected}
	for i, route := range out.routes {
		out.marks[i] = applyEach(route, each, false)
	}
	if out.registration, err = c.Registration.Expand(exec); err != nil {
		return fail("registration", err)
	}
	scopes := map[string]any{}
	for _, sc := range row.Scopes {
		ns[model.ScopeRef] = map[string]any{"name": sc.Name}
		scope, err := c.Scope.Expand(exec)
		if err != nil {
			return fail("scope "+sc.Name, err)
		}
		creds, queries := []any{}, []any{}
		for _, cr := range sc.Credentials {
			ns[model.CredentialRef] = map[string]any{"type": cr.Type, "format": cr.Format, "query": cr.Query}
			cred, err := c.Credential.Expand(exec)
			if err != nil {
				return fail("credential "+cr.Type, err)
			}
			issuers, err := c.Issuers[cr.Issuers].Expand(exec)
			if err != nil {
				return fail("issuers "+cr.Issuers, err)
			}
			mergeInto(cred, issuers)
			query, err := c.Query[cr.Format].Expand(exec)
			if err != nil {
				return fail("query "+cr.Query, err)
			}
			creds, queries = append(creds, cred), append(queries, query)
		}
		scope[model.CredentialsKey] = creds
		scope[model.DCQLKey] = map[string]any{model.CredentialsKey: queries}
		scopes[sc.Name] = scope
	}
	out.registration[model.OidcScopesKey] = scopes
	return out, true, nil
}

// rowRefs are the answers a row's elements derive from: the templates' refs and the row's public host, sorted.
func rowRefs(c model.CompiledServices, row model.ServiceRow) []string {
	refs := append(slices.Clone(c.Refs), row.PublicHost)
	slices.Sort(refs)
	return slices.Compact(refs)
}

// mergeInto merges src into dst, recursing into mappings both hold; the bundle check keeps their leaves apart.
func mergeInto(dst, src map[string]any) {
	for k, v := range src {
		dm, dok := dst[k].(map[string]any)
		sm, sok := v.(map[string]any)
		if dok && sok {
			mergeInto(dm, sm)
			continue
		}
		dst[k] = v
	}
}

// eachTarget is a ready each target into the routes list with its value.
type eachTarget struct {
	t     model.CompiledTarget
	value any
	prov  Provenance
}

// eachMark is an each leaf written into an element, relative to it.
type eachMark struct {
	path roundtrip.Path
	prov Provenance
	// loaded is the differing loaded value a pinned mark keeps; kept tells whether it is a scalar.
	loaded       any
	pinned, kept bool
}

// routeEach returns the ready each targets into c's routes list, as eachLeaves filters them.
func routeEach(b model.Bundle, c model.CompiledServices, r resolution) ([]eachTarget, error) {
	var out []eachTarget
	for _, f := range b.CompiledFoundations() {
		for i, t := range f.Targets {
			if t.Each == nil || !slices.Equal(t.Path, c.RoutesList) || r.dropped(f, t) || !all(r.answers, t.Refs) || !all(r.answers, t.Requires) {
				continue
			}
			v, err := evaluate(t, r.answers, r.ns, r.liveArg)
			if err != nil {
				return nil, fmt.Errorf("render: %s targets[%d]: %w", f.ID, i, err)
			}
			out = append(out, eachTarget{t: t, value: v, prov: Provenance{
				Foundation: f.ID, Answers: append([]string{}, t.Refs...), Fn: string(t.Fn), Target: i,
			}})
		}
	}
	return out, nil
}

// applyEach writes every each target into elem where it holds the target's Within mapping. On a loaded element a
// differing value or a non-mapping on the way stays as loaded and its mark is pinned, as eachLeaves does.
func applyEach(elem map[string]any, each []eachTarget, loaded bool) []eachMark {
	var marks []eachMark
	for _, et := range each {
		if _, ok := valueAt(elem, et.t.Within).(map[string]any); !ok {
			continue
		}
		mark := eachMark{path: et.t.Each, prov: et.prov}
		parent, blocked := elem, false
		for _, seg := range et.t.Each[:len(et.t.Each)-1] {
			k, _ := seg.Key()
			next, set := parent[k]
			if !set {
				next = map[string]any{}
				parent[k] = next
			}
			m, ok := next.(map[string]any)
			if !ok {
				blocked = true
				break
			}
			parent = m
		}
		last, _ := et.t.Each[len(et.t.Each)-1].Key()
		switch cur, set := parent[last]; {
		case blocked:
			mark.pinned = true
		case loaded && set && !reflect.DeepEqual(cur, et.value):
			_, isMap := cur.(map[string]any)
			_, isList := cur.([]any)
			mark.pinned, mark.kept, mark.loaded = true, !isMap && !isList, cur
		default:
			parent[last] = et.value
		}
		marks = append(marks, mark)
	}
	return marks
}

// valueAt returns the value at p below v; nil when p leaves the mappings and lists.
func valueAt(v any, p roundtrip.Path) any {
	for _, seg := range p {
		if i, isIndex := seg.Index(); isIndex {
			l, ok := v.([]any)
			if !ok || i >= len(l) {
				return nil
			}
			v = l[i]
			continue
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		k, _ := seg.Key()
		v = m[k]
	}
	return v
}

// Element states in a composed table list.
const (
	tableForeign = iota
	tableOwned
	// tablePinned: a loaded hand edit at a key the current render writes; the row is kept.
	tablePinned
	// tableKeptLoaded: a loaded element the table no longer writes, kept verbatim and reported as a pin.
	tableKeptLoaded
)

// tableLeaf is a table leaf's element as Diff sees it: a pinned or kept-loaded element is one change, whose
// rendered value is the whole element the row would write (none for a kept-loaded one); other leaves diff alone.
type tableLeaf struct {
	state      int
	foundation string
	rendered   any
}

// whole reports whether the leaf's element is diffed as one change.
func (t *tableLeaf) whole() bool { return t.state == tablePinned || t.state == tableKeptLoaded }

// tableEntry is one element of a composed table list.
type tableEntry struct {
	value  any
	state  int
	row    *renderedRow
	marks  []eachMark
	reason string
	// rendered is what the row would have written in place of a pinned element.
	rendered map[string]any
}

// servicesOutput is what the table adds to a render.
type servicesOutput struct {
	leaves []Leaf
	// switches are the scalar leaves outside the lists, which a hand edit pins as any foundation leaf.
	switches []Leaf
	retired  []Retired
	results  []ServiceResult
	// lists are the table lists this render composes and writes whole; eachLeaves leaves them alone.
	lists map[string]bool
}

// renderServices renders p's effective table into both lists and decides, per loaded element, adoption, pinning,
// retirement or keeping (ADR 0046, Decision 3). Nothing is written without a role, a catalogue or a table.
func renderServices(b model.Bundle, p profile.Profile, r resolution, opts Options) (servicesOutput, error) {
	out := servicesOutput{lists: map[string]bool{}}
	c, ok := b.Services()
	if !ok {
		return out, nil
	}
	if p.Role == "" || opts.Catalogue.Chart == "" {
		return out, nil
	}
	each, err := routeEach(b, c, r)
	if err != nil {
		return out, err
	}
	rows, results, err := renderRows(b, c, p, r, opts.Catalogue, each)
	if err != nil {
		return out, err
	}
	out.results = results
	seeds, err := seedHashes(b, c, r, each)
	if err != nil {
		return out, err
	}
	o := opts.Overrides
	kept := map[string]bool{}
	var routes []tableEntry
	for _, tl := range tableLists(c) {
		l, _ := b.List(tl.path)
		state, loaded := listAbsent, []any(nil)
		if o != nil {
			state, loaded = loadedList(o, tl.path)
		}
		if state == listEdited {
			// A hand-written non-list: the table writes nothing there, and every row with elements there is kept.
			for _, row := range rows {
				kept[row.service.Row.ID] = true
			}
			continue
		}
		entries, retire := composeTable(l, tl.name, loaded, rows, seeds[tl.name], p.Source)
		if tl.name == profile.WrittenServices {
			entries, retire = keepReferenced(l, entries, retire, routes, r.answers[c.VerifierHost])
		} else {
			routes = entries
		}
		for _, e := range retire {
			k, _ := l.KeyOf(e)
			out.retired = append(out.retired, Retired{Service: serviceOf(tl.name, k, e), List: tl.path.String(), Key: k})
		}
		changes := len(retire) > 0 || slices.ContainsFunc(entries, func(e tableEntry) bool { return e.state != tableForeign })
		if !changes {
			continue
		}
		out.lists[tl.path.String()] = true
		if len(entries) == 0 {
			out.leaves = append(out.leaves, Leaf{Path: slices.Clone(tl.path), Value: []any{}, Provenance: Provenance{Foundation: c.Answer, Answers: []string{}, Fn: FnServices}})
		}
		registered := false
		for i, e := range entries {
			if e.state == tablePinned {
				kept[e.row.service.Row.ID] = true
			}
			registered = registered || tl.name == profile.WrittenServices && e.state == tableOwned
			out.leaves = append(out.leaves, serviceLeaves(c, l, tl.name, i, e, each)...)
		}
		if registered {
			out.switches = append(out.switches, Leaf{Path: slices.Clone(c.RegistrationSwitch), Value: true, Provenance: Provenance{
				Foundation: c.Answer, Answers: []string{}, Fn: string(model.FnConst),
			}})
		}
	}
	for i := range out.results {
		if kept[out.results[i].ID] && out.results[i].Status == ServiceRendered {
			out.results[i].Status = ServiceKept
		}
	}
	return out, nil
}

// seedHashes hashes every seed's elements rendered over r with each targets applied, by list name and key; a seed
// whose answers are unresolved has none.
func seedHashes(b model.Bundle, c model.CompiledServices, r resolution, each []eachTarget) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	for _, tl := range tableLists(c) {
		out[tl.name] = map[string]string{}
	}
	for _, seed := range c.Seeds {
		row, ok, err := renderRow(c, r, service(c, seed, ServiceSeeded), each)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for _, tl := range tableLists(c) {
			l, _ := b.List(tl.path)
			for _, e := range row.elements(tl.name) {
				k, _ := l.KeyOf(e)
				out[tl.name][k] = ElementHash(e)
			}
		}
	}
	return out, nil
}

// composeTable composes one table list: loaded elements in file order, an owned key adopted when the loaded element
// is tool-written, equal to the seed render or to the row's own render, else pinned; a tool-written element at a key
// the render lacks is returned for retirement, one at a key src lists with another hash is kept as loaded. The rows'
// other elements follow in row order.
func composeTable(l model.CompiledList, list string, loaded []any, rows []renderedRow, seeds map[string]string, src *profile.Source) ([]tableEntry, []any) {
	type owned struct {
		value map[string]any
		row   *renderedRow
		marks []eachMark
	}
	var keys []string
	byKey := map[string]owned{}
	for i := range rows {
		row := &rows[i]
		for j, e := range row.elements(list) {
			k, _ := l.KeyOf(e)
			if _, dup := byKey[k]; dup {
				continue
			}
			keys = append(keys, k)
			o := owned{value: e, row: row}
			if list == profile.WrittenRoutes {
				o.marks = row.marks[j]
			}
			byKey[k] = o
		}
	}
	var entries []tableEntry
	var retire []any
	placed := map[string]bool{}
	for _, e := range loaded {
		k, ok := l.KeyOf(e)
		if !ok {
			entries = append(entries, tableEntry{value: e})
			continue
		}
		h := ElementHash(e)
		o, isOwned := byKey[k]
		switch {
		case isOwned && placed[k] && src.Holds(list, k, h):
			// A second tool-written element of an owned key: the owned one is already in place, so this one goes.
			retire = append(retire, e)
		case isOwned && placed[k]:
			entries = append(entries, tableEntry{value: e, state: tableKeptLoaded, reason: ReasonDuplicate})
		case isOwned:
			placed[k] = true
			if h == ElementHash(o.value) || src.Holds(list, k, h) || seeds[k] == h {
				entries = append(entries, tableEntry{value: o.value, state: tableOwned, row: o.row, marks: o.marks})
			} else {
				entries = append(entries, tableEntry{value: e, state: tablePinned, row: o.row, rendered: o.value})
			}
		case src.Holds(list, k, h):
			retire = append(retire, e)
		case src.HoldsKey(list, k):
			entries = append(entries, tableEntry{value: e, state: tableKeptLoaded, reason: ReasonHandEdited})
		default:
			entries = append(entries, tableEntry{value: e})
		}
	}
	for _, k := range keys {
		if !placed[k] {
			o := byKey[k]
			entries = append(entries, tableEntry{value: o.value, state: tableOwned, row: o.row, marks: o.marks})
		}
	}
	return entries, retire
}

// keepReferenced keeps every registration of retire that a route of routes references which the current render does
// not produce (ServiceReferences): it stays as loaded, as a pin naming the route, and is not retired.
// verifierHost is the value of the bundle's verifierHost answer.
func keepReferenced(l model.CompiledList, entries []tableEntry, retire []any, routes []tableEntry, verifierHost any) ([]tableEntry, []any) {
	verifier, _ := verifierHost.(string)
	var foreign []any
	for _, e := range routes {
		if e.state != tableOwned {
			foreign = append(foreign, e.value)
		}
	}
	refs := ServiceReferences(foreign, verifier)
	var still []any
	for _, e := range retire {
		k, _ := l.KeyOf(e)
		i := slices.IndexFunc(refs, func(r ServiceReference) bool { return r.Service == k })
		if i < 0 {
			still = append(still, e)
			continue
		}
		entries = append(entries, tableEntry{value: e, state: tableKeptLoaded, reason: ReasonReferenced + refs[i].Host + " " + refs[i].URI})
	}
	return entries, still
}

// serviceOf names the verifier service a table element belongs to: a registration's id, or the service a route's
// discovery URL or rewritten discovery path names; empty when it names none.
func serviceOf(list, key string, e any) string {
	if list == profile.WrittenServices {
		return key
	}
	route, _ := e.(map[string]any)
	plugins, _ := route[routePlugins].(map[string]any)
	oidc, _ := plugins[openIDConnect].(map[string]any)
	path, _ := oidc[discoveryField].(string)
	if u, err := url.Parse(path); err == nil && path != "" {
		path = u.Path
	} else {
		rw, _ := plugins[proxyRewrite].(map[string]any)
		path, _ = rw[rewriteURI].(string)
	}
	if m := discoveryPath.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return ""
}

// serviceLeaves flattens the i-th element of a table list. A row's element names the table's answer and the row; its
// each leaves keep their target's provenance, and a loaded route gets them as eachLeaves would write them. A pinned
// element keeps the loaded value with the rendered one beside.
func serviceLeaves(c model.CompiledServices, l model.CompiledList, list string, i int, e tableEntry, each []eachTarget) []Leaf {
	key, _ := l.KeyOf(e.value)
	at := append(slices.Clone(l.Path), roundtrip.Index(i))
	prov := Provenance{Foundation: c.Answer, Answers: []string{}, Fn: FnServices, Element: key}
	marks := e.marks
	if m, ok := e.value.(map[string]any); ok && e.state != tableOwned && list == profile.WrittenRoutes {
		cp := deepCopy(m).(map[string]any)
		marks = applyEach(cp, each, true)
		e.value = cp
	}
	switch e.state {
	case tableForeign:
		prov.Origin = OriginLoaded
	case tableOwned, tablePinned:
		prov.Answers, prov.Row = slices.Clone(e.row.refs), e.row.service.Row.ID
		if e.state == tablePinned {
			prov.Pinned, prov.Kept = true, true
		}
	case tableKeptLoaded:
		prov.Pinned, prov.Kept, prov.Reason = true, true, e.reason
	}
	tl := &tableLeaf{state: e.state, foundation: c.Answer, rendered: e.rendered}
	byPath := map[string]eachMark{}
	for _, m := range marks {
		byPath[slices.Concat(at, m.path).String()] = m
	}
	var leaves []Leaf
	flattenElement(at, e.value, func(p roundtrip.Path, v any) {
		pv := prov
		if e.state == tablePinned {
			pv.Rendered = valueAt(e.rendered, p[len(at):])
		}
		if m, ok := byPath[p.String()]; ok {
			pv = m.prov
			pv.Element, pv.Row = prov.Element, prov.Row
			delete(byPath, p.String())
			if m.pinned {
				pv.Pinned, pv.Kept, pv.Rendered = true, m.kept, v
				v = m.loaded
			}
		}
		pv.table = tl
		leaves = append(leaves, Leaf{Path: p, Value: v, Provenance: pv})
	})
	return leaves
}

func deepCopy(v any) any {
	switch v := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(v))
		for k, c := range v {
			m[k] = deepCopy(c)
		}
		return m
	case []any:
		s := make([]any, len(v))
		for i, c := range v {
			s[i] = deepCopy(c)
		}
		return s
	}
	return v
}
