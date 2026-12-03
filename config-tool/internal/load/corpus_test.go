package load

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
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

// TestLoadMonitoringClasses pins that the otlp elements leave monitoring.yaml's classes alone: the classifier only
// touches elements whose key a target writes, and none of its env elements is one.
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
	if len(r.Owned) > 0 || len(r.Recognized) > 0 || len(r.Answers) > 0 {
		t.Errorf("owned = %v, recognized = %v, answers = %v; want every leaf unknown", r.Owned, r.Recognized, r.Answers)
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
