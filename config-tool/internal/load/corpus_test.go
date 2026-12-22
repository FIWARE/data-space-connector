package load

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	"github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	repoRoot          = "../../.."
	k3sDir            = repoRoot + "/k3s"
	chartValues       = repoRoot + "/charts/data-space-connector/values.yaml"
	trustAnchorValues = repoRoot + "/charts/trust-anchor/values.yaml"
	// duplicateKeysFile is the corpus file known to carry shadowed duplicate keys.
	duplicateKeysFile = "consumer.yaml"
)

// requiredCorpus guards against a moved k3s directory letting the corpus test pass vacuously.
var requiredCorpus = []string{
	"provider.yaml", "consumer.yaml", "trust-anchor.yaml",
	"provider-eidas.yaml", "consumer-gaia-x.yaml", "consent-provider.yaml",
}

// corpusFiles returns the chart values files a user may load: k3s/*.yaml and both charts' values.
func corpusFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(k3sDir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range requiredCorpus {
		if _, err := os.Stat(filepath.Join(k3sDir, name)); err != nil {
			t.Fatalf("corpus file missing: %v", err)
		}
	}
	return append(files, chartValues, trustAnchorValues)
}

func TestCorpus(t *testing.T) {
	embedded, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range corpusFiles(t) {
		t.Run(filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path), func(t *testing.T) {
			src := readFile(t, path)
			res, err := Load(src, filepath.Base(path), embedded, Options{})
			if err != nil {
				t.Fatal(err)
			}
			// assertInvariants also checks that Write still returns exactly src.
			assertInvariants(t, src, res)
			r := res.Report
			if want := corpusChart(path); r.Chart != want || r.ChartNote != "" {
				t.Errorf("chart = %s (note %q), want %s", r.Chart, r.ChartNote, want)
			}
			if r.Counts.Total == 0 {
				t.Errorf("no leaves reported")
			}
			// None of these files wraps the chart's values, so detection must not find a wrapper.
			if r.Root != "" || r.RootFrom != RootDetected {
				t.Errorf("root = %q from %s, want the document root, detected", r.Root, r.RootFrom)
			}
			if path == filepath.Join(k3sDir, duplicateKeysFile) && len(r.Skipped) == 0 {
				t.Errorf("%s reports no skipped pairs", duplicateKeysFile)
			}
		})
	}
}

// monitoringFile replaces two of the env lists US-4.5's otlp external mode writes, with keys it does not write.
const monitoringFile = "monitoring.yaml"

// monitoringClassified are the only leaves of monitoringFile a target writes: the logic proxy's HTTPS_PROXY
// element, which the egress proxy of US-3.6 writes. Its sibling elements and every otlp element stay unknown.
var monitoringClassified = []string{
	"marketplace.bizEcosystemLogicProxy.additionalEnvVars[2].name",
	"marketplace.bizEcosystemLogicProxy.additionalEnvVars[2].value",
}

// monitoringAnswer is the answer monitoringClassified derives.
const monitoringAnswer = "proxy.https"

// TestLoadMonitoringClasses pins that the otlp elements leave monitoring.yaml's classes alone: the classifier only
// touches elements whose key a target writes, and of its env elements only the egress proxy's is one.
func TestLoadMonitoringClasses(t *testing.T) {
	embedded, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Load(readFile(t, filepath.Join(k3sDir, monitoringFile)), monitoringFile, embedded, Options{})
	if err != nil {
		t.Fatal(err)
	}
	r := res.Report
	var owned []string
	for _, e := range r.Owned {
		owned = append(owned, e.Path)
	}
	if !slices.Equal(owned, monitoringClassified) {
		t.Errorf("owned = %v, want %v", owned, monitoringClassified)
	}
	if len(r.Recognized) > 0 {
		t.Errorf("recognized = %v, want none", r.Recognized)
	}
	if len(r.Answers) != 1 || r.Answers[0].ID != monitoringAnswer {
		t.Errorf("answers = %v, want only %s", r.Answers, monitoringAnswer)
	}
	for _, e := range r.Unknown {
		if e.Note != "" {
			t.Errorf("%s carries note %q, want none", e.Path, e.Note)
		}
	}
}

// TestLoadConsumerToggles loads k3s/consumer.yaml and checks that every recognized feature switch records the
// feature's state as the file sets it, and that a switch the file leaves out records nothing.
func TestLoadConsumerToggles(t *testing.T) {
	embedded, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Load(readFile(t, filepath.Join(k3sDir, "consumer.yaml")), "consumer.yaml", embedded, Options{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(embedded, func(b model.Bundle) bool {
		return b.Chart == res.Report.Chart && b.Version == res.Report.ChartVersion
	})
	if i < 0 {
		t.Fatalf("no bundle %s@%s", res.Report.Chart, res.Report.ChartVersion)
	}
	toggles := map[string]any{}
	for _, a := range res.Report.Answers {
		if a.Stage == string(model.StageFeatures) {
			toggles[a.ID] = a.Value
		}
	}
	rules := 0
	for _, r := range embedded[i].Rules() {
		if r.Stage != model.StageFeatures {
			continue
		}
		rules++
		got, recorded := toggles[r.Answer]
		n, err := res.Doc.Lookup(append(slices.Clone(res.Root), r.Path...))
		if err != nil {
			if recorded {
				t.Errorf("%s: recorded %v, but consumer.yaml has no %s", r.Answer, got, r.Path)
			}
			continue
		}
		if want := n.Value == "true"; got != want {
			t.Errorf("%s = %v, want %v as consumer.yaml sets %s", r.Answer, got, want, r.Path)
		}
	}
	if rules == 0 {
		t.Fatal("the bundle has no feature toggle rules")
	}
}

func TestMarkerConstOnlyFoundation(t *testing.T) {
	const (
		// constOnly is a 10.16.0 foundation whose targets all write a constant (the resources table).
		constOnly = "resources.profile"
		unknownID = "no.such.answer"
	)
	embedded, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		ids  string
		want []string
	}{
		{"const only", constOnly, []string{}},
		{"unknown still counts", constOnly + "," + unknownID, []string{unknownID}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "# Generated by dsc-config v0.2.0 for chart 10.16.0\n" + roundtrip.HeaderOwnedLine + "\n\n" +
				roundtrip.MarkerPrefix + tt.ids + "\nkeycloak:\n  resources: {}\n"
			res, err := Load([]byte(src), "values.yaml", embedded, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if got := res.Report.Markers; len(got) != 1 || !slices.Equal(got[0].Underived, tt.want) {
				t.Errorf("markers = %+v, want one with underived %q", got, tt.want)
			}
		})
	}
}
