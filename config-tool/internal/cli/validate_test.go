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

// TestValidate pins the exit and output of dsc-config validate: -p runs every layer over a profile and -f L1 and L3
// over a file; an error finding fails, naming its stage, field, consequence, key line or template:line and doc, a
// clean input or one with only warnings passes, and a flag naming no shipped bundle is a usage error.
func TestValidate(t *testing.T) {
	const (
		tirMissing = "testdata/tir-address-missing.dscprofile.yaml"
		// schemaKey is the key wrongType breaks, unattributed as a file has no answers.
		schemaKey = "overrides.identityhub.autoscaling.maxReplicas"
	)
	tests := []struct {
		name string
		// values is written to a file validated with -f; "" validates profile with -p instead.
		values, profile string
		flags           []string
		wantErr         error
		want            []string
	}{
		{name: "rule error in a profile fails naming field, consequence and doc", profile: tirMissing, wantErr: errBlockingValidate,
			want: []string{"error   [rules] Stage 3 Foundations › Trust Anchor TIR address (answers.dataspace.tirAddress)\n" +
				"  Credential verification is on, but the TIR address is not set.",
				"  Consequence: The verifier cannot check issuers without the data space's Trust Anchor.\n" +
					"  Read more: doc/deployment-integration/roles/provider/README.md#vcverifier\n"}},
		{name: "a profile with only a warning passes", profile: "testdata/production-did-key.dscprofile.yaml",
			want: []string{"warning [rules] Stage 3 Foundations › DID method (answers.did.method)\n", renderSkippedPrefix}},
		{name: "wrong type fails naming the override and its line", values: wrongType, wantErr: errBlockingValidate,
			want: []string{"error   [schema] Stage 7 Review › " + schemaKey + "\n", "  Consequence: ",
				"  Key: identityhub.autoscaling.maxReplicas (line 3)\n", "  Read more: "}},
		{name: "clean file passes", values: cleanDSC, want: []string{renderSkippedPrefix}},
		{name: "a chart version warning does not fail", values: cleanDSC,
			flags: []string{"--" + flagChartDir, validateFixtureChart},
			want:  []string{"warning [render] Stage 1 Target › Chart version (" + model.FieldTargetChartVersion + ")\n"}},
		{name: "template failure names template and line", values: failValues, wantErr: errBlockingValidate,
			flags: []string{"--" + flagChartDir, validateFixtureChart},
			want:  []string{"error   [render] Stage 7 Review\n", "  Template: data-space-connector/templates/configmap.yaml:8\n"}},
		{name: "detected trust-anchor file passes", values: taValues, want: []string{renderSkippedPrefix}},
		{name: "unknown chart version", values: cleanDSC, flags: []string{"--" + flagChartVersion, "0.0.0"},
			wantErr: errUnknownChartVersion},
		{name: "chart version of another chart", values: cleanDSC,
			flags: []string{"--" + flagChart, taChart, "--" + flagChartVersion, dscVersion}, wantErr: errUnknownChartVersion},
		{name: "unknown chart", values: cleanDSC, flags: []string{"--" + flagChart, "nope"}, wantErr: errUnknownChart},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"validate", "-p", tc.profile}
			if tc.values != "" {
				args = []string{"validate", "-f", writeValues(t, tc.values)}
			}
			stdout, stderr, err := executeRaw(t, append(args, tc.flags...)...)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v; stdout %q stderr %q", err, tc.wantErr, stdout, stderr)
			}
			for _, w := range tc.want {
				if !strings.Contains(stdout, w) {
					t.Errorf("stdout = %q, want %q", stdout, w)
				}
			}
			if tc.wantErr == nil && strings.Contains(stdout, string(model.SeverityError)+" ") {
				t.Errorf("stdout = %q, want no error finding", stdout)
			}
		})
	}
}

// TestValidateUsage pins that validate takes exactly one of -p and -f, and no chart flag next to a profile.
func TestValidateUsage(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "neither", want: []string{flagProfile, flagFile}},
		{name: "both", args: []string{"-p", "a.dscprofile.yaml", "-f", "values.yaml"}, want: []string{flagProfile, flagFile}},
		{name: "chart with a profile", args: []string{"-p", "a.dscprofile.yaml", "--" + flagChart, dscChart},
			want: []string{flagProfile, flagChart}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := executeRaw(t, append([]string{"validate"}, tc.args...)...)
			if err == nil || errors.Is(err, errBlockingValidate) {
				t.Fatalf("error = %v, want a usage error", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error = %v, want it to name --%s", err, w)
				}
			}
		})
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
