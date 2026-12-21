package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	dscChart   = "data-space-connector"
	dscVersion = "10.16.0"
	taChart    = "trust-anchor"
	taVersion  = "1.3.6"
	// wrongType is a DSC value of the wrong type on line 3: maxReplicas is an integer.
	wrongType = "identityhub:\n  autoscaling:\n    maxReplicas: many\n"
	cleanDSC  = "identityhub:\n  autoscaling:\n    maxReplicas: 3\n"
	// failValues makes the fixture chart's template fail on line 8; the DSC schema refuses the key too.
	failValues = "fail: \"yes\"\n"
	// taValues holds only trust-anchor keys, so detection names that chart.
	taValues = "trusted-issuers-list:\n  enabled: true\n"
)

// validateFixtureChart is helmrender's fixture chart, named like the DSC chart; its version is not the bundle's.
var validateFixtureChart = filepath.Join("..", "helmrender", "testdata", dscChart)

// headerFor is a dsc-config header naming chart version v.
func headerFor(v string) string {
	return roundtrip.HeaderPrefix + "v1 for chart " + v + "\n" + roundtrip.HeaderOwnedLine + "\n\n"
}

// writeValues writes content to a values.yaml in a new directory and returns its path.
func writeValues(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "values.yaml")
	if err := os.WriteFile(path, []byte(content), roundtrip.ValuesFileMode); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestValidate pins the exit and output of dsc-config validate: an error finding fails with its path, line or
// template:line, a clean file or one with only warnings passes, and a flag naming no shipped bundle is a usage error.
func TestValidate(t *testing.T) {
	tests := []struct {
		name, values string
		flags        []string
		wantErr      error
		want         []string
	}{
		{name: "wrong type fails naming path and line", values: wrongType, wantErr: errBlockingValues,
			want: []string{"error [schema]: ", "overrides.identityhub.autoscaling.maxReplicas: ", "(line 3)"}},
		{name: "clean file passes", values: cleanDSC, want: []string{renderSkippedPrefix}},
		{name: "a chart version warning does not fail", values: cleanDSC,
			flags: []string{"--" + flagChartDir, validateFixtureChart}, want: []string{"warning [render]: "}},
		{name: "template failure names template and line", values: failValues, wantErr: errBlockingValues,
			flags: []string{"--" + flagChartDir, validateFixtureChart},
			want:  []string{"error [render data-space-connector/templates/configmap.yaml:8]: "}},
		{name: "detected trust-anchor file passes", values: taValues, want: []string{"template render skipped"}},
		{name: "unknown chart version", values: cleanDSC, flags: []string{"--" + flagChartVersion, "0.0.0"},
			wantErr: errUnknownChartVersion},
		{name: "chart version of another chart", values: cleanDSC,
			flags: []string{"--" + flagChart, taChart, "--" + flagChartVersion, dscVersion}, wantErr: errUnknownChartVersion},
		{name: "unknown chart", values: cleanDSC, flags: []string{"--" + flagChart, "nope"}, wantErr: errUnknownChart},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"validate", "-f", writeValues(t, tc.values)}, tc.flags...)
			stdout, stderr, err := executeRaw(t, args...)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v; stdout %q stderr %q", err, tc.wantErr, stdout, stderr)
			}
			for _, w := range tc.want {
				if !strings.Contains(stdout, w) {
					t.Errorf("stdout = %q, want %q", stdout, w)
				}
			}
			if tc.wantErr == nil && strings.Contains(stdout, string(model.SeverityError)+" [") {
				t.Errorf("stdout = %q, want no error finding", stdout)
			}
		})
	}
}

// TestValidateRequiresFile pins that validate refuses to run without -f.
func TestValidateRequiresFile(t *testing.T) {
	if _, _, err := executeRaw(t, "validate"); err == nil || !strings.Contains(err.Error(), flagFile) {
		t.Errorf("error = %v, want one naming --%s", err, flagFile)
	}
}

// TestFileBundle pins which shipped bundle validates a file: the flags, else the header, else the detected chart.
func TestFileBundle(t *testing.T) {
	shipped, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, src, chart, version, want string
	}{
		{name: "no header, DSC keys", src: cleanDSC, want: dscVersion},
		{name: "no header, trust-anchor keys", src: taValues, want: taVersion},
		{name: "header names the version", src: headerFor(taVersion) + cleanDSC, want: taVersion},
		{name: "unknown header version falls back to detection", src: headerFor("0.0.0") + taValues, want: taVersion},
		{name: "chart flag beats detection", src: cleanDSC, chart: taChart, want: taVersion},
		{name: "header of another chart than the flag", src: headerFor(dscVersion) + taValues, chart: taChart, want: taVersion},
		{name: "version flag beats the header", src: headerFor(taVersion) + taValues, version: dscVersion, want: dscVersion},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := fileBundle([]byte(tc.src), shipped, tc.chart, tc.version)
			if err != nil {
				t.Fatal(err)
			}
			if b.Version != tc.want {
				t.Errorf("bundle %s, want %s", b.Version, tc.want)
			}
		})
	}
}
