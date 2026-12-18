package render

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/cluster"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	taRelease    = "trust-anchor"
	taOperator   = "postgres-operator.enabled"
	taVolume     = "managedPostgres.config.volume.size"
	taTILDB      = "trusted-issuers-list.database."
	taVolumeSize = "5Gi"
	taIssuer     = "letsencrypt"
	taTIRIngress = "trusted-issuers-list.ingress.tir."
	taTILIngress = "trusted-issuers-list.ingress.til."
	taFacadeIngr = "consent-facade.ingress."
)

// taManaged is the switch the release probe reads, so a mode that writes it keeps the scan in step with the bundle.
var taManaged = strings.Join(cluster.PostgresClusterKeys[cluster.ChartTrustAnchor], ".")

func taBundle(t *testing.T) model.Bundle {
	t.Helper()
	bs, err := model.Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(bs, func(b model.Bundle) bool { return b.Chart == trustAnchor && b.Version == trustAnchorVer })
	if i < 0 {
		t.Fatalf("no %s %s bundle", trustAnchor, trustAnchorVer)
	}
	return bs[i]
}

// taInfraLeaves renders the trust anchor with the Stage 3 answers given and dep in mode, and returns the leaves dep's
// foundations write, by path.
func taInfraLeaves(t *testing.T, given map[string]any, dep, mode string, answers map[string]any) map[string]any {
	t.Helper()
	p := profile.Profile{Target: profile.Target{Chart: trustAnchor, Namespace: infraNS, ReleaseName: taRelease}, Answers: given}
	if mode != "" {
		p.Infrastructure = map[string]profile.InfraChoice{dep: {Mode: mode, Answers: answers}}
	}
	tree, err := Render(taBundle(t), p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for _, l := range tree.Leaves {
		if strings.HasPrefix(l.Provenance.Foundation, model.InfraIDPrefix+dep+".") {
			out[l.Path.String()] = l.Value
		}
	}
	return out
}

// TestTrustAnchorPostgresModeKeySets pins what each PostgreSQL mode writes on the trust anchor; cluster is
// k3s/trust-anchor.yaml.
func TestTrustAnchorPostgresModeKeySets(t *testing.T) {
	external := map[string]any{
		taOperator: false, taManaged: false,
		taTILDB + "host": pgServer, taTILDB + "port": pgPortInt, taTILDB + "name": "tildb", taTILDB + "username": "til",
		taTILDB + "existingSecret.enabled": true, taTILDB + "existingSecret.name": taRelease + "-til-postgres",
		taTILDB + "existingSecret.key": "password",
	}
	tests := []struct {
		name    string
		mode    string
		answers map[string]any
		want    map[string]any
	}{
		{"unset", "", nil, map[string]any{}},
		{"bundled", model.ModeBundled, nil, map[string]any{taOperator: true, taManaged: true}},
		{"bundled, volume", model.ModeBundled, map[string]any{"volumeSize": taVolumeSize},
			map[string]any{taOperator: true, taManaged: true, taVolume: taVolumeSize}},
		{"cluster", model.ModeCluster, nil, map[string]any{taOperator: false, taManaged: true}},
		{"cluster, volume", model.ModeCluster, map[string]any{"clusterVolumeSize": taVolumeSize},
			map[string]any{taOperator: false, taManaged: true, taVolume: taVolumeSize}},
		{"external", model.ModeExternal, map[string]any{"host.til": pgServer}, external},
		{"external, other port", model.ModeExternal, map[string]any{"host.til": pgServer, "port.til": pgOtherPort},
			with(external, map[string]any{taTILDB + "port": pgOtherInt})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := taInfraLeaves(t, nil, postgres, tc.mode, tc.answers); !maps.Equal(got, tc.want) {
				t.Errorf("leaves = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestTrustAnchorCertManagerModes pins that cluster annotates the three public hosts with the issuer and external names
// their TLS Secrets, both only once the hosts render; the chart has no cert-manager subchart, so there is no bundled
// mode.
func TestTrustAnchorCertManagerModes(t *testing.T) {
	d, ok := taBundle(t).Dependency(certManager)
	if !ok {
		t.Fatalf("no %s dependency", certManager)
	}
	if _, ok := d.Mode(model.ModeBundled); ok {
		t.Errorf("%s has a bundled mode", certManager)
	}
	withDomain := map[string]any{domainBase: domain}
	tests := []struct {
		name    string
		given   map[string]any
		mode    string
		answers map[string]any
		want    map[string]any
	}{
		{"cluster, no domain", nil, model.ModeCluster, map[string]any{"issuer": taIssuer}, map[string]any{}},
		{"cluster", withDomain, model.ModeCluster, map[string]any{"issuer": taIssuer},
			map[string]any{taTIRIngress + issuerKey: taIssuer, taTILIngress + issuerKey: taIssuer, taFacadeIngr + issuerKey: taIssuer}},
		{"external", withDomain, model.ModeExternal, map[string]any{"secret.tir": "tir" + externalSecretSuffix,
			"secret.til": "til" + externalSecretSuffix, "secret.consentFacade": "facade" + externalSecretSuffix},
			map[string]any{taTIRIngress + secretNameKey: "tir" + externalSecretSuffix, taTILIngress + secretNameKey: "til" + externalSecretSuffix,
				taFacadeIngr + secretNameKey: "facade" + externalSecretSuffix}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := taInfraLeaves(t, tc.given, certManager, tc.mode, tc.answers); !maps.Equal(got, tc.want) {
				t.Errorf("leaves = %v, want %v", got, tc.want)
			}
		})
	}
}
