package render

import (
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

const (
	trustAnchorProfile = fixtureDir + "/trust-anchor.dscprofile.yaml"
	// consentComponentsValues is layered over trustAnchorValues by the k3s `consent` profile.
	consentComponentsValues = "../../../k3s/consent-trust-anchor-components.yaml"
	trustAnchorVersion      = "1.3.6"
	consentAuthority        = "consent.authority"
	// authorityDomain hosts the consent authority in k3s, apart from the reference domain.
	authorityDomain = "dataspace-authority.org"
	authorityTLS    = authorityDomain + "-tls"
)

// taReferenceValues is what the fixture's reference answers are in k3s/trust-anchor.yaml.
var taReferenceValues = map[string]any{domainBase: referenceDomain, "resources.profile": "development"}

// consentAnswers answers every consent.authority question and pins the two authority hosts off the reference domain.
var consentAnswers = map[string]any{
	consentAuthority + ".issuer":                   "https://verifier." + authorityDomain,
	consentAuthority + ".discoveryUrl":             "https://verifier." + authorityDomain + "/services/consent-manager/.well-known/openid-configuration",
	consentAuthority + ".audience":                 "consent-manager",
	consentAuthority + ".contractServiceUrl":       "http://consent-facade.trust-anchor.svc.cluster.local:8080",
	consentAuthority + ".userClaim":                []any{"sub"},
	consentAuthority + ".participantClaim":         []any{"participant_id"},
	consentAuthority + ".rolesClaim":               []any{"roles"},
	consentAuthority + ".userRole":                 "UserCredential",
	consentAuthority + ".participantRole":          "MembershipCredential",
	consentAuthority + ".catalogRole":              "consent-catalog",
	consentAuthority + ".tmForumUrl":               "https://mp-tmf-api." + referenceDomain,
	consentAuthority + ".holderDid":                didWebMethod + ":" + authorityDomain,
	consentAuthority + ".clientId":                 "tmf-api",
	consentAuthority + ".scopes":                   []any{"default"},
	consentAuthority + ".signatureAlgorithm":       "ECDH-ES",
	consentAuthority + ".signingKeySecret":         authorityTLS,
	consentAuthority + ".operatorCredentialSecret": "vc-operator-credential",
	consentAuthority + ".managerClients": []any{map[string]any{
		"namespace": "provider", "podLabels": map[string]any{"app.kubernetes.io/name": "apisix"},
	}},
	"ca.privateSecret":    authorityTLS,
	"host.consentManager": "consent-manager." + authorityDomain,
	"host.consentFacade":  "consent-facade." + authorityDomain,
}

// taExclusion is a leaf of the reference file or of the render that no story writes, or writes differently.
type taExclusion struct {
	pattern *regexp.Regexp
	story   string
	reason  string
}

// k3sAnnotations are the k3s-only ingress annotations no story owns, as in the provider.
const k3sAnnotations = `\.annotations\."(traefik\.ingress\.kubernetes\.io/router\.tls|cert-manager\.io/private-key-algorithm)"$`

var taExclusions = []taExclusion{
	{regexp.MustCompile(`^trusted-issuers-list\.ingress\.(tir|til)` + k3sAnnotations),
		"none", "k3s-only annotations: Traefik's TLS router switch and the demo's ECDSA key"},
	{regexp.MustCompile(`^trusted-issuers-list\.ingress\.(tir|til)\.tls\[`),
		"US-4.1", "the tool always writes the cert-manager tls block, which k3s leaves to Traefik's default certificate"},
}

var consentExclusions = append(slices.Clone(taExclusions),
	taExclusion{regexp.MustCompile(`^consent-manager\.config\.extraEnv\.`),
		"US-3.6", "the k3s squid egress: US-3.6 models the proxy for the DSC chart only, and no option disables TLS verification"},
	taExclusion{regexp.MustCompile(`^consent-facade\.oid4vp\.proxy\.`),
		"US-3.6", "the k3s squid egress, which k3s needs because *.nip.io resolves to 127.0.0.1 inside pods"},
	taExclusion{regexp.MustCompile(`^consent-facade\.deployment\.(podSecurityContext|securityContext)\.`),
		"none", "the image's uid 185 is not a user answer; a facade chart default gap"},
	taExclusion{regexp.MustCompile(`^consent-manager\.deployment\.replicaCount$`),
		"US-3.5", "no story asks for replicas; US-3.5 sizes resources only"},
	taExclusion{regexp.MustCompile(`^consent-facade\.ingress` + k3sAnnotations),
		"none", "k3s-only annotations: Traefik's TLS router switch and the demo's ECDSA key"},
)

// flattenInto adds every scalar below v to leaves, keyed by its path string; an empty map or list counts as a leaf.
func flattenInto(leaves map[string]any, p roundtrip.Path, v any) {
	switch n := v.(type) {
	case map[string]any:
		if len(n) == 0 {
			leaves[p.String()] = n
		}
		for k, c := range n {
			flattenInto(leaves, append(slices.Clone(p), roundtrip.Key(k)), c)
		}
	case []any:
		if len(n) == 0 {
			leaves[p.String()] = n
		}
		for i, c := range n {
			flattenInto(leaves, append(slices.Clone(p), roundtrip.Index(i)), c)
		}
	default:
		leaves[p.String()] = v
	}
}

// layeredLeaves reads files as Helm layers them with -f: maps merge, later scalars and lists win.
func layeredLeaves(t *testing.T, files ...string) map[string]any {
	t.Helper()
	merged := map[string]any{}
	for _, f := range files {
		merged = mergeValues(merged, readValues(t, f))
	}
	leaves := map[string]any{}
	flattenInto(leaves, roundtrip.Path{}, merged)
	return leaves
}

func mergeValues(base, over map[string]any) map[string]any {
	out := maps.Clone(base)
	for k, v := range over {
		bm, bok := out[k].(map[string]any)
		om, ook := v.(map[string]any)
		if bok && ook {
			out[k] = mergeValues(bm, om)
			continue
		}
		out[k] = v
	}
	return out
}

// sameScalar compares a rendered value with a file value; a string renders as written, so "300m" equals "300m"
// but never 300.
func sameScalar(got, want any) bool {
	return reflect.DeepEqual(got, want) || fmt.Sprint(got) == fmt.Sprint(want) && reflect.TypeOf(got) == reflect.TypeOf(want)
}

// taReproduction is one trust-anchor reference: its layered files and the toggles and answers that reproduce them.
type taReproduction struct {
	name       string
	files      []string
	toggles    map[string]bool
	answers    map[string]any
	exclusions []taExclusion
}

// TestTrustAnchorReproduction renders the Operator fixture and demands, leaf by leaf, that the render and the k3s
// reference files agree: each file leaf is rendered or excluded, each rendered leaf is in the file or the chart
// default. A stale exclusion row fails.
func TestTrustAnchorReproduction(t *testing.T) {
	bs := shippedBundles(t)
	defaults := map[string]any{}
	flattenInto(defaults, roundtrip.Path{}, readValues(t, chartsDir+trustAnchor+"/values.yaml"))
	rows := []taReproduction{
		{name: "trust-anchor", files: []string{trustAnchorValues}, exclusions: taExclusions},
		{name: "consent", files: []string{trustAnchorValues, consentComponentsValues},
			toggles: map[string]bool{consentAuthority: true}, answers: consentAnswers, exclusions: consentExclusions},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			p, err := profile.ReadFile(trustAnchorProfile)
			if err != nil {
				t.Fatal(err)
			}
			if p.Model.Chart != trustAnchor || p.Model.Version != trustAnchorVersion {
				t.Fatalf("%s models %s@%s, want %s@%s", trustAnchorProfile, p.Model.Chart, p.Model.Version, trustAnchor, trustAnchorVersion)
			}
			for id, want := range taReferenceValues {
				if got := p.Answers[id]; got != want {
					t.Fatalf("%s answers %s = %v, want %v", trustAnchorProfile, id, got, want)
				}
			}
			p = toggled(t, bs, p, row.toggles)
			for id, v := range row.answers {
				p.Answers[id] = v
			}
			if errs := p.Validate(bs); len(errs) > 0 {
				t.Fatalf("profile is invalid: %v", errs)
			}
			rendered := map[string]any{}
			from := map[string]string{}
			for _, l := range renderRole(t, bs, p, "").Leaves {
				leaves := map[string]any{}
				flattenInto(leaves, l.Path, l.Value)
				for k, v := range leaves {
					rendered[k], from[k] = v, l.Provenance.Foundation
				}
			}
			file := layeredLeaves(t, row.files...)
			hits := make([]int, len(row.exclusions))
			excluded := func(path string) bool {
				i := slices.IndexFunc(row.exclusions, func(e taExclusion) bool { return e.pattern.MatchString(path) })
				if i >= 0 {
					hits[i]++
				}
				return i >= 0
			}
			for _, path := range slices.Sorted(maps.Keys(file)) {
				got, ok := rendered[path]
				switch {
				case ok && sameScalar(got, file[path]):
				case excluded(path):
				case !ok:
					t.Errorf("%s = %#v in the reference is not rendered", path, file[path])
				default:
					t.Errorf("%s from %s = %#v, the reference has %#v", path, from[path], got, file[path])
				}
			}
			for _, path := range slices.Sorted(maps.Keys(rendered)) {
				if _, ok := file[path]; ok {
					continue
				}
				if def, ok := defaults[path]; ok && sameScalar(rendered[path], def) {
					continue
				}
				if !excluded(path) {
					t.Errorf("%s from %s = %#v is neither in the reference nor the chart default", path, from[path], rendered[path])
				}
			}
			for i, e := range row.exclusions {
				if hits[i] == 0 {
					t.Errorf("exclusion %s (%s) matches no leaf; drop the stale row", e.pattern, e.story)
				}
			}
		})
	}
}
