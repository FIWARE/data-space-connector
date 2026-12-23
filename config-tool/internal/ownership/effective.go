package ownership

import (
	"maps"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/detect"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Origin says where an effective mode comes from.
type Origin string

// The origins of an effective mode; empty while there is none.
const (
	// OriginProfile: the profile's stored choice.
	OriginProfile Origin = "profile"
	// OriginLoaded: the loaded values file sets an owner switch true, which counts as a loaded bundled choice.
	OriginLoaded Origin = "loaded"
	// OriginChartDefault: the mode is unset and the chart installs the dependency by default, or a feature that is on
	// deploys it (impliedBy).
	OriginChartDefault Origin = "chartDefault"
)

// Env is what the ownership rules read besides the profile; the zero value means no scan and no confirmation.
type Env struct {
	// Scan is the session's cluster scan; nil without one.
	Scan *cluster.Result
	// Reconfigure confirms that the release, or the installation applied without Helm, of the target's namespace, name
	// and chart is the one being reopened (Collision.Reconfigurable).
	Reconfigure bool
}

// EffectiveMode is the mode d runs with under p and the values v (ADR 0041): a stored tool suggestion yields to an
// owner switch the loaded file sets true, and an unset mode falls back to that switch, then to DefaultMode.
// on reports the effective feature state; nil means every feature is off.
func EffectiveMode(d model.Dependency, p profile.Profile, on func(string) bool, v render.Values) (string, Origin) {
	c := p.Infrastructure[d.ID]
	loaded := loadedOwner(d, v)
	switch {
	case c.Mode != "" && (c.Source == "" || !loaded):
		return c.Mode, OriginProfile
	case loaded:
		return model.ModeBundled, OriginLoaded
	}
	if mode := DefaultMode(d, on, v); mode != "" {
		return mode, OriginChartDefault
	}
	return "", ""
}

// DefaultMode is the mode d runs with while the user chose none, ignoring a loaded owner switch: d's chartDefault
// unless v sets its switch false, then d's impliedBy while one of its features is on (nil on: none is). Empty for none.
func DefaultMode(d model.Dependency, on func(string) bool, v render.Values) string {
	if cd := d.ChartDefault; cd != nil {
		// The bundle validated the switch.
		if sw, err := roundtrip.ParsePath(cd.Switch); err == nil && v.Bool(sw, true) {
			return cd.Mode
		}
	}
	if ib := d.ImpliedBy; ib != nil && on != nil && slices.ContainsFunc(ib.Features, on) {
		return ib.Mode
	}
	return ""
}

// loadedOwner reports whether the loaded file sets one of d's owner switches true.
func loadedOwner(d model.Dependency, v render.Values) bool {
	return slices.ContainsFunc(d.OwnerSwitches(), func(p roundtrip.Path) bool {
		on, ok := v.LoadedBool(p)
		return ok && on
	})
}

// toolChoice reports whether c is a stored tool suggestion rather than the user's or a loaded choice.
func toolChoice(c profile.InfraChoice) bool {
	return c.Source == profile.SourceDetected || c.Source == profile.SourceRefused
}

// Settle returns a copy of p without the tool-suggested choices of cluster-wide dependencies whose owner switch the
// loaded file res sets true, so neither render nor check overwrites a loaded bundled with a stored suggestion.
func Settle(b model.Bundle, p profile.Profile, res *load.Result) profile.Profile {
	v := render.NewValues(render.Tree{}, res)
	var drop []string
	for _, d := range b.Infrastructure {
		if c, ok := p.Infrastructure[d.ID]; ok && d.ClusterWide && toolChoice(c) && loadedOwner(d, v) {
			drop = append(drop, d.ID)
		}
	}
	if len(drop) == 0 {
		return p
	}
	p.Infrastructure = maps.Clone(p.Infrastructure)
	for _, id := range drop {
		delete(p.Infrastructure, id)
	}
	return p
}

// Suggest merges US-4.3's detection over scan (nil for none) with the refusals: a refused cluster-wide dependency
// whose choice is unset or a tool suggestion gets cluster, a refused choice whose refusal has gone is cleared, and a
// loaded bundled is kept, its stored suggestion cleared. So is every dependency under an unverified refusal when the
// target may be the owner (see mayOwn). The user's choice is never touched.
// Detection reads the scan-time OwnRelease while refusals compare annotations with p.Target, so scan must have been
// taken for p.Target; Stage 4 drops the scan on every target change.
func Suggest(b *model.Bundle, p profile.Profile, scan *cluster.Result, v render.Values) map[string]detect.Suggestion {
	out := map[string]detect.Suggestion{}
	if scan != nil {
		out = detect.Suggest(b, *scan)
	}
	refusals := Refusals(*b, p, scan)
	for _, d := range b.Infrastructure {
		if !d.ClusterWide {
			continue
		}
		c := p.Infrastructure[d.ID]
		s, detected := out[d.ID]
		if d.Detect != nil {
			s.Probe = d.Detect.Probe
		}
		r, refused := refusals[d.ID]
		if refused {
			s.Refused = reasonStrings(r.Reasons)
		}
		// Cluster-wide only, and the bundle refuses impliedBy there, so feature state does not matter.
		_, origin := EffectiveMode(d, p, nil, v)
		protected := origin == OriginLoaded || refused && !r.Verified && mayOwn(*b, d, p, scan, v)
		switch {
		case protected && toolChoice(c) && c.Mode != model.ModeBundled:
			s = clearOf(s)
		case protected, refused && c.Mode != "" && !toolChoice(c):
			s = keepOf(s)
		case refused:
			if !detected || s.Action != detect.ActionSet || s.Mode != model.ModeCluster {
				s.Answers = nil
			}
			s.Action, s.Mode = detect.ActionSet, model.ModeCluster
		case c.Source == profile.SourceRefused && !(detected && s.Action == detect.ActionSet):
			s = clearOf(s)
		case !detected:
			continue
		}
		out[d.ID] = s
	}
	return out
}

// chartDefaultBundled reports whether d runs bundled by the chart default once a stored tool suggestion is set aside.
// It reads the loaded file only, since the rendered tree still holds the switch the stored suggestion writes.
func chartDefaultBundled(d model.Dependency, p profile.Profile, v render.Values) bool {
	if c := p.Infrastructure[d.ID]; toolChoice(c) {
		p.Infrastructure = maps.Clone(p.Infrastructure)
		delete(p.Infrastructure, d.ID)
	}
	mode, origin := EffectiveMode(d, p, nil, v.LoadedOnly())
	return origin == OriginChartDefault && mode == model.ModeBundled
}

// mayOwn reports whether the target may be the release that runs d: the scan holds the target's own release, or a
// values file is loaded (an existing release is reopened) and the chart default installs d. Switching such a release
// to cluster would uninstall the operator every participant depends on.
func mayOwn(b model.Bundle, d model.Dependency, p profile.Profile, scan *cluster.Result, v render.Values) bool {
	t := p.Target
	own := slices.ContainsFunc(releases(scan), func(r Release) bool {
		return r.live() && r.Namespace == t.Namespace && r.Name == t.ReleaseName && r.Chart == b.Chart
	})
	return own || v.HasLoaded() && chartDefaultBundled(d, p, v)
}

// keepOf is s turned into ActionKeep; options and refusal reasons stay for display.
func keepOf(s detect.Suggestion) detect.Suggestion {
	s.Action, s.Mode, s.Answers = detect.ActionKeep, "", nil
	return s
}

// clearOf is s turned into ActionClear.
func clearOf(s detect.Suggestion) detect.Suggestion {
	s.Action, s.Mode, s.Answers = detect.ActionClear, "", nil
	return s
}

// reasonStrings are rs as strings, the form detect.Suggestion carries them in.
func reasonStrings(rs []Reason) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = string(r)
	}
	return out
}
