package model

import (
	"slices"
	"strings"
	"testing"
)

const installDoc = "doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once"

// validInstall is a spec checkInstall accepts; the cases below each break one field of a copy.
func validInstall() InstallSpec {
	return InstallSpec{
		Repo: "mongodb", RepoURL: "https://mongodb.github.io/helm-charts", Chart: "community-operator",
		Version: "0.13.0", Release: "mongo-operator", Namespace: "mongo-operator",
		Set: []string{`operator.watchNamespace="*"`, "database.namespace={{ .target.namespace }}"},
		Why: "The operator owns cluster-wide CRDs.", Doc: installDoc,
	}
}

func TestInstallCommands(t *testing.T) {
	for _, tc := range []struct {
		name, namespace string
		want            []string
	}{
		{"namespace placeholder", "", []string{
			"helm repo add mongodb https://mongodb.github.io/helm-charts",
			`helm install mongo-operator mongodb/community-operator --version 0.13.0 --namespace mongo-operator --create-namespace --set operator.watchNamespace="*" --set database.namespace=<your_namespace>`,
		}},
		{"given namespace", "provider", []string{
			"helm repo add mongodb https://mongodb.github.io/helm-charts",
			`helm install mongo-operator mongodb/community-operator --version 0.13.0 --namespace mongo-operator --create-namespace --set operator.watchNamespace="*" --set database.namespace=provider`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validInstall().Commands(tc.namespace); !slices.Equal(got, tc.want) {
				t.Errorf("Commands(%q) = %q, want %q", tc.namespace, got, tc.want)
			}
		})
	}
}

func TestCheckInstall(t *testing.T) {
	cluster := []Mode{{ID: ModeBundled, Label: "B"}, {ID: ModeCluster, Label: "C"}}
	noCluster := []Mode{{ID: ModeBundled, Label: "B"}, {ID: ModeExternal, Label: "E"}}
	with := func(edit func(*InstallSpec)) *InstallSpec {
		s := validInstall()
		edit(&s)
		return &s
	}
	for _, tc := range []struct {
		name        string
		clusterWide bool
		modes       []Mode
		install     *InstallSpec
		err         string
	}{
		{name: "valid", clusterWide: true, modes: cluster, install: with(func(*InstallSpec) {})},
		{name: "no set", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Set = nil })},
		{name: "not cluster-wide, no install", modes: cluster},
		{name: "cluster-wide without cluster mode, no install", clusterWide: true, modes: noCluster},
		{name: "cluster-wide cluster mode needs install", clusterWide: true, modes: cluster, err: "so it needs install"},
		{name: "not cluster-wide", modes: cluster, install: with(func(*InstallSpec) {}), err: "only allowed"},
		{name: "no cluster mode", clusterWide: true, modes: noCluster, install: with(func(*InstallSpec) {}), err: "only allowed"},
		{name: "repo missing", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Repo = "" }), err: "repo is missing"},
		{name: "repoURL missing", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.RepoURL = "" }), err: "repoURL is missing"},
		{name: "chart missing", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Chart = "" }), err: "chart is missing"},
		{name: "version missing", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Version = "" }), err: "version is missing"},
		{name: "release missing", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Release = "" }), err: "release is missing"},
		{name: "namespace missing", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Namespace = "" }), err: "namespace is missing"},
		{name: "why missing", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Why = "" }), err: "why is missing"},
		{name: "doc missing", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Doc = "" }), err: "doc is missing"},
		{name: "field with whitespace", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Chart = "a b" }), err: "contains whitespace"},
		{name: "http repoURL", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.RepoURL = "http://x.example" }), err: "is not an https:// URL"},
		{name: "oci repoURL", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.RepoURL = "oci://quay.io/x" }), err: "is not an https:// URL"},
		{name: "doc is a URL", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Doc = "https://x.example/a#b" }), err: "is not a repo-relative path"},
		{name: "doc without anchor", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Doc = "doc/README.md" }), err: "has no anchor"},
		{name: "set without =", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Set = []string{"crds.enabled"} }), err: "is not key=value"},
		{name: "set without key", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Set = []string{"=true"} }), err: "is not key=value"},
		{name: "set reads another ref", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Set = []string{"a={{ .target.release }}"} }), err: "reads something other than"},
		{name: "set with unspaced ref", clusterWide: true, modes: cluster, install: with(func(s *InstallSpec) { s.Set = []string{"a={{.target.namespace}}"} }), err: "reads something other than"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkInstall(Dependency{ID: "dep", ClusterWide: tc.clusterWide, Modes: tc.modes, Install: tc.install})
			switch {
			case tc.err == "" && err != nil:
				t.Errorf("err = %v, want nil", err)
			case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
				t.Errorf("err = %v, want it to contain %q", err, tc.err)
			}
		})
	}
}
