package model

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	// rolesDoc is the folder of the role guides that print the install commands.
	rolesDoc = "doc/deployment-integration/roles/"
	// umbrellaChartYAML is the umbrella chart's dependency list, relative to repoRoot.
	umbrellaChartYAML = "charts/data-space-connector/Chart.yaml"
	// shellFence opens a fenced shell block; fenceMarker opens or closes any fence.
	shellFence  = "```shell"
	fenceMarker = "```"
)

// umbrellaPinnedCharts are the install charts that the umbrella chart also lists as direct dependencies.
var umbrellaPinnedCharts = []string{"cert-manager", "community-operator"}

// chartDependency is one entry of a Chart.yaml dependency list.
type chartDependency struct {
	Name       string `yaml:"name"`
	Version    string `yaml:"version"`
	Repository string `yaml:"repository"`
}

// installCommandLine matches a normalized helm install line and captures its chart reference.
var installCommandLine = regexp.MustCompile(`^helm install \S+ (\S+)/(\S+)`)

// installSpecs returns the install entries of the latest connector bundle, keyed by dependency id.
func installSpecs(t *testing.T) (Bundle, map[string]InstallSpec) {
	t.Helper()
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got {
		if b.Chart != chart || !b.Latest {
			continue
		}
		specs := map[string]InstallSpec{}
		for _, d := range b.Infrastructure {
			if d.Install != nil {
				specs[d.ID] = *d.Install
			}
		}
		return b, specs
	}
	t.Fatalf("no latest %s bundle", chart)
	return Bundle{}, nil
}

// shellCommands returns the commands in the shell fences of the section under heading, one normalized line each:
// backslash continuations joined and whitespace collapsed.
func shellCommands(t *testing.T, doc, heading string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(doc)))
	if err != nil {
		t.Fatal(err)
	}
	level := strings.Index(heading, " ")
	var shell strings.Builder
	in, fenced, isShell := false, false, false
	for line := range strings.SplitSeq(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, fenceMarker):
			fenced = !fenced
			isShell = fenced && trimmed == shellFence
			continue
		case !fenced && line == heading:
			in = true
			continue
		case !fenced && in && strings.HasPrefix(line, "#"):
			if l := strings.Index(line, " "); l > 0 && l <= level && strings.Trim(line[:l], "#") == "" {
				in = false
			}
		}
		if in && fenced && isShell {
			shell.WriteString(line + "\n")
		}
	}
	var cmds []string
	for cmd := range strings.SplitSeq(strings.ReplaceAll(shell.String(), "\\\n", " "), "\n") {
		if f := strings.Fields(cmd); len(f) > 0 {
			cmds = append(cmds, strings.Join(f, " "))
		}
	}
	if len(cmds) == 0 {
		t.Fatalf("%s: no shell commands under %q", doc, heading)
	}
	return cmds
}

func TestInstallCommandsInDoc(t *testing.T) {
	_, specs := installSpecs(t)
	for _, tc := range []struct {
		doc, heading string
		// deps nil means every install entry of the bundle, so a new one fails until the doc prints it.
		deps []string
	}{
		{doc: rolesDoc + "PREREQUISITES.md", heading: "### Installing the operators once"},
		{doc: rolesDoc + "provider/LOCAL_MARKETPLACE.md", heading: "#### The operator, for a MongoDB deployed by the chart", deps: []string{"mongo"}},
	} {
		t.Run(tc.doc, func(t *testing.T) {
			cmds := shellCommands(t, tc.doc, tc.heading)
			deps := tc.deps
			if deps == nil {
				deps = slices.Sorted(maps.Keys(specs))
			}
			for _, id := range deps {
				s, ok := specs[id]
				if !ok {
					t.Fatalf("%s has no install entry", id)
				}
				for _, want := range s.Commands("") {
					if !slices.Contains(cmds, want) {
						t.Errorf("%s: %s is not printed verbatim:\n%s", id, tc.doc, want)
					}
				}
			}
			for _, cmd := range cmds {
				m := installCommandLine.FindStringSubmatch(cmd)
				if m == nil {
					continue
				}
				for id, s := range specs {
					if m[2] == s.Chart && cmd != s.Commands("")[1] {
						t.Errorf("%s: stale install of %s:\n got %s\nwant %s", tc.doc, id, cmd, s.Commands("")[1])
					}
				}
			}
		})
	}
}

func TestInstallVersionsMatchChart(t *testing.T) {
	b, specs := installSpecs(t)
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(umbrellaChartYAML)))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Version      string            `yaml:"version"`
		Dependencies []chartDependency `yaml:"dependencies"`
	}
	if err := yaml.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if c.Version != b.Version {
		t.Skipf("Chart.yaml is %s, the bundle stays pinned to %s", c.Version, b.Version)
	}
	for _, name := range umbrellaPinnedCharts {
		t.Run(name, func(t *testing.T) {
			i := slices.IndexFunc(c.Dependencies, func(d chartDependency) bool {
				return d.Name == name
			})
			if i < 0 {
				t.Fatalf("%s lists no dependency %s", umbrellaChartYAML, name)
			}
			dep := c.Dependencies[i]
			for id, s := range specs {
				if s.Chart != name {
					continue
				}
				if s.Version != dep.Version || s.RepoURL != dep.Repository {
					t.Errorf("%s installs %s %s from %s, Chart.yaml pins %s from %s", id, name, s.Version, s.RepoURL, dep.Version, dep.Repository)
				}
				return
			}
			t.Errorf("no install entry uses chart %s", name)
		})
	}
}
