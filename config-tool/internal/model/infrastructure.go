package model

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// InfraIDPrefix starts the id of every synthetic foundation the infrastructure list compiles into (ADR 0036).
	InfraIDPrefix = "infra."
	// ModeQuestion is the reserved local id of a dependency's mode: its answer is infra.<dependency>.mode.
	ModeQuestion = "mode"
)

// Mode ids, the only three a dependency may offer.
const (
	ModeBundled  = "bundled"
	ModeCluster  = "cluster"
	ModeExternal = "external"
)

// tlsSecretNameKey is the key below an ingress block that holds its TLS Secret name.
const tlsSecretNameKey = "tls[0].secretName"

var knownModes = []string{ModeBundled, ModeCluster, ModeExternal}

// Dependency is one Stage 4 dependency as declared in a bundle's infrastructure list.
type Dependency struct {
	// ID is one id segment (certManager); it keys the profile's infrastructure map.
	ID    string `yaml:"id"`
	Title string `yaml:"title"`
	Help  string `yaml:"help"`
	Doc   string `yaml:"doc"`
	// ClusterWide marks a dependency a cluster runs once; its bundled mode must then carry Warning and Doc.
	ClusterWide bool `yaml:"clusterWide"`
	// Features gate the dependency's display and, with a role, its render; its questions inherit them.
	Features []string `yaml:"features"`
	// Components are the rows the perComponent questions of a mode are asked for.
	Components []Component `yaml:"components"`
	Modes      []Mode      `yaml:"modes"`
	// Detect, when set, lets a cluster scan pre-select the mode.
	Detect *Detect `yaml:"detect"`
	// Install, on a cluster-wide dependency with a cluster mode, is the upstream chart that installs it once.
	Install *InstallSpec `yaml:"install"`
	// ChartDefault, when set, is the mode the chart runs while the user chose none (ADR 0041).
	ChartDefault *ChartDefault `yaml:"chartDefault"`
	// ImpliedBy, when set, is the mode d runs in while its mode is unset and one of the features deploying it is on.
	ImpliedBy *ImpliedBy `yaml:"impliedBy"`
	// SwitchNote names what else a release loses when it switches its bundled to cluster, as a clause; display only.
	SwitchNote string `yaml:"switchNote"`
}

// ChartDefault is the mode a chart deploys by default: it holds while the mode is unset and Switch is not false.
type ChartDefault struct {
	Mode string `yaml:"mode"`
	// Switch is one of the dependency's owner switches, a const true target of Mode.
	Switch string `yaml:"switch"`
}

// ImpliedBy is the mode a dependency runs in because one of Features, which need it, deploys it through its renders.
type ImpliedBy struct {
	Mode     string   `yaml:"mode"`
	Features []string `yaml:"features"`
}

// Mode is one way to meet a dependency; its targets render only while it is the chosen mode.
type Mode struct {
	ID      string `yaml:"id"`
	Label   string `yaml:"label"`
	Note    string `yaml:"note"`
	Warning string `yaml:"warning"`
	Doc     string `yaml:"doc"`
	// Development marks a mode suitable for development only; ProductionDoc then links the production setup.
	Development   bool         `yaml:"development"`
	ProductionDoc string       `yaml:"productionDoc"`
	Targets       []ModeTarget `yaml:"targets"`
	Questions     []Question   `yaml:"questions"`
	// PerIngress targets are written below every ingresses row, their keys relative to the row's path.
	PerIngress []IngressTarget `yaml:"perIngress"`
	// PerIngressQuestion is asked once per ingresses row, as <id>.<ingress id>.
	PerIngressQuestion *IngressQuestion `yaml:"perIngressQuestion"`
	// PerComponent questions are asked once per components row that lists them, as <id>.<component id>; only one
	// mode of a dependency may declare them.
	PerComponent []Question `yaml:"perComponent"`
	// Requirements apply only while the mode is chosen.
	Requirements []Requirement `yaml:"requirements"`
	// Excludes are the feature ids the chosen mode forces off and stops offering (ADR 0040).
	Excludes []string `yaml:"excludes"`
	// Omits are the Stage 3 foundation ids whose items the chosen mode drops, for a component no feature owns.
	Omits []string `yaml:"omits"`
	// Excluded is Excludes closed over the catalogue's requires, in catalogue order; set by the compiler.
	Excluded []string `yaml:"-"`
}

// Question is one question of a mode, compiled into the foundation infra.<dependency>.<id>.
type Question struct {
	// ID is one id segment, unique across the dependency's modes; mode is reserved.
	ID      string         `yaml:"id"`
	Type    FoundationType `yaml:"type"`
	Label   string         `yaml:"label"`
	Help    string         `yaml:"help"`
	Doc     string         `yaml:"doc"`
	Options []Option       `yaml:"options"`
	// Default is a template as on a foundation, or a constant, since the mode gates every target of the answer.
	Default string `yaml:"default"`
	// Defaults, on a perComponent question only, are tried in order before the row's default and Default.
	Defaults []GatedDefault `yaml:"defaults"`
	// Features gate the question's display and, with a role, its render; it also inherits its dependency's and its row's.
	Features []string `yaml:"features"`
	// Requirement, on a perComponent secretName question only, is listed per row with the row's secretKeys and
	// purpose while the mode is chosen and the answer resolves; the answer is its name.
	Requirement *Requirement `yaml:"requirement"`
	// When asks the question, and renders its targets, only while another question of the mode has a value.
	When *QuestionWhen `yaml:"when"`
	// ReadOnly shows the derived value without letting the user change it.
	ReadOnly bool     `yaml:"readOnly"`
	Targets  []Target `yaml:"targets"`
}

// QuestionWhen holds while the mode's question Question resolves to Equals.
type QuestionWhen struct {
	Question string `yaml:"question"`
	Equals   string `yaml:"equals"`
}

// GatedDefault applies Value while the mode's question When.Question resolves to When.Equals.
type GatedDefault struct {
	When  QuestionWhen `yaml:"when"`
	Value string       `yaml:"value"`
}

// Component is one row of a dependency's components table: it is asked the perComponent questions it lists and
// writes Targets over its expanded answers.
type Component struct {
	ID       string   `yaml:"id"`
	Label    string   `yaml:"label"`
	Note     string   `yaml:"note"`
	Features []string `yaml:"features"`
	// Questions are the ids of the perComponent questions the row asks.
	Questions []string `yaml:"questions"`
	// Defaults maps a question id to the row's default, tried after the question's gated defaults.
	Defaults map[string]string `yaml:"defaults"`
	// FixedDefaults are question ids whose gated defaults the row skips, so its own default always applies.
	FixedDefaults []string `yaml:"fixedDefaults"`
	// SecretKeys and Purpose complete the perComponent requirement for the row.
	SecretKeys []string `yaml:"secretKeys"`
	Purpose    string   `yaml:"purpose"`
	// Targets render while the mode with the perComponent questions is chosen; they read only the row's own
	// answers and its dependency's.
	Targets []Target `yaml:"targets"`
}

// ModeTarget is a mode's target; Features gate it beyond its dependency's, for a key only those features use.
type ModeTarget struct {
	Target   `yaml:",inline"`
	Features []string `yaml:"features"`
}

// IngressTarget is a target below every ingress block; Key is relative to the row's path.
type IngressTarget struct {
	Key  string `yaml:"key"`
	Fn   Fn     `yaml:"fn"`
	Args []any  `yaml:"args"`
	Sep  string `yaml:"sep"`
}

// IngressQuestion is a question asked per ingresses row, whose answer is copied to Key below the row's path.
type IngressQuestion struct {
	ID    string         `yaml:"id"`
	Type  FoundationType `yaml:"type"`
	Label string         `yaml:"label"`
	Help  string         `yaml:"help"`
	Doc   string         `yaml:"doc"`
	Key   string         `yaml:"key"`
	// Replaces writes over the unconditional foundation target at Key, whose value becomes the default.
	Replaces bool `yaml:"replaces"`
	// Requirement is listed once per row while the mode is chosen and the row's owner resolves; it has no name of
	// its own, the answer is the name.
	Requirement *Requirement `yaml:"requirement"`
}

// Ingress is one ingress whose TLS the tool owns: Path is its block, Owner the foundation that writes
// <Path>.tls[0].secretName.
type Ingress struct {
	ID    string `yaml:"id"`
	Label string `yaml:"label"`
	Path  string `yaml:"path"`
	Owner string `yaml:"owner"`
}

// Dependencies returns the infrastructure dependencies in bundle order.
func (b Bundle) Dependencies() []Dependency {
	return slices.Clone(b.Infrastructure)
}

// Dependency returns the dependency id; false when the bundle does not declare it.
func (b Bundle) Dependency(id string) (Dependency, bool) {
	i := slices.IndexFunc(b.Infrastructure, func(d Dependency) bool { return d.ID == id })
	if i < 0 {
		return Dependency{}, false
	}
	return b.Infrastructure[i], true
}

// Mode returns the mode id of d; false when d does not offer it.
func (d Dependency) Mode(id string) (Mode, bool) {
	i := slices.IndexFunc(d.Modes, func(m Mode) bool { return m.ID == id })
	if i < 0 {
		return Mode{}, false
	}
	return d.Modes[i], true
}

// OwnerSwitches lists the paths d's bundled mode writes const true and its cluster mode const false, in target order:
// the switches that install the dependency with the release (ADR 0041). Nil when d lacks either mode.
func (d Dependency) OwnerSwitches() []roundtrip.Path {
	bundled, okB := d.Mode(ModeBundled)
	cluster, okC := d.Mode(ModeCluster)
	if !okB || !okC {
		return nil
	}
	off := constPaths(cluster, false)
	var out []roundtrip.Path
	for _, p := range constPaths(bundled, true) {
		if slices.ContainsFunc(off, func(o roundtrip.Path) bool { return o.String() == p.String() }) {
			out = append(out, p)
		}
	}
	return out
}

// constPaths lists the paths of m's plain targets that write the bool v; paths that do not parse are skipped, since
// the compiler refuses them.
func constPaths(m Mode, v bool) []roundtrip.Path {
	var out []roundtrip.Path
	for _, t := range m.Targets {
		if t.Fn != FnConst || t.Element != nil || t.Each != "" || len(t.Args) != 1 || t.Args[0] != v {
			continue
		}
		if p, err := roundtrip.ParsePath(t.Path); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// checkOwnership refuses a cluster-wide dependency with bundled and cluster modes but no owner switch, and a
// chartDefault whose mode d lacks or whose switch is no owner switch written const true by that mode.
func checkOwnership(d Dependency) error {
	_, okB := d.Mode(ModeBundled)
	_, okC := d.Mode(ModeCluster)
	if d.ClusterWide && okB && okC && len(d.OwnerSwitches()) == 0 {
		return fmt.Errorf("the dependency is cluster-wide, so its %s mode needs a const true target its %s mode writes const false",
			ModeBundled, ModeCluster)
	}
	cd := d.ChartDefault
	if cd == nil {
		return nil
	}
	m, ok := d.Mode(cd.Mode)
	if !ok {
		return fmt.Errorf("chartDefault: mode %q is not a mode of the dependency", cd.Mode)
	}
	sw, err := roundtrip.ParsePath(cd.Switch)
	if err != nil {
		return fmt.Errorf("chartDefault: switch: %w", err)
	}
	same := func(p roundtrip.Path) bool { return p.String() == sw.String() }
	switch {
	case !slices.ContainsFunc(constPaths(m, true), same):
		return fmt.Errorf("chartDefault: switch %s is no const true target of mode %s", cd.Switch, cd.Mode)
	case !slices.ContainsFunc(d.OwnerSwitches(), same):
		return fmt.Errorf("chartDefault: switch %s is no owner switch of the dependency", cd.Switch)
	}
	return nil
}

// checkImpliedBy refuses an impliedBy on a cluster-wide dependency, with a mode d lacks, without features, with a
// feature that is unknown or does not need d, or whose mode writes const false where one of its features renders true.
func checkImpliedBy(d Dependency, catalogue []Feature) error {
	ib := d.ImpliedBy
	if ib == nil {
		return nil
	}
	m, ok := d.Mode(ib.Mode)
	switch {
	case d.ClusterWide:
		return errors.New("impliedBy: a cluster-wide dependency is judged by its owner switches, not by features")
	case !ok:
		return fmt.Errorf("impliedBy: mode %q is not a mode of the dependency", ib.Mode)
	case len(ib.Features) == 0:
		return errors.New("impliedBy: features is missing")
	}
	off := constPaths(m, false)
	for _, id := range ib.Features {
		i := slices.IndexFunc(catalogue, func(f Feature) bool { return f.ID == id })
		if i < 0 || !slices.Contains(catalogue[i].Needs, d.ID) {
			return fmt.Errorf("impliedBy: feature %q is unknown or does not need %s", id, d.ID)
		}
		for _, r := range catalogue[i].Renders {
			rp, err := roundtrip.ParsePath(r.Path)
			if err != nil || r.Value != true {
				continue
			}
			if slices.ContainsFunc(off, func(o roundtrip.Path) bool { return o.String() == rp.String() }) {
				return fmt.Errorf("impliedBy: mode %s writes %s false, which feature %s renders true", ib.Mode, r.Path, id)
			}
		}
	}
	return nil
}

// rowLabel labels a question expanded for one ingress or component row.
func rowLabel(question, row string) string {
	return question + " (" + row + ")"
}

// InfraModeID is the synthetic answer id of dependency dep's mode.
func InfraModeID(dep string) string {
	return InfraIDPrefix + dep + idSeparator + ModeQuestion
}

// InfraQuestionID is the synthetic answer id of the local question id of dependency dep.
func InfraQuestionID(dep, question string) string {
	return InfraIDPrefix + dep + idSeparator + question
}

// IngressQuestionID is the local id a per-ingress question expands to for ingress row ingress.
func IngressQuestionID(question, ingress string) string {
	return question + idSeparator + ingress
}

// InfraComponentQuestionID is the synthetic answer id of perComponent question question of dependency dep for row.
func InfraComponentQuestionID(dep, question, row string) string {
	return InfraQuestionID(dep, IngressQuestionID(question, row))
}

// Excluded maps every feature the chosen modes exclude to the dependency excluding it, the first in bundle order;
// modes maps a dependency id to its chosen mode.
func (b Bundle) Excluded(modes map[string]string) map[string]string {
	out := map[string]string{}
	for _, d := range b.Infrastructure {
		m, ok := d.Mode(modes[d.ID])
		if !ok {
			continue
		}
		for _, f := range m.Excluded {
			if _, seen := out[f]; !seen {
				out[f] = d.ID
			}
		}
	}
	return out
}

// Omitted maps every Stage 3 foundation the chosen modes omit to the dependency omitting it, the first in bundle
// order; modes maps a dependency id to its chosen mode.
func (b Bundle) Omitted(modes map[string]string) map[string]string {
	out := map[string]string{}
	for _, d := range b.Infrastructure {
		m, ok := d.Mode(modes[d.ID])
		if !ok {
			continue
		}
		for _, id := range m.Omits {
			if _, seen := out[id]; !seen {
				out[id] = d.ID
			}
		}
	}
	return out
}

// DependencyGated reports whether dependency dep is hidden: one of its features is off or excluded by another
// dependency. A feature its own chosen mode excludes does not count, so the user can switch that mode back.
func (b Bundle) DependencyGated(dep string, modes map[string]string, on func(string) bool) bool {
	d, ok := b.Dependency(dep)
	if !ok {
		return false
	}
	var own []string
	if m, ok := d.Mode(modes[dep]); ok {
		own = m.Excluded
	}
	excluded := b.Excluded(modes)
	return slices.ContainsFunc(d.Features, func(f string) bool {
		if slices.Contains(own, f) {
			return false
		}
		_, byOther := excluded[f]
		return byOther || !on(f)
	})
}

// IsInfraID reports whether id is, or lies under, the reserved infra namespace of the synthetic foundations.
func IsInfraID(id string) bool {
	return id == strings.TrimSuffix(InfraIDPrefix, idSeparator) || strings.HasPrefix(id, InfraIDPrefix)
}

// infraRequirement is a requirement of a mode, compiled once every synthetic foundation it may name exists.
type infraRequirement struct {
	where    string
	r        Requirement
	requires []string
	features []string
}

// ingressRow is a validated ingresses row.
type ingressRow struct {
	Ingress
	// requires gates every target below the row: the owner target's refs and requires, plus the owner itself,
	// since a ref-less const owner target would otherwise leave them ungated.
	requires []string
	// features are the owner foundation's, so what a row writes is gated like the host it serves.
	features []string
}

// compileInfrastructure compiles the infrastructure list and the ingresses table into synthetic foundations and
// re-checks them together with the declared ones, which must stay out of the infra namespace.
func compileInfrastructure(b *Bundle) error {
	for i, f := range b.Foundations {
		if IsInfraID(f.ID) {
			return fmt.Errorf("foundations[%d]: id %q lies under %s, which only the infrastructure list compiles", i, f.ID, InfraIDPrefix)
		}
	}
	if len(b.Infrastructure) == 0 && len(b.Ingresses) == 0 {
		return checkElements(b.foundations, b.lists)
	}
	rows, err := compileIngresses(b.Ingresses, b.foundations, b.TopLevelKeys)
	if err != nil {
		return err
	}
	var synthetic []CompiledFoundation
	var pending []infraRequirement
	for i, d := range b.Infrastructure {
		if j := slices.IndexFunc(b.Infrastructure[:i], func(o Dependency) bool { return o.ID == d.ID }); j >= 0 {
			return fmt.Errorf("infrastructure[%d]: id %q is already declared by infrastructure[%d]", i, d.ID, j)
		}
		if err := compileModeScopes(b.Infrastructure[i].Modes, b.Features, b.Chart, b.foundations); err != nil {
			return fmt.Errorf("infrastructure[%d] (%s): %w", i, d.ID, err)
		}
		if err := checkImpliedBy(d, b.Features); err != nil {
			return fmt.Errorf("infrastructure[%d] (%s): %w", i, d.ID, err)
		}
		fs, rs, err := compileDependency(b.Infrastructure[i], rows, b.foundations, b.TopLevelKeys)
		if err != nil {
			return fmt.Errorf("infrastructure[%d] (%s): %w", i, d.ID, err)
		}
		synthetic = append(synthetic, fs...)
		for j := range rs {
			rs[j].where = fmt.Sprintf("infrastructure[%d] (%s): %s", i, d.ID, rs[j].where)
		}
		pending = append(pending, rs...)
	}
	all := slices.Concat(b.foundations, synthetic)
	for _, check := range []func([]CompiledFoundation) error{checkIDNesting, checkRefs, checkTargetPaths} {
		if err := check(all); err != nil {
			return err
		}
	}
	// Here, not with the declared foundations: a row's element may be the only one that writes a list.
	if err := checkElements(all, b.lists); err != nil {
		return err
	}
	order, err := topoOrder(all)
	if err != nil {
		return err
	}
	for i, p := range pending {
		c, err := compileRequirement(i, p.r, all)
		if err != nil {
			return fmt.Errorf("%s: %w", p.where, err)
		}
		c.Requires, c.Features = p.requires, p.features
		b.requirements = append(b.requirements, c)
	}
	b.foundations, b.order = all, order
	return nil
}

// compileIngresses validates the ingresses table: each owner writes <path>.tls[0].secretName unconditionally and,
// once the table is declared, every such target of a declared foundation has its row.
func compileIngresses(ingresses []Ingress, fs []CompiledFoundation, topLevelKeys []string) ([]ingressRow, error) {
	suffix, err := roundtrip.ParsePath(tlsSecretNameKey)
	if err != nil {
		return nil, err
	}
	rows := make([]ingressRow, len(ingresses))
	paths := make([]roundtrip.Path, len(ingresses))
	for i, in := range ingresses {
		p, err := roundtrip.ParsePath(in.Path)
		switch {
		case !idSegment.MatchString(in.ID):
			return nil, fmt.Errorf("ingresses[%d]: id %q is not a letter or '_' followed by letters, digits and '_'", i, in.ID)
		case slices.ContainsFunc(ingresses[:i], func(o Ingress) bool { return o.ID == in.ID }):
			return nil, fmt.Errorf("ingresses[%d]: id %q is already declared", i, in.ID)
		case in.Label == "":
			return nil, fmt.Errorf("ingresses[%d] (%s): label is missing", i, in.ID)
		case err != nil:
			return nil, fmt.Errorf("ingresses[%d] (%s): path: %w", i, in.ID, err)
		case len(p) == 0:
			return nil, fmt.Errorf("ingresses[%d] (%s): path is missing", i, in.ID)
		}
		if k, ok := p[0].Key(); !ok || !slices.Contains(topLevelKeys, k) {
			return nil, fmt.Errorf("ingresses[%d] (%s): path %q: root is not in topLevelKeys", i, in.ID, in.Path)
		}
		if slices.ContainsFunc(paths[:i], func(o roundtrip.Path) bool { return slices.Equal(o, p) }) {
			return nil, fmt.Errorf("ingresses[%d] (%s): path %q is already listed", i, in.ID, in.Path)
		}
		paths[i] = p
		secret := slices.Concat(p, suffix)
		o := slices.IndexFunc(fs, func(f CompiledFoundation) bool { return f.ID == in.Owner })
		if o < 0 {
			return nil, fmt.Errorf("ingresses[%d] (%s): owner %q is no declared foundation", i, in.ID, in.Owner)
		}
		t := slices.IndexFunc(fs[o].Targets, func(t CompiledTarget) bool { return t.unconditional() && slices.Equal(t.Path, secret) })
		if t < 0 {
			return nil, fmt.Errorf("ingresses[%d] (%s): owner %s has no unconditional target %s", i, in.ID, in.Owner, secret)
		}
		gate := map[string]bool{in.Owner: true}
		for _, id := range slices.Concat(fs[o].Targets[t].Refs, fs[o].Targets[t].Requires) {
			gate[id] = true
		}
		rows[i] = ingressRow{Ingress: in, requires: sortedSet(gate), features: fs[o].Features}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	for i, f := range fs {
		for j, t := range f.Targets {
			if len(t.Path) < len(suffix) || !slices.Equal(t.Path[len(t.Path)-len(suffix):], suffix) {
				continue
			}
			block := t.Path[:len(t.Path)-len(suffix)]
			listed := false
			for k, r := range rows {
				listed = listed || (r.Owner == f.ID && slices.Equal(paths[k], block))
			}
			if !listed {
				return nil, fmt.Errorf("foundations[%d] (%s): targets[%d]: %s is a TLS Secret name no ingresses row lists", i, f.ID, j, t.Path)
			}
		}
	}
	return rows, nil
}

// compileDependency compiles d into its mode foundation and one foundation per question, expanding the per-ingress
// targets and question over rows, and returns its requirements, gated on their mode, to compile once all ids exist;
// fs are the declared foundations, compiled.
func compileDependency(d Dependency, rows []ingressRow, fs []CompiledFoundation, topLevelKeys []string) ([]CompiledFoundation, []infraRequirement, error) {
	switch {
	case !idSegment.MatchString(d.ID):
		return nil, nil, fmt.Errorf("id %q is not a letter or '_' followed by letters, digits and '_'", d.ID)
	case d.Title == "":
		return nil, nil, fmt.Errorf("title is missing")
	case len(d.Modes) == 0:
		return nil, nil, fmt.Errorf("modes is empty")
	}
	if err := checkOptionalDoc("doc", d.Doc); err != nil {
		return nil, nil, err
	}
	options := make([]Option, len(d.Modes))
	for i, m := range d.Modes {
		if err := checkMode(d, i); err != nil {
			return nil, nil, fmt.Errorf("modes[%d] (%s): %w", i, m.ID, err)
		}
		options[i] = Option{Value: m.ID, Label: m.Label, Note: m.Note}
	}
	if err := checkDetect(d); err != nil {
		return nil, nil, fmt.Errorf("detect: %w", err)
	}
	if err := checkInstall(d); err != nil {
		return nil, nil, fmt.Errorf("install: %w", err)
	}
	if err := checkOwnership(d); err != nil {
		return nil, nil, err
	}
	modeID := InfraModeID(d.ID)
	mode, err := compileFoundation(Foundation{ID: modeID, Stage: StageInfrastructure, Type: TypeChoice, Label: d.Title, Options: options}, topLevelKeys)
	if err != nil {
		return nil, nil, err
	}
	mode.Group, mode.Features = "", mergeFeatures(d.Features)
	// seen maps every local question id, per-ingress ones expanded, to where it is declared.
	seen := map[string]string{}
	var questions []CompiledFoundation
	var requirements []infraRequirement
	for i, m := range d.Modes {
		where := fmt.Sprintf("modes[%d] (%s)", i, m.ID)
		when := []TargetCondition{{ID: modeID, Equals: m.ID}}
		own := withoutExcluded(m, d.Features)
		for j, r := range m.Requirements {
			r.When = slices.Concat(when, r.When)
			requirements = append(requirements, infraRequirement{where: fmt.Sprintf("%s: requirements[%d]", where, j), r: r, features: own})
		}
		for j, t := range m.Targets {
			ct, err := compileInfraTarget(modeID, t.Target, when, topLevelKeys)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: targets[%d]: %w", where, j, err)
			}
			ct.Features = mergeFeatures(own, t.Features)
			mode.Targets = append(mode.Targets, ct)
		}
		if (len(m.PerIngress) > 0 || m.PerIngressQuestion != nil) && len(rows) == 0 {
			return nil, nil, fmt.Errorf("%s: perIngress and perIngressQuestion need the ingresses table", where)
		}
		for j, pt := range m.PerIngress {
			for _, r := range rows {
				t := Target{Path: r.Path + idSeparator + pt.Key, Fn: pt.Fn, Args: pt.Args, Sep: pt.Sep, Requires: r.requires}
				ct, err := compileInfraTarget(modeID, t, when, topLevelKeys)
				if err != nil {
					return nil, nil, fmt.Errorf("%s: perIngress[%d] (%s): %w", where, j, r.ID, err)
				}
				ct.Features = withoutExcluded(m, mergeFeatures(d.Features, r.features))
				mode.Targets = append(mode.Targets, ct)
			}
		}
		for j, q := range m.Questions {
			qw := fmt.Sprintf("%s: questions[%d] (%s)", where, j, q.ID)
			if err := checkQuestionID(q.ID, seen); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", qw, err)
			}
			seen[q.ID] = qw
			if len(q.Defaults) > 0 || q.Requirement != nil {
				return nil, nil, fmt.Errorf("%s: defaults and requirement are only allowed on a perComponent question", qw)
			}
			q.Features = withoutExcluded(m, mergeFeatures(d.Features, q.Features))
			c, err := compileQuestion(d.ID, m, q, plainDefault(q), when, topLevelKeys)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", qw, err)
			}
			questions = append(questions, c)
		}
	}
	// Per-ingress questions come last, so a plain question of a later mode is already in seen.
	for i, m := range d.Modes {
		q := m.PerIngressQuestion
		if q == nil {
			continue
		}
		qw := fmt.Sprintf("modes[%d] (%s): perIngressQuestion (%s)", i, m.ID, q.ID)
		if other, ok := seen[q.ID]; ok {
			return nil, nil, fmt.Errorf("%s shares its id with %s; it expands to %s.<ingress id>, which nests under it", qw, other, q.ID)
		}
		if err := checkQuestionID(q.ID, seen); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", qw, err)
		}
		for _, r := range rows {
			local := IngressQuestionID(q.ID, r.ID)
			if other, ok := seen[local]; ok {
				return nil, nil, fmt.Errorf("%s: id %q is already declared by %s", qw, local, other)
			}
			seen[local] = qw
			when := []TargetCondition{{ID: modeID, Equals: m.ID}}
			c, err := compileIngressQuestion(d.ID, *q, r, fs, when, topLevelKeys)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %s: %w", qw, r.ID, err)
			}
			c.Features = withoutExcluded(m, mergeFeatures(d.Features, r.features))
			c.Targets[0].Features = c.Features
			questions = append(questions, c)
			if q.Requirement != nil {
				if q.Requirement.Name != "" {
					return nil, nil, fmt.Errorf("%s: requirement: name is the answer, so it is not declared", qw)
				}
				req := *q.Requirement
				req.Name, req.When = "{{ ."+c.ID+" }}", slices.Concat(when, req.When)
				requirements = append(requirements, infraRequirement{where: fmt.Sprintf("%s: %s: requirement", qw, r.ID), r: req, requires: r.requires,
					features: c.Features})
			}
		}
	}
	// Per-component questions come after the per-ingress ones, for the same reason.
	cs, ts, rs, err := compileComponents(d, questions, seen, topLevelKeys)
	if err != nil {
		return nil, nil, err
	}
	mode.Targets = append(mode.Targets, ts...)
	return append(append([]CompiledFoundation{mode}, questions...), cs...), append(requirements, rs...), nil
}

// compileComponents expands the perComponent questions of d over its components rows and compiles the rows'
// targets and requirements, all gated on the one mode that declares perComponent questions; questions are d's other
// questions, compiled.
func compileComponents(d Dependency, questions []CompiledFoundation, seen map[string]string, topLevelKeys []string) ([]CompiledFoundation, []CompiledTarget, []infraRequirement, error) {
	mi := -1
	for i, m := range d.Modes {
		if len(m.PerComponent) == 0 {
			continue
		}
		if mi >= 0 {
			return nil, nil, nil, fmt.Errorf("modes[%d] (%s): perComponent: modes[%d] (%s) already asks per component; only one mode may", i, m.ID, mi, d.Modes[mi].ID)
		}
		mi = i
	}
	switch {
	case mi < 0 && len(d.Components) > 0:
		return nil, nil, nil, fmt.Errorf("components need a mode with perComponent questions")
	case mi < 0:
		return nil, nil, nil, nil
	case len(d.Components) == 0:
		return nil, nil, nil, fmt.Errorf("modes[%d] (%s): perComponent needs the components table", mi, d.Modes[mi].ID)
	}
	m := d.Modes[mi]
	where := fmt.Sprintf("modes[%d] (%s)", mi, m.ID)
	modeID := InfraModeID(d.ID)
	when := []TargetCondition{{ID: modeID, Equals: m.ID}}
	// gated are each question's gated defaults and qws where it is declared, both by question id.
	gated, qws := map[string][]defaultEntry{}, map[string]string{}
	for j, q := range m.PerComponent {
		qw := fmt.Sprintf("%s: perComponent[%d] (%s)", where, j, q.ID)
		if other, ok := seen[q.ID]; ok {
			return nil, nil, nil, fmt.Errorf("%s shares its id with %s; it expands to %s.<component id>, which nests under it", qw, other, q.ID)
		}
		if err := checkQuestionID(q.ID, qws); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", qw, err)
		}
		qws[q.ID] = qw
		if err := checkComponentQuestion(q); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", qw, err)
		}
		for k, g := range q.Defaults {
			c, err := questionWhen(d.ID, m, g.When, "")
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%s: defaults[%d]: when: %w", qw, k, err)
			}
			gated[q.ID] = append(gated[q.ID], defaultEntry{name: fmt.Sprintf("defaults[%d]", k), value: g.Value, when: &Condition{ID: c.ID, Equals: c.Equals}})
		}
	}
	var fs []CompiledFoundation
	var ts []CompiledTarget
	var rs []infraRequirement
	// asked holds the AskedWhen of each question, expanded or not, which gates every row target and requirement that
	// reads it.
	asked := map[string][]TargetCondition{}
	for _, q := range questions {
		asked[q.ID] = q.AskedWhen
	}
	for i, r := range d.Components {
		rw := fmt.Sprintf("components[%d] (%s)", i, r.ID)
		if err := checkComponent(d.Components, i, m.PerComponent, gated); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", rw, err)
		}
		for _, q := range m.PerComponent {
			if !slices.Contains(r.Questions, q.ID) {
				continue
			}
			qw := qws[q.ID]
			local := IngressQuestionID(q.ID, r.ID)
			if other, ok := seen[local]; ok {
				return nil, nil, nil, fmt.Errorf("%s: id %q is already declared by %s", qw, local, other)
			}
			seen[local] = qw
			var entries []defaultEntry
			if !slices.Contains(r.FixedDefaults, q.ID) {
				entries = slices.Clone(gated[q.ID])
			}
			if v, ok := r.Defaults[q.ID]; ok {
				entries = append(entries, defaultEntry{name: "the row's default", value: v})
			}
			entries = append(entries, plainDefault(q)...)
			eq := q
			eq.ID, eq.Features = local, withoutExcluded(m, mergeFeatures(d.Features, r.Features, q.Features))
			c, err := compileQuestion(d.ID, m, eq, entries, when, topLevelKeys)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%s: %s: %w", qw, r.ID, err)
			}
			c.label = rowLabel(q.Label, r.Label)
			fs = append(fs, c)
			asked[c.ID] = c.AskedWhen
			if q.Requirement != nil {
				req := *q.Requirement
				req.Name, req.Keys, req.Purpose = "{{ ."+c.ID+" }}", r.SecretKeys, r.Purpose
				req.When = slices.Concat(c.AskedWhen, req.When)
				rs = append(rs, infraRequirement{where: fmt.Sprintf("%s: %s: requirement", qw, r.ID), r: req, features: c.Features})
			}
		}
		for j, t := range r.Targets {
			ct, err := compileInfraTarget(modeID, t, when, topLevelKeys)
			if err == nil {
				err = checkComponentRefs(d.ID, r, slices.Concat(ct.Refs, ct.Requires))
			}
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%s: targets[%d]: %w", rw, j, err)
			}
			ct.When = gateOnAsked(ct.When, slices.Concat(ct.Refs, ct.Requires), asked)
			ct.Features = withoutExcluded(m, mergeFeatures(d.Features, r.Features))
			ts = append(ts, ct)
		}
	}
	return fs, ts, rs, nil
}

// gateOnAsked appends to when the conditions each answer in ids is asked under, once each and after when's own, so a
// given answer whose question's when fails does not render (render resolves a given answer regardless).
func gateOnAsked(when []TargetCondition, ids []string, asked map[string][]TargetCondition) []TargetCondition {
	for _, id := range ids {
		for _, c := range asked[id] {
			if !slices.Contains(when, c) {
				when = append(when, c)
			}
		}
	}
	return when
}

// checkComponentQuestion validates a perComponent question apart from its id and its gated defaults.
func checkComponentQuestion(q Question) error {
	switch r := q.Requirement; {
	case len(q.Targets) > 0:
		return fmt.Errorf("targets are written by the components rows")
	case r == nil:
	case q.Type != TypeSecretName:
		return fmt.Errorf("requirement: only a %s question names a Secret", TypeSecretName)
	case r.Name != "":
		return fmt.Errorf("requirement: name is the answer, so it is not declared")
	case r.Key != "" || len(r.Keys) > 0 || r.Purpose != "":
		return fmt.Errorf("requirement: key, keys and purpose come from each row's secretKeys and purpose")
	}
	return nil
}

// checkComponent validates row i of rows against the perComponent questions qs; gated holds their gated defaults.
func checkComponent(rows []Component, i int, qs []Question, gated map[string][]defaultEntry) error {
	r := rows[i]
	switch {
	case !idSegment.MatchString(r.ID):
		return fmt.Errorf("id %q is not a letter or '_' followed by letters, digits and '_'", r.ID)
	case slices.ContainsFunc(rows[:i], func(o Component) bool { return o.ID == r.ID }):
		return fmt.Errorf("id %q is already declared", r.ID)
	case r.Label == "":
		return fmt.Errorf("label is missing")
	}
	needsSecret := false
	for j, id := range r.Questions {
		k := slices.IndexFunc(qs, func(q Question) bool { return q.ID == id })
		switch {
		case k < 0:
			return fmt.Errorf("questions[%d]: %q is no perComponent question", j, id)
		case slices.Index(r.Questions, id) < j:
			return fmt.Errorf("questions[%d]: %q is already listed", j, id)
		}
		needsSecret = needsSecret || qs[k].Requirement != nil
	}
	for _, id := range slices.Sorted(maps.Keys(r.Defaults)) {
		if !slices.Contains(r.Questions, id) {
			return fmt.Errorf("defaults: %q is no perComponent question the row asks", id)
		}
	}
	for j, id := range r.FixedDefaults {
		switch _, ok := r.Defaults[id]; {
		case !slices.Contains(r.Questions, id):
			return fmt.Errorf("fixedDefaults[%d]: %q is no perComponent question the row asks", j, id)
		case len(gated[id]) == 0:
			return fmt.Errorf("fixedDefaults[%d]: %s has no gated defaults to skip", j, id)
		case !ok:
			return fmt.Errorf("fixedDefaults[%d]: the row has no default of its own for %s", j, id)
		}
	}
	switch {
	case needsSecret && (len(r.SecretKeys) == 0 || strings.TrimSpace(r.Purpose) == ""):
		return fmt.Errorf("it asks for a Secret, so it needs secretKeys and a purpose")
	case !needsSecret && (len(r.SecretKeys) > 0 || r.Purpose != ""):
		return fmt.Errorf("secretKeys and purpose need a question with a requirement")
	}
	return nil
}

// checkComponentRefs refuses a ref of a row target that is no answer of row r or of dependency dep itself.
func checkComponentRefs(dep string, r Component, refs []string) error {
	for _, ref := range refs {
		local, ok := strings.CutPrefix(ref, InfraQuestionID(dep, ""))
		q, row, expanded := strings.Cut(local, idSeparator)
		if !ok || (expanded && (row != r.ID || !slices.Contains(r.Questions, q))) {
			return fmt.Errorf("%s is not an answer of this row or of its dependency", ref)
		}
	}
	return nil
}

// plainDefault is q's own default as the only, ungated entry; nil without one.
func plainDefault(q Question) []defaultEntry {
	if q.Default == "" {
		return nil
	}
	return []defaultEntry{{name: "default", value: q.Default}}
}

// mergeFeatures concatenates feature lists, keeping the first of each id; nil without any.
func mergeFeatures(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		for _, id := range l {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// withoutExcluded is features without those mode m excludes, so a mode never hides or skips its own items; nil when
// none remain.
func withoutExcluded(m Mode, features []string) []string {
	out := slices.DeleteFunc(slices.Clone(features), func(f string) bool { return slices.Contains(m.Excluded, f) })
	if len(out) == 0 {
		return nil
	}
	return out
}

// checkModeTargetFeatures refuses a feature that is no catalogue feature of chart, a repeated one and one m excludes,
// which would never let the target render. It runs before compiling, where the error can name the declared target.
func checkModeTargetFeatures(m Mode, features []Feature, chart string, ids []string) error {
	for i, id := range ids {
		if err := checkFeatureID(features, chart, id); err != nil {
			return fmt.Errorf("features[%d]: %w", i, err)
		}
		switch {
		case slices.Index(ids, id) < i:
			return fmt.Errorf("features[%d]: %s is already listed", i, id)
		case slices.Contains(m.Excluded, id):
			return fmt.Errorf("features[%d]: %s is excluded by the mode", i, id)
		}
	}
	return nil
}

// compileModeScopes validates each mode's excludes against the catalogue, its omits against the declared
// foundations fs and its targets' features, and sets Excluded to the excludes closed over requires.
func compileModeScopes(modes []Mode, catalogue []Feature, chart string, fs []CompiledFoundation) error {
	for i := range modes {
		m := &modes[i]
		for j, id := range m.Excludes {
			switch {
			case !slices.ContainsFunc(catalogue, func(f Feature) bool { return f.ID == id }):
				return fmt.Errorf("modes[%d] (%s): excludes[%d]: %q is no catalogue feature", i, m.ID, j, id)
			case slices.Index(m.Excludes, id) < j:
				return fmt.Errorf("modes[%d] (%s): excludes[%d]: %q is already listed", i, m.ID, j, id)
			}
		}
		for j, id := range m.Omits {
			switch {
			case IsInfraID(id):
				return fmt.Errorf("modes[%d] (%s): omits[%d]: %q is an infrastructure answer; only a Stage 3 foundation is omitted", i, m.ID, j, id)
			case !slices.ContainsFunc(fs, func(f CompiledFoundation) bool { return f.ID == id }):
				return fmt.Errorf("modes[%d] (%s): omits[%d]: %q is no declared foundation", i, m.ID, j, id)
			case slices.Index(m.Omits, id) < j:
				return fmt.Errorf("modes[%d] (%s): omits[%d]: %q is already listed", i, m.ID, j, id)
			}
		}
		m.Excluded = closeExcludes(m.Excludes, catalogue)
		for j, t := range m.Targets {
			if err := checkModeTargetFeatures(*m, catalogue, chart, t.Features); err != nil {
				return fmt.Errorf("modes[%d] (%s): targets[%d]: %w", i, m.ID, j, err)
			}
		}
	}
	return nil
}

// closeExcludes is excludes plus every catalogue feature that requires one of them, transitively, in catalogue
// order; nil when excludes is empty.
func closeExcludes(excludes []string, catalogue []Feature) []string {
	in := map[string]bool{}
	for _, id := range excludes {
		in[id] = true
	}
	for grew := len(in) > 0; grew; {
		grew = false
		for _, f := range catalogue {
			if !in[f.ID] && slices.ContainsFunc(f.Requires, func(r string) bool { return in[r] }) {
				in[f.ID], grew = true, true
			}
		}
	}
	var out []string
	for _, f := range catalogue {
		if in[f.ID] {
			out = append(out, f.ID)
		}
	}
	return out
}

// checkMode validates mode i of d apart from its targets and questions.
func checkMode(d Dependency, i int) error {
	m := d.Modes[i]
	switch {
	case !slices.Contains(knownModes, m.ID):
		return fmt.Errorf("id %q is not one of %s", m.ID, strings.Join(knownModes, ", "))
	case slices.ContainsFunc(d.Modes[:i], func(o Mode) bool { return o.ID == m.ID }):
		return fmt.Errorf("id %q is already declared", m.ID)
	case m.Label == "":
		return fmt.Errorf("label is missing")
	case d.ClusterWide && m.ID == ModeBundled && (m.Warning == "" || m.Doc == ""):
		return fmt.Errorf("the dependency is cluster-wide, so its %s mode needs a warning and a doc", ModeBundled)
	case m.Development && m.ProductionDoc == "":
		return fmt.Errorf("a development mode needs a productionDoc")
	case !m.Development && m.ProductionDoc != "":
		return fmt.Errorf("productionDoc is only allowed on a development mode")
	}
	if err := checkOptionalDoc("doc", m.Doc); err != nil {
		return err
	}
	return checkOptionalDoc("productionDoc", m.ProductionDoc)
}

// checkQuestionID refuses a local question id that is not one id segment, is the reserved mode, or is in seen.
func checkQuestionID(id string, seen map[string]string) error {
	switch {
	case !idSegment.MatchString(id):
		return fmt.Errorf("id %q is not one segment: a letter or '_' followed by letters, digits and '_'", id)
	case id == ModeQuestion:
		return fmt.Errorf("id %q is reserved for the dependency's mode", id)
	}
	if other, ok := seen[id]; ok {
		return fmt.Errorf("id %q is already declared by %s", id, other)
	}
	return nil
}

// compileQuestion compiles q of mode m of dependency dep with defaults, tried in order; its targets render while
// when and q's own when hold. q.ID is local, a perComponent one expanded.
func compileQuestion(dep string, m Mode, q Question, defaults []defaultEntry, when []TargetCondition, topLevelKeys []string) (CompiledFoundation, error) {
	if err := checkOptionalDoc("doc", q.Doc); err != nil {
		return CompiledFoundation{}, err
	}
	id := InfraQuestionID(dep, q.ID)
	c, err := compileFoundation(Foundation{ID: id, Stage: StageInfrastructure, Type: q.Type, Label: q.Label, Options: q.Options}, topLevelKeys)
	if err != nil {
		return CompiledFoundation{}, err
	}
	c.Group, c.Features = "", q.Features
	if err := c.setDefaults(defaults, true); err != nil {
		return CompiledFoundation{}, err
	}
	if q.ReadOnly && len(defaults) == 0 {
		return CompiledFoundation{}, fmt.Errorf("a readOnly question needs a default")
	}
	if w := q.When; w != nil {
		cond, err := questionWhen(dep, m, *w, q.ID)
		if err != nil {
			return CompiledFoundation{}, fmt.Errorf("when: %w", err)
		}
		when = append(slices.Clone(when), cond)
	}
	c.askedWhen(when)
	for i, t := range q.Targets {
		ct, err := compileInfraTarget(id, t, when, topLevelKeys)
		if err != nil {
			return CompiledFoundation{}, fmt.Errorf("targets[%d]: %w", i, err)
		}
		ct.Features = c.Features
		c.Targets = append(c.Targets, ct)
	}
	return c, nil
}

// questionWhen compiles w, a condition on question w.Question of mode m of dependency dep, for the question self.
func questionWhen(dep string, m Mode, w QuestionWhen, self string) (TargetCondition, error) {
	k := slices.IndexFunc(m.Questions, func(o Question) bool { return o.ID == w.Question })
	switch {
	case k < 0:
		return TargetCondition{}, fmt.Errorf("%q is no question of mode %s", w.Question, m.ID)
	case w.Question == self:
		return TargetCondition{}, fmt.Errorf("a question cannot depend on itself")
	case w.Equals == "":
		return TargetCondition{}, fmt.Errorf("equals is missing")
	case m.Questions[k].When != nil:
		return TargetCondition{}, fmt.Errorf("%s has a when of its own; conditions do not chain", w.Question)
	case !m.Questions[k].Type.IsString():
		return TargetCondition{}, fmt.Errorf("%s is a %s; a condition compares a string answer", w.Question, m.Questions[k].Type)
	case m.Questions[k].Type == TypeChoice && !slices.ContainsFunc(m.Questions[k].Options, func(o Option) bool { return o.Value == w.Equals }):
		return TargetCondition{}, fmt.Errorf("%q is not an option of %s", w.Equals, w.Question)
	}
	return TargetCondition{ID: InfraQuestionID(dep, w.Question), Equals: w.Equals}, nil
}

// compileIngressQuestion compiles q for row r into infra.<dep>.<q.ID>.<r.ID>, copied to q.Key below the row's path.
// A replacing question takes the replaced target's template, or its constant, as its default.
func compileIngressQuestion(dep string, q IngressQuestion, r ingressRow, fs []CompiledFoundation, when []TargetCondition, topLevelKeys []string) (CompiledFoundation, error) {
	if q.Key == "" {
		return CompiledFoundation{}, fmt.Errorf("key is missing")
	}
	if err := checkOptionalDoc("doc", q.Doc); err != nil {
		return CompiledFoundation{}, err
	}
	id := InfraQuestionID(dep, IngressQuestionID(q.ID, r.ID))
	path := r.Path + idSeparator + q.Key
	c, err := compileFoundation(Foundation{ID: id, Stage: StageInfrastructure, Type: q.Type, Label: q.Label}, topLevelKeys)
	if err != nil {
		return CompiledFoundation{}, err
	}
	c.Group, c.label = "", rowLabel(q.Label, r.Label)
	if q.Replaces {
		def, isConst, err := replacedDefault(fs, path)
		if err != nil {
			return CompiledFoundation{}, err
		}
		if isConst {
			if err := c.Check(def); err != nil {
				return CompiledFoundation{}, fmt.Errorf("replaces: the replaced constant %w", err)
			}
		}
		if err := c.setDefaults([]defaultEntry{{name: "replaces", value: def}}, isConst); err != nil {
			return CompiledFoundation{}, err
		}
	}
	c.askedWhen(when)
	t := Target{Path: path, Fn: FnCopy, Args: []any{"{{ ." + id + " }}"}, Requires: r.requires}
	ct, err := compileInfraTarget(id, t, when, topLevelKeys)
	if err != nil {
		return CompiledFoundation{}, err
	}
	ct.Replaces = q.Replaces
	c.Targets = []CompiledTarget{ct}
	return c, nil
}

// replacedDefault returns the source of the unconditional target at path, a template or, with isConst, a constant.
func replacedDefault(fs []CompiledFoundation, path string) (def string, isConst bool, err error) {
	p, err := roundtrip.ParsePath(path)
	if err != nil {
		return "", false, err
	}
	for _, f := range fs {
		for _, t := range f.Targets {
			if !t.unconditional() || !slices.Equal(t.Path, p) {
				continue
			}
			switch {
			case t.Fn == FnConst:
				s, ok := t.Value.(string)
				if !ok {
					return "", false, fmt.Errorf("replaces: %s writes a constant that is no string", path)
				}
				return s, true, nil
			case t.Fn == FnTpl || t.Fn == FnCopy:
				return t.Templates()[0].Root.String(), false, nil
			}
			return "", false, fmt.Errorf("replaces: %s is written by a %s target; only tpl, copy and const give a default", path, t.Fn)
		}
	}
	return "", false, fmt.Errorf("replaces: no unconditional foundation target writes %s", path)
}

// compileInfraTarget compiles a target of a synthetic foundation. It may write a keyed element, as a row's or a
// mode's settings can sit in an env list (Scorpio's DBNAME, the OTLP endpoint); checkElements ties it to the lists
// table. Each and mechanism targets stay Stage 3's.
func compileInfraTarget(id string, t Target, when []TargetCondition, topLevelKeys []string) (CompiledTarget, error) {
	switch {
	case t.Each != "":
		return CompiledTarget{}, fmt.Errorf("each targets are not allowed on an infrastructure answer")
	case t.Mechanism != "":
		return CompiledTarget{}, fmt.Errorf("mechanism is not allowed on an infrastructure answer")
	}
	return compileTarget(id, t, when, topLevelKeys)
}

// checkOptionalDoc refuses a non-empty doc that is not a repo-relative path.
func checkOptionalDoc(name, doc string) error {
	if doc == "" {
		return nil
	}
	if err := checkDoc(doc); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// askedWhen gates f's default on when; the condition ids join its refs, so they resolve before f does.
func (f *CompiledFoundation) askedWhen(when []TargetCondition) {
	f.AskedWhen = slices.Clone(when)
	f.updateRefs()
}
