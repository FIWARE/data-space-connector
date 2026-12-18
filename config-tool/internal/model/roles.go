package model

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Group is a feature group of the catalogue (FEATURE_MODEL.md#concepts).
type Group string

// Feature groups, in catalogue order.
const (
	GroupIdentity      Group = "identity"
	GroupAccess        Group = "access"
	GroupData          Group = "data"
	GroupContracts     Group = "contracts"
	GroupMarketplace   Group = "marketplace"
	GroupInterop       Group = "interop"
	GroupConsent       Group = "consent"
	GroupOperator      Group = "operator"
	GroupObservability Group = "observability"
)

// groups lists every feature group in catalogue order; Stage 5 shows them in this order.
var groups = []Group{
	GroupIdentity, GroupAccess, GroupData, GroupContracts, GroupMarketplace,
	GroupInterop, GroupConsent, GroupOperator, GroupObservability,
}

// Groups returns every feature group in catalogue order, as a copy the caller may keep.
func Groups() []Group { return slices.Clone(groups) }

// Feature is one entry of the feature catalogue.
type Feature struct {
	ID      string `yaml:"id"`
	Title   string `yaml:"title"`
	Summary string `yaml:"summary"`
	Group   Group  `yaml:"group"`
	// Chart is the chart whose values the feature sets; readBundle defaults it to the bundle's chart.
	Chart    string   `yaml:"chart"`
	Requires []string `yaml:"requires"`
	// Keys are roundtrip paths, each naming its whole subtree; features may share keys. With a role, a target below
	// them renders only while one of its owners is on (CompiledTarget.Owners, ADR 0044).
	Keys []string `yaml:"keys"`
	// Consequence is shown when the user turns off a feature the role recommends; optional, Summary stands in.
	Consequence string `yaml:"consequence"`
	// Suggests names features worth enabling alongside this one; advisory only (US-5.2).
	Suggests []string `yaml:"suggests"`
	// Conflicts names features that cannot be enabled together with this one.
	Conflicts []string `yaml:"conflicts"`
	// Needs are ids of the chart's infrastructure dependencies the feature uses.
	Needs []string `yaml:"needs"`
	// Docs is a repo path, with an optional #anchor, into the role guides; tests check that it exists.
	Docs string `yaml:"docs"`
	// Since and RemovedIn are the chart versions (semver) that add and drop the feature; empty when unbounded.
	Since     string `yaml:"since"`
	RemovedIn string `yaml:"removedIn"`
	// Renders are the leaves the feature writes, each under one of Keys (ADR 0042).
	Renders []Render `yaml:"renders"`
	// Questions are the feature's Stage 6 page, in order, each compiled into the answer <id>.<question id> (ADR 0044).
	Questions []FeatureQuestion `yaml:"questions"`
	// Secrets are the class-A Secrets the feature's chart creates for it (ADR 0048).
	Secrets []FeatureSecret `yaml:"secrets"`
}

// Render is one leaf a feature writes: Value while it is on, Off while it is off and WhenDisabled is render.
type Render struct {
	Path         string       `yaml:"path"`
	Value        any          `yaml:"value"`
	WhenDisabled WhenDisabled `yaml:"whenDisabled"`
	// Off is set exactly when WhenDisabled is render.
	Off any `yaml:"off"`
}

// WhenDisabled says what a render path holds while its feature is off.
type WhenDisabled string

// WhenDisabled values; empty means WhenDisabledOmit.
const (
	WhenDisabledOmit   WhenDisabled = "omit"
	WhenDisabledRender WhenDisabled = "render"
)

// RendersOff reports whether r writes Off while its feature is off.
func (r Render) RendersOff() bool {
	return r.WhenDisabled == WhenDisabledRender
}

// Offer says how a role preset offers a feature.
type Offer string

// Offers a preset may make.
const (
	// OfferRequired is OfferRecommended for a component the role guide's matrix marks Required.
	OfferRequired    Offer = "required"
	OfferRecommended Offer = "recommended"
	OfferAvailable   Offer = "available"
	OfferNotOffered  Offer = "not-offered"
)

var knownOffers = []Offer{OfferRequired, OfferRecommended, OfferAvailable, OfferNotOffered}

// Recommends reports whether the preset enables the feature: required or recommended.
func (o Offer) Recommends() bool {
	return o == OfferRequired || o == OfferRecommended
}

// Role ids of the presets.
const (
	RoleConsumer         = "consumer"
	RoleProvider         = "provider"
	RoleConsumerProvider = "consumer-provider"
	RoleOperator         = "operator"
	RoleCustom           = "custom"
)

// KnownRoles lists the role ids in the order a bundle declares them.
var KnownRoles = []string{RoleConsumer, RoleProvider, RoleConsumerProvider, RoleOperator, RoleCustom}

// Role is a role preset: the chart it deploys and how it offers every catalogue feature.
type Role struct {
	ID      string `yaml:"id"`
	Title   string `yaml:"title"`
	Summary string `yaml:"summary"`
	Chart   string `yaml:"chart"`
	// Floor is nil when the footprint depends on the selection (custom).
	Floor    *Floor           `yaml:"floor"`
	Docs     string           `yaml:"docs"`
	Features map[string]Offer `yaml:"features"`
}

// Floor is a role's minimum footprint as Kubernetes quantities, measured with one chart version.
type Floor struct {
	Memory       string `yaml:"memory"`
	CPU          string `yaml:"cpu"`
	MeasuredWith string `yaml:"measuredWith"`
}

// RoleMatrix maps the role guide's component matrix to feature ids.
type RoleMatrix struct {
	// Components maps a matrix "Component" cell to a feature id.
	Components map[string]string `yaml:"components"`
	// Infrastructure lists matrix rows that are not features.
	Infrastructure []string `yaml:"infrastructure"`
}

// keyWildcard is refused in feature keys: a key already names its whole subtree.
const keyWildcard = "*"

// ToggleSuffix ends the answer id of every recognize rule at stage features: <feature id>.enabled.
const ToggleSuffix = ".enabled"

var (
	floorMemory = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(Mi|Gi)$`)
	floorCPU    = regexp.MustCompile(`^[0-9]+m$`)
)

// ErrNoRoles is returned by RoleCatalogue when no bundle declares roles.
var ErrNoRoles = errors.New("model: no bundle declares roles")

// RoleCatalogue returns the catalogue the roles of chart@version come from, as MergeBodies merges it for that target:
// its own bundle when that declares roles, else a Latest bundle with roles (highest first), else the highest bundle
// with roles. An empty version means the chart's Latest bundle.
func RoleCatalogue(bundles []Bundle, chart, version string) (Bundle, error) {
	cat, err := catalogueOf(bundles, chart, version)
	if err != nil {
		return cat, err
	}
	return MergeBodies(cat, bundles, chart, version), nil
}

// MergeBodies is catalogue cat as target chart@version sees it (ADR 0048): every feature whose body the target's
// bundle (its Latest for an empty or unshipped version) declares carries that body. cat is not modified.
func MergeBodies(cat Bundle, bundles []Bundle, chart, version string) Bundle {
	i := slices.IndexFunc(bundles, func(b Bundle) bool { return b.Chart == chart && b.Version == version })
	if i < 0 {
		i = slices.IndexFunc(bundles, func(b Bundle) bool { return b.Chart == chart && b.Latest })
	}
	if i < 0 {
		return cat
	}
	return withBodies(cat, bundles[i])
}

// withBodies replaces the body of every feature of cat that target declares one for; ids, titles, groups and offers
// stay the catalogue's. The feature's chart becomes target's, and since/removedIn, which are versions of the
// catalogue's chart, are cleared when that changes it. A target with roles is a catalogue itself and declares no bodies.
func withBodies(cat, target Bundle) Bundle {
	if len(target.Roles) > 0 || len(target.Features) == 0 {
		return cat
	}
	features := slices.Clone(cat.Features)
	for i, f := range features {
		j := slices.IndexFunc(target.Features, func(body Feature) bool { return body.ID == f.ID })
		if j < 0 {
			continue
		}
		body := target.Features[j]
		f.Keys, f.Renders, f.Questions, f.Secrets = body.Keys, body.Renders, body.Questions, body.Secrets
		f.Requires, f.Conflicts, f.Needs, f.Suggests = body.Requires, body.Conflicts, body.Needs, body.Suggests
		if f.Chart != body.Chart {
			f.Chart, f.Since, f.RemovedIn = body.Chart, "", ""
		}
		features[i] = f
	}
	cat.Features = features
	return cat
}

// catalogueOf is RoleCatalogue without the merge.
func catalogueOf(bundles []Bundle, chart, version string) (Bundle, error) {
	for _, b := range bundles {
		if b.Chart == chart && (b.Version == version || version == "" && b.Latest) && len(b.Roles) > 0 {
			return b, nil
		}
	}
	var best *Bundle
	for i := range bundles {
		b := &bundles[i]
		if len(b.Roles) == 0 {
			continue
		}
		if best == nil || b.Latest && !best.Latest || b.Latest == best.Latest && newer(*b, *best) {
			best = b
		}
	}
	if best == nil {
		return Bundle{}, ErrNoRoles
	}
	return *best, nil
}

// newer reports whether a's version is above b's; Versions has validated both.
func newer(a, b Bundle) bool {
	va, errA := semver.StrictNewVersion(a.Version)
	vb, errB := semver.StrictNewVersion(b.Version)
	if errA != nil || errB != nil {
		return errB != nil && errA == nil
	}
	return va.GreaterThan(vb)
}

// checkCatalogue validates features, roles and roleMatrix of b and fills each feature's default chart. With bodies,
// b has no roles while another bundle has (ADR 0048): its features are bodies, which checkCharts matches against the
// catalogue.
func checkCatalogue(b *Bundle, bodies bool) error {
	if bodies {
		if err := checkBodies(b.Features, b.Chart); err != nil {
			return err
		}
		return checkFeatureRules(b.rules, b.Features)
	}
	if err := checkFeatures(b.Features, b.Chart, b.Version); err != nil {
		return err
	}
	if err := checkRoles(b.Roles, b.Features); err != nil {
		return err
	}
	if err := checkRoleMatrix(b.RoleMatrix, b.Roles, b.Features); err != nil {
		return err
	}
	return checkFeatureRules(b.rules, b.Features)
}

func checkFeatures(features []Feature, chart, version string) error {
	seen := map[string]int{}
	for i := range features {
		f := &features[i]
		if f.Chart == "" {
			f.Chart = chart
		}
		if f.ID == "" {
			return fmt.Errorf("features[%d]: id is missing", i)
		}
		if j, dup := seen[f.ID]; dup {
			return fmt.Errorf("features[%d]: id %q is already used by features[%d]", i, f.ID, j)
		}
		seen[f.ID] = i
		if err := checkFeature(*f); err != nil {
			return fmt.Errorf("features[%d] (%s): %w", i, f.ID, err)
		}
		if err := checkSince(*f, chart, version); err != nil {
			return fmt.Errorf("features[%d] (%s): %w", i, f.ID, err)
		}
		if name := bodyField(*f); f.Chart != chart && name != "" {
			return fmt.Errorf("features[%d] (%s): %s belongs in the feature's body in the bundle of chart %s", i, f.ID, name, f.Chart)
		}
	}
	known := func(id string) bool { _, ok := seen[id]; return ok }
	for i, f := range features {
		if err := checkRelations(f, known); err != nil {
			return fmt.Errorf("features[%d] (%s): %w", i, f.ID, err)
		}
	}
	if err := checkSatisfiable(features); err != nil {
		return err
	}
	return checkSharedRenders(features)
}

// checkRelations refuses a requires, suggests or conflicts id that known rejects or that is f itself, and an id f
// both requires and conflicts.
func checkRelations(f Feature, known func(id string) bool) error {
	for _, rel := range []struct {
		name string
		ids  []string
	}{{"requires", f.Requires}, {"suggests", f.Suggests}, {"conflicts", f.Conflicts}} {
		for _, id := range rel.ids {
			if !known(id) {
				return fmt.Errorf("%s %q, which is not in the catalogue", rel.name, id)
			}
			if id == f.ID {
				return fmt.Errorf("%s itself", rel.name)
			}
		}
	}
	for _, id := range f.Conflicts {
		if slices.Contains(f.Requires, id) {
			return fmt.Errorf("both requires and conflicts %q", id)
		}
	}
	return nil
}

// checkBodies validates the feature bodies of a bundle without roles and sets their chart; checkCharts matches ids
// and relations against the catalogue.
func checkBodies(features []Feature, chart string) error {
	seen := map[string]int{}
	for i := range features {
		f := &features[i]
		if f.ID == "" {
			return fmt.Errorf("features[%d]: id is missing", i)
		}
		if j, dup := seen[f.ID]; dup {
			return fmt.Errorf("features[%d]: id %q is already used by features[%d]", i, f.ID, j)
		}
		seen[f.ID] = i
		if name := catalogueField(*f); name != "" {
			return fmt.Errorf("features[%d] (%s): %s belongs in the catalogue; a bundle without roles declares feature bodies only", i, f.ID, name)
		}
		f.Chart = chart
		if err := checkKeys(f.Keys); err != nil {
			return fmt.Errorf("features[%d] (%s): %w", i, f.ID, err)
		}
		if err := checkFeatureSecrets(f.Secrets); err != nil {
			return fmt.Errorf("features[%d] (%s): %w", i, f.ID, err)
		}
		if err := checkRenders(*f); err != nil {
			return fmt.Errorf("features[%d] (%s): %w", i, f.ID, err)
		}
	}
	return checkSharedRenders(features)
}

// catalogueField names the first field f sets that only the catalogue declares; "" when none.
func catalogueField(f Feature) string {
	return firstSet([]setField{
		{"title", f.Title != ""}, {"summary", f.Summary != ""}, {"group", f.Group != ""}, {"chart", f.Chart != ""},
		{"consequence", f.Consequence != ""}, {"docs", f.Docs != ""}, {"since", f.Since != ""}, {"removedIn", f.RemovedIn != ""},
	})
}

// bodyField names the first field f sets that belongs to a feature's body; "" when none.
func bodyField(f Feature) string {
	return firstSet([]setField{
		{"keys", len(f.Keys) > 0}, {"renders", len(f.Renders) > 0}, {"questions", len(f.Questions) > 0},
		{"secrets", len(f.Secrets) > 0}, {"requires", len(f.Requires) > 0}, {"conflicts", len(f.Conflicts) > 0},
		{"needs", len(f.Needs) > 0}, {"suggests", len(f.Suggests) > 0},
	})
}

// setField is a feature field's name and whether it is set.
type setField struct {
	name string
	set  bool
}

func firstSet(fields []setField) string {
	if i := slices.IndexFunc(fields, func(f setField) bool { return f.set }); i >= 0 {
		return fields[i].name
	}
	return ""
}

// checkSatisfiable refuses a feature that could never be enabled: its transitive requirements conflict with it or
// with each other (US-5.2).
func checkSatisfiable(features []Feature) error {
	conflict := conflicting(features)
	for i, f := range features {
		closure := requiresClosure(features, f.ID)
		for j, a := range closure {
			if conflict(f.ID, a) {
				return fmt.Errorf("features[%d] (%s): requires %s, which conflicts with it", i, f.ID, a)
			}
			for _, b := range closure[j+1:] {
				if conflict(a, b) {
					return fmt.Errorf("features[%d] (%s): requires both %s and %s, which conflict", i, f.ID, a, b)
				}
			}
		}
	}
	return nil
}

// conflicting reports whether two features conflict; a conflict declared on either side holds both ways.
func conflicting(features []Feature) func(a, b string) bool {
	pairs := map[[2]string]bool{}
	for _, f := range features {
		for _, c := range f.Conflicts {
			pairs[[2]string{f.ID, c}] = true
			pairs[[2]string{c, f.ID}] = true
		}
	}
	return func(a, b string) bool { return pairs[[2]string{a, b}] }
}

// requiresClosure returns the features id transitively requires, without id itself, in catalogue order.
func requiresClosure(features []Feature, id string) []string {
	requires := map[string][]string{}
	for _, f := range features {
		requires[f.ID] = f.Requires
	}
	seen := map[string]bool{id: true}
	queue := []string{id}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, r := range requires[n] {
			if !seen[r] {
				seen[r] = true
				queue = append(queue, r)
			}
		}
	}
	var closure []string
	for _, f := range features {
		if f.ID != id && seen[f.ID] {
			closure = append(closure, f.ID)
		}
	}
	return closure
}

func checkFeature(f Feature) error {
	switch {
	case f.Title == "":
		return errors.New("title is missing")
	case f.Summary == "":
		return errors.New("summary is missing")
	case f.Consequence != "" && strings.TrimSpace(f.Consequence) == "":
		return errors.New("consequence is blank")
	case f.Group == "":
		return errors.New("group is missing")
	case !slices.Contains(groups, f.Group):
		return fmt.Errorf("group %q is unknown", f.Group)
	}
	if err := checkKeys(f.Keys); err != nil {
		return err
	}
	if err := checkLifetime(f.Since, f.RemovedIn); err != nil {
		return err
	}
	if err := checkFeatureSecrets(f.Secrets); err != nil {
		return err
	}
	return checkRenders(f)
}

// checkLifetime refuses a since or removedIn that is not semver, and a since not below removedIn.
func checkLifetime(since, removedIn string) error {
	var from, to *semver.Version
	var err error
	if since != "" {
		if from, err = semver.StrictNewVersion(since); err != nil {
			return fmt.Errorf("since %q is not semver: %w", since, err)
		}
	}
	if removedIn != "" {
		if to, err = semver.StrictNewVersion(removedIn); err != nil {
			return fmt.Errorf("removedIn %q is not semver: %w", removedIn, err)
		}
	}
	if from != nil && to != nil && !from.LessThan(to) {
		return fmt.Errorf("since %s is not below removedIn %s", since, removedIn)
	}
	return nil
}

// checkSince refuses a since above the bundle's version for a feature of the bundle's own chart: such a feature
// would not exist in the chart the bundle describes. Other charts' versions are unrelated and not compared.
func checkSince(f Feature, chart, version string) error {
	if f.Since == "" || f.Chart != chart {
		return nil
	}
	v, err := semver.StrictNewVersion(version)
	if err != nil {
		return fmt.Errorf("bundle version %q is not semver: %w", version, err)
	}
	if semver.MustParse(f.Since).GreaterThan(v) {
		return fmt.Errorf("since %s is above the bundle's %s %s", f.Since, chart, version)
	}
	return nil
}

// checkRenders refuses a render path that is malformed, a wildcard, repeated, nested or outside the feature's keys,
// and a render whose value is missing or not scalar or whose off does not match its whenDisabled.
func checkRenders(f Feature) error {
	keys := make([]roundtrip.Path, len(f.Keys))
	for i, k := range f.Keys {
		// checkKeys has parsed every key already.
		keys[i], _ = roundtrip.ParsePath(k)
	}
	seen := map[string]int{}
	for i, r := range f.Renders {
		p, err := roundtrip.ParsePath(r.Path)
		switch {
		case err != nil:
			return fmt.Errorf("renders[%d]: %w", i, err)
		case len(p) == 0:
			return fmt.Errorf("renders[%d]: path is missing", i)
		case hasWildcard(p):
			return fmt.Errorf("renders[%d]: %q holds %q; a render writes one leaf", i, r.Path, keyWildcard)
		case !slices.ContainsFunc(keys, func(k roundtrip.Path) bool { return slices.Equal(p, k) || isUnder(p, k) }):
			return fmt.Errorf("renders[%d]: %q is under none of the feature's keys", i, r.Path)
		case r.Value == nil:
			return fmt.Errorf("renders[%d]: value is missing", i)
		case !isScalar(r.Value):
			return fmt.Errorf("renders[%d]: value %v is not a scalar; a render writes one leaf", i, r.Value)
		case r.WhenDisabled != "" && r.WhenDisabled != WhenDisabledOmit && !r.RendersOff():
			return fmt.Errorf("renders[%d]: whenDisabled %q is unknown", i, r.WhenDisabled)
		case r.RendersOff() && r.Off == nil:
			return fmt.Errorf("renders[%d]: off is missing; whenDisabled %s needs it", i, WhenDisabledRender)
		case !r.RendersOff() && r.Off != nil:
			return fmt.Errorf("renders[%d]: off is set, but only whenDisabled %s writes it", i, WhenDisabledRender)
		case r.Off != nil && !isScalar(r.Off):
			return fmt.Errorf("renders[%d]: off %v is not a scalar; a render writes one leaf", i, r.Off)
		}
		if j, dup := seen[p.String()]; dup {
			return fmt.Errorf("renders[%d]: %q is already listed at renders[%d]", i, r.Path, j)
		}
		seen[p.String()] = i
	}
	return nil
}

// hasWildcard reports whether a key segment of p holds keyWildcard.
func hasWildcard(p roundtrip.Path) bool {
	return slices.ContainsFunc(p, func(s roundtrip.Segment) bool {
		name, ok := s.Key()
		return ok && strings.Contains(name, keyWildcard)
	})
}

// renderOwner is the first feature that renders a (chart, path) pair, with the values the others must agree on.
// offID names the feature that supplied off, which may be a later owner than id.
type renderOwner struct {
	id, offID  string
	path       roundtrip.Path
	value, off any
}

// checkSharedRenders makes every owner of a render path agree on value, and every owner that writes off on off, and
// refuses a render path of a chart that is nested in another one of the same chart, within a feature or across them.
// Owners group by chart and path, since the same path of two charts names two unrelated keys (ADR 0042).
func checkSharedRenders(features []Feature) error {
	owners := map[string]*renderOwner{}
	byChart := map[string][]*renderOwner{}
	for i, f := range features {
		for j, r := range f.Renders {
			// checkRenders has parsed every path already.
			p, _ := roundtrip.ParsePath(r.Path)
			key := f.Chart + " " + p.String()
			o, ok := owners[key]
			if !ok {
				for _, other := range byChart[f.Chart] {
					if isUnder(p, other.path) || isUnder(other.path, p) {
						return fmt.Errorf("features[%d] (%s): renders[%d]: %s nests with %s of %s; a render writes one leaf",
							i, f.ID, j, r.Path, other.path, other.id)
					}
				}
				o = &renderOwner{id: f.ID, path: p, value: r.Value, off: r.Off}
				if r.Off != nil {
					o.offID = f.ID
				}
				owners[key] = o
				byChart[f.Chart] = append(byChart[f.Chart], o)
				continue
			}
			if !reflect.DeepEqual(o.value, r.Value) {
				return fmt.Errorf("features[%d] (%s): renders[%d]: %s writes value %v, but %s writes %v",
					i, f.ID, j, r.Path, r.Value, o.id, o.value)
			}
			switch {
			case r.Off == nil:
			case o.off == nil:
				o.off, o.offID = r.Off, f.ID
			case !reflect.DeepEqual(o.off, r.Off):
				return fmt.Errorf("features[%d] (%s): renders[%d]: %s writes off %v, but %s writes %v",
					i, f.ID, j, r.Path, r.Off, o.offID, o.off)
			}
		}
	}
	return nil
}

// checkKeys refuses a malformed, wildcard, repeated or nested key within one feature.
func checkKeys(keys []string) error {
	paths := make([]roundtrip.Path, 0, len(keys))
	for i, k := range keys {
		p, err := roundtrip.ParsePath(k)
		if err != nil {
			return fmt.Errorf("keys[%d]: %w", i, err)
		}
		if len(p) == 0 {
			return fmt.Errorf("keys[%d] is empty", i)
		}
		if hasWildcard(p) {
			return fmt.Errorf("keys[%d]: %q holds %q; a key already names its whole subtree", i, k, keyWildcard)
		}
		for j, q := range paths {
			switch {
			case slices.Equal(p, q):
				return fmt.Errorf("keys[%d]: %q is already listed at keys[%d]", i, k, j)
			case isUnder(p, q):
				return fmt.Errorf("keys[%d]: %q is under keys[%d] %q", i, k, j, keys[j])
			case isUnder(q, p):
				return fmt.Errorf("keys[%d]: keys[%d] %q is under %q", i, j, keys[j], k)
			}
		}
		paths = append(paths, p)
	}
	return nil
}

// isUnder reports whether p lies strictly inside the subtree q names.
func isUnder(p, q roundtrip.Path) bool {
	return len(p) > len(q) && slices.Equal(p[:len(q)], q)
}

func checkRoles(roles []Role, features []Feature) error {
	if len(roles) == 0 {
		return nil
	}
	if len(features) == 0 {
		return errors.New("roles need features")
	}
	ids := make([]string, len(roles))
	for i, r := range roles {
		ids[i] = r.ID
	}
	if !slices.Equal(ids, KnownRoles) {
		return fmt.Errorf("roles are %v, want %v", ids, KnownRoles)
	}
	for i, r := range roles {
		if err := checkRole(r, features); err != nil {
			return fmt.Errorf("roles[%d] (%s): %w", i, r.ID, err)
		}
	}
	return nil
}

func checkRole(r Role, features []Feature) error {
	switch {
	case r.Title == "":
		return errors.New("title is missing")
	case r.Summary == "":
		return errors.New("summary is missing")
	case r.Chart == "":
		return errors.New("chart is missing")
	case r.Docs == "":
		return errors.New("docs is missing")
	}
	if err := checkFloor(r.Floor); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(r.Features)) {
		if !slices.ContainsFunc(features, func(f Feature) bool { return f.ID == id }) {
			return fmt.Errorf("feature %q is not in the catalogue", id)
		}
		if o := r.Features[id]; !slices.Contains(knownOffers, o) {
			return fmt.Errorf("feature %s: offer %q is unknown", id, o)
		}
	}
	for _, f := range features {
		if _, ok := r.Features[f.ID]; !ok {
			return fmt.Errorf("feature %s is missing", f.ID)
		}
	}
	return nil
}

// checkRoleOffers checks r's offers against the catalogue merged for a bundle of r's chart: only features of that
// chart are offered, custom recommends none, and the recommended set is closed under requires and free of conflicts.
func checkRoleOffers(r Role, features []Feature) error {
	conflict := conflicting(features)
	for i, f := range features {
		o := r.Features[f.ID]
		// The requirement check below makes the recommended set closed under requires; it must be free of conflicts too.
		for _, g := range features[i+1:] {
			if o.Recommends() && r.Features[g.ID].Recommends() && conflict(f.ID, g.ID) {
				return fmt.Errorf("recommends %s and %s, which conflict", f.ID, g.ID)
			}
		}
		if o == OfferNotOffered {
			continue
		}
		if f.Chart != r.Chart {
			return fmt.Errorf("offers %s of chart %s, want only features of chart %s", f.ID, f.Chart, r.Chart)
		}
		if r.ID == RoleCustom && o.Recommends() {
			return fmt.Errorf("recommends %s; %s must recommend nothing", f.ID, RoleCustom)
		}
		for _, req := range f.Requires {
			switch ro := r.Features[req]; {
			case o.Recommends() && !ro.Recommends():
				return fmt.Errorf("recommends %s but not its requirement %s", f.ID, req)
			case ro == OfferNotOffered:
				return fmt.Errorf("offers %s but not its requirement %s", f.ID, req)
			}
		}
	}
	return nil
}

func checkFloor(f *Floor) error {
	if f == nil {
		return nil
	}
	if !floorMemory.MatchString(f.Memory) {
		return fmt.Errorf("floor.memory %q does not match %s", f.Memory, floorMemory)
	}
	if !floorCPU.MatchString(f.CPU) {
		return fmt.Errorf("floor.cpu %q does not match %s", f.CPU, floorCPU)
	}
	if _, err := semver.StrictNewVersion(f.MeasuredWith); err != nil {
		return fmt.Errorf("floor.measuredWith %q is not semver: %w", f.MeasuredWith, err)
	}
	return nil
}

func checkRoleMatrix(m *RoleMatrix, roles []Role, features []Feature) error {
	if m == nil {
		return nil
	}
	if len(roles) == 0 {
		return errors.New("roleMatrix needs roles")
	}
	for _, c := range slices.Sorted(maps.Keys(m.Components)) {
		id := m.Components[c]
		if !slices.ContainsFunc(features, func(f Feature) bool { return f.ID == id }) {
			return fmt.Errorf("roleMatrix.components[%q]: %q is not in the catalogue", c, id)
		}
	}
	for i, c := range m.Infrastructure {
		if _, ok := m.Components[c]; ok {
			return fmt.Errorf("roleMatrix.infrastructure[%d]: %q is also a component", i, c)
		}
	}
	return nil
}

// checkFeatureRules makes every rule at stage features a toggle of a catalogue feature at one of its render paths,
// once a catalogue exists.
func checkFeatureRules(rules []CompiledRule, features []Feature) error {
	if len(features) == 0 {
		return nil
	}
	for i, r := range rules {
		if r.Stage != StageFeatures {
			continue
		}
		id, ok := strings.CutSuffix(r.Answer, ToggleSuffix)
		j := slices.IndexFunc(features, func(f Feature) bool { return f.ID == id })
		if !ok || j < 0 {
			return fmt.Errorf("recognize[%d]: answer %q is not <catalogue id>%s", i, r.Answer, ToggleSuffix)
		}
		if r.Kind != KindToggle {
			return fmt.Errorf("recognize[%d]: kind %s at stage %s, want %s", i, r.Kind, StageFeatures, KindToggle)
		}
		// A generated file must reload to the state that rendered it.
		if !slices.ContainsFunc(features[j].Renders, func(x Render) bool { p, _ := roundtrip.ParsePath(x.Path); return slices.Equal(p, r.Path) }) {
			return fmt.Errorf("recognize[%d]: path %s is not a render path of feature %s", i, r.Path, id)
		}
	}
	return nil
}

// checkCharts runs the checks that need every bundle: a role's or feature's chart is shipped, and against its chart's
// bundle (its own, else that chart's Latest) a feature's keys start with a top-level key, its needs are dependencies
// and its renders collide with no foundation target.
func checkCharts(bundles []Bundle) error {
	latest := map[string]Bundle{}
	for _, b := range bundles {
		if b.Latest {
			latest[b.Chart] = b
		}
	}
	for _, b := range bundles {
		file := path.Join(b.Version, bundleName)
		for i, r := range b.Roles {
			if _, ok := latest[r.Chart]; !ok {
				return fmt.Errorf("%s: roles[%d] (%s): chart %q has no shipped bundle", file, i, r.ID, r.Chart)
			}
		}
		owners := renderOwners(b.Features)
		for i, f := range b.Features {
			ref, ok := latest[f.Chart]
			if !ok {
				return fmt.Errorf("%s: features[%d] (%s): chart %q has no shipped bundle", file, i, f.ID, f.Chart)
			}
			if f.Chart == b.Chart {
				ref = b
			}
			if err := checkKeyRoots(f.Keys, ref); err != nil {
				return fmt.Errorf("%s: features[%d] (%s): %w", file, i, f.ID, err)
			}
			for j, id := range f.Needs {
				if _, ok := ref.Dependency(id); !ok {
					return fmt.Errorf("%s: features[%d] (%s): needs[%d]: %q is no infrastructure dependency of %s %s",
						file, i, f.ID, j, id, ref.Chart, ref.Version)
				}
			}
			if err := checkRenderCollisions(f, owners, ref); err != nil {
				return fmt.Errorf("%s: features[%d] (%s): %w", file, i, f.ID, err)
			}
		}
	}
	if err := checkBodyIDs(bundles); err != nil {
		return err
	}
	return checkMergedRoles(bundles)
}

// hasBodies reports whether b's features are bodies: b has none of its own roles while another bundle declares some.
func hasBodies(b Bundle, bundles []Bundle) bool {
	return len(b.Roles) == 0 && len(b.Features) > 0 && slices.ContainsFunc(bundles, func(o Bundle) bool { return len(o.Roles) > 0 })
}

// checkBodyIDs refuses a body that names no feature of its chart's catalogue, or relates to an id outside it.
func checkBodyIDs(bundles []Bundle) error {
	for _, b := range bundles {
		if !hasBodies(b, bundles) {
			continue
		}
		file := path.Join(b.Version, bundleName)
		// hasBodies has found a bundle with roles, so there is a catalogue.
		cat, _ := catalogueOf(bundles, b.Chart, b.Version)
		known := func(id string) bool {
			return slices.ContainsFunc(cat.Features, func(f Feature) bool { return f.ID == id })
		}
		for i, f := range b.Features {
			if !known(f.ID) {
				return fmt.Errorf("%s: features[%d] (%s): names no feature of the catalogue %s %s", file, i, f.ID, cat.Chart, cat.Version)
			}
			if err := checkRelations(f, known); err != nil {
				return fmt.Errorf("%s: features[%d] (%s): %w", file, i, f.ID, err)
			}
		}
	}
	return nil
}

// checkMergedRoles checks every role's offers against its catalogue as each bundle of the role's chart merges it,
// and that every merged catalogue stays satisfiable (ADR 0048).
func checkMergedRoles(bundles []Bundle) error {
	for _, c := range bundles {
		if len(c.Roles) == 0 {
			continue
		}
		for _, b := range bundles {
			merged, note := c, ""
			if hasBodies(b, bundles) {
				merged, note = withBodies(c, b), fmt.Sprintf(" (with the bodies of %s %s)", b.Chart, b.Version)
				if err := checkSatisfiable(merged.Features); err != nil {
					return fmt.Errorf("%s: %w%s", path.Join(b.Version, bundleName), err, note)
				}
			}
			for i, r := range c.Roles {
				if r.Chart != b.Chart {
					continue
				}
				if err := checkRoleOffers(r, merged.Features); err != nil {
					return fmt.Errorf("%s: roles[%d] (%s): %w%s", path.Join(c.Version, bundleName), i, r.ID, err, note)
				}
			}
		}
	}
	return nil
}

// renderOwners maps a chart and a render path, as "<chart> <path>", to the ids of the features rendering it.
func renderOwners(features []Feature) map[string][]string {
	owners := map[string][]string{}
	for _, f := range features {
		for _, r := range f.Renders {
			// checkRenders has parsed every path already.
			p, _ := roundtrip.ParsePath(r.Path)
			key := f.Chart + " " + p.String()
			owners[key] = append(owners[key], f.ID)
		}
	}
	return owners
}

// checkRenderCollisions refuses a render path of f that overlaps a foundation target of ref, unless the target sits
// at that exact path and is gated on an infrastructure mode that excludes an owner of it or whose dependency lists one
// (ADR 0042).
func checkRenderCollisions(f Feature, owners map[string][]string, ref Bundle) error {
	for i, r := range f.Renders {
		// checkRenders has parsed every path already.
		p, _ := roundtrip.ParsePath(r.Path)
		ids := owners[f.Chart+" "+p.String()]
		for _, fd := range ref.foundations {
			for _, t := range fd.Targets {
				exact := slices.Equal(p, t.Path)
				if !exact && !isUnder(p, t.Path) && !isUnder(t.Path, p) {
					continue
				}
				// A mode target wins only at the render path itself; a nested overlap would mix a scalar and a map.
				if !exact || !modeOwnsPath(ref, t, ids) {
					return fmt.Errorf("renders[%d]: %q collides with a target of foundation %s at %s", i, r.Path, fd.ID, t.Path)
				}
			}
		}
	}
	return nil
}

// modeOwnsPath reports whether t is gated on a mode that excludes one of features, or whose dependency lists one:
// the mode then decides the path, and the feature render steps back.
func modeOwnsPath(b Bundle, t CompiledTarget, features []string) bool {
	for _, c := range t.When {
		for _, d := range b.Infrastructure {
			if c.ID != InfraModeID(d.ID) {
				continue
			}
			m, ok := d.Mode(c.Equals)
			if !ok {
				continue
			}
			if slices.ContainsFunc(features, func(id string) bool {
				return slices.Contains(m.Excluded, id) || slices.Contains(d.Features, id)
			}) {
				return true
			}
		}
	}
	return false
}

// checkKeyRoots refuses a key whose first segment is not in ref's topLevelKeys, unless none are listed.
func checkKeyRoots(keys []string, ref Bundle) error {
	if len(ref.TopLevelKeys) == 0 {
		return nil
	}
	for i, k := range keys {
		// checkKeys has parsed every key already.
		p, _ := roundtrip.ParsePath(k)
		if root, _ := p[0].Key(); !slices.Contains(ref.TopLevelKeys, root) {
			return fmt.Errorf("keys[%d]: %q is not in topLevelKeys of %s %s", i, root, ref.Chart, ref.Version)
		}
	}
	return nil
}
