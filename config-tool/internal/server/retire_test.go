package server

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/check"
	"github.com/FIWARE/data-space-connector/config-tool/internal/dataspace"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	// retiredKey is the TIR address leaf, in a recorded run that matches its record.
	retiredKey = "tirAddress:"
	// keptKey is the tracing sampler leaf, in a recorded run edited since the generate.
	keptKey = "sampler:"
	// keptPath is keptKey's values path.
	keptPath = "tracing.sampler"
	// generatedBody is a generated file's body with one run per answer; the profile below answers neither.
	generatedBody = `decentralizedIam:
  vcAuthentication:
    vcverifier:
      deployment:
        verifier:
          # dsc-config:owned dataspace.tirAddress
          tirAddress: https://tir.example.org/
tracing:
  # dsc-config:owned obs.tracing.sampler
  sampler: parentbased_always_on
`
	// editedSampler is the sampler value a text editor wrote after the generate.
	editedSampler = "always_on"
)

// TestExpertRetiresLikeRender pins that the Expert editor composes over the same retiring layer as POST /api/render
// (ADR 0051 § 2): a cleared answer's verified run is gone from its text, and the edited run's retire-kept warning
// points at the same line in both, after the retired key above it shifted the lines.
func TestExpertRetiresLikeRender(t *testing.T) {
	generatedRuns := string(roundtrip.Header{ToolVersion: "test", ChartVersion: latestChart}.Render()) + generatedBody
	d, err := roundtrip.Parse([]byte(generatedRuns))
	if err != nil {
		t.Fatal(err)
	}
	if h := d.Header(); h.ChartVersion != latestChart {
		t.Fatalf("fixture header = %+v, want chart %s", h, latestChart)
	}
	var runs []profile.GeneratedRun
	for _, m := range d.OwnedMarkers() {
		runs = append(runs, profile.GeneratedRun{Path: m.Path.String(), SHA256: render.RunHash(d, m)})
	}
	if len(runs) != 2 {
		t.Fatalf("fixture runs = %v, want two", runs)
	}
	values := strings.Replace(generatedRuns, "parentbased_always_on", editedSampler, 1)
	sum := sha256.Sum256([]byte(values))

	dir := t.TempDir()
	writeBytes(t, filepath.Join(dir, valuesName), values)
	p := customProfile(t, policiesFeature, verificationFeature, scorpioFeature, tmforumFeature, externalFeature)
	delete(p.Answers, dataspace.TIRAddressID)
	p.Model.Revision = servicesBundle(t).Revision
	p.Source = &profile.Source{File: valuesName, SHA256: hex.EncodeToString(sum[:]), Generated: runs}
	data, err := profile.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, profileName)
	writeBytes(t, path, string(data))

	ps := newProfileSession(t)
	_, raw, opened := ps.open(path)
	if opened.Report == nil {
		t.Fatalf("open: no source restored: %s", raw)
	}
	if _, ok := opened.Profile.Answers[dataspace.TIRAddressID]; ok {
		t.Fatalf("open seeded %s from a recorded run", dataspace.TIRAddressID)
	}
	sha := opened.Report.SHA256
	rendered := ps.mustRender(opened.Profile, sha)
	ex := ps.expert(opened.Profile, sha)

	if strings.Contains(ex.Text, retiredKey) {
		t.Errorf("Expert text keeps the retired %s\n%s", retiredKey, ex.Text)
	}
	renderLine, expertLine := keptLine(t, rendered.Findings), keptLine(t, ex.Findings)
	if renderLine != expertLine {
		t.Errorf("retire-kept line: render %d, Expert %d", renderLine, expertLine)
	}
	lines := strings.Split(ex.Text, "\n")
	if expertLine < 1 || expertLine > len(lines) || !strings.Contains(lines[expertLine-1], keptKey+" "+editedSampler) {
		t.Errorf("retire-kept line %d is not the kept %s\n%s", expertLine, keptKey, ex.Text)
	}
}

// keptLine is the PathLine of the one retire-kept finding of fs, naming keptPath.
func keptLine(t *testing.T, fs []check.Finding) int {
	t.Helper()
	i := slices.IndexFunc(fs, func(f check.Finding) bool { return f.Rule == overrides.RuleRetireKept })
	if i < 0 || fs[i].Path != keptPath {
		t.Fatalf("findings %v, want retire-kept on %s", findingRules(fs), keptPath)
	}
	return fs[i].PathLine
}
