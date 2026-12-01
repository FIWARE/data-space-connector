package render

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// TargetRef is one chart key an answer reaches; Component is the path's top-level key.
type TargetRef struct {
	Path      roundtrip.Path
	Component string
}

// MarshalJSON writes the path in roundtrip.ParsePath syntax.
func (r TargetRef) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Path      string `json:"path"`
		Component string `json:"component"`
	}{r.Path.String(), r.Component})
}

// Targets lists the chart keys answerID fans out to, sorted by path and each once: the targets that reference or
// require it or are gated on it by When, or an answer whose default derives from it, transitively, and every target
// of a mechanism one of whose targets does, because a mechanism renders as a whole. An ungated const is not listed.
// Nil when b does not declare answerID.
func Targets(b model.Bundle, answerID string) []TargetRef {
	if _, ok := b.Foundation(answerID); !ok {
		return nil
	}
	reach := map[string]bool{answerID: true}
	reached := func(r string) bool { return reach[r] }
	// FoundationOrder puts every default after the answers it references, so one pass closes the set.
	for _, id := range b.FoundationOrder() {
		f, _ := b.Foundation(id)
		if f.HasDefault() && slices.ContainsFunc(f.DefaultRefs(), reached) {
			reach[id] = true
		}
	}
	targetReached := func(t model.CompiledTarget) bool {
		return slices.ContainsFunc(t.Refs, reached) || slices.ContainsFunc(t.Requires, reached) ||
			slices.ContainsFunc(t.When, func(c model.TargetCondition) bool { return reached(c.ID) })
	}
	mechanisms := map[string]bool{}
	for _, id := range b.FoundationOrder() {
		f, _ := b.Foundation(id)
		for _, t := range f.Targets {
			if t.Mechanism != "" && targetReached(t) {
				mechanisms[t.Mechanism] = true
			}
		}
	}
	refs := []TargetRef{}
	for _, id := range b.FoundationOrder() {
		f, _ := b.Foundation(id)
		for _, t := range f.Targets {
			if targetReached(t) || mechanisms[t.Mechanism] {
				k, _ := t.Path[0].Key()
				refs = append(refs, TargetRef{Path: slices.Clone(t.Path), Component: k})
			}
		}
	}
	return sortRefs(refs)
}

// ModeTargets lists the chart keys mode of dependency dep may write, sorted by path and each once: the targets gated on
// that mode, the per-ingress ones of every row included. Nil when b has no such dependency.
func ModeTargets(b model.Bundle, dep, mode string) []TargetRef {
	modeID := model.InfraModeID(dep)
	if _, ok := b.Foundation(modeID); !ok {
		return nil
	}
	chosen := model.TargetCondition{ID: modeID, Equals: mode}
	refs := []TargetRef{}
	for _, f := range b.CompiledFoundations() {
		for _, t := range f.Targets {
			if slices.Contains(t.When, chosen) {
				k, _ := t.Path[0].Key()
				refs = append(refs, TargetRef{Path: slices.Clone(t.Path), Component: k})
			}
		}
	}
	return sortRefs(refs)
}

// ElementRef is one keyed element a target writes: its list's path and its key, as Withheld names them.
type ElementRef struct {
	List    string `json:"list"`
	Element string `json:"element"`
}

// ModeElements lists the keyed elements mode of dependency dep may write, sorted and each once. Nil when b has no such
// dependency.
func ModeElements(b model.Bundle, dep, mode string) []ElementRef {
	modeID := model.InfraModeID(dep)
	if _, ok := b.Foundation(modeID); !ok {
		return nil
	}
	chosen := model.TargetCondition{ID: modeID, Equals: mode}
	refs := []ElementRef{}
	for _, f := range b.CompiledFoundations() {
		for _, t := range f.Targets {
			if t.Element != nil && slices.Contains(t.When, chosen) {
				refs = append(refs, ElementRef{List: t.Path.String(), Element: t.Element.Key})
			}
		}
	}
	slices.SortFunc(refs, func(a, b ElementRef) int {
		if a.List != b.List {
			return strings.Compare(a.List, b.List)
		}
		return strings.Compare(a.Element, b.Element)
	})
	return slices.Compact(refs)
}

// sortRefs sorts refs by path and drops repeats.
func sortRefs(refs []TargetRef) []TargetRef {
	slices.SortFunc(refs, func(a, b TargetRef) int { return comparePaths(a.Path, b.Path) })
	// A resources table writes each path once per profile, and keyed elements share their list's path.
	return slices.CompactFunc(refs, func(a, b TargetRef) bool { return comparePaths(a.Path, b.Path) == 0 })
}
