package model

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

// chartSyncHint is the fix every chart-copy failure names.
const chartSyncHint = "run make chart-sync"

// chartVersionLine is the version: line of a Chart.yaml.
var chartVersionLine = regexp.MustCompile(`(?m)^version:\s*(\S+)\s*$`)

// TestChartCopiesInSync fails when a bundle's embedded chart copy differs from charts/<chart> at HEAD (ADR 0047).
func TestChartCopiesInSync(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got {
		copied, err := ChartCopy(bundles.FS, b.Version)
		if err != nil {
			t.Fatal(err)
		}
		dir := chartsDir + b.Chart
		for _, name := range []string{ChartSchemaFile, ChartValuesFile, chartFile} {
			t.Run(b.Version+"/"+name, func(t *testing.T) {
				want, wantErr := os.ReadFile(dir + "/" + name)
				have, haveErr := fs.ReadFile(copied, name)
				switch {
				case errors.Is(wantErr, fs.ErrNotExist) && errors.Is(haveErr, fs.ErrNotExist):
				case wantErr != nil || haveErr != nil:
					t.Fatalf("charts/%s: %v; embedded copy: %v; %s", b.Chart, wantErr, haveErr, chartSyncHint)
				case !bytes.Equal(have, want):
					t.Errorf("model/%s/chart/%s differs from charts/%s/%s; %s", b.Version, name, b.Chart, name, chartSyncHint)
				}
			})
		}
		t.Run(b.Version+"/"+ChartVersionFile, func(t *testing.T) {
			meta, err := os.ReadFile(dir + "/" + chartFile)
			if err != nil {
				t.Fatal(err)
			}
			m := chartVersionLine.FindSubmatch(meta)
			if m == nil {
				t.Fatalf("charts/%s/%s has no version: line", b.Chart, chartFile)
			}
			have, err := fs.ReadFile(copied, ChartVersionFile)
			if err != nil {
				t.Fatalf("%v; %s", err, chartSyncHint)
			}
			if v := strings.TrimSpace(string(have)); v != string(m[1]) {
				t.Errorf("model/%s/chart/%s = %q, charts/%s is %s; %s", b.Version, ChartVersionFile, v, b.Chart, m[1], chartSyncHint)
			}
		})
	}
}

// TestReadChartKeysOnChartCopy pins that each embedded chart copy carries what ReadChartKeys needs at runtime.
func TestReadChartKeysOnChartCopy(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got {
		t.Run(b.Version, func(t *testing.T) {
			copied, err := ChartCopy(bundles.FS, b.Version)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ReadChartKeys(copied); err != nil {
				t.Errorf("model/%s/chart: %v; %s", b.Version, err, chartSyncHint)
			}
		})
	}
}
