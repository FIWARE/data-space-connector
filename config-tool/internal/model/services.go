package model

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"text/template/parse"
	"unicode"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Row fields of the protected-services table (ADR 0046), as stored in the answer.
const (
	ServiceFieldID         = "id"
	ServiceFieldFeature    = "feature"
	ServiceFieldAddress    = "address"
	ServiceFieldPath       = "path"
	ServiceFieldPublicHost = "publicHost"
	ServiceFieldScopes     = "scopes"
	ServiceFieldRemoved    = "removed"
	AddressFieldHost       = "host"
	AddressFieldPort       = "port"
	AddressFieldPath       = "path"
	ScopeFieldName         = "name"
	ScopeFieldCredentials  = "credentials"
	CredentialFieldType    = "type"
	CredentialFieldFormat  = "format"
	CredentialFieldQuery   = "query"
	CredentialFieldIssuers = "issuers"
)

// Credential formats a row may require; each picks its own query template.
const (
	FormatJWTVC = "jwt_vc_json"
	FormatSDJWT = "dc+sd-jwt"
)

// Issuer choices of a credential: the in-cluster trusted-issuers list, or any issuer.
const (
	IssuersLocal = "local"
	IssuersAny   = "any"
)

const (
	// DefaultServicePath is a row's public path when it sets none: everything on its host.
	DefaultServicePath = "/*"
	// servicePathWildcard ends every public path; the path prefix is the path without it.
	servicePathWildcard = "/*"
	// queryIDSuffix ends a derived dcql query id, such as user-query for UserCredential.
	queryIDSuffix = "-query"
	// credentialSuffix is dropped from a credential type before it becomes a query id.
	credentialSuffix = "Credential"
	// queryIDSep separates the words of a derived query id.
	queryIDSep = '-'
	// maxServiceID bounds a service id, which is a DNS label in the verifier's service URL.
	maxServiceID = 63
	// minPort is the lowest address port; maxPort bounds it from above.
	minPort = 1
	// ingressHostField is the field of an ingress host element that holds the host name.
	ingressHostField = "host"
	// trimSlashFunc is the template function that drops trailing slashes, for a TIR URL in a list of URLs.
	trimSlashFunc = "trimSlash"
)

// Template namespaces that hold the row being rendered and its current scope and credential; no answer may use them.
const (
	RowRef        = "row"
	ScopeRef      = "scope"
	CredentialRef = "credential"
)

// The APISIX route fields that name a route's verifier service: its openid-connect plugin's discovery URL.
const (
	RoutePlugins        = "plugins"
	OpenIDConnectPlugin = "openid-connect"
	DiscoveryField      = "discovery"
	// discoveryScheme starts every discovery URL; the verifier serves it over TLS.
	discoveryScheme = "https://"
	// ProxyRewritePlugin maps the discovery route onto the verifier's discovery path; RewriteURIField holds it.
	ProxyRewritePlugin = "proxy-rewrite"
	RewriteURIField    = "uri"
)

// The verifier's discovery path of a service, DiscoveryPathPrefix + id + DiscoveryPathSuffix. The bundle's
// discovery templates must spell it so, since render.ServiceReferences parses a route's service out of it.
const (
	DiscoveryPathPrefix = "/services/"
	DiscoveryPathSuffix = "/.well-known/openid-configuration"
	// discoveryIDRef is the row field the path carries as the service id.
	discoveryIDRef = "row.id"
)

// Composition keys Go fills in: the registration's scopes, a scope's credentials and its dcql queries.
const (
	OidcScopesKey  = "oidcScopes"
	CredentialsKey = "credentials"
	DCQLKey        = "dcql"
)

var (
	serviceFormats = []string{FormatJWTVC, FormatSDJWT}
	serviceIssuers = []string{IssuersLocal, IssuersAny}
	serviceRefs    = []string{RowRef, ScopeRef, CredentialRef}
	// rowFields are the row refs a template may read; host is the public host's value, pathPrefix the path
	// without its trailing /*, and defaultScope the first scope's name.
	rowFields = []string{
		"row.id", "row.host", "row.path", "row.pathPrefix", "row.defaultScope",
		"row.address.host", "row.address.port", "row.address.path",
	}
	scopeFields      = []string{"scope.name"}
	credentialFields = []string{"credential.type", "credential.format", "credential.query"}
	// rewriteFields are the only refs the rewrite template may read.
	rewriteFields = []string{"row.pathPrefix", "row.address.path"}

	serviceID = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	// addressPath is an in-cluster path prefix and publicPath a public path; both are regex-safe without escaping.
	addressPath = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)+$`)
	publicPath  = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)*/\*$`)
	scopeName   = regexp.MustCompile(`^[A-Za-z0-9._~-]+( [A-Za-z0-9._~-]+)*$`)
	queryID     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// ProtectedServices is the bundle's protectedServices section (ADR 0046): what one row of the services table
// renders, the public hosts rows may use and the rows each feature seeds.
type ProtectedServices struct {
	// Answer is the serviceTable question whose rows render.
	Answer string `yaml:"answer"`
	// OwnFeature gates every row that is no seed's.
	OwnFeature string `yaml:"ownFeature"`
	// HostList is the APISIX ingress host list each Hosts entry writes one host of.
	HostList string `yaml:"hostList"`
	// Hosts are the host foundations a row may take as its publicHost.
	Hosts []string `yaml:"hosts"`
	// VerifierHost is the answer whose value is the host of the protected route's discovery URL.
	VerifierHost string              `yaml:"verifierHost"`
	Routes       ServiceRoutes       `yaml:"routes"`
	Registration ServiceRegistration `yaml:"registration"`
	// Scope, Credential and Query compose into a registration's oidcScopes.<name>, .credentials[] and
	// .dcql.credentials[]; Issuers merges into a credential by its issuers and Query is picked by its format.
	Scope      map[string]any            `yaml:"scope"`
	Credential map[string]any            `yaml:"credential"`
	Issuers    map[string]map[string]any `yaml:"issuers"`
	Query      map[string]map[string]any `yaml:"query"`
	// Rewrite merges into the protected route of a row whose address has a path.
	Rewrite map[string]any `yaml:"rewrite"`
	// Seeds are rows with a feature field: each renders while its feature is on and no stored row replaces it.
	Seeds []map[string]any `yaml:"seeds"`
}

// ServiceRoutes are a row's two APISIX routes: the verifier's discovery document and the protected service.
type ServiceRoutes struct {
	List      string         `yaml:"list"`
	Discovery map[string]any `yaml:"discovery"`
	Protected map[string]any `yaml:"protected"`
}

// ServiceRegistration is a row's verifier service element.
type ServiceRegistration struct {
	List    string         `yaml:"list"`
	Element map[string]any `yaml:"element"`
	// Enabled is the chart switch that runs the verifier's registration Job: without it the list registers nothing.
	Enabled string `yaml:"enabled"`
}

// CompiledServices is a validated ProtectedServices.
type CompiledServices struct {
	Answer, OwnFeature string
	Hosts              []string
	// VerifierHost is the answer that holds the host of every discovery URL; a route references a service through it.
	VerifierHost     string
	RoutesList       roundtrip.Path
	RegistrationList roundtrip.Path
	// RegistrationSwitch is written true whenever a registration element renders; nothing else writes it.
	RegistrationSwitch roundtrip.Path
	Discovery          ServiceTemplate
	Protected          ServiceTemplate
	Registration       ServiceTemplate
	Scope              ServiceTemplate
	Credential         ServiceTemplate
	Rewrite            ServiceTemplate
	// Issuers and Query are keyed by issuers choice and credential format.
	Issuers map[string]ServiceTemplate
	Query   map[string]ServiceTemplate
	Seeds   []ServiceRow
	// RouteOwners and RegistrationOwners are the features whose keys hold the lists; a row's own feature gates only
	// its rows, so it is none.
	RouteOwners, RegistrationOwners []string
	// switchOwners hold RegistrationSwitch; checkRegistrationSwitch wants them to be RegistrationOwners.
	switchOwners []string
	// Refs are the answer ids the templates read, sorted.
	Refs     []string
	hostList roundtrip.Path
}

// ServiceTemplate is a compiled element template: literal scalars, collections and templates, map keys included.
type ServiceTemplate struct {
	value tplMap
}

// tplMap is a mapping whose keys may be templates; entries keep the source's sorted order.
type tplMap []tplEntry

type tplEntry struct {
	key    string
	keyTpl *template.Template
	value  any
}

// Expand executes every template of t with exec; a fresh value per call. Two keys rendering alike are an error.
func (t ServiceTemplate) Expand(exec func(*template.Template) (string, error)) (map[string]any, error) {
	v, err := expandService(t.value, exec)
	if err != nil {
		return nil, err
	}
	return v.(map[string]any), nil
}

func expandService(v any, exec func(*template.Template) (string, error)) (any, error) {
	switch v := v.(type) {
	case *template.Template:
		return exec(v)
	case tplMap:
		m := make(map[string]any, len(v))
		for _, e := range v {
			k := e.key
			if e.keyTpl != nil {
				var err error
				if k, err = exec(e.keyTpl); err != nil {
					return nil, err
				}
			}
			if _, dup := m[k]; dup {
				return nil, fmt.Errorf("key %q renders twice", k)
			}
			x, err := expandService(e.value, exec)
			if err != nil {
				return nil, err
			}
			m[k] = x
		}
		return m, nil
	case []any:
		s := make([]any, len(v))
		for i, c := range v {
			x, err := expandService(c, exec)
			if err != nil {
				return nil, err
			}
			s[i] = x
		}
		return s, nil
	}
	return v, nil
}

// ServiceRow is one row of the services table with its defaults applied.
type ServiceRow struct {
	ID      string
	Feature string
	Address ServiceAddress
	// Path is the public path, DefaultServicePath when the row sets none.
	Path       string
	PublicHost string
	Scopes     []ServiceScope
	// Removed marks a deleted seed; such a row holds only its id.
	Removed bool
}

// ServiceAddress is a row's in-cluster address; Path is an optional prefix the public path is rewritten onto.
type ServiceAddress struct {
	Host string
	Port int
	Path string
}

// ServiceScope is one OIDC scope of a row; the first is its default scope.
type ServiceScope struct {
	Name        string
	Credentials []ServiceCredential
}

// ServiceCredential is a credential a scope requires, with its format, dcql query id and issuers defaulted.
type ServiceCredential struct {
	Type, Format, Query, Issuers string
}

// PathPrefix is the row's public path without its trailing /*; empty for /*.
func (r ServiceRow) PathPrefix() string {
	return strings.TrimSuffix(r.Path, servicePathWildcard)
}

// DefaultQueryID derives a dcql query id from a credential type: kebab-cased, without Credential, plus -query.
func DefaultQueryID(credentialType string) string {
	base := strings.TrimSuffix(credentialType, credentialSuffix)
	if base == "" {
		base = credentialType
	}
	var b strings.Builder
	prev := rune(0)
	for _, c := range base {
		switch {
		case c == '.' || c == '_':
			c = queryIDSep
		case unicode.IsUpper(c) && (unicode.IsLower(prev) || unicode.IsDigit(prev)):
			b.WriteRune(queryIDSep)
		}
		b.WriteRune(unicode.ToLower(c))
		prev = c
	}
	return b.String() + queryIDSuffix
}

// TrimSlash drops the trailing slashes of s.
func TrimSlash(s string) string {
	return strings.TrimRight(s, "/")
}

// Services returns the compiled protectedServices section; false when the bundle has none.
func (b Bundle) Services() (CompiledServices, bool) {
	if b.services == nil {
		return CompiledServices{}, false
	}
	return *b.services, true
}

// Seed returns the seed row of id; false when id is no seed's.
func (s CompiledServices) Seed(id string) (ServiceRow, bool) {
	i := slices.IndexFunc(s.Seeds, func(r ServiceRow) bool { return r.ID == id })
	if i < 0 {
		return ServiceRow{}, false
	}
	return s.Seeds[i], true
}

// ParseServiceRows parses a stored services answer (a list of row mappings) and checks each row's shape; the table
// checks against the bundle are CompiledServices.CheckTable's. Errors name rows by index, never by value.
func ParseServiceRows(v any) ([]ServiceRow, error) {
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("must be a list of services")
	}
	rows := make([]ServiceRow, len(list))
	for i, e := range list {
		r, err := parseServiceRow(e, false)
		if err != nil {
			return nil, fmt.Errorf("[%d]%w", i, err)
		}
		rows[i] = r
	}
	return rows, nil
}

// CheckTable returns why v is not a valid services answer of s: besides the row shape, ids are unique, a removed row
// names a seed, an edited seed keeps its feature, an own row takes OwnFeature, and the rows in effect (stored rows
// over every seed, toggled-off ones included) take distinct publicHosts from Hosts.
func (s CompiledServices) CheckTable(v any) error {
	if err := checkServiceTable(v); err != nil {
		return err
	}
	rows, _ := ParseServiceRows(v)
	for i, r := range rows {
		seed, isSeed := s.Seed(r.ID)
		switch {
		case r.Removed && !isSeed:
			return fmt.Errorf("[%d] is removed, but only a seeded service can be", i)
		case r.Removed:
		case isSeed && r.Feature != seed.Feature:
			return fmt.Errorf("[%d].%s must be %s, the feature of the seeded service %s", i, ServiceFieldFeature, seed.Feature, seed.ID)
		case !isSeed && r.Feature != s.OwnFeature:
			return fmt.Errorf("[%d].%s must be %s for an own service", i, ServiceFieldFeature, s.OwnFeature)
		}
	}
	return s.checkHosts(rows)
}

// checkHosts requires each row in effect to take a distinct publicHost from Hosts; a seed keeps its host while it is
// not removed.
func (s CompiledServices) checkHosts(stored []ServiceRow) error {
	type effective struct {
		row  ServiceRow
		name string
	}
	var rows []effective
	for _, seed := range s.Seeds {
		i := slices.IndexFunc(stored, func(r ServiceRow) bool { return r.ID == seed.ID })
		switch {
		case i < 0:
			rows = append(rows, effective{seed, "seeded service " + seed.ID})
		case !stored[i].Removed:
			rows = append(rows, effective{stored[i], fmt.Sprintf("[%d]", i)})
		}
	}
	for i, r := range stored {
		if _, isSeed := s.Seed(r.ID); !isSeed {
			rows = append(rows, effective{r, fmt.Sprintf("[%d]", i)})
		}
	}
	taken := map[string]string{}
	for _, e := range rows {
		h := e.row.PublicHost
		if !slices.Contains(s.Hosts, h) {
			return fmt.Errorf("%s: %s must be one of %s", e.name, ServiceFieldPublicHost, strings.Join(s.Hosts, ", "))
		}
		if o, ok := taken[h]; ok {
			return fmt.Errorf("%s: %s %s is already taken by %s", e.name, ServiceFieldPublicHost, h, o)
		}
		taken[h] = e.name
	}
	return nil
}

// parseServiceRow parses one row; a seed carries its feature as data, a stored row as an answer field alike.
func parseServiceRow(v any, seed bool) (ServiceRow, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return ServiceRow{}, fmt.Errorf(" must be a mapping")
	}
	var r ServiceRow
	id, ok := m[ServiceFieldID].(string)
	if !ok || len(id) > maxServiceID || !serviceID.MatchString(id) {
		return ServiceRow{}, fmt.Errorf(".%s must be lowercase letters, digits and '-', at most %d characters", ServiceFieldID, maxServiceID)
	}
	r.ID = id
	if rm, set := m[ServiceFieldRemoved]; set {
		if b, ok := rm.(bool); !ok || !b || seed {
			return ServiceRow{}, fmt.Errorf(".%s may only be true, on a stored row", ServiceFieldRemoved)
		}
		if len(m) != 2 {
			return ServiceRow{}, fmt.Errorf(" is removed, so it holds only %s and %s", ServiceFieldID, ServiceFieldRemoved)
		}
		r.Removed = true
		return r, nil
	}
	allowed := []string{ServiceFieldID, ServiceFieldFeature, ServiceFieldAddress, ServiceFieldPath, ServiceFieldPublicHost, ServiceFieldScopes}
	if err := onlyKeys(m, allowed); err != nil {
		return ServiceRow{}, err
	}
	if r.Feature, ok = m[ServiceFieldFeature].(string); !ok || r.Feature == "" {
		return ServiceRow{}, fmt.Errorf(".%s must be a feature id", ServiceFieldFeature)
	}
	if r.PublicHost, ok = m[ServiceFieldPublicHost].(string); !ok || r.PublicHost == "" {
		return ServiceRow{}, fmt.Errorf(".%s must be a host id", ServiceFieldPublicHost)
	}
	r.Path = DefaultServicePath
	if p, set := m[ServiceFieldPath]; set {
		s, ok := p.(string)
		if !ok || !publicPath.MatchString(s) {
			return ServiceRow{}, fmt.Errorf(".%s must be /* or /<segments>/*, of letters, digits, '.', '_', '~' and '-'", ServiceFieldPath)
		}
		r.Path = s
	}
	var err error
	if r.Address, err = parseAddress(m[ServiceFieldAddress]); err != nil {
		return ServiceRow{}, fmt.Errorf(".%s%w", ServiceFieldAddress, err)
	}
	scopes, ok := m[ServiceFieldScopes].([]any)
	if !ok || len(scopes) == 0 {
		return ServiceRow{}, fmt.Errorf(".%s must be a non-empty list", ServiceFieldScopes)
	}
	for i, e := range scopes {
		sc, err := parseScope(e)
		if err != nil {
			return ServiceRow{}, fmt.Errorf(".%s[%d]%w", ServiceFieldScopes, i, err)
		}
		if slices.ContainsFunc(r.Scopes, func(o ServiceScope) bool { return o.Name == sc.Name }) {
			return ServiceRow{}, fmt.Errorf(".%s[%d].%s repeats an earlier scope", ServiceFieldScopes, i, ScopeFieldName)
		}
		r.Scopes = append(r.Scopes, sc)
	}
	return r, nil
}

func parseAddress(v any) (ServiceAddress, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return ServiceAddress{}, fmt.Errorf(" must be a mapping with %s, %s and an optional %s", AddressFieldHost, AddressFieldPort, AddressFieldPath)
	}
	if err := onlyKeys(m, []string{AddressFieldHost, AddressFieldPort, AddressFieldPath}); err != nil {
		return ServiceAddress{}, err
	}
	var a ServiceAddress
	h, ok := m[AddressFieldHost].(string)
	if !ok || len(h) > maxHostnameLength || !hostname.MatchString(h) {
		return ServiceAddress{}, fmt.Errorf(".%s must be a service host such as svc or svc.namespace: lowercase letters, digits, '-' and '.'", AddressFieldHost)
	}
	a.Host = h
	n, ok := numberValue(m[AddressFieldPort])
	if !ok || n != float64(int(n)) || n < minPort || n > maxPort {
		return ServiceAddress{}, fmt.Errorf(".%s must be an integer from %d to %d", AddressFieldPort, minPort, maxPort)
	}
	a.Port = int(n)
	if p, set := m[AddressFieldPath]; set {
		s, ok := p.(string)
		if !ok || (s != "" && !addressPath.MatchString(s)) {
			return ServiceAddress{}, fmt.Errorf(".%s must be empty or /<segments> without a trailing '/', of letters, digits, '.', '_', '~' and '-'", AddressFieldPath)
		}
		a.Path = s
	}
	return a, nil
}

func parseScope(v any) (ServiceScope, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return ServiceScope{}, fmt.Errorf(" must be a mapping with %s and %s", ScopeFieldName, ScopeFieldCredentials)
	}
	if err := onlyKeys(m, []string{ScopeFieldName, ScopeFieldCredentials}); err != nil {
		return ServiceScope{}, err
	}
	var s ServiceScope
	if s.Name, ok = m[ScopeFieldName].(string); !ok || !scopeName.MatchString(s.Name) {
		return ServiceScope{}, fmt.Errorf(".%s must be words of letters, digits, '.', '_', '~' and '-', separated by single spaces", ScopeFieldName)
	}
	creds, ok := m[ScopeFieldCredentials].([]any)
	if !ok || len(creds) == 0 {
		return ServiceScope{}, fmt.Errorf(".%s must be a non-empty list", ScopeFieldCredentials)
	}
	for i, e := range creds {
		c, err := parseCredential(e)
		if err != nil {
			return ServiceScope{}, fmt.Errorf(".%s[%d]%w", ScopeFieldCredentials, i, err)
		}
		switch {
		case slices.ContainsFunc(s.Credentials, func(o ServiceCredential) bool { return o.Type == c.Type }):
			return ServiceScope{}, fmt.Errorf(".%s[%d].%s repeats an earlier type", ScopeFieldCredentials, i, CredentialFieldType)
		case slices.ContainsFunc(s.Credentials, func(o ServiceCredential) bool { return o.Query == c.Query }):
			return ServiceScope{}, fmt.Errorf(".%s[%d].%s repeats an earlier query id", ScopeFieldCredentials, i, CredentialFieldQuery)
		}
		s.Credentials = append(s.Credentials, c)
	}
	return s, nil
}

func parseCredential(v any) (ServiceCredential, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return ServiceCredential{}, fmt.Errorf(" must be a mapping with %s", CredentialFieldType)
	}
	if err := onlyKeys(m, []string{CredentialFieldType, CredentialFieldFormat, CredentialFieldQuery, CredentialFieldIssuers}); err != nil {
		return ServiceCredential{}, err
	}
	c := ServiceCredential{Format: FormatJWTVC, Issuers: IssuersLocal}
	if c.Type, ok = m[CredentialFieldType].(string); !ok || !credentialType.MatchString(c.Type) {
		return ServiceCredential{}, fmt.Errorf(".%s must start with a letter, followed by letters, digits, '.', '_' and '-'", CredentialFieldType)
	}
	c.Query = DefaultQueryID(c.Type)
	for _, f := range []struct {
		field   string
		dst     *string
		allowed []string
		pattern *regexp.Regexp
	}{
		{CredentialFieldFormat, &c.Format, serviceFormats, nil},
		{CredentialFieldIssuers, &c.Issuers, serviceIssuers, nil},
		{CredentialFieldQuery, &c.Query, nil, queryID},
	} {
		v, set := m[f.field]
		if !set {
			continue
		}
		s, ok := v.(string)
		switch {
		case !ok:
			return ServiceCredential{}, fmt.Errorf(".%s must be a string", f.field)
		case f.pattern != nil && !f.pattern.MatchString(s):
			return ServiceCredential{}, fmt.Errorf(".%s must be letters, digits, '_' and '-'", f.field)
		case f.allowed != nil && !slices.Contains(f.allowed, s):
			return ServiceCredential{}, fmt.Errorf(".%s must be one of %s", f.field, strings.Join(f.allowed, ", "))
		}
		*f.dst = s
	}
	return c, nil
}

// onlyKeys refuses a key of m outside allowed.
func onlyKeys(m map[string]any, allowed []string) error {
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf(" has a key other than %s", strings.Join(allowed, ", "))
		}
	}
	return nil
}

// compileServices compiles b's protectedServices against its catalogue and lists table, marking the two lists as
// the table's; checkServices finishes it once the foundations are compiled.
func compileServices(b *Bundle) error {
	ps := b.ProtectedServices
	if ps == nil {
		return nil
	}
	c, err := compileProtectedServices(*ps, b)
	if err != nil {
		return fmt.Errorf("protectedServices: %w", err)
	}
	b.services = &c
	return nil
}

func compileProtectedServices(ps ProtectedServices, b *Bundle) (CompiledServices, error) {
	c := CompiledServices{Answer: ps.Answer, OwnFeature: ps.OwnFeature, Hosts: ps.Hosts, VerifierHost: ps.VerifierHost}
	if ps.Answer == "" {
		return c, fmt.Errorf("answer is missing")
	}
	if err := checkFeatureID(b.Features, b.Chart, ps.OwnFeature); err != nil {
		return c, fmt.Errorf("ownFeature: %w", err)
	}
	var err error
	if c.hostList, err = roundtrip.ParsePath(ps.HostList); err != nil {
		return c, fmt.Errorf("hostList: %w", err)
	}
	if len(ps.Hosts) == 0 {
		return c, fmt.Errorf("hosts is missing")
	}
	for i, h := range ps.Hosts {
		if j := slices.Index(ps.Hosts, h); j < i {
			return c, fmt.Errorf("hosts[%d]: %s is already listed", i, h)
		}
	}
	if c.RoutesList, err = tableList(b, "routes.list", ps.Routes.List); err != nil {
		return c, err
	}
	if c.RegistrationList, err = tableList(b, "registration.list", ps.Registration.List); err != nil {
		return c, err
	}
	if slices.Equal(c.RoutesList, c.RegistrationList) {
		return c, fmt.Errorf("registration.list is routes.list")
	}
	if ps.Registration.Enabled == "" {
		return c, fmt.Errorf("registration.enabled is missing")
	}
	if c.RegistrationSwitch, err = roundtrip.ParsePath(ps.Registration.Enabled); err != nil {
		return c, fmt.Errorf("registration.enabled: %w", err)
	}
	for _, l := range []roundtrip.Path{c.RoutesList, c.RegistrationList} {
		if hasPathPrefix(c.RegistrationSwitch, l) || isUnder(l, c.RegistrationSwitch) {
			return c, fmt.Errorf("registration.enabled %s overlaps the table list %s", c.RegistrationSwitch, l)
		}
	}
	if err := checkMerge("rewrite", ps.Routes.Protected, ps.Rewrite); err != nil {
		return c, err
	}
	if err := forbidKeys("registration.element", ps.Registration.Element, OidcScopesKey); err != nil {
		return c, err
	}
	if err := forbidKeys("scope", ps.Scope, CredentialsKey, DCQLKey); err != nil {
		return c, err
	}
	refs := map[string]bool{}
	withScope := slices.Concat(rowFields, scopeFields)
	withCredential := slices.Concat(withScope, credentialFields)
	routes, _ := b.List(c.RoutesList)
	registration, _ := b.List(c.RegistrationList)
	for _, t := range []struct {
		name    string
		src     map[string]any
		dst     *ServiceTemplate
		allowed []string
		key     *CompiledList
		// rowOnly refuses answer refs: the rewrite's regex must stay safe, and an answer could hold anything.
		rowOnly bool
	}{
		{"routes.discovery", ps.Routes.Discovery, &c.Discovery, rowFields, &routes, false},
		{"routes.protected", ps.Routes.Protected, &c.Protected, rowFields, &routes, false},
		{"registration.element", ps.Registration.Element, &c.Registration, rowFields, &registration, false},
		{"scope", ps.Scope, &c.Scope, withScope, nil, false},
		{"credential", ps.Credential, &c.Credential, withCredential, nil, false},
		{"rewrite", ps.Rewrite, &c.Rewrite, rewriteFields, nil, true},
	} {
		into := refs
		if t.rowOnly {
			into = nil
		}
		if t.src == nil {
			return c, fmt.Errorf("%s is missing", t.name)
		}
		if t.key != nil && !slices.ContainsFunc(t.key.Key, func(k string) bool { _, ok := t.src[k]; return ok }) {
			return c, fmt.Errorf("%s holds none of its list's key fields %s", t.name, t.key.KeyName())
		}
		tpl, err := compileServiceTemplate(t.name, t.src, t.allowed, into)
		if err != nil {
			return c, err
		}
		*t.dst = tpl
	}
	if c.Issuers, err = compileServiceVariants("issuers", ps.Issuers, serviceIssuers, ps.Credential, withCredential, refs); err != nil {
		return c, err
	}
	if c.Query, err = compileServiceVariants("query", ps.Query, serviceFormats, nil, withCredential, refs); err != nil {
		return c, err
	}
	c.Refs = sortedSet(refs)
	if err := checkVerifierHost(ps); err != nil {
		return c, err
	}
	if c.Seeds, err = compileSeeds(ps.Seeds, b); err != nil {
		return c, err
	}
	for i, r := range c.Seeds {
		if r.Feature == c.OwnFeature {
			return c, fmt.Errorf("seeds[%d]: feature %s gates own services", i, r.Feature)
		}
	}
	if err := c.checkHosts(nil); err != nil {
		return c, fmt.Errorf("seeds: %w", err)
	}
	for _, p := range []roundtrip.Path{c.RoutesList, c.RegistrationList} {
		i := slices.IndexFunc(b.lists, func(l CompiledList) bool { return slices.Equal(l.Path, p) })
		b.lists[i].Table = true
	}
	return c, nil
}

// tableList parses path and requires the lists table to declare it.
func tableList(b *Bundle, field, path string) (roundtrip.Path, error) {
	p, err := roundtrip.ParsePath(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", field, err)
	}
	if _, ok := b.List(p); !ok {
		return nil, fmt.Errorf("%s: %q is not declared in the lists table", field, path)
	}
	return p, nil
}

// compileSeeds parses the seed rows: each names a distinct feature of the bundle's chart.
func compileSeeds(seeds []map[string]any, b *Bundle) ([]ServiceRow, error) {
	var rows []ServiceRow
	for i, m := range seeds {
		r, err := parseServiceRow(m, true)
		if err != nil {
			return nil, fmt.Errorf("seeds[%d]%w", i, err)
		}
		if err := checkFeatureID(b.Features, b.Chart, r.Feature); err != nil {
			return nil, fmt.Errorf("seeds[%d].%s: %w", i, ServiceFieldFeature, err)
		}
		for j, o := range rows {
			switch {
			case o.ID == r.ID:
				return nil, fmt.Errorf("seeds[%d].%s repeats seeds[%d]", i, ServiceFieldID, j)
			case o.Feature == r.Feature:
				return nil, fmt.Errorf("seeds[%d].%s %s already seeds seeds[%d]", i, ServiceFieldFeature, r.Feature, j)
			}
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// compileServiceVariants compiles one template per name in want, each merged into into without overlap.
func compileServiceVariants(field string, src map[string]map[string]any, want []string, into map[string]any, allowed []string,
	refs map[string]bool) (map[string]ServiceTemplate, error) {
	out := map[string]ServiceTemplate{}
	for _, k := range slices.Sorted(maps.Keys(src)) {
		if !slices.Contains(want, k) {
			return nil, fmt.Errorf("%s: %q is none of %s", field, k, strings.Join(want, ", "))
		}
	}
	for _, k := range want {
		v, ok := src[k]
		if !ok || v == nil {
			return nil, fmt.Errorf("%s: %s is missing", field, k)
		}
		name := field + "." + k
		if err := checkMerge(name, into, v); err != nil {
			return nil, err
		}
		t, err := compileServiceTemplate(name, v, allowed, refs)
		if err != nil {
			return nil, err
		}
		out[k] = t
	}
	return out, nil
}

// checkMerge refuses a leaf of add that base already holds: merged maps would overwrite it.
func checkMerge(name string, base, add map[string]any) error {
	for _, k := range slices.Sorted(maps.Keys(add)) {
		b, ok := base[k]
		if !ok {
			continue
		}
		bm, bok := b.(map[string]any)
		am, aok := add[k].(map[string]any)
		if !bok || !aok {
			return fmt.Errorf("%s: %s is already set where it is merged", name, k)
		}
		if err := checkMerge(name+"."+k, bm, am); err != nil {
			return err
		}
	}
	return nil
}

// forbidKeys refuses a template that sets a key Go composes.
func forbidKeys(name string, m map[string]any, keys ...string) error {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return fmt.Errorf("%s: %s is composed from the rows, so the template may not set it", name, k)
		}
	}
	return nil
}

// compileServiceTemplate compiles src, whose refs into the row namespaces must be in allowed; answer refs go to refs,
// and a nil refs refuses them.
func compileServiceTemplate(name string, src map[string]any, allowed []string, refs map[string]bool) (ServiceTemplate, error) {
	v, err := compileServiceValue(name, src, allowed, refs)
	if err != nil {
		return ServiceTemplate{}, err
	}
	return ServiceTemplate{value: v.(tplMap)}, nil
}

func compileServiceValue(name string, v any, allowed []string, refs map[string]bool) (any, error) {
	switch v := v.(type) {
	case string:
		if !strings.Contains(v, templateOpen) {
			return v, nil
		}
		return parseServiceTemplate(name, v, allowed, refs)
	case map[string]any:
		m := make(tplMap, 0, len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) {
			e := tplEntry{key: k}
			var err error
			if strings.Contains(k, templateOpen) {
				if e.keyTpl, err = parseServiceTemplate(name+" key", k, allowed, refs); err != nil {
					return nil, err
				}
			}
			if e.value, err = compileServiceValue(name+"."+k, v[k], allowed, refs); err != nil {
				return nil, err
			}
			m = append(m, e)
		}
		return m, nil
	case []any:
		s := make([]any, len(v))
		for i, c := range v {
			x, err := compileServiceValue(fmt.Sprintf("%s[%d]", name, i), c, allowed, refs)
			if err != nil {
				return nil, err
			}
			s[i] = x
		}
		return s, nil
	case nil:
		return nil, fmt.Errorf("%s is null, which the chart would read as unset", name)
	}
	if !isScalar(v) {
		return nil, fmt.Errorf("%s holds a %T", name, v)
	}
	return v, nil
}

// parseServiceTemplate parses s, which may hold text, {{ .id }} and {{ trimSlash .id }}. A ref into a row namespace
// must be in allowed; any other ref is an answer id and goes to refs, unless refs is nil.
func parseServiceTemplate(name, s string, allowed []string, refs map[string]bool) (*template.Template, error) {
	t, err := template.New(name).Option("missingkey=error").Funcs(templateFuncs).Parse(s)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	for _, n := range t.Root.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
		case *parse.ActionNode:
			f := fieldOf(n)
			if f == nil {
				f = funcField(n, trimSlashFunc)
			}
			if f == nil {
				return nil, fmt.Errorf(`%s: action %s: only {{ .id }} is allowed, or {{ %s .id }}`, name, n, trimSlashFunc)
			}
			ref := strings.Join(f.Ident, ".")
			switch {
			case slices.Contains(allowed, ref):
			case slices.Contains(serviceRefs, f.Ident[0]) || refs == nil:
				return nil, fmt.Errorf("%s: %s is not available here; use one of %s", name, ref, strings.Join(allowed, ", "))
			default:
				refs[ref] = true
			}
		default:
			return nil, fmt.Errorf("%s: %s: only text and {{ .id }} actions are allowed", name, n)
		}
	}
	return t, nil
}

// checkVerifierHost wants the protected route's discovery template to be https://{{ .<verifierHost> }} plus the
// discovery path, and the discovery route's rewrite to be that path, since render.ServiceReferences parses both.
func checkVerifierHost(ps ProtectedServices) error {
	if ps.VerifierHost == "" {
		return fmt.Errorf("verifierHost is missing")
	}
	want := fmt.Sprintf("https://{{ .%s }}%s{{ .%s }}%s, the verifierHost and discovery path",
		ps.VerifierHost, DiscoveryPathPrefix, discoveryIDRef, DiscoveryPathSuffix)
	nodes, name, err := routeTemplate(ps.Routes.Protected, "protected", OpenIDConnectPlugin, DiscoveryField)
	if err != nil {
		return err
	}
	if len(nodes) < 2 {
		return fmt.Errorf("%s: want %s", name, want)
	}
	scheme, ok1 := nodes[0].(*parse.TextNode)
	host, ok2 := nodes[1].(*parse.ActionNode)
	if !ok1 || !ok2 || string(scheme.Text) != discoveryScheme || fieldOf(host) == nil ||
		strings.Join(fieldOf(host).Ident, ".") != ps.VerifierHost || !isDiscoveryPath(nodes[2:]) {
		return fmt.Errorf("%s: want %s", name, want)
	}
	nodes, name, err = routeTemplate(ps.Routes.Discovery, "discovery", ProxyRewritePlugin, RewriteURIField)
	if err != nil {
		return err
	}
	if !isDiscoveryPath(nodes) {
		return fmt.Errorf("%s: want %s{{ .%s }}%s, the discovery path", name, DiscoveryPathPrefix, discoveryIDRef, DiscoveryPathSuffix)
	}
	return nil
}

// routeTemplate parses the string at plugins.<plugin>.<field> of the kind route template and returns its nodes and name.
func routeTemplate(route map[string]any, kind, plugin, field string) ([]parse.Node, string, error) {
	plugins, _ := route[RoutePlugins].(map[string]any)
	p, _ := plugins[plugin].(map[string]any)
	src, _ := p[field].(string)
	name := fmt.Sprintf("routes.%s.%s.%s.%s", kind, RoutePlugins, plugin, field)
	if src == "" {
		return nil, name, fmt.Errorf("%s is missing", name)
	}
	t, err := parseServiceTemplate(name, src, rowFields, map[string]bool{})
	if err != nil {
		return nil, name, err
	}
	return t.Root.Nodes, name, nil
}

// isDiscoveryPath reports whether nodes are exactly DiscoveryPathPrefix, {{ .row.id }}, DiscoveryPathSuffix.
func isDiscoveryPath(nodes []parse.Node) bool {
	if len(nodes) != 3 {
		return false
	}
	prefix, ok1 := nodes[0].(*parse.TextNode)
	id, ok2 := nodes[1].(*parse.ActionNode)
	suffix, ok3 := nodes[2].(*parse.TextNode)
	return ok1 && ok2 && ok3 && string(prefix.Text) == DiscoveryPathPrefix && string(suffix.Text) == DiscoveryPathSuffix &&
		fieldOf(id) != nil && strings.Join(fieldOf(id).Ident, ".") == discoveryIDRef
}

// funcField returns the field of an action that is exactly {{ fn .a.b }}; nil otherwise.
func funcField(n *parse.ActionNode, fn string) *parse.FieldNode {
	if len(n.Pipe.Decl) > 0 || len(n.Pipe.Cmds) != 1 {
		return nil
	}
	args := n.Pipe.Cmds[0].Args
	if len(args) != 2 {
		return nil
	}
	if id, ok := args[0].(*parse.IdentifierNode); !ok || id.Ident != fn {
		return nil
	}
	f, _ := args[1].(*parse.FieldNode)
	return f
}

// checkServices finishes the protectedServices section against the compiled foundations: answer refs name string
// answers, no answer nests with a row namespace, and each host writes the host of one element of the host list.
func checkServices(b *Bundle) error {
	c := b.services
	if c == nil {
		return nil
	}
	find := func(id string) (CompiledFoundation, bool) {
		i := slices.IndexFunc(b.foundations, func(f CompiledFoundation) bool { return f.ID == id })
		if i < 0 {
			return CompiledFoundation{}, false
		}
		return b.foundations[i], true
	}
	a := slices.IndexFunc(b.foundations, func(f CompiledFoundation) bool { return f.ID == c.Answer })
	switch {
	case a < 0:
		return fmt.Errorf("protectedServices: answer %q is not a question", c.Answer)
	case b.foundations[a].Type != TypeServiceTable:
		return fmt.Errorf("protectedServices: answer %s is a %s, not a %s", c.Answer, b.foundations[a].Type, TypeServiceTable)
	}
	b.foundations[a].table = c
	for i, f := range b.foundations {
		if i != a && f.Type == TypeServiceTable {
			return fmt.Errorf("protectedServices: %s is a second %s; the section renders %s only", f.ID, TypeServiceTable, c.Answer)
		}
		for _, r := range serviceRefs {
			if f.ID == r || strings.HasPrefix(f.ID, r+".") {
				return fmt.Errorf("protectedServices: answer %q nests with the row namespace %s", f.ID, r)
			}
		}
	}
	for _, r := range c.Refs {
		f, ok := find(r)
		switch {
		case !ok:
			return fmt.Errorf("protectedServices: a template references unknown answer %q", r)
		case !f.Type.IsString():
			return fmt.Errorf("protectedServices: a template references %s, a %s, which renders no text", r, f.Type)
		}
	}
	for i, h := range c.Hosts {
		f, ok := find(h)
		if !ok {
			return fmt.Errorf("protectedServices: hosts[%d]: %q is not a foundation", i, h)
		}
		if !slices.ContainsFunc(f.Targets, func(t CompiledTarget) bool { return c.isIngressHost(t.Path) }) {
			return fmt.Errorf("protectedServices: hosts[%d]: %s writes no %s[i].%s", i, h, c.hostList, ingressHostField)
		}
	}
	return nil
}

// isIngressHost reports whether p is the host field of one element of the host list.
func (c CompiledServices) isIngressHost(p roundtrip.Path) bool {
	n := len(c.hostList)
	if len(p) != n+2 || !hasPathPrefix(p, c.hostList) {
		return false
	}
	_, isIndex := p[n].Index()
	k, isKey := p[n+1].Key()
	return isIndex && isKey && k == ingressHostField
}

// setServiceOwners records the features whose keys hold the table's two lists, other than the rows' own features.
func setServiceOwners(c *CompiledServices, owners func(roundtrip.Path) []string) {
	row := func(id string) bool {
		return id == c.OwnFeature || slices.ContainsFunc(c.Seeds, func(r ServiceRow) bool { return r.Feature == id })
	}
	c.RouteOwners = slices.DeleteFunc(owners(c.RoutesList), row)
	c.RegistrationOwners = slices.DeleteFunc(owners(c.RegistrationList), row)
	c.switchOwners = slices.DeleteFunc(owners(c.RegistrationSwitch), row)
}

// checkRegistrationSwitch refuses a registration switch that another feature owns than the registration list, or
// that a foundation target or feature render writes too: the table's render is its only writer.
func checkRegistrationSwitch(b *Bundle) error {
	c := b.services
	if c == nil {
		return nil
	}
	if !slices.Equal(c.switchOwners, c.RegistrationOwners) {
		return fmt.Errorf("protectedServices: registration.enabled is owned by %v, the registration list by %v",
			c.switchOwners, c.RegistrationOwners)
	}
	overlaps := func(p roundtrip.Path) bool {
		return hasPathPrefix(p, c.RegistrationSwitch) || isUnder(c.RegistrationSwitch, p)
	}
	for _, f := range b.foundations {
		for _, t := range f.Targets {
			if overlaps(t.Path) {
				return fmt.Errorf("protectedServices: registration.enabled %s is also written by %s", c.RegistrationSwitch, f.ID)
			}
		}
	}
	for _, f := range b.Features {
		for _, r := range f.Renders {
			if p, err := roundtrip.ParsePath(r.Path); err == nil && overlaps(p) {
				return fmt.Errorf("protectedServices: registration.enabled %s is also rendered by feature %s", c.RegistrationSwitch, f.ID)
			}
		}
	}
	return nil
}

// ServiceFormats are the credential formats a row may require, in the order a picker offers them.
func ServiceFormats() []string { return slices.Clone(serviceFormats) }

// ServiceIssuerChoices are the issuer choices of a credential, the default first.
func ServiceIssuerChoices() []string { return slices.Clone(serviceIssuers) }

// Answer is r in the stored answer form ParseServiceRows reads back; fields at their defaults are left out, so a
// changed credential type keeps deriving its query id.
func (r ServiceRow) Answer() map[string]any {
	if r.Removed {
		return map[string]any{ServiceFieldID: r.ID, ServiceFieldRemoved: true}
	}
	address := map[string]any{AddressFieldHost: r.Address.Host, AddressFieldPort: r.Address.Port}
	if r.Address.Path != "" {
		address[AddressFieldPath] = r.Address.Path
	}
	scopes := make([]any, 0, len(r.Scopes))
	for _, s := range r.Scopes {
		creds := make([]any, 0, len(s.Credentials))
		for _, c := range s.Credentials {
			cm := map[string]any{CredentialFieldType: c.Type}
			if c.Format != FormatJWTVC {
				cm[CredentialFieldFormat] = c.Format
			}
			if c.Query != DefaultQueryID(c.Type) {
				cm[CredentialFieldQuery] = c.Query
			}
			if c.Issuers != IssuersLocal {
				cm[CredentialFieldIssuers] = c.Issuers
			}
			creds = append(creds, cm)
		}
		scopes = append(scopes, map[string]any{ScopeFieldName: s.Name, ScopeFieldCredentials: creds})
	}
	out := map[string]any{
		ServiceFieldID: r.ID, ServiceFieldFeature: r.Feature, ServiceFieldAddress: address,
		ServiceFieldPublicHost: r.PublicHost, ServiceFieldScopes: scopes,
	}
	if r.Path != DefaultServicePath {
		out[ServiceFieldPath] = r.Path
	}
	return out
}
