package cluster

import (
	"context"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// The labels Helm charts' common helpers put on their objects (dsc.labels, fiwareCommon.labels.standard).
const (
	chartLabel    = "helm.sh/chart"
	instanceLabel = "app.kubernetes.io/instance"
	appNameLabel  = "app.kubernetes.io/name"
	// labelsSelector matches by existence, so one list per kind serves every installation.
	labelsSelector = chartLabel + "," + instanceLabel
	// chartLabelPlus is what dsc.chart writes for the '+' of a version's build metadata, which a label may not hold.
	chartLabelPlus = "_"
)

// Denied parts of the releases probe, beside DeploymentsResource.
const (
	SecretsResource    = "secrets"
	ConfigMapsResource = "configmaps"
)

const (
	kindDeployment = "Deployment"
	kindConfigMap  = "ConfigMap"
	// tilChart is the Trust Anchor's trusted-issuers-list subchart, the only labelled kind its release renders.
	tilChart = "trusted-issuers-list"
)

// labelledList is one metadata list of the labels source; denied is its Denied part.
type labelledList struct {
	kind   string
	gvr    schema.GroupVersionResource
	denied string
}

var labelledLists = []labelledList{
	{kindDeployment, schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}, DeploymentsResource},
	{kindConfigMap, schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}, ConfigMapsResource},
}

// fingerprint is an object data-space-connector's own templates render with dsc.labels: a literal name, or a name
// suffix, which also needs the name label to equal the chart label's name.
type fingerprint struct {
	kind, name, suffix string
}

// connectorFingerprints recognise a connector aliased under a wrapper chart (ADR 0053); fingerprint_test.go checks
// them against charts/data-space-connector/templates.
var connectorFingerprints = []fingerprint{
	// realm.yaml, <keycloak.realm.name>-realm: the one rendered with default values.
	{kind: kindConfigMap, suffix: "-realm"},
	{kind: kindDeployment, name: "status-list-server"},
	{kind: kindDeployment, name: "status-list-redis"},
	{kind: kindDeployment, name: "rainbow"},
	{kind: kindDeployment, name: "dsconfig"},
	{kind: kindConfigMap, name: "dsconfig"},
}

// connectorSubcharts are subcharts only a connector installs; one of them in an installation vetoes a Trust Anchor
// by composition. The direct dependencies are checked against Chart.yaml; vc-authentication, odrl-authorization,
// vcverifier, credentials-config-service, odrl-pap and apisix come from decentralized-iam 3.0.0.
var connectorSubcharts = []string{
	"vcverifier", "credentials-config-service", "odrl-pap", "apisix", "vc-authentication", "odrl-authorization",
	"keycloak", "contract-management", "tm-forum-api", "scorpio-broker-aaio", "fdsc-edc",
}

// labelled is what the labels source keeps of one listed object: no data, no spec.
type labelled struct {
	kind, name string
	// chart and version come from the chart label; appName is the name label.
	chart, version, appName string
}

// matches reports whether o is f, rendered by a chart whose label names o.chart.
func (f fingerprint) matches(o labelled) bool {
	if o.kind != f.kind {
		return false
	}
	if f.suffix != "" {
		return strings.HasSuffix(o.name, f.suffix) && o.appName == o.chart
	}
	return o.name == f.name
}

// parseChartLabel splits "<name>-<semver>" at the last '-' that begins a valid semver, restoring a '+' that
// dsc.chart replaced; ok is false when no '-' does.
func parseChartLabel(label string) (name, version string, ok bool) {
	for i := strings.LastIndex(label, "-"); i > 0; i = strings.LastIndex(label[:i], "-") {
		v := strings.ReplaceAll(label[i+1:], chartLabelPlus, "+")
		if _, err := semver.StrictNewVersion(v); err == nil {
			return label[:i], v, true
		}
	}
	return "", "", false
}

// labelReleases lists the Deployment and ConfigMap metadata of every labelled installation and reports the bundle
// charts their objects give evidence for. A forbidden list becomes a Denied part, any other error is returned.
func labelReleases(ctx context.Context, c Clients, opts ScanOptions) ([]Finding, []string, error) {
	groups := map[releaseKeyID][]labelled{}
	var denied []string
	for _, l := range labelledLists {
		err := listLabelled(ctx, c, opts, l, groups)
		switch {
		case apierrors.IsForbidden(err):
			denied = append(denied, l.denied)
		case err != nil:
			return nil, nil, err
		}
	}
	var findings []Finding
	for key, objs := range groups {
		for chart, version := range evidence(objs, opts.ReleaseCharts) {
			findings = append(findings, Finding{
				Kind:      KindRelease,
				Name:      key.name,
				Namespace: key.namespace,
				Version:   version,
				Detail:    chart,
				// Unknown without the values, so the conservative value postgresCluster uses too.
				PostgresCluster: true,
				OwnRelease:      opts.Release != "" && key.name == opts.Release && key.namespace == opts.Namespace,
				Sources:         []string{SourceLabels},
			})
		}
	}
	return findings, denied, nil
}

// listLabelled pages through the metadata of l's objects that carry both labels and groups them by installation.
func listLabelled(ctx context.Context, c Clients, opts ScanOptions, l labelledList, groups map[releaseKeyID][]labelled) error {
	list := metav1.ListOptions{LabelSelector: labelsSelector, Limit: opts.MetadataPageSize}
	for {
		page, err := c.Metadata.Resource(l.gvr).Namespace(metav1.NamespaceAll).List(ctx, list)
		if err != nil {
			return err
		}
		for _, item := range page.Items {
			chart, version, ok := parseChartLabel(item.Labels[chartLabel])
			instance := item.Labels[instanceLabel]
			// The selector matches an empty instance too, which would report an installation without a name.
			if !ok || instance == "" {
				continue
			}
			key := releaseKeyID{item.Namespace, instance}
			groups[key] = append(groups[key], labelled{
				kind: l.kind, name: item.Name, chart: chart, version: version, appName: item.Labels[appNameLabel],
			})
		}
		if page.Continue == "" {
			return nil
		}
		list.Continue = page.Continue
	}
}

// evidence maps each bundle chart among charts that the objects of one installation show to its highest version,
// empty when unknown. Subchart objects are never evidence on their own; they only veto a Trust Anchor.
func evidence(objs []labelled, charts []string) map[string]string {
	found := map[string]string{}
	for _, o := range objs {
		switch {
		case slices.Contains(charts, o.chart):
			keepHighest(found, o.chart, o.version)
		case !isSubchart(o.chart) && slices.ContainsFunc(connectorFingerprints, func(f fingerprint) bool { return f.matches(o) }):
			keepHighest(found, ChartConnector, o.version)
		}
	}
	if _, connector := found[ChartConnector]; !connector && trustAnchorByComposition(objs) {
		if _, seen := found[ChartTrustAnchor]; !seen {
			// The TIL's chart version is not the Trust Anchor's.
			found[ChartTrustAnchor] = ""
		}
	}
	for chart := range found {
		if !slices.Contains(charts, chart) {
			delete(found, chart)
		}
	}
	return found
}

// trustAnchorByComposition reports a trusted-issuers-list Deployment with no connector-only subchart beside it; the
// connector ships a TIL too, but always next to vcverifier.
func trustAnchorByComposition(objs []labelled) bool {
	til := slices.ContainsFunc(objs, func(o labelled) bool { return o.kind == kindDeployment && o.chart == tilChart })
	return til && !slices.ContainsFunc(objs, func(o labelled) bool { return slices.Contains(connectorSubcharts, o.chart) })
}

func isSubchart(chart string) bool {
	return chart == tilChart || slices.Contains(connectorSubcharts, chart)
}

// keepHighest sets found[chart] to version when it is the higher semver; an empty version never replaces one.
func keepHighest(found map[string]string, chart, version string) {
	kept, seen := found[chart]
	if !seen || higher(version, kept) {
		found[chart] = version
	}
}

// higher reports whether version beats kept; any version beats an unparsable or empty one.
func higher(version, kept string) bool {
	v, err := semver.StrictNewVersion(version)
	if err != nil {
		return false
	}
	k, err := semver.StrictNewVersion(kept)
	return err != nil || v.GreaterThan(k)
}
