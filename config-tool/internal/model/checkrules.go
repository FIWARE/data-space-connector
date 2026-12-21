package model

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// Severity says whether a finding blocks generate (ADR 0031); Rank orders error, warning, info.
type Severity string

// Severities, most severe first.
const (
	// SeverityError blocks generate.
	SeverityError Severity = "error"
	// SeverityWarning is shown but never blocks.
	SeverityWarning Severity = "warning"
	// SeverityInfo never blocks; only the gate and L3 emit it, a bundle rule may not use it (ADR 0049).
	SeverityInfo Severity = "info"
)

// Layer is the validation layer a finding comes from (ADR 0049); Rank orders them schema, rules, render, cluster.
type Layer string

// Layers, in the order they are reported.
const (
	// LayerSchema is L1: the composed values against the chart's values.schema.json.
	LayerSchema Layer = "schema"
	// LayerRules is L2: the bundle's check rules.
	LayerRules Layer = "rules"
	// LayerRender is L3: an offline helm template of the composed values.
	LayerRender Layer = "render"
	// LayerCluster is L4, reserved for US-6.4.
	LayerCluster Layer = "cluster"
)

// Field ids a check rule may address; they are the open-field ids the UI links to.
const (
	// FieldTargetEnvironment is the Target stage's environment.
	FieldTargetEnvironment = "target.environment"
	// FieldTargetNamespace and FieldTargetReleaseName are the Target stage's namespace and release name.
	FieldTargetNamespace   = "target.namespace"
	FieldTargetReleaseName = "target.releaseName"
	// FieldTargetChartVersion is the Target stage's chart version.
	FieldTargetChartVersion = "target.chartVersion"
	// AnswerFieldPrefix starts the field id of a foundation answer: answers.<foundation id>.
	AnswerFieldPrefix = "answers."
	// FeatureFieldPrefix starts the field id of a catalogue feature, features.<feature id>; a when, or a when rule's
	// field, addresses it.
	FeatureFieldPrefix = "features."
	// InfrastructureFieldPrefix starts the field id of a Stage 4 answer: infrastructure.<dependency> is its mode,
	// infrastructure.<dependency>.<question> a question (ADR 0036).
	InfrastructureFieldPrefix = "infrastructure."
	// OverridesFieldPrefix starts the field id of a composed values path, overrides.<path>: an Expert-editor key.
	OverridesFieldPrefix = "overrides."
	// FieldWildcard ends a rule field that is a prefix pattern, such as answers.host.*, for a kind that computes
	// the field per finding (ADR 0050).
	FieldWildcard = "*"
)

// Values a features.<id> field resolves to; a feature the profile does not record is off.
const (
	FeatureOn  = "on"
	FeatureOff = "off"
)

const (
	// docAnchor separates a doc path from its anchor.
	docAnchor = "#"
	// idSeparator separates the segments of a foundation id.
	idSeparator = "."
	// templateAction starts a template action, which a rule's fixed consequence may not hold.
	templateAction = "{{"
)

// The keys a distinct rule's message template may use.
const (
	// MessageFirst is the label of the earlier foundation of a colliding pair, in foundation order.
	MessageFirst = "first"
	// MessageSecond is the label of the later foundation of the pair.
	MessageSecond = "second"
	// MessageHost is the host both resolve to; a distinct rule over dbName foundations uses MessageValue instead.
	MessageHost = "host"
)

// MessageComponents is the key a memoryLimit message template may use: the labels of the unlimited components.
const MessageComponents = "components"

// The keys a clusterWideOwner or clusterWideOwnerUnverified message template may use (ADR 0041).
const (
	// MessageDependency is the title of the refused dependency.
	MessageDependency = "dependency"
	// MessageReasons lists why bundled is refused.
	MessageReasons = "reasons"
	// MessageReleases lists the other releases, each as "name in namespace".
	MessageReleases = "releases"
	// MessageDependencyID is the refused dependency's id, as in infrastructure.<id>.mode.
	MessageDependencyID = "dependencyId"
	// MessageClusterLabel is the label of the dependency's cluster mode card.
	MessageClusterLabel = "clusterLabel"
)

// The keys a needs or featureConsistency message template may use (ADR 0043); a needs message also uses
// MessageDependency, the dependency's title.
const (
	// MessageFeature is the title of the feature the finding concerns.
	MessageFeature = "feature"
	// MessageOther is the title of the feature a featureConsistency finding's feature requires or conflicts with.
	MessageOther = "other"
)

// NeedReason says why a feature's infrastructure dependency is not met (ADR 0043).
type NeedReason string

// The reasons a needs rule reports.
const (
	// NeedOff: the feature is on and the dependency has no mode, no chart default and no impliedBy in force.
	NeedOff NeedReason = "off"
	// NeedExcluded: the feature was turned on deliberately, but a chosen mode of the dependency excludes it.
	NeedExcluded NeedReason = "excluded"
)

// MessageType is the key of a credentialType message for the credential type a row requires (ADR 0046); the message
// also uses MessageService, the row id, and for CredentialMissing MessageFeature, the seed's feature title.
const MessageType = "type"

// CredentialCase says which failure a credentialType rule reports (ADR 0046).
type CredentialCase string

// The cases a credentialType rule reports.
const (
	// CredentialUnknown: a row requires a type the data space's credential types do not hold.
	CredentialUnknown CredentialCase = "unknown"
	// CredentialMissing: an enabled seed has no credential, because the data space lacks its preferred type.
	CredentialMissing CredentialCase = "missing"
)

// The keys a releaseCollision message template may use (ADR 0041).
const (
	// MessageRelease, MessageNamespace and MessageChart describe the existing release.
	MessageRelease   = "release"
	MessageNamespace = "namespace"
	MessageChart     = "chart"
	// MessageCollision says how it collides with the target.
	MessageCollision = "collision"
)

var (
	// distinctKeys are the keys a distinct message may use.
	distinctKeys = []string{MessageFirst, MessageSecond, MessageHost, MessageValue}
	// distinctTypes are the foundation types a distinct rule compares.
	distinctTypes = []FoundationType{TypeHostname, TypeDBName}
	// memoryLimitKeys are the keys a memoryLimit message may use.
	memoryLimitKeys = []string{MessageComponents}
	// componentUnsetKeys are the keys a componentUnset message may use.
	componentUnsetKeys = []string{MessageComponent, MessageField}
	// clusterWideOwnerKeys are the keys a clusterWideOwner or clusterWideOwnerUnverified message may use.
	clusterWideOwnerKeys = []string{MessageDependency, MessageReasons, MessageReleases, MessageDependencyID, MessageClusterLabel}
	// releaseCollisionKeys are the keys a releaseCollision message may use.
	releaseCollisionKeys = []string{MessageRelease, MessageNamespace, MessageChart, MessageCollision}
	// releaseCollisionFields are the fields a releaseCollision finding may point at.
	releaseCollisionFields = []string{FieldTargetNamespace, FieldTargetReleaseName}
	// needsKeys are the keys a needs message may use.
	needsKeys = []string{MessageFeature, MessageDependency}
	// featureConsistencyKeys are the keys a featureConsistency message or conflictMessage may use.
	featureConsistencyKeys = []string{MessageFeature, MessageOther}
	knownNeedReasons       = []NeedReason{NeedOff, NeedExcluded}
	// credentialTypeKeys are the keys a credentialType message may use, by case.
	credentialTypeKeys = map[CredentialCase][]string{
		CredentialUnknown: {MessageService, MessageType},
		CredentialMissing: {MessageService, MessageFeature, MessageType},
	}
	// serviceReferenceKeys are the keys a serviceReference message may use.
	serviceReferenceKeys = []string{MessageHost, MessageURI, MessageService}
)

var (
	// severityOrder ranks every severity; ruleSeverities are the ones a bundle rule may declare.
	severityOrder  = []Severity{SeverityError, SeverityWarning, SeverityInfo}
	ruleSeverities = []Severity{SeverityError, SeverityWarning}
	knownLayers    = []Layer{LayerSchema, LayerRules, LayerRender, LayerCluster}
	// targetFields are the Target fields a check rule may address, with the values each takes. They mirror
	// profile.Target and profile.Environments, which import this package; internal/check's test keeps them equal.
	targetFields = map[string]struct {
		stage  Stage
		values []string
	}{
		FieldTargetEnvironment: {StageTarget, []string{"development", "production"}},
		FieldTargetNamespace:   {StageTarget, nil},
		FieldTargetReleaseName: {StageTarget, nil},
	}
)

// Rank orders severities most severe first.
func (s Severity) Rank() int {
	return slices.Index(severityOrder, s)
}

// Rank orders layers schema, rules, render, cluster.
func (l Layer) Rank() int {
	return slices.Index(knownLayers, l)
}

// Rank orders stages in wizard order.
func (s Stage) Rank() int {
	return slices.Index(knownStages, s)
}

// CheckRule is an L2 rule as written in a bundle's rules list. It has exactly one kind: When (a finding on
// Field while every condition holds), Distinct, DIDWebHost, one of the standalone kinds, ValuePrefix, or one of the
// precondition kinds (MemoryLimit, CACoverage, NoProxyCoverage, ValueSet, ComponentUnset, InClusterReference), which
// need When as their precondition. Every rule names Field; a kind that computes the field per finding may declare
// it as a prefix pattern ending in FieldWildcard, which must cover every field the kind can emit (ADR 0050).
type CheckRule struct {
	ID              string               `yaml:"id"`
	Severity        Severity             `yaml:"severity"`
	Stage           Stage                `yaml:"stage"`
	Field           string               `yaml:"field"`
	When            []RuleWhen           `yaml:"when"`
	Distinct        *RuleDistinct        `yaml:"distinct"`
	DIDWebHost      *RuleDIDWebHost      `yaml:"didWebHost"`
	MemoryLimit     *RuleMemoryLimit     `yaml:"memoryLimit"`
	CACoverage      *RuleCACoverage      `yaml:"caCoverage"`
	NoProxyCoverage *RuleNoProxyCoverage `yaml:"noProxyCoverage"`
	ValueSet        *RuleValueSet        `yaml:"valueSet"`
	ComponentUnset  *RuleComponentUnset  `yaml:"componentUnset"`
	// InClusterReference finds final values that still name a component a mode no longer deploys (ADR 0040).
	InClusterReference *RuleInClusterReference `yaml:"inClusterReference"`
	// ClusterWideOwner finds a bundled cluster-wide dependency whose refusal the scan verifies; an error (ADR 0041).
	ClusterWideOwner *RuleClusterWideOwner `yaml:"clusterWideOwner"`
	// ClusterWideOwnerUnverified finds a bundled cluster-wide dependency whose refusal is unverified; a warning.
	ClusterWideOwnerUnverified *RuleClusterWideOwner `yaml:"clusterWideOwnerUnverified"`
	// ReleaseCollision finds each scanned release that collides with the target.
	ReleaseCollision *RuleReleaseCollision `yaml:"releaseCollision"`
	// Needs finds each feature whose infrastructure dependency is unmet for its reason (ADR 0043).
	Needs *RuleNeeds `yaml:"needs"`
	// FeatureConsistency finds each requires or conflicts the effective feature state breaks (ADR 0043).
	FeatureConsistency *RuleFeatureConsistency `yaml:"featureConsistency"`
	// CredentialType finds a table row whose credential type fails its case; Field is the serviceTable answer (ADR 0046).
	CredentialType *RuleCredentialType `yaml:"credentialType"`
	// ServiceReference finds an openid-connect route of the output whose verifier service is not registered.
	ServiceReference *RuleServiceReference `yaml:"serviceReference"`
	// ValuePrefix finds composed values paths outside a prefix; When is its precondition (ADR 0049).
	ValuePrefix *RuleValuePrefix `yaml:"valuePrefix"`
	// Message is fixed text, except for a distinct, memoryLimit, caCoverage, noProxyCoverage, componentUnset,
	// inClusterReference, valuePrefix or standalone rule, where it is a template over the keys its kind documents.
	Message string `yaml:"message"`
	// Consequence is fixed text saying what breaks while the finding stands; the message says what to change.
	Consequence string `yaml:"consequence"`
	// Doc is a repo-relative documentation path, optionally with an anchor.
	Doc string `yaml:"doc"`
}

// RuleDistinct finds every pair of foundations under Prefix, all hostname or all dbName, that resolve to the same
// value.
type RuleDistinct struct {
	// Prefix is a foundation id prefix ending in a dot, such as host.; it matches at least two foundations.
	Prefix string `yaml:"prefix"`
}

// RuleDIDWebHost finds a did:web DID whose host is not the host serving its DID document.
type RuleDIDWebHost struct {
	// DID is the id of a did foundation, Host the id of the hostname foundation serving its document.
	DID  string `yaml:"did"`
	Host string `yaml:"host"`
}

// RuleMemoryLimit finds the deployed components of the resources table that run without a memory limit.
type RuleMemoryLimit struct {
	// Components are ids of the table's components or unsized entries.
	Components []string `yaml:"components"`
}

// RuleComponentUnset finds each row of Dependency's components that asks Question, has all its features on, and
// whose expanded answer does not resolve.
type RuleComponentUnset struct {
	Dependency string `yaml:"dependency"`
	Question   string `yaml:"question"`
}

// RuleClusterWideOwner has no settings: the refusals and the effective modes decide (ADR 0041).
type RuleClusterWideOwner struct{}

// RuleReleaseCollision has no settings: the scan's releases decide (ADR 0041).
type RuleReleaseCollision struct{}

// RuleNeeds reports the features whose dependency is unmet for Reason.
type RuleNeeds struct {
	Reason NeedReason `yaml:"reason"`
}

// RuleFeatureConsistency reports an unmet requires with the rule's message, a conflicting pair with ConflictMessage.
type RuleFeatureConsistency struct {
	ConflictMessage string `yaml:"conflictMessage"`
}

// RuleCredentialType reports the rows of the services table that fail Case.
type RuleCredentialType struct {
	Case CredentialCase `yaml:"case"`
}

// RuleServiceReference has no settings: the output's routes and registrations decide (ADR 0046).
type RuleServiceReference struct{}

// RuleWhen holds while the resolved Field equals Equals, with NotEquals while it is absent or another value, with
// Unset while the answer Field is absent, or with Set while it resolves. It has exactly one of the four; an absent
// field never equals anything.
type RuleWhen struct {
	Field     string `yaml:"field"`
	Equals    string `yaml:"equals"`
	NotEquals string `yaml:"notEquals"`
	Unset     bool   `yaml:"unset"`
	Set       bool   `yaml:"set"`
}

// CheckRules returns the validated check rules in bundle order.
func (b Bundle) CheckRules() []CheckRule {
	return slices.Clone(b.Checks)
}

// DistinctIDs lists the foundation ids r's prefix matches, in foundation order; nil for another kind of rule.
func (b Bundle) DistinctIDs(r CheckRule) []string {
	if r.Distinct == nil {
		return nil
	}
	var ids []string
	for _, id := range b.order {
		if strings.HasPrefix(id, r.Distinct.Prefix) {
			ids = append(ids, id)
		}
	}
	return ids
}

// RenderMessage returns r's message, with data filled in for a rule whose kind makes it a template.
func (r CheckRule) RenderMessage(data map[string]string) (string, error) {
	if r.Distinct == nil && r.MemoryLimit == nil && r.CACoverage == nil && r.NoProxyCoverage == nil && r.ComponentUnset == nil &&
		r.InClusterReference == nil && r.ValuePrefix == nil && r.standaloneKind() == "" {
		return r.Message, nil
	}
	return RenderTemplate(r.ID, r.Message, data)
}

// RenderTemplate fills data into the message template s of rule id.
func RenderTemplate(id, s string, data map[string]string) (string, error) {
	t, _, err := parseTemplate(id, s)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	if err := t.Execute(&sb, data); err != nil {
		return "", err
	}
	return sb.String(), nil
}

// InfraFieldAnswer maps an infrastructure field id to its synthetic answer id; false unless the bundle compiles it.
func (b Bundle) InfraFieldAnswer(field string) (string, bool) {
	id, ok := infraFieldID(field)
	if !ok {
		return "", false
	}
	if _, ok := b.Foundation(id); !ok {
		return "", false
	}
	return id, true
}

// InfraAnswerField maps a synthetic answer id to its field id; false for any other id.
func InfraAnswerField(id string) (string, bool) {
	rest, ok := strings.CutPrefix(id, InfraIDPrefix)
	if !ok {
		return "", false
	}
	dep, q, ok := strings.Cut(rest, idSeparator)
	switch {
	case !ok || dep == "" || q == "":
		return "", false
	case q == ModeQuestion:
		return InfrastructureFieldPrefix + dep, true
	}
	return InfrastructureFieldPrefix + rest, true
}

// infraFieldID maps an infrastructure field id to the synthetic id it names, whether or not a bundle compiles it:
// the first segment is the dependency, the rest the local question id.
func infraFieldID(field string) (string, bool) {
	rest, ok := strings.CutPrefix(field, InfrastructureFieldPrefix)
	if !ok {
		return "", false
	}
	dep, q, hasQ := strings.Cut(rest, idSeparator)
	switch {
	case dep == "":
		return "", false
	case !hasQ:
		return InfraModeID(dep), true
	case q == "" || q == ModeQuestion:
		return "", false
	}
	return InfraQuestionID(dep, q), true
}

// TargetFieldIDs lists the Target fields a check rule may address, sorted.
func TargetFieldIDs() []string {
	return slices.Sorted(maps.Keys(targetFields))
}

// TargetFieldValues lists the values a rule may compare Target field id with; nil for an unknown id.
func TargetFieldValues(id string) []string {
	return slices.Clone(targetFields[id].values)
}

// ruleContext is what a rule is validated against.
type ruleContext struct {
	fs           []CompiledFoundation
	deps         []Dependency
	features     []Feature
	order        []string
	table        *ResourceTable
	topLevelKeys []string
	services     *CompiledServices
}

// checkCheckRules validates rules against the compiled foundations, the feature catalogue and the resources table.
func checkCheckRules(rules []CheckRule, c ruleContext) error {
	seen := map[string]int{}
	for i, r := range rules {
		if j, dup := seen[r.ID]; dup {
			return fmt.Errorf("rules[%d]: id %q is already used by rules[%d]", i, r.ID, j)
		}
		seen[r.ID] = i
		if err := checkCheckRule(r, c); err != nil {
			return fmt.Errorf("rules[%d]: %w", i, err)
		}
	}
	return nil
}

func checkCheckRule(r CheckRule, c ruleContext) error {
	switch {
	case r.ID == "":
		return errors.New("id is missing")
	case !slices.Contains(ruleSeverities, r.Severity):
		return fmt.Errorf("severity %q is not error or warning", r.Severity)
	case !slices.Contains(knownStages, r.Stage):
		return fmt.Errorf("stage %q is unknown", r.Stage)
	case r.Message == "":
		return errors.New("message is missing")
	case r.Consequence == "":
		return errors.New("consequence is missing")
	case strings.Contains(r.Consequence, templateAction):
		return errors.New("consequence is fixed text and holds no template action")
	}
	if err := checkRuleKind(r, c); err != nil {
		return err
	}
	if r.Field == "" {
		return errMissingField
	}
	if err := checkFieldPattern(r, c); err != nil {
		return err
	}
	return checkDoc(r.Doc)
}

// errMissingField refuses a rule that does not say where its finding points.
var errMissingField = errors.New("field is missing")

// checkRuleKind validates the kind r has and its kind-specific keys.
func checkRuleKind(r CheckRule, c ruleContext) error {
	// A precondition kind's when is its precondition, not a kind of its own.
	pre := r.preconditionKind()
	if r.ValuePrefix != nil {
		if pre != "" || r.standaloneKind() != "" || r.Distinct != nil || r.DIDWebHost != nil {
			return errors.New("valuePrefix combines with when only")
		}
		return checkValuePrefix(r, c)
	}
	if own := r.standaloneKind(); own != "" {
		return checkStandaloneRule(r, own, pre, c.fs)
	}
	kinds := 0
	for _, has := range []bool{len(r.When) > 0 && pre == "" && r.Distinct == nil, r.Distinct != nil, r.DIDWebHost != nil} {
		if has {
			kinds++
		}
	}
	for _, k := range r.preconditionKinds() {
		if k != "" {
			kinds++
		}
	}
	switch {
	case kinds == 0:
		return errors.New("when, distinct, didWebHost, memoryLimit, caCoverage, noProxyCoverage, valueSet, componentUnset or inClusterReference is missing")
	case kinds > 1 && pre != "":
		return fmt.Errorf("%s combines with when only, not with distinct, didWebHost or another kind", pre)
	case kinds > 1:
		return errors.New("a rule has exactly one of when, distinct and didWebHost")
	case pre != "" && len(r.When) == 0:
		return fmt.Errorf("%s needs when, its precondition", pre)
	}
	var err error
	switch {
	case r.ComponentUnset != nil:
		// The dependency anchors the stage check, so it has to be known first.
		if err = checkComponentUnset(r, c.deps); err == nil {
			err = checkWhenRule(r, c.fs, c.features)
		}
	case r.Distinct != nil:
		err = checkDistinct(r, c.fs, c.order, c.features)
	case r.DIDWebHost != nil:
		err = checkDIDWebHost(r, c.fs)
	default:
		err = checkWhenRule(r, c.fs, c.features)
	}
	if err == nil {
		switch {
		case r.MemoryLimit != nil:
			err = checkMemoryLimit(r, c.table)
		case r.CACoverage != nil:
			err = checkCACoverage(r, c)
		case r.NoProxyCoverage != nil:
			err = checkNoProxyCoverage(r, c.fs)
		case r.ValueSet != nil:
			err = checkValueSet(r, c.topLevelKeys)
		case r.InClusterReference != nil:
			err = checkInClusterReference(r, c)
		}
	}
	return err
}

// standaloneKinds names each standalone kind r has, in declaration order; empty for one it lacks. A standalone kind
// combines with no other kind and no when: the ownership kinds, needs, featureConsistency and the services kinds.
func (r CheckRule) standaloneKinds() []string {
	return []string{
		kindIf(r.ClusterWideOwner != nil, "clusterWideOwner"),
		kindIf(r.ClusterWideOwnerUnverified != nil, "clusterWideOwnerUnverified"),
		kindIf(r.ReleaseCollision != nil, "releaseCollision"),
		kindIf(r.Needs != nil, "needs"),
		kindIf(r.FeatureConsistency != nil, "featureConsistency"),
		kindIf(r.CredentialType != nil, "credentialType"),
		kindIf(r.ServiceReference != nil, "serviceReference"),
	}
}

// standaloneKind is the first standalone kind of r; empty for none.
func (r CheckRule) standaloneKind() string {
	for _, k := range r.standaloneKinds() {
		if k != "" {
			return k
		}
	}
	return ""
}

// checkStandaloneRule validates a rule of standalone kind own: it combines with no other kind and no when, has the
// stage, severity and field its kind fixes, and a message over its kind's keys. pre is r's precondition kind, if any.
func checkStandaloneRule(r CheckRule, own, pre string, fs []CompiledFoundation) error {
	n := 0
	for _, k := range r.standaloneKinds() {
		if k != "" {
			n++
		}
	}
	stage, keys := StageInfrastructure, clusterWideOwnerKeys
	severity := SeverityError
	switch {
	case r.ClusterWideOwnerUnverified != nil:
		severity = SeverityWarning
	case r.ReleaseCollision != nil:
		stage, keys, severity = StageTarget, releaseCollisionKeys, r.Severity
	case r.Needs != nil:
		keys, severity = needsKeys, r.Severity
	case r.FeatureConsistency != nil:
		stage, keys, severity = StageFeatures, featureConsistencyKeys, r.Severity
	case r.CredentialType != nil:
		stage, keys = StageConfiguration, credentialTypeKeys[r.CredentialType.Case]
	case r.ServiceReference != nil:
		stage, keys, severity = StageConfiguration, serviceReferenceKeys, SeverityWarning
	}
	switch {
	case n > 1 || pre != "" || r.Distinct != nil || r.DIDWebHost != nil || len(r.When) > 0:
		return fmt.Errorf("%s combines with no other kind and takes no when", own)
	case r.Stage != stage:
		return fmt.Errorf("%s: stage %s is not %s", own, r.Stage, stage)
	case r.Severity != severity:
		return fmt.Errorf("%s: severity %s is not %s", own, r.Severity, severity)
	case r.CredentialType != nil && keys == nil:
		return fmt.Errorf("%s: case %q is not %s or %s", own, r.CredentialType.Case, CredentialUnknown, CredentialMissing)
	case r.CredentialType != nil && !isServiceTable(r.Field, fs):
		return fmt.Errorf("%s: field %q is not %s<a %s answer>", own, r.Field, AnswerFieldPrefix, TypeServiceTable)
	}
	if err := checkMessage(r, keys); err != nil {
		return err
	}
	switch {
	case r.Needs != nil && !slices.Contains(knownNeedReasons, r.Needs.Reason):
		return fmt.Errorf("%s: reason %q is not %s or %s", own, r.Needs.Reason, NeedOff, NeedExcluded)
	case r.FeatureConsistency != nil:
		if err := checkTemplate(r.ID, "conflictMessage", r.FeatureConsistency.ConflictMessage, keys); err != nil {
			return err
		}
	}
	return nil
}

// isServiceTable reports whether field addresses a serviceTable answer.
func isServiceTable(field string, fs []CompiledFoundation) bool {
	id, ok := strings.CutPrefix(field, AnswerFieldPrefix)
	return ok && slices.ContainsFunc(fs, func(f CompiledFoundation) bool { return f.ID == id && f.Type == TypeServiceTable })
}

// RenderConflictMessage returns a featureConsistency rule's conflictMessage with data filled in.
func (r CheckRule) RenderConflictMessage(data map[string]string) (string, error) {
	return RenderTemplate(r.ID, r.FeatureConsistency.ConflictMessage, data)
}

// preconditionKinds names each precondition kind r has, in declaration order; empty for one it lacks.
func (r CheckRule) preconditionKinds() []string {
	return []string{
		kindIf(r.MemoryLimit != nil, "memoryLimit"), kindIf(r.CACoverage != nil, "caCoverage"),
		kindIf(r.NoProxyCoverage != nil, "noProxyCoverage"), kindIf(r.ValueSet != nil, "valueSet"),
		kindIf(r.ComponentUnset != nil, "componentUnset"), kindIf(r.InClusterReference != nil, "inClusterReference"),
	}
}

// preconditionKind is the first precondition kind of r; empty for none.
func (r CheckRule) preconditionKind() string {
	for _, k := range r.preconditionKinds() {
		if k != "" {
			return k
		}
	}
	return ""
}

func kindIf(has bool, kind string) string {
	if has {
		return kind
	}
	return ""
}

func checkWhenRule(r CheckRule, fs []CompiledFoundation, features []Feature) error {
	// componentUnset declares a pattern over its rows' fields, so its dependency anchors the stage.
	anchor := r.Field
	if r.ComponentUnset != nil {
		anchor = InfrastructureFieldPrefix + r.ComponentUnset.Dependency
	}
	if anchor == "" {
		return errMissingField
	}
	stage, err := ruleFieldStage(anchor, fs, features)
	if err != nil {
		return fmt.Errorf("field: %w", err)
	}
	// The stage labels and links the finding, so it has to be the stage that shows the field.
	if stage != r.Stage {
		return fmt.Errorf("stage %s is not %s, the stage of field %s", r.Stage, stage, anchor)
	}
	for i, w := range r.When {
		if err := checkWhen(w, fs, features); err != nil {
			return fmt.Errorf("when[%d]: %w", i, err)
		}
	}
	return nil
}

// ruleFieldStage is the stage showing a when rule's field: a catalogue feature's is Stage 5, any other field's the
// one addressable returns.
func ruleFieldStage(field string, fs []CompiledFoundation, features []Feature) (Stage, error) {
	id, ok := strings.CutPrefix(field, FeatureFieldPrefix)
	if !ok {
		stage, _, err := addressable(field, fs)
		return stage, err
	}
	if !slices.ContainsFunc(features, func(f Feature) bool { return f.ID == id }) {
		return "", fmt.Errorf("%q names no feature of the catalogue", field)
	}
	return StageFeatures, nil
}

// checkDistinct refuses a prefix that is not a dotted segment or matches fewer than two foundations, matched
// foundations not all of one of distinctTypes or not shown in the rule's stage, a bad when, and a message using keys
// other than distinctKeys.
func checkDistinct(r CheckRule, fs []CompiledFoundation, order []string, features []Feature) error {
	p := r.Distinct.Prefix
	if p == "" || !strings.HasSuffix(p, idSeparator) {
		return fmt.Errorf("distinct: prefix %q does not end in %q", p, idSeparator)
	}
	n := 0
	var t FoundationType
	for _, id := range order {
		if !strings.HasPrefix(id, p) {
			continue
		}
		n++
		if t == "" {
			if i := slices.IndexFunc(fs, func(f CompiledFoundation) bool { return f.ID == id }); i >= 0 && slices.Contains(distinctTypes, fs[i].Type) {
				t = fs[i].Type
			} else {
				t = TypeHostname
			}
		}
		if err := checkRuleFoundation(r.Stage, id, t, fs); err != nil {
			return fmt.Errorf("distinct: %w", err)
		}
	}
	for i, w := range r.When {
		if err := checkWhen(w, fs, features); err != nil {
			return fmt.Errorf("when[%d]: %w", i, err)
		}
	}
	if n < 2 {
		return fmt.Errorf("distinct: prefix %q matches %d foundations, want at least 2", p, n)
	}
	return checkMessage(r, distinctKeys)
}

// checkMemoryLimit refuses a rule without a resources table, without components, or naming a component the table
// does not declare or one twice, and a message using keys other than memoryLimitKeys.
func checkMemoryLimit(r CheckRule, table *ResourceTable) error {
	ids := r.MemoryLimit.Components
	switch {
	case table == nil:
		return errors.New("memoryLimit: the bundle has no resources table")
	case len(ids) == 0:
		return errors.New("memoryLimit: components is empty")
	}
	for i, id := range ids {
		if _, ok := table.Component(id); !ok {
			return fmt.Errorf("memoryLimit: components[%d]: %q names no entry of the resources table", i, id)
		}
		if slices.Index(ids, id) < i {
			return fmt.Errorf("memoryLimit: components[%d]: %q is listed twice", i, id)
		}
	}
	return checkMessage(r, memoryLimitKeys)
}

// checkMessage refuses a message template that does not parse or uses keys other than keys.
func checkMessage(r CheckRule, keys []string) error {
	return checkTemplate(r.ID, "message", r.Message, keys)
}

// checkTemplate refuses the message template s, named name, of rule id when it is empty, does not parse or uses
// keys other than keys.
func checkTemplate(id, name, s string, keys []string) error {
	if s == "" {
		return fmt.Errorf("%s is missing", name)
	}
	_, refs, err := parseTemplate(id, s)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for _, ref := range refs {
		if !slices.Contains(keys, ref) {
			return fmt.Errorf("%s: {{ .%s }} is not one of %s", name, ref, strings.Join(keys, ", "))
		}
	}
	return nil
}

// checkComponentUnset refuses a dependency the bundle does not declare or that has no components table, a question
// that is no perComponent question of it, and a message using keys other than componentUnsetKeys.
func checkComponentUnset(r CheckRule, deps []Dependency) error {
	cu := r.ComponentUnset
	i := slices.IndexFunc(deps, func(d Dependency) bool { return d.ID == cu.Dependency })
	switch {
	case i < 0:
		return fmt.Errorf("componentUnset: dependency %q is not declared", cu.Dependency)
	case len(deps[i].Components) == 0:
		return fmt.Errorf("componentUnset: dependency %s has no components table", cu.Dependency)
	case !slices.ContainsFunc(deps[i].Modes, func(m Mode) bool {
		return slices.ContainsFunc(m.PerComponent, func(q Question) bool { return q.ID == cu.Question })
	}):
		return fmt.Errorf("componentUnset: %q is no perComponent question of %s", cu.Question, cu.Dependency)
	}
	return checkMessage(r, componentUnsetKeys)
}

// checkDIDWebHost refuses a did that is not a did foundation shown in the rule's stage, or a host that is not a
// hostname foundation.
func checkDIDWebHost(r CheckRule, fs []CompiledFoundation) error {
	if err := checkRuleFoundation(r.Stage, r.DIDWebHost.DID, TypeDID, fs); err != nil {
		return fmt.Errorf("didWebHost: did: %w", err)
	}
	if err := checkRuleFoundation("", r.DIDWebHost.Host, TypeHostname, fs); err != nil {
		return fmt.Errorf("didWebHost: host: %w", err)
	}
	return nil
}

// checkRuleFoundation refuses an id that names no foundation of type t, or, when stage is set, one another stage shows.
func checkRuleFoundation(stage Stage, id string, t FoundationType, fs []CompiledFoundation) error {
	i := slices.IndexFunc(fs, func(f CompiledFoundation) bool { return f.ID == id })
	switch {
	case i < 0:
		return fmt.Errorf("%q names no foundation", id)
	case fs[i].Type != t:
		return fmt.Errorf("%s is of type %s, not %s", id, fs[i].Type, t)
	case stage != "" && fs[i].Stage != stage:
		// The stage labels and links the finding, so it has to be the stage that shows the field.
		return fmt.Errorf("stage %s is not %s, the stage of %s", stage, fs[i].Stage, id)
	}
	return nil
}

func checkWhen(w RuleWhen, fs []CompiledFoundation, features []Feature) error {
	var values []string
	if id, ok := strings.CutPrefix(w.Field, FeatureFieldPrefix); ok {
		if !slices.ContainsFunc(features, func(f Feature) bool { return f.ID == id }) {
			return fmt.Errorf("%q names no feature of the catalogue", w.Field)
		}
		values = []string{FeatureOn, FeatureOff}
	} else {
		var err error
		if _, values, err = addressable(w.Field, fs); err != nil {
			return err
		}
	}
	forms := 0
	for _, has := range []bool{w.Equals != "", w.NotEquals != "", w.Unset, w.Set} {
		if has {
			forms++
		}
	}
	switch {
	case forms > 1:
		return fmt.Errorf("%s has more than one of equals, notEquals, unset and set", w.Field)
	case (w.Unset || w.Set) && !strings.HasPrefix(w.Field, AnswerFieldPrefix) && !strings.HasPrefix(w.Field, InfrastructureFieldPrefix):
		return fmt.Errorf("unset and set apply to %s<foundation id> and %s<dependency>[.<question>] only, not %s",
			AnswerFieldPrefix, InfrastructureFieldPrefix, w.Field)
	case w.Unset || w.Set:
		return nil
	case w.Equals == "" && w.NotEquals == "":
		return fmt.Errorf("%s has none of equals, notEquals, unset and set", w.Field)
	case values != nil && !slices.Contains(values, w.Equals+w.NotEquals):
		return fmt.Errorf("%q is not a value of %s (%s)", w.Equals+w.NotEquals, w.Field, strings.Join(values, ", "))
	}
	return nil
}

// addressable returns the stage of field and, when it takes a fixed set of values, those values.
func addressable(field string, fs []CompiledFoundation) (Stage, []string, error) {
	if t, ok := targetFields[field]; ok {
		return t.stage, t.values, nil
	}
	id, isAnswer := strings.CutPrefix(field, AnswerFieldPrefix)
	if isAnswer && IsInfraID(id) {
		return "", nil, fmt.Errorf("%q: an infrastructure answer is addressed as %s<dependency>[.<question>]", field, InfrastructureFieldPrefix)
	}
	infra, isInfra := infraFieldID(field)
	if isInfra {
		id = infra
	}
	i := slices.IndexFunc(fs, func(f CompiledFoundation) bool { return f.ID == id })
	switch {
	case isInfra && i < 0:
		return "", nil, fmt.Errorf("%q names no infrastructure dependency or question", field)
	case !isAnswer && !isInfra, i < 0:
		return "", nil, fmt.Errorf("%q is neither one of %s nor %s<foundation id> nor %s<dependency>[.<question>]",
			field, strings.Join(TargetFieldIDs(), ", "), AnswerFieldPrefix, InfrastructureFieldPrefix)
	}
	if fs[i].Type == TypeChoice {
		return fs[i].Stage, fs[i].optionValues(), nil
	}
	return fs[i].Stage, nil, nil
}

// checkDoc refuses a doc that is not a clean repo-relative path, such as a URL or one leaving the repo.
func checkDoc(doc string) error {
	p, _, _ := strings.Cut(doc, docAnchor)
	if p == "" || path.IsAbs(p) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") || strings.Contains(p, ":") {
		return fmt.Errorf("doc %q is not a repo-relative path", doc)
	}
	return nil
}
