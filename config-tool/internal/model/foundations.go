package model

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"text/template/parse"
	"unicode"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// FoundationType is the value type of a foundation answer; each has one pattern.
type FoundationType string

// Foundation types.
const (
	// TypeString is a non-empty single line without leading or trailing whitespace, control characters or
	// any of " \ < >, because chart templates interpolate it unescaped into JSON and HTML (_realm.tpl).
	TypeString FoundationType = "string"
	// TypeHostname is a DNS-1123 subdomain, as an ingress host must be.
	TypeHostname FoundationType = "hostname"
	// TypeDomain is a hostname of at least two labels, the base other hosts are derived from.
	TypeDomain FoundationType = "domain"
	// TypeChoice is one of the foundation's declared option values; CompiledFoundation.Check checks it.
	TypeChoice FoundationType = "choice"
	// TypeDID is a decentralized identifier, did:<method>:<id>, without characters a chart template would
	// have to escape.
	TypeDID FoundationType = "did"
	// TypeURL is an absolute http or https URL with a host, without userinfo, fragment, whitespace or any
	// character TypeString refuses.
	TypeURL FoundationType = "url"
	// TypeBool is a yes/no answer; only a copy target or an element's text (true or false) may write it.
	TypeBool FoundationType = "bool"
	// TypeCredentialTypes is a list of {type, description?} mappings with unique types; only a copy target
	// may write it.
	TypeCredentialTypes FoundationType = "credentialTypes"
	// TypeSecretName is the name of a Kubernetes Secret: a DNS-1123 subdomain, like TypeHostname.
	TypeSecretName FoundationType = "secretName"
	// TypeResourceName is the name of another Kubernetes object (a ClusterIssuer, an IngressClass, a namespace): a
	// DNS-1123 subdomain, worded as a name, not a host.
	TypeResourceName FoundationType = "resourceName"
	// TypeEmail is local@domain, the domain a TypeDomain that is no RFC 2606 example or test name, so a chart's
	// placeholder contact can never pass.
	TypeEmail FoundationType = "email"
	// TypePort is a TCP port, 1 to 65535, kept as a string so templates and conditions read it like any answer.
	TypePort FoundationType = "port"
	// TypeDBName is a PostgreSQL identifier: a letter or '_', then letters, digits and '_'. It compares exactly,
	// because a quoted PostgreSQL role name is case-sensitive.
	TypeDBName FoundationType = "dbName"
	// TypeMongoDatabase is a MongoDB database name: at most 63 bytes, none of MongoDB's forbidden characters nor '#', '%'.
	TypeMongoDatabase FoundationType = "mongoDatabase"
	// TypeMongoUser is a MongoDB user name that is safe in an unescaped connection URI.
	TypeMongoUser FoundationType = "mongoUser"
	// TypeSecretKey is a data key of a Kubernetes Secret, such as the key a token sits under.
	TypeSecretKey FoundationType = "secretKey"
	// TypeRealm is a Keycloak realm name.
	TypeRealm FoundationType = "realm"
	// TypeQuantity is a whole Kubernetes storage quantity with an optional binary or decimal suffix, such as 10Gi.
	TypeQuantity FoundationType = "quantity"
	// TypeNumber is a finite YAML int or float; only feature questions use it, and only a copy target writes it.
	TypeNumber FoundationType = "number"
	// TypeInteger is a whole TypeNumber, such as a replica count; only feature questions use it.
	TypeInteger FoundationType = "integer"
	// TypeStringList is an ordered list of non-empty strings; only feature questions use it, and only a copy target
	// writes it.
	TypeStringList FoundationType = "stringList"
	// TypeServiceTable is the protected-services table, a list of row mappings (ADR 0046); only a question with no
	// renders uses it, and the protectedServices section renders it.
	TypeServiceTable FoundationType = "serviceTable"
	// TypePodSelectors is a list of NetworkPolicy peers {namespace, podLabels}; only feature questions use it, and
	// only a copy target writes it.
	TypePodSelectors FoundationType = "podSelectors"
)

// FoundationGroup is the Stage 3 panel a foundation is asked in.
type FoundationGroup string

// Foundation groups; an empty group in the bundle means GroupNetwork.
const (
	GroupOrganization FoundationGroup = "organization"
	GroupDataspace    FoundationGroup = "dataspace"
	GroupNetwork      FoundationGroup = "network"
	GroupPlatform     FoundationGroup = "platform"
	GroupEgress       FoundationGroup = "egress"
)

// Fn is a target function: how a target's value is made from answers (ADR 0030).
type Fn string

// Target functions; the bundle header documents each.
const (
	// FnTpl renders its one template arg.
	FnTpl Fn = "tpl"
	// FnJoin renders every template arg and joins the results with Sep.
	FnJoin Fn = "join"
	// FnCopy takes the one answer its template arg names, keeping the answer's type.
	FnCopy Fn = "copy"
	// FnConst writes its one scalar arg verbatim; only inside an owned list, with requires or with When.
	FnConst Fn = "const"
	// FnInt renders its one template arg and writes the result as a YAML integer.
	FnInt Fn = "int"
)

// maxHostnameLength is the DNS limit on a full host name.
const maxHostnameLength = 253

// maxEmailLocalLength is RFC 5321's limit on the local part of a mailbox.
const maxEmailLocalLength = 64

const (
	// maxPort is the highest TCP port; a port answer is at least 1.
	maxPort = 65535
	// portPattern is a decimal without a leading zero; maxPort bounds its value.
	portPattern = `^[1-9][0-9]{0,4}$`
	// dbNamePattern is an unquoted identifier of at most 63 bytes, PostgreSQL's NAMEDATALEN-1.
	dbNamePattern = `^[A-Za-z_][A-Za-z0-9_]{0,62}$`
	// maxMongoDatabaseLength is MongoDB's limit on a database name, in bytes.
	maxMongoDatabaseLength = 63
	// mongoDatabasePattern refuses the characters MongoDB forbids in a database name on any platform
	// ('/', '\', '.', ' ', '"', '$', '*', '<', '>', ':', '|', '?'), control characters, and '#' and '%',
	// because the logic proxy appends the name to its connection URI unescaped.
	mongoDatabasePattern = `^[^/\\. "$*<>:|?#%\x00-\x1f\x7f]+$`
	// mongoUserPattern refuses whitespace, control characters and the URI delimiters '@ : / ? # [ ] %':
	// the logic proxy puts the user into its connection URI unescaped.
	mongoUserPattern = `^[^\s\x00-\x1f\x7f@:/?#\[\]%]+$`
	// secretKeyPattern is Kubernetes' Secret data key character set; realm names share it.
	secretKeyPattern = `^[-._a-zA-Z0-9]+$`
	// maxSecretKeyLength is Kubernetes' limit on a Secret data key.
	maxSecretKeyLength = 253
	// maxRealmLength is Keycloak's limit on a realm name.
	maxRealmLength = 255
	// quantityPattern is a positive whole number without leading zeros, then an optional Kubernetes suffix.
	quantityPattern = `^[1-9][0-9]*(Ki|Mi|Gi|Ti|Pi|Ei|k|M|G|T|P|E)?$`
)

const (
	// maxURLLength caps a url answer at the length browsers and proxies reliably accept.
	maxURLLength = 2048
	// maxCredentialTypes caps a credentialTypes answer; a data space announces a handful.
	maxCredentialTypes = 64
	// maxServiceRows caps a services table; a connector protects a handful of services.
	maxServiceRows = 64
	// maxStringListItems caps a stringList answer; a chart list a user types by hand stays short.
	maxStringListItems = 256
	// maxLabelValueLength is the Kubernetes limit on a label value.
	maxLabelValueLength = 63
	// maxExactInteger is the largest whole number a float64, which encoding/json decodes every number to, holds exactly.
	maxExactInteger = 1 << 53
	// CredentialTypeKey is the required key of one credentialTypes element.
	CredentialTypeKey = "type"
	// CredentialDescriptionKey is the optional key of one credentialTypes element.
	CredentialDescriptionKey = "description"
)

// urlSchemes are the schemes a url answer may use.
var urlSchemes = []string{"http", "https"}

var (
	// reservedMailDomains are RFC 2606's example second-level domains; their subdomains are refused too.
	reservedMailDomains = []string{"example.com", "example.net", "example.org"}
	// reservedMailTLDs are RFC 2606's reserved top-level names.
	reservedMailTLDs = []string{"example", "test", "invalid", "localhost"}
)

var (
	knownTypes = []FoundationType{TypeString, TypeHostname, TypeDomain, TypeChoice, TypeDID, TypeURL, TypeBool, TypeCredentialTypes, TypeSecretName, TypeResourceName, TypeEmail, TypePort, TypeDBName, TypeMongoDatabase, TypeMongoUser, TypeSecretKey, TypeRealm, TypeQuantity}
	knownFns   = []Fn{FnTpl, FnJoin, FnCopy, FnConst, FnInt}
	// knownFoundationGroups are the Stage 3 panels, in screen order.
	knownFoundationGroups = []FoundationGroup{GroupOrganization, GroupDataspace, GroupNetwork, GroupPlatform, GroupEgress}
	// reservedRefs are read-only refs a default may read that no foundation declares; the render seeds them.
	reservedRefs = []string{FieldTargetEnvironment, RefTargetRelease, RefTargetNamespace}
	// idSegment keeps every segment of an answer id usable as a template field name.
	idSegment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	plainLine = regexp.MustCompile(`^[^\s\x00-\x1f\x7f"\\<>]([^\x00-\x1f\x7f"\\<>]*[^\s\x00-\x1f\x7f"\\<>])?$`)
	hostname  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
	// did follows DID Core's ABNF: method-specific-id = *( *idchar ":" ) 1*idchar.
	did = regexp.MustCompile(`^did:[a-z0-9]+:(?:` + didIDChar + `*:)*` + didIDChar + `+$`)
	// namespaceName is a Kubernetes namespace: an RFC 1123 label.
	namespaceName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	// labelKey is a Kubernetes label key: an optional DNS subdomain prefix and a name of at most 63 characters.
	labelKey = regexp.MustCompile(`^([a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?/)?[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$`)
	// labelValue is a Kubernetes label value; the empty value is allowed.
	labelValue = regexp.MustCompile(`^([A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?)?$`)
	// credentialType is the name of a verifiable credential type, such as UserCredential.
	credentialType = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]*$`)
	// emailLocal is a dot-atom local part without the characters a chart template would have to escape.
	emailLocal = regexp.MustCompile(`^[A-Za-z0-9_%+-]+(\.[A-Za-z0-9_%+-]+)*$`)
	port       = regexp.MustCompile(portPattern)
	dbName     = regexp.MustCompile(dbNamePattern)
	mongoDB    = regexp.MustCompile(mongoDatabasePattern)
	mongoUser  = regexp.MustCompile(mongoUserPattern)
	secretKey  = regexp.MustCompile(secretKeyPattern)
	quantity   = regexp.MustCompile(quantityPattern)
)

// Reserved refs seeded from the Stage 1 target besides FieldTargetEnvironment (ADR 0035).
const (
	RefTargetRelease   = "target.release"
	RefTargetNamespace = "target.namespace"
)

// didIDChar is DID Core's idchar: ALPHA / DIGIT / "." / "-" / "_" / pct-encoded.
const didIDChar = `(?:[A-Za-z0-9._-]|%[0-9A-Fa-f]{2})`

// Foundation is a cross-cutting answer as declared in a bundle's foundations list.
type Foundation struct {
	// ID is dotted (domain.base); it keys profile.Answers.
	ID    string         `yaml:"id"`
	Stage Stage          `yaml:"stage"`
	Type  FoundationType `yaml:"type"`
	// Group is the Stage 3 panel; empty means GroupNetwork.
	Group FoundationGroup `yaml:"group"`
	// Default is a template over other answers; a defaulted answer exists only when all of them do.
	// Only a choice may have a constant default, which must be one of its options.
	Default string `yaml:"default"`
	// DefaultWhen gates Default on another answer; nil derives it whenever its refs are answered.
	DefaultWhen *Condition `yaml:"defaultWhen"`
	// Prefix is a template over other answers that the resolved value, given or derived, must start with.
	Prefix string `yaml:"prefix"`
	// Options are the values a choice offers; only a choice has them.
	Options []Option `yaml:"options"`
	Label   string   `yaml:"label"`
	Help    string   `yaml:"help"`
	// Doc is a repo-relative documentation path, optionally with an anchor.
	Doc     string   `yaml:"doc"`
	Targets []Target `yaml:"targets"`
	// Features are feature ids; while any is off, Stage 3 hides the foundation and, with a role, render and rules
	// drop it (ADR 0044).
	Features []string `yaml:"features"`
}

// Condition holds while the resolved answer ID equals Equals, or, with Set, while it is resolved at all.
// Exactly one of Equals and Set is given.
type Condition struct {
	ID     string `yaml:"id" json:"id"`
	Equals string `yaml:"equals" json:"equals"`
	Set    bool   `yaml:"set" json:"set"`
}

// Holds reports whether c holds over the resolved answers.
func (c Condition) Holds(answers map[string]any) bool {
	v, ok := answers[c.ID]
	if c.Set {
		return ok
	}
	return ok && v == any(c.Equals)
}

// TargetCondition holds while the resolved answer ID equals Equals; an unset answer never holds (ADR 0036).
type TargetCondition struct {
	ID     string `json:"id"`
	Equals string `json:"equals"`
}

// Holds reports whether c holds over the resolved answers.
func (c TargetCondition) Holds(answers map[string]any) bool {
	v, ok := answers[c.ID]
	return ok && v == any(c.Equals)
}

// Option is one value of a choice; Note is optional text shown at the point of choice.
type Option struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label" json:"label"`
	Note  string `yaml:"note" json:"note"`
}

// Target is one chart key a foundation writes.
type Target struct {
	// Path is in roundtrip.ParsePath syntax; an index is allowed only into a list the bundle owns whole. With
	// Element or Each it is the list itself.
	Path string `yaml:"path"`
	Fn   Fn     `yaml:"fn"`
	// Args are templates for tpl, join and copy, and the one scalar of const.
	Args []any  `yaml:"args"`
	Sep  string `yaml:"sep"`
	// Element makes the target one keyed element of a list the lists table declares; it takes no fn (ADR 0035).
	Element *Element `yaml:"element"`
	// Each is a key path written into every loaded element of the list that holds its Within mapping.
	Each string `yaml:"each"`
	// Within is the mapping below the element, a proper prefix of Each, that must be loaded; empty means Each's parent.
	Within string `yaml:"within"`
	// Requires are answer ids that must resolve for the target to render.
	Requires []string `yaml:"requires"`
	// Mechanism names keyed targets that render together or, after a collision, not at all.
	Mechanism string `yaml:"mechanism"`
}

// Element is one keyed list element: Key is the value of the list's key field, Value the other fields, whose
// string scalars are templates.
type Element struct {
	Key   string         `yaml:"key"`
	Value map[string]any `yaml:"value"`
}

// CompiledFoundation is a validated Foundation with its templates parsed.
type CompiledFoundation struct {
	ID    string
	Stage Stage
	Type  FoundationType
	Group FoundationGroup
	// Refs are the answer ids the defaults, their conditions, AskedWhen and Prefix reference, sorted; nil without
	// any. They order the foundations and leave out reserved refs; ActiveDefault decides which default applies.
	Refs []string
	// AskedWhen are the conditions an infrastructure question is asked under; its default derives only while all
	// hold. Nil for a declared foundation.
	AskedWhen []TargetCondition
	Options   []Option
	Targets   []CompiledTarget
	// Features gate the foundation's display and, with a role, its render and rules (ADR 0044); nil when it is
	// always shown. A feature question's is its own feature.
	Features []string
	// Minimum is the smallest answer a number or integer accepts; nil without a bound.
	Minimum *float64
	// defaults are tried in order: the first whose When holds and whose refs resolve gives the default.
	defaults []CompiledDefault
	prefix   *template.Template
	// prefixRefs are the answer ids Prefix references, so a bad reference is reported where it is.
	prefixRefs []string
	// defaultGate is the union of every default's gate plus the AskedWhen ids; see DefaultRefs.
	defaultGate []string
	// inheritsFrom is a feature question's inherited source; see InheritsFrom.
	inheritsFrom string
	// label is the declared label, a per-row question's row label appended; see Bundle.AnswerLabel.
	label string
	// table checks a serviceTable answer against the bundle's protectedServices; nil for any other type.
	table *CompiledServices
}

// CompiledDefault is one entry of a foundation's ordered defaults: a template, or a constant, applied while When holds.
type CompiledDefault struct {
	// When gates the entry; nil applies it whenever its refs resolve.
	When   *Condition
	tpl    *template.Template
	source string
	// refs are the answer ids the template reads; gate adds its reserved refs and the When id.
	refs, gate []string
}

// Template is the parsed entry.
func (d CompiledDefault) Template() *template.Template {
	return d.tpl
}

// Source is the text Template was parsed from.
func (d CompiledDefault) Source() string {
	return d.source
}

// Refs are the ids the entry reads, reserved refs and the When id included, sorted; nil for an ungated constant.
func (d CompiledDefault) Refs() []string {
	return d.gate
}

// Defaults are the foundation's defaults in the order they are tried; nil without any.
func (f CompiledFoundation) Defaults() []CompiledDefault {
	return slices.Clone(f.defaults)
}

// HasDefault reports whether f declares any default.
func (f CompiledFoundation) HasDefault() bool {
	return len(f.defaults) > 0
}

// ActiveDefault is the default that derives f's answer: the first entry whose When holds over answers and whose
// Refs resolve, while every AskedWhen holds. False when none applies. resolved decides how reserved refs count.
func (f CompiledFoundation) ActiveDefault(answers map[string]any, resolved func(ids []string) bool) (CompiledDefault, bool) {
	if slices.ContainsFunc(f.AskedWhen, func(c TargetCondition) bool { return !c.Holds(answers) }) {
		return CompiledDefault{}, false
	}
	for _, d := range f.defaults {
		if (d.When == nil || d.When.Holds(answers)) && resolved(d.gate) {
			return d, true
		}
	}
	return CompiledDefault{}, false
}

// PrefixTemplate is the parsed Prefix; nil when the foundation has none.
func (f CompiledFoundation) PrefixTemplate() *template.Template {
	return f.prefix
}

// DefaultRefs are the ids any default or its condition references, reserved refs and the AskedWhen ids included,
// sorted; nil without any. It is a union for reachability, not a gate: each entry is gated by its own Refs.
func (f CompiledFoundation) DefaultRefs() []string {
	return f.defaultGate
}

// InheritsFrom is the foundation a feature question inherits its default from; "" when it inherits nothing.
func (f CompiledFoundation) InheritsFrom() string {
	return f.inheritsFrom
}

// PrefixRefs are the answer ids Prefix references, sorted; nil without a prefix.
func (f CompiledFoundation) PrefixRefs() []string {
	return f.prefixRefs
}

// Check returns why v is not a valid answer of f, without echoing v; nil when it is valid.
func (f CompiledFoundation) Check(v any) error {
	if f.table != nil {
		return f.table.CheckTable(v)
	}
	if f.Type != TypeChoice {
		if err := f.Type.Check(v); err != nil {
			return err
		}
		if n, ok := numberValue(v); ok && f.Minimum != nil && n < *f.Minimum {
			return fmt.Errorf("must be at least %v", *f.Minimum)
		}
		return nil
	}
	if s, ok := v.(string); ok && slices.Contains(f.optionValues(), s) {
		return nil
	}
	return fmt.Errorf("must be one of %s", strings.Join(f.optionValues(), ", "))
}

func (f CompiledFoundation) optionValues() []string {
	vs := make([]string, len(f.Options))
	for i, o := range f.Options {
		vs[i] = o.Value
	}
	return vs
}

// CompiledTarget is a validated Target.
type CompiledTarget struct {
	Path roundtrip.Path
	Fn   Fn
	// Value is the scalar of a const target; nil otherwise.
	Value any
	Sep   string
	// Refs are the answer ids the target references, sorted; empty for a hand-written const.
	Refs []string
	// Only is the value of the foundation's own answer the target is written for; empty writes it for any.
	Only string
	// Block is the mapping the target writes as one unit: a hand edit inside it pins every target of the block.
	Block roundtrip.Path
	// Element is the keyed element the target writes into the list at Path; nil otherwise.
	Element *CompiledElement
	// Each is the path written below every loaded element of the list at Path; nil otherwise.
	Each roundtrip.Path
	// Within is the prefix of Each that an element must hold as a mapping for Each to be written there.
	Within roundtrip.Path
	// Requires are answer ids that must resolve for the target to render, sorted; nil without any.
	Requires []string
	// Mechanism is withheld as a whole when one of its elements collides with a foreign one; empty for none.
	Mechanism string
	// When must all hold for the target to render; nil for a declared foundation's target (ADR 0036).
	When []TargetCondition
	// Replaces writes over the unconditional target at the same path, which then does not render.
	Replaces bool
	// Features are the features gating the foundation, question or row the target was compiled from; nil when none.
	Features []string
	// Owners are the chart's features whose keys hold the target's path; with a role the target renders only while one
	// is on (ADR 0044). Nil when no feature owns the path.
	Owners  []string
	tpls    []*template.Template
	argRefs [][]string
}

// Templates are the parsed args of a tpl, join or copy target, in order; nil for const.
func (t CompiledTarget) Templates() []*template.Template {
	return t.tpls
}

// ArgRefs are the sorted answer ids each of Templates references, in the same order.
func (t CompiledTarget) ArgRefs() [][]string {
	return t.argRefs
}

// unconditional reports whether t renders whatever the answers' values: no When, Only or Replaces, and a plain leaf.
func (t CompiledTarget) unconditional() bool {
	return len(t.When) == 0 && t.Only == "" && !t.Replaces && t.Element == nil && t.Each == nil
}

// Holds reports whether t's When and Only hold over the resolved answers; owner is the id of the foundation that
// writes t. A target without either always holds.
func (t CompiledTarget) Holds(owner string, answers map[string]any) bool {
	return !slices.ContainsFunc(t.conditions(owner), func(c TargetCondition) bool { return !c.Holds(answers) })
}

// conditions are t's When plus its Only, a condition on owner, the id of the foundation that writes it.
func (t CompiledTarget) conditions(owner string) []TargetCondition {
	cs := slices.Clone(t.When)
	if t.Only != "" {
		cs = append(cs, TargetCondition{ID: owner, Equals: t.Only})
	}
	return cs
}

// CompiledFoundations returns the declared foundations, the synthetic infra.* ones and the feature questions,
// compiled, in bundle order.
func (b Bundle) CompiledFoundations() []CompiledFoundation {
	return slices.Clone(b.foundations)
}

// Foundation returns the compiled foundation id, synthetic ones included; false when the bundle has none.
func (b Bundle) Foundation(id string) (CompiledFoundation, bool) {
	i := slices.IndexFunc(b.foundations, func(f CompiledFoundation) bool { return f.ID == id })
	if i < 0 {
		return CompiledFoundation{}, false
	}
	return b.foundations[i], true
}

// targetFieldLabels are the Stage 1 labels of the reserved refs, as ui/src/stages/Target.tsx shows them.
var targetFieldLabels = map[string]string{
	FieldTargetEnvironment: "Environment",
	RefTargetRelease:       "Release name",
	RefTargetNamespace:     "Namespace",
}

// AnswerLabel is the label and stage of answer id: a compiled foundation, synthetic ones included, or a reserved ref
// (a Stage 1 field). False when the bundle knows neither.
func (b Bundle) AnswerLabel(id string) (string, Stage, bool) {
	if l, ok := targetFieldLabels[id]; ok {
		return l, StageTarget, true
	}
	f, ok := b.Foundation(id)
	return f.label, f.Stage, ok
}

// FoundationOrder lists the foundation ids so that each comes after the answers its Refs name; ties
// keep declaration order.
func (b Bundle) FoundationOrder() []string {
	return slices.Clone(b.order)
}

// Check returns why v is not a valid answer of pattern type t, without echoing v; nil when it is valid.
// A choice has no pattern and always fails here: CompiledFoundation.Check checks it against its options.
func (t FoundationType) Check(v any) error {
	switch t {
	case TypeBool:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("must be true or false")
		}
		return nil
	case TypeCredentialTypes:
		return checkCredentialTypes(v)
	case TypeNumber:
		return checkNumber(v)
	case TypeInteger:
		return checkInteger(v)
	case TypeStringList:
		return checkStringList(v)
	case TypeServiceTable:
		return checkServiceTable(v)
	case TypePodSelectors:
		return checkPodSelectors(v)
	}
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("must be a string")
	}
	switch t {
	case TypeString:
		if !plainLine.MatchString(s) {
			return fmt.Errorf(`must be a single non-empty line without leading or trailing spaces, control characters, '"', '\', '<' or '>'`)
		}
	case TypeHostname, TypeDomain:
		if len(s) > maxHostnameLength || !hostname.MatchString(s) {
			return fmt.Errorf("must be a host name of lowercase letters, digits, '-' and '.', at most %d characters", maxHostnameLength)
		}
		if t == TypeDomain && !strings.Contains(s, ".") {
			return fmt.Errorf("must be a domain of at least two labels")
		}
	case TypeSecretName:
		if len(s) > maxHostnameLength || !hostname.MatchString(s) {
			return fmt.Errorf("must be a Secret name of lowercase letters, digits, '-' and '.', at most %d characters", maxHostnameLength)
		}
	case TypeResourceName:
		if len(s) > maxHostnameLength || !hostname.MatchString(s) {
			return fmt.Errorf("must be a Kubernetes name of lowercase letters, digits, '-' and '.', at most %d characters", maxHostnameLength)
		}
	case TypeDID:
		if !did.MatchString(s) {
			return fmt.Errorf("must be a DID: did:<method>:<identifier>, the method of lowercase letters and digits, the identifier of letters, digits, '.', '_', '-', %%XX escapes and ':', not ending in ':'")
		}
	case TypeURL:
		return checkURL(s)
	case TypeEmail:
		return checkEmail(s)
	case TypePort:
		if n, err := strconv.Atoi(s); !port.MatchString(s) || err != nil || n > maxPort {
			return fmt.Errorf("must be a port number from 1 to %d, without leading zeros", maxPort)
		}
	case TypeDBName:
		if !dbName.MatchString(s) {
			return fmt.Errorf("must be a database identifier: a letter or '_', then letters, digits and '_', at most 63 characters")
		}
	case TypeMongoDatabase:
		if len(s) > maxMongoDatabaseLength || !mongoDB.MatchString(s) {
			return fmt.Errorf(`must be a MongoDB database name of at most %d bytes, without spaces, control characters or any of / \ . " $ * < > : | ? # %%`, maxMongoDatabaseLength)
		}
	case TypeMongoUser:
		if !mongoUser.MatchString(s) {
			return fmt.Errorf("must be a MongoDB user name without whitespace, control characters or any of @ : / ? # [ ] %%")
		}
	case TypeSecretKey:
		if len(s) > maxSecretKeyLength || !secretKey.MatchString(s) {
			return fmt.Errorf("must be a Secret key of letters, digits, '-', '_' and '.', at most %d characters", maxSecretKeyLength)
		}
	case TypeRealm:
		if len(s) > maxRealmLength || !secretKey.MatchString(s) {
			return fmt.Errorf("must be a realm name of letters, digits, '-', '_' and '.', at most %d characters", maxRealmLength)
		}
	case TypeQuantity:
		if !quantity.MatchString(s) {
			return fmt.Errorf("must be a whole storage size such as 10Gi: a number without leading zeros and an optional suffix Ki, Mi, Gi, Ti, Pi, Ei, k, M, G, T, P or E")
		}
	case TypeChoice:
		return fmt.Errorf("a %s is checked against its foundation's options", t)
	default:
		return fmt.Errorf("type %q is unknown", t)
	}
	return nil
}

// IsString reports whether answers of t are strings, which a template may interpolate.
func (t FoundationType) IsString() bool {
	return t != TypeBool && t != TypeCredentialTypes && !t.IsNumeric() && t != TypeStringList && t != TypeServiceTable && t != TypePodSelectors
}

// IsNumeric reports whether answers of t are numbers, which a value rule reads and a minimum bounds.
func (t FoundationType) IsNumeric() bool {
	return t == TypeNumber || t == TypeInteger
}

// checkNumber accepts the finite numbers yaml.v3, encoding/json and the loader decode a scalar to.
func checkNumber(v any) error {
	switch n := v.(type) {
	case int, int64, uint64:
		return nil
	case float64:
		if !math.IsInf(n, 0) && !math.IsNaN(n) {
			return nil
		}
	}
	return fmt.Errorf("must be a finite number")
}

// checkInteger accepts a whole number within ±maxExactInteger; encoding/json decodes one to a float64.
func checkInteger(v any) error {
	n, ok := numberValue(v)
	if checkNumber(v) != nil || !ok || n != math.Trunc(n) || math.Abs(n) > maxExactInteger {
		return fmt.Errorf("must be a whole number between -%d and %d", int64(maxExactInteger), int64(maxExactInteger))
	}
	return nil
}

// numberValue is v as a float64 when it is one of the numbers checkNumber accepts.
func numberValue(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// Keys of a podSelectors entry.
const (
	PodSelectorNamespace = "namespace"
	PodSelectorLabels    = "podLabels"
)

// checkPodSelectors accepts a list of {namespace, podLabels} peers, each naming a namespace and at least one label.
func checkPodSelectors(v any) error {
	list, ok := v.([]any)
	if !ok {
		return fmt.Errorf("must be a list of {%s, %s} mappings", PodSelectorNamespace, PodSelectorLabels)
	}
	if len(list) > maxStringListItems {
		return fmt.Errorf("must list at most %d entries", maxStringListItems)
	}
	for i, e := range list {
		m, ok := e.(map[string]any)
		if !ok || len(m) != 2 {
			return fmt.Errorf("[%d] must be a mapping with exactly %s and %s", i, PodSelectorNamespace, PodSelectorLabels)
		}
		if ns, ok := m[PodSelectorNamespace].(string); !ok || !namespaceName.MatchString(ns) {
			return fmt.Errorf("[%d].%s must be a namespace name: lower-case letters, digits and '-'", i, PodSelectorNamespace)
		}
		labels, ok := m[PodSelectorLabels].(map[string]any)
		if !ok || len(labels) == 0 {
			return fmt.Errorf("[%d].%s must map at least one label to its value", i, PodSelectorLabels)
		}
		for k, lv := range labels {
			s, ok := lv.(string)
			if !labelKey.MatchString(k) || !ok || len(s) > maxLabelValueLength || !labelValue.MatchString(s) {
				return fmt.Errorf("[%d].%s holds a label that is not a valid Kubernetes label key and value", i, PodSelectorLabels)
			}
		}
	}
	return nil
}

// checkStringList accepts what yaml.v3 and encoding/json decode a list of strings to: []any of non-empty strings.
func checkStringList(v any) error {
	list, ok := v.([]any)
	if !ok {
		return fmt.Errorf("must be a list of strings")
	}
	if len(list) > maxStringListItems {
		return fmt.Errorf("must list at most %d entries", maxStringListItems)
	}
	for i, e := range list {
		// Entries meet the string answer's check, so a byte-patching writer never meets a line break.
		if s, ok := e.(string); !ok || !plainLine.MatchString(s) {
			return fmt.Errorf(`[%d] must be a single non-empty line without leading or trailing spaces, control characters, '"', '\', '<' or '>'`, i)
		}
	}
	return nil
}

func checkURL(s string) error {
	const want = "must be an absolute http or https URL with a host, without user info, fragment, spaces, control characters, '\"', '\\', '<' or '>'"
	if len(s) > maxURLLength {
		return fmt.Errorf("must be a URL of at most %d bytes", maxURLLength)
	}
	if !plainLine.MatchString(s) || strings.ContainsFunc(s, unicode.IsSpace) || strings.Contains(s, "#") {
		return errors.New(want)
	}
	u, err := url.Parse(s)
	if err != nil || !slices.Contains(urlSchemes, u.Scheme) || u.Hostname() == "" || u.User != nil {
		return errors.New(want)
	}
	return nil
}

func checkEmail(s string) error {
	local, domain, ok := strings.Cut(s, "@")
	if !ok || len(local) > maxEmailLocalLength || !emailLocal.MatchString(local) {
		return fmt.Errorf("must be an e-mail address local@domain, the local part at most %d letters, digits and '.', '_', '%%', '+', '-'", maxEmailLocalLength)
	}
	if TypeDomain.Check(domain) != nil {
		return fmt.Errorf("must be an e-mail address whose domain has at least two labels of lowercase letters, digits and '-'")
	}
	labels := strings.Split(domain, idSeparator)
	reserved := slices.Contains(reservedMailTLDs, labels[len(labels)-1]) ||
		slices.ContainsFunc(reservedMailDomains, func(d string) bool { return domain == d || strings.HasSuffix(domain, idSeparator+d) })
	if reserved {
		return fmt.Errorf("must not use an RFC 2606 example or test domain, which no mail reaches")
	}
	return nil
}

// checkServiceTable checks a services table's rows on their own: shape, defaults and unique ids. The checks against
// the bundle's hosts and seeds are CompiledServices.CheckTable's, which a compiled serviceTable answer runs instead.
func checkServiceTable(v any) error {
	rows, err := ParseServiceRows(v)
	if err != nil {
		return err
	}
	if len(rows) > maxServiceRows {
		return fmt.Errorf("must list at most %d services", maxServiceRows)
	}
	for i, r := range rows {
		if j := slices.IndexFunc(rows[:i], func(o ServiceRow) bool { return o.ID == r.ID }); j >= 0 {
			return fmt.Errorf("[%d].%s repeats the id of [%d]", i, ServiceFieldID, j)
		}
	}
	return nil
}

// checkCredentialTypes accepts what yaml.v3 and encoding/json decode a list of mappings to: []any of map[string]any.
func checkCredentialTypes(v any) error {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return fmt.Errorf("must be a non-empty list of credential types")
	}
	if len(list) > maxCredentialTypes {
		return fmt.Errorf("must list at most %d credential types", maxCredentialTypes)
	}
	seen := map[string]bool{}
	for i, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			return fmt.Errorf("[%d] must be a mapping with %s and an optional %s", i, CredentialTypeKey, CredentialDescriptionKey)
		}
		for k := range m {
			if k != CredentialTypeKey && k != CredentialDescriptionKey {
				return fmt.Errorf("[%d] has a key other than %s and %s", i, CredentialTypeKey, CredentialDescriptionKey)
			}
		}
		typ, ok := m[CredentialTypeKey].(string)
		if !ok || !credentialType.MatchString(typ) {
			return fmt.Errorf("[%d].%s must start with a letter, followed by letters, digits, '.', '_' and '-'", i, CredentialTypeKey)
		}
		if seen[typ] {
			return fmt.Errorf("[%d].%s repeats an earlier type", i, CredentialTypeKey)
		}
		seen[typ] = true
		if d, ok := m[CredentialDescriptionKey]; ok {
			if err := TypeString.Check(d); err != nil {
				return fmt.Errorf("[%d].%s %w", i, CredentialDescriptionKey, err)
			}
		}
	}
	return nil
}

// compileFoundations validates the foundations list against the resources table and returns the list compiled
// with its topological order. Its elements are checked against the lists table with the infrastructure's.
func compileFoundations(fs []Foundation, table *ResourceTable, topLevelKeys []string) ([]CompiledFoundation, []string, error) {
	if len(fs) == 0 {
		return nil, nil, checkResources(table, nil, topLevelKeys)
	}
	compiled := make([]CompiledFoundation, len(fs))
	for i, f := range fs {
		c, err := compileFoundation(f, topLevelKeys)
		if err != nil {
			return nil, nil, fmt.Errorf("foundations[%d] (%s): %w", i, f.ID, err)
		}
		if j := slices.IndexFunc(compiled[:i], func(o CompiledFoundation) bool { return o.ID == f.ID }); j >= 0 {
			return nil, nil, fmt.Errorf("foundations[%d]: id %q is already declared by foundations[%d]", i, f.ID, j)
		}
		compiled[i] = c
	}
	if err := checkIDNesting(compiled); err != nil {
		return nil, nil, err
	}
	if err := checkResources(table, compiled, topLevelKeys); err != nil {
		return nil, nil, err
	}
	if err := addResourceTargets(compiled, table); err != nil {
		return nil, nil, err
	}
	if err := checkRefs(compiled); err != nil {
		return nil, nil, err
	}
	if err := checkTargetPaths(compiled); err != nil {
		return nil, nil, err
	}
	order, err := topoOrder(compiled)
	if err != nil {
		return nil, nil, err
	}
	return compiled, order, nil
}

func compileFoundation(f Foundation, topLevelKeys []string) (CompiledFoundation, error) {
	if err := checkID(f.ID); err != nil {
		return CompiledFoundation{}, err
	}
	if !slices.Contains(knownStages, f.Stage) {
		return CompiledFoundation{}, fmt.Errorf("stage %q is unknown", f.Stage)
	}
	if !slices.Contains(knownTypes, f.Type) {
		return CompiledFoundation{}, fmt.Errorf("type %q is unknown", f.Type)
	}
	if f.Label == "" {
		return CompiledFoundation{}, fmt.Errorf("label is missing")
	}
	group := f.Group
	if group == "" {
		group = GroupNetwork
	}
	if !slices.Contains(knownFoundationGroups, group) {
		return CompiledFoundation{}, fmt.Errorf("group %q is unknown", f.Group)
	}
	if err := checkOptions(f); err != nil {
		return CompiledFoundation{}, err
	}
	// Default, DefaultWhen and Prefix are string templates and comparisons; they cannot make or check a bool or a list.
	if !f.Type.IsString() && (f.Default != "" || f.DefaultWhen != nil || f.Prefix != "") {
		return CompiledFoundation{}, fmt.Errorf("a %s takes no default, defaultWhen or prefix", f.Type)
	}
	c := CompiledFoundation{ID: f.ID, Stage: f.Stage, Type: f.Type, Group: group, Options: f.Options, Features: f.Features, label: f.Label}
	if f.DefaultWhen != nil && f.Default == "" {
		return CompiledFoundation{}, fmt.Errorf("defaultWhen needs a default")
	}
	if f.Prefix != "" {
		t, refs, err := parseTemplate(f.ID+":prefix", f.Prefix)
		if err != nil {
			return CompiledFoundation{}, fmt.Errorf("prefix: %w", err)
		}
		if len(refs) == 0 {
			return CompiledFoundation{}, fmt.Errorf("prefix references no answer")
		}
		if _, reserved := splitReserved(refs); len(reserved) > 0 {
			return CompiledFoundation{}, fmt.Errorf("prefix references the reserved %s, which only a default may read", reserved[0])
		}
		c.prefix, c.prefixRefs = t, refs
	}
	var entries []defaultEntry
	if f.Default != "" {
		entries = []defaultEntry{{name: "default", value: f.Default, when: f.DefaultWhen}}
	}
	if err := c.setDefaults(entries, false); err != nil {
		return CompiledFoundation{}, err
	}
	for i, t := range f.Targets {
		ct, err := compileTarget(f.ID, t, nil, topLevelKeys)
		if err != nil {
			return CompiledFoundation{}, fmt.Errorf("targets[%d]: %w", i, err)
		}
		ct.Features = c.Features
		c.Targets = append(c.Targets, ct)
	}
	return c, nil
}

// defaultEntry is one default as declared: a template, or a constant where the foundation allows one, applied while
// when holds; name says where it is declared.
type defaultEntry struct {
	name, value string
	when        *Condition
}

// setDefaults compiles entries as f's defaults, in order, and recomputes Refs and the default gate. constant allows
// a constant default on a type other than choice.
func (f *CompiledFoundation) setDefaults(entries []defaultEntry, constant bool) error {
	f.defaults = nil
	for _, e := range entries {
		d, err := f.compileDefault(e, constant)
		if err != nil {
			return err
		}
		f.defaults = append(f.defaults, d)
	}
	f.updateRefs()
	return nil
}

// compileDefault compiles e for f. A constant must be one of a choice's options, or, where constant allows it, a
// valid answer of f's type.
func (f CompiledFoundation) compileDefault(e defaultEntry, constant bool) (CompiledDefault, error) {
	if !f.Type.IsString() {
		return CompiledDefault{}, fmt.Errorf("a %s takes no default, defaultWhen or prefix", f.Type)
	}
	t, refs, err := parseTemplate(f.ID, e.value)
	if err != nil {
		return CompiledDefault{}, fmt.Errorf("%s: %w", e.name, err)
	}
	switch {
	case len(refs) > 0:
	case f.Type == TypeChoice && !slices.Contains(f.optionValues(), e.value):
		return CompiledDefault{}, fmt.Errorf("%s %q is not one of the options", e.name, e.value)
	case f.Type == TypeChoice:
	// A constant default would hide a typo in a derived one, unless a mode already gates every target of the answer.
	case !constant:
		return CompiledDefault{}, fmt.Errorf("%s references no answer", e.name)
	default:
		if err := f.Type.Check(e.value); err != nil {
			return CompiledDefault{}, fmt.Errorf("%s %q %w", e.name, e.value, err)
		}
	}
	d := CompiledDefault{tpl: t, source: e.value}
	d.refs, _ = splitReserved(refs)
	gate := map[string]bool{}
	for _, r := range refs {
		gate[r] = true
	}
	if w := e.when; w != nil {
		if w.ID == "" {
			return CompiledDefault{}, fmt.Errorf("defaultWhen: id is missing")
		}
		if (w.Equals == "") == !w.Set {
			return CompiledDefault{}, fmt.Errorf("defaultWhen: give exactly one of equals and set: true")
		}
		d.When = &Condition{ID: w.ID, Equals: w.Equals, Set: w.Set}
		gate[w.ID] = true
	}
	d.gate = sortedSet(gate)
	return d, nil
}

// updateRefs recomputes Refs and the default gate from the defaults, AskedWhen and the prefix.
func (f *CompiledFoundation) updateRefs() {
	refs, gate := map[string]bool{}, map[string]bool{}
	for _, d := range f.defaults {
		for _, r := range d.refs {
			refs[r] = true
		}
		if d.When != nil {
			refs[d.When.ID] = true
		}
		for _, r := range d.gate {
			gate[r] = true
		}
	}
	for _, c := range f.AskedWhen {
		refs[c.ID], gate[c.ID] = true, true
	}
	f.defaultGate = sortedSet(gate)
	for _, r := range f.prefixRefs {
		refs[r] = true
	}
	f.Refs = sortedSet(refs)
}

// setOwners records on each compiled target (declared, infrastructure and question) the features of b's chart whose
// keys hold its path, so a target writing into a feature's subtree stops when that feature is off. A feature the
// target's mode excludes is no owner: that mode takes the feature's paths over (ADR 0040).
func setOwners(b *Bundle) {
	excluded := map[TargetCondition][]string{}
	for _, d := range b.Infrastructure {
		for _, m := range d.Modes {
			excluded[TargetCondition{ID: InfraModeID(d.ID), Equals: m.ID}] = m.Excluded
		}
	}
	type owned struct {
		id   string
		keys []roundtrip.Path
	}
	var features []owned
	for _, f := range b.Features {
		if f.Chart != b.Chart {
			continue
		}
		o := owned{id: f.ID}
		for _, k := range f.Keys {
			// checkKeys has parsed every key already.
			p, _ := roundtrip.ParsePath(k)
			o.keys = append(o.keys, p)
		}
		features = append(features, o)
	}
	for i := range b.foundations {
		for j := range b.foundations[i].Targets {
			t := &b.foundations[i].Targets[j]
			for _, f := range features {
				if slices.ContainsFunc(t.When, func(c TargetCondition) bool { return slices.Contains(excluded[c], f.id) }) {
					continue
				}
				if slices.ContainsFunc(f.keys, func(k roundtrip.Path) bool { return slices.Equal(t.Path, k) || isUnder(t.Path, k) }) {
					t.Owners = append(t.Owners, f.id)
				}
			}
		}
	}
	if b.services != nil {
		setServiceOwners(b.services, func(p roundtrip.Path) []string {
			var ids []string
			for _, f := range features {
				if slices.ContainsFunc(f.keys, func(k roundtrip.Path) bool { return slices.Equal(p, k) || isUnder(p, k) }) {
					ids = append(ids, f.id)
				}
			}
			return ids
		})
	}
}

// checkFoundationFeatures refuses a foundation feature id that is repeated, and any foundation or target feature id
// that names no catalogue feature of chart.
func checkFoundationFeatures(fs []CompiledFoundation, features []Feature, chart string) error {
	known := func(id string) error { return checkFeatureID(features, chart, id) }
	for i, f := range fs {
		for j, id := range f.Features {
			if err := known(id); err != nil {
				return fmt.Errorf("foundations[%d] (%s): features[%d]: %w", i, f.ID, j, err)
			}
			if slices.Index(f.Features, id) < j {
				return fmt.Errorf("foundations[%d] (%s): features[%d]: %s is already listed", i, f.ID, j, id)
			}
		}
		for j, t := range f.Targets {
			for k, id := range t.Features {
				if err := known(id); err != nil {
					return fmt.Errorf("foundations[%d] (%s): targets[%d]: features[%d]: %w", i, f.ID, j, k, err)
				}
			}
		}
	}
	return nil
}

// checkFeatureID refuses an id that names no catalogue feature of chart.
func checkFeatureID(catalogue []Feature, chart, id string) error {
	k := slices.IndexFunc(catalogue, func(c Feature) bool { return c.ID == id })
	switch {
	case k < 0:
		return fmt.Errorf("%q names no feature of the catalogue", id)
	case catalogue[k].Chart != chart:
		return fmt.Errorf("%s is a feature of chart %s, not %s", id, catalogue[k].Chart, chart)
	}
	return nil
}

// checkOptions requires options with distinct values and labels on a choice and refuses them elsewhere.
func checkOptions(f Foundation) error {
	if f.Type != TypeChoice {
		if len(f.Options) > 0 {
			return fmt.Errorf("options are only allowed on a %s", TypeChoice)
		}
		return nil
	}
	if len(f.Options) == 0 {
		return fmt.Errorf("a %s needs options", TypeChoice)
	}
	seen := map[string]bool{}
	for i, o := range f.Options {
		switch {
		case o.Value == "":
			return fmt.Errorf("options[%d]: value is missing", i)
		case o.Label == "":
			return fmt.Errorf("options[%d]: label is missing", i)
		case seen[o.Value]:
			return fmt.Errorf("options[%d]: value %q is already declared", i, o.Value)
		}
		seen[o.Value] = true
	}
	return nil
}

func checkID(id string) error {
	if id == "" {
		return fmt.Errorf("id is missing")
	}
	for _, s := range strings.Split(id, ".") {
		if !idSegment.MatchString(s) {
			return fmt.Errorf("id %q: segment %q is not a letter or '_' followed by letters, digits and '_'", id, s)
		}
	}
	return nil
}

// compileTarget compiles t, written by foundation id while every condition of when holds.
func compileTarget(id string, t Target, when []TargetCondition, topLevelKeys []string) (CompiledTarget, error) {
	p, err := roundtrip.ParsePath(t.Path)
	if err != nil {
		return CompiledTarget{}, err
	}
	if len(p) == 0 {
		return CompiledTarget{}, fmt.Errorf("path is missing")
	}
	if k, ok := p[0].Key(); !ok || !slices.Contains(topLevelKeys, k) {
		return CompiledTarget{}, fmt.Errorf("path %q: root is not in topLevelKeys", t.Path)
	}
	c := CompiledTarget{Path: p, Fn: t.Fn, Sep: t.Sep, Mechanism: t.Mechanism, When: slices.Clone(when)}
	if t.Sep != "" && t.Fn != FnJoin {
		return CompiledTarget{}, fmt.Errorf("sep is only allowed on %s targets", FnJoin)
	}
	if c.Requires, err = compileRequires(t.Requires); err != nil {
		return CompiledTarget{}, err
	}
	if t.Mechanism != "" && t.Element == nil {
		return CompiledTarget{}, fmt.Errorf("mechanism is only allowed on an element target")
	}
	if t.Element != nil {
		return compileElementTarget(id, t, c)
	}
	if t.Each != "" {
		if c.Each, c.Within, err = compileEach(t.Each, t.Within); err != nil {
			return CompiledTarget{}, err
		}
	} else if t.Within != "" {
		return CompiledTarget{}, fmt.Errorf("within is only allowed with each")
	}
	switch t.Fn {
	case FnConst:
		if len(c.Requires) == 0 && len(c.When) == 0 && !slices.ContainsFunc(p, func(s roundtrip.Segment) bool { _, ok := s.Index(); return ok }) {
			return CompiledTarget{}, fmt.Errorf("%s is only allowed under a list index, which completes an owned list, under a mode condition, or with requires", FnConst)
		}
		if len(t.Args) != 1 || !isScalar(t.Args[0]) {
			return CompiledTarget{}, fmt.Errorf("%s takes exactly one scalar arg", FnConst)
		}
		if s, ok := t.Args[0].(string); ok && strings.Contains(s, "{{") {
			return CompiledTarget{}, fmt.Errorf("%s is written verbatim and cannot reference an answer", FnConst)
		}
		c.Value = t.Args[0]
		return c, nil
	case FnTpl, FnCopy, FnInt:
		if len(t.Args) != 1 {
			return CompiledTarget{}, fmt.Errorf("%s takes exactly one template arg", t.Fn)
		}
	case FnJoin:
		if len(t.Args) == 0 {
			return CompiledTarget{}, fmt.Errorf("%s takes at least one template arg", t.Fn)
		}
	default:
		return CompiledTarget{}, fmt.Errorf("fn %q is unknown", t.Fn)
	}
	refs := map[string]bool{}
	for i, a := range t.Args {
		s, ok := a.(string)
		if !ok {
			return CompiledTarget{}, fmt.Errorf("args[%d] is not a template string", i)
		}
		tpl, r, err := parseTemplate(fmt.Sprintf("%s:%s", id, t.Path), s)
		if err != nil {
			return CompiledTarget{}, fmt.Errorf("args[%d]: %w", i, err)
		}
		if len(r) == 0 {
			return CompiledTarget{}, fmt.Errorf("args[%d] references no answer", i)
		}
		if _, reserved := splitReserved(r); len(reserved) > 0 {
			return CompiledTarget{}, fmt.Errorf("args[%d] references the reserved %s, which only a default may read", i, reserved[0])
		}
		if t.Fn == FnCopy && !isSingleField(tpl) {
			return CompiledTarget{}, fmt.Errorf("%s takes one {{ .id }} action and no text", FnCopy)
		}
		c.tpls = append(c.tpls, tpl)
		c.argRefs = append(c.argRefs, r)
		for _, id := range r {
			refs[id] = true
		}
	}
	c.Refs = sortedSet(refs)
	return c, nil
}

// compileRequires refuses a malformed, reserved or repeated id and returns ids sorted; nil without any.
func compileRequires(ids []string) ([]string, error) {
	set := map[string]bool{}
	for i, id := range ids {
		if err := checkID(id); err != nil {
			return nil, fmt.Errorf("requires[%d]: %w", i, err)
		}
		if slices.Contains(reservedRefs, id) {
			return nil, fmt.Errorf("requires[%d]: %s is a reserved ref, not an answer", i, id)
		}
		if set[id] {
			return nil, fmt.Errorf("requires[%d]: %s is already listed", i, id)
		}
		set[id] = true
	}
	return sortedSet(set), nil
}

// compileEach parses an each path and its within prefix: mapping keys only, so every element is addressed the same
// way. An empty within is each's parent.
func compileEach(s, within string) (roundtrip.Path, roundtrip.Path, error) {
	p, err := roundtrip.ParsePath(s)
	if err != nil {
		return nil, nil, fmt.Errorf("each: %w", err)
	}
	if len(p) == 0 {
		return nil, nil, fmt.Errorf("each is empty")
	}
	if slices.ContainsFunc(p, func(s roundtrip.Segment) bool { _, ok := s.Index(); return ok }) {
		return nil, nil, fmt.Errorf("each %q: an index is not allowed below an element", s)
	}
	if within == "" {
		return p, p[:len(p)-1], nil
	}
	w, err := roundtrip.ParsePath(within)
	if err != nil {
		return nil, nil, fmt.Errorf("within: %w", err)
	}
	if len(w) >= len(p) || !hasPathPrefix(p, w) {
		return nil, nil, fmt.Errorf("within %q is not a proper prefix of each %q", within, s)
	}
	return p, w, nil
}

// splitReserved splits sorted refs into foundation answer ids and reserved refs, each nil when empty.
func splitReserved(refs []string) (answers, reserved []string) {
	for _, r := range refs {
		if slices.Contains(reservedRefs, r) {
			reserved = append(reserved, r)
		} else {
			answers = append(answers, r)
		}
	}
	return answers, reserved
}

func isScalar(v any) bool {
	switch v.(type) {
	case string, bool, int, float64:
		return true
	}
	return false
}

// parseTemplate parses s and returns the answer ids it references. Only text, {{ .id }} and
// {{ fullname .id "chart" }} actions are allowed, so the references read from the parse tree are complete.
func parseTemplate(name, s string) (*template.Template, []string, error) {
	t, err := template.New(name).Option("missingkey=error").Funcs(templateFuncs).Parse(s)
	if err != nil {
		return nil, nil, err
	}
	refs := map[string]bool{}
	for _, n := range t.Root.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
		case *parse.ActionNode:
			f := fieldOf(n)
			if f == nil {
				f = fullnameField(n)
			}
			if f == nil {
				return nil, nil, fmt.Errorf(`action %s: only {{ .id }} is allowed, or {{ %s .id "chart" }}`, n, fullnameFunc)
			}
			refs[strings.Join(f.Ident, ".")] = true
		default:
			return nil, nil, fmt.Errorf("%s: only text and {{ .id }} actions are allowed", n)
		}
	}
	return t, sortedSet(refs), nil
}

// fieldOf returns the field of an action that is exactly {{ .a.b }}; nil otherwise.
func fieldOf(n *parse.ActionNode) *parse.FieldNode {
	if len(n.Pipe.Decl) > 0 || len(n.Pipe.Cmds) != 1 || len(n.Pipe.Cmds[0].Args) != 1 {
		return nil
	}
	f, _ := n.Pipe.Cmds[0].Args[0].(*parse.FieldNode)
	return f
}

// fullnameField returns the field of an action that is exactly {{ fullname .a.b "chart" }}; nil otherwise.
func fullnameField(n *parse.ActionNode) *parse.FieldNode {
	if len(n.Pipe.Decl) > 0 || len(n.Pipe.Cmds) != 1 {
		return nil
	}
	args := n.Pipe.Cmds[0].Args
	if len(args) != 3 {
		return nil
	}
	if fn, ok := args[0].(*parse.IdentifierNode); !ok || fn.Ident != fullnameFunc {
		return nil
	}
	if _, ok := args[2].(*parse.StringNode); !ok {
		return nil
	}
	f, _ := args[1].(*parse.FieldNode)
	return f
}

func isSingleField(t *template.Template) bool {
	nodes := t.Root.Nodes
	if len(nodes) != 1 {
		return false
	}
	a, ok := nodes[0].(*parse.ActionNode)
	return ok && fieldOf(a) != nil
}

// checkIDNesting refuses an id that is a segment prefix of another or nests with a reserved ref: the template
// namespace nests ids, so domain could not be both a value and the parent of domain.base.
func checkIDNesting(fs []CompiledFoundation) error {
	for i, f := range fs {
		for _, r := range reservedRefs {
			if f.ID == r || strings.HasPrefix(r, f.ID+".") || strings.HasPrefix(f.ID, r+".") {
				return fmt.Errorf("foundations[%d]: id %q collides with the reserved ref %s", i, f.ID, r)
			}
		}
		for j, o := range fs {
			if strings.HasPrefix(o.ID, f.ID+".") {
				return fmt.Errorf("foundations[%d]: id %q is a prefix of foundations[%d] %q", i, f.ID, j, o.ID)
			}
		}
	}
	return nil
}

// checkRefs refuses a reference to an undeclared id, a list referenced other than by copy, a bool other than by copy
// or an element, and a
// defaultWhen or when comparing a choice with a value it does not offer; topoOrder refuses a foundation that depends
// on its own answer.
func checkRefs(fs []CompiledFoundation) error {
	find := func(id string) (CompiledFoundation, bool) {
		i := slices.IndexFunc(fs, func(f CompiledFoundation) bool { return f.ID == id })
		if i < 0 {
			return CompiledFoundation{}, false
		}
		return fs[i], true
	}
	// check refuses ref r from where unless it names a declared answer, a string one unless anyType, or a bool if
	// boolText: an element's value is text, so a bool renders there as true or false.
	check := func(i int, where, r string, anyType, boolText bool) error {
		o, ok := find(r)
		if !ok {
			return fmt.Errorf("foundations[%d] (%s): %s references unknown answer %q", i, fs[i].ID, where, r)
		}
		if !anyType && !o.Type.IsString() && !(boolText && o.Type == TypeBool) {
			return fmt.Errorf("foundations[%d] (%s): %s references %s, a %s, which only a %s target may take", i, fs[i].ID, where, r, o.Type, FnCopy)
		}
		return nil
	}
	for i, f := range fs {
		for _, d := range f.defaults {
			for _, r := range d.refs {
				if err := check(i, "default", r, false, false); err != nil {
					return err
				}
			}
			if w := d.When; w != nil {
				if err := check(i, "defaultWhen", w.ID, w.Set, false); err != nil {
					return err
				}
				if o, _ := find(w.ID); !w.Set && o.Type == TypeChoice && !slices.Contains(o.optionValues(), w.Equals) {
					return fmt.Errorf("foundations[%d] (%s): defaultWhen: %q is not an option of %s", i, f.ID, w.Equals, w.ID)
				}
			}
		}
		for _, r := range f.prefixRefs {
			if err := check(i, "prefix", r, false, false); err != nil {
				return err
			}
		}
		for j, t := range f.Targets {
			for _, r := range t.Refs {
				if err := check(i, fmt.Sprintf("targets[%d]", j), r, t.Fn == FnCopy, t.Element != nil); err != nil {
					return err
				}
			}
			for _, r := range t.Requires {
				if err := check(i, fmt.Sprintf("targets[%d] requires", j), r, true, false); err != nil {
					return err
				}
			}
			for _, c := range t.When {
				if err := check(i, fmt.Sprintf("targets[%d] when", j), c.ID, true, false); err != nil {
					return err
				}
				// TargetCondition.Holds compares with a string, so a condition on a bool or a list never holds.
				if o, _ := find(c.ID); !o.Type.IsString() {
					return fmt.Errorf("foundations[%d] (%s): targets[%d] when: %s is a %s; a condition compares a string answer", i, f.ID, j, c.ID, o.Type)
				} else if o.Type == TypeChoice && !slices.Contains(o.optionValues(), c.Equals) {
					return fmt.Errorf("foundations[%d] (%s): targets[%d] when: %q is not an option of %s", i, f.ID, j, c.Equals, c.ID)
				}
			}
		}
	}
	return nil
}

// checkTargetPaths refuses a path written twice, unless the two targets are exclusive (both condition one id on
// distinct values, Only being a condition on the target's own foundation) or one replaces the other, unconditional
// one; a replacing target without an unconditional one; a path that is a prefix of another (every leaf is a scalar),
// a prefix used both as a list and as a mapping, a list whose indices are not 0..n-1, a list both indexed and
// written per element, and overlapping each paths.
func checkTargetPaths(fs []CompiledFoundation) error {
	type where struct{ f, t int }
	// leaves lists every target writing a path; only exclusive or replacing targets share one.
	leaves := map[string][]where{}
	// interior maps every proper prefix to whether its child segment is an index.
	interior := map[string]bool{}
	indices := map[string]map[int]bool{}
	var lists []string
	// perElement maps each list an element or each target writes into to the first such target.
	perElement := map[string]where{}
	eachPaths := map[string][]roundtrip.Path{}
	for i, f := range fs {
		for j, t := range f.Targets {
			key := t.Path.String()
			// An element or each target's path is a list, so it is a prefix whose child is an index.
			list := t.Element != nil || t.Each != nil
			end := len(t.Path)
			if list {
				end++
			}
			for k := 1; k < end; k++ {
				prefix := t.Path[:k].String()
				idx, isIndex := 0, true
				if k < len(t.Path) {
					idx, isIndex = t.Path[k].Index()
				}
				if was, seen := interior[prefix]; seen && was != isIndex {
					return fmt.Errorf("foundations[%d] (%s): targets[%d]: %q is used both as a list and as a mapping", i, f.ID, j, prefix)
				}
				interior[prefix] = isIndex
				if isIndex && k < len(t.Path) {
					if indices[prefix] == nil {
						indices[prefix] = map[int]bool{}
						lists = append(lists, prefix)
					}
					indices[prefix][idx] = true
				}
			}
			if list {
				if _, ok := perElement[key]; !ok {
					perElement[key] = where{i, j}
				}
				if t.Each != nil {
					for _, o := range eachPaths[key] {
						if hasPathPrefix(o, t.Each) || hasPathPrefix(t.Each, o) {
							return fmt.Errorf("foundations[%d] (%s): targets[%d]: each %q overlaps each %q of the same list %q", i, f.ID, j, t.Each, o, key)
						}
					}
					eachPaths[key] = append(eachPaths[key], t.Each)
				}
				continue
			}
			if k := slices.IndexFunc(leaves[key], func(w where) bool {
				return !mayShare(fs[w.f].ID, fs[w.f].Targets[w.t], f.ID, t)
			}); k >= 0 {
				w := leaves[key][k]
				return fmt.Errorf("foundations[%d] (%s): targets[%d]: path %q is already written by foundations[%d] targets[%d]", i, f.ID, j, key, w.f, w.t)
			}
			leaves[key] = append(leaves[key], where{i, j})
		}
	}
	for i, f := range fs {
		for j, t := range f.Targets {
			if t.Replaces && !slices.ContainsFunc(leaves[t.Path.String()], func(w where) bool { return fs[w.f].Targets[w.t].unconditional() }) {
				return fmt.Errorf("foundations[%d] (%s): targets[%d]: path %q replaces no unconditional foundation target", i, f.ID, j, t.Path)
			}
		}
	}
	for key, ws := range leaves {
		if _, ok := interior[key]; ok {
			w := ws[0]
			return fmt.Errorf("foundations[%d] (%s): targets[%d]: path %q is a prefix of another target's path", w.f, fs[w.f].ID, w.t, key)
		}
	}
	for _, l := range lists {
		if w, ok := perElement[l]; ok {
			return fmt.Errorf("foundations[%d] (%s): targets[%d]: list %q is written per element, so no target may index into it", w.f, fs[w.f].ID, w.t, l)
		}
		for i := range len(indices[l]) {
			if !indices[l][i] {
				return fmt.Errorf("list %q: index %d is missing; an owned list is written whole, from index 0 without gaps", l, i)
			}
		}
	}
	return nil
}

// mayShare reports whether target a of foundation fa and target b of fb may write one leaf: one replaces the other,
// unconditional one, or both condition one id on distinct values, so they never render together.
func mayShare(fa string, a CompiledTarget, fb string, b CompiledTarget) bool {
	return (a.Replaces && b.unconditional()) || (b.Replaces && a.unconditional()) || exclusive(fa, a, fb, b)
}

// exclusive reports whether targets a of fa and b of fb condition one id on distinct values, so never render together.
func exclusive(fa string, a CompiledTarget, fb string, b CompiledTarget) bool {
	ca := a.conditions(fa)
	return slices.ContainsFunc(b.conditions(fb), func(d TargetCondition) bool {
		return slices.ContainsFunc(ca, func(c TargetCondition) bool { return c.ID == d.ID && c.Equals != d.Equals })
	})
}

// hasPathPrefix reports whether q is a segment prefix of p, or equal to it.
func hasPathPrefix(p, q roundtrip.Path) bool {
	return len(q) <= len(p) && slices.Equal(p[:len(q)], q)
}

// topoOrder orders ids after the ids their Refs name, in declaration order otherwise.
func topoOrder(fs []CompiledFoundation) ([]string, error) {
	placed := map[string]bool{}
	order := make([]string, 0, len(fs))
	for len(order) < len(fs) {
		progress := false
		for _, f := range fs {
			ready := !slices.ContainsFunc(f.Refs, func(r string) bool { return !placed[r] })
			if placed[f.ID] || !ready {
				continue
			}
			placed[f.ID] = true
			order = append(order, f.ID)
			progress = true
			break
		}
		if !progress {
			var cycle []string
			for _, f := range fs {
				if !placed[f.ID] {
					cycle = append(cycle, f.ID)
				}
			}
			return nil, fmt.Errorf("foundations: %s depend on each other in a cycle of default, defaultWhen or prefix references", strings.Join(cycle, ", "))
		}
	}
	return order, nil
}

// sortedSet returns the keys of m sorted; nil when m is empty.
func sortedSet(m map[string]bool) []string {
	return slices.Sorted(maps.Keys(m))
}
