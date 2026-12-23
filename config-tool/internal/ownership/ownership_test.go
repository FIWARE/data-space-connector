package ownership

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	shippedVersion = "10.16.0"
	// shippedTAVersion is the trust-anchor bundle.
	shippedTAVersion = "1.3.6"
	certManager      = "certManager"
	postgres         = "postgres"
	mongo            = "mongo"
	otelOperator     = "otelOperator"
	connector        = cluster.ChartConnector
	trustAnchor      = cluster.ChartTrustAnchor
	provider         = "provider"
	consumer         = "consumer"
	operators        = "operators"
	deployed         = "deployed"
	// deploymentsResource is how a probe names the Deployments it could not list.
	deploymentsResource = "deployments.apps"
)

// operatorProbes are the probes of the four cluster-wide dependencies of the shipped bundle.
var operatorProbes = map[string]string{
	certManager:  model.ProbeCertManager,
	postgres:     model.ProbePostgresOperator,
	mongo:        model.ProbeMongoOperator,
	otelOperator: model.ProbeOTel,
}

func shipped(t *testing.T) model.Bundle {
	t.Helper()
	return shippedOf(t, connector, shippedVersion)
}

func shippedOf(t *testing.T, chart, version string) model.Bundle {
	t.Helper()
	all, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(b model.Bundle) bool { return b.Chart == chart && b.Version == version })
	if i < 0 {
		t.Fatalf("no bundle %s %s", chart, version)
	}
	return all[i]
}

func target(namespace, release, chart string) profile.Target {
	return profile.Target{Type: profile.TargetCluster, Namespace: namespace, ReleaseName: release, Chart: chart}
}

func scanOf(probes ...cluster.ProbeResult) *cluster.Result {
	return &cluster.Result{Reachable: true, Probes: probes}
}

func releaseProbe(items ...cluster.Finding) cluster.ProbeResult {
	return cluster.ProbeResult{ID: model.ProbeReleases, Status: cluster.StatusFound, Items: items}
}

func rel(namespace, name, chart string) cluster.Finding {
	return cluster.Finding{Kind: cluster.KindRelease, Name: name, Namespace: namespace, Detail: chart, State: deployed,
		PostgresCluster: true}
}

func withoutPostgres(f cluster.Finding) cluster.Finding {
	f.PostgresCluster = false
	return f
}

// controller is a controller annotated with releaseNamespace/releaseName, unannotated when releaseName is empty.
func controller(releaseNamespace, releaseName string, own bool) cluster.Finding {
	return cluster.Finding{Kind: cluster.KindController, Name: "controller", Namespace: releaseNamespace,
		ReleaseName: releaseName, ReleaseNamespace: releaseNamespace, OwnRelease: own}
}

func probe(dep string, status cluster.Status, items ...cluster.Finding) cluster.ProbeResult {
	return cluster.ProbeResult{ID: operatorProbes[dep], Status: status, Items: items}
}

// eachOperator returns the probe of every cluster-wide dependency with status and items.
func eachOperator(status cluster.Status, items ...cluster.Finding) []cluster.ProbeResult {
	var out []cluster.ProbeResult
	for _, dep := range slices.Sorted(maps.Keys(operatorProbes)) {
		out = append(out, probe(dep, status, items...))
	}
	return out
}

type judged struct {
	reasons  []Reason
	verified bool
}

// all returns the same judgement for every cluster-wide dependency.
func all(j judged) map[string]judged {
	return map[string]judged{certManager: j, postgres: j, mongo: j, otelOperator: j}
}

func TestRefusals(t *testing.T) {
	b := shipped(t)
	providerTarget := target(provider, provider, connector)
	operatorsTarget := target(operators, operators, connector)
	declared := providerTarget
	declared.SharedCluster = true
	fileDeclared := declared
	fileDeclared.Type = profile.TargetFile
	other := rel(operators, operators, connector)
	own := rel(provider, provider, connector)
	own.OwnRelease = true
	unannotated := controller("cert-manager", "", false)
	byOperators := controller(operators, operators, false)
	ownController := controller(provider, provider, true)
	k3sOwnController := controller(operators, operators, true)
	unverified := func(r ...Reason) judged { return judged{reasons: r} }
	verified := func(r ...Reason) judged { return judged{reasons: r, verified: true} }
	tests := []struct {
		name   string
		target profile.Target
		scan   *cluster.Result
		want   map[string]judged
	}{
		{"no scan", providerTarget, nil, nil},
		{"unreachable", providerTarget, &cluster.Result{Probes: []cluster.ProbeResult{releaseProbe(other)}}, nil},
		{"releases denied", providerTarget, scanOf(slices.Concat(
			[]cluster.ProbeResult{{ID: model.ProbeReleases, Status: cluster.StatusDenied}},
			eachOperator(cluster.StatusNotFound))...), nil},
		{"own release only", providerTarget, scanOf(releaseProbe(own)), nil},
		{"other connector release, no CRDs", providerTarget,
			scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(own, other))...),
			all(verified(ReasonOtherRelease))},
		{"Trust Anchor release, operators not reported", providerTarget,
			scanOf(releaseProbe(rel("trust-anchor", "trust-anchor", trustAnchor))), all(unverified(ReasonOtherRelease))},
		{"uninstalled release ignored", providerTarget, scanOf(releaseProbe(cluster.Finding{
			Kind: cluster.KindRelease, Name: consumer, Namespace: consumer, Detail: connector, State: statusUninstalled})), nil},
		{"connector applied without Helm (Argo CD), no CRDs", providerTarget,
			scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(labelled(other)))...),
			all(verified(ReasonOtherRelease))},
		{"Trust Anchor applied without Helm, operators not reported", providerTarget,
			scanOf(releaseProbe(labelled(rel("trust-anchor", "trust-anchor", trustAnchor)))), all(unverified(ReasonOtherRelease))},
		{"connector aliased under a Helm wrapper, no CRDs", providerTarget,
			scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(helmFound(other)))...),
			all(verified(ReasonOtherRelease))},
		{"uninstalled release whose objects are still applied", providerTarget,
			scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(bothWays(uninstalled(consumer, consumer, connector))))...),
			all(verified(ReasonOtherRelease))},
		{"controller of another release", providerTarget,
			scanOf(releaseProbe(), probe(certManager, cluster.StatusFound, byOperators)),
			map[string]judged{certManager: verified(ReasonForeignController)}},
		{"unannotated controller", providerTarget,
			scanOf(releaseProbe(), probe(certManager, cluster.StatusFound, unannotated)),
			map[string]judged{certManager: unverified(ReasonForeignController)}},
		{"unannotated controller and another release", providerTarget,
			scanOf(releaseProbe(other), probe(certManager, cluster.StatusFound, unannotated)),
			with(all(unverified(ReasonOtherRelease)), certManager, unverified(ReasonOtherRelease, ReasonForeignController))},
		{"controller of another release beside an unannotated one", providerTarget,
			scanOf(releaseProbe(), probe(certManager, cluster.StatusFound, byOperators, unannotated)),
			map[string]judged{certManager: unverified(ReasonForeignController)}},
		{"own controller and another release", providerTarget,
			scanOf(releaseProbe(own, other), probe(certManager, cluster.StatusFound, ownController)),
			map[string]judged{postgres: unverified(ReasonOtherRelease), mongo: unverified(ReasonOtherRelease),
				otelOperator: unverified(ReasonOtherRelease)}},
		{"CRD served, no controller matched", providerTarget,
			scanOf(append(eachOperator(cluster.StatusFound), releaseProbe(other))...), all(unverified(ReasonOtherRelease))},
		{"Deployment list denied, own and other release", providerTarget,
			denyDeployments(scanOf(append(eachOperator(cluster.StatusFound), releaseProbe(own, other))...)),
			all(unverified(ReasonOtherRelease))},
		{"dependency probe failed", providerTarget,
			scanOf(append(eachOperator(cluster.StatusFailed), releaseProbe(other))...), all(unverified(ReasonOtherRelease))},
		{"declared without scan", declared, nil, all(unverified(ReasonDeclared))},
		{"declared on a File target", fileDeclared, nil, all(unverified(ReasonDeclared))},
		{"declared, CRDs not served", declared, scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe())...),
			all(verified(ReasonDeclared))},
		{"lookup without names judged against a typed target", providerTarget,
			scanOf(releaseProbe(rel(provider, provider, connector), other)), all(unverified(ReasonOtherRelease))},
		{"k3s Helm path, provider", providerTarget, scanOf(append(eachOperator(cluster.StatusFound, byOperators),
			releaseProbe(other, own))...), all(verified(ReasonOtherRelease, ReasonForeignController))},
		{"k3s Helm path, operators", operatorsTarget, scanOf(append(eachOperator(cluster.StatusFound, k3sOwnController),
			releaseProbe(rel(operators, operators, connector), rel(provider, provider, connector),
				rel(consumer, consumer, connector), rel("trust-anchor", "trust-anchor", trustAnchor)))...), nil},
		{"k3s template path, provider", providerTarget,
			scanOf(append(eachOperator(cluster.StatusFound, unannotated), releaseProbe())...),
			all(unverified(ReasonForeignController))},
		{"k3s template path, operators", operatorsTarget,
			scanOf(append(eachOperator(cluster.StatusFound, unannotated), releaseProbe())...),
			all(unverified(ReasonForeignController))},
		{"lookup without names, controllers annotated with the typed target", operatorsTarget,
			scanOf(append(eachOperator(cluster.StatusFound, byOperators),
				releaseProbe(rel(operators, operators, connector), rel(provider, provider, connector)))...), nil},
		{"scan taken for another target, its own controller is foreign now", target(consumer, consumer, connector),
			scanOf(append(eachOperator(cluster.StatusFound, ownController), releaseProbe(own))...),
			all(verified(ReasonOtherRelease, ReasonForeignController))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := map[string]judged{}
			for dep, r := range Refusals(b, profile.Profile{Target: tc.target}, tc.scan) {
				if dep != r.Dependency {
					t.Errorf("refusal keyed %s names %s", dep, r.Dependency)
				}
				got[dep] = judged{reasons: r.Reasons, verified: r.Verified}
			}
			want := tc.want
			if want == nil {
				want = map[string]judged{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Refusals = %+v, want %+v", got, want)
			}
		})
	}
}

// TestTrustAnchorRefusals pins that another connector or Trust Anchor in the cluster refuses the trust anchor's bundled
// PostgreSQL operator; cert-manager has no bundled mode to refuse.
func TestTrustAnchorRefusals(t *testing.T) {
	b := shippedOf(t, trustAnchor, shippedTAVersion)
	taTarget := target(trustAnchor, trustAnchor, trustAnchor)
	own := rel(trustAnchor, trustAnchor, trustAnchor)
	own.OwnRelease = true
	tests := []struct {
		name string
		scan *cluster.Result
		want map[string]judged
	}{
		{"no scan", nil, map[string]judged{}},
		{"own release only", scanOf(releaseProbe(own)), map[string]judged{}},
		{"another connector", scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(own, rel(provider, provider, connector)))...),
			map[string]judged{postgres: {reasons: []Reason{ReasonOtherRelease}, verified: true}}},
		{"another Trust Anchor", scanOf(append(eachOperator(cluster.StatusNotFound), releaseProbe(own, rel("ta-2", trustAnchor, trustAnchor)))...),
			map[string]judged{postgres: {reasons: []Reason{ReasonOtherRelease}, verified: true}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := map[string]judged{}
			for dep, r := range Refusals(b, profile.Profile{Target: taTarget}, tc.scan) {
				got[dep] = judged{reasons: r.Reasons, verified: r.Verified}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Refusals = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// with returns m with dep set to j.
func with(m map[string]judged, dep string, j judged) map[string]judged {
	out := maps.Clone(m)
	out[dep] = j
	return out
}

// denyDeployments marks every found operator probe as unable to list the controller Deployments.
func denyDeployments(s *cluster.Result) *cluster.Result {
	for i, p := range s.Probes {
		if p.ID != model.ProbeReleases && p.Status == cluster.StatusFound {
			s.Probes[i].Denied = []string{deploymentsResource}
		}
	}
	return s
}

// valuesWith builds the chart values of a tree of leaves over the loaded file src ("" for none).
func valuesWith(t *testing.T, leaves []render.Leaf, src string) render.Values {
	t.Helper()
	var res *load.Result
	if src != "" {
		doc, err := roundtrip.Parse([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		res = &load.Result{Doc: doc}
	}
	return render.NewValues(render.Tree{Leaves: leaves}, res)
}

func keyPath(chart string) roundtrip.Path {
	var p roundtrip.Path
	for _, k := range cluster.PostgresClusterKeys[chart] {
		p = append(p, roundtrip.Key(k))
	}
	return p
}

func TestPostgresCluster(t *testing.T) {
	const loadedOff = "decentralizedIam:\n  vcAuthentication:\n    managedPostgres:\n      enabled: false\n"
	const loadedYAML11Off = "decentralizedIam:\n  vcAuthentication:\n    managedPostgres:\n      enabled: off\n"
	tests := []struct {
		name   string
		chart  string
		leaves []render.Leaf
		loaded string
		want   bool
	}{
		{"connector, key absent", connector, nil, "", true},
		{"connector, external mode", connector, []render.Leaf{{Path: keyPath(connector), Value: false}}, "", false},
		{"connector, mode unset, loaded false only", connector, nil, loadedOff, false},
		{"connector, mode unset, loaded YAML 1.1 off", connector, nil, loadedYAML11Off, false},
		{"connector, bundled, pinned over a loaded false", connector,
			[]render.Leaf{{Path: keyPath(connector), Value: true, Provenance: render.Provenance{Pinned: true}}}, loadedOff, false},
		{"Trust Anchor, key absent", trustAnchor, nil, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := PostgresCluster(tc.chart, valuesWith(t, tc.leaves, tc.loaded)); got != tc.want {
				t.Errorf("PostgresCluster = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCollisions(t *testing.T) {
	providerTarget := target(provider, provider, connector)
	consentTarget := target("trust-anchor", "consent-authority", connector)
	taTarget := target("trust-anchor", "trust-anchor", trustAnchor)
	ta := rel("trust-anchor", "trust-anchor", trustAnchor)
	consent := rel("trust-anchor", "consent-authority", connector)
	tests := []struct {
		name            string
		target          profile.Target
		postgresCluster bool
		releases        []cluster.Finding
		want            []Collision
	}{
		{"none", providerTarget, true, []cluster.Finding{rel(consumer, consumer, connector)}, nil},
		{"same release", providerTarget, true, []cluster.Finding{rel(provider, provider, connector)},
			[]Collision{CollisionSameRelease}},
		{"same names, other chart", providerTarget, true, []cluster.Finding{rel(provider, provider, trustAnchor)},
			[]Collision{CollisionOtherChart}},
		{"name taken in another namespace", providerTarget, true, []cluster.Finding{rel("elsewhere", provider, connector)},
			[]Collision{CollisionOtherNamespace}},
		{"namespace taken by the same chart", providerTarget, true, []cluster.Finding{rel(provider, "other", connector)},
			[]Collision{CollisionNamespaceTaken}},
		{"connector beside a Trust Anchor, both postgres", consentTarget, true, []cluster.Finding{ta},
			[]Collision{CollisionNamespaceTaken}},
		{"connector without postgres beside a Trust Anchor", consentTarget, false, []cluster.Finding{ta}, nil},
		{"connector beside a Trust Anchor without postgres", consentTarget, true, []cluster.Finding{withoutPostgres(ta)}, nil},
		{"Trust Anchor beside a connector with postgres", taTarget, true, []cluster.Finding{consent},
			[]Collision{CollisionNamespaceTaken}},
		{"Trust Anchor beside the k3s consent-authority", taTarget, true, []cluster.Finding{withoutPostgres(consent)}, nil},
		{"uninstalled release with the same names", providerTarget, true, []cluster.Finding{uninstalled(provider, provider, connector)},
			[]Collision{CollisionUninstalled}},
		{"uninstalled release of the other chart, same names", providerTarget, true,
			[]cluster.Finding{uninstalled(provider, provider, trustAnchor)}, []Collision{CollisionUninstalled}},
		{"uninstalled release, name elsewhere", providerTarget, true, []cluster.Finding{uninstalled("elsewhere", provider, connector)}, nil},
		{"uninstalled release in the namespace", providerTarget, true, []cluster.Finding{uninstalled(provider, "other", connector)}, nil},
		{"same names and chart, applied without Helm", providerTarget, true,
			[]cluster.Finding{labelled(rel(provider, provider, connector))}, []Collision{CollisionUnmanaged}},
		{"same names and chart, found both ways", providerTarget, true,
			[]cluster.Finding{bothWays(rel(provider, provider, connector))}, []Collision{CollisionSameRelease}},
		{"same names, other chart, applied without Helm", providerTarget, true,
			[]cluster.Finding{labelled(rel(provider, provider, trustAnchor))}, []Collision{CollisionOtherChart}},
		{"name taken elsewhere, applied without Helm", providerTarget, true,
			[]cluster.Finding{labelled(rel("elsewhere", provider, connector))}, []Collision{CollisionOtherNamespace}},
		{"uninstalled with the same names, objects still applied", providerTarget, true,
			[]cluster.Finding{bothWays(uninstalled(provider, provider, connector))}, []Collision{CollisionUninstalled}},
		{"uninstalled in the namespace, objects still applied", providerTarget, true,
			[]cluster.Finding{bothWays(uninstalled(provider, "other", connector))}, []Collision{CollisionNamespaceTaken}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got []Collision
			for _, c := range Collisions(scanOf(releaseProbe(tc.releases...)), tc.target, tc.postgresCluster) {
				got = append(got, c.Kind)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Collisions = %v, want %v", got, tc.want)
			}
		})
	}
	if got := Collisions(nil, providerTarget, true); got != nil {
		t.Errorf("Collisions without a scan = %v, want none", got)
	}
}

// TestCollisionsSecretsDenied pins that a labels-only release is not called unmanaged when the release Secrets could
// not be read: it may be a Helm release, so it collides as sameRelease and carries HelmUnread.
func TestCollisionsSecretsDenied(t *testing.T) {
	providerTarget := target(provider, provider, connector)
	tests := []struct {
		name    string
		release cluster.Finding
		want    Collision
	}{
		{"same names and chart", labelled(rel(provider, provider, connector)), CollisionSameRelease},
		{"same names, other chart", labelled(rel(provider, provider, trustAnchor)), CollisionOtherChart},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			probe := releaseProbe(tc.release)
			probe.Denied = []string{cluster.SecretsResource}
			got := Collisions(scanOf(probe), providerTarget, true)
			if len(got) != 1 || got[0].Kind != tc.want || !got[0].Release.HelmUnread {
				t.Errorf("Collisions = %+v, want one %s with HelmUnread", got, tc.want)
			}
		})
	}
}

func TestFreeTarget(t *testing.T) {
	b := shipped(t)
	long := strings.Repeat("n", profile.MaxNamespaceLength)
	longName := strings.Repeat("r", profile.MaxReleaseNameLength)
	typed := func(namespace, release string) profile.Profile {
		return profile.Profile{Target: target(namespace, release, connector)}
	}
	roled := func(role string) profile.Profile {
		return profile.Profile{Role: role, Target: target("", "", connector)}
	}
	tests := []struct {
		name            string
		profile         profile.Profile
		postgresCluster bool
		releases        []cluster.Finding
		want            Suggestion
		ok              bool
	}{
		{"free", typed(provider, provider), true, []cluster.Finding{rel(consumer, consumer, connector)}, Suggestion{}, false},
		{"namespace taken", typed(provider, "p2"), true, []cluster.Finding{rel(provider, provider, connector)},
			Suggestion{provider + "-2", "p2"}, true},
		{"-2 taken too", typed(provider, "p3"), true, []cluster.Finding{rel(provider, provider, connector),
			rel(provider+"-2", "x", connector)}, Suggestion{provider + "-3", "p3"}, true},
		{"Trust Anchor namespace, default connector", typed("trust-anchor", "consent"), true,
			[]cluster.Finding{rel("trust-anchor", "trust-anchor", trustAnchor)}, Suggestion{"trust-anchor-2", "consent"}, true},
		{"Trust Anchor namespace, external postgres", typed("trust-anchor", "consent"), false,
			[]cluster.Finding{rel("trust-anchor", "trust-anchor", trustAnchor)}, Suggestion{}, false},
		{"name taken in another namespace", typed("fresh", provider), true, []cluster.Finding{rel(provider, provider, connector)},
			Suggestion{"fresh", provider + "-2"}, true},
		{"truncated to fit", typed(long, longName), true, []cluster.Finding{rel(long, longName, connector)},
			Suggestion{long[:profile.MaxNamespaceLength-2] + "-2", longName[:profile.MaxReleaseNameLength-2] + "-2"}, true},
		{"same release", typed(provider, provider), true, []cluster.Finding{rel(provider, provider, connector)},
			Suggestion{provider + "-2", provider + "-2"}, true},
		{"seeded from the role", roled(model.RoleProvider), true, []cluster.Finding{rel(consumer, consumer, connector)},
			Suggestion{provider, provider}, true},
		{"seeded from the role, taken", roled(model.RoleProvider), true, []cluster.Finding{rel(provider, provider, connector)},
			Suggestion{provider + "-2", provider + "-2"}, true},
		{"custom role seeded from the chart", roled(model.RoleCustom), true, nil, Suggestion{connector, connector}, true},
		{"no role seeded from the chart", roled(""), true, nil, Suggestion{connector, connector}, true},
		{"uninstalled release holds its name", typed(provider, provider), true,
			[]cluster.Finding{uninstalled(provider, provider, connector)}, Suggestion{provider, provider + "-2"}, true},
		{"applied without Helm takes its namespace and name", typed(provider, provider), true,
			[]cluster.Finding{labelled(rel(provider, provider, connector))}, Suggestion{provider + "-2", provider + "-2"}, true},
		{"uninstalled but still applied takes its namespace", typed(provider, "p2"), true,
			[]cluster.Finding{bothWays(uninstalled(provider, "other", connector))}, Suggestion{provider + "-2", "p2"}, true},
		{"uninstalled release frees name elsewhere and namespace", typed(provider, provider), true,
			[]cluster.Finding{uninstalled("elsewhere", provider, connector), uninstalled(provider, "other", connector)},
			Suggestion{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := FreeTarget(b, tc.profile, scanOf(releaseProbe(tc.releases...)), tc.postgresCluster)
			if ok != tc.ok || got != tc.want {
				t.Errorf("FreeTarget = %+v, %v, want %+v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
	for name, scan := range map[string]*cluster.Result{
		"no scan":         nil,
		"releases denied": scanOf(cluster.ProbeResult{ID: model.ProbeReleases, Status: cluster.StatusDenied}),
	} {
		if _, ok := FreeTarget(b, roled(model.RoleProvider), scan, true); ok {
			t.Errorf("%s: FreeTarget suggested a name", name)
		}
	}
}

// uninstalled is a release uninstalled with its history kept.
func uninstalled(namespace, name, chart string) cluster.Finding {
	f := rel(namespace, name, chart)
	f.State = statusUninstalled
	return f
}

// labelled is f found by its labels only: applied without Helm, so it has no state.
func labelled(f cluster.Finding) cluster.Finding {
	f.State, f.Sources = "", []string{cluster.SourceLabels}
	return f
}

// helmFound is f found by its release Secret only, as for a connector aliased under a wrapper chart.
func helmFound(f cluster.Finding) cluster.Finding {
	f.Sources = []string{cluster.SourceHelm}
	return f
}

// bothWays is f found by its release Secret and by its labels.
func bothWays(f cluster.Finding) cluster.Finding {
	f.Sources = []string{cluster.SourceHelm, cluster.SourceLabels}
	return f
}

func TestOtherReleases(t *testing.T) {
	scan := scanOf(releaseProbe(rel(provider, provider, connector), rel(consumer, consumer, connector),
		labelled(rel("a", "trust-anchor", trustAnchor)), uninstalled("b", "gone", connector),
		bothWays(uninstalled("c", "kept", connector))))
	got := OtherReleases(scan, target(provider, provider, connector))
	want := []string{"a/trust-anchor:labels", "c/kept:helm,labels", "consumer/consumer:"}
	var names []string
	for _, r := range got {
		names = append(names, r.Namespace+"/"+r.Name+":"+strings.Join(r.Sources, ","))
	}
	if !slices.Equal(names, want) {
		t.Errorf("OtherReleases = %v, want %v", names, want)
	}
}
