package render

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// openGenerated is a generated file with one run holding X (org.displayName) and Y (dataspace.tirAddress), and a key
// outside every run. Neither answer has a default on a profile without domain.base.
const openGenerated = roundtrip.HeaderPrefix + "1 for chart 2\n" + roundtrip.HeaderOwnedLine + `

a:
  # dsc-config:owned org.displayName,dataspace.tirAddress
  x: MP Operations
  y: https://tir.example.org
b:
  free: 1
`

// Values of openGenerated's leaves, and their edits.
const (
	openX, openY             = "MP Operations", "https://tir.example.org"
	openEditedX, openEditedY = "Other Org", "https://other.example.org"
)

// openResult is the load of src reporting X at xPaths and Y at a.y, both foundations-stage.
func openResult(t *testing.T, src string, xPaths ...string) *load.Result {
	t.Helper()
	d, err := roundtrip.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	stage := string(model.StageFoundations)
	return &load.Result{Doc: d, Report: load.Report{Answers: []load.Answer{
		{ID: orgDisplayName, Stage: stage, Value: openX, Paths: xPaths},
		{ID: tirAddressID, Stage: stage, Value: openY, Paths: []string{"a.y"}},
	}}}
}

// openRecords are the run records generate took of openGenerated.
func openRecords(t *testing.T) []profile.GeneratedRun {
	t.Helper()
	d, err := roundtrip.Parse([]byte(openGenerated))
	if err != nil {
		t.Fatal(err)
	}
	var out []profile.GeneratedRun
	for _, m := range d.OwnedMarkers() {
		out = append(out, profile.GeneratedRun{Path: m.Path.String(), SHA256: RunHash(d, m)})
	}
	return out
}

// TestOpenAnswers pins what an open seeds and holds from a source with run records (ADR 0051 § 8).
func TestOpenAnswers(t *testing.T) {
	b := providerBundle(t)
	recs := openRecords(t)
	editX := strings.Replace(openGenerated, openX, openEditedX, 1)
	editY := strings.Replace(openGenerated, openY, openEditedY, 1)
	tests := []struct {
		name    string
		src     string
		records []profile.GeneratedRun
		given   map[string]any
		xPaths  []string
		seeded  []string
		held    []string
	}{
		{name: "an answer derived only from a verified run is neither seeded nor held",
			src: openGenerated, records: recs, xPaths: []string{"a.x"}},
		{name: "an edited leaf in the run still seeds nothing and holds both",
			src: editX, records: recs, xPaths: []string{"a.x"}, held: []string{tirAddressID, orgDisplayName}},
		{name: "a file without records seeds as before",
			src: openGenerated, xPaths: []string{"a.x"}, seeded: []string{tirAddressID, orgDisplayName}},
		{name: "an answer with a path outside every run is seeded",
			src: openGenerated, records: recs, xPaths: []string{"a.x", "b.free"}, seeded: []string{orgDisplayName}},
		{name: "accepted cost: Y edited and given, X absent is held",
			src: editY, records: recs, given: map[string]any{tirAddressID: openEditedY}, xPaths: []string{"a.x"},
			seeded: []string{tirAddressID}, held: []string{orgDisplayName}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := onProvider(maps.Clone(tc.given))
			p.Source = &profile.Source{Generated: tc.records}
			got := OpenAnswers(b, p, openResult(t, tc.src, tc.xPaths...))
			if ids := slices.Sorted(maps.Keys(got.Answers)); !slices.Equal(ids, append([]string{}, tc.seeded...)) {
				t.Errorf("answers %v, want %v", ids, tc.seeded)
			}
			if !slices.Equal(got.HeldAnswers, tc.held) {
				t.Errorf("held %v, want %v", got.HeldAnswers, tc.held)
			}
		})
	}
}
