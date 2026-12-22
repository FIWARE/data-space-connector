package overrides

import (
	"slices"
	"testing"
	"testing/fstest"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

// Tests of the overwrite-edited warning (ADR 0051 § 9): a rendered unit of an unverified recorded run that the write
// changes is reported; nothing else is.
func TestComposeReportsOverwritten(t *testing.T) {
	recs := records(t, generated)
	tests := []struct {
		name string
		src  string
		runs []profile.GeneratedRun
		tree map[string]any
		want []string
	}{
		{name: "an edited unit is written back", src: edit(t, generated, editedY), runs: recs,
			tree: map[string]any{"a.x": 1, "a.y": 2, "b.z": 3}, want: []string{"a.y"}},
		{name: "an unchanged neighbour of an edited unit is not listed", src: edit(t, generated, editedX), runs: recs,
			tree: map[string]any{"a.x": 1, "a.y": 2, "b.z": 3}, want: []string{"a.x"}},
		{name: "a neighbour whose answer changed is listed too (per-run cost)", src: edit(t, generated, editedX),
			runs: recs, tree: map[string]any{"a.x": 1, "a.y": 5, "b.z": 3}, want: []string{"a.x", "a.y"}},
		{name: "a verified run is rewritten without a report", src: edit(t, generated, editedY), runs: recs,
			tree: map[string]any{"a.x": 1, "a.y": 2, "b.z": 4}, want: []string{"a.y"}},
		{name: "an unedited file whose answer changed reports nothing", src: generated, runs: recs,
			tree: map[string]any{"a.x": 1, "a.y": 5, "b.z": 3}},
		{name: "a run without a record reports nothing", src: edit(t, generated, editedY),
			tree: map[string]any{"a.x": 1, "a.y": 2, "b.z": 3}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := tree(t, tc.tree)
			c, findings, err := Check(retiringFixture(t, tc.src, writableAll, tc.runs), tr, model.Bundle{}, fstest.MapFS{})
			if err != nil {
				t.Fatal(err)
			}
			if got, want := paths(c.Overwritten), append([]string{}, tc.want...); !slices.Equal(got, want) {
				t.Errorf("overwritten %v, want %v", got, want)
			}
			var got []string
			for _, f := range findings {
				if f.Rule != RuleOverwriteEdited {
					continue
				}
				got = append(got, f.Path)
				if f.Severity != model.SeverityWarning || f.Consequence == "" || f.Doc == "" || f.PathLine != c.PathLine(f.Path) {
					t.Errorf("finding %+v, want a located, explained warning", f)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("overwrite-edited findings on %v, want %v", got, tc.want)
			}
		})
	}
}
