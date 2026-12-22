// Package load opens an existing values.yaml: it classifies every leaf as owned, recognized or
// unknown, back-derives answers and builds the load report (ADR 0024). It never edits the document.
package load

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// ErrNoBundle means no bundle of the file's chart is available to fall back to.
var ErrNoBundle = errors.New("load: no bundle for the file's chart")

const (
	// DefaultChart is the chart a loaded file is read against when neither its header nor its keys name one.
	DefaultChart = "data-space-connector"

	// maxValuePreview caps an entry's value, in runes, so the report stays small.
	maxValuePreview = 80
	ellipsis        = "…"
	aliasPrefix     = "*"
	// complexKeyLabel stands in for a mapping or sequence key, which has no path syntax.
	complexKeyLabel = "(complex key)"

	noteShadowed      = "shadowed by line %d"
	noteNonScalarKey  = "key is not a scalar"
	noteNoHeader      = "the file has no dsc-config header"
	noteHeaderNoChart = "the header names no chart version"
	noteNoBundle      = "chart version %s from the header has no bundle"
	noteNoChart       = "no chart's own top-level keys prevail in the file"
)

// VersionSource says where Report.ChartVersion comes from.
type VersionSource string

// The sources of the chart version.
const (
	FromHeader    VersionSource = "header"
	FromLatest    VersionSource = "latest"
	FromRequested VersionSource = "requested"
)

// Origin says which class of leaf set an answer.
type Origin string

// The origins of an answer; an owned leaf always wins over a recognized one.
const (
	FromOwned      Origin = "owned"
	FromRecognized Origin = "recognized"
)

// Options tune a load; the zero value detects the root.
type Options struct {
	// Root is where the chart's values sit; nil detects it, an empty Path is the whole file.
	Root *roundtrip.Path
	// Bundle classifies against this bundle instead of the header's or the latest; a reopened profile sets it.
	Bundle *model.Bundle
}

// Result is a loaded file. Doc is the untouched source and serves as the overrides layer; Root
// is where the chart's values sit in it.
type Result struct {
	Doc    *roundtrip.Document
	Root   roundtrip.Path
	Report Report
	// Hand are the file paths (root included) set by hand in the overrides layer (ADR 0047); Load leaves it empty.
	Hand []string
}

// Report is what the UI shows after a load. Lines are file lines, header included.
type Report struct {
	Source string `json:"source"`
	// SHA256 is the hex digest of the loaded bytes; a profile save names the load it references by it.
	SHA256 string `json:"sha256"`
	Chart  string `json:"chart"`
	// ChartNote says why the file was read as DefaultChart; empty when its header or its keys named the chart.
	ChartNote        string        `json:"chartNote,omitempty"`
	ChartVersion     string        `json:"chartVersion"`
	ChartVersionFrom VersionSource `json:"chartVersionFrom"`
	// ChartVersionNote says why the latest bundle was used; empty when the header chose it.
	ChartVersionNote string `json:"chartVersionNote,omitempty"`
	// HeaderChartVersion is the header's chartVersion as read, whatever the source; empty without one (ADR 0047).
	HeaderChartVersion string `json:"headerChartVersion,omitempty"`
	// Root is where the chart's values sit, in path syntax; "" is the whole file.
	Root     string     `json:"root"`
	RootFrom RootSource `json:"rootFrom"`
	// RootCandidates are the mappings that hold chart keys, best first; a detected Root is the first.
	RootCandidates []string `json:"rootCandidates"`
	Generated      bool     `json:"generated"`
	Counts         Counts   `json:"counts"`
	Owned          []Entry  `json:"owned"`
	Recognized     []Entry  `json:"recognized"`
	Unknown        []Entry  `json:"unknown"`
	Skipped        []Entry  `json:"skipped"`
	Answers        []Answer `json:"answers"`
	Markers        []Marker `json:"markers"`
}

// Counts are the list lengths; Total is their sum.
type Counts struct {
	Owned      int `json:"owned"`
	Recognized int `json:"recognized"`
	Unknown    int `json:"unknown"`
	Skipped    int `json:"skipped"`
	Total      int `json:"total"`
}

// Entry is one leaf, or one skipped pair. Value is a display preview, not the scalar itself.
type Entry struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Value  string `json:"value"`
	Answer string `json:"answer,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Answer is a back-derived answer. Value is a bool for toggles, a string or number for values.
type Answer struct {
	ID    string   `json:"id"`
	Stage string   `json:"stage"`
	Value any      `json:"value"`
	Paths []string `json:"paths"`
	From  Origin   `json:"from"`
	// Derived marks a value equal to its derived default (an inherited question, a host); the server sets it so it is
	// not seeded as a pin.
	Derived bool `json:"derived,omitempty"`
}

// Marker is an owned marker; Underived lists its answer ids that no owned leaf derived.
type Marker struct {
	Path      string   `json:"path"`
	Line      int      `json:"line"`
	AnswerIDs []string `json:"answerIds"`
	Underived []string `json:"underived"`
}

// Load parses src and classifies it against the matching bundle. Parse errors are wrapped, so
// roundtrip.ErrMultiDocument stays matchable; ErrNoBundle when no fallback bundle exists, ErrRoot
// when opts.Root is not a mapping.
func Load(src []byte, name string, bundles []model.Bundle, opts Options) (*Result, error) {
	doc, err := roundtrip.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", name, err)
	}
	bundle, from, note, chartNote := model.Bundle{}, FromRequested, "", ""
	if opts.Bundle != nil {
		bundle = *opts.Bundle
	} else if bundle, from, note, chartNote, err = chooseBundle(doc, bundles); err != nil {
		return nil, err
	}
	candidates := rootCandidates(roundtrip.Classify(doc, nil), chartKeys(bundle))
	root, rootFrom := roundtrip.Path(nil), RootDetected
	switch {
	case opts.Root != nil:
		if err := checkRoot(doc, *opts.Root); err != nil {
			return nil, fmt.Errorf("load %s: %w", name, err)
		}
		root, rootFrom = *opts.Root, RootRequested
	case len(candidates) > 0:
		root = candidates[0].path
	}
	markers := doc.OwnedMarkers()
	elements := elementRules(doc, bundle, root)
	bases := baseElements(doc, bundle, root)
	var c *classifier
	var leaves []roundtrip.Leaf
	// Each round can only deactivate more rules, so this ends after at most len(elements)+1 rounds.
	for {
		c = newClassifier(markers, bundle, root, elements, bases)
		roundtrip.Classify(doc, c.ownedPass)
		leaves = roundtrip.Classify(doc, c.classify)
		if !deactivate(elements, bundle, c.answers) && !withhold(doc, root, elements, bundle, c) {
			break
		}
	}

	r := Report{
		Source: name, SHA256: digest(src), Chart: bundle.Chart, ChartNote: chartNote, ChartVersion: bundle.Version,
		ChartVersionFrom: from, ChartVersionNote: note, HeaderChartVersion: doc.Header().ChartVersion,
		Generated: doc.Generated(),
		Root:      root.String(), RootFrom: rootFrom, RootCandidates: make([]string, 0, len(candidates)),
		Owned: []Entry{}, Recognized: []Entry{}, Unknown: []Entry{}, Skipped: []Entry{},
		Answers: c.answerList(), Markers: c.markerList(),
	}
	for _, l := range leaves {
		key := l.Path.String()
		e := Entry{Path: key, Line: doc.FileLine(l.Line), Value: preview(l.Node),
			Answer: c.leafAnswer[key], Note: c.notes[key]}
		switch l.Class {
		case roundtrip.ClassOwned:
			r.Owned = append(r.Owned, e)
		case roundtrip.ClassRecognized:
			r.Recognized = append(r.Recognized, e)
		default:
			r.Unknown = append(r.Unknown, e)
		}
	}
	for _, cand := range candidates {
		r.RootCandidates = append(r.RootCandidates, cand.path.String())
	}
	r.Skipped = append(r.Skipped, SkippedEntries(doc)...)
	r.Counts = Counts{Owned: len(r.Owned), Recognized: len(r.Recognized), Unknown: len(r.Unknown),
		Skipped: len(r.Skipped)}
	r.Counts.Total = r.Counts.Owned + r.Counts.Recognized + r.Counts.Unknown + r.Counts.Skipped
	return &Result{Doc: doc, Root: root, Report: r}, nil
}

func digest(src []byte) string {
	sum := sha256.Sum256(src)
	return hex.EncodeToString(sum[:])
}

// chooseBundle picks the bundle of the header's chart version, whatever its chart, else the latest bundle of the
// chart DetectChart names, or of DefaultChart, together with notes on why.
func chooseBundle(doc *roundtrip.Document, bundles []model.Bundle) (b model.Bundle, from VersionSource, note, chartNote string, err error) {
	version := doc.Header().ChartVersion
	if version != "" {
		// model.Versions refuses two bundles sharing a version, so the version names the chart too (ADR 0048).
		if i := slices.IndexFunc(bundles, func(b model.Bundle) bool { return b.Version == version }); i >= 0 {
			return bundles[i], FromHeader, "", "", nil
		}
	}
	chart, detected := DetectChart(doc, bundles)
	if !detected {
		chartNote = noteNoChart
	}
	i := slices.IndexFunc(bundles, func(b model.Bundle) bool { return b.Chart == chart && b.Latest })
	if i < 0 {
		return model.Bundle{}, "", "", "", ErrNoBundle
	}
	note = fmt.Sprintf(noteNoBundle, version)
	switch {
	case !doc.Generated():
		note = noteNoHeader
	case version == "":
		note = noteHeaderNoChart
	}
	return bundles[i], FromLatest, note, chartNote, nil
}

// SkippedEntries reports the pairs Classify skips in doc, in document order, as the report lists them.
func SkippedEntries(doc *roundtrip.Document) []Entry {
	var out []Entry
	for _, s := range roundtrip.Skipped(doc) {
		out = append(out, skippedEntry(doc, s))
	}
	return out
}

// skippedEntry reports a pair Classify skipped; its path ends in the key as it reads.
func skippedEntry(doc *roundtrip.Document, s roundtrip.SkippedPair) Entry {
	key := complexKeyLabel
	switch s.Key.Kind {
	case yaml.ScalarNode:
		key = s.Key.Value
	case yaml.AliasNode:
		key = aliasPrefix + s.Key.Value
	}
	path := append(s.Parent[:len(s.Parent):len(s.Parent)], roundtrip.Key(key))
	note := noteNonScalarKey
	if s.Reason == roundtrip.SkipShadowed {
		note = fmt.Sprintf(noteShadowed, doc.FileLine(s.ShadowedBy))
	}
	return Entry{Path: path.String(), Line: doc.FileLine(s.Line), Value: preview(s.Value), Note: note}
}

// Preview is the display string of n, as the report's entries show it.
func Preview(n *yaml.Node) string {
	return preview(n)
}

// preview is the display string of n: the scalar's first line capped at maxValuePreview runes,
// `*name` for an alias and "" for a collection.
func preview(n *yaml.Node) string {
	switch n.Kind {
	case yaml.AliasNode:
		return aliasPrefix + n.Value
	case yaml.ScalarNode:
	default:
		return ""
	}
	v, rest, cut := strings.Cut(n.Value, "\n")
	cut = cut && rest != ""
	if utf8.RuneCountInString(v) > maxValuePreview {
		v, cut = string([]rune(v)[:maxValuePreview]), true
	}
	if cut {
		v += ellipsis
	}
	return v
}
