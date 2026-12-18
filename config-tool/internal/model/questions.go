package model

import (
	"fmt"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// QuestionType is the declared type of a feature question; each maps onto the FoundationType of its answer.
type QuestionType string

// Question types (ADR 0044).
const (
	QuestionString     QuestionType = "string"
	QuestionURL        QuestionType = "url"
	QuestionBool       QuestionType = "bool"
	QuestionNumber     QuestionType = "number"
	QuestionInteger    QuestionType = "integer"
	QuestionEnum       QuestionType = "enum"
	QuestionStringList QuestionType = "stringList"
	// QuestionSecretRef holds the name of an existing Secret, never its value.
	QuestionSecretRef QuestionType = "secretRef"
	// QuestionServiceTable is the protected-services table (ADR 0046); the protectedServices section renders it.
	QuestionServiceTable QuestionType = "serviceTable"
	// QuestionDID is a DID, checked like the did foundation type.
	QuestionDID QuestionType = "did"
	// QuestionPodSelectors lists NetworkPolicy peers, each a namespace and pod labels.
	QuestionPodSelectors QuestionType = "podSelectors"
)

// questionTypes maps each question type onto the foundation type its answer is checked and rendered as.
var questionTypes = map[QuestionType]FoundationType{
	QuestionString:       TypeString,
	QuestionURL:          TypeURL,
	QuestionBool:         TypeBool,
	QuestionNumber:       TypeNumber,
	QuestionInteger:      TypeInteger,
	QuestionEnum:         TypeChoice,
	QuestionStringList:   TypeStringList,
	QuestionSecretRef:    TypeSecretName,
	QuestionServiceTable: TypeServiceTable,
	QuestionDID:          TypeDID,
	QuestionPodSelectors: TypePodSelectors,
}

// inheritingQuestionTypes are the question types inheritsFrom is allowed on: a derived default is a string template.
var inheritingQuestionTypes = []QuestionType{QuestionString, QuestionURL, QuestionEnum, QuestionSecretRef}

// reservedQuestionID is the local id the feature's own toggle answer <feature>.enabled already takes.
var reservedQuestionID = strings.TrimPrefix(ToggleSuffix, ".")

// FoundationType is the type t's answer is checked and rendered as; false for an unknown type.
func (t QuestionType) FoundationType() (FoundationType, bool) {
	ft, ok := questionTypes[t]
	return ft, ok
}

// FeatureQuestion is one field of a feature's Stage 6 page, as declared in the feature's questions list.
type FeatureQuestion struct {
	// ID is one id segment; the answer is QuestionID(feature, ID).
	ID    string       `yaml:"id"`
	Label string       `yaml:"label"`
	Help  string       `yaml:"help"`
	Type  QuestionType `yaml:"type"`
	// Options are an enum's choices; only an enum has them.
	Options []Option `yaml:"options"`
	// Default is the chart's own default, shown in the field. Display only: it never becomes an answer or a key.
	Default any `yaml:"default"`
	// InheritsFrom is the string foundation whose answer derives this one until it is overridden (ADR 0045).
	InheritsFrom string `yaml:"inheritsFrom"`
	// Minimum bounds a number or integer answer from below; nil without a bound.
	Minimum *float64 `yaml:"minimum"`
	// Required leaves the page incomplete while the question is unanswered.
	Required bool `yaml:"required"`
	// Docs follows Feature.Docs.
	Docs string `yaml:"docs"`
	// Renders are the chart keys the answer is copied to, each under one of the feature's keys; a recognize rule
	// reads the first back, except for a stringList.
	Renders []string `yaml:"renders"`
	// Targets are further leaves the answer writes, compiled like a foundation's targets (fn, requires, list indices,
	// elements), each under one of the feature's keys. Load never reads them back; a recognize rule does.
	Targets []Target `yaml:"targets"`
}

// Paths are the paths q writes: its renders, then its targets' paths (a list itself for an element target).
func (q FeatureQuestion) Paths() []string {
	out := slices.Clone(q.Renders)
	for _, t := range q.Targets {
		out = append(out, t.Path)
	}
	return out
}

// QuestionID is the answer id of question of feature.
func QuestionID(feature, question string) string {
	return feature + "." + question
}

// Questions returns the compiled questions of feature, in declared order; nil when it has none.
func (b Bundle) Questions(feature string) []CompiledFoundation {
	i := slices.IndexFunc(b.Features, func(f Feature) bool { return f.ID == feature })
	if i < 0 {
		return nil
	}
	var qs []CompiledFoundation
	for _, q := range b.Features[i].Questions {
		if c, ok := b.Foundation(QuestionID(feature, q.ID)); ok {
			qs = append(qs, c)
		}
	}
	return qs
}

// compileQuestions compiles the questions of the bundle's features, catalogue entries or bodies (checkCatalogue
// keeps another chart's out), into synthetic foundations and re-checks
// them together with the declared and infra ones.
func compileQuestions(b *Bundle) error {
	var compiled []CompiledFoundation
	// wheres names each compiled question for the inheritsFrom checks, which need every question compiled.
	var wheres []string
	for i, f := range b.Features {
		if len(f.Questions) == 0 {
			continue
		}
		// checkFeatures has parsed every key already.
		keys := make([]roundtrip.Path, len(f.Keys))
		for k, key := range f.Keys {
			keys[k], _ = roundtrip.ParsePath(key)
		}
		for j, q := range f.Questions {
			where := fmt.Sprintf("features[%d] (%s): questions[%d] (%s)", i, f.ID, j, q.ID)
			switch {
			case !idSegment.MatchString(q.ID):
				return fmt.Errorf("%s: id %q is not one segment: a letter or '_' followed by letters, digits and '_'", where, q.ID)
			case q.ID == reservedQuestionID:
				return fmt.Errorf("%s: id %q is reserved for the feature's toggle answer", where, q.ID)
			}
			if k := slices.IndexFunc(f.Questions[:j], func(o FeatureQuestion) bool { return o.ID == q.ID }); k >= 0 {
				return fmt.Errorf("%s: id is already declared by questions[%d]", where, k)
			}
			// Before compiling: a target reading a reserved ref would hide the collision behind a ref error.
			if err := checkQuestionAnswerID(QuestionID(f.ID, q.ID), b.foundations, b.rules); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			c, err := compileFeatureQuestion(f.ID, keys, q, b.TopLevelKeys)
			if err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if err := checkQuestionRules(c, b.rules); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			compiled = append(compiled, c)
			wheres = append(wheres, where)
		}
	}
	if len(compiled) == 0 {
		return nil
	}
	all := slices.Concat(b.foundations, compiled)
	// Before checkRefs, whose unknown-answer error would not name the question.
	for i, c := range compiled {
		if err := checkInheritsFrom(c, all, compiled); err != nil {
			return fmt.Errorf("%s: %w", wheres[i], err)
		}
	}
	for _, check := range []func([]CompiledFoundation) error{checkIDNesting, checkRefs, checkTargetPaths} {
		if err := check(all); err != nil {
			return err
		}
	}
	order, err := topoOrder(all)
	if err != nil {
		return err
	}
	b.foundations, b.order = all, order
	return nil
}

// compileFeatureQuestion compiles q of feature, whose parsed keys are keys, into a foundation of stage configuration
// with one copy target per render path, then its targets; its only default is the one inheritsFrom derives.
func compileFeatureQuestion(feature string, keys []roundtrip.Path, q FeatureQuestion, topLevelKeys []string) (CompiledFoundation, error) {
	if q.Label == "" {
		return CompiledFoundation{}, fmt.Errorf("label is missing")
	}
	t, ok := q.Type.FoundationType()
	if !ok {
		return CompiledFoundation{}, fmt.Errorf("type %q is unknown", q.Type)
	}
	if err := checkQuestionOptions(q, t); err != nil {
		return CompiledFoundation{}, err
	}
	if err := checkOptionalDoc("docs", q.Docs); err != nil {
		return CompiledFoundation{}, err
	}
	if t == TypeServiceTable {
		if len(q.Renders) > 0 || len(q.Targets) > 0 || q.Default != nil || q.InheritsFrom != "" {
			return CompiledFoundation{}, fmt.Errorf("a %s takes no renders, targets, default or inheritsFrom; protectedServices renders it", q.Type)
		}
	} else if len(q.Renders) == 0 && len(q.Targets) == 0 {
		return CompiledFoundation{}, fmt.Errorf("renders and targets are missing")
	}
	id := QuestionID(feature, q.ID)
	if err := checkID(id); err != nil {
		return CompiledFoundation{}, err
	}
	c := CompiledFoundation{ID: id, Stage: StageConfiguration, Type: t, Options: q.Options, Features: []string{feature}, Minimum: q.Minimum, label: q.Label}
	if err := c.inherit(q); err != nil {
		return CompiledFoundation{}, err
	}
	for i, r := range q.Renders {
		p, err := roundtrip.ParsePath(r)
		switch {
		case err != nil:
			return CompiledFoundation{}, fmt.Errorf("renders[%d]: %w", i, err)
		case hasWildcard(p):
			return CompiledFoundation{}, fmt.Errorf("renders[%d]: %q holds %q; a question writes named keys", i, r, keyWildcard)
		case slices.ContainsFunc(p, func(s roundtrip.Segment) bool { _, ok := s.Index(); return ok }):
			return CompiledFoundation{}, fmt.Errorf("renders[%d]: %q holds a list index; a question writes whole values", i, r)
		case !slices.ContainsFunc(keys, func(k roundtrip.Path) bool { return slices.Equal(p, k) || isUnder(p, k) }):
			return CompiledFoundation{}, fmt.Errorf("renders[%d]: %q is under none of the feature's keys", i, r)
		}
		ct, err := compileTarget(id, Target{Path: r, Fn: FnCopy, Args: []any{"{{ ." + id + " }}"}}, nil, topLevelKeys)
		if err != nil {
			return CompiledFoundation{}, fmt.Errorf("renders[%d]: %w", i, err)
		}
		ct.Features = c.Features
		c.Targets = append(c.Targets, ct)
	}
	for i, t := range q.Targets {
		ct, err := compileTarget(id, t, nil, topLevelKeys)
		switch {
		case err != nil:
			return CompiledFoundation{}, fmt.Errorf("targets[%d]: %w", i, err)
		case !slices.ContainsFunc(keys, func(k roundtrip.Path) bool { return slices.Equal(ct.Path, k) || isUnder(ct.Path, k) }):
			return CompiledFoundation{}, fmt.Errorf("targets[%d]: %q is under none of the feature's keys", i, t.Path)
		}
		ct.Features = c.Features
		c.Targets = append(c.Targets, ct)
	}
	return c, nil
}

// inherit compiles q's inheritsFrom into c's one derived default {{ .<source> }}; checkInheritsFrom checks the source.
func (c *CompiledFoundation) inherit(q FeatureQuestion) error {
	if q.InheritsFrom == "" {
		return nil
	}
	switch {
	case !slices.Contains(inheritingQuestionTypes, q.Type):
		return fmt.Errorf("inheritsFrom is not allowed on a %s, only on %s", q.Type, joinQuestionTypes(inheritingQuestionTypes))
	case q.Default != nil:
		return fmt.Errorf("inheritsFrom and default are mutually exclusive")
	}
	if err := checkID(q.InheritsFrom); err != nil {
		return fmt.Errorf("inheritsFrom: %w", err)
	}
	if err := c.setDefaults([]defaultEntry{{name: "inheritsFrom", value: "{{ ." + q.InheritsFrom + " }}"}}, false); err != nil {
		return err
	}
	c.inheritsFrom = q.InheritsFrom
	return nil
}

// checkInheritsFrom requires c's inheritsFrom source, if any, to be a string foundation of all that is none of questions.
func checkInheritsFrom(c CompiledFoundation, all, questions []CompiledFoundation) error {
	src := c.inheritsFrom
	if src == "" {
		return nil
	}
	i := slices.IndexFunc(all, func(f CompiledFoundation) bool { return f.ID == src })
	switch {
	case i < 0:
		return fmt.Errorf("inheritsFrom %q is not a foundation", src)
	case slices.ContainsFunc(questions, func(q CompiledFoundation) bool { return q.ID == src }):
		return fmt.Errorf("inheritsFrom %q is a question; only a foundation may be inherited", src)
	case !all[i].Type.IsString():
		return fmt.Errorf("inheritsFrom %q is a %s, not a string", src, all[i].Type)
	}
	return nil
}

// joinQuestionTypes lists ts for an error message.
func joinQuestionTypes(ts []QuestionType) string {
	s := make([]string, len(ts))
	for i, t := range ts {
		s[i] = string(t)
	}
	return strings.Join(s, ", ")
}

// checkQuestionOptions requires options on an enum only, a minimum that t accepts on a number or integer only, and
// a default that t accepts, reaches the minimum and, for an enum, is offered.
func checkQuestionOptions(q FeatureQuestion, t FoundationType) error {
	switch {
	case q.Type != QuestionEnum && len(q.Options) > 0:
		return fmt.Errorf("options are only allowed on an %s", QuestionEnum)
	case q.Type == QuestionEnum && len(q.Options) == 0:
		return fmt.Errorf("an %s needs options", QuestionEnum)
	case q.Minimum != nil && !t.IsNumeric():
		return fmt.Errorf("minimum is only allowed on a %s or an %s", QuestionNumber, QuestionInteger)
	case q.Minimum != nil:
		if err := t.Check(*q.Minimum); err != nil {
			return fmt.Errorf("minimum %v: %w", *q.Minimum, err)
		}
	}
	if err := checkOptions(Foundation{Type: t, Options: q.Options}); err != nil {
		return err
	}
	if q.Default == nil {
		return nil
	}
	// A choice is checked against its options, which TypeChoice.Check does not see.
	if q.Type == QuestionEnum {
		if !slices.ContainsFunc(q.Options, func(o Option) bool { return o.Value == q.Default }) {
			return fmt.Errorf("default %v is not one of the options", q.Default)
		}
		return nil
	}
	if err := (CompiledFoundation{Type: t, Minimum: q.Minimum}).Check(q.Default); err != nil {
		return fmt.Errorf("default %v: %w", q.Default, err)
	}
	return nil
}

// checkQuestionAnswerID refuses an answer id in the infra namespace, one that nests with a reserved ref, one a
// foundation already takes, and one that equals or nests with the toggle answer of a features rule; checkIDNesting
// covers the nestings with foundations.
func checkQuestionAnswerID(id string, fs []CompiledFoundation, rules []CompiledRule) error {
	for _, r := range reservedRefs {
		if id == r || strings.HasPrefix(r, id+".") || strings.HasPrefix(id, r+".") {
			return fmt.Errorf("answer %q collides with the reserved ref %s", id, r)
		}
	}
	if IsInfraID(id) {
		return fmt.Errorf("answer %q lies under %s, which only the infrastructure list compiles", id, InfraIDPrefix)
	}
	if slices.ContainsFunc(fs, func(f CompiledFoundation) bool { return f.ID == id }) {
		return fmt.Errorf("answer %q is already a foundation", id)
	}
	for i, r := range rules {
		if r.Stage != StageFeatures {
			continue
		}
		if r.Answer == id || strings.HasPrefix(r.Answer, id+".") || strings.HasPrefix(id, r.Answer+".") {
			return fmt.Errorf("answer %q collides with the answer %q of recognize[%d]", id, r.Answer, i)
		}
	}
	return nil
}

// checkQuestionRules requires exactly one recognize rule at a scalar question's first render path and none for a
// stringList, serviceTable or podSelectors, which a single leaf cannot answer; checkRecognizedFoundations then checks its stage and kind.
func checkQuestionRules(f CompiledFoundation, rules []CompiledRule) error {
	var hits []int
	for i, r := range rules {
		if r.Answer == f.ID {
			hits = append(hits, i)
		}
	}
	if f.Type == TypeStringList || f.Type == TypeServiceTable || f.Type == TypePodSelectors {
		if len(hits) > 0 {
			return fmt.Errorf("recognize[%d] answers it, but a %s is not back-derived", hits[0], f.Type)
		}
		return nil
	}
	first := f.Targets[0].Path
	if len(hits) != 1 {
		return fmt.Errorf("needs exactly one recognize rule with answer %s at %s, found %d", f.ID, first, len(hits))
	}
	r := rules[hits[0]]
	if !slices.Equal(r.Path, first) {
		return fmt.Errorf("recognize[%d] reads %s, not the first render path %s", hits[0], r.Path, first)
	}
	if f.Type.IsNumeric() && r.Pattern != nil {
		return fmt.Errorf("recognize[%d] has a pattern, whose capture is text, not a %s", hits[0], f.Type)
	}
	return nil
}
