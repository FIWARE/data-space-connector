package render

import (
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// PinKind tells an answer pin from a leaf pin.
type PinKind string

const (
	// PinAnswer is a given answer that overrides a default derived from other answers (a host, an inherited field).
	PinAnswer PinKind = "answer"
	// PinLeaf is a hand edit inside the loaded values file that the render keeps (Provenance.Pinned).
	PinLeaf PinKind = "leaf"
)

// Pin is one value that no longer follows what it derives from (ADR 0045).
type Pin struct {
	Kind PinKind `json:"kind"`
	// ID is set on an answer pin, Path on a leaf pin.
	ID   string `json:"id,omitempty"`
	Path string `json:"path,omitempty"`
	// Value is the kept value; nil for a leaf pin whose loaded node is no scalar.
	Value any `json:"value"`
	// Inherited is what would apply without the pin: the derived value of an answer, "" when nothing derives, or
	// the value the render would have written to a leaf.
	Inherited any `json:"inherited"`
	// Sources are the ids the inherited value depends on, sorted; empty for a leaf of a const target.
	Sources []string `json:"sources"`
	// Foundation owns the pin: the answer itself, or the foundation whose target wrote the leaf.
	Foundation string      `json:"foundation"`
	Label      string      `json:"label"`
	Stage      model.Stage `json:"stage"`
	// Reason says why a loaded table element the table no longer writes stays (Provenance.Reason).
	Reason string `json:"reason,omitempty"`
}

// Pins lists the answer pins of p in FoundationOrder, then the leaf pins of tree in tree order. An answer pin is a
// given answer whose foundation derives its default from other answers: a constant default (a choice's) is left out,
// since picking it is not pinning, and so are synthetic infra.* answers (Stage 4) and an answer p's role over
// catalogue cat silences. A silenced answer stays given and is listed again once its feature is back on.
func Pins(b model.Bundle, p profile.Profile, tree Tree, cat model.Bundle) ([]Pin, error) {
	r, err := resolveGated(b, p, cat)
	if err != nil {
		return nil, err
	}
	pins := []Pin{}
	for _, id := range b.FoundationOrder() {
		v, ok := p.Answers[id]
		f, _ := b.Foundation(id)
		if !ok || model.IsInfraID(id) || !f.HasDefault() || len(f.DefaultRefs()) == 0 || r.silenced(f) {
			continue
		}
		d, err := derived(f, r)
		if err != nil {
			return nil, err
		}
		sources := f.DefaultRefs()
		if src := f.InheritsFrom(); src != "" {
			sources = []string{src}
		}
		pins = append(pins, labelled(b, Pin{Kind: PinAnswer, ID: id, Value: v, Inherited: d, Sources: slices.Clone(sources), Foundation: id}))
	}
	for _, l := range tree.Leaves {
		pv := l.Provenance
		if !pv.Pinned {
			continue
		}
		var v any
		if pv.Kept {
			v = l.Value
		}
		sources := slices.Sorted(slices.Values(pv.Answers))
		if sources == nil {
			sources = []string{}
		}
		pins = append(pins, labelled(b, Pin{Kind: PinLeaf, Path: l.Path.String(), Value: v, Inherited: pv.Rendered, Sources: sources, Foundation: pv.Foundation, Reason: pv.Reason}))
	}
	return pins, nil
}

// labelled sets pin's Label and Stage from its foundation.
func labelled(b model.Bundle, pin Pin) Pin {
	pin.Label, pin.Stage, _ = b.AnswerLabel(pin.Foundation)
	return pin
}
