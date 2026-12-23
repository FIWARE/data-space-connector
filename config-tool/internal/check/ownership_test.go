package check

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/ownership"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

const (
	ownerRule            = "cluster-wide-owner"
	unverifiedRule       = "cluster-wide-owner-unverified"
	releaseCollisionRule = "release-collision"
	operatorsFile        = "../../../k3s/operators.yaml"
	operators            = "operators"
	consumer             = "consumer"
	deployedState        = "deployed"
	certManagerDep       = "certManager"
	postgresDep          = "postgres"
	// deploymentsResource is how a probe names the Deployments it could not list.
	deploymentsResource = "deployments.apps"
	certManagerOn       = "cert-manager:\n  enabled: true\n"
	postgresOperatorOff = "decentralizedIam:\n  vcAuthentication:\n    postgres-operator:\n      enabled: false\n"
	mongoOperatorOn     = "mongo-operator:\n  enabled: true\n"
	certManagerSwitch   = "cert-manager.enabled"
)

// k3sOperators are the dependencies whose owner switches k3s/operators.yaml turns on.
var k3sOperators = []string{certManagerDep, postgresDep, mongoDep}

// operatorProbe maps a cluster-wide dependency to its probe.
var operatorProbe = map[string]string{
	certManagerDep: model.ProbeCertManager,
	postgresDep:    model.ProbePostgresOperator,
	mongoDep:       model.ProbeMongoOperator,
	otelOperator:   model.ProbeOTel,
}

func clusterTarget(namespace, release string, shared bool) profile.Target {
	return profile.Target{Type: profile.TargetCluster, Namespace: namespace, ReleaseName: release,
		Chart: cluster.ChartConnector, SharedCluster: shared}
}

func releaseOf(namespace, name, chart string) cluster.Finding {
	return cluster.Finding{Kind: cluster.KindRelease, Name: name, Namespace: namespace, Detail: chart,
		State: deployedState, PostgresCluster: true}
}

// annotatedController is a controller of release namespace/name, unannotated when name is empty.
func annotatedController(namespace, name string) cluster.Finding {
	return cluster.Finding{Kind: cluster.KindController, Name: "controller", Namespace: namespace, ReleaseName: name,
		ReleaseNamespace: namespace}
}

func releasesProbe(items ...cluster.Finding) cluster.ProbeResult {
	status := cluster.StatusFound
	if len(items) == 0 {
		status = cluster.StatusNotFound
	}
	return cluster.ProbeResult{ID: model.ProbeReleases, Status: status, Items: items}
}

func operatorResult(dep string, status cluster.Status, items ...cluster.Finding) cluster.ProbeResult {
	return cluster.ProbeResult{ID: operatorProbe[dep], Status: status, Items: items}
}

// scanWith is a reachable scan holding releases and, for each of deps, a found probe with items.
func scanWith(releases []cluster.Finding, deps []string, items ...cluster.Finding) *cluster.Result {
	probes := []cluster.ProbeResult{releasesProbe(releases...)}
	for _, d := range deps {
		probes = append(probes, operatorResult(d, cluster.StatusFound, items...))
	}
	return &cluster.Result{Reachable: true, Probes: probes}
}

// ownershipFindings returns the ids of the dependencies with a cluster-wide-owner error and with an unverified
// warning, after settling p over opts like the callers do.
func ownershipFindings(t *testing.T, b model.Bundle, p profile.Profile, opts render.Options, env ownership.Env) (errs, warns []string) {
	t.Helper()
	findings, err := evaluate(t, b, ownership.Settle(b, p, opts.Overrides), opts, env)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range only(findings, ownerRule) {
		errs = append(errs, f.Field[len(model.InfrastructureFieldPrefix):])
	}
	for _, f := range only(findings, unverifiedRule) {
		if f.Severity != model.SeverityWarning {
			t.Errorf("%s has severity %s", unverifiedRule, f.Severity)
		}
		warns = append(warns, f.Field[len(model.InfrastructureFieldPrefix):])
	}
	slices.Sort(errs)
	slices.Sort(warns)
	return errs, warns
}

func readOperators(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(operatorsFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

// TestClusterWideOwner pins which refusal gives the blocking error, which only the warning, and that never both
// fire: only a verified refusal may block a bundled the target might own.
func TestClusterWideOwner(t *testing.T) {
	b := shipped(t)
	own := releaseOf(namespace, release, cluster.ChartConnector)
	own.OwnRelease = true
	other := releaseOf(operators, operators, cluster.ChartConnector)
	cert := []string{certManagerDep}
	byOperators := annotatedController(operators, operators)
	unannotated := annotatedController("cert-manager", "")
	ownController := annotatedController(namespace, release)
	ownController.OwnRelease = true
	userBundled := map[string]profile.InfraChoice{certManagerDep: {Mode: model.ModeBundled}}
	refusedCluster := map[string]profile.InfraChoice{certManagerDep: {Mode: model.ModeCluster,
		Source: profile.SourceRefused}}
	crdNotServed := &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{releasesProbe(other),
		operatorResult(certManagerDep, cluster.StatusNotFound)}}
	deniedDeployments := scanWith([]cluster.Finding{own, other}, nil)
	deniedProbe := operatorResult(certManagerDep, cluster.StatusFound)
	deniedProbe.Denied = []string{deploymentsResource}
	deniedDeployments.Probes = append(deniedDeployments.Probes, deniedProbe)
	tests := []struct {
		name      string
		infra     map[string]profile.InfraChoice
		loaded    string
		shared    bool
		scan      *cluster.Result
		wantError bool
		wantWarn  bool
	}{
		{name: "verified refusal, user's bundled", infra: userBundled, scan: scanWith([]cluster.Finding{other}, cert, byOperators), wantError: true},
		{name: "unverified refusal, user's bundled", infra: userBundled, shared: true, wantWarn: true},
		{name: "refused, cluster", infra: refusedCluster, shared: true, scan: crdNotServed},
		{name: "own controller", infra: userBundled, shared: true, scan: scanWith([]cluster.Finding{own, other}, cert, ownController)},
		{name: "denied Deployments, own and other release, loaded bundled", loaded: certManagerOn, scan: deniedDeployments, wantWarn: true},
		{name: "CRD served, no controller, other release, loaded bundled", loaded: certManagerOn, scan: scanWith([]cluster.Finding{other}, cert), wantWarn: true},
		{name: "declared without scan, loaded bundled", loaded: certManagerOn, shared: true, wantWarn: true},
		{name: "other release, CRD not served, user's bundled", infra: userBundled, scan: crdNotServed, wantError: true},
		{name: "controller of another release, user's bundled", infra: userBundled, scan: scanWith(nil, cert, byOperators), wantError: true},
		{name: "unannotated controller, loaded bundled", loaded: certManagerOn, scan: scanWith(nil, cert, unannotated), wantWarn: true},
		{name: "another release's controller beside an unannotated one, loaded bundled", loaded: certManagerOn,
			scan: scanWith(nil, cert, byOperators, unannotated), wantWarn: true},
		{name: "not refused, user's bundled", infra: userBundled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: clusterTarget(namespace, release, tc.shared), Infrastructure: tc.infra}
			errs, warns := ownershipFindings(t, b, p, loadedOptions(t, tc.loaded), ownership.Env{Scan: tc.scan})
			if slices.Contains(errs, certManagerDep) != tc.wantError || slices.Contains(warns, certManagerDep) != tc.wantWarn {
				t.Errorf("errors %v, warnings %v; want error %v, warning %v", errs, warns, tc.wantError, tc.wantWarn)
			}
		})
	}
}

// TestClusterWideOwnerMessage pins that a verified refusal names the owning release, from the releases probe or,
// when that found none, from the controller's Helm annotations, else says no release is named, and never renders
// empty parentheses.
func TestClusterWideOwnerMessage(t *testing.T) {
	b := shipped(t)
	other := releaseOf(operators, operators, cluster.ChartConnector)
	cert := []string{certManagerDep}
	byOperators := annotatedController(operators, operators)
	deniedReleases := scanWith(nil, cert, byOperators)
	deniedReleases.Probes[0] = cluster.ProbeResult{ID: model.ProbeReleases, Status: cluster.StatusDenied}
	// A scan taken under the operators names marks its controller own; judged against this target it is not.
	scannedAsOperators := annotatedController(operators, operators)
	scannedAsOperators.OwnRelease = true
	declaredNotServed := &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{
		{ID: model.ProbeReleases, Status: cluster.StatusDenied}, operatorResult(certManagerDep, cluster.StatusNotFound)}}
	const wantRelease = operators + " in " + operators
	tests := []struct {
		name   string
		scan   *cluster.Result
		shared bool
		want   string
	}{
		{name: "other release, CRD not served", scan: &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{
			releasesProbe(other), operatorResult(certManagerDep, cluster.StatusNotFound)}}, want: wantRelease},
		{name: "controller of another release, no release found", scan: scanWith(nil, cert, byOperators),
			want: wantRelease},
		{name: "controller of another release, releases denied", scan: deniedReleases, want: wantRelease},
		{name: "controller scanned under its own names", scan: scanWith(nil, cert, scannedAsOperators),
			want: wantRelease},
		{name: "declared, releases denied, CRD not served", scan: declaredNotServed, shared: true,
			want: noReleaseNamed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: clusterTarget(namespace, release, tc.shared),
				Infrastructure: map[string]profile.InfraChoice{certManagerDep: {Mode: model.ModeBundled}}}
			findings, err := evaluate(t, b, p, render.Options{}, ownership.Env{Scan: tc.scan})
			if err != nil {
				t.Fatal(err)
			}
			got := only(findings, ownerRule)
			if len(got) != 1 {
				t.Fatalf("findings = %+v, want one %s", got, ownerRule)
			}
			if msg := got[0].Message; !strings.Contains(msg, "("+tc.want+")") || strings.Contains(msg, "()") {
				t.Errorf("message = %q, want it to name (%s)", msg, tc.want)
			}
		})
	}
}

// TestClusterWideOwnerEffectiveMode pins that an unset mode is judged by what the chart deploys: postgres's chart
// default installs the operator, a loaded owner switch counts as bundled, and the other operators are off.
func TestClusterWideOwnerEffectiveMode(t *testing.T) {
	b := shipped(t)
	other := releaseOf(operators, operators, cluster.ChartConnector)
	postgresNotServed := &cluster.Result{Reachable: true, Probes: []cluster.ProbeResult{releasesProbe(other),
		operatorResult(postgresDep, cluster.StatusNotFound)}}
	tests := []struct {
		name      string
		loaded    string
		shared    bool
		scan      *cluster.Result
		wantErrs  []string
		wantWarns []string
	}{
		{name: "unset postgres, declared", shared: true, wantWarns: []string{postgresDep}},
		{name: "unset postgres, verified refusal", scan: postgresNotServed, wantErrs: []string{postgresDep}},
		{name: "unset postgres, operator loaded off, declared", loaded: postgresOperatorOff, shared: true},
		{name: "unset mongo, operator loaded on, declared", loaded: mongoOperatorOn, shared: true,
			wantWarns: []string{mongoDep, postgresDep}},
		{name: "nothing refused", wantErrs: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: clusterTarget(namespace, release, tc.shared)}
			errs, warns := ownershipFindings(t, b, p, loadedOptions(t, tc.loaded), ownership.Env{Scan: tc.scan})
			if !slices.Equal(errs, tc.wantErrs) || !slices.Equal(warns, tc.wantWarns) {
				t.Errorf("errors %v, warnings %v; want %v, %v", errs, warns, tc.wantErrs, tc.wantWarns)
			}
		})
	}
}

// TestClusterWideOwnerK3sLayout pins the acceptance scenario of the repo's own layout: the operators release is
// never blocked nor switched, and provider bundling the operators against the Helm-path scan is three errors.
func TestClusterWideOwnerK3sLayout(t *testing.T) {
	b := shipped(t)
	opsSrc := readOperators(t)
	ownOps := releaseOf(operators, operators, cluster.ChartConnector)
	ownOps.OwnRelease = true
	others := []cluster.Finding{releaseOf(namespace, release, cluster.ChartConnector),
		releaseOf(consumer, consumer, cluster.ChartConnector)}
	opsController := annotatedController(operators, operators)
	helmOwn := opsController
	helmOwn.OwnRelease = true
	templatePath := scanWith(nil, k3sOperators, annotatedController(operators, ""))
	detected := map[string]profile.InfraChoice{certManagerDep: {Mode: model.ModeCluster, Source: profile.SourceDetected}}
	allRefused := map[string]profile.InfraChoice{}
	for _, d := range k3sOperators {
		allRefused[d] = profile.InfraChoice{Mode: model.ModeCluster, Source: profile.SourceRefused}
	}
	tests := []struct {
		name      string
		shared    bool
		infra     map[string]profile.InfraChoice
		scan      *cluster.Result
		wantWarns []string
	}{
		{name: "declared, no scan", shared: true, wantWarns: k3sOperators},
		{name: "declared, stored refused cluster", shared: true, infra: allRefused, wantWarns: k3sOperators},
		{name: "template path", scan: templatePath, wantWarns: k3sOperators},
		{name: "template path, stored detected cluster", infra: detected, scan: templatePath, wantWarns: k3sOperators},
		{name: "helm path", scan: scanWith(append([]cluster.Finding{ownOps}, others...), k3sOperators, helmOwn)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: clusterTarget(operators, operators, tc.shared), Infrastructure: tc.infra}
			opts := loadedOptions(t, opsSrc)
			errs, warns := ownershipFindings(t, b, p, opts, ownership.Env{Scan: tc.scan})
			want := slices.Sorted(slices.Values(tc.wantWarns))
			if len(errs) != 0 || !slices.Equal(warns, want) {
				t.Errorf("errors %v, warnings %v; want none, %v", errs, warns, want)
			}
			tree, err := render.Render(b, ownership.Settle(b, p, opts.Overrides), opts)
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range tree.Leaves {
				if l.Path.String() == certManagerSwitch && l.Value != true {
					t.Errorf("%s renders %v over the loaded true", certManagerSwitch, l.Value)
				}
			}
		})
	}

	t.Run("provider bundles against the helm path", func(t *testing.T) {
		bundled := map[string]profile.InfraChoice{}
		for _, d := range k3sOperators {
			bundled[d] = profile.InfraChoice{Mode: model.ModeBundled}
		}
		own := releaseOf(namespace, release, cluster.ChartConnector)
		own.OwnRelease = true
		scan := scanWith([]cluster.Finding{own, releaseOf(operators, operators, cluster.ChartConnector)},
			k3sOperators, opsController)
		p := profile.Profile{Target: clusterTarget(namespace, release, false), Infrastructure: bundled}
		errs, warns := ownershipFindings(t, b, p, loadedOptions(t, readCorpus(t, providerFile)), ownership.Env{Scan: scan})
		if !slices.Equal(errs, slices.Sorted(slices.Values(k3sOperators))) || len(warns) != 0 {
			t.Errorf("errors %v, warnings %v; want %v, none", errs, warns, k3sOperators)
		}
	})
}

// TestReleaseCollision pins one error per colliding release, and that confirming reconfiguration clears only the
// same release or the same installation applied without Helm.
func TestReleaseCollision(t *testing.T) {
	b := shipped(t)
	taNoPostgres := releaseOf(namespace, "trust-anchor", cluster.ChartTrustAnchor)
	taNoPostgres.PostgresCluster = false
	// labelled is a release found by its labels only (applied without Helm, e.g. by Argo CD).
	labelled := func(f cluster.Finding) cluster.Finding {
		f.State, f.Sources = "", []string{cluster.SourceLabels}
		return f
	}
	tests := []struct {
		name        string
		release     cluster.Finding
		reconfigure bool
		// secretsDenied: the probe could not read the release Secrets, so labels-only says nothing about Helm.
		secretsDenied bool
		// field is where the wanted finding points; empty when none is wanted.
		field string
		// mentions is text the wanted finding's message must hold; empty for no check.
		mentions string
	}{
		{name: "same name, other namespace", release: releaseOf("elsewhere", release, cluster.ChartConnector), field: model.FieldTargetReleaseName},
		{name: "same chart in the namespace", release: releaseOf(namespace, "second", cluster.ChartConnector), field: model.FieldTargetNamespace},
		{name: "default connector beside a trust anchor", release: releaseOf(namespace, "trust-anchor", cluster.ChartTrustAnchor), field: model.FieldTargetNamespace},
		{name: "trust anchor without postgres", release: taNoPostgres},
		{name: "same names, other chart", release: releaseOf(namespace, release, cluster.ChartTrustAnchor), field: model.FieldTargetReleaseName},
		{name: "same release", release: releaseOf(namespace, release, cluster.ChartConnector), field: model.FieldTargetReleaseName},
		{name: "same release, reconfigure confirmed", release: releaseOf(namespace, release, cluster.ChartConnector), reconfigure: true},
		{name: "unrelated release", release: releaseOf(consumer, consumer, cluster.ChartConnector)},
		{name: "same installation applied without Helm", release: labelled(releaseOf(namespace, release, cluster.ChartConnector)),
			field: model.FieldTargetReleaseName, mentions: "applied without Helm"},
		{name: "same installation applied without Helm, reconfigure confirmed",
			release: labelled(releaseOf(namespace, release, cluster.ChartConnector)), reconfigure: true},
		{name: "other chart applied without Helm, reconfigure confirmed",
			release: labelled(releaseOf(namespace, release, cluster.ChartTrustAnchor)), reconfigure: true,
			field: model.FieldTargetReleaseName},
		{name: "same names and chart by labels, secrets denied",
			release: labelled(releaseOf(namespace, release, cluster.ChartConnector)), secretsDenied: true,
			field: model.FieldTargetReleaseName, mentions: "the release you are reopening"},
		{name: "same names and chart by labels, secrets denied, reconfigure confirmed",
			release: labelled(releaseOf(namespace, release, cluster.ChartConnector)), secretsDenied: true, reconfigure: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := profile.Profile{Target: clusterTarget(namespace, release, false)}
			scan := scanWith([]cluster.Finding{tc.release}, nil)
			if tc.secretsDenied {
				scan.Probes[0].Denied = []string{cluster.SecretsResource}
			}
			env := ownership.Env{Scan: scan, Reconfigure: tc.reconfigure}
			findings, err := evaluate(t, b, p, render.Options{}, env)
			if err != nil {
				t.Fatal(err)
			}
			got := only(findings, releaseCollisionRule)
			want := tc.field != ""
			if (len(got) == 1) != want || len(got) > 1 {
				t.Fatalf("findings = %+v, want one: %v", got, want)
			}
			if want && (!Blocking(got) || got[0].Field != tc.field) {
				t.Errorf("finding = %+v, want a blocking error on %s", got[0], tc.field)
			}
			if want && !strings.Contains(got[0].Message, tc.mentions) {
				t.Errorf("message %q does not mention %q", got[0].Message, tc.mentions)
			}
			if want && tc.secretsDenied && strings.Contains(got[0].Message, "without Helm") {
				t.Errorf("message %q claims Helm was not used though the release Secrets were unread", got[0].Message)
			}
		})
	}
}
