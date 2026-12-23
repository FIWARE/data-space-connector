package cluster

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/metadata"
	metadatafake "k8s.io/client-go/metadata/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	// connectorLabel is the chart label of a plain connector; aliasLabel that of one aliased as aliasName.
	connectorLabel   = "data-space-connector-10.24.6"
	connectorVersion = "10.24.6"
	aliasName        = "dsc"
	aliasLabel       = "dsc-10.10.3"
	aliasVersion     = "10.10.3"
	wrapRelease      = "wrap"
	// wrapLocked is the wrapper's locked connector version, distinct from aliasVersion to show Helm's wins.
	wrapLocked  = "10.16.0"
	tilLabel    = "trusted-issuers-list-0.20.1"
	taInstance  = "trust-anchor"
	taNamespace = "trust"
)

var (
	labelsSources = []string{SourceLabels}
	bothSources   = []string{SourceHelm, SourceLabels}
)

// deny refuses an action with 403; resource names the refused list.
func deny(resource string) k8stesting.ReactionFunc {
	return func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "", fmt.Errorf("user \"alice\""))
	}
}

// labelsFinding is a release found by labels only.
func labelsFinding(ns, name, chart, version string) Finding {
	return Finding{Kind: KindRelease, Name: name, Namespace: ns, Version: version, Detail: chart, PostgresCluster: true,
		OwnRelease: name == targetRelease && ns == targetNamespace, Sources: labelsSources}
}

// realmConfigMap is the connector's default realm ConfigMap, labelled chart with name label appName.
func realmConfigMap(ns, instance, chart, appName string) runtime.Object {
	return objectMeta(kindConfigMap, ns, "test-realm", chartLabels(chart, instance, appName))
}

func subchartDeployment(ns, instance, name, chart string) runtime.Object {
	return objectMeta(kindDeployment, ns, name, chartLabels(chart, instance, name))
}

// labelProbeCases are the releases probe's cases that involve the labels source (ADR 0053).
func labelProbeCases(t testing.TB) []probeCase {
	release := releaseSecret(t, targetNamespace, targetRelease, 1, dscChart, "10.16.0", nil)
	helmFinding := Finding{Kind: KindRelease, Name: targetRelease, Namespace: targetNamespace, Version: "10.16.0", Detail: dscChart,
		State: helmDeployed, Revision: 1, OwnRelease: true, PostgresCluster: true}
	withSources := func(f Finding, sources []string) Finding {
		f.Sources = sources
		return f
	}
	found := func(items ...Finding) ProbeResult {
		return ProbeResult{ID: model.ProbeReleases, Status: StatusFound, Items: items}
	}
	notFound := ProbeResult{ID: model.ProbeReleases, Status: StatusNotFound}
	// deepWrapper's chart depends on a wrapper that depends on the connector; the decoder reads direct dependencies only.
	deepWrapper := releaseSecret(t, targetNamespace, wrapRelease, 1, "outer-wrapper", "0.1.0", nil,
		chartDep{name: "my-wrapper", version: "0.1.0", locked: "0.1.0"})
	return []probeCase{
		{
			name:  "labels: Argo-applied connector",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				subchartDeployment(targetNamespace, targetRelease, "contract-management", "contract-management-3.5.36"),
				objectMeta(kindConfigMap, targetNamespace, "dsconfig", chartLabels(connectorLabel, targetRelease, dscChart)),
			}},
			want: found(labelsFinding(targetNamespace, targetRelease, dscChart, connectorVersion)),
		},
		{
			name:  "labels: the highest chart version of an installation wins",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				objectMeta(kindConfigMap, targetNamespace, "dsconfig", chartLabels("data-space-connector-10.24.10", targetRelease, dscChart)),
				objectMeta(kindDeployment, targetNamespace, "dsconfig", chartLabels(connectorLabel, targetRelease, dscChart)),
			}},
			want: found(labelsFinding(targetNamespace, targetRelease, dscChart, "10.24.10")),
		},
		{
			name:  "labels: aliased connector applied with default values, by its realm ConfigMap",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{realmConfigMap(targetNamespace, wrapRelease, aliasLabel, aliasName)}},
			want:  found(labelsFinding(targetNamespace, wrapRelease, dscChart, aliasVersion)),
		},
		{
			name:  "labels: an object with an empty instance label names no installation",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				objectMeta(kindConfigMap, targetNamespace, "dsconfig", chartLabels(connectorLabel, "", dscChart)),
			}},
			want: notFound,
		},
		{
			// The -realm suffix needs the name label to equal the chart's, which nameOverride changes.
			name:  "labels: ADR 0053 blind spot, aliased connector with nameOverride and only its realm ConfigMap is missed",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{realmConfigMap(targetNamespace, wrapRelease, aliasLabel, "my-dsc")}},
			want:  notFound,
		},
		{
			name:  "labels: a connector subchart's own -realm ConfigMap is no fingerprint",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{realmConfigMap(targetNamespace, "kc", "keycloak-0.21.19", "keycloak")}},
			want:  notFound,
		},
		{
			name:  "labels: an aliased chart's object outside the fingerprint table",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				objectMeta(kindConfigMap, targetNamespace, "foo", chartLabels(aliasLabel, wrapRelease, aliasName)),
			}},
			want: notFound,
		},
		{
			name:  "labels: aliased connector with nameOverride, by a literal fingerprint",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				objectMeta(kindDeployment, targetNamespace, "status-list-server", chartLabels(aliasLabel, wrapRelease, "my-dsc")),
			}},
			want: found(labelsFinding(targetNamespace, wrapRelease, dscChart, aliasVersion)),
		},
		{
			// A later fix of this blind spot flips the row on purpose.
			name:  "labels: ADR 0053 blind spot, aliased connector with Keycloak off and no fingerprint component is missed",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				subchartDeployment(targetNamespace, wrapRelease, "contract-management", "contract-management-3.5.36"),
				subchartDeployment(targetNamespace, wrapRelease, "vcverifier", "vcverifier-4.0.0"),
				objectMeta(kindConfigMap, targetNamespace, "wrap-extra", chartLabels(aliasLabel, wrapRelease, aliasName)),
			}},
			want: notFound,
		},
		{
			name:  "labels: ADR 0053 blind spot, connector wrapped two levels deep with Helm and no fingerprint is missed",
			probe: model.ProbeReleases,
			world: world{
				core: []runtime.Object{deepWrapper},
				metadata: []runtime.Object{
					subchartDeployment(targetNamespace, wrapRelease, "contract-management", "contract-management-3.5.36"),
				},
			},
			want: notFound,
		},
		{
			name:  "labels: a connector wrapped two levels deep with Helm is found by its realm ConfigMap",
			probe: model.ProbeReleases,
			world: world{
				core:     []runtime.Object{deepWrapper},
				metadata: []runtime.Object{realmConfigMap(targetNamespace, wrapRelease, aliasLabel, aliasName)},
			},
			want: found(labelsFinding(targetNamespace, wrapRelease, dscChart, aliasVersion)),
		},
		{
			// Without its TIL a Trust Anchor renders no listed object of a known chart.
			name:  "labels: ADR 0053 blind spot, Trust Anchor with trusted-issuers-list disabled is missed",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				subchartDeployment(taNamespace, taInstance, "postgres-operator", "postgres-operator-1.15.1"),
				subchartDeployment(taNamespace, taInstance, "consent-manager", "dsc-consent-manager-0.1.1"),
			}},
			want: notFound,
		},
		{
			name:  "labels: Argo-applied Trust Anchor, by its trusted-issuers-list",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{subchartDeployment(taNamespace, taInstance, tilChart, tilLabel)}},
			want:  found(labelsFinding(taNamespace, taInstance, taChart, "")),
		},
		{
			name:  "labels: a trusted-issuers-list beside vcverifier is a connector's",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				subchartDeployment(taNamespace, taInstance, tilChart, tilLabel),
				subchartDeployment(taNamespace, taInstance, "vcverifier", "vcverifier-4.0.0"),
			}},
			want: notFound,
		},
		{
			name:  "labels: a trusted-issuers-list beside connector evidence gives the connector only",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{
				subchartDeployment(taNamespace, taInstance, tilChart, tilLabel),
				realmConfigMap(taNamespace, taInstance, connectorLabel, dscChart),
			}},
			want: found(labelsFinding(taNamespace, taInstance, dscChart, connectorVersion)),
		},
		{
			name:  "labels: a trusted-issuers-list ConfigMap is no Trust Anchor",
			probe: model.ProbeReleases,
			world: world{metadata: []runtime.Object{objectMeta(kindConfigMap, taNamespace, tilChart, chartLabels(tilLabel, taInstance, tilChart))}},
			want:  notFound,
		},
		{
			name:  "labels: a release found both ways is one finding, Helm's fields kept",
			probe: model.ProbeReleases,
			world: world{
				core: []runtime.Object{release},
				metadata: []runtime.Object{
					objectMeta(kindConfigMap, targetNamespace, "dsconfig", chartLabels(connectorLabel, targetRelease, dscChart)),
					realmConfigMap("other", "argo", connectorLabel, dscChart),
				},
			},
			want: found(labelsFinding("other", "argo", dscChart, connectorVersion), withSources(helmFinding, bothSources)),
		},
		{
			name:  "labels: an aliased wrapper found both ways is one finding, Helm's fields kept",
			probe: model.ProbeReleases,
			world: world{
				core: []runtime.Object{releaseSecret(t, targetNamespace, wrapRelease, 2, "my-wrapper", "0.1.0", nil,
					chartDep{name: dscChart, alias: aliasName, version: "^10.0.0", locked: wrapLocked})},
				metadata: []runtime.Object{realmConfigMap(targetNamespace, wrapRelease, aliasLabel, aliasName)},
			},
			want: found(Finding{Kind: KindRelease, Name: wrapRelease, Namespace: targetNamespace, Version: wrapLocked, Detail: dscChart,
				State: helmDeployed, Revision: 2, PostgresCluster: true, Sources: bothSources}),
		},
		{
			name:  "labels: an uninstalled release with live objects keeps Helm's state",
			probe: model.ProbeReleases,
			world: world{
				core:     []runtime.Object{statusReleaseSecret(t, targetNamespace, targetRelease, 1, "uninstalled", dscChart, "10.16.0", nil)},
				metadata: []runtime.Object{realmConfigMap(targetNamespace, targetRelease, connectorLabel, dscChart)},
			},
			want: found(Finding{Kind: KindRelease, Name: targetRelease, Namespace: targetNamespace, Version: "10.16.0", Detail: dscChart,
				State: "uninstalled", Revision: 1, OwnRelease: true, PostgresCluster: true, Sources: bothSources}),
		},
		{
			name:  "labels: a denied Deployment list keeps the helm findings",
			probe: model.ProbeReleases,
			world: world{
				core:          []runtime.Object{release},
				reactMetadata: func(c *metadatafake.FakeMetadataClient) { c.PrependReactor("list", "deployments", deny("deployments")) },
			},
			want: ProbeResult{ID: model.ProbeReleases, Status: StatusFound, Denied: []string{DeploymentsResource},
				Items: []Finding{withSources(helmFinding, helmSources)}},
		},
		{
			name:  "labels: denied Secrets keep the labels findings",
			probe: model.ProbeReleases,
			world: world{
				react:    func(c *fake.Clientset) { c.PrependReactor("list", "secrets", deny("secrets")) },
				metadata: []runtime.Object{realmConfigMap(targetNamespace, targetRelease, connectorLabel, dscChart)},
			},
			want: ProbeResult{ID: model.ProbeReleases, Status: StatusFound, Denied: []string{SecretsResource},
				Items: []Finding{labelsFinding(targetNamespace, targetRelease, dscChart, connectorVersion)}},
		},
		{
			name:  "labels: denied Secrets and nothing labelled",
			probe: model.ProbeReleases,
			world: world{react: func(c *fake.Clientset) { c.PrependReactor("list", "secrets", deny("secrets")) }},
			want:  ProbeResult{ID: model.ProbeReleases, Status: StatusNotFound, Denied: []string{SecretsResource}},
		},
		{
			name:  "labels: every list denied",
			probe: model.ProbeReleases,
			world: world{
				core:          []runtime.Object{release},
				react:         func(c *fake.Clientset) { c.PrependReactor("list", "secrets", deny("secrets")) },
				reactMetadata: func(c *metadatafake.FakeMetadataClient) { c.PrependReactor("list", "*", deny("any")) },
			},
			want: ProbeResult{ID: model.ProbeReleases, Status: StatusDenied, Reason: Forbidden},
		},
		{
			name:  "labels: a failing ConfigMap list fails the probe",
			probe: model.ProbeReleases,
			world: world{
				core: []runtime.Object{release},
				reactMetadata: func(c *metadatafake.FakeMetadataClient) {
					c.PrependReactor("list", "configmaps", func(k8stesting.Action) (bool, runtime.Object, error) {
						return true, nil, apierrors.NewInternalError(fmt.Errorf("etcd"))
					})
				},
			},
			want: ProbeResult{ID: model.ProbeReleases, Status: StatusFailed, Reason: Failed},
		},
	}
}

func TestParseChartLabel(t *testing.T) {
	tests := []struct {
		label, name, version string
		ok                   bool
	}{
		{connectorLabel, dscChart, connectorVersion, true},
		{aliasLabel, aliasName, aliasVersion, true},
		{"dsc-10.0.0-rc.1", aliasName, "10.0.0-rc.1", true},
		{"dsc-1.0.0_build.5", aliasName, "1.0.0+build.5", true},
		{"dsc", "", "", false},
		{"dsc-latest", "", "", false},
		{"dsc-v1.0.0", "", "", false},
		{"-1.0.0", "", "", false},
		{"", "", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.label, func(t *testing.T) {
			name, version, ok := parseChartLabel(tc.label)
			if name != tc.name || version != tc.version || ok != tc.ok {
				t.Errorf("parseChartLabel = %q, %q, %v; want %q, %q, %v", name, version, ok, tc.name, tc.version, tc.ok)
			}
		})
	}
}

// TestLabelsSourceReadsMetadataOnly pins ADR 0038's no-values rule: Deployments and ConfigMaps are listed through the
// metadata client only, never through the typed client that returns specs and data.
func TestLabelsSourceReadsMetadataOnly(t *testing.T) {
	for _, tc := range probeCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			clients, core, _ := tc.world.fakes()
			Scan(context.Background(), clients, scanOptions())
			for _, a := range core.Actions() {
				l, ok := a.(k8stesting.ListAction)
				if !ok {
					continue
				}
				if a.GetResource().Resource == "configmaps" || l.GetListRestrictions().Labels.String() == labelsSelector {
					t.Errorf("typed list of %s with selector %q", a.GetResource(), l.GetListRestrictions().Labels)
				}
			}
		})
	}
}

// pagedMetadata serves the Deployment metadata in pages of opts.Limit and records every list's options; the metadata
// fake drops Limit and Continue. Any call but List panics through the nil embedded interface.
type pagedMetadata struct {
	metadata.ResourceInterface
	resource string
	objects  []*metav1.PartialObjectMetadata
	calls    map[string][]metav1.ListOptions
}

func (p *pagedMetadata) Resource(gvr schema.GroupVersionResource) metadata.Getter {
	return &pagedMetadata{resource: gvr.Resource, objects: p.objects, calls: p.calls}
}

func (p *pagedMetadata) Namespace(string) metadata.ResourceInterface { return p }

func (p *pagedMetadata) List(_ context.Context, opts metav1.ListOptions) (*metav1.PartialObjectMetadataList, error) {
	p.calls[p.resource] = append(p.calls[p.resource], opts)
	var page []*metav1.PartialObjectMetadata
	if p.resource == "deployments" {
		page = p.objects
	}
	start := 0
	if opts.Continue != "" {
		start, _ = strconv.Atoi(opts.Continue)
	}
	end := min(start+int(opts.Limit), len(page))
	list := &metav1.PartialObjectMetadataList{}
	for _, o := range page[start:end] {
		list.Items = append(list.Items, *o)
	}
	if end < len(page) {
		list.Continue = strconv.Itoa(end)
	}
	return list, nil
}

func TestLabelListsArePaged(t *testing.T) {
	const pageSize = 2
	paged := &pagedMetadata{
		objects: []*metav1.PartialObjectMetadata{
			objectMeta(kindDeployment, targetNamespace, "contract-management", chartLabels("contract-management-3.5.36", targetRelease, "")),
			objectMeta(kindDeployment, targetNamespace, "rainbow", chartLabels(aliasLabel, targetRelease, aliasName)),
			objectMeta(kindDeployment, "other", "dsconfig", chartLabels(connectorLabel, "argo", dscChart)),
		},
		calls: map[string][]metav1.ListOptions{},
	}
	clients, _, _ := world{}.fakes()
	clients.Metadata = paged
	p := probeByID(t, Scan(context.Background(), clients, ScanOptions{ReleaseCharts: releaseCharts, MetadataPageSize: pageSize}), model.ProbeReleases)
	want := []Finding{
		{Kind: KindRelease, Name: "argo", Namespace: "other", Version: connectorVersion, Detail: dscChart, PostgresCluster: true, Sources: labelsSources},
		{Kind: KindRelease, Name: targetRelease, Namespace: targetNamespace, Version: aliasVersion, Detail: dscChart, PostgresCluster: true, Sources: labelsSources},
	}
	if p.Status != StatusFound || !reflect.DeepEqual(p.Items, want) {
		t.Errorf("releases %+v, want %+v", p, want)
	}
	calls := paged.calls
	if got := len(calls["deployments"]); got != 2 {
		t.Errorf("%d Deployment list calls, want 2", got)
	}
	if got := len(calls["configmaps"]); got != 1 {
		t.Errorf("%d ConfigMap list calls, want 1", got)
	}
	for resource, cs := range calls {
		for i, c := range cs {
			if c.Limit != pageSize || c.LabelSelector != labelsSelector {
				t.Errorf("%s call %d: limit %d selector %q", resource, i, c.Limit, c.LabelSelector)
			}
		}
	}
	if d := calls["deployments"]; len(d) == 2 && (d[0].Continue != "" || d[1].Continue != strconv.Itoa(pageSize)) {
		t.Errorf("continue tokens not followed: %+v", d)
	}
}
