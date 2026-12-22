package export

import (
	"os"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/load"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/overrides"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	providerChart   = "data-space-connector"
	providerVersion = "10.16.0"
	providerValues  = "../../../k3s/provider.yaml"
	providerProfile = "../render/testdata/provider.dscprofile.yaml"
	// eventingProviderValues is a hand-written provider file whose routes set proxy_opts and ssl_verify themselves.
	eventingProviderValues = "../../../k3s/eventing-provider.yaml"
	k3sGlob                = "../../../k3s/*.yaml"
	chartValues            = "../../../charts/data-space-connector/values.yaml"
	trustValues            = "../../../charts/trust-anchor/values.yaml"
	testToolVersion        = "v0.0.0-test"
	testProfileName        = "provider.dscprofile.yaml"
	// sourceName is the base name the generated file is written and reloaded under.
	sourceName = "values.yaml"
)

// env is the shipped bundles plus the one a test generates against.
type env struct {
	shipped []model.Bundle
	b       model.Bundle
}

// bundleEnv is the env of the embedded bundle chart@version.
func bundleEnv(t testing.TB, chart, version string) env {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == chart && b.Version == version })
	if i < 0 {
		t.Fatalf("no embedded %s %s bundle", chart, version)
	}
	return env{shipped: bs, b: bs[i]}
}

// providerEnv is the env of the provider bundle.
func providerEnv(t testing.TB) env {
	t.Helper()
	return bundleEnv(t, providerChart, providerVersion)
}

// load loads src as the profile's source would be reloaded: against e.b under root.
func (e env) load(t testing.TB, src []byte, root roundtrip.Path) *load.Result {
	t.Helper()
	res, err := load.Load(src, sourceName, []model.Bundle{e.b}, load.Options{Root: &root, Bundle: &e.b})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// input builds the Input of p over src (nil for a new file), as the CLI's prepare does: src loaded as p's source,
// the layer retiring with p's run records.
func (e env) input(t testing.TB, p profile.Profile, src []byte) Input {
	t.Helper()
	cat, err := p.FeatureCatalogue(e.shipped)
	if err != nil {
		t.Fatal(err)
	}
	opts := render.Options{Catalogue: cat}
	layer := overrides.Empty(e.b.Guard())
	if src != nil {
		var root roundtrip.Path
		if p.Source != nil {
			if root, err = roundtrip.ParsePath(p.Source.Root); err != nil {
				t.Fatal(err)
			}
		}
		res := e.load(t, src, root)
		opts.Overrides = res
		if layer, err = overrides.FromLoad(res, e.b.Guard()); err != nil {
			t.Fatal(err)
		}
		if p.Source != nil {
			layer = layer.Retiring(e.b, p.Source.Generated, p.Source.Written)
		}
	}
	tree, err := render.Render(e.b, p, opts)
	if err != nil {
		t.Fatal(err)
	}
	return Input{Bundle: e.b, Catalogue: cat, Profile: p, ProfileName: testProfileName, Tree: tree, Layer: layer,
		ToolVersion: testToolVersion}
}

// generate runs Generate of p over src and returns the output plus p pointing its source at the written file.
func (e env) generate(t testing.TB, p profile.Profile, src []byte) (Output, profile.Profile) {
	t.Helper()
	out, err := Generate(e.input(t, p, src))
	if err != nil {
		t.Fatal(err)
	}
	s := out.Source
	s.File = sourceName
	p.Source = &s
	return out, p
}

// readProfile reads the profile fixture at path.
func readProfile(t testing.TB, path string) profile.Profile {
	t.Helper()
	p, err := profile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// readFile reads path.
func readFile(t testing.TB, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// withRole is p with role applied as Stage 2 applies it.
func (e env) withRole(t testing.TB, p profile.Profile, role string) profile.Profile {
	t.Helper()
	out, _, _, err := p.ApplyPreset(e.shipped, role, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// targetProfile is a profile of e.b with only a development target filled.
func (e env) targetProfile() profile.Profile {
	return profile.Profile{
		Format: profile.FormatVersion,
		Model:  profile.ModelRef{Chart: e.b.Chart, Version: e.b.Version},
		Target: profile.Target{Type: profile.TargetCluster, Namespace: "provider", ReleaseName: "provider",
			Chart: e.b.Chart, ChartVersion: e.b.Version, Environment: profile.EnvDevelopment},
		Answers: map[string]any{},
		Open:    []profile.OpenQuestion{},
		Secrets: map[string]profile.SecretRef{},
	}
}
