package render

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	chartsDir         = "../../../charts/"
	consumerValues    = "../../../k3s/consumer.yaml"
	trustAnchorValues = "../../../k3s/trust-anchor.yaml"
	// conditionSeparator splits a Chart.yaml condition into the paths Helm tries in turn.
	conditionSeparator = ","
)

// subchartOnlyDefaults are the defaults of feature paths the umbrella's values.yaml leaves unset and a subchart sets; the
// same rows as subchartOnlyKeys in internal/model, re-check on a dependency bump.
var subchartOnlyDefaults = map[string]any{
	// odrl-authorization 2.4.4 (in decentralized-iam 2.1.30).
	apisixEnabled: true,
}

// presetReference is one preset whose feature leaves must reproduce a reference values file.
type presetReference struct {
	role   string
	values string
	chart  string
	// exclusions maps a path where the preset deliberately differs from the reference file to the reason.
	exclusions map[string]string
}

// TestPresetsMatchReferences renders each preset and compares every render path of the chart's features with the
// reference file, an absent path on either side reading as the chart default. The consumer row catches a switch that
// takes away a component a recommended feature needs.
func TestPresetsMatchReferences(t *testing.T) {
	bs := shippedBundles(t)
	rows := []presetReference{
		{role: roleProvider, values: providerValues, chart: providerChart, exclusions: map[string]string{
			"statusListServer.enabled":    demoOn("identity.statuslist", roleProvider),
			"vc-operator.enabled":         demoOn("identity.vcoperator", roleProvider),
			"vcCredentials.enabled":       demoOn("identity.vcoperator", roleProvider),
			"tm-forum-api.enabled":        demoOn("contract.tmforum", roleProvider),
			"contract-management.enabled": demoOn("contract.management", roleProvider),
			"marketplace.enabled":         demoOn("market.local", roleProvider),
			"registration.enabled": "dsp.edc is optional, so off in the preset, for " + roleProvider +
				"; the k3s demo runs the registration Job while fdsc-edc and identityhub stay off",
			"dataSpaceConfig.enabled": demoOn("dsp.config", roleProvider),
			"fdsc-dashboard.enabled":  demoOn("obs.metrics", roleProvider),
		}},
		{role: roleConsumer, values: consumerValues, chart: providerChart, exclusions: map[string]string{
			"statusListServer.enabled": demoOn("identity.statuslist", roleConsumer),
			"fdsc-dashboard.enabled":   demoOn("obs.metrics", roleConsumer),
		}},
		{role: roleOperator, values: trustAnchorValues, chart: trustAnchor},
	}
	for _, row := range rows {
		t.Run(row.role, func(t *testing.T) {
			ref := readValues(t, row.values)
			defaults := readValues(t, chartsDir+row.chart+"/values.yaml")
			conditions := chartConditions(t, row.chart)
			p := presetProfile(t, bs, row.role)
			tree := renderRole(t, bs, p, "")
			cat, err := p.FeatureCatalogue(bs)
			if err != nil {
				t.Fatal(err)
			}
			for _, fp := range featurePaths(cat, row.chart) {
				path := fp.path.String()
				// A path the preset leaves unwritten deploys the chart default, so it is compared as well.
				got, from := umbrellaDefault(defaults, conditions, path), "the chart default"
				if l, ok := leafAt(tree, path); ok {
					got, from = l.Value, l.Provenance.Foundation
				}
				want, ok := lookup(ref, path)
				if !ok {
					want = umbrellaDefault(defaults, conditions, path)
				}
				reason, excluded := row.exclusions[path]
				switch {
				case reflect.DeepEqual(got, want) && excluded:
					t.Errorf("%s matches %s now; drop its exclusion (%s)", path, row.values, reason)
				case reflect.DeepEqual(got, want):
				case excluded:
					t.Logf("%s = %v from %s, reference %v: %s", path, got, from, want, reason)
				default:
					t.Errorf("%s from %s = %v, %s has %v", path, from, got, row.values, want)
				}
			}
		})
	}
}

// demoOn is the exclusion reason for a path of feature, which role offers as optional and the k3s demo turns on.
func demoOn(feature, role string) string {
	return feature + " is optional, so off in the preset, for " + role + "; the k3s demo turns it on"
}

// umbrellaDefault is what Helm reads at path when the values file leaves it unset: the chart's values.yaml, else a
// subchart default, else on for a dependency condition (Helm installs a dependency whose condition has no value).
func umbrellaDefault(defaults map[string]any, conditions map[string]bool, path string) any {
	if v, ok := lookup(defaults, path); ok {
		return v
	}
	if v, ok := subchartOnlyDefaults[path]; ok {
		return v
	}
	if conditions[path] {
		return true
	}
	return nil
}

// readValues decodes a values file; a repeated mapping key keeps its last value, as Helm reads it (k3s/consumer.yaml
// repeats keys, which a strict decode into a map refuses).
func readValues(t *testing.T, file string) map[string]any {
	t.Helper()
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	v, err := lastWins(&doc)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	m, _ := v.(map[string]any)
	return m
}

// lastWins converts n to plain values, letting a repeated mapping key overwrite the earlier one.
func lastWins(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil
		}
		return lastWins(n.Content[0])
	case yaml.AliasNode:
		return lastWins(n.Alias)
	case yaml.MappingNode:
		m := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			v, err := lastWins(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			m[n.Content[i].Value] = v
		}
		return m, nil
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		for i, c := range n.Content {
			v, err := lastWins(c)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	default:
		var v any
		err := n.Decode(&v)
		return v, err
	}
}

// chartConditions returns every condition path of the chart's dependencies.
func chartConditions(t *testing.T, chart string) map[string]bool {
	t.Helper()
	src, err := os.ReadFile(chartsDir + chart + "/Chart.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Dependencies []struct {
			Condition string `yaml:"condition"`
		} `yaml:"dependencies"`
	}
	if err := yaml.Unmarshal(src, &c); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, d := range c.Dependencies {
		for _, p := range strings.Split(d.Condition, conditionSeparator) {
			if p = strings.TrimSpace(p); p != "" {
				out[p] = true
			}
		}
	}
	return out
}

// lookup walks the dotted feature path through nested maps; render paths hold no index or escaped dot.
func lookup(m map[string]any, path string) (any, bool) {
	var cur any = m
	for _, seg := range strings.Split(path, ".") {
		node, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = node[seg]; !ok {
			return nil, false
		}
	}
	return cur, true
}
