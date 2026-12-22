// Package export writes the generated values file (ADR 0051): the composed file plus the header and one labelled
// `# dsc-config:owned` marker per run of rendered sibling units, each scope closed by the writer itself.
package export

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// maxRounds bounds the read-back passes that close or split marker scopes; each pass fixes at least one run, so a
// file that still disagrees after this many is a writer bug, not a layout to keep trying.
const maxRounds = 64

// toolLinePrefix starts every line the writer lays: label, marker and terminator.
const toolLinePrefix = "# dsc-config:"

// errUnsettled reports scopes that still disagree with their runs after maxRounds read-back passes.
var errUnsettled = errors.New("export: marker scopes did not settle")

// Input is what one generate writes: the profile, its render and the layer the file is composed over.
type Input struct {
	Bundle, Catalogue model.Bundle
	// Profile is the profile as saved: seeded on open, not settled, so the header hashes the file the profile is written
	// as (ADR 0051 § 6); Tree is the render of its settled form.
	Profile profile.Profile
	// ProfileName is the profile's base name for the header, never a path (ADR 0051 § 4).
	ProfileName string
	Tree        render.Tree
	Layer       overrides.Layer
	ToolVersion string
}

// Group is one labelled marker run of the output: its marker key, the sibling keys it owns, and its ids.
type Group struct {
	Path    roundtrip.Path
	Label   string
	IDs     []string
	Members []roundtrip.Path
	// Kept is the reason a run that keeps owned leaves the render no longer writes stays (ADR 0051 § 2); "" otherwise.
	Kept overrides.KeepReason
}

// Output is the generated file and the evidence of writing it.
type Output struct {
	Bytes []byte
	// Source records the write (ADR 0051 § 6): File is left to the caller, which knows the output path.
	Source profile.Source
	// Retired are the owned leaves the write deleted; Kept those it kept and each front end reports as retire-kept
	// (ADR 0051 § 2). File paths, as overrides.Composed has them.
	Retired, Kept []roundtrip.Path
	Groups        []Group
}

// Generate composes the file, lays the markers and terminators, and stamps the header. Equal input gives equal bytes,
// and generating onto the output again gives the same bytes.
func Generate(in Input) (Output, error) {
	hash, err := profile.Hash(in.Profile)
	if err != nil {
		return Output{}, err
	}
	c, err := overrides.Compose(in.Layer, in.Tree)
	if err != nil {
		return Output{}, err
	}
	d, err := roundtrip.Parse(c.Bytes)
	if err != nil {
		return Output{}, err
	}
	if err := clearToolLines(d, c.Bytes); err != nil {
		return Output{}, err
	}
	d.SetHeader(roundtrip.Header{ToolVersion: in.ToolVersion, ChartVersion: in.Bundle.Version, Profile: in.ProfileName,
		ProfileHash: hash})
	w := writer{in: in, doc: d, root: in.Layer.Root()}
	w.plan(c)
	for _, r := range w.runs {
		if err := w.mark(r); err != nil {
			return Output{}, err
		}
	}
	out, od, err := w.settle()
	if err != nil {
		return Output{}, err
	}
	return w.output(out, od, c)
}

// run is one marker run being laid: adjacent sibling keys under one parent mapping with one id set.
type run struct {
	members []roundtrip.Path
	ids     []string
	kept    *overrides.KeptRun
}

// writer lays the runs of one generate on doc.
type writer struct {
	in   Input
	doc  *roundtrip.Document
	root roundtrip.Path
	runs []*run
	// ids are the marker ids of each markable unit, by path string.
	ids map[string][]string
	// carried are the old records of kept in-place leaves, which have no marker run to carry them (ADR 0051 § 2).
	carried []profile.GeneratedRun
}

// plan groups the rendered units of c into runs: each kept run first, over its scope keys that still hold a kept leaf or
// a unit, then the remaining units by parent, adjacent siblings with equal ids together (ADR 0051 § 3).
func (w *writer) plan(c overrides.Composed) {
	ids := map[string][]string{}
	w.ids = ids
	var units []roundtrip.Path
	for _, u := range c.Rendered {
		if !w.markable(u.Path) {
			continue
		}
		if us := w.unitIDs(u.Path); len(us) > 0 {
			ids[u.Path.String()] = us
			units = append(units, u.Path)
		}
	}
	consumed := map[string]bool{}
	for i := range c.KeptRuns {
		kr := &c.KeptRuns[i]
		if render.InPlacePath(kr.Marker.Path) {
			if kr.Record != nil {
				w.carried = append(w.carried, *kr.Record)
			}
			continue
		}
		r := w.keptRun(kr, units, ids)
		if r == nil {
			continue
		}
		for _, m := range r.members {
			consumed[m.String()] = true
		}
		w.runs = append(w.runs, r)
	}
	var parents []roundtrip.Path
	for _, u := range units {
		p := u[:len(u)-1]
		if !slices.ContainsFunc(parents, func(q roundtrip.Path) bool { return slices.Equal(q, p) }) {
			parents = append(parents, p)
		}
	}
	for _, p := range parents {
		var cur *run
		for _, q := range w.siblings(p) {
			us, ok := ids[q.String()]
			switch {
			case !ok || consumed[q.String()]:
				cur = nil
			case cur != nil && slices.Equal(cur.ids, us):
				cur.members = append(cur.members, q)
			default:
				cur = &run{members: []roundtrip.Path{q}, ids: us}
				w.runs = append(w.runs, cur)
			}
		}
	}
}

// keptRun is the run of kr over the current file: its marker key and each following scope key that still holds a
// kept leaf or a unit, with the old ids plus those of the units in it. Nil when the marker key is gone.
func (w *writer) keptRun(kr *overrides.KeptRun, units []roundtrip.Path, ids map[string][]string) *run {
	m := kr.Marker
	if len(m.Scope) == 0 || !w.markable(m.Path) {
		return nil
	}
	if _, err := w.doc.Lookup(m.Path); err != nil {
		return nil
	}
	r := &run{ids: slices.Clone(m.AnswerIDs), kept: kr}
	for _, s := range m.Scope {
		if _, err := w.doc.Lookup(s); err != nil {
			continue
		}
		holds := slices.Equal(s, m.Path) || slices.ContainsFunc(kr.Leaves, func(l roundtrip.Path) bool { return below(l, s) })
		for _, u := range units {
			if below(u, s) {
				holds = true
				r.ids = append(r.ids, ids[u.String()]...)
			}
		}
		if holds {
			r.members = append(r.members, s)
		}
	}
	slices.Sort(r.ids)
	r.ids = slices.Compact(r.ids)
	return r
}

// unitIDs are the ids a marker lists for the unit at the file path u: the answers of the tree's leaves at or below it,
// else their foundations for a scope only const targets write (ADR 0051 § 3). Sorted, no duplicates.
func (w *writer) unitIDs(u roundtrip.Path) []string {
	var answers, foundations []string
	for _, l := range w.in.Tree.Leaves {
		if l.Provenance.Pinned || !below(slices.Concat(w.root, l.Path), u) {
			continue
		}
		answers = append(answers, l.Provenance.Answers...)
		if l.Provenance.Foundation != "" {
			foundations = append(foundations, l.Provenance.Foundation)
		}
	}
	if len(answers) == 0 {
		answers = foundations
	}
	slices.Sort(answers)
	return slices.Compact(answers)
}

// markable reports whether a marker can sit on the key at p: p runs through block mappings only.
func (w *writer) markable(p roundtrip.Path) bool {
	if len(p) == 0 {
		return false
	}
	for i := range p {
		if _, ok := p[i].Key(); !ok {
			return false
		}
		n, err := w.doc.Lookup(p[:i])
		if err != nil || n.Kind != yaml.MappingNode || n.Style&yaml.FlowStyle != 0 {
			return false
		}
	}
	return true
}

// siblings are the scalar keys of the mapping at p in file order.
func (w *writer) siblings(p roundtrip.Path) []roundtrip.Path {
	n, err := w.doc.Lookup(p)
	if err != nil || n.Kind != yaml.MappingNode {
		return nil
	}
	var out []roundtrip.Path
	for i := 0; i+1 < len(n.Content); i += 2 {
		if k := n.Content[i]; k.Kind == yaml.ScalarNode {
			out = append(out, append(slices.Clip(p), roundtrip.Key(k.Value)))
		}
	}
	return out
}

// mark writes r's label and marker on its first member.
func (w *writer) mark(r *run) error {
	if err := w.doc.SetMarker(r.members[0], w.label(r.ids[0]), r.ids); err != nil {
		return fmt.Errorf("export: marker at %s: %w", r.members[0], err)
	}
	return nil
}

// label is the group comment for id: the bundle's answer label, else the catalogue feature title, else id itself.
func (w *writer) label(id string) string {
	if l, _, ok := w.in.Bundle.AnswerLabel(id); ok && strings.TrimSpace(l) != "" {
		return l
	}
	fid := strings.TrimPrefix(id, render.FeaturePrefix)
	for _, f := range w.in.Catalogue.Features {
		if f.ID == fid && strings.TrimSpace(f.Title) != "" {
			return f.Title
		}
	}
	return id
}

// settle reads the markers back and fixes each run whose scope differs: a key past the run gets a terminator above
// it, and a run cut short by a blank line or a comment is split. It returns the written bytes once every scope agrees.
func (w *writer) settle() ([]byte, *roundtrip.Document, error) {
	for range maxRounds {
		out, err := w.doc.Write()
		if err != nil {
			return nil, nil, err
		}
		od, err := roundtrip.Parse(out)
		if err != nil {
			return nil, nil, err
		}
		changed, err := w.fix(od.OwnedMarkers())
		if err != nil {
			return nil, nil, err
		}
		if !changed {
			return out, od, nil
		}
	}
	return nil, nil, errUnsettled
}

// fix applies one read-back pass of markers to the runs; changed reports whether it edited the document.
func (w *writer) fix(marks []roundtrip.OwnedMarker) (bool, error) {
	changed := false
	for _, m := range marks {
		if !slices.ContainsFunc(w.runs, func(r *run) bool { return slices.Equal(r.members[0], m.Path) }) {
			if err := w.doc.DeleteMarker(m.Path); err != nil {
				return false, err
			}
			changed = true
		}
	}
	for i := 0; i < len(w.runs); i++ {
		r := w.runs[i]
		j := slices.IndexFunc(marks, func(m roundtrip.OwnedMarker) bool { return slices.Equal(m.Path, r.members[0]) })
		if j < 0 {
			return false, fmt.Errorf("%w: no marker read back at %s", errUnsettled, r.members[0])
		}
		scope := marks[j].Scope
		n := 0
		for n < len(scope) && n < len(r.members) && slices.Equal(scope[n], r.members[n]) {
			n++
		}
		if n < len(scope) {
			if err := w.doc.SetScopeEnd(scope[n]); err != nil {
				return false, err
			}
			changed = true
		}
		if n < len(r.members) {
			rest := w.split(r, n)
			w.runs = slices.Insert(w.runs, i+1, rest)
			if err := w.mark(rest); err != nil {
				return false, err
			}
			changed = true
		}
	}
	return changed, nil
}

// split cuts r after its first n members and returns the rest as a run of its own. The rest lists the ids of its units,
// plus r's old ids when it holds a kept leaf; such a rest is kept without a record, since no record covers its scope.
func (w *writer) split(r *run, n int) *run {
	rest := &run{members: slices.Clone(r.members[n:])}
	var keptLeaves []roundtrip.Path
	if r.kept != nil {
		for _, l := range r.kept.Leaves {
			if slices.ContainsFunc(rest.members, func(m roundtrip.Path) bool { return below(l, m) }) {
				keptLeaves = append(keptLeaves, l)
			}
		}
	}
	if len(keptLeaves) > 0 {
		rest.ids = slices.Clone(r.ids)
		rest.kept = &overrides.KeptRun{Marker: r.kept.Marker, Reason: r.kept.Reason, Leaves: keptLeaves}
	}
	for _, m := range rest.members {
		for u, us := range w.ids {
			if p, err := roundtrip.ParsePath(u); err == nil && below(p, m) {
				rest.ids = append(rest.ids, us...)
			}
		}
	}
	slices.Sort(rest.ids)
	rest.ids = slices.Compact(rest.ids)
	r.members = r.members[:n]
	return rest
}

// output builds the Output of the written bytes out, parsed as od.
func (w *writer) output(out []byte, od *roundtrip.Document, c overrides.Composed) (Output, error) {
	marks := od.OwnedMarkers()
	sum := sha256.Sum256(out)
	src := profile.Source{Root: w.root.String(), SHA256: hex.EncodeToString(sum[:])}
	var groups []Group
	for _, r := range w.runs {
		g := Group{Path: r.members[0], Label: w.label(r.ids[0]), IDs: r.ids, Members: r.members}
		switch {
		case r.kept != nil:
			g.Kept = r.kept.Reason
			if r.kept.Record != nil {
				src.Generated = append(src.Generated, *r.kept.Record)
			}
		default:
			j := slices.IndexFunc(marks, func(m roundtrip.OwnedMarker) bool { return slices.Equal(m.Path, r.members[0]) })
			src.Generated = append(src.Generated, profile.GeneratedRun{Path: g.Path.String(), SHA256: render.RunHash(od, marks[j])})
		}
		groups = append(groups, g)
	}
	for _, u := range c.Rendered {
		if render.InPlacePath(u.Path) {
			src.Generated = append(src.Generated, profile.GeneratedRun{Path: u.Path.String(),
				SHA256: render.RunHash(od, render.InPlaceRun(u.Path))})
		}
	}
	src.Generated = append(src.Generated, w.carried...)
	slices.SortStableFunc(groups, func(a, b Group) int { return od.KeyLine(a.Path) - od.KeyLine(b.Path) })
	slices.SortStableFunc(src.Generated, func(a, b profile.GeneratedRun) int { return strings.Compare(a.Path, b.Path) })
	written, err := render.Written(w.in.Bundle, w.in.Profile, w.in.Catalogue, &load.Result{Doc: od, Root: w.root})
	if err != nil {
		return Output{}, err
	}
	src.Written = written
	return Output{Bytes: out, Source: src, Retired: c.Retired, Kept: c.Kept, Groups: groups}, nil
}

// clearToolLines drops every label, marker and terminator line from d, which must be unedited and parsed from src,
// so each generate lays them afresh and generating onto the output gives the same bytes.
func clearToolLines(d *roundtrip.Document, src []byte) error {
	if !strings.Contains(string(src), toolLinePrefix) {
		return nil
	}
	lines := strings.Split(string(src), "\n")
	var keys, marked []roundtrip.Path
	blockKeys(d, nil, &keys)
	for _, k := range keys {
		// KeyLine is 1-based; the head comment is the run of comment lines directly above the key line.
		for i := d.KeyLine(k) - 2; i >= 0 && strings.HasPrefix(strings.TrimSpace(lines[i]), "#"); i-- {
			if strings.HasPrefix(strings.TrimSpace(lines[i]), toolLinePrefix) {
				marked = append(marked, k)
				break
			}
		}
	}
	for _, k := range marked {
		if err := d.DeleteMarker(k); err != nil {
			return err
		}
		if err := d.DeleteScopeEnd(k); err != nil {
			return err
		}
	}
	return nil
}

// blockKeys appends the scalar keys below the block mapping at p, reached through block mappings only, in file order.
func blockKeys(d *roundtrip.Document, p roundtrip.Path, out *[]roundtrip.Path) {
	n, err := d.Lookup(p)
	if err != nil || n.Kind != yaml.MappingNode || n.Style&yaml.FlowStyle != 0 {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if k.Kind != yaml.ScalarNode || k.Tag == "!!merge" {
			continue
		}
		q := append(slices.Clip(p), roundtrip.Key(k.Value))
		*out = append(*out, q)
		blockKeys(d, q, out)
	}
}

// below reports whether p equals or lies below q.
func below(p, q roundtrip.Path) bool {
	return len(p) >= len(q) && slices.Equal(p[:len(q)], q)
}
