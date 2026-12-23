package cluster

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	chartsRoot         = "../../../charts"
	connectorTemplates = chartsRoot + "/data-space-connector/templates"
	connectorChartFile = chartsRoot + "/data-space-connector/Chart.yaml"
	trustAnchorChart   = chartsRoot + "/trust-anchor/Chart.yaml"
	// dscLabelsInclude is how a template puts dsc.labels, and so helm.sh/chart, on an object.
	dscLabelsInclude = `include "dsc.labels"`
)

// The connector's direct dependencies among connectorSubcharts; the rest are nested in decentralized-iam 3.0.0.
var directConnectorSubcharts = []string{"keycloak", "contract-management", "tm-forum-api", "scorpio-broker-aaio", "fdsc-edc"}

var (
	docSeparator = regexp.MustCompile(`(?m)^---\s*$`)
	kindLine     = regexp.MustCompile(`(?m)^kind:\s*(\S+)`)
	nameLine     = regexp.MustCompile(`(?m)^  name:\s*(.+?)\s*$`)
	// labelsBlock is a metadata.labels block whose first line includes dsc.labels.
	labelsBlock = regexp.MustCompile(`(?m)^  labels:\s*\n\s*\{\{-?\s*` + regexp.QuoteMeta(dscLabelsInclude))
)

// templateObject is the kind and raw metadata.name of one object a template renders with dsc.labels.
type templateObject struct{ kind, name string }

// labelledTemplateObjects lists every object of the connector's templates that carries dsc.labels.
func labelledTemplateObjects(t *testing.T) []templateObject {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(connectorTemplates, "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("templates: %v (%d files)", err, len(files))
	}
	var objects []templateObject
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, doc := range docSeparator.Split(string(data), -1) {
			kind, name := kindLine.FindStringSubmatch(doc), nameLine.FindStringSubmatch(doc)
			if kind == nil || name == nil || !labelsBlock.MatchString(doc) {
				continue
			}
			objects = append(objects, templateObject{kind[1], name[1]})
		}
	}
	return objects
}

// dependencyNames reads the chart names of path's direct dependencies.
func dependencyNames(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var chart struct {
		Dependencies []struct{ Name string } `yaml:"dependencies"`
	}
	if err := yaml.Unmarshal(data, &chart); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var names []string
	for _, d := range chart.Dependencies {
		names = append(names, d.Name)
	}
	return names
}

func TestConnectorFingerprintsAreRenderedWithChartLabels(t *testing.T) {
	objects := labelledTemplateObjects(t)
	for _, f := range connectorFingerprints {
		if !slices.ContainsFunc(objects, func(o templateObject) bool {
			if o.kind != f.kind {
				return false
			}
			if f.suffix != "" {
				return strings.HasSuffix(o.name, f.suffix)
			}
			return o.name == f.name
		}) {
			t.Errorf("fingerprint %+v: no %s template with that name includes dsc.labels", f, f.kind)
		}
	}
}

func TestSubchartTablesMatchTheCharts(t *testing.T) {
	trustAnchor := dependencyNames(t, trustAnchorChart)
	if !slices.Contains(trustAnchor, tilChart) {
		t.Errorf("%s is not a dependency of the Trust Anchor: %v", tilChart, trustAnchor)
	}
	for _, s := range connectorSubcharts {
		if slices.Contains(trustAnchor, s) {
			t.Errorf("connector subchart %s is a Trust Anchor dependency, so it would veto the Trust Anchor itself", s)
		}
	}
	connector := dependencyNames(t, connectorChartFile)
	for _, s := range directConnectorSubcharts {
		if !slices.Contains(connectorSubcharts, s) {
			t.Errorf("%s is missing from connectorSubcharts", s)
		}
		if !slices.Contains(connector, s) {
			t.Errorf("%s is not a dependency of the connector: %v", s, connector)
		}
	}
}
