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
	"strings"

	corev1 "k8s.io/api/core/v1"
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

// Charts whose releases render the Zalando CR postgres, the only value a release probe reads (ADR 0031).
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

// configField is the JSON field of a release's user-supplied values.
const configField = "config"

// releaseMeta declares the only fields read from a release payload; manifests and every value but the
// PostgresClusterKeys are skipped undecoded.
type releaseMeta struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Version   int    `json:"version"`
	Info      struct {
		Status string `json:"status"`
	} `json:"info"`
	Chart struct {
		Metadata struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"metadata"`
	} `json:"chart"`
	Config releaseConfig `json:"config"`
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

// postgresCluster reports whether a release of chart with config renders the CR postgres; true when unknown.
func postgresCluster(chart string, c releaseConfig) bool {
	read, ok := releaseConfigAccessors[chart]
	return !ok || read(c).or(true)
}

type releaseKeyID struct{ namespace, name string }

// latestRelease is the highest revision seen of one release; finding is nil for a foreign chart.
type latestRelease struct {
	revision int
	finding  *Finding
}

// probeReleases reports the latest revision of every release of opts.ReleaseCharts. It reads the
// release Secrets page by page and keeps only metadata and the postgres switch; one corrupt payload fails the probe.
func probeReleases(ctx context.Context, c Clients, opts ScanOptions) ProbeResult {
	latest := map[releaseKeyID]latestRelease{}
	list := metav1.ListOptions{LabelSelector: releaseSelector, Limit: opts.ReleasePageSize}
	for {
		page, err := c.Core.CoreV1().Secrets(metav1.NamespaceAll).List(ctx, list)
		if err != nil {
			return failure(err)
		}
		for i := range page.Items {
			if err := keepLatest(latest, &page.Items[i], opts); err != nil {
				return ProbeResult{Status: StatusFailed, Reason: Failed}
			}
		}
		if page.Continue == "" {
			break
		}
		list.Continue = page.Continue
	}
	result := ProbeResult{Status: StatusNotFound}
	for _, r := range latest {
		if r.finding != nil {
			result.Status = StatusFound
			result.Items = append(result.Items, *r.finding)
		}
	}
	slices.SortFunc(result.Items, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	return result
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
	if chart := meta.Chart.Metadata.Name; slices.Contains(opts.ReleaseCharts, chart) {
		status := meta.Info.Status
		if !slices.Contains(helmStatuses, status) {
			status = unknownReleaseStatus
		}
		entry.finding = &Finding{
			Kind:      KindRelease,
			Name:      meta.Name,
			Namespace: s.Namespace,
			Version:   meta.Chart.Metadata.Version,
			Detail:    chart,
			State:     status,
			Revision:  meta.Version,
			// The scan's Release is a release name, so an empty one never matches a stored release.
			OwnRelease:      opts.Release != "" && meta.Name == opts.Release && s.Namespace == opts.Namespace,
			PostgresCluster: postgresCluster(chart, meta.Config),
		}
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
	err = json.NewDecoder(&cappedReader{r: r, left: limit}).Decode(&meta)
	var typeErr *json.UnmarshalTypeError
	switch {
	case err == nil:
	case errors.Is(err, errReleaseTooLarge):
		return releaseMeta{}, err
	// A user-supplied value of an unexpected type on the way to a read key is no corrupt release; the decoder
	// still fills everything else.
	case errors.As(err, &typeErr) && strings.HasPrefix(typeErr.Field, configField+"."):
	default:
		return releaseMeta{}, errReleaseCorrupt
	}
	return meta, nil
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
