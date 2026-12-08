// Package resolve closes a feature toggle over the catalogue's requires and conflicts and explains each change
// (US-5.2, ADR 0043). It knows nothing about profiles or sources: callers pass plain on/off maps.
package resolve

import (
	"maps"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// Relation says why a feature changed along with another one.
type Relation string

const (
	// Requires: pulled in because Because needs it.
	Requires Relation = "requires"
	// RequiredBy: pushed out because Because, which it needs, went off.
	RequiredBy Relation = "requiredBy"
	// Conflicts: pushed out because Because, which conflicts with it, went or stays on.
	Conflicts Relation = "conflicts"
)

// Change is one consequence of a toggle. Because is the direct parent in the chain, not the toggled feature.
type Change struct {
	Feature  string   `json:"feature"`
	On       bool     `json:"on"`
	Because  string   `json:"because"`
	Relation Relation `json:"relation"`
}

// Unresolved is a contradiction Settle may not resolve: one between fixed entries, or one the input already held where
// no fixed-on feature picks a side. Feature is on and requires the off Other, or Feature and Other conflict and both stay on.
type Unresolved struct {
	Feature  string   `json:"feature"`
	Other    string   `json:"other"`
	Relation Relation `json:"relation"`
}

// Resolution is the state after a toggle or settle, the changes that led there in catalogue order, and what stayed
// contradictory. State is a new map; the caller's input is never modified.
type Resolution struct {
	State      map[string]bool
	Changes    []Change
	Unresolved []Unresolved
}

// Consent returns the changes that need the user's confirmation: every change that turns a feature off, and every
// change that moves a feature in kept away from its value there.
func (r Resolution) Consent(kept map[string]bool) []Change {
	var out []Change
	for _, c := range r.Changes {
		if v, ok := kept[c.Feature]; !c.On || ok && v != c.On {
			out = append(out, c)
		}
	}
	return out
}

// Graph holds the requires and conflicts edges of a catalogue; build it once with NewGraph.
type Graph struct {
	ids        []string
	pos        map[string]int
	requires   map[string][]string
	dependants map[string][]string
	conflicts  map[string][]string
}

// NewGraph indexes features. A conflict declared on one side holds both ways; every edge list is in catalogue order.
func NewGraph(features []model.Feature) *Graph {
	g := &Graph{
		pos:        map[string]int{},
		requires:   map[string][]string{},
		dependants: map[string][]string{},
		conflicts:  map[string][]string{},
	}
	for i, f := range features {
		g.ids = append(g.ids, f.ID)
		g.pos[f.ID] = i
	}
	conflict := map[[2]string]bool{}
	for _, f := range features {
		g.requires[f.ID] = g.sorted(f.Requires)
		for _, c := range f.Conflicts {
			conflict[[2]string{f.ID, c}] = true
			conflict[[2]string{c, f.ID}] = true
		}
	}
	for _, f := range features {
		for _, other := range features {
			if slices.Contains(other.Requires, f.ID) {
				g.dependants[f.ID] = append(g.dependants[f.ID], other.ID)
			}
			if conflict[[2]string{f.ID, other.ID}] {
				g.conflicts[f.ID] = append(g.conflicts[f.ID], other.ID)
			}
		}
	}
	return g
}

// sorted returns a copy of ids in catalogue order; ids outside the catalogue come last, by name.
func (g *Graph) sorted(ids []string) []string {
	out := slices.Clone(ids)
	slices.SortStableFunc(out, func(a, b string) int {
		pa, okA := g.pos[a]
		pb, okB := g.pos[b]
		switch {
		case okA && okB:
			return pa - pb
		case okA != okB:
			if okA {
				return -1
			}
			return 1
		}
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		return 0
	})
	return out
}

// Dependants returns the features that transitively require id, in catalogue order.
func (g *Graph) Dependants(id string) []string {
	return g.closure(id, g.dependants)
}

// RequiredBy returns the on features that directly require id, in catalogue order.
func (g *Graph) RequiredBy(state map[string]bool, id string) []string {
	var out []string
	for _, d := range g.dependants[id] {
		if state[d] {
			out = append(out, d)
		}
	}
	return out
}

// Order returns ids, without duplicates, so every feature comes after the ones it transitively requires among them;
// catalogue order breaks ties and cycles, and ids outside the catalogue come last, by name.
func (g *Graph) Order(ids []string) []string {
	pending := slices.Compact(g.sorted(ids))
	in := map[string]bool{}
	for _, id := range pending {
		in[id] = true
	}
	needs := map[string][]string{}
	for _, id := range pending {
		needs[id] = slices.DeleteFunc(g.closure(id, g.requires), func(r string) bool { return !in[r] })
	}
	placed := map[string]bool{}
	out := make([]string, 0, len(pending))
	for len(pending) > 0 {
		i := slices.IndexFunc(pending, func(id string) bool {
			return !slices.ContainsFunc(needs[id], func(r string) bool { return !placed[r] })
		})
		if i < 0 {
			// Every pending feature waits on another: a cycle, which catalogue order breaks.
			i = 0
		}
		placed[pending[i]] = true
		out = append(out, pending[i])
		pending = slices.Delete(pending, i, i+1)
	}
	return out
}

// closure returns every feature reachable from id over edges, without id itself, in catalogue order.
func (g *Graph) closure(id string, edges map[string][]string) []string {
	seen := map[string]bool{id: true}
	var out []string
	queue := []string{id}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, m := range edges[n] {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
				queue = append(queue, m)
			}
		}
	}
	return g.sorted(out)
}

// run tracks one resolution: the working state, why each feature last moved, and the features nothing may move.
type run struct {
	g       *Graph
	before  map[string]bool
	state   map[string]bool
	why     map[string]Change
	fixed   map[string]bool
	exclude map[string]string
	root    map[string]string // the feature whose pushOut walk turned a requiredBy change off
}

func (g *Graph) newRun(state, fixed map[string]bool, excluded map[string]string) *run {
	r := &run{g: g, before: maps.Clone(state), state: maps.Clone(state), why: map[string]Change{}, root: map[string]string{}, exclude: excluded}
	if r.before == nil {
		r.before = map[string]bool{}
		r.state = map[string]bool{}
	}
	r.fixed = map[string]bool{}
	for id, on := range fixed {
		r.before[id], r.state[id] = on, on
		r.fixed[id] = true
	}
	return r
}

func (r *run) set(id string, on bool, because string, rel Relation) {
	r.state[id] = on
	r.why[id] = Change{Feature: id, On: on, Because: because, Relation: rel}
}

// pullIn turns on the transitive requirements of id, skipping excluded features; it stops at a fixed-off feature
// and never passes through one.
func (r *run) pullIn(id string, seen map[string]bool) {
	seen[id] = true
	queue := []string{id}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, req := range r.g.requires[n] {
			if seen[req] {
				continue
			}
			if _, excluded := r.exclude[req]; excluded || r.fixed[req] && !r.state[req] {
				continue
			}
			seen[req] = true
			if !r.state[req] {
				r.set(req, true, n, Requires)
			}
			queue = append(queue, req)
		}
	}
}

// link is a pushOut walk step: a feature and the latest feature on its chain to the root that went off.
type link struct{ id, cause string }

// pushOut turns off the on, non-fixed features that transitively require id; keep holds features never moved.
// With onlyMoved the walk continues only through features it turned off; without it, Settle also reaches
// dependants behind an off or fixed-on intermediate, and Because skips such an intermediate.
func (r *run) pushOut(id string, keep map[string]bool, onlyMoved bool) {
	seen := map[string]bool{id: true}
	queue := []link{{id, id}}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, d := range r.g.dependants[n.id] {
			if seen[d] {
				continue
			}
			seen[d] = true
			moved := r.state[d] && !r.fixed[d] && !keep[d]
			if moved {
				r.set(d, false, n.cause, RequiredBy)
				r.root[d] = id
			}
			cause := n.cause
			if r.before[d] && !r.state[d] {
				cause = d
			}
			if moved || !onlyMoved {
				queue = append(queue, link{d, cause})
			}
		}
	}
}

// resolution returns the net changes against the input, in catalogue order.
func (r *run) resolution() Resolution {
	res := Resolution{State: r.state}
	for _, id := range r.g.sorted(slices.Collect(maps.Keys(r.why))) {
		c := r.why[id]
		if r.before[id] == c.On {
			continue
		}
		// Settle may pull an intermediate back on after the walk; then the walk's root is the cause that changed.
		if c.Relation == RequiredBy && r.before[c.Because] == r.state[c.Because] {
			c.Because = r.root[id]
			// A conflict loser Settle had only pulled in never changed either; the winner it lost to decided.
			if w := r.why[c.Because]; w.Relation == Conflicts && r.before[c.Because] == r.state[c.Because] {
				c.Because, c.Relation = w.Because, Conflicts
			}
		}
		res.Changes = append(res.Changes, c)
	}
	return res
}

// Toggle sets id on or off and closes the change over requires and conflicts. On pulls in the transitive
// requirements and pushes out whatever conflicts with them, with its dependants; off pushes out every on feature
// that requires id through a chain of features it turns off. Excluded features are never turned on; refusing to toggle one is the caller's job.
func (g *Graph) Toggle(state map[string]bool, excluded map[string]string, id string, on bool) Resolution {
	r := g.newRun(state, nil, excluded)
	r.state[id] = on
	if !on {
		// An id already off moved nothing, so it has no consequences even when its dependants are unsatisfied.
		if r.before[id] {
			r.pushOut(id, nil, true)
		}
		return r.resolution()
	}
	members := map[string]bool{}
	r.pullIn(id, members)
	for _, m := range g.sorted(slices.Collect(maps.Keys(members))) {
		for _, c := range g.conflicts[m] {
			if r.state[c] && !members[c] {
				r.set(c, false, m, Conflicts)
				r.pushOut(c, members, true)
			}
		}
	}
	return r.resolution()
}

// strong returns the on features a fixed-on feature stands behind: itself and, through on features only, its
// requirements. They win every conflict against a feature that is neither.
func (r *run) strong() map[string]bool {
	strong := map[string]bool{}
	var queue []string
	for _, id := range r.g.ids {
		if r.fixed[id] && r.state[id] {
			strong[id] = true
			queue = append(queue, id)
		}
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, req := range r.g.requires[n] {
			if r.state[req] && !strong[req] {
				strong[req] = true
				queue = append(queue, req)
			}
		}
	}
	return strong
}

// dropPulls undoes the requirements this run pulled in that no longer serve: those no remaining on feature needs
// (a conflict loser's), those caught in a conflict no fixed-on feature stands behind, and those that need a blocked
// or off feature. The input's own unmet requirement is what stays Unresolved. strong features are never dropped.
func (r *run) dropPulls(strong map[string]bool) {
	pulled := func(id string) bool { return r.state[id] && !r.before[id] && r.why[id].Relation == Requires }
	blocked := map[string]bool{}
	for {
		needed := map[string]bool{}
		var queue []string
		for _, id := range r.g.ids {
			if r.state[id] && !pulled(id) {
				needed[id] = true
				queue = append(queue, id)
			}
		}
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			for _, req := range r.g.requires[n] {
				if r.state[req] && !needed[req] && !blocked[req] {
					needed[req] = true
					queue = append(queue, req)
				}
			}
		}
		for _, id := range r.g.ids {
			if pulled(id) && !needed[id] {
				r.state[id] = false
				delete(r.why, id)
			}
		}
		grew := false
		for changed := true; changed; {
			changed = false
			for _, id := range r.g.ids {
				if !pulled(id) || strong[id] || blocked[id] {
					continue
				}
				undecided := slices.ContainsFunc(r.g.conflicts[id], func(c string) bool { return r.state[c] && !strong[c] })
				unmet := slices.ContainsFunc(r.g.requires[id], func(req string) bool { return blocked[req] || !r.state[req] })
				if undecided || unmet {
					blocked[id], changed, grew = true, true, true
				}
			}
		}
		if !grew {
			return
		}
	}
}

// Settle makes state satisfy requires and conflicts wherever that moves no fixed entry; values in fixed override
// state. Contradictions among the fixed entries stay as recorded and are returned as Unresolved, as does a conflict
// no fixed-on feature decides; a requirement pulled in only for a conflict loser goes off again.
func (g *Graph) Settle(state, fixed map[string]bool, excluded map[string]string) Resolution {
	r := g.newRun(state, fixed, excluded)
	for _, id := range g.ids {
		if r.fixed[id] && !r.state[id] {
			r.pushOut(id, nil, false)
		}
	}
	seen := map[string]bool{}
	for _, id := range g.ids {
		if r.state[id] && !seen[id] {
			r.pullIn(id, seen)
		}
	}
	strong := r.strong()
	for _, a := range g.ids {
		for _, b := range g.conflicts[a] {
			if !r.state[a] || !r.state[b] || strong[a] == strong[b] {
				continue
			}
			winner, loser := a, b
			if strong[b] {
				winner, loser = b, a
			}
			r.set(loser, false, winner, Conflicts)
			r.pushOut(loser, strong, false)
		}
	}
	r.dropPulls(strong)
	res := r.resolution()
	for _, a := range g.ids {
		if !r.state[a] {
			continue
		}
		for _, req := range g.requires[a] {
			if !r.state[req] {
				res.Unresolved = append(res.Unresolved, Unresolved{Feature: a, Other: req, Relation: Requires})
			}
		}
		for _, b := range g.conflicts[a] {
			if g.pos[a] < g.pos[b] && r.state[b] {
				res.Unresolved = append(res.Unresolved, Unresolved{Feature: a, Other: b, Relation: Conflicts})
			}
		}
	}
	return res
}
