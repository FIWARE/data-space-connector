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

// releaseMeta declares the only fields read from a release payload; values and manifests are skipped.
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
}

type releaseKeyID struct{ namespace, name string }

// latestRelease is the highest revision seen of one release; finding is nil for a foreign chart.
type latestRelease struct {
	revision int
	finding  *Finding
}

// probeReleases reports the latest revision of every release of opts.ReleaseCharts. It reads the
// release Secrets page by page and keeps only metadata; one corrupt payload fails the probe.
func probeReleases(ctx context.Context, c Clients, opts ScanOptions) ProbeResult {
	latest := map[releaseKeyID]latestRelease{}
	list := metav1.ListOptions{LabelSelector: releaseSelector, Limit: opts.ReleasePageSize}
	for {
		page, err := c.Core.CoreV1().Secrets(metav1.NamespaceAll).List(ctx, list)
		if err != nil {
			return failure(err)
		}
		for i := range page.Items {
			if err := keepLatest(latest, &page.Items[i], opts.ReleaseCharts); err != nil {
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
func keepLatest(latest map[releaseKeyID]latestRelease, s *corev1.Secret, charts []string) error {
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
	if slices.Contains(charts, meta.Chart.Metadata.Name) {
		status := meta.Info.Status
		if !slices.Contains(helmStatuses, status) {
			status = unknownReleaseStatus
		}
		entry.finding = &Finding{
			Kind:      KindRelease,
			Name:      meta.Name,
			Namespace: s.Namespace,
			Version:   meta.Chart.Metadata.Version,
			Detail:    meta.Chart.Metadata.Name,
			State:     status,
			Revision:  meta.Version,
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
	if err := json.NewDecoder(&cappedReader{r: r, left: limit}).Decode(&meta); err != nil {
		if errors.Is(err, errReleaseTooLarge) {
			return releaseMeta{}, err
		}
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
