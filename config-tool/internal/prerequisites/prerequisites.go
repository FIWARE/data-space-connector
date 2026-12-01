// Package prerequisites lists the cluster-wide prerequisites to install before the connector (US-4.4).
// It never runs or writes anything: the scan comes in as a value and the commands go out as text (ADR 0029).
package prerequisites

import (
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// Reason says why a prerequisite counts as missing.
type Reason string

// The reasons of a missing prerequisite.
const (
	// ReasonNotScanned: there was no scan, or the cluster was unreachable.
	ReasonNotScanned Reason = "notScanned"
	// ReasonNotFound: the probe found neither the CRDs nor a controller.
	ReasonNotFound Reason = "notFound"
	// ReasonNoController: the CRDs are served but no controller Deployment was seen.
	ReasonNoController Reason = "noController"
	// ReasonOwnRelease: every controller seen belongs to this release, which drops it in mode cluster.
	ReasonOwnRelease Reason = "ownRelease"
	// ReasonUnknown: the probe was denied, failed or not reported, or it could not list the controller Deployments.
	ReasonUnknown Reason = "unknown"
)

// Prerequisite is one cluster-wide dependency to install once, outside the connector's release.
type Prerequisite struct {
	Dependency string `json:"dependency"`
	Title      string `json:"title"`
	Reason     Reason `json:"reason"`
	Probe      string `json:"probe"`
	// Install is the structured spec a later Run (US-10.1) consumes; Commands is what is shown and copied.
	Install  model.InstallSpec `json:"install"`
	Commands []string          `json:"commands"`
}

// Missing lists, in bundle order, every visible dependency in mode cluster whose controller the scan did not
// find outside this release. A nil scan reports each as ReasonNotScanned. The result is never nil.
func Missing(b model.Bundle, p profile.Profile, scan *cluster.Result) []Prerequisite {
	out := []Prerequisite{}
	for _, d := range b.Infrastructure {
		if d.Install == nil || !p.FeaturesOn(b, d.Features) || p.Infrastructure[d.ID].Mode != model.ModeCluster {
			continue
		}
		probe := ""
		if d.Detect != nil {
			probe = d.Detect.Probe
		}
		reason, present := status(scan, probe)
		if present {
			continue
		}
		out = append(out, Prerequisite{
			Dependency: d.ID, Title: d.Title, Reason: reason, Probe: probe,
			Install: *d.Install, Commands: d.Install.Commands(p.Target.Namespace),
		})
	}
	return out
}

// status reads probe from scan; present means a controller this release does not own was seen.
func status(scan *cluster.Result, probe string) (Reason, bool) {
	if scan == nil || !scan.Reachable {
		return ReasonNotScanned, false
	}
	i := slices.IndexFunc(scan.Probes, func(r cluster.ProbeResult) bool { return r.ID == probe })
	if i < 0 {
		return ReasonUnknown, false
	}
	r := scan.Probes[i]
	switch {
	case r.Status == cluster.StatusNotFound:
		return ReasonNotFound, false
	case r.Status != cluster.StatusFound:
		return ReasonUnknown, false
	case slices.ContainsFunc(r.Items, isForeignController):
		return "", true
	case r.ControllerSeen():
		return ReasonOwnRelease, false
	case slices.Contains(r.Denied, cluster.DeploymentsResource):
		return ReasonUnknown, false
	default:
		return ReasonNoController, false
	}
}

// isForeignController reports whether f is a controller the scan's target release did not install.
func isForeignController(f cluster.Finding) bool {
	return f.Kind == cluster.KindController && !f.OwnRelease
}
