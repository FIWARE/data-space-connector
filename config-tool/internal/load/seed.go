package load

import (
	"maps"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

// SeedAnswers returns answers plus every foundations- or configuration-stage answer the report derived that answers
// lacks (ADR 0032, 0044). A given answer always wins; answers is not mutated.
func SeedAnswers(r Report, answers map[string]any) map[string]any {
	out := make(map[string]any, len(answers)+len(r.Answers))
	maps.Copy(out, answers)
	for _, a := range r.Answers {
		if !a.Seedable() {
			continue
		}
		if _, given := out[a.ID]; !given {
			out[a.ID] = a.Value
		}
	}
	return out
}

// Seedable reports whether an open seeds a: only foundations- and configuration-stage answers are.
func (a Answer) Seedable() bool {
	return a.Stage == string(model.StageFoundations) || a.Stage == string(model.StageConfiguration)
}
