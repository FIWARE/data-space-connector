package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Files of a chart directory that ReadChartKeys reads; a bundle's embedded chart copy has them all (no schema for
// trust-anchor).
const (
	ChartSchemaFile = "values.schema.json"
	ChartValuesFile = "values.yaml"
	chartFile       = "Chart.yaml"
	// ChartVersionFile of an embedded chart copy holds the version: of the Chart.yaml it was copied from.
	ChartVersionFile = "VERSION"
	// chartCopyDir is where a bundle's chart copy sits, next to its bundle.yaml.
	chartCopyDir = "chart"
)

// ChartCopy is the chart copy embedded for bundle version v in models (ADR 0047, Decision 7).
func ChartCopy(models fs.FS, v string) (fs.FS, error) {
	return fs.Sub(models, path.Join(v, chartCopyDir))
}

// ChartKeys tells which values keys a chart declares (ADR 0042, Decision 3). It does no I/O after it is built.
type ChartKeys struct {
	// schema is nil when the chart ships no values.schema.json.
	schema     map[string]any
	values     *yaml.Node
	conditions []roundtrip.Path
}

// ReadChartKeys builds ChartKeys from a chart directory: values.schema.json when present, values.yaml and Chart.yaml.
func ReadChartKeys(chart fs.FS) (*ChartKeys, error) {
	schema, err := fs.ReadFile(chart, ChartSchemaFile)
	if errors.Is(err, fs.ErrNotExist) {
		schema = nil
	} else if err != nil {
		return nil, err
	}
	values, err := fs.ReadFile(chart, ChartValuesFile)
	if err != nil {
		return nil, err
	}
	meta, err := fs.ReadFile(chart, chartFile)
	if err != nil {
		return nil, err
	}
	return NewChartKeys(schema, values, meta)
}

// NewChartKeys builds ChartKeys from file contents; a nil schema resolves every path against values and conditions.
func NewChartKeys(schema, values, chartYAML []byte) (*ChartKeys, error) {
	k := &ChartKeys{}
	if schema != nil {
		if err := json.Unmarshal(schema, &k.schema); err != nil {
			return nil, fmt.Errorf("%s: %w", ChartSchemaFile, err)
		}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(values, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", ChartValuesFile, err)
	}
	if len(doc.Content) > 0 {
		k.values = doc.Content[0]
	}
	var meta struct {
		Dependencies []struct {
			Condition string `yaml:"condition"`
		} `yaml:"dependencies"`
	}
	if err := yaml.Unmarshal(chartYAML, &meta); err != nil {
		return nil, fmt.Errorf("%s: %w", chartFile, err)
	}
	for _, d := range meta.Dependencies {
		// Helm takes a comma-separated list of condition paths.
		for _, c := range strings.Split(d.Condition, ",") {
			if c = strings.TrimSpace(c); c == "" {
				continue
			}
			p, err := roundtrip.ParsePath(c)
			if err != nil {
				return nil, fmt.Errorf("%s: condition %q: %w", chartFile, c, err)
			}
			k.conditions = append(k.conditions, p)
		}
	}
	return k, nil
}

// SubchartOnlyKey is a feature path that only a subchart's own values or conditions declare, so ChartKeys cannot see it.
type SubchartOnlyKey struct {
	Chart, Path string
	// Subchart and Version name the dependency the key and Default were checked against.
	Subchart, Version string
	// Default is the subchart's value at Path; nil for a subtree.
	Default any
	// Leaves are the paths below a subtree row that bundles may name, relative to Path, so a typo below it still fails.
	Leaves []string
}

// Covers reports whether p is the row's path or one of its listed leaves.
func (s SubchartOnlyKey) Covers(chart, p string) bool {
	if s.Chart != chart {
		return false
	}
	return p == s.Path || slices.ContainsFunc(s.Leaves, func(l string) bool { return p == s.Path+"."+l })
}

// resourceLeaves are the container resource leaves the resources table writes below a deployment.resources row.
var resourceLeaves = []string{"requests.cpu", "requests.memory", "limits.cpu", "limits.memory"}

// ingressLeaves are the leaves a host foundation and the certManager modes write below a subchart ingress row.
var ingressLeaves = []string{"enabled", "hosts[0].host", `annotations."cert-manager.io/common-name"`,
	`annotations."cert-manager.io/alt-names"`, `annotations."cert-manager.io/cluster-issuer"`, "tls[0].secretName",
	"tls[0].hosts[0]"}

// SubchartOnlyKeys are the feature and registration-switch paths of the shipped bundles that ChartKeys cannot resolve. Each was checked by hand
// against the subchart release it names; re-check on a dependency bump. Tests in model and render read them.
var SubchartOnlyKeys = []SubchartOnlyKey{
	{Chart: "data-space-connector", Path: "decentralizedIam.odrlAuthorization.apisix.routes",
		Subchart: "odrl-authorization (in decentralized-iam 2.1.30)", Version: "2.4.4"},
	{Chart: "data-space-connector", Path: "decentralizedIam.odrlAuthorization.apisix.enabled",
		Subchart: "odrl-authorization (in decentralized-iam 2.1.30)", Version: "2.4.4", Default: true},
	{Chart: "data-space-connector", Path: "decentralizedIam.vcAuthentication.vcverifier.registration.enabled",
		Subchart: "vcverifier (in decentralized-iam 3.0.0)", Version: "4.17.2", Default: false},
	{Chart: "trust-anchor", Path: "trusted-issuers-list.ingress.til", Subchart: "trusted-issuers-list", Version: "0.20.1",
		Leaves: ingressLeaves},
	{Chart: "trust-anchor", Path: "trusted-issuers-list.ingress.tir", Subchart: "trusted-issuers-list", Version: "0.20.1",
		Leaves: ingressLeaves},
	{Chart: "trust-anchor", Path: "trusted-issuers-list.deployment.resources", Subchart: "trusted-issuers-list", Version: "0.20.1",
		Leaves: resourceLeaves},
	{Chart: "trust-anchor", Path: "consent-manager.deployment.resources", Subchart: "dsc-consent-manager", Version: "0.1.1",
		Leaves: resourceLeaves},
	{Chart: "trust-anchor", Path: "consent-facade.deployment.resources", Subchart: "consent-facade", Version: "0.2.4",
		Leaves: resourceLeaves},
	{Chart: "trust-anchor", Path: "consent-facade.deployment.additionalVolumes", Subchart: "consent-facade", Version: "0.2.4"},
	{Chart: "trust-anchor", Path: "consent-facade.deployment.additionalVolumeMounts", Subchart: "consent-facade", Version: "0.2.4"},
	{Chart: "trust-anchor", Path: "consent-facade.ingress", Subchart: "consent-facade", Version: "0.2.4",
		Leaves: append([]string{"hosts[0].paths[0]", "hosts[0].paths[1]"}, ingressLeaves...)},
	{Chart: "trust-anchor", Path: "consent-facade.oid4vp", Subchart: "consent-facade", Version: "0.2.4",
		Leaves: []string{"enabled", "credentialsFolder", "holder.id", "holder.signatureAlgorithm", "clientId", "scopes",
			"signingKey.secretName", "credentials[0].secretName", "credentials[0].secretKey", "credentials[0].fileName",
			"trustAnchors[0]"}},
	{Chart: "trust-anchor", Path: "consent-facade.tmForum", Subchart: "consent-facade", Version: "0.2.4",
		Leaves: []string{"url"}},
	{Chart: "trust-anchor", Path: "consent-facade.truststore", Subchart: "consent-facade", Version: "0.2.4",
		Leaves: []string{"enabled", "caSecret.name"}},
	{Chart: "trust-anchor", Path: "consent-facade.selfUrl", Subchart: "consent-facade", Version: "0.2.4", Default: ""},
	{Chart: "trust-anchor", Path: "consent-manager.config.consentManagerUrl", Subchart: "dsc-consent-manager", Version: "0.1.1", Default: ""},
	{Chart: "trust-anchor", Path: "consent-manager.signingKeys.signingKeyFile", Subchart: "dsc-consent-manager", Version: "0.1.1",
		Default: "signing-key.jwk"},
	{Chart: "trust-anchor", Path: "consent-manager.identityProviders", Subchart: "dsc-consent-manager", Version: "0.1.1",
		Leaves: []string{"primary.issuer", "primary.discoveryUrl", "primary.audience", "primary.claims.userIdentifier",
			"primary.claims.participantIdentifier", "primary.claims.roles", "primary.roleMapping.user",
			"primary.roleMapping.participant", "primary.roleMapping.catalog"}},
	{Chart: "trust-anchor", Path: "consent-manager.serviceMonitor", Subchart: "dsc-consent-manager", Version: "0.1.1",
		Leaves: []string{"enabled"}},
}

// IsCondition reports whether path is one of the chart's dependency conditions, which Helm reads as on while unset.
func (k *ChartKeys) IsCondition(path string) bool {
	p, err := roundtrip.ParsePath(path)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(k.conditions, func(c roundtrip.Path) bool { return c.String() == p.String() })
}

// Has reports whether the chart declares path. The schema decides down to the first node that takes arbitrary keys;
// from there, and for a chart without a schema, the path must be in values.yaml or be (a prefix of) a condition.
func (k *ChartKeys) Has(path string) bool {
	p, err := roundtrip.ParsePath(path)
	if err != nil || len(p) == 0 {
		return false
	}
	if k.schema != nil {
		if open, ok := k.schemaResolves(p); !open {
			return ok
		}
	}
	return k.inValues(p) || k.inConditions(p)
}

// schemaResolves walks p through the schema. open is true when a node takes keys the schema does not list.
func (k *ChartKeys) schemaResolves(p roundtrip.Path) (open, ok bool) {
	node := k.schema
	for _, seg := range p {
		var next map[string]any
		if key, isKey := seg.Key(); isKey {
			props, _ := node["properties"].(map[string]any)
			next, _ = props[key].(map[string]any)
			if next == nil && node["additionalProperties"] == true {
				return true, false
			}
		} else {
			next, _ = node["items"].(map[string]any)
		}
		if next == nil {
			return false, false
		}
		node = next
	}
	return false, true
}

func (k *ChartKeys) inValues(p roundtrip.Path) bool {
	node := k.values
	for _, seg := range p {
		for node != nil && node.Kind == yaml.AliasNode {
			node = node.Alias
		}
		if node == nil {
			return false
		}
		var next *yaml.Node
		if key, isKey := seg.Key(); isKey && node.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(node.Content); i += 2 {
				if node.Content[i].Value == key {
					next = node.Content[i+1]
				}
			}
		} else if i, isIndex := seg.Index(); isIndex && node.Kind == yaml.SequenceNode && i < len(node.Content) {
			next = node.Content[i]
		}
		if next == nil {
			return false
		}
		node = next
	}
	return true
}

func (k *ChartKeys) inConditions(p roundtrip.Path) bool {
	for _, c := range k.conditions {
		if hasPathPrefix(c, p) {
			return true
		}
	}
	return false
}
