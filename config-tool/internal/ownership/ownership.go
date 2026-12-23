// Package ownership judges, from a cluster scan and the user's own answer, which release may own the cluster-wide
// dependencies and which namespace and release name are free (US-4.6, ADR 0041). It never writes anything.
package ownership

import (
	"cmp"
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Reason says why a cluster-wide dependency's bundled mode is refused.
type Reason string

// The reasons of a refusal.
const (
	// ReasonOtherRelease: the scan found another connector or Trust Anchor release.
	ReasonOtherRelease Reason = "otherRelease"
	// ReasonForeignController: the dependency's controller runs outside the target release, or unannotated.
	ReasonForeignController Reason = "foreignController"
	// ReasonDeclared: the user answered that another connector or Trust Anchor already runs in the cluster.
	ReasonDeclared Reason = "declared"
)

// statusUninstalled is the Helm status of a release uninstalled with its history kept.
const statusUninstalled = "uninstalled"

// Release is an existing connector or Trust Anchor release, as the UI shows it.
type Release struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Chart     string `json:"chart"`
	Version   string `json:"version,omitempty"`
	State     string `json:"state,omitempty"`
	// Sources says how the release was found (cluster.SourceHelm, cluster.SourceLabels), sorted.
	Sources []string `json:"sources,omitempty"`
	// HelmUnread: the probe could not read Helm release Secrets, so a labels-only release may still be a Helm one.
	HelmUnread bool `json:"helmUnread,omitempty"`
	// postgresCluster is cluster.Finding.PostgresCluster; only collisions read it.
	postgresCluster bool
}

// uninstalled reports whether r was uninstalled with its history kept: its objects are gone, but Helm still holds
// its name in its namespace.
func (r Release) uninstalled() bool {
	return r.State == statusUninstalled
}

// live reports whether r's objects are in the cluster: it is not uninstalled, or their labels were found anyway.
func (r Release) live() bool {
	return !r.uninstalled() || slices.Contains(r.Sources, cluster.SourceLabels)
}

// unmanaged reports whether r was found by its labels only while the release Secrets were readable, so no Helm release
// holds it (applied without Helm).
func (r Release) unmanaged() bool {
	return !r.HelmUnread && slices.Contains(r.Sources, cluster.SourceLabels) && !slices.Contains(r.Sources, cluster.SourceHelm)
}

// Refusal is why one cluster-wide dependency must not be bundled by the target release.
type Refusal struct {
	Dependency  string            `json:"dependency"`
	Reasons     []Reason          `json:"reasons"`
	Releases    []Release         `json:"releases,omitempty"`
	Controllers []cluster.Finding `json:"controllers,omitempty"`
	// Verified means the scan shows the target release does not run the controller, so bundled may be blocked.
	Verified bool `json:"verified"`
}

// OtherReleases lists, sorted by namespace and name, the live releases of the scan other than the target. It compares
// with t, not OwnRelease, so a lookup without names works; nil without a usable scan.
func OtherReleases(scan *cluster.Result, t profile.Target) []Release {
	var out []Release
	for _, r := range releases(scan) {
		if r.live() && (r.Namespace != t.Namespace || r.Name != t.ReleaseName) {
			out = append(out, r)
		}
	}
	return out
}

// Refusals returns, keyed by dependency id, every cluster-wide dependency with a bundled mode that the target must
// not bundle, whatever its current mode. A controller of the target release always keeps bundled. Controllers are
// judged against p.Target, like releases, never OwnRelease, so a scan taken without or with other names stays valid.
func Refusals(b model.Bundle, p profile.Profile, scan *cluster.Result) map[string]Refusal {
	out := map[string]Refusal{}
	others := OtherReleases(scan, p.Target)
	own := func(f cluster.Finding) bool { return f.IsControllerOf(p.Target.Namespace, p.Target.ReleaseName) }
	for _, d := range b.Infrastructure {
		if _, ok := d.Mode(model.ModeBundled); !d.ClusterWide || !ok {
			continue
		}
		probe, scanned := dependencyProbe(scan, d)
		if scanned && slices.ContainsFunc(probe.Items, own) {
			continue
		}
		r := Refusal{Dependency: d.ID}
		if len(others) > 0 {
			r.Reasons, r.Releases = append(r.Reasons, ReasonOtherRelease), others
		}
		if scanned {
			for _, f := range probe.Items {
				if f.Kind == cluster.KindController && !own(f) {
					r.Controllers = append(r.Controllers, f)
				}
			}
		}
		if len(r.Controllers) > 0 {
			r.Reasons = append(r.Reasons, ReasonForeignController)
		}
		if p.Target.SharedCluster {
			r.Reasons = append(r.Reasons, ReasonDeclared)
		}
		if len(r.Reasons) == 0 {
			continue
		}
		// Only no served CRD, or controllers that all carry another release's annotations, show that the target does
		// not run the controller: an unannotated one beside them may still be the target's own.
		r.Verified = scanned && (probe.Status == cluster.StatusNotFound ||
			len(r.Controllers) > 0 && !slices.ContainsFunc(r.Controllers, withoutReleaseAnnotations))
		out[d.ID] = r
	}
	return out
}

// withoutReleaseAnnotations reports whether f carries no Helm release annotations, so it may belong to any release.
func withoutReleaseAnnotations(f cluster.Finding) bool { return !f.HasReleaseAnnotations() }

// dependencyProbe returns the probe result of d's detect entry; false without a reachable scan reporting it.
func dependencyProbe(scan *cluster.Result, d model.Dependency) (cluster.ProbeResult, bool) {
	if d.Detect == nil {
		return cluster.ProbeResult{}, false
	}
	return probeResult(scan, d.Detect.Probe)
}

// probeResult returns the result of probe id; false without a reachable scan reporting it.
func probeResult(scan *cluster.Result, id string) (cluster.ProbeResult, bool) {
	if scan == nil || !scan.Reachable {
		return cluster.ProbeResult{}, false
	}
	i := slices.IndexFunc(scan.Probes, func(r cluster.ProbeResult) bool { return r.ID == id })
	if i < 0 {
		return cluster.ProbeResult{}, false
	}
	return scan.Probes[i], true
}

// releases lists the scan's releases, uninstalled ones included, sorted; nil unless the releases probe found some.
func releases(scan *cluster.Result) []Release {
	probe, ok := probeResult(scan, model.ProbeReleases)
	if !ok || probe.Status != cluster.StatusFound {
		return nil
	}
	helmUnread := slices.Contains(probe.Denied, cluster.SecretsResource)
	var out []Release
	for _, f := range probe.Items {
		if f.Kind != cluster.KindRelease {
			continue
		}
		out = append(out, Release{
			Name: f.Name, Namespace: f.Namespace, Chart: f.Detail, Version: f.Version, State: f.State,
			Sources: f.Sources, HelmUnread: helmUnread, postgresCluster: f.PostgresCluster,
		})
	}
	slices.SortFunc(out, func(a, b Release) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// PostgresCluster reports whether a target of chart with values v renders the Zalando CR postgres; true for a chart
// without a known switch, as the releases probe assumes.
func PostgresCluster(chart string, v render.Values) bool {
	keys, ok := cluster.PostgresClusterKeys[chart]
	if !ok {
		return true
	}
	p := make(roundtrip.Path, 0, len(keys))
	for _, k := range keys {
		p = append(p, roundtrip.Key(k))
	}
	return v.Bool(p, true)
}
