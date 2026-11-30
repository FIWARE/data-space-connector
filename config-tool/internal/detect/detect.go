// Package detect turns a cluster scan into per-dependency mode suggestions (ADR 0028).
// It only decides; merging a suggestion into the choices is the UI reducer's job.
package detect

import (
	"maps"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// Action is what a suggestion asks of a dependency's choice.
type Action string

// The actions of a suggestion.
const (
	// ActionSet pre-selects Mode and fills Answers.
	ActionSet Action = "set"
	// ActionClear resets a detected choice: no mode, the detect answers removed.
	ActionClear Action = "clear"
	// ActionKeep leaves the choice as it is.
	ActionKeep Action = "keep"
)

// Suggestion is the scan's verdict on one dependency.
type Suggestion struct {
	Action Action `json:"action"`
	// Mode is the mode to pre-select; set only with ActionSet.
	Mode string `json:"mode,omitempty"`
	// Answers holds the question answers an attribute with exactly one value fills; ActionSet with Mode only.
	Answers map[string]string `json:"answers,omitempty"`
	// Options lists every value found for each detect answer, as suggestions for the user.
	Options map[string][]string `json:"options,omitempty"`
	Probe   string              `json:"probe"`
}

// Suggest returns a suggestion for every dependency of b that has a detect: entry, keyed by dependency id.
// An unreachable scan, and a probe the scan did not report, give ActionKeep.
func Suggest(b *model.Bundle, r cluster.Result) map[string]Suggestion {
	out := map[string]Suggestion{}
	for _, d := range b.Infrastructure {
		if d.Detect == nil {
			continue
		}
		s := Suggestion{Action: ActionKeep, Probe: d.Detect.Probe}
		if i := slices.IndexFunc(r.Probes, func(p cluster.ProbeResult) bool { return p.ID == d.Detect.Probe }); r.Reachable && i >= 0 {
			s = suggest(d.Detect, r.Probes[i])
		}
		out[d.ID] = s
	}
	return out
}

// suggest decides one dependency from its probe: the controller's owner, not the served CRD, picks the mode.
func suggest(e *model.Detect, p cluster.ProbeResult) Suggestion {
	s := Suggestion{Action: ActionKeep, Probe: e.Probe, Options: options(e, p)}
	switch {
	case p.Status == cluster.StatusNotFound:
		s.Action = ActionClear
	case p.Status != cluster.StatusFound || !p.ControllerSeen():
	case slices.ContainsFunc(p.Items, isOwnController):
		s.Action, s.Mode = ActionSet, e.OwnRelease
	default:
		s.Action, s.Mode, s.Answers = ActionSet, e.Mode, answers(s.Options)
	}
	return s
}

// isOwnController reports whether f is a controller of the scan's target release.
func isOwnController(f cluster.Finding) bool {
	return f.Kind == cluster.KindController && f.OwnRelease
}

// options lists the names found per detect answer, keyed by question id; nil when no detect answer has a value.
func options(e *model.Detect, p cluster.ProbeResult) map[string][]string {
	var out map[string][]string
	for _, q := range slices.Sorted(maps.Keys(e.Answers)) {
		var names []string
		for _, f := range p.Items {
			if f.Kind == e.Answers[q] {
				names = append(names, f.Name)
			}
		}
		if len(names) == 0 {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		slices.Sort(names)
		out[q] = slices.Compact(names)
	}
	return out
}

// answers fills each question that has exactly one option; nil when none has.
func answers(opts map[string][]string) map[string]string {
	var out map[string]string
	for q, names := range opts {
		if len(names) != 1 {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[q] = names[0]
	}
	return out
}
