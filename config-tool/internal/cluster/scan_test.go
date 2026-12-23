package cluster

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/version"
	"k8s.io/client-go/discovery"
	fakediscovery "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	metadatafake "k8s.io/client-go/metadata/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
)

const (
	targetRelease   = "dsc"
	targetNamespace = "provider"
	helmDeployed    = "deployed"
	dscChart        = "data-space-connector"
	taChart         = "trust-anchor"
	// shortTimeout is the scan deadline of the timeout tests; scanMargin what Scan may take beyond it.
	shortTimeout = 150 * time.Millisecond
	scanMargin   = 500 * time.Millisecond
)

var (
	clusterIssuersGVR = schema.GroupVersionResource{Group: certManagerGroup, Version: certManagerVersion, Resource: clusterIssuersResource}
	issuersGVR        = schema.GroupVersionResource{Group: certManagerGroup, Version: certManagerVersion, Resource: issuersResource}
	releaseCharts     = []string{dscChart, taChart}
)

// world is the cluster state the fakes serve.
type world struct {
	core    []runtime.Object
	dynamic []runtime.Object
	// served maps a group version to the resources discovery lists for it.
	served map[string][]string
	// react adds reactors to the core fake before the scan.
	react func(*fake.Clientset)
	// reactDynamic adds reactors to the dynamic fake before the scan.
	reactDynamic func(*dynamicfake.FakeDynamicClient)
	// metadata are the objects the metadata fake lists (objectMeta); reactMetadata adds reactors to it.
	metadata      []runtime.Object
	reactMetadata func(*metadatafake.FakeMetadataClient)
}

// fakes builds the clients of w. Discovery shares the core fake, so its actions are recorded there.
func (w world) fakes() (Clients, *fake.Clientset, *dynamicfake.FakeDynamicClient) {
	core := fake.NewClientset(w.core...)
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{clusterIssuersGVR: "ClusterIssuerList", issuersGVR: "IssuerList"},
		w.dynamic...)
	disc := core.Discovery().(*fakediscovery.FakeDiscovery)
	disc.FakedServerVersion = &version.Info{GitVersion: gitVersion}
	for _, gv := range slices.Sorted(maps.Keys(w.served)) {
		list := &metav1.APIResourceList{GroupVersion: gv}
		for _, r := range w.served[gv] {
			list.APIResources = append(list.APIResources, metav1.APIResource{Name: r})
		}
		disc.Resources = append(disc.Resources, list)
	}
	if w.react != nil {
		w.react(core)
	}
	if w.reactDynamic != nil {
		w.reactDynamic(dyn)
	}
	meta := metadatafake.NewSimpleMetadataClient(metadataScheme(), w.metadata...)
	if w.reactMetadata != nil {
		w.reactMetadata(meta)
	}
	return Clients{Core: core, Dynamic: dyn, Discovery: disc, Metadata: meta}, core, dyn
}

// metadataScheme registers PartialObjectMetadata, so the metadata fake can hold objectMeta objects; their TypeMeta
// picks the resource.
func metadataScheme() *runtime.Scheme {
	scheme := metadatafake.NewTestScheme()
	scheme.AddKnownTypes(metav1.SchemeGroupVersion, &metav1.PartialObjectMetadata{}, &metav1.PartialObjectMetadataList{})
	return scheme
}

// objectMeta is the metadata of a Deployment or ConfigMap as the labels source lists it.
func objectMeta(kind, ns, name string, labels map[string]string) *metav1.PartialObjectMetadata {
	apiVersion := "v1"
	if kind == kindDeployment {
		apiVersion = "apps/v1"
	}
	return &metav1.PartialObjectMetadata{
		TypeMeta:   metav1.TypeMeta{APIVersion: apiVersion, Kind: kind},
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Labels: labels},
	}
}

// chartLabels are the labels a chart's helpers set: chart is the chart label, appName the name label (none when empty).
func chartLabels(chart, instance, appName string) map[string]string {
	l := map[string]string{chartLabel: chart, instanceLabel: instance}
	if appName != "" {
		l[appNameLabel] = appName
	}
	return l
}

func scanOptions() ScanOptions {
	return ScanOptions{ReleaseCharts: releaseCharts, Release: targetRelease, Namespace: targetNamespace}
}

func deployment(ns, name string, labels, annotations map[string]string, image string) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Labels: labels, Annotations: annotations},
		Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "main", Image: image}},
		}}},
	}
}

func certManagerController(annotations map[string]string) *appsv1.Deployment {
	return deployment("cert-manager", "cert-manager", map[string]string{
		"app.kubernetes.io/name": "cert-manager", "app.kubernetes.io/component": "controller", versionLabel: "v1.21.3",
	}, annotations, "quay.io/jetstack/cert-manager-controller:v1.21.3")
}

func postgresController(annotations map[string]string) *appsv1.Deployment {
	return deployment("db", "pg-postgres-operator", map[string]string{"app.kubernetes.io/name": "postgres-operator"},
		annotations, "ghcr.io/zalando/postgres-operator:v1.15.1")
}

func mongoController(annotations map[string]string) *appsv1.Deployment {
	return deployment("mongo", "mongodb-kubernetes-operator", map[string]string{"owner": "mongodb"},
		annotations, "quay.io/mongodb/mongodb-kubernetes-operator:0.13.0@sha256:abc")
}

func otelController(annotations map[string]string) *appsv1.Deployment {
	return deployment("telemetry", "opentelemetry-operator", map[string]string{
		"app.kubernetes.io/name": "opentelemetry-operator", "app.kubernetes.io/component": "controller-manager", versionLabel: "0.162.0",
	}, annotations, "ghcr.io/open-telemetry/opentelemetry-operator/opentelemetry-operator:0.162.0")
}

func owned(release, namespace string) map[string]string {
	return map[string]string{releaseNameAnnotation: release, releaseNamespaceAnnotation: namespace}
}

// issuer builds a cert-manager issuer; ready is "True", "False" or empty for no condition.
func issuer(kind, ns, name, ready string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": certManagerGroupVersion,
		"kind":       kind,
		"metadata":   map[string]any{"name": name},
	}}
	if ns != "" {
		u.SetNamespace(ns)
	}
	if ready != "" {
		u.Object["status"] = map[string]any{"conditions": []any{
			map[string]any{"type": "Other", "status": "True"},
			map[string]any{"type": readyCondition, "status": ready},
		}}
	}
	return u
}

func ingressClass(name, controller string, isDefault bool) *networkingv1.IngressClass {
	ic := &networkingv1.IngressClass{ObjectMeta: metav1.ObjectMeta{Name: name}, Spec: networkingv1.IngressClassSpec{Controller: controller}}
	if isDefault {
		ic.Annotations = map[string]string{defaultIngressClassAnnotation: annotationTrue}
	}
	return ic
}

func storageClass(name, provisioner, defaultAnnotation string) *storagev1.StorageClass {
	sc := &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: name}, Provisioner: provisioner}
	if defaultAnnotation != "" {
		sc.Annotations = map[string]string{defaultAnnotation: annotationTrue}
	}
	return sc
}

// chartDep is a dependency of a release's chart; a non-empty locked adds its Chart.lock entry.
type chartDep struct {
	name, alias, version, locked string
}

// releaseSecret encodes a Helm release Secret as Helm 3 does; values become the release's config, deps the chart's
// dependencies.
func releaseSecret(t testing.TB, ns, name string, revision int, chart, chartVersion string, values map[string]any, deps ...chartDep) *corev1.Secret {
	t.Helper()
	return statusReleaseSecret(t, ns, name, revision, helmDeployed, chart, chartVersion, values, deps...)
}

// statusReleaseSecret is releaseSecret with the Helm status status.
func statusReleaseSecret(t testing.TB, ns, name string, revision int, status, chart, chartVersion string, values map[string]any, deps ...chartDep) *corev1.Secret {
	t.Helper()
	metadata := map[string]any{"name": chart, "version": chartVersion}
	chartJSON := map[string]any{"metadata": metadata}
	var declared, locked []map[string]any
	for _, d := range deps {
		declared = append(declared, map[string]any{"name": d.name, "alias": d.alias, "version": d.version, "condition": d.name + ".enabled"})
		if d.locked != "" {
			locked = append(locked, map[string]any{"name": d.name, "version": d.locked, "repository": "oci://example"})
		}
	}
	if declared != nil {
		metadata["dependencies"] = declared
	}
	if locked != nil {
		chartJSON["lock"] = map[string]any{"digest": "sha256:0", "dependencies": locked}
	}
	payload, err := json.Marshal(map[string]any{
		"name": name, "namespace": ns, "version": revision,
		"info":   map[string]any{"status": status},
		"chart":  chartJSON,
		"config": values,
	})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return rawReleaseSecret(ns, name, revision, []byte(base64.StdEncoding.EncodeToString(buf.Bytes())))
}

func rawReleaseSecret(ns, name string, revision int, data []byte) *corev1.Secret {
	rev := strconv.Itoa(revision)
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: ns, Name: "sh.helm.release.v1." + name + ".v" + rev,
			Labels: map[string]string{"owner": "helm", releaseNameLabel: name, releaseVersionLabel: rev, "status": "deployed"},
		},
		Type: releaseSecretType,
		Data: map[string][]byte{releaseKey: data},
	}
}

var (
	helmSources       = []string{SourceHelm}
	certManagerServed = map[string][]string{certManagerGroupVersion: {"certificates", issuersResource, clusterIssuersResource}}
	controllerFinding = Finding{Kind: KindController, Name: "cert-manager", Namespace: "cert-manager", Version: "v1.21.3"}
	otelServed        = map[string][]string{otelGroupVersions[1].groupVersion: {"instrumentations"}}
	otelCRDFinding    = Finding{Kind: KindResource, Name: "instrumentations", Version: "v1alpha1"}
)

// probeCase is one cluster state and the result one probe must report for it.
type probeCase struct {
	name  string
	world world
	probe string
	want  ProbeResult
}

func probeCases(t testing.TB) []probeCase {
	forbidden := func(resource string) func(k8stesting.Action) (bool, runtime.Object, error) {
		return func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "", fmt.Errorf("user \"alice\""))
		}
	}
	cases := []probeCase{
		{
			name:  "cert-manager not served",
			probe: model.ProbeCertManager,
			world: world{core: []runtime.Object{certManagerController(nil)}},
			want:  ProbeResult{ID: model.ProbeCertManager, Status: StatusNotFound},
		},
		{
			name:  "cert-manager without ClusterIssuers",
			probe: model.ProbeCertManager,
			world: world{served: certManagerServed, core: []runtime.Object{certManagerController(nil)}},
			want:  ProbeResult{ID: model.ProbeCertManager, Status: StatusFound, Items: []Finding{controllerFinding}},
		},
		{
			name:  "cert-manager with one ClusterIssuer and one Issuer",
			probe: model.ProbeCertManager,
			world: world{
				served:  certManagerServed,
				core:    []runtime.Object{certManagerController(nil)},
				dynamic: []runtime.Object{issuer("ClusterIssuer", "", "letsencrypt", "True"), issuer("Issuer", "team", "local", "False")},
			},
			want: ProbeResult{ID: model.ProbeCertManager, Status: StatusFound, Items: []Finding{
				controllerFinding,
				{Kind: KindClusterIssuer, Name: "letsencrypt", State: StateReady},
				{Kind: KindIssuer, Name: "local", Namespace: "team", State: StateNotReady},
			}},
		},
		{
			name:  "cert-manager with two ClusterIssuers",
			probe: model.ProbeCertManager,
			world: world{
				served:  certManagerServed,
				core:    []runtime.Object{certManagerController(nil)},
				dynamic: []runtime.Object{issuer("ClusterIssuer", "", "a", ""), issuer("ClusterIssuer", "", "b", "True")},
			},
			want: ProbeResult{ID: model.ProbeCertManager, Status: StatusFound, Items: []Finding{
				controllerFinding,
				{Kind: KindClusterIssuer, Name: "a"},
				{Kind: KindClusterIssuer, Name: "b", State: StateReady},
			}},
		},
		{
			name:  "cert-manager with the Deployment list denied",
			probe: model.ProbeCertManager,
			world: world{
				served:  certManagerServed,
				dynamic: []runtime.Object{issuer("ClusterIssuer", "", "a", "")},
				react:   func(c *fake.Clientset) { c.PrependReactor("list", "deployments", forbidden("deployments")) },
			},
			want: ProbeResult{ID: model.ProbeCertManager, Status: StatusFound, Denied: []string{DeploymentsResource},
				Items: []Finding{{Kind: KindClusterIssuer, Name: "a"}}},
		},
		{
			name:  "cert-manager with the Issuer list denied",
			probe: model.ProbeCertManager,
			world: world{
				served:  certManagerServed,
				core:    []runtime.Object{certManagerController(nil)},
				dynamic: []runtime.Object{issuer("ClusterIssuer", "", "a", ""), issuer("Issuer", "team", "local", "")},
				reactDynamic: func(c *dynamicfake.FakeDynamicClient) {
					c.PrependReactor("list", issuersResource, forbidden(issuersResource))
				},
			},
			want: ProbeResult{ID: model.ProbeCertManager, Status: StatusFound, Denied: []string{"issuers.cert-manager.io"},
				Items: []Finding{controllerFinding, {Kind: KindClusterIssuer, Name: "a"}}},
		},
		{
			name:  "postgres operator not served",
			probe: model.ProbePostgresOperator,
			want:  ProbeResult{ID: model.ProbePostgresOperator, Status: StatusNotFound},
		},
		{
			name:  "postgres operator, version from the image tag",
			probe: model.ProbePostgresOperator,
			world: world{
				served: map[string][]string{postgresGroupVersion: {postgresResource, postgresResource + "/status"}},
				core:   []runtime.Object{postgresController(nil)},
			},
			want: ProbeResult{ID: model.ProbePostgresOperator, Status: StatusFound, Items: []Finding{
				{Kind: KindController, Name: "pg-postgres-operator", Namespace: "db", Version: "v1.15.1"},
			}},
		},
		{
			name:  "postgres CRD left behind without a controller",
			probe: model.ProbePostgresOperator,
			world: world{served: map[string][]string{postgresGroupVersion: {postgresResource}}},
			want:  ProbeResult{ID: model.ProbePostgresOperator, Status: StatusFound},
		},
		{
			name:  "mongo operator not served",
			probe: model.ProbeMongoOperator,
			world: world{core: []runtime.Object{mongoController(nil)}},
			want:  ProbeResult{ID: model.ProbeMongoOperator, Status: StatusNotFound},
		},
		{
			name:  "mongo operator, other owner=mongodb Deployments ignored",
			probe: model.ProbeMongoOperator,
			world: world{
				served: map[string][]string{mongoGroupVersion: {mongoResource}},
				core: []runtime.Object{
					mongoController(nil),
					deployment("mongo", "mongo-agent", map[string]string{"owner": "mongodb"}, nil, "quay.io/mongodb/agent:1"),
				},
			},
			want: ProbeResult{ID: model.ProbeMongoOperator, Status: StatusFound, Items: []Finding{
				{Kind: KindController, Name: "mongodb-kubernetes-operator", Namespace: "mongo", Version: "0.13.0"},
			}},
		},
		{
			name:  "IngressClasses, default marked",
			probe: model.ProbeIngressClasses,
			world: world{core: []runtime.Object{
				ingressClass("nginx", "k8s.io/ingress-nginx", true), ingressClass("traefik", "traefik.io/ingress-controller", false),
			}},
			want: ProbeResult{ID: model.ProbeIngressClasses, Status: StatusFound, Items: []Finding{
				{Kind: KindIngressClass, Name: "nginx", Default: true, Detail: "k8s.io/ingress-nginx"},
				{Kind: KindIngressClass, Name: "traefik", Detail: "traefik.io/ingress-controller"},
			}},
		},
		{
			name:  "no IngressClass",
			probe: model.ProbeIngressClasses,
			want:  ProbeResult{ID: model.ProbeIngressClasses, Status: StatusNotFound},
		},
		{
			name:  "IngressClasses denied",
			probe: model.ProbeIngressClasses,
			world: world{react: func(c *fake.Clientset) { c.PrependReactor("list", "ingressclasses", forbidden("ingressclasses")) }},
			want:  ProbeResult{ID: model.ProbeIngressClasses, Status: StatusDenied, Reason: Forbidden},
		},
		{
			name:  "StorageClasses, default by either annotation",
			probe: model.ProbeStorageClasses,
			world: world{core: []runtime.Object{
				storageClass("local-path", "rancher.io/local-path", defaultStorageClassBetaAnnotation),
				storageClass("standard", "kubernetes.io/no-provisioner", ""),
				storageClass("zfs", "zfs.csi.openebs.io", defaultStorageClassAnnotation),
			}},
			want: ProbeResult{ID: model.ProbeStorageClasses, Status: StatusFound, Items: []Finding{
				{Kind: KindStorageClass, Name: "local-path", Default: true, Detail: "rancher.io/local-path"},
				{Kind: KindStorageClass, Name: "standard", Detail: "kubernetes.io/no-provisioner"},
				{Kind: KindStorageClass, Name: "zfs", Default: true, Detail: "zfs.csi.openebs.io"},
			}},
		},
		{
			name:  "no StorageClass",
			probe: model.ProbeStorageClasses,
			want:  ProbeResult{ID: model.ProbeStorageClasses, Status: StatusNotFound},
		},
		{
			name:  "OTel resources in both versions",
			probe: model.ProbeOTel,
			world: world{served: map[string][]string{
				"opentelemetry.io/v1beta1":  {"opentelemetrycollectors", "opentelemetrycollectors/status"},
				"opentelemetry.io/v1alpha1": {"instrumentations", "opampbridges"},
			}},
			want: ProbeResult{ID: model.ProbeOTel, Status: StatusFound, Items: []Finding{
				{Kind: KindResource, Name: "opentelemetrycollectors", Version: "v1beta1"},
				{Kind: KindResource, Name: "instrumentations", Version: "v1alpha1"},
				{Kind: KindResource, Name: "opampbridges", Version: "v1alpha1"},
			}},
		},
		{
			name:  "no OTel group",
			probe: model.ProbeOTel,
			world: world{core: []runtime.Object{otelController(nil)}},
			want:  ProbeResult{ID: model.ProbeOTel, Status: StatusNotFound},
		},
		{
			name:  "OTel operator controller after the resources, other component ignored",
			probe: model.ProbeOTel,
			world: world{
				served: otelServed,
				core: []runtime.Object{
					otelController(owned("infra", "telemetry")),
					deployment("telemetry", "opentelemetry-operator-webhook", map[string]string{
						"app.kubernetes.io/name": "opentelemetry-operator", "app.kubernetes.io/component": "webhook",
					}, nil, "example.org/webhook:1"),
				},
			},
			want: ProbeResult{ID: model.ProbeOTel, Status: StatusFound, Items: []Finding{
				otelCRDFinding,
				{Kind: KindController, Name: "opentelemetry-operator", Namespace: "telemetry", Version: "0.162.0",
					ReleaseName: "infra", ReleaseNamespace: "telemetry"},
			}},
		},
		{
			name:  "OTel CRDs left behind without a controller",
			probe: model.ProbeOTel,
			world: world{served: otelServed},
			want:  ProbeResult{ID: model.ProbeOTel, Status: StatusFound, Items: []Finding{otelCRDFinding}},
		},
		{
			name:  "OTel with the Deployment list denied",
			probe: model.ProbeOTel,
			world: world{
				served: otelServed,
				react:  func(c *fake.Clientset) { c.PrependReactor("list", "deployments", forbidden("deployments")) },
			},
			want: ProbeResult{ID: model.ProbeOTel, Status: StatusFound, Denied: []string{DeploymentsResource},
				Items: []Finding{otelCRDFinding}},
		},
		{
			name:  "releases: highest revision wins, foreign chart ignored",
			probe: model.ProbeReleases,
			world: world{core: []runtime.Object{
				releaseSecret(t, targetNamespace, targetRelease, 1, dscChart, "10.15.0", nil),
				releaseSecret(t, targetNamespace, targetRelease, 3, dscChart, "10.16.0", nil),
				releaseSecret(t, targetNamespace, targetRelease, 2, dscChart, "10.15.1", nil),
				releaseSecret(t, "trust", "ta", 1, taChart, "1.3.6", nil),
				releaseSecret(t, "monitoring", "prometheus", 4, "kube-prometheus-stack", "70.0.0", nil),
				&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "x", Name: "other", Labels: map[string]string{"owner": "helm"}}},
			}},
			want: ProbeResult{ID: model.ProbeReleases, Status: StatusFound, Items: []Finding{
				{Kind: KindRelease, Name: targetRelease, Namespace: targetNamespace, Version: "10.16.0", Detail: dscChart, State: "deployed",
					Revision: 3, OwnRelease: true, PostgresCluster: true, Sources: helmSources},
				{Kind: KindRelease, Name: "ta", Namespace: "trust", Version: "1.3.6", Detail: taChart, State: "deployed", Revision: 1,
					PostgresCluster: true, Sources: helmSources},
			}},
		},
		{
			name:  "releases: same name in another namespace is not the own release",
			probe: model.ProbeReleases,
			world: world{core: []runtime.Object{releaseSecret(t, "elsewhere", targetRelease, 1, dscChart, "10.16.0", nil)}},
			want: ProbeResult{ID: model.ProbeReleases, Status: StatusFound, Items: []Finding{
				{Kind: KindRelease, Name: targetRelease, Namespace: "elsewhere", Version: "10.16.0", Detail: dscChart, State: "deployed",
					Revision: 1, PostgresCluster: true, Sources: helmSources},
			}},
		},
		{
			name:  "releases: only foreign charts",
			probe: model.ProbeReleases,
			world: world{core: []runtime.Object{releaseSecret(t, "monitoring", "prometheus", 1, "kube-prometheus-stack", "70.0.0", nil)}},
			want:  ProbeResult{ID: model.ProbeReleases, Status: StatusNotFound},
		},
		{
			name:  "releases: a corrupt payload fails the probe",
			probe: model.ProbeReleases,
			world: world{core: []runtime.Object{rawReleaseSecret(targetNamespace, targetRelease, 1, []byte("not base64!"))}},
			want:  ProbeResult{ID: model.ProbeReleases, Status: StatusFailed, Reason: Failed},
		},
	}
	return append(cases, labelProbeCases(t)...)
}

func probeByID(t *testing.T, r Result, id string) ProbeResult {
	t.Helper()
	for _, p := range r.Probes {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("probe %q missing from %+v", id, r.Probes)
	return ProbeResult{}
}

func TestScanProbes(t *testing.T) {
	for _, tc := range probeCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			clients, _, _ := tc.world.fakes()
			result := Scan(context.Background(), clients, scanOptions())
			if !result.Reachable {
				t.Fatalf("unreachable: %s", result.Reason)
			}
			if got := probeByID(t, result, tc.probe); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("probe %s\n got %+v\nwant %+v", tc.probe, got, tc.want)
			}
		})
	}
}

func TestAttributes(t *testing.T) {
	tests := []struct {
		name   string
		issuer []string
		want   []string
	}{
		{"none", nil, []string{}},
		{"one", []string{"letsencrypt"}, []string{"letsencrypt"}},
		{"two", []string{"a", "b"}, []string{"a", "b"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := ProbeResult{ID: model.ProbeCertManager, Items: []Finding{controllerFinding, {Kind: KindIssuer, Name: "ns-only"}}}
			for _, name := range tc.issuer {
				p.Items = append(p.Items, Finding{Kind: KindClusterIssuer, Name: name})
			}
			want := map[string][]string{model.AttrClusterIssuer: tc.want}
			if got := p.Attributes(); !reflect.DeepEqual(got, want) {
				t.Errorf("Attributes = %v, want %v", got, want)
			}
		})
	}
	if got := (ProbeResult{ID: model.ProbeIngressClasses}).Attributes(); len(got) != 0 {
		t.Errorf("a detect-only probe offers attributes %v", got)
	}
}

func TestScanImplementsEveryDetectProbe(t *testing.T) {
	var ids []string
	for _, p := range probes {
		ids = append(ids, p.id)
	}
	slices.Sort(ids)
	if want := slices.Sorted(maps.Keys(model.DetectProbes)); !slices.Equal(ids, want) {
		t.Errorf("probes %v, model.DetectProbes %v", ids, want)
	}
}

func TestOwnRelease(t *testing.T) {
	controllersOf := map[string]func(map[string]string) *appsv1.Deployment{
		model.ProbeCertManager:      certManagerController,
		model.ProbePostgresOperator: postgresController,
		model.ProbeMongoOperator:    mongoController,
		model.ProbeOTel:             otelController,
	}
	served := map[string][]string{
		certManagerGroupVersion:           {clusterIssuersResource},
		postgresGroupVersion:              {postgresResource},
		mongoGroupVersion:                 {mongoResource},
		otelGroupVersions[1].groupVersion: {"instrumentations"},
	}
	annotations := []struct {
		name        string
		annotations map[string]string
		want        bool
	}{
		{"target release", owned(targetRelease, targetNamespace), true},
		{"same name, other namespace", owned(targetRelease, "elsewhere"), false},
		{"other release", owned("infra", targetNamespace), false},
		{"no annotation", nil, false},
	}
	// Every controller carries the annotations it was seen with, own or not.
	for id, controller := range controllersOf {
		for _, a := range annotations {
			t.Run(id+"/"+a.name, func(t *testing.T) {
				clients, _, _ := world{served: served, core: []runtime.Object{controller(a.annotations)}}.fakes()
				p := probeByID(t, Scan(context.Background(), clients, scanOptions()), id)
				i := slices.IndexFunc(p.Items, func(f Finding) bool { return f.Kind == KindController })
				if i < 0 {
					t.Fatalf("no controller: %+v", p)
				}
				f := p.Items[i]
				if got := f.OwnRelease; got != a.want {
					t.Errorf("OwnRelease = %v, want %v", got, a.want)
				}
				if f.ReleaseName != a.annotations[releaseNameAnnotation] || f.ReleaseNamespace != a.annotations[releaseNamespaceAnnotation] {
					t.Errorf("release annotations = %q/%q, want %v", f.ReleaseNamespace, f.ReleaseName, a.annotations)
				}
			})
		}
	}
	t.Run("no target release", func(t *testing.T) {
		clients, _, _ := world{served: served, core: []runtime.Object{certManagerController(owned("", ""))}}.fakes()
		p := probeByID(t, Scan(context.Background(), clients, ScanOptions{}), model.ProbeCertManager)
		if p.Items[0].OwnRelease {
			t.Error("an empty target release owns an unannotated controller")
		}
	})
}

func TestScanWithSecretsDenied(t *testing.T) {
	w := world{
		served: certManagerServed,
		core:   []runtime.Object{certManagerController(nil), ingressClass("nginx", "k8s.io/ingress-nginx", true)},
		react: func(c *fake.Clientset) {
			c.PrependReactor("list", "secrets", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "", fmt.Errorf("denied"))
			})
		},
		// The releases probe is denied only when its labels lists are refused too.
		reactMetadata: func(c *metadatafake.FakeMetadataClient) {
			c.PrependReactor("list", "*", func(a k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, apierrors.NewForbidden(a.GetResource().GroupResource(), "", fmt.Errorf("denied"))
			})
		},
	}
	clients, _, _ := w.fakes()
	var reported []string
	result := Scan(context.Background(), clients, ScanOptions{ReleaseCharts: releaseCharts, OnProbe: func(p ProbeResult) {
		reported = append(reported, p.ID)
	}})
	if !result.Reachable || len(result.Probes) != len(probes) {
		t.Fatalf("result %+v", result)
	}
	want := map[string]Status{
		model.ProbeCertManager: StatusFound, model.ProbePostgresOperator: StatusNotFound, model.ProbeMongoOperator: StatusNotFound,
		model.ProbeIngressClasses: StatusFound, model.ProbeStorageClasses: StatusNotFound, model.ProbeOTel: StatusNotFound,
		model.ProbeReleases: StatusDenied,
	}
	for _, p := range result.Probes {
		if p.Status != want[p.ID] {
			t.Errorf("%s: status %s, want %s", p.ID, p.Status, want[p.ID])
		}
	}
	if !slices.IsSortedFunc(result.Probes, func(a, b ProbeResult) int { return cmp.Compare(a.ID, b.ID) }) {
		t.Errorf("probes not sorted by id: %+v", result.Probes)
	}
	slices.Sort(reported)
	if len(reported) != len(probes) || len(slices.Compact(reported)) != len(probes) {
		t.Errorf("OnProbe saw %v, want each probe once", reported)
	}
}

func TestReleasesArePaged(t *testing.T) {
	const pageSize = 2
	secrets := []*corev1.Secret{
		releaseSecret(t, targetNamespace, targetRelease, 1, dscChart, "10.15.0", nil),
		releaseSecret(t, "x", "foreign", 1, "nginx", "1.0.0", nil),
		releaseSecret(t, targetNamespace, targetRelease, 2, dscChart, "10.16.0", nil),
		releaseSecret(t, "trust", "ta", 5, taChart, "1.3.6", nil),
		releaseSecret(t, "trust", "ta", 4, taChart, "1.3.5", nil),
	}
	var calls []metav1.ListOptions
	w := world{react: func(c *fake.Clientset) {
		c.PrependReactor("list", "secrets", func(a k8stesting.Action) (bool, runtime.Object, error) {
			opts := a.(k8stesting.ListActionImpl).ListOptions
			calls = append(calls, opts)
			start := 0
			if opts.Continue != "" {
				start, _ = strconv.Atoi(opts.Continue)
			}
			end := min(start+int(opts.Limit), len(secrets))
			list := &corev1.SecretList{}
			for _, s := range secrets[start:end] {
				list.Items = append(list.Items, *s)
			}
			if end < len(secrets) {
				list.Continue = strconv.Itoa(end)
			}
			return true, list, nil
		})
	}}
	clients, _, _ := w.fakes()
	p := probeByID(t, Scan(context.Background(), clients, ScanOptions{ReleaseCharts: releaseCharts, ReleasePageSize: pageSize}), model.ProbeReleases)
	want := []Finding{
		{Kind: KindRelease, Name: targetRelease, Namespace: targetNamespace, Version: "10.16.0", Detail: dscChart, State: "deployed",
			Revision: 2, PostgresCluster: true, Sources: helmSources},
		{Kind: KindRelease, Name: "ta", Namespace: "trust", Version: "1.3.6", Detail: taChart, State: "deployed", Revision: 5,
			PostgresCluster: true, Sources: helmSources},
	}
	if p.Status != StatusFound || !reflect.DeepEqual(p.Items, want) {
		t.Errorf("releases %+v, want %+v", p, want)
	}
	if len(calls) != 3 {
		t.Fatalf("%d list calls, want 3", len(calls))
	}
	for i, c := range calls {
		if c.Limit != pageSize || c.LabelSelector != releaseSelector {
			t.Errorf("call %d: limit %d selector %q", i, c.Limit, c.LabelSelector)
		}
	}
	if calls[0].Continue != "" || calls[1].Continue != "2" || calls[2].Continue != "4" {
		t.Errorf("continue tokens not followed: %+v", calls)
	}
}

// nested builds the values map that sets path to v.
func nested(path []string, v any) map[string]any {
	for i := len(path) - 1; i >= 0; i-- {
		v = map[string]any{path[i]: v}
	}
	return v.(map[string]any)
}

func TestReleasePostgresCluster(t *testing.T) {
	connectorKey := PostgresClusterKeys[dscChart]
	taKey := PostgresClusterKeys[taChart]
	tests := []struct {
		name   string
		chart  string
		values map[string]any
		want   bool
	}{
		{"connector, key unset", dscChart, nil, true},
		{"connector, other values only", dscChart, map[string]any{"keycloak": map[string]any{"enabled": false}}, true},
		{"connector, false", dscChart, nested(connectorKey, false), false},
		{"connector, true", dscChart, nested(connectorKey, true), true},
		{"connector, a string", dscChart, nested(connectorKey, "false"), true},
		{"connector, null", dscChart, nested(connectorKey, nil), true},
		{"connector, a string on the way", dscChart, map[string]any{connectorKey[0]: "odd"}, true},
		{"connector, the Trust Anchor's key", dscChart, nested(taKey, false), true},
		{"Trust Anchor, key unset", taChart, nil, true},
		{"Trust Anchor, false", taChart, nested(taKey, false), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clients, _, _ := world{core: []runtime.Object{releaseSecret(t, "ns", "rel", 1, tc.chart, "1.0.0", tc.values)}}.fakes()
			p := probeByID(t, Scan(context.Background(), clients, scanOptions()), model.ProbeReleases)
			if p.Status != StatusFound || len(p.Items) != 1 {
				t.Fatalf("probe = %+v, want one found release", p)
			}
			if got := p.Items[0].PostgresCluster; got != tc.want {
				t.Errorf("PostgresCluster = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestReleaseWrapper covers a bundle chart pulled in as a direct, possibly aliased, dependency of a wrapper chart.
func TestReleaseWrapper(t *testing.T) {
	const (
		wrapperChart = "my-wrapper"
		wrapper      = "wrap"
		alias        = "dsc"
		dscVersion   = "10.16.0"
		taVersion    = "1.3.6"
	)
	connectorKey := PostgresClusterKeys[dscChart]
	aliased := chartDep{name: dscChart, alias: alias, version: dscVersion, locked: dscVersion}
	wrapSecret := func(revision int, values map[string]any, deps ...chartDep) *corev1.Secret {
		return releaseSecret(t, targetNamespace, wrapper, revision, wrapperChart, "0.1.0", values, deps...)
	}
	found := func(chart, version string, revision int, postgres bool) Finding {
		return Finding{Kind: KindRelease, Name: wrapper, Namespace: targetNamespace, Version: version, Detail: chart,
			State: "deployed", Revision: revision, PostgresCluster: postgres, Sources: helmSources}
	}
	tests := []struct {
		name    string
		secrets []runtime.Object
		want    []Finding
	}{
		{"aliased, locked", []runtime.Object{wrapSecret(1, nil, aliased)},
			[]Finding{found(dscChart, dscVersion, 1, true)}},
		{"lock wins over the constraint", []runtime.Object{wrapSecret(1, nil, chartDep{name: dscChart, alias: alias, version: "^10.0.0", locked: dscVersion})},
			[]Finding{found(dscChart, dscVersion, 1, true)}},
		{"aliased, exact version, no lock", []runtime.Object{wrapSecret(1, nil, chartDep{name: dscChart, alias: alias, version: dscVersion})},
			[]Finding{found(dscChart, dscVersion, 1, true)}},
		{"aliased, range, no lock", []runtime.Object{wrapSecret(1, nil, chartDep{name: dscChart, alias: alias, version: "~10.16.0"})},
			[]Finding{found(dscChart, "", 1, true)}},
		{"postgres off below the alias", []runtime.Object{wrapSecret(1, map[string]any{alias: nested(connectorKey, false)}, aliased)},
			[]Finding{found(dscChart, dscVersion, 1, false)}},
		{"postgres off below the chart name, no alias", []runtime.Object{wrapSecret(1, map[string]any{dscChart: nested(connectorKey, false)},
			chartDep{name: dscChart, version: dscVersion})},
			[]Finding{found(dscChart, dscVersion, 1, false)}},
		{"postgres off at the wrapper's root is not the connector's", []runtime.Object{wrapSecret(1, nested(connectorKey, false), aliased)},
			[]Finding{found(dscChart, dscVersion, 1, true)}},
		{"a string at the alias", []runtime.Object{wrapSecret(1, map[string]any{alias: "odd"}, aliased)},
			[]Finding{found(dscChart, dscVersion, 1, true)}},
		{"unrelated dependency", []runtime.Object{wrapSecret(1, nil, chartDep{name: "postgresql", version: "16.0.0", locked: "16.0.0"})}, nil},
		{"both bundle charts", []runtime.Object{wrapSecret(1, nil, aliased, chartDep{name: taChart, alias: "ta", version: taVersion, locked: taVersion})},
			[]Finding{found(dscChart, dscVersion, 1, true), found(taChart, taVersion, 1, true)}},
		{"the first declaration of a bundle chart gives the version", []runtime.Object{wrapSecret(1, nil,
			aliased, chartDep{name: dscChart, alias: "second", version: "10.15.0"})},
			[]Finding{found(dscChart, dscVersion, 1, true)}},
		{"postgres off in the second declaration, on in the first", []runtime.Object{wrapSecret(1, map[string]any{"second": nested(connectorKey, false)},
			aliased, chartDep{name: dscChart, alias: "second", version: "10.15.0"})},
			[]Finding{found(dscChart, dscVersion, 1, true)}},
		{"postgres off in the first declaration, on in the second", []runtime.Object{wrapSecret(1, map[string]any{alias: nested(connectorKey, false)},
			aliased, chartDep{name: dscChart, alias: "second", version: "10.15.0"})},
			[]Finding{found(dscChart, dscVersion, 1, true)}},
		{"postgres off in every declaration", []runtime.Object{wrapSecret(1, map[string]any{alias: nested(connectorKey, false), "second": nested(connectorKey, false)},
			aliased, chartDep{name: dscChart, alias: "second", version: "10.15.0"})},
			[]Finding{found(dscChart, dscVersion, 1, false)}},
		{"a bundle chart at the top level ignores its dependencies", []runtime.Object{
			releaseSecret(t, targetNamespace, targetRelease, 1, dscChart, dscVersion, nil, chartDep{name: taChart, version: taVersion})},
			[]Finding{{Kind: KindRelease, Name: targetRelease, Namespace: targetNamespace, Version: dscVersion, Detail: dscChart,
				State: "deployed", Revision: 1, OwnRelease: true, PostgresCluster: true, Sources: helmSources}}},
		{"superseded wrapper revisions are skipped", []runtime.Object{
			wrapSecret(2, nil, aliased), wrapSecret(1, nil, chartDep{name: dscChart, alias: alias, version: "10.15.0", locked: "10.15.0"})},
			[]Finding{found(dscChart, dscVersion, 2, true)}},
		{"the latest wrapper revision dropped the connector", []runtime.Object{
			wrapSecret(1, nil, aliased), wrapSecret(2, nil, chartDep{name: "postgresql", version: "16.0.0"})}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clients, _, _ := world{core: tc.secrets}.fakes()
			p := probeByID(t, Scan(context.Background(), clients, scanOptions()), model.ProbeReleases)
			wantStatus := StatusFound
			if tc.want == nil {
				wantStatus = StatusNotFound
			}
			if p.Status != wantStatus || !reflect.DeepEqual(p.Items, tc.want) {
				t.Errorf("releases %+v, want %s %+v", p, wantStatus, tc.want)
			}
		})
	}
}

// TestReleaseConfigAccessorsMatchKeys keeps the typed releaseConfig branches in sync with PostgresClusterKeys.
func TestReleaseConfigAccessorsMatchKeys(t *testing.T) {
	if got, want := slices.Sorted(maps.Keys(releaseConfigAccessors)), slices.Sorted(maps.Keys(PostgresClusterKeys)); !slices.Equal(got, want) {
		t.Fatalf("accessors for %v, keys for %v", got, want)
	}
	for chart, path := range PostgresClusterKeys {
		t.Run(chart, func(t *testing.T) {
			payload, err := json.Marshal(map[string]any{"config": nested(path, false)})
			if err != nil {
				t.Fatal(err)
			}
			meta, err := decodeRelease([]byte(base64.StdEncoding.EncodeToString(payload)), maxReleasePayloadBytes)
			if err != nil {
				t.Fatal(err)
			}
			if got := releaseConfigAccessors[chart](releaseConfigAt(meta.Config, "")); !got.set || got.value {
				t.Errorf("accessor reads %+v at %v, want a set false", got, path)
			}
		})
	}
}

func TestDecodeRelease(t *testing.T) {
	const testPayloadCap = 1 << 10
	plain := []byte(base64.StdEncoding.EncodeToString([]byte(`{"name":"a","version":7,"chart":{"metadata":{"name":"c"}}}`)))
	var huge bytes.Buffer
	gz := gzip.NewWriter(&huge)
	_, _ = gz.Write([]byte(`{"name":"`))
	_, _ = gz.Write(bytes.Repeat([]byte("x"), testPayloadCap))
	_, _ = gz.Write([]byte(`"}`))
	_ = gz.Close()
	tests := []struct {
		name    string
		data    []byte
		want    string
		wantErr error
	}{
		{"uncompressed", plain, "a", nil},
		{"not base64", []byte("%%%"), "", errReleaseCorrupt},
		{"not json", []byte(base64.StdEncoding.EncodeToString([]byte("nope"))), "", errReleaseCorrupt},
		{"broken gzip", []byte(base64.StdEncoding.EncodeToString(append(slices.Clone(gzipMagic), 0, 1, 2))), "", errReleaseCorrupt},
		{"over the cap", []byte(base64.StdEncoding.EncodeToString(huge.Bytes())), "", errReleaseTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			meta, err := decodeRelease(tc.data, testPayloadCap)
			if err != tc.wantErr || meta.Name != tc.want {
				t.Errorf("decodeRelease = %q, %v; want %q, %v", meta.Name, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestImageReference(t *testing.T) {
	tests := []struct{ image, repo, tag string }{
		{"ghcr.io/zalando/postgres-operator:v1.15.1", "ghcr.io/zalando/postgres-operator", "v1.15.1"},
		{"localhost:5000/op", "localhost:5000/op", ""},
		{"localhost:5000/op:1.0@sha256:abc", "localhost:5000/op", "1.0"},
		{"op", "op", ""},
	}
	for _, tc := range tests {
		if repo, tag := imageRepository(tc.image), imageTag(tc.image); repo != tc.repo || tag != tc.tag {
			t.Errorf("%s: repo %q tag %q, want %q %q", tc.image, repo, tag, tc.repo, tc.tag)
		}
	}
}

func TestScanUnreachable(t *testing.T) {
	w := world{react: func(c *fake.Clientset) {
		c.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, &net.OpError{Op: "dial", Net: "tcp", Err: fmt.Errorf("connection refused")}
		})
	}}
	clients, core, dyn := w.fakes()
	var calls atomic.Int32
	result := Scan(context.Background(), clients, ScanOptions{OnProbe: func(ProbeResult) { calls.Add(1) }})
	if result.Reachable || result.Reason != Unreachable || len(result.Probes) != 0 {
		t.Errorf("result %+v", result)
	}
	if calls.Load() != 0 {
		t.Errorf("OnProbe called %d times", calls.Load())
	}
	if n := len(core.Actions()); n != 1 {
		t.Errorf("%d core actions, want only the version check", n)
	}
	if n := len(dyn.Actions()); n != 0 {
		t.Errorf("%d dynamic actions, want none", n)
	}
}

func TestScanTimeoutHonouredByProbe(t *testing.T) {
	clients, _, _ := world{core: []runtime.Object{ingressClass("nginx", "k8s.io/ingress-nginx", true)}}.fakes()
	set := slices.Clone(probes)
	for i := range set {
		if set[i].id == model.ProbeOTel {
			set[i].run = func(ctx context.Context, _ Clients, _ ScanOptions) ProbeResult {
				<-ctx.Done()
				return failure(ctx.Err())
			}
		}
	}
	result := scanWith(context.Background(), clients, ScanOptions{ScanTimeout: shortTimeout}, set)
	for _, p := range result.Probes {
		want := StatusNotFound
		switch p.ID {
		case model.ProbeOTel:
			if p.Status != StatusFailed || p.Reason != Timeout {
				t.Errorf("blocked probe: %+v", p)
			}
			continue
		case model.ProbeIngressClasses:
			want = StatusFound
		}
		if p.Status != want {
			t.Errorf("%s: %s, want %s", p.ID, p.Status, want)
		}
	}
}

// blockingDiscovery blocks one call until release closes and ignores every context. Embedding the
// interface, not the fake, hides the fake's context-aware methods, as an old client would.
type blockingDiscovery struct {
	discovery.DiscoveryInterface
	groupVersion string
	version      bool
	release      chan struct{}
	// returned closes once the blocked call has returned.
	returned chan struct{}
	once     sync.Once
}

func (b *blockingDiscovery) block() {
	<-b.release
	b.once.Do(func() { close(b.returned) })
}

func (b *blockingDiscovery) ServerVersion() (*version.Info, error) {
	if b.version {
		b.block()
	}
	return b.DiscoveryInterface.ServerVersion()
}

func (b *blockingDiscovery) ServerResourcesForGroupVersion(gv string) (*metav1.APIResourceList, error) {
	if gv == b.groupVersion {
		b.block()
	}
	return b.DiscoveryInterface.ServerResourcesForGroupVersion(gv)
}

func TestScanDeadlineBindsCallsIgnoringContext(t *testing.T) {
	tests := []struct {
		name         string
		groupVersion string
		version      bool
	}{
		{name: "probe", groupVersion: otelGroupVersions[0].groupVersion},
		{name: "reachability", version: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clients, _, _ := world{served: map[string][]string{"opentelemetry.io/v1alpha1": {"instrumentations"}}}.fakes()
			blocking := &blockingDiscovery{
				DiscoveryInterface: clients.Discovery, groupVersion: tc.groupVersion, version: tc.version,
				release: make(chan struct{}), returned: make(chan struct{}),
			}
			clients.Discovery = blocking
			var calls atomic.Int32
			opts := ScanOptions{ReachTimeout: shortTimeout, ScanTimeout: shortTimeout, OnProbe: func(ProbeResult) { calls.Add(1) }}

			start := time.Now()
			result := Scan(context.Background(), clients, opts)
			if took := time.Since(start); took > shortTimeout+scanMargin {
				t.Errorf("Scan took %s", took)
			}
			afterScan := calls.Load()
			close(blocking.release)
			<-blocking.returned

			if tc.version {
				if result.Reachable || result.Reason != Timeout || afterScan != 0 {
					t.Errorf("result %+v, %d OnProbe calls", result, afterScan)
				}
			} else {
				otel := probeByID(t, result, model.ProbeOTel)
				if otel.Status != StatusFailed || otel.Reason != Timeout {
					t.Errorf("blocked probe: %+v", otel)
				}
				if probeByID(t, result, model.ProbeIngressClasses).Status != StatusNotFound {
					t.Errorf("other probes did not report: %+v", result.Probes)
				}
				if int(afterScan) != len(probes) {
					t.Errorf("%d OnProbe calls before return, want %d", afterScan, len(probes))
				}
			}
			// The abandoned probe now finishes; its result must not reach OnProbe.
			time.Sleep(shortTimeout)
			if late := calls.Load(); late != afterScan {
				t.Errorf("OnProbe called %d times after Scan returned", late-afterScan)
			}
		})
	}
}

// TestControllerAnnotations pins the annotation tests ownership judges controllers by.
func TestControllerAnnotations(t *testing.T) {
	const ns, rel = "operators", "operators"
	tests := []struct {
		name          string
		f             Finding
		of, annotated bool
	}{
		{"own", Finding{Kind: KindController, ReleaseName: rel, ReleaseNamespace: ns}, true, true},
		{"other release", Finding{Kind: KindController, ReleaseName: "provider", ReleaseNamespace: ns}, false, true},
		{"other namespace", Finding{Kind: KindController, ReleaseName: rel, ReleaseNamespace: "provider"}, false, true},
		{"unannotated", Finding{Kind: KindController}, false, false},
		{"release, not a controller", Finding{Kind: KindRelease, ReleaseName: rel, ReleaseNamespace: ns}, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.f.IsControllerOf(ns, rel); got != tc.of {
				t.Errorf("IsControllerOf = %v, want %v", got, tc.of)
			}
			if got := tc.f.HasReleaseAnnotations(); got != tc.annotated {
				t.Errorf("HasReleaseAnnotations = %v, want %v", got, tc.annotated)
			}
		})
	}
	if (Finding{Kind: KindController}).IsControllerOf("", "") {
		t.Error("an empty release owns an unannotated controller")
	}
}
