package ownership

import (
	"cmp"
	"strconv"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// Collision says how an existing release collides with the target.
type Collision string

// The collision kinds; only CollisionSameRelease and CollisionUnmanaged can be confirmed as reconfiguring.
const (
	// CollisionOtherNamespace: a release of the target's name lives in another namespace; release-named
	// cluster-scoped objects collide.
	CollisionOtherNamespace Collision = "otherNamespace"
	// CollisionNamespaceTaken: the target namespace holds another release of the target's chart, or one of the
	// other chart while both render the CR postgres.
	CollisionNamespaceTaken Collision = "namespaceTaken"
	// CollisionOtherChart: a release of the target's namespace and name is of the other chart.
	CollisionOtherChart Collision = "otherChart"
	// CollisionSameRelease: a release of the target's namespace, name and chart; it is reopened or a second
	// participant given the same names.
	CollisionSameRelease Collision = "sameRelease"
	// CollisionUnmanaged: an installation of the target's namespace, name and chart applied without Helm (found by its
	// labels only, e.g. Argo CD); typically the user's own connector whose values are regenerated. Labels-only while
	// the release Secrets were denied is CollisionSameRelease, since it may be a Helm release.
	CollisionUnmanaged Collision = "unmanaged"
	// CollisionUninstalled: a release of the target's namespace and name was uninstalled with its history kept;
	// Helm refuses to install that name again until the history is purged.
	CollisionUninstalled Collision = "uninstalled"
)

// Reconfigurable reports whether c is confirmed away by Env.Reconfigure: the target reopens that installation.
func (c Collision) Reconfigurable() bool {
	return c == CollisionSameRelease || c == CollisionUnmanaged
}

// TargetCollision is one existing release that collides with the target.
type TargetCollision struct {
	Kind    Collision `json:"kind"`
	Release Release   `json:"release"`
}

// Suggestion is a namespace and release name no connector or Trust Anchor release takes.
type Suggestion struct {
	Namespace   string `json:"namespace"`
	ReleaseName string `json:"releaseName"`
}

// Bounds of the free-name search: <value>-2 up to <value>-maxSuffix.
const (
	firstSuffix     = 2
	maxSuffix       = 99
	suffixSeparator = "-"
)

// Collisions lists, sorted, the scan's releases that collide with t; postgresCluster is whether t renders the CR
// postgres (PostgresCluster). Nil without a usable releases probe.
func Collisions(scan *cluster.Result, t profile.Target, postgresCluster bool) []TargetCollision {
	var out []TargetCollision
	for _, r := range releases(scan) {
		if kind, ok := collision(r, t, postgresCluster); ok {
			out = append(out, TargetCollision{Kind: kind, Release: r})
		}
	}
	return out
}

// collision classifies r against t.
func collision(r Release, t profile.Target, postgresCluster bool) (Collision, bool) {
	sameNamespace, sameName := r.Namespace == t.Namespace, r.Name == t.ReleaseName
	switch {
	case r.uninstalled() && sameNamespace && sameName:
		// Helm's history in its namespace holds the name, whether or not its objects are still around.
		return CollisionUninstalled, true
	case !r.live():
		// Its objects are gone; only the history in its own namespace holds the name.
	case sameNamespace && sameName && r.Chart == t.Chart && r.unmanaged():
		return CollisionUnmanaged, true
	case sameNamespace && sameName && r.Chart == t.Chart:
		return CollisionSameRelease, true
	case sameNamespace && sameName:
		return CollisionOtherChart, true
	case sameName:
		return CollisionOtherNamespace, true
	case sameNamespace && namespaceClash(r, t.Chart, postgresCluster):
		return CollisionNamespaceTaken, true
	}
	return "", false
}

// namespaceClash reports whether r and a release of chart cannot share a namespace: same chart, or both render
// the CR postgres.
func namespaceClash(r Release, chart string, postgresCluster bool) bool {
	return r.Chart == chart || (postgresCluster && r.postgresCluster)
}

// FreeTarget suggests a namespace and release name that are free cluster-wide, keeping a free current value. An
// empty field is seeded with the role, or the chart name for no role or custom. false without a usable releases
// probe, when the (non-empty) target is already free, or when no free name lies within the bounds.
func FreeTarget(b model.Bundle, p profile.Profile, scan *cluster.Result, postgresCluster bool) (Suggestion, bool) {
	probe, ok := probeResult(scan, model.ProbeReleases)
	if !ok || probe.Status != cluster.StatusFound {
		return Suggestion{}, false
	}
	existing := releases(scan)
	chart := b.Chart
	seed := p.Role
	if seed == "" || seed == model.RoleCustom {
		seed = chart
	}
	namespace, ns := free(cmp.Or(p.Target.Namespace, seed), profile.MaxNamespaceLength, func(v string) bool {
		for _, r := range existing {
			if r.Namespace == v && r.live() && namespaceClash(r, chart, postgresCluster) {
				return true
			}
		}
		return false
	})
	name, nameOK := free(cmp.Or(p.Target.ReleaseName, seed), profile.MaxReleaseNameLength, func(v string) bool {
		for _, r := range existing {
			if r.Name == v && (r.live() || r.Namespace == namespace) {
				return true
			}
		}
		return false
	})
	if !ns || !nameOK || (namespace == p.Target.Namespace && name == p.Target.ReleaseName) {
		return Suggestion{}, false
	}
	return Suggestion{Namespace: namespace, ReleaseName: name}, true
}

// free returns v when not taken, else the first free v-N, v cut to fit maxLen with the suffix.
func free(v string, maxLen int, taken func(string) bool) (string, bool) {
	if !taken(v) {
		return v, true
	}
	for i := firstSuffix; i <= maxSuffix; i++ {
		suffix := suffixSeparator + strconv.Itoa(i)
		c := v[:min(len(v), maxLen-len(suffix))] + suffix
		if !taken(c) {
			return c, true
		}
	}
	return "", false
}
