package load

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	trustAnchorChart = "trust-anchor"
	// trustAnchorVersion is the shipped trust-anchor bundle's version.
	trustAnchorVersion = "1.3.6"
)

// trustAnchorCorpus are the corpus files of the trust-anchor chart; every other corpus file is DefaultChart's.
var trustAnchorCorpus = map[string]bool{
	filepath.Join(k3sDir, "trust-anchor.yaml"):                    true,
	filepath.Join(k3sDir, "consent-trust-anchor-components.yaml"): true,
	trustAnchorValues: true,
}

// corpusChart is the chart a corpus file belongs to.
func corpusChart(path string) string {
	if trustAnchorCorpus[path] {
		return trustAnchorChart
	}
	return DefaultChart
}

// nested nests src one level below key, as an umbrella chart's values would.
func nested(key string, src []byte) string {
	lines := strings.SplitAfter(string(src), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			lines[i] = "  " + l
		}
	}
	return key + ":\n" + strings.Join(lines, "")
}

func TestDetectChart(t *testing.T) {
	embedded, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	type tc struct {
		name, src, want string
		ok              bool
	}
	var tests []tc
	for _, path := range corpusFiles(t) {
		tests = append(tests, tc{name: filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path),
			src: string(readFile(t, path)), want: corpusChart(path), ok: true})
	}
	tests = append(tests,
		tc{name: "wrapped trust-anchor", src: nested("anchor", readFile(t, filepath.Join(k3sDir, "trust-anchor.yaml"))),
			want: trustAnchorChart, ok: true},
		tc{name: "wrapped provider", src: nested("connector", readFile(t, filepath.Join(k3sDir, "provider.yaml"))),
			want: DefaultChart, ok: true},
		// consent-facade is in both charts' topLevelKeys, so it is evidence for neither.
		tc{name: "shared key only", src: "consent-facade:\n  enabled: true\n", want: DefaultChart},
		tc{name: "tie", src: "keycloak:\n  enabled: true\npostgres-operator:\n  enabled: true\n", want: DefaultChart},
		tc{name: "no chart key", src: "foo: bar\n", want: DefaultChart},
		tc{name: "empty", src: "", want: DefaultChart},
	)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := roundtrip.Parse([]byte(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			if got, ok := DetectChart(doc, embedded); got != tt.want || ok != tt.ok {
				t.Errorf("DetectChart = %s, %t, want %s, %t", got, ok, tt.want, tt.ok)
			}
		})
	}
}

// TestLoadChart pins the order Load picks a chart in: the header's version across all charts, then the keys.
func TestLoadChart(t *testing.T) {
	embedded, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	var dscLatest string
	for _, b := range embedded {
		if b.Chart == DefaultChart && b.Latest {
			dscLatest = b.Version
		}
	}
	headerFor := func(version string) string {
		return roundtrip.HeaderPrefix + "v0.2.0 for chart " + version + "\n" + roundtrip.HeaderOwnedLine + "\n\n"
	}
	const (
		trustAnchorBody = "trusted-issuers-list:\n  enabled: true\n"
		connectorBody   = "keycloak:\n  enabled: true\n"
	)
	tests := []struct {
		name, src, wantChart, wantVersion, wantChartNote string
		wantFrom                                         VersionSource
	}{
		{name: "trust-anchor header", src: headerFor(trustAnchorVersion) + trustAnchorBody,
			wantChart: trustAnchorChart, wantVersion: trustAnchorVersion, wantFrom: FromHeader},
		{name: "header wins over the keys", src: headerFor(trustAnchorVersion) + connectorBody,
			wantChart: trustAnchorChart, wantVersion: trustAnchorVersion, wantFrom: FromHeader},
		{name: "unknown header version falls to the keys", src: headerFor("9.9.9") + trustAnchorBody,
			wantChart: trustAnchorChart, wantVersion: trustAnchorVersion, wantFrom: FromLatest},
		{name: "keys without a header", src: trustAnchorBody,
			wantChart: trustAnchorChart, wantVersion: trustAnchorVersion, wantFrom: FromLatest},
		{name: "no chart's keys", src: "foo: bar\n",
			wantChart: DefaultChart, wantVersion: dscLatest, wantFrom: FromLatest, wantChartNote: noteNoChart},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := Load([]byte(tt.src), "values.yaml", embedded, Options{})
			if err != nil {
				t.Fatal(err)
			}
			r := res.Report
			if r.Chart != tt.wantChart || r.ChartVersion != tt.wantVersion || r.ChartVersionFrom != tt.wantFrom ||
				r.ChartNote != tt.wantChartNote {
				t.Errorf("chart %s %s from %s note %q, want %s %s from %s note %q", r.Chart, r.ChartVersion,
					r.ChartVersionFrom, r.ChartNote, tt.wantChart, tt.wantVersion, tt.wantFrom, tt.wantChartNote)
			}
		})
	}
}
