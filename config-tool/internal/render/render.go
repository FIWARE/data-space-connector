// Package render turns profile answers into a values tree whose leaves carry provenance (ADR 0030); with a role, a
// target gated on a feature that is off, or whose owning features are all off, writes nothing (ADR 0044).
package render

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// The separators that follow a path's prefix in roundtrip.Path.String syntax.
const (
	keySeparator = '.'
	indexOpen    = '['
)

// Options tune a render; the zero value renders without a loaded file.
type Options struct {
	// Overrides is the loaded file whose hand edits pin leaves; nil when nothing is loaded.
	Overrides *load.Result
	// Catalogue is the role catalogue the profile's features come from (profile.Profile.FeatureCatalogue); the zero
	// bundle renders no feature.
	Catalogue model.Bundle
}

// Render evaluates b's foundation targets, synthetic ones included, over p's answers, then the switches of the
// features opts.Catalogue holds. With p's role a target gated on a feature that is off, or whose owners are all off,
// writes nothing. It errors on an answer b does not declare, on a derived answer its type refuses and on a role the
// catalogue lacks; an unanswered target, one whose requires are, or one whose When does not hold writes nothing.
func Render(b model.Bundle, p profile.Profile, opts Options) (Tree, error) {
	r, err := resolveGated(b, p, opts.Catalogue)
	if err != nil {
		return Tree{}, err
	}
	leaves := []Leaf{}
	incomplete := map[string]bool{}
	// replaced holds the paths a rendered replacing target writes; the replaced foundation leaf there is dropped.
	replaced := map[string]bool{}
	// blocks maps a leaf's path to the block its target writes as one unit.
	blocks := map[string]roundtrip.Path{}
	// removed maps an owned list to the indices of its elements whose targets were dropped (ADR 0040).
	removed := map[string]map[int]bool{}
	// active holds the paths of targets whose When holds; a mode target there wins over a feature render.
	active := map[string]bool{}
	for _, f := range b.CompiledFoundations() {
		for i, t := range f.Targets {
			if t.Element != nil || t.Each != nil {
				continue
			}
			// Before the refs: an inactive mode's unresolved target must not drop a list the active render writes.
			if !holdAll(t.When, r.answers) {
				continue
			}
			// Before active: a gated-off mode target leaves its path to the feature's own switch.
			if r.gatedOff(t) {
				markRemoved(removed, t.Path)
				continue
			}
			active[t.Path.String()] = true
			refs := r.liveRefs(t)
			if r.dropped(f, t) || len(refs) == 0 && t.Fn == model.FnJoin {
				markRemoved(removed, t.Path)
				continue
			}
			if !all(r.answers, refs) || !all(r.answers, t.Requires) {
				for _, l := range lists(t.Path) {
					incomplete[l.String()] = true
				}
				continue
			}
			if t.Only != "" && r.answers[f.ID] != any(t.Only) {
				continue
			}
			v, err := evaluate(t, r.answers, r.ns, r.liveArg)
			if err != nil {
				return Tree{}, fmt.Errorf("render: %s targets[%d]: %w", f.ID, i, err)
			}
			leaves = append(leaves, Leaf{Path: slices.Clone(t.Path), Value: v, Provenance: Provenance{
				Foundation: f.ID, Answers: append([]string{}, refs...), Fn: string(t.Fn), Target: i,
			}})
			if t.Replaces {
				replaced[t.Path.String()] = true
			}
			if t.Block != nil {
				blocks[t.Path.String()] = t.Block
			}
		}
	}
	leaves = slices.DeleteFunc(leaves, func(l Leaf) bool { return replaced[l.Path.String()] && !replaces(b, l) })
	// An owned list is written whole or not at all, so a fragment never replaces the chart's list.
	leaves = slices.DeleteFunc(leaves, func(l Leaf) bool {
		return slices.ContainsFunc(lists(l.Path), func(k roundtrip.Path) bool { return incomplete[k.String()] })
	})
	features, err := featureLeaves(b, p, opts, active)
	if err != nil {
		return Tree{}, fmt.Errorf("render: %w", err)
	}
	leaves = append(leaves, features...)
	services, err := renderServices(b, p, r, opts)
	if err != nil {
		return Tree{}, err
	}
	leaves = append(leaves, services.switches...)
	blocks, truncated := compact(leaves, blocks, removed)
	if opts.Overrides != nil {
		pin(leaves, blocks, opts.Overrides)
		unpinned(leaves, truncated)
	}
	// Element and each leaves are pinned by content, not by the hand edits pin reads: a loaded list holds them.
	elements, withheld, err := composeLists(b, r, opts)
	if err != nil {
		return Tree{}, err
	}
	// The table writes each leaves into the lists it composes itself, at their composed indices.
	each, err := eachLeaves(b, r, opts, services.lists)
	if err != nil {
		return Tree{}, err
	}
	leaves = slices.Concat(leaves, elements, services.leaves, each)
	sortLeaves(leaves)
	if len(truncated) == 0 {
		truncated = nil
	}
	whole := slices.Sorted(maps.Keys(services.lists))
	tree := Tree{Leaves: leaves, Withheld: withheld, Truncated: truncated, Replaced: whole, Services: services.results, Retired: services.retired}
	if err := markServed(b, p, tree.Services, NewValues(tree, opts.Overrides), r.answers); err != nil {
		return Tree{}, err
	}
	return tree, nil
}

// Answers returns p's given answers plus the derived defaults, keyed by foundation id; it errors as Render does.
// Reserved refs such as target.environment are not answers and are left out.
func Answers(b model.Bundle, p profile.Profile) (map[string]any, error) {
	r, err := resolve(b, p)
	return r.answers, err
}

// resolution is a profile's resolved answers.
type resolution struct {
	// answers are the given answers plus the derived defaults, flat; never a reserved ref.
	answers map[string]any
	// ns is answers nested by id segment plus the reserved refs, the namespace templates run against.
	ns map[string]any
	// reserved holds the reserved refs that have a value.
	reserved map[string]bool
	// exclusion is what the profile's chosen Stage 4 modes remove from the output.
	exclusion profile.Exclusion
	// gated reports whether an item gated on features has one off (profile.Profile.FeatureGated); nil gates nothing.
	gated func(features []string) bool
	// ownersOff reports whether a target's owners are all off (profile.Profile.OwnersOff); nil drops nothing.
	ownersOff func(owners []string) bool
}

// dropped reports whether target t of foundation f configures a component a chosen mode removes (ADR 0040) or is
// gated on a feature that is off (ADR 0044).
func (r resolution) dropped(f model.CompiledFoundation, t model.CompiledTarget) bool {
	return r.exclusion.Drops(t.Features, f.ID) || r.gatedOff(t)
}

// silenced reports whether f has targets and the render drops every one of them, so its answer writes nothing.
func (r resolution) silenced(f model.CompiledFoundation) bool {
	return len(f.Targets) > 0 && !slices.ContainsFunc(f.Targets, func(t model.CompiledTarget) bool { return !r.dropped(f, t) })
}

// gatedOff reports whether, while the profile's role gates the render, one of t's features is off or all its owners are.
func (r resolution) gatedOff(t model.CompiledTarget) bool {
	return r.gated != nil && r.gated(t.Features) || r.ownersOff != nil && r.ownersOff(t.Owners)
}

// liveArg reports whether a target arg referencing refs is rendered: some ref is not an omitted foundation.
func (r resolution) liveArg(refs []string) bool {
	return !r.exclusion.OnlyOmitted(refs)
}

// liveRefs are the refs of t's rendered args: a join's args that read only omitted foundations are left out.
func (r resolution) liveRefs(t model.CompiledTarget) []string {
	if t.Fn != model.FnJoin {
		return t.Refs
	}
	set := map[string]bool{}
	for _, refs := range t.ArgRefs() {
		if r.liveArg(refs) {
			for _, id := range refs {
				set[id] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// resolved reports whether every id is an answer or a reserved ref with a value.
func (r resolution) resolved(ids []string) bool {
	return !slices.ContainsFunc(ids, func(id string) bool { _, ok := r.answers[id]; return !ok && !r.reserved[id] })
}

// givenAnswers returns p's answers plus its infrastructure answers under their synthetic ids.
func givenAnswers(p profile.Profile) map[string]any {
	out := p.InfraAnswers()
	maps.Copy(out, p.Answers)
	return out
}

// resolve returns p's given answers plus the derived defaults, seeding the reserved target refs from p's target. It errors when a resolved answer does not start with its prefix.
func resolve(b model.Bundle, p profile.Profile) (resolution, error) {
	given := givenAnswers(p)
	for _, id := range slices.Sorted(maps.Keys(given)) {
		if _, ok := b.Foundation(id); !ok {
			return resolution{}, fmt.Errorf("render: answer %q is not declared by bundle %s %s", id, b.Chart, b.Version)
		}
	}
	r := resolution{answers: map[string]any{}, ns: map[string]any{}, reserved: map[string]bool{}, exclusion: p.Exclusion(b)}
	for ref, v := range map[string]string{
		model.FieldTargetEnvironment: string(p.Target.Environment),
		model.RefTargetRelease:       p.Target.ReleaseName,
		model.RefTargetNamespace:     p.Target.Namespace,
	} {
		if v != "" {
			r.reserved[ref] = true
			model.SetNested(r.ns, ref, v)
		}
	}
	for _, id := range b.FoundationOrder() {
		f, _ := b.Foundation(id)
		v, ok := given[id]
		if !ok {
			d, ok := activeDefault(f, r)
			if !ok {
				continue
			}
			s, err := model.Execute(d.Template(), r.ns)
			if err != nil {
				return resolution{}, fmt.Errorf("render: default of %s: %w", id, err)
			}
			if err := f.Check(s); err != nil {
				// An inherited value its question's type refuses stays unresolved, so the question writes nothing.
				if f.InheritsFrom() != "" {
					continue
				}
				return resolution{}, fmt.Errorf("render: derived %s %w", id, err)
			}
			v = s
		}
		if err := checkPrefix(f, v, r); err != nil {
			return resolution{}, err
		}
		r.answers[id] = v
		model.SetNested(r.ns, id, v)
	}
	return r, nil
}

// resolveGated is resolve plus the feature gates of p's role over catalogue cat; the zero cat gates nothing.
func resolveGated(b model.Bundle, p profile.Profile, cat model.Bundle) (resolution, error) {
	r, err := resolve(b, p)
	if err != nil {
		return resolution{}, err
	}
	r.gated, r.ownersOff = p.FeatureGated(cat, b), p.OwnersOff(cat, b)
	return r, nil
}

// activeDefault is the default of f that applies over r; false when none does.
func activeDefault(f model.CompiledFoundation, r resolution) (model.CompiledDefault, bool) {
	return f.ActiveDefault(r.answers, r.resolved)
}

// checkPrefix refuses v when it does not start with f's prefix; a prefix over unresolved answers is not checked.
func checkPrefix(f model.CompiledFoundation, v any, r resolution) error {
	if f.PrefixTemplate() == nil || !r.resolved(f.PrefixRefs()) {
		return nil
	}
	prefix, err := model.Execute(f.PrefixTemplate(), r.ns)
	if err != nil {
		return fmt.Errorf("render: prefix of %s: %w", f.ID, err)
	}
	if s, ok := v.(string); !ok || !strings.HasPrefix(s, prefix) {
		return fmt.Errorf("render: %s must start with %q, which %s sets", f.ID, prefix, strings.Join(f.PrefixRefs(), ", "))
	}
	return nil
}

// holdAll reports whether every condition of cs holds over the resolved answers.
func holdAll(cs []model.TargetCondition, answers map[string]any) bool {
	return !slices.ContainsFunc(cs, func(c model.TargetCondition) bool { return !c.Holds(answers) })
}

// replaces reports whether l was written by a replacing target; a feature leaf has no foundation and never is.
func replaces(b model.Bundle, l Leaf) bool {
	f, ok := b.Foundation(l.Provenance.Foundation)
	return ok && f.Targets[l.Provenance.Target].Replaces
}

func all(answers map[string]any, ids []string) bool {
	return !slices.ContainsFunc(ids, func(id string) bool { _, ok := answers[id]; return !ok })
}

// lists returns every prefix of p that is indexed into, i.e. the owned lists p writes into.
func lists(p roundtrip.Path) []roundtrip.Path {
	var ls []roundtrip.Path
	for k := 1; k < len(p); k++ {
		if _, ok := p[k].Index(); ok {
			ls = append(ls, p[:k])
		}
	}
	return ls
}

// markRemoved records, for every owned list p writes into, the index p writes there.
func markRemoved(removed map[string]map[int]bool, p roundtrip.Path) {
	for _, l := range lists(p) {
		i, _ := p[len(l)].Index()
		if removed[l.String()] == nil {
			removed[l.String()] = map[int]bool{}
		}
		removed[l.String()][i] = true
	}
}

// compact keeps every owned list contiguous after dropped elements: each index after a removed index that no leaf
// still writes shifts down by one, in leaves and in the returned blocks. removed is in uncompacted indices. It also
// returns the length of every owned list that lost an element, keyed by its compacted path.
func compact(leaves []Leaf, blocks map[string]roundtrip.Path, removed map[string]map[int]bool) (map[string]roundtrip.Path, map[string]int) {
	for _, l := range leaves {
		for _, k := range lists(l.Path) {
			i, _ := l.Path[len(k)].Index()
			delete(removed[k.String()], i)
		}
	}
	truncated := map[string]int{}
	shift := func(p roundtrip.Path) roundtrip.Path {
		out := slices.Clone(p)
		for _, k := range lists(p) {
			i, _ := p[len(k)].Index()
			n := 0
			for j := range removed[k.String()] {
				if j < i {
					n++
				}
			}
			out[len(k)] = roundtrip.Index(i - n)
		}
		return out
	}
	shifted := make(map[string]roundtrip.Path, len(blocks))
	for i, l := range leaves {
		leaves[i].Path = shift(l.Path)
		for _, k := range lists(l.Path) {
			if len(removed[k.String()]) == 0 {
				continue
			}
			list := leaves[i].Path[:len(k)].String()
			at, _ := leaves[i].Path[len(k)].Index()
			truncated[list] = max(truncated[list], at+1)
		}
		if block, ok := blocks[l.Path.String()]; ok {
			shifted[leaves[i].Path.String()] = shift(block)
		}
	}
	return shifted, truncated
}

// unpinned drops from truncated every list a hand edit pinned whole: the loaded list then stays final as written.
func unpinned(leaves []Leaf, truncated map[string]int) {
	for _, l := range leaves {
		if !l.Provenance.Pinned || l.Provenance.Kept {
			continue
		}
		for _, k := range lists(l.Path) {
			delete(truncated, k.String())
		}
	}
}

// edit is a hand edit of the loaded file: an unknown or skipped leaf (ADR 0024 §4).
type edit struct {
	path string
	// emptyMap is set for an empty mapping, which a path needing a mapping there merges into.
	emptyMap bool
}

// conflicts reports whether e stands where the path key needs to write.
func (e edit) conflicts(key string) bool {
	if e.emptyMap && isUnder(key, e.path) && (e.path == "" || key[len(e.path)] == keySeparator) {
		return false
	}
	return overlaps(key, e.path)
}

// pin marks every leaf that overlaps a hand edit of r and keeps the loaded scalar in its place.
// An owned list a hand edit touches is pinned whole without kept values, so the overrides layer
// keeps its list and Nested() never writes a fragment of it. A hand edit of one leaf of a block
// (blocks, by leaf path) pins the whole block with kept values, so the file's block stays as written
// and a rendered request never meets a hand-set limit below it.
func pin(leaves []Leaf, blocks map[string]roundtrip.Path, r *load.Result) {
	edits := handEdits(r)
	hit := func(p roundtrip.Path) bool {
		key := slices.Concat(r.Root, p).String()
		return slices.ContainsFunc(edits, func(e edit) bool { return e.conflicts(key) })
	}
	// A block is pinned only when an edit hits one of its own leaves; other keys under it merge.
	hitBlocks := map[string]bool{}
	for _, l := range leaves {
		if b, ok := blocks[l.Path.String()]; ok && hit(l.Path) {
			hitBlocks[b.String()] = true
		}
	}
	inHitBlock := func(p roundtrip.Path) bool {
		b, ok := blocks[p.String()]
		return ok && hitBlocks[b.String()]
	}
	for i := range leaves {
		l := &leaves[i]
		inList := slices.ContainsFunc(lists(l.Path), hit)
		if !inList && !hit(l.Path) && !inHitBlock(l.Path) {
			continue
		}
		l.Provenance.Pinned, l.Provenance.Rendered = true, l.Value
		l.Value, l.Provenance.Kept = nil, false
		if !inList {
			l.Value, l.Provenance.Kept = kept(r.Doc, slices.Concat(r.Root, l.Path))
		}
	}
}

// handEdits are the entries a render keeps as written: every unknown and every skipped entry of r's report, and
// every path set by hand in the overrides layer (ADR 0047).
func handEdits(r *load.Result) []edit {
	var edits []edit
	paths := make([]string, 0, len(r.Report.Unknown)+len(r.Hand))
	for _, e := range r.Report.Unknown {
		paths = append(paths, e.Path)
	}
	for _, path := range append(paths, r.Hand...) {
		p, err := roundtrip.ParsePath(path)
		n, lerr := r.Doc.Lookup(p)
		empty := err == nil && lerr == nil && n.Kind == yaml.MappingNode && len(n.Content) == 0
		edits = append(edits, edit{path: path, emptyMap: empty})
	}
	for _, e := range r.Report.Skipped {
		edits = append(edits, edit{path: e.Path})
	}
	return edits
}

// PinnedPaths are the chart paths a render of tree with the overrides r keeps as loaded: its pinned leaves, then the
// file's hand edits below r's root, whether or not anything renders them. Nil when r is nil.
func PinnedPaths(tree Tree, r *load.Result) []string {
	if r == nil {
		return nil
	}
	var paths []string
	for _, l := range tree.Leaves {
		if l.Provenance.Pinned {
			paths = append(paths, l.Path.String())
		}
	}
	for _, e := range handEdits(r) {
		p, err := roundtrip.ParsePath(e.path)
		if err != nil || len(p) < len(r.Root) || !slices.Equal(p[:len(r.Root)], r.Root) {
			continue
		}
		paths = append(paths, p[len(r.Root):].String())
	}
	return paths
}

// kept decodes the loaded scalar at p with its YAML type. Report values are capped previews, so
// they are never used. ok is false when p holds no scalar, runs through an alias or is missing.
func kept(doc *roundtrip.Document, p roundtrip.Path) (v any, ok bool) {
	n, err := doc.Lookup(p)
	if err != nil || n.Kind != yaml.ScalarNode {
		return nil, false
	}
	if err := n.Decode(&v); err != nil {
		return nil, false
	}
	return v, true
}

// overlaps reports whether paths a and b are equal or one is a segment prefix of the other.
func overlaps(a, b string) bool {
	return a == b || isUnder(a, b) || isUnder(b, a)
}

// isUnder reports whether path p lies strictly below path q; every path lies below the root "".
func isUnder(p, q string) bool {
	if len(p) <= len(q) || !strings.HasPrefix(p, q) {
		return false
	}
	return q == "" || p[len(q)] == keySeparator || p[len(q)] == indexOpen
}
