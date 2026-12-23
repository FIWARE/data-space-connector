package cluster

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"

	"github.com/Masterminds/semver/v3"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Helm 3's Secret storage driver.
const (
	releaseSelector     = "owner=helm"
	releaseSecretType   = corev1.SecretType("helm.sh/release.v1")
	releaseKey          = "release"
	releaseNameLabel    = "name"
	releaseVersionLabel = "version"
	// maxReleasePayloadBytes caps a decompressed release; Helm keeps the compressed one under the
	// 1 MiB Secret limit, so a real release stays far below.
	maxReleasePayloadBytes = 64 << 20
	unknownReleaseStatus   = "unknown"
)

// gzipMagic starts a compressed release, as Helm's decoder checks.
var gzipMagic = []byte{0x1f, 0x8b, 0x08}

// helmStatuses is Helm's release status vocabulary; any other value is reported as unknown.
var helmStatuses = []string{
	"unknown", "deployed", "uninstalled", "superseded", "failed", "uninstalling",
	"pending-install", "pending-upgrade", "pending-rollback",
}

var (
	errReleaseTooLarge = errors.New("release payload exceeds the size cap")
	errReleaseCorrupt  = errors.New("release payload cannot be decoded")
)

// Charts whose releases render the Zalando CR postgres, the only value a release probe reads (ADR 0041).
const (
	ChartConnector   = "data-space-connector"
	ChartTrustAnchor = "trust-anchor"
)

// PostgresClusterKeys is, per chart, the values path whose bool decides whether a release renders the CR postgres;
// an absent key means the chart default true.
var PostgresClusterKeys = map[string][]string{
	ChartConnector:   {"decentralizedIam", "vcAuthentication", "managedPostgres", "enabled"},
	ChartTrustAnchor: {"managedPostgres", "enabled"},
}

// releaseMeta declares the only fields read from a release payload. Manifests are skipped undecoded, and of the
// values only the top-level entries are kept raw, for releaseConfigAt.
type releaseMeta struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Version   int    `json:"version"`
	Info      struct {
		Status string `json:"status"`
	} `json:"info"`
	Chart struct {
		Metadata struct {
			Name         string `json:"name"`
			Version      string `json:"version"`
			Dependencies []struct {
				Name    string `json:"name"`
				Alias   string `json:"alias"`
				Version string `json:"version"`
			} `json:"dependencies"`
		} `json:"metadata"`
		// Lock is Chart.lock; Helm serializes no resolved subcharts, so it is the only source of their versions.
		Lock *struct {
			Dependencies []struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"dependencies"`
		} `json:"lock"`
	} `json:"chart"`
	Config map[string]json.RawMessage `json:"config"`
}

// releaseConfig mirrors PostgresClusterKeys, one branch per chart; releaseConfigAccessors reads them.
type releaseConfig struct {
	DecentralizedIam struct {
		VCAuthentication struct {
			ManagedPostgres enabledFlag `json:"managedPostgres"`
		} `json:"vcAuthentication"`
	} `json:"decentralizedIam"`
	ManagedPostgres enabledFlag `json:"managedPostgres"`
}

type enabledFlag struct {
	Enabled optionalBool `json:"enabled"`
}

// optionalBool is set only by a JSON bool; null or any other type leaves it unset and is no decode error.
type optionalBool struct {
	set, value bool
}

// UnmarshalJSON implements json.Unmarshaler and never fails.
func (b *optionalBool) UnmarshalJSON(data []byte) error {
	// Decoding a bool from null succeeds without setting it, so the literal decides.
	switch string(data) {
	case "true":
		b.set, b.value = true, true
	case "false":
		b.set, b.value = true, false
	}
	return nil
}

// or returns the value, or def when unset.
func (b optionalBool) or(def bool) bool {
	if !b.set {
		return def
	}
	return b.value
}

// releaseConfigAccessors reads each chart's PostgresClusterKeys leaf; a test keeps both in sync.
var releaseConfigAccessors = map[string]func(releaseConfig) optionalBool{
	ChartConnector:   func(c releaseConfig) optionalBool { return c.DecentralizedIam.VCAuthentication.ManagedPostgres.Enabled },
	ChartTrustAnchor: func(c releaseConfig) optionalBool { return c.ManagedPostgres.Enabled },
}

// releaseConfigAt decodes the postgres switches of the values below valuesKey, or of all values when it is empty.
// A user value of an unexpected type leaves its switch unset, so the chart default applies.
func releaseConfigAt(config map[string]json.RawMessage, valuesKey string) releaseConfig {
	var c releaseConfig
	raw, err := json.Marshal(config)
	if valuesKey != "" {
		raw, err = config[valuesKey], nil
	}
	if err != nil || raw == nil {
		return c
	}
	// Unmarshal fills what it can around a type error, and raw came out of the decoder, so it is valid JSON.
	_ = json.Unmarshal(raw, &c)
	return c
}

// postgresCluster reports whether a release of chart with config renders the CR postgres; true when unknown.
func postgresCluster(chart string, c releaseConfig) bool {
	read, ok := releaseConfigAccessors[chart]
	return !ok || read(c).or(true)
}

// bundleMatch is one bundle chart a release installs. valuesKeys holds the key of the wrapper's values each
// declaration reads, or one empty key for the release's own chart; version is empty when unknown.
type bundleMatch struct {
	chart, version string
	valuesKeys     []string
}

// bundleCharts lists the bundle charts meta installs. A bundle chart at the top level is the only match. Otherwise
// each bundle chart among the wrapper's direct dependencies matches once, disabled or not: its first declaration
// gives the version, and every declaration adds its values key.
func bundleCharts(meta releaseMeta, charts []string) []bundleMatch {
	md := meta.Chart.Metadata
	if slices.Contains(charts, md.Name) {
		return []bundleMatch{{chart: md.Name, version: md.Version, valuesKeys: []string{""}}}
	}
	var matches []bundleMatch
	for _, dep := range md.Dependencies {
		if !slices.Contains(charts, dep.Name) {
			continue
		}
		key := cmp.Or(dep.Alias, dep.Name)
		if i := slices.IndexFunc(matches, func(m bundleMatch) bool { return m.chart == dep.Name }); i >= 0 {
			matches[i].valuesKeys = append(matches[i].valuesKeys, key)
			continue
		}
		matches = append(matches, bundleMatch{chart: dep.Name, version: lockedVersion(meta, dep.Name, dep.Version), valuesKeys: []string{key}})
	}
	return matches
}

// postgresClusterAny reports whether any declaration of m renders the CR postgres; each one renders its own.
func postgresClusterAny(m bundleMatch, config map[string]json.RawMessage) bool {
	return slices.ContainsFunc(m.valuesKeys, func(key string) bool { return postgresCluster(m.chart, releaseConfigAt(config, key)) })
}

// lockedVersion is the version of dependency name in Chart.lock, else constraint when it pins an exact version,
// else empty: a range says nothing about what was installed.
func lockedVersion(meta releaseMeta, name, constraint string) string {
	if lock := meta.Chart.Lock; lock != nil {
		for _, d := range lock.Dependencies {
			if d.Name == name {
				return d.Version
			}
		}
	}
	if _, err := semver.StrictNewVersion(constraint); err == nil {
		return constraint
	}
	return ""
}

type releaseKeyID struct{ namespace, name string }

// latestRelease is the highest revision seen of one release, with one finding per bundle chart it installs; a
// release of a foreign chart that wraps none has none.
type latestRelease struct {
	revision int
	findings []Finding
}

// probeReleases reports every installation of opts.ReleaseCharts, from Helm release Secrets and from object labels,
// merged per (namespace, name, chart). A forbidden list is a Denied part, and the probe is denied only when every
// list was; any other error fails it, so a partial result never passes as complete.
func probeReleases(ctx context.Context, c Clients, opts ScanOptions) ProbeResult {
	var denied []string
	helm, err := helmReleases(ctx, c, opts)
	switch {
	case apierrors.IsForbidden(err):
		denied = append(denied, SecretsResource)
	case err != nil:
		return failure(err)
	}
	labels, deniedLabels, err := labelReleases(ctx, c, opts)
	if err != nil {
		return failure(err)
	}
	denied = append(denied, deniedLabels...)
	if len(denied) == 1+len(labelledLists) {
		return ProbeResult{Status: StatusDenied, Reason: Forbidden}
	}
	result := ProbeResult{Status: StatusNotFound, Denied: denied, Items: mergeReleases(helm, labels)}
	if len(result.Items) > 0 {
		result.Status = StatusFound
	}
	return result
}

// mergeReleases lets a helm finding absorb the labels finding of the same installation and chart, adding only the
// source: Helm's state, revision and postgres switch win. The result is sorted.
func mergeReleases(helm, labels []Finding) []Finding {
	merged := slices.Clone(helm)
	for _, l := range labels {
		i := slices.IndexFunc(merged, func(h Finding) bool {
			return h.Namespace == l.Namespace && h.Name == l.Name && h.Detail == l.Detail
		})
		if i < 0 {
			merged = append(merged, l)
			continue
		}
		merged[i].Sources = append(slices.Clone(merged[i].Sources), SourceLabels)
		slices.Sort(merged[i].Sources)
	}
	slices.SortFunc(merged, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Detail, b.Detail))
	})
	return merged
}

// helmReleases reports the latest revision of every release of opts.ReleaseCharts. It reads the release Secrets
// page by page and keeps only metadata and the postgres switch; one corrupt payload is an error.
func helmReleases(ctx context.Context, c Clients, opts ScanOptions) ([]Finding, error) {
	latest := map[releaseKeyID]latestRelease{}
	list := metav1.ListOptions{LabelSelector: releaseSelector, Limit: opts.ReleasePageSize}
	for {
		page, err := c.Core.CoreV1().Secrets(metav1.NamespaceAll).List(ctx, list)
		if err != nil {
			return nil, err
		}
		for i := range page.Items {
			if err := keepLatest(latest, &page.Items[i], opts); err != nil {
				return nil, err
			}
		}
		if page.Continue == "" {
			break
		}
		list.Continue = page.Continue
	}
	var findings []Finding
	for _, r := range latest {
		findings = append(findings, r.findings...)
	}
	return findings, nil
}

// keepLatest decodes s when its revision beats the one kept for its release.
func keepLatest(latest map[releaseKeyID]latestRelease, s *corev1.Secret, opts ScanOptions) error {
	if s.Type != releaseSecretType {
		return nil
	}
	key := releaseKeyID{s.Namespace, s.Labels[releaseNameLabel]}
	kept, seen := latest[key]
	// The label lets superseded revisions be skipped undecoded; a missing one forces a decode.
	if v, err := strconv.Atoi(s.Labels[releaseVersionLabel]); err == nil && seen && v <= kept.revision {
		return nil
	}
	meta, err := decodeRelease(s.Data[releaseKey], maxReleasePayloadBytes)
	if err != nil {
		return err
	}
	if seen && meta.Version <= kept.revision {
		return nil
	}
	entry := latestRelease{revision: meta.Version}
	status := meta.Info.Status
	if !slices.Contains(helmStatuses, status) {
		status = unknownReleaseStatus
	}
	for _, m := range bundleCharts(meta, opts.ReleaseCharts) {
		entry.findings = append(entry.findings, Finding{
			Kind:      KindRelease,
			Name:      meta.Name,
			Namespace: s.Namespace,
			Version:   m.version,
			Detail:    m.chart,
			State:     status,
			Revision:  meta.Version,
			// The scan's Release is a release name, so an empty one never matches a stored release.
			OwnRelease:      opts.Release != "" && meta.Name == opts.Release && s.Namespace == opts.Namespace,
			PostgresCluster: postgresClusterAny(m, meta.Config),
			Sources:         []string{SourceHelm},
		})
	}
	latest[key] = entry
	return nil
}

// decodeRelease reads the metadata of a release payload as Helm encodes it: base64, then gzip
// when the magic bytes are present. More than limit decoded bytes give errReleaseTooLarge.
func decodeRelease(data []byte, limit int64) (releaseMeta, error) {
	raw := make([]byte, base64.StdEncoding.DecodedLen(len(data)))
	n, err := base64.StdEncoding.Decode(raw, data)
	if err != nil {
		return releaseMeta{}, errReleaseCorrupt
	}
	raw = raw[:n]
	var r io.Reader = bytes.NewReader(raw)
	if bytes.HasPrefix(raw, gzipMagic) {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return releaseMeta{}, errReleaseCorrupt
		}
		defer gz.Close()
		r = gz
	}
	var meta releaseMeta
	// User values are kept raw here and decoded by releaseConfigAt, which tolerates their types.
	err = json.NewDecoder(&cappedReader{r: r, left: limit}).Decode(&meta)
	switch {
	case err == nil:
		return meta, nil
	case errors.Is(err, errReleaseTooLarge):
		return releaseMeta{}, err
	default:
		return releaseMeta{}, errReleaseCorrupt
	}
}

// cappedReader fails once more than left bytes are read, instead of truncating silently.
type cappedReader struct {
	r    io.Reader
	left int64
}

func (c *cappedReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, errReleaseTooLarge
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}
