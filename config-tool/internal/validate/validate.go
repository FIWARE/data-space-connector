// Package validate checks values against the values schema of a bundle's embedded chart copy (ADR 0047, Decision 7).
// It is severity-free: the caller decides whether an error blocks.
package validate

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"gopkg.in/yaml.v3"
	sigsyaml "sigs.k8s.io/yaml"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// schemaURL names the schema resource; it is added from memory, so nothing is fetched.
	schemaURL = "mem:///" + model.ChartSchemaFile
	// pointerSeparator separates the tokens of a JSON pointer.
	pointerSeparator = "/"
	// The schema keywords Field walks.
	keyProperties           = "properties"
	keyAdditionalProperties = "additionalProperties"
	keyItems                = "items"
	// messageSeparator joins the messages of one Field error.
	messageSeparator = "; "
	// msgNotAllowed reports a key a closed mapping refuses.
	msgNotAllowed = "key not allowed here"
)

// printer renders the library's error kinds in English.
var printer = message.NewPrinter(language.English)

// Result is what Values found. SchemaVersion is the chart/VERSION validated against, for the note of a warning.
type Result struct {
	SchemaVersion string
	Errors        []Error
}

// Error is one schema violation. Path is relative to the values root; Line is its key line in the composed file,
// 0 when the key is not in it (a chart default).
type Error struct {
	Path    string
	Line    int
	Message string
}

// Error prints e with its path.
func (e Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Path, e.Message)
}

// chart is a compiled chart copy, cached by the digest of its schema and values.
type chart struct {
	// mu guards compiler, which is not safe for concurrent use; compiled schemas are.
	mu       sync.Mutex
	compiler *jsonschema.Compiler
	// schema is the decoded schema document, walked by Field; nil without a schema.
	schema   map[string]any
	root     *jsonschema.Schema
	defaults any
}

// charts caches compiled chart copies by content digest, so an embedded FS compiles once.
var charts sync.Map

// Values validates composed, the values under root deep-merged over the chart's values.yaml defaults as Helm
// coalesces them (null deletes, maps merge). A chart without a schema yields no errors.
func Values(chartFS fs.FS, composed []byte, root roundtrip.Path) (Result, error) {
	version, err := fs.ReadFile(chartFS, model.ChartVersionFile)
	if err != nil {
		return Result{}, fmt.Errorf("validate: %w", err)
	}
	res := Result{SchemaVersion: strings.TrimSpace(string(version))}
	c, err := load(chartFS)
	if err != nil || c.root == nil {
		return res, err
	}
	doc, err := roundtrip.Parse(composed)
	if err != nil {
		return res, err
	}
	// Decoded again, not through doc, so scalars resolve as Helm resolves them (YAML 1.1), not as yaml.v3 does.
	all, err := Decode(composed)
	if err != nil {
		return res, err
	}
	inst := coalesce(at(all, root), c.defaults)
	for _, e := range violations(c.root, inst) {
		e.Line = doc.KeyLine(append(slices.Clip(root), e.path...))
		res.Errors = append(res.Errors, e.Error)
	}
	return res, nil
}

// Coalesced is composed's values under root deep-merged over the chart's values.yaml defaults, as Values validates
// them; it needs no schema. A chart copy without values.yaml yields the composed values alone.
func Coalesced(chartFS fs.FS, composed []byte, root roundtrip.Path) (any, error) {
	all, err := Decode(composed)
	if err != nil {
		return nil, err
	}
	values, err := fs.ReadFile(chartFS, model.ChartValuesFile)
	if errors.Is(err, fs.ErrNotExist) {
		return at(all, root), nil
	} else if err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}
	defaults, err := decodeDefaults(values)
	if err != nil {
		return nil, err
	}
	return coalesce(at(all, root), defaults), nil
}

// defaultsCache holds decoded values.yaml defaults by content digest, so a render decodes a chart's defaults once.
var defaultsCache sync.Map

// decodeDefaults decodes a chart's values.yaml, or returns the cached tree for the same bytes. The tree is shared:
// coalesce never mutates it, and neither may any caller of Values or Coalesced.
func decodeDefaults(values []byte) (any, error) {
	key := sha256.Sum256(values)
	if d, ok := defaultsCache.Load(key); ok {
		return d, nil
	}
	d, err := Decode(values)
	if err != nil {
		return nil, fmt.Errorf("validate: %s: %w", model.ChartValuesFile, err)
	}
	actual, _ := defaultsCache.LoadOrStore(key, d)
	return actual, nil
}

// At is the value at p in a decoded tree such as Coalesced returns, or nil when the tree has none there.
func At(tree any, p roundtrip.Path) any {
	return at(tree, p)
}

// Field validates one decoded value at the values path p against the sub-schema there, coalesced over the chart default
// at p as Values does, so a nil value (Helm's delete) passes. Decode YAML text the user typed with Decode first. It returns an Error, or nil when the schema does not describe
// p (below an open subchart key, or a chart without a schema).
func Field(chartFS fs.FS, p roundtrip.Path, value any) error {
	c, err := load(chartFS)
	if err != nil || c.schema == nil || value == nil {
		return err
	}
	ptr, open, err := c.pointer(p)
	if err != nil || open {
		return err
	}
	c.mu.Lock()
	sch, err := c.compiler.Compile(schemaURL + "#" + ptr)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	v, err := instance(value)
	if err != nil {
		return err
	}
	inst := coalesce(v, at(c.defaults, p))
	vs := violations(sch, inst)
	if len(vs) == 0 {
		return nil
	}
	msgs := make([]string, len(vs))
	for i, v := range vs {
		msgs[i] = v.Message
		if len(v.path) > 0 {
			msgs[i] = v.path.String() + ": " + v.Message
		}
	}
	return Error{Path: p.String(), Message: strings.Join(msgs, messageSeparator)}
}

// pointer is the JSON pointer of the sub-schema at p; open is set when the schema leaves p undescribed. A key a closed
// mapping refuses is an Error.
func (c *chart) pointer(p roundtrip.Path) (ptr string, open bool, err error) {
	node := c.schema
	var b strings.Builder
	for i, s := range p {
		var next any
		var tok string
		if _, isIndex := s.Index(); isIndex {
			next, tok = node[keyItems], keyItems
		} else {
			k, _ := s.Key()
			props, _ := node[keyProperties].(map[string]any)
			if sub, ok := props[k]; ok {
				next, tok = sub, keyProperties+pointerSeparator+escape(k)
			} else if node[keyAdditionalProperties] == false {
				return "", false, Error{Path: p[:i+1].String(), Message: msgNotAllowed}
			} else {
				next, tok = node[keyAdditionalProperties], keyAdditionalProperties
			}
		}
		sub, ok := next.(map[string]any)
		if !ok {
			return "", true, nil
		}
		b.WriteString(pointerSeparator + tok)
		node = sub
	}
	return b.String(), false, nil
}

// at is the value at p in a decoded tree, or nil when the tree has none there.
func at(defaults any, p roundtrip.Path) any {
	for _, s := range p {
		if i, isIndex := s.Index(); isIndex {
			list, _ := defaults.([]any)
			if i < 0 || i >= len(list) {
				return nil
			}
			defaults = list[i]
			continue
		}
		k, _ := s.Key()
		m, _ := defaults.(map[string]any)
		defaults = m[k]
	}
	return defaults
}

// escape makes a key one JSON pointer token inside a URL fragment.
func escape(k string) string {
	k = strings.ReplaceAll(k, "~", "~0")
	k = strings.ReplaceAll(k, "/", "~1")
	return url.PathEscape(k)
}

// load compiles the chart copy, or returns the cached one for the same files.
func load(chartFS fs.FS) (*chart, error) {
	schema, err := fs.ReadFile(chartFS, model.ChartSchemaFile)
	if errors.Is(err, fs.ErrNotExist) {
		return &chart{}, nil
	} else if err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}
	values, err := fs.ReadFile(chartFS, model.ChartValuesFile)
	if err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}
	key := sha256.Sum256(append(append(slices.Clip(schema), 0), values...))
	if c, ok := charts.Load(key); ok {
		return c.(*chart), nil
	}
	c, err := compile(schema, values)
	if err != nil {
		return nil, err
	}
	actual, _ := charts.LoadOrStore(key, c)
	return actual.(*chart), nil
}

// compile builds a chart from its schema and values.yaml bytes.
func compile(schema, values []byte) (*chart, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, fmt.Errorf("validate: %s: %w", model.ChartSchemaFile, err)
	}
	c := &chart{compiler: jsonschema.NewCompiler()}
	c.schema, _ = doc.(map[string]any)
	c.compiler.DefaultDraft(jsonschema.Draft7)
	if err := c.compiler.AddResource(schemaURL, doc); err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}
	if c.root, err = c.compiler.Compile(schemaURL); err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}
	if c.defaults, err = decodeDefaults(values); err != nil {
		return nil, err
	}
	return c, nil
}

// coalesce deep-merges over onto base as Helm does: a null in over deletes the key, maps merge, anything else replaces.
// It allocates new maps where it merges and never mutates base, which the cache shares.
func coalesce(over, base any) any {
	o, ok := over.(map[string]any)
	if !ok {
		if over == nil {
			return base
		}
		return over
	}
	b, _ := base.(map[string]any)
	out := make(map[string]any, len(b)+len(o))
	for k, v := range b {
		out[k] = v
	}
	for k, v := range o {
		_, sub := v.(map[string]any)
		_, baseSub := out[k].(map[string]any)
		switch {
		case v == nil:
			delete(out, k)
		case sub && baseSub:
			out[k] = coalesce(v, out[k])
		default:
			out[k] = v
		}
	}
	return out
}

// Decode reads YAML text as Helm reads a values file, through sigs.k8s.io/yaml with YAML 1.1 scalars (an unquoted
// yes/on/off is a boolean), into the JSON form the validator takes.
func Decode(text []byte) (any, error) {
	j, err := sigsyaml.YAMLToJSON(text)
	if err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(j))
}

// instance converts a Go value into the JSON form the validator takes; yaml.v3 quotes a string that YAML 1.1 would
// read as another type, so the value keeps its Go type.
func instance(v any) (any, error) {
	y, err := yaml.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}
	return Decode(y)
}

// violation is an Error with its path still split, relative to the validated value.
type violation struct {
	Error
	path roundtrip.Path
}

// violations are the leaf errors of validating inst, sorted by path and message. A refused additional property is
// reported at that property, so its line is its own key's.
func violations(sch *jsonschema.Schema, inst any) []violation {
	var ve *jsonschema.ValidationError
	if err := sch.Validate(inst); !errors.As(err, &ve) {
		return nil
	}
	var out []violation
	var walk func(*jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		p := pathOf(inst, e.InstanceLocation)
		msg := e.ErrorKind.LocalizedString(printer)
		if ap, ok := e.ErrorKind.(*kind.AdditionalProperties); ok {
			for _, k := range ap.Properties {
				q := append(slices.Clip(p), roundtrip.Key(k))
				out = append(out, violation{Error{Path: q.String(), Message: msgNotAllowed}, q})
			}
			return
		}
		out = append(out, violation{Error{Path: p.String(), Message: msg}, p})
	}
	walk(ve)
	slices.SortFunc(out, func(a, b violation) int {
		return strings.Compare(a.Path+"\x00"+a.Message, b.Path+"\x00"+b.Message)
	})
	return slices.CompactFunc(out, func(a, b violation) bool { return a.Path == b.Path && a.Message == b.Message })
}

// pathOf turns an instance location into a Path, reading inst to tell a list index from a numeric key.
func pathOf(inst any, loc []string) roundtrip.Path {
	p := make(roundtrip.Path, 0, len(loc))
	for _, tok := range loc {
		switch t := inst.(type) {
		case []any:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(t) {
				return append(p, roundtrip.Key(tok))
			}
			p, inst = append(p, roundtrip.Index(i)), t[i]
		case map[string]any:
			p, inst = append(p, roundtrip.Key(tok)), t[tok]
		default:
			return append(p, roundtrip.Key(tok))
		}
	}
	return p
}
