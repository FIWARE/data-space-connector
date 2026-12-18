package load

import (
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// minChartLead is how many more of its own keys the detected chart must hold than any other chart; a smaller lead,
// a tie included, is no evidence for either chart.
const minChartLead = 1

// DetectChart names the chart whose latest bundle's top-level keys, counting only those no other chart declares, the
// file's best root candidate holds most of. ok is false, and the chart DefaultChart, on a tie or when none matches.
func DetectChart(doc *roundtrip.Document, bundles []model.Bundle) (chart string, ok bool) {
	owners := map[string][]string{}
	var charts []string
	for _, b := range bundles {
		if !b.Latest {
			continue
		}
		charts = append(charts, b.Chart)
		for _, k := range b.TopLevelKeys {
			if !slices.Contains(owners[k], b.Chart) {
				owners[k] = append(owners[k], b.Chart)
			}
		}
	}
	leaves := roundtrip.Classify(doc, nil)
	best, first, second := DefaultChart, 0, 0
	for _, c := range charts {
		own := map[string]bool{}
		for k, o := range owners {
			if len(o) == 1 && o[0] == c {
				own[k] = true
			}
		}
		score := 0
		if candidates := rootCandidates(leaves, own); len(candidates) > 0 {
			score = candidates[0].score
		}
		switch {
		case score > first:
			best, first, second = c, score, first
		case score > second:
			second = score
		}
	}
	if first == 0 || first-second < minChartLead {
		return DefaultChart, false
	}
	return best, true
}
