package model

import (
	"fmt"
	"strings"
)

const (
	// NamespacePlaceholder stands for the connector's namespace in a composed command while it is unknown.
	NamespacePlaceholder = "<your_namespace>"
	// installNamespaceRef is the only template content a set entry may hold, rendered by Commands.
	installNamespaceRef = "{{ ." + RefTargetNamespace + " }}"
	// installRepoURLScheme is the only scheme a chart repository may use.
	installRepoURLScheme = "https://"
)

// InstallSpec is the upstream chart that installs a cluster-wide dependency once, outside any connector release.
// Commands composes the command lines from it; nothing in the tool runs them (ADR 0039).
type InstallSpec struct {
	Repo      string `yaml:"repo" json:"repo"`
	RepoURL   string `yaml:"repoURL" json:"repoURL"`
	Chart     string `yaml:"chart" json:"chart"`
	Version   string `yaml:"version" json:"version"`
	Release   string `yaml:"release" json:"release"`
	Namespace string `yaml:"namespace" json:"namespace"`
	// Set entries are key=value, quoted as on a shell; installNamespaceRef is the only template content.
	Set []string `yaml:"set" json:"set,omitempty"`
	// Why is one line on why the dependency lives outside the connector's release.
	Why string `yaml:"why" json:"why"`
	Doc string `yaml:"doc" json:"doc"`
}

// Commands returns the helm repo add line and the helm install line, in that order. namespace is the connector's
// namespace that set entries may read; empty renders NamespacePlaceholder.
func (s InstallSpec) Commands(namespace string) []string {
	if namespace == "" {
		namespace = NamespacePlaceholder
	}
	install := []string{"helm", "install", s.Release, s.Repo + "/" + s.Chart, "--version", s.Version,
		"--namespace", s.Namespace, "--create-namespace"}
	for _, v := range s.Set {
		install = append(install, "--set", strings.ReplaceAll(v, installNamespaceRef, namespace))
	}
	return []string{
		strings.Join([]string{"helm", "repo", "add", s.Repo, s.RepoURL}, " "),
		strings.Join(install, " "),
	}
}

// checkInstall validates d's install entry and requires one on every cluster-wide dependency with a cluster mode.
func checkInstall(d Dependency) error {
	_, hasCluster := d.Mode(ModeCluster)
	s := d.Install
	switch {
	case s == nil && d.ClusterWide && hasCluster:
		return fmt.Errorf("the dependency is cluster-wide with a %s mode, so it needs install", ModeCluster)
	case s == nil:
		return nil
	case !d.ClusterWide || !hasCluster:
		return fmt.Errorf("install is only allowed on a cluster-wide dependency with a %s mode", ModeCluster)
	}
	for _, f := range []struct{ name, value string }{
		{"repo", s.Repo}, {"repoURL", s.RepoURL}, {"chart", s.Chart}, {"version", s.Version},
		{"release", s.Release}, {"namespace", s.Namespace}, {"why", s.Why}, {"doc", s.Doc},
	} {
		switch {
		case f.value == "":
			return fmt.Errorf("%s is missing", f.name)
		case f.name != "why" && strings.ContainsAny(f.value, " \t\n"):
			return fmt.Errorf("%s %q contains whitespace", f.name, f.value)
		}
	}
	if !strings.HasPrefix(s.RepoURL, installRepoURLScheme) {
		return fmt.Errorf("repoURL %q is not an %s URL", s.RepoURL, installRepoURLScheme)
	}
	if err := checkDoc(s.Doc); err != nil {
		return err
	}
	if !strings.Contains(s.Doc, docAnchor) {
		return fmt.Errorf("doc %q has no anchor", s.Doc)
	}
	for i, v := range s.Set {
		key, _, ok := strings.Cut(v, "=")
		rest := strings.ReplaceAll(v, installNamespaceRef, "")
		switch {
		case !ok || key == "" || strings.ContainsAny(key, " \t\n"):
			return fmt.Errorf("set[%d]: %q is not key=value", i, v)
		case strings.Contains(rest, "{{") || strings.Contains(rest, "}}"):
			return fmt.Errorf("set[%d]: %q reads something other than %s", i, v, installNamespaceRef)
		}
	}
	return nil
}
