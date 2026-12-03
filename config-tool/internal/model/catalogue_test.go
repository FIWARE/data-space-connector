package model

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// enabledKey is the last segment of a switch a feature renders.
const enabledKey = "enabled"

// summaryAllowedTerms are component names that are also plain words of the user's language; a summary may use them.
var summaryAllowedTerms = []string{
	"did",         // the DID document is what the user publishes, not the did helper chart
	"marketplace", // the marketplace the user runs or publishes into
}

// bundledDatabaseKeys are the keys a mode target writes when the connector bundles a database for other features.
var bundledDatabaseKeys = []string{"managedPostgres", "managedMongo"}

// permittedModeOverlaps are the render paths a Stage 4 mode target writes too (ADR 0032, Decision 2).
var permittedModeOverlaps = []string{"keycloak.enabled", "opentelemetry-collector.enabled"}

// chartDependencies lists the names and aliases of a chart's Chart.yaml dependencies.
func chartDependencies(t *testing.T, chart string) []string {
	t.Helper()
	src, err := os.ReadFile(chartsDir + chart + "/" + chartFile)
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Dependencies []struct {
			Name  string `yaml:"name"`
			Alias string `yaml:"alias"`
		} `yaml:"dependencies"`
	}
	if err := yaml.Unmarshal(src, &meta); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range meta.Dependencies {
		names = append(names, d.Name)
		if d.Alias != "" {
			names = append(names, d.Alias)
		}
	}
	return names
}

// valuesTopLevelKeys lists the top-level keys of a chart's values.yaml.
func valuesTopLevelKeys(t *testing.T, chart string) []string {
	t.Helper()
	src, err := os.ReadFile(chartsDir + chart + "/" + chartValuesFile)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]any
	if err := yaml.Unmarshal(src, &top); err != nil {
		t.Fatal(err)
	}
	return slices.Collect(maps.Keys(top))
}

// forbiddenSummaryTerms are the component names a summary must not use: the matrix components, both charts'
// top-level values keys and their dependency names and aliases, lower-cased, minus summaryAllowedTerms.
func forbiddenSummaryTerms(t *testing.T, b Bundle) []string {
	t.Helper()
	terms := slices.Collect(maps.Keys(b.RoleMatrix.Components))
	for _, c := range []string{chart, trustAnchor} {
		terms = append(terms, valuesTopLevelKeys(t, c)...)
		terms = append(terms, chartDependencies(t, c)...)
	}
	for i := range terms {
		terms[i] = strings.ToLower(terms[i])
	}
	slices.Sort(terms)
	return slices.DeleteFunc(slices.Compact(terms), func(term string) bool {
		return slices.Contains(summaryAllowedTerms, term)
	})
}

// usesTerm reports whether summary contains term as a whole word, case-insensitively; '-' and '_' belong to a word.
func usesTerm(summary, term string) bool {
	return regexp.MustCompile(`(?i)(^|[^\w-])` + regexp.QuoteMeta(term) + `($|[^\w-])`).MatchString(summary)
}

// TestFeatureSummariesNameNoComponent keeps the Stage 5 summaries in the user's language (US-5.1).
func TestFeatureSummariesNameNoComponent(t *testing.T) {
	b := latestRolesBundle(t)
	terms := forbiddenSummaryTerms(t, b)
	for _, f := range b.Features {
		for _, term := range terms {
			if usesTerm(f.Summary, term) {
				t.Errorf("feature %s: summary %q names component %q", f.ID, f.Summary, term)
			}
		}
	}
}

func TestUsesTerm(t *testing.T) {
	tests := []struct {
		summary, term string
		want          bool
	}{
		{"Verify via VCVerifier now", "vcverifier", true},
		{"Keycloak, OID4VCI", "keycloak", true},
		{"(Tempo + Grafana)", "grafana", true},
		{"the consent-facade route", "consent-facade", true},
		{"data-subject consent", "consent-facade", false},
		{"Distributed traces", "tracing", false},
		{"a de-scorpio-ed broker", "scorpio", false},
	}
	for _, tc := range tests {
		if got := usesTerm(tc.summary, tc.term); got != tc.want {
			t.Errorf("usesTerm(%q, %q) = %v, want %v", tc.summary, tc.term, got, tc.want)
		}
	}
}

// renderedPaths maps the render paths of chartName's features that do (off) or do not write Off to their owners.
func renderedPaths(b Bundle, chartName string, off bool) map[string][]string {
	paths := map[string][]string{}
	for _, f := range b.Features {
		if f.Chart != chartName {
			continue
		}
		for _, r := range f.Renders {
			if r.RendersOff() == off {
				paths[r.Path] = append(paths[r.Path], f.ID)
			}
		}
	}
	return paths
}

// TestRendersOverlapOnlyPermittedModeTargets pins the render paths a mode target writes as well; the bundle check
// accepts each, but a new one has to be a deliberate decision.
func TestRendersOverlapOnlyPermittedModeTargets(t *testing.T) {
	b := latestRolesBundle(t)
	var got []string
	for _, off := range []bool{false, true} {
		for path := range renderedPaths(b, chart, off) {
			p, err := roundtrip.ParsePath(path)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(b.CompiledFoundations(), func(fd CompiledFoundation) bool {
				return slices.ContainsFunc(fd.Targets, func(tg CompiledTarget) bool { return slices.Equal(tg.Path, p) })
			}) {
				got = append(got, path)
			}
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, permittedModeOverlaps) {
		t.Errorf("render paths written by a mode target too = %q, want %q", got, permittedModeOverlaps)
	}
}

// TestOffSwitchesKeepBundledDatabases refuses a render that switches off a subtree in which a mode target writes a
// bundled database: other features would lose it with that one feature.
func TestOffSwitchesKeepBundledDatabases(t *testing.T) {
	b := latestRolesBundle(t)
	var databases []roundtrip.Path
	for _, fd := range b.CompiledFoundations() {
		for _, tg := range fd.Targets {
			if slices.ContainsFunc(tg.Path, func(s roundtrip.Segment) bool {
				k, ok := s.Key()
				return ok && slices.Contains(bundledDatabaseKeys, k)
			}) {
				databases = append(databases, tg.Path)
			}
		}
	}
	if len(databases) == 0 {
		t.Fatalf("no mode target writes any of %q; update bundledDatabaseKeys", bundledDatabaseKeys)
	}
	for path, owners := range renderedPaths(b, chart, true) {
		p, err := roundtrip.ParsePath(path)
		if err != nil {
			t.Fatal(err)
		}
		if last, ok := p[len(p)-1].Key(); !ok || last != enabledKey {
			continue
		}
		subtree := p[:len(p)-1]
		for _, db := range databases {
			if isUnder(db, subtree) {
				t.Errorf("features %v: %s switches off %s, which holds the bundled database %s", owners, path, subtree, db)
				break
			}
		}
	}
}

// TestOmitRendersAreNoUnsetConditions refuses an omit render at a Chart.yaml condition values.yaml leaves unset:
// Helm deploys such a subchart, so the feature would stay on while it is off.
func TestOmitRendersAreNoUnsetConditions(t *testing.T) {
	b := latestRolesBundle(t)
	for _, c := range []string{chart, trustAnchor} {
		keys := chartKeys(t, c)
		for path, owners := range renderedPaths(b, c, false) {
			p, err := roundtrip.ParsePath(path)
			if err != nil {
				t.Fatal(err)
			}
			if unsetCondition(keys, p) {
				t.Errorf("features %v: %s is a condition charts/%s/%s leaves unset (on by default); render it with whenDisabled: render",
					owners, path, c, chartValuesFile)
			}
		}
	}
	if !unsetCondition(chartKeys(t, chart), roundtrip.Path{roundtrip.Key("fdsc-edc"), roundtrip.Key(enabledKey)}) {
		t.Error("fdsc-edc.enabled is no unset condition any more; the check above would pass vacuously")
	}
}

// unsetCondition reports whether p is a Chart.yaml condition that values.yaml does not set.
func unsetCondition(k *ChartKeys, p roundtrip.Path) bool {
	return slices.ContainsFunc(k.conditions, func(c roundtrip.Path) bool { return slices.Equal(c, p) }) && !k.inValues(p)
}

// TestSingleSwitchFeaturesAreRecognized makes every feature whose one switch no other feature or mode target writes
// carry a toggle rule at it, so a loaded file records the feature's state instead of pinning the switch. A switch
// shared by several features, or one of several, has no single state to derive and stays a pinned hand edit.
func TestSingleSwitchFeaturesAreRecognized(t *testing.T) {
	b := latestRolesBundle(t)
	owners := renderedPaths(b, chart, false)
	maps.Copy(owners, renderedPaths(b, chart, true))
	for _, f := range b.Features {
		if f.Chart != chart || len(f.Renders) != 1 {
			continue
		}
		path := f.Renders[0].Path
		if len(owners[path]) != 1 || slices.Contains(permittedModeOverlaps, path) {
			continue
		}
		if !slices.ContainsFunc(b.Rules(), func(r CompiledRule) bool {
			return r.Stage == StageFeatures && r.Answer == f.ID+ToggleSuffix && r.Path.String() == path
		}) {
			t.Errorf("feature %s: no recognize toggle at %s", f.ID, path)
		}
	}
}
