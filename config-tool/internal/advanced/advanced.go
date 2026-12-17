// Package advanced lists the chart keys a feature page offers below its questions (ADR 0047, Decisions 5 and 6): the
// leaves under the feature's keys that the tool does not write, typed from the chart schema, or from values.yaml
// below an open subchart key.
package advanced

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/internal/validate"
)

// Type is the editor a row gets; object and array rows take YAML text.
type Type string

// The row types.
const (
	TypeString  Type = "string"
	TypeInteger Type = "integer"
	TypeNumber  Type = "number"
	TypeBoolean Type = "boolean"
	TypeObject  Type = "object"
	TypeArray   Type = "array"
	TypeAny     Type = "any"
)

// Source says what described a row.
type Source string

const (
	// SourceSchema is a key values.schema.json describes.
	SourceSchema Source = "schema"
	// SourceValues is a leaf of values.yaml below an open subchart key; its type is inferred from the default.
	SourceValues Source = "values"
)

// OriginDefault is a row the layer does not set, so the chart default applies.
const OriginDefault overrides.Origin = "default"

// ErrUnknownFeature is returned for a feature the catalogue does not declare for the bundle's chart.
var ErrUnknownFeature = errors.New("advanced: unknown feature")

const (
	// JSON Schema keywords the walk reads.
	keyType                 = "type"
	keyProperties           = "properties"
	keyAdditionalProperties = "additionalProperties"
	keyDefault              = "default"
	keyDescription          = "description"
	keyEnum                 = "enum"
	typeNull                = "null"
	// subchartDepth is the depth of a top-level key: an open schema node there is a subchart, whose keys only its
	// values.yaml section knows; a deeper open node is a free map, edited as one YAML value.
	subchartDepth = 1
	// mergeKey is the YAML merge key; it names no chart key.
	mergeKey = "<<"
	// Comment syntax of values.yaml: helm-docs' description marker and the @schema block fence.
	commentMark   = "#"
	helmDocsMark  = "-- "
	schemaFence   = "@schema"
	paragraphSep  = "\n\n"
	lineSep       = "\n"
	descJoin      = " "
	yamlBoolTag   = "!!bool"
	yamlIntTag    = "!!int"
	yamlFloatTag  = "!!float"
	yamlStringTag = "!!str"
)

// Field is one Advanced row. Path is chart-relative in roundtrip.ParsePath syntax. Value is the final value when the
// render or the layer sets one, else nil: the default is shown, never pre-filled.
type Field struct {
	Path        string           `json:"path"`
	Type        Type             `json:"type"`
	Enum        []any            `json:"enum,omitempty"`
	Default     any              `json:"default"`
	Description string           `json:"description,omitempty"`
	Source      Source           `json:"source"`
	Value       any              `json:"value"`
	Origin      overrides.Origin `json:"origin"`
}

// Fields lists the Advanced rows of feature, a feature of cat for b's chart, read from chart (an embedded chart
// copy, model.ChartCopy). answers are the resolved answers (render.Answers), which decide the gated targets the tool
// writes; v and l give each row's value and origin.
func Fields(b, cat model.Bundle, chart fs.FS, feature string, answers map[string]any, v render.Values, l overrides.Layer) ([]Field, error) {
	rows, err := rowsOf(b, cat, chart, feature, answers)
	if err != nil {
		return nil, err
	}
	res := l.Result()
	var hand []roundtrip.Path
	for _, h := range res.Hand {
		if p, err := roundtrip.ParsePath(h); err == nil {
			hand = append(hand, p)
		}
	}
	out := make([]Field, len(rows))
	for i, r := range rows {
		f := r.field
		f.Value = v.Final(r.path)
		file := slices.Concat(res.Root, r.path)
		switch {
		case slices.ContainsFunc(hand, func(h roundtrip.Path) bool { return overlaps(h, file) }):
			f.Origin = overrides.OriginHand
		case lookup(res.Doc, file):
			f.Origin = overrides.OriginLoaded
		default:
			f.Origin = OriginDefault
		}
		out[i] = f
	}
	return out, nil
}

// Count is the number of rows Fields lists for feature, for the collapsed "Advanced (N chart keys)" summary.
func Count(b, cat model.Bundle, chart fs.FS, feature string, answers map[string]any) (int, error) {
	rows, err := rowsOf(b, cat, chart, feature, answers)
	return len(rows), err
}

// Owned reports whether the chart path p equals, lies below or is an ancestor of a path the tool writes for b's chart:
// a target of any foundation or feature question, a feature render of cat, or a list the render composes. A hand
// edit there would pin the tool's value (or the whole list), so Advanced refuses it.
func Owned(b, cat model.Bundle, answers map[string]any, p roundtrip.Path) bool {
	return slices.ContainsFunc(writtenPaths(b, cat, answers), func(w roundtrip.Path) bool { return overlaps(w, p) })
}

// CheckEdit refuses a hand edit of the chart path p from feature's Advanced section before the layer sees it, with a
// RefusalError at p: outside-feature when p is not under the feature's keys (an empty feature skips that check),
// owned-key when Owned, schema when validate.Field rejects value (decoded, as validate.Decode gives it).
func CheckEdit(b, cat model.Bundle, chart fs.FS, feature string, answers map[string]any, p roundtrip.Path, value any) error {
	if feature != "" {
		i := slices.IndexFunc(cat.Features, func(f model.Feature) bool { return f.ID == feature && f.Chart == b.Chart })
		if i < 0 {
			return fmt.Errorf("%w: %s for chart %s", ErrUnknownFeature, feature, b.Chart)
		}
		if !slices.ContainsFunc(cat.Features[i].Keys, func(k string) bool {
			kp, err := roundtrip.ParsePath(k)
			return err == nil && hasPrefix(p, kp)
		}) {
			return &overrides.RefusalError{Path: p.String(), Reason: overrides.ReasonOutsideFeature}
		}
	}
	if Owned(b, cat, answers, p) {
		return &overrides.RefusalError{Path: p.String(), Reason: overrides.ReasonOwnedKey}
	}
	err := validate.Field(chart, p, value)
	var verr validate.Error
	switch {
	case errors.As(err, &verr):
		return &overrides.RefusalError{Path: p.String(), Reason: overrides.ReasonSchema, Err: errors.New(verr.Message)}
	case errors.Is(err, fs.ErrNotExist):
		// A chart copy without values.yaml (a test bundle FS) describes nothing.
		return nil
	}
	return err
}

// writtenPaths are the paths the tool writes for b's chart under answers; element and each targets name their list's
// path. A target gated by Only or When counts only while its gate holds: resources.profile custom or an unchosen
// infra mode leaves those keys to the user (ADR 0034, 0036).
func writtenPaths(b, cat model.Bundle, answers map[string]any) []roundtrip.Path {
	var out []roundtrip.Path
	for _, f := range b.CompiledFoundations() {
		for _, t := range f.Targets {
			if !t.Holds(f.ID, answers) {
				continue
			}
			out = append(out, t.Path)
			if t.Block != nil {
				out = append(out, t.Block)
			}
		}
	}
	for _, l := range b.ListTable() {
		out = append(out, l.Path)
	}
	if s, ok := b.Services(); ok {
		out = append(out, s.RoutesList, s.RegistrationList)
		if s.RegistrationSwitch != nil {
			out = append(out, s.RegistrationSwitch)
		}
	}
	for _, f := range cat.Features {
		if f.Chart != b.Chart {
			continue
		}
		paths := make([]string, 0, len(f.Renders))
		for _, r := range f.Renders {
			paths = append(paths, r.Path)
		}
		for _, q := range f.Questions {
			paths = append(paths, q.Renders...)
		}
		for _, s := range paths {
			// The bundle check has parsed every render path.
			if p, err := roundtrip.ParsePath(s); err == nil {
				out = append(out, p)
			}
		}
	}
	return out
}

// row is a Field before its value and origin, with its parsed path.
type row struct {
	path  roundtrip.Path
	field Field
}

// featureKey is one keys entry of a feature of the chart; owner indexes the catalogue's features.
type featureKey struct {
	path  roundtrip.Path
	owner int
}

// scope is one walk over a feature's keys.
type scope struct {
	guard   model.Guard
	owner   int
	keys    []featureKey
	written []roundtrip.Path
	schema  map[string]any
	rows    []row
}

func rowsOf(b, cat model.Bundle, chart fs.FS, feature string, answers map[string]any) ([]row, error) {
	owner := slices.IndexFunc(cat.Features, func(f model.Feature) bool { return f.ID == feature && f.Chart == b.Chart })
	if owner < 0 {
		return nil, fmt.Errorf("%w: %s for chart %s", ErrUnknownFeature, feature, b.Chart)
	}
	schema, values, err := readChart(chart)
	if err != nil {
		return nil, err
	}
	s := &scope{guard: b.Guard(), owner: owner, written: writtenPaths(b, cat, answers), schema: schema}
	for i, f := range cat.Features {
		if f.Chart != b.Chart {
			continue
		}
		for _, k := range f.Keys {
			if p, err := roundtrip.ParsePath(k); err == nil {
				s.keys = append(s.keys, featureKey{path: p, owner: i})
			}
		}
	}
	for _, k := range s.keys {
		if k.owner != owner {
			continue
		}
		val, comment := valuesAt(values, k.path)
		sch, _ := schemaAt(schema, k.path)
		s.visit(k.path, sch, val, comment)
	}
	return s.rows, nil
}

// readChart decodes the chart copy's schema (nil without one) and the root mapping of its values.yaml.
func readChart(chart fs.FS) (map[string]any, *yaml.Node, error) {
	var schema map[string]any
	raw, err := fs.ReadFile(chart, model.ChartSchemaFile)
	switch {
	case err == nil:
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&schema); err != nil {
			return nil, nil, fmt.Errorf("advanced: %s: %w", model.ChartSchemaFile, err)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, nil, fmt.Errorf("advanced: %w", err)
	}
	raw, err = fs.ReadFile(chart, model.ChartValuesFile)
	if err != nil {
		return nil, nil, fmt.Errorf("advanced: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, nil, fmt.Errorf("advanced: %s: %w", model.ChartValuesFile, err)
	}
	if len(doc.Content) == 0 {
		return schema, nil, nil
	}
	return schema, doc.Content[0], nil
}

// visit adds the rows at and below p. sch is the schema node at p, nil where the schema does not describe p; val and
// comment are p's values.yaml node and head comment, nil and empty where values.yaml has no p.
func (s *scope) visit(p roundtrip.Path, sch map[string]any, val *yaml.Node, comment string) {
	if s.dropped(p) {
		return
	}
	val = resolve(val)
	if sch != nil {
		props, _ := sch[keyProperties].(map[string]any)
		types := schemaTypes(sch)
		switch {
		case len(props) > 0:
			for _, k := range sortedKeys(props) {
				sub, _ := props[k].(map[string]any)
				child, c := childOf(val, k)
				s.visit(appendKey(p, k), sub, child, c)
			}
		case slices.Contains(types, string(TypeObject)) && len(p) == subchartDepth:
			s.visitValues(p, val, comment)
		case slices.Contains(types, string(TypeObject)):
			if sch[keyAdditionalProperties] != false {
				s.container(p, TypeObject, SourceSchema, sch, val, comment)
			}
		case slices.Contains(types, string(TypeArray)):
			s.container(p, TypeArray, SourceSchema, sch, val, comment)
		default:
			s.add(p, schemaType(types), SourceSchema, sch, val, comment)
		}
		return
	}
	s.visitValues(p, val, comment)
}

// visitValues adds the rows at and below p from values.yaml alone.
func (s *scope) visitValues(p roundtrip.Path, val *yaml.Node, comment string) {
	switch {
	case val == nil:
	case val.Kind == yaml.MappingNode && len(val.Content) > 0:
		s.children(p, val)
	case val.Kind == yaml.MappingNode:
		s.container(p, TypeObject, SourceValues, nil, val, comment)
	case val.Kind == yaml.SequenceNode:
		s.container(p, TypeArray, SourceValues, nil, val, comment)
	default:
		s.add(p, scalarType(val), SourceValues, nil, val, comment)
	}
}

// children visits every key of the values.yaml mapping val at p, which the schema does not describe.
func (s *scope) children(p roundtrip.Path, val *yaml.Node) {
	for i := 0; i+1 < len(val.Content); i += 2 {
		k := val.Content[i]
		if k.Value == mergeKey {
			continue
		}
		s.visit(appendKey(p, k.Value), nil, val.Content[i+1], k.HeadComment)
	}
}

// container adds an object or array row at p. One that holds a written path or another feature's key is not offered
// as one value: an object's known children are visited instead, an array is dropped.
func (s *scope) container(p roundtrip.Path, t Type, src Source, sch map[string]any, val *yaml.Node, comment string) {
	if !s.holdsClaim(p) {
		s.add(p, t, src, sch, val, comment)
		return
	}
	if t == TypeObject && val != nil && val.Kind == yaml.MappingNode {
		s.children(p, val)
	}
}

// add records the row at p unless the override guard refuses p. The guard judges a row, never a mapping walked
// through, so a non-secret leaf below a mapping named like a secret key (token.enabled) stays.
func (s *scope) add(p roundtrip.Path, t Type, src Source, sch map[string]any, val *yaml.Node, comment string) {
	if s.guard.Refuses(p) {
		return
	}
	f := Field{Path: p.String(), Type: t, Source: src, Description: describe(comment)}
	if val != nil {
		var v any
		if err := val.Decode(&v); err == nil {
			f.Default = v
		}
	}
	if sch != nil {
		if d, ok := sch[keyDefault]; ok {
			f.Default = number(d)
		}
		if e, ok := sch[keyEnum].([]any); ok {
			for _, x := range e {
				f.Enum = append(f.Enum, number(x))
			}
		}
		if d, ok := sch[keyDescription].(string); ok && strings.TrimSpace(d) != "" {
			f.Description = flatten(d)
		}
	}
	s.rows = append(s.rows, row{path: p, field: f})
}

// dropped reports whether p is written by the tool or lies below a written path, or belongs to another feature's
// narrower (or earlier equal) keys entry.
func (s *scope) dropped(p roundtrip.Path) bool {
	if slices.ContainsFunc(s.written, func(w roundtrip.Path) bool { return hasPrefix(p, w) }) {
		return true
	}
	claim := -1
	for i, k := range s.keys {
		if hasPrefix(p, k.path) && (claim < 0 || len(k.path) > len(s.keys[claim].path)) {
			claim = i
		}
	}
	return claim < 0 || s.keys[claim].owner != s.owner
}

// holdsClaim reports whether a written path, or another feature's keys entry, lies strictly below p.
func (s *scope) holdsClaim(p roundtrip.Path) bool {
	below := func(q roundtrip.Path) bool { return len(q) > len(p) && hasPrefix(q, p) }
	return slices.ContainsFunc(s.written, below) ||
		slices.ContainsFunc(s.keys, func(k featureKey) bool { return k.owner != s.owner && below(k.path) })
}

// schemaAt is the schema node at p; ok is false where the schema does not describe p, below the first node without
// properties.
func schemaAt(schema map[string]any, p roundtrip.Path) (map[string]any, bool) {
	node := schema
	for _, seg := range p {
		k, isKey := seg.Key()
		props, _ := node[keyProperties].(map[string]any)
		sub, _ := props[k].(map[string]any)
		if !isKey || sub == nil {
			return nil, false
		}
		node = sub
	}
	return node, node != nil
}

// valuesAt is the values.yaml node at p and the head comment of its key; nil and empty when values.yaml has no p.
func valuesAt(root *yaml.Node, p roundtrip.Path) (*yaml.Node, string) {
	node, comment := root, ""
	for _, seg := range p {
		k, isKey := seg.Key()
		if !isKey {
			return nil, ""
		}
		if node, comment = childOf(resolve(node), k); node == nil {
			return nil, ""
		}
	}
	return node, comment
}

// childOf is the value of key k in the mapping n and the head comment of k.
func childOf(n *yaml.Node, k string) (*yaml.Node, string) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, ""
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == k {
			return n.Content[i+1], n.Content[i].HeadComment
		}
	}
	return nil, ""
}

// resolve follows an alias to its anchored node.
func resolve(n *yaml.Node) *yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// describe turns a values.yaml comment block into one line: its last paragraph, without comment marks, helm-docs
// markers and @schema blocks.
func describe(comment string) string {
	if i := strings.LastIndex(comment, paragraphSep); i >= 0 {
		comment = comment[i+len(paragraphSep):]
	}
	var words []string
	inSchema := false
	for _, line := range strings.Split(comment, lineSep) {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), commentMark))
		if line == schemaFence {
			inSchema = !inSchema
			continue
		}
		if inSchema || line == "" {
			continue
		}
		words = append(words, strings.TrimPrefix(line, helmDocsMark))
	}
	return strings.Join(words, descJoin)
}

// flatten turns a schema description into one line, keeping every paragraph.
func flatten(desc string) string {
	return strings.Join(strings.Fields(desc), descJoin)
}

// schemaTypes are the non-null types a schema node names.
func schemaTypes(sch map[string]any) []string {
	var out []string
	switch t := sch[keyType].(type) {
	case string:
		out = append(out, t)
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return slices.DeleteFunc(out, func(s string) bool { return s == typeNull })
}

// schemaType is the row type of a scalar schema node: its one non-null type, else any.
func schemaType(types []string) Type {
	if len(types) != 1 {
		return TypeAny
	}
	switch t := Type(types[0]); t {
	case TypeString, TypeInteger, TypeNumber, TypeBoolean:
		return t
	}
	return TypeAny
}

// scalarType infers a row type from a values.yaml default.
func scalarType(n *yaml.Node) Type {
	switch n.ShortTag() {
	case yamlBoolTag:
		return TypeBoolean
	case yamlIntTag:
		return TypeInteger
	case yamlFloatTag:
		return TypeNumber
	case yamlStringTag:
		return TypeString
	}
	return TypeAny
}

// number turns a json.Number into an int when it is whole, else a float64; other values pass unchanged.
func number(v any) any {
	n, ok := v.(json.Number)
	if !ok {
		return v
	}
	if i, err := n.Int64(); err == nil {
		return int(i)
	}
	f, _ := n.Float64()
	return f
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

func appendKey(p roundtrip.Path, k string) roundtrip.Path {
	return append(slices.Clip(p), roundtrip.Key(k))
}

// hasPrefix reports whether q is p or an ancestor of p.
func hasPrefix(p, q roundtrip.Path) bool {
	return len(p) >= len(q) && slices.Equal(p[:len(q)], q)
}

// overlaps reports whether a and b are equal or one lies below the other.
func overlaps(a, b roundtrip.Path) bool {
	return hasPrefix(a, b) || hasPrefix(b, a)
}

// lookup reports whether d holds a node at p.
func lookup(d *roundtrip.Document, p roundtrip.Path) bool {
	if d == nil {
		return false
	}
	_, err := d.Lookup(p)
	return err == nil
}
