package cluster

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/discovery"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	// defaultReachTimeout bounds the GET /version that decides whether the cluster is reachable.
	defaultReachTimeout = 5 * time.Second
	// defaultScanTimeout bounds all probes together, once the cluster is reachable.
	defaultScanTimeout = 20 * time.Second
	// defaultReleasePageSize caps the release Secrets held at once; each carries a full release payload.
	defaultReleasePageSize = 20
	// defaultMetadataPageSize is kubectl's chunk size; an object's metadata is small, and the label lists are long.
	defaultMetadataPageSize = 500
)

// Status is the outcome of one probe.
type Status string

// The probe outcomes. Denied and Failed never fail the scan.
const (
	StatusFound    Status = "found"
	StatusNotFound Status = "notFound"
	StatusDenied   Status = "denied"
	StatusFailed   Status = "failed"
)

// Finding kinds.
const (
	KindController    = "controller"
	KindClusterIssuer = model.AttrClusterIssuer
	KindIssuer        = "issuer"
	KindIngressClass  = "ingressClass"
	KindStorageClass  = "storageClass"
	KindResource      = "resource"
	KindRelease       = "release"
)

// Sources of a release finding: a Helm release Secret, or the labels of the objects an installation applied.
const (
	SourceHelm   = "helm"
	SourceLabels = "labels"
)

// Issuer readiness, from the Ready condition. Empty means the issuer reports no Ready condition.
const (
	StateReady    = "ready"
	StateNotReady = "notReady"
)

// Result is a whole scan. It holds names, namespaces, versions and booleans only.
type Result struct {
	Reachable bool `json:"reachable"`
	// Reason says why the cluster is not reachable; empty when it is.
	Reason Category      `json:"reason,omitempty"`
	Probes []ProbeResult `json:"probes"`
}

// ProbeResult is the outcome of one probe.
type ProbeResult struct {
	ID     string `json:"id"`
	Status Status `json:"status"`
	// Reason is the category of a denied or failed probe.
	Reason Category `json:"reason,omitempty"`
	// Denied lists the resources a found or not-found probe could not read, as resource.group.
	Denied []string  `json:"denied,omitempty"`
	Items  []Finding `json:"items,omitempty"`
}

// Finding is one object a probe saw.
type Finding struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	// Version is the controller version, the API version of a resource, or the chart version of a release.
	Version string `json:"version,omitempty"`
	// Default marks the cluster's default IngressClass or StorageClass.
	Default bool `json:"default,omitempty"`
	// OwnRelease marks a controller installed by, or the release of, the scan's target release.
	OwnRelease bool `json:"ownRelease,omitempty"`
	// ReleaseName and ReleaseNamespace are the Helm release annotations of a controller; empty when unannotated.
	ReleaseName      string `json:"releaseName,omitempty"`
	ReleaseNamespace string `json:"releaseNamespace,omitempty"`
	// PostgresCluster marks a release whose values render the Zalando CR postgres (PostgresClusterKeys).
	PostgresCluster bool `json:"postgresCluster,omitempty"`
	// Detail is the IngressClass controller, the StorageClass provisioner or the release's bundle chart, also when a
	// wrapper chart pulls it in under an alias.
	Detail string `json:"detail,omitempty"`
	// State is an issuer's readiness or a release's Helm status.
	State string `json:"state,omitempty"`
	// Revision is a release's Helm revision.
	Revision int `json:"revision,omitempty"`
	// Sources says how a release was found (SourceHelm, SourceLabels), sorted.
	Sources []string `json:"sources,omitempty"`
}

// IsOwnController reports whether f is a controller of the scan's target release.
func (f Finding) IsOwnController() bool {
	return f.Kind == KindController && f.OwnRelease
}

// IsForeignController reports whether f is a controller the scan's target release did not install, unannotated
// ones included.
func (f Finding) IsForeignController() bool {
	return f.Kind == KindController && !f.OwnRelease
}

// IsControllerOf reports whether f is a controller whose Helm annotations name release in namespace; false for an
// empty release, so a names-free lookup owns nothing.
func (f Finding) IsControllerOf(namespace, release string) bool {
	return f.Kind == KindController && release != "" && f.ReleaseName == release && f.ReleaseNamespace == namespace
}

// HasReleaseAnnotations reports whether f carries Helm release annotations. For a controller that is not the
// target's own, that is the only evidence that the target does not run it.
func (f Finding) HasReleaseAnnotations() bool {
	return f.ReleaseName != ""
}

// ControllerSeen reports whether the probe saw the controller Deployment of its API group.
func (p ProbeResult) ControllerSeen() bool {
	return slices.ContainsFunc(p.Items, func(f Finding) bool { return f.Kind == KindController })
}

// Attributes maps each attribute the probe offers (model.DetectProbes) to the names found for it.
func (p ProbeResult) Attributes() map[string][]string {
	attrs := map[string][]string{}
	for _, attr := range model.DetectProbes[p.ID].Attributes {
		names := []string{}
		for _, f := range p.Items {
			if f.Kind == attr {
				names = append(names, f.Name)
			}
		}
		attrs[attr] = names
	}
	return attrs
}

// ScanOptions configures Scan. Zero timeouts and page size take the defaults.
type ScanOptions struct {
	// ReleaseCharts are the chart names whose releases are reported.
	ReleaseCharts []string
	// Release and Namespace are the target release; a controller it installed is OwnRelease.
	Release   string
	Namespace string
	// OnProbe is called once per probe, in completion order, from Scan's goroutine and never after
	// Scan returns. It is not called when the cluster is unreachable.
	OnProbe         func(ProbeResult)
	ReachTimeout    time.Duration
	ScanTimeout     time.Duration
	ReleasePageSize int64
	// MetadataPageSize pages the labels source's metadata lists.
	MetadataPageSize int64
}

func (o ScanOptions) withDefaults() ScanOptions {
	o.ReachTimeout = cmp.Or(o.ReachTimeout, defaultReachTimeout)
	o.ScanTimeout = cmp.Or(o.ScanTimeout, defaultScanTimeout)
	o.ReleasePageSize = cmp.Or(o.ReleasePageSize, defaultReleasePageSize)
	o.MetadataPageSize = cmp.Or(o.MetadataPageSize, defaultMetadataPageSize)
	return o
}

// probeFunc runs one probe. It may ignore ctx in a discovery call; Scan stops waiting at the deadline.
type probeFunc func(ctx context.Context, c Clients, opts ScanOptions) ProbeResult

type probe struct {
	id  string
	run probeFunc
}

// probes are the implementations of model.DetectProbes.
var probes = []probe{
	{model.ProbeCertManager, probeCertManager},
	{model.ProbePostgresOperator, probePostgresOperator},
	{model.ProbeMongoOperator, probeMongoOperator},
	{model.ProbeIngressClasses, probeIngressClasses},
	{model.ProbeStorageClasses, probeStorageClasses},
	{model.ProbeOTel, probeOTel},
	{model.ProbeReleases, probeReleases},
}

// Scan checks that the cluster answers, then runs every probe concurrently. It returns by the
// deadlines of opts even when a call ignores its context; unfinished probes are Failed/Timeout.
func Scan(ctx context.Context, c Clients, opts ScanOptions) Result {
	return scanWith(ctx, c, opts, probes)
}

func scanWith(ctx context.Context, c Clients, opts ScanOptions, set []probe) Result {
	opts = opts.withDefaults()
	if reason, ok := reach(ctx, c.Discovery, opts.ReachTimeout); !ok {
		return Result{Reason: reason, Probes: []ProbeResult{}}
	}
	ctx, cancel := context.WithTimeout(ctx, opts.ScanTimeout)
	defer cancel()

	// Buffered, so a probe that finishes after the deadline never blocks on its send.
	done := make(chan ProbeResult, len(set))
	for _, p := range set {
		go func() {
			r := p.run(ctx, c, opts)
			r.ID = p.id
			done <- r
		}()
	}
	pending := map[string]bool{}
	for _, p := range set {
		pending[p.id] = true
	}
	results := make([]ProbeResult, 0, len(set))
	report := func(r ProbeResult) {
		delete(pending, r.ID)
		results = append(results, r)
		if opts.OnProbe != nil {
			opts.OnProbe(r)
		}
	}
	for len(pending) > 0 {
		select {
		case r := <-done:
			report(r)
		case <-ctx.Done():
			drain(done, report)
			reason := classify(ctx.Err())
			for _, p := range set {
				if pending[p.id] {
					report(ProbeResult{ID: p.id, Status: StatusFailed, Reason: reason})
				}
			}
		}
	}
	slices.SortFunc(results, func(a, b ProbeResult) int { return cmp.Compare(a.ID, b.ID) })
	return Result{Reachable: true, Probes: results}
}

// drain reports the results that were already sent when the deadline fired.
func drain(done <-chan ProbeResult, report func(ProbeResult)) {
	for {
		select {
		case r := <-done:
			report(r)
		default:
			return
		}
	}
}

// reach asks for the server version and waits at most timeout for the answer.
func reach(ctx context.Context, disc discovery.DiscoveryInterface, timeout time.Duration) (Category, bool) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	answer := make(chan error, 1)
	go func() {
		_, err := discovery.ToDiscoveryInterfaceWithContext(disc).ServerVersionWithContext(ctx)
		answer <- err
	}()
	select {
	case err := <-answer:
		if err != nil {
			return classify(err), false
		}
		return "", true
	case <-ctx.Done():
		return classify(ctx.Err()), false
	}
}

// servedResources returns the resource names served in groupVersion, without subresources. An
// unserved group version is no error: it gives nil.
func servedResources(ctx context.Context, disc discovery.DiscoveryInterface, groupVersion string) ([]string, error) {
	list, err := discovery.ToDiscoveryInterfaceWithContext(disc).ServerResourcesForGroupVersionWithContext(ctx, groupVersion)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range list.APIResources {
		if !isSubresource(r) {
			names = append(names, r.Name)
		}
	}
	return names, nil
}

func isSubresource(r metav1.APIResource) bool {
	return strings.Contains(r.Name, "/")
}

// failure turns the error of a probe's main call into its result.
func failure(err error) ProbeResult {
	reason := classify(err)
	if reason == Forbidden {
		return ProbeResult{Status: StatusDenied, Reason: reason}
	}
	return ProbeResult{Status: StatusFailed, Reason: reason}
}
