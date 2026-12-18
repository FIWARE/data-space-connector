package model

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
	bundles "github.com/FIWARE/data-space-connector/config-tool/model"
)

const (
	guardRepoRoot = "../../.."
	// guardGolden pins every corpus leaf the shipped guard refuses, one `file: path` per line.
	guardGolden = "testdata/guard/refused.txt"
	guardHead   = "chart: " + chart + "\nversion: 1.0.0\nrevision: 1\ntopLevelKeys: [keycloak]\n"
)

var updateGuard = flag.Bool("update-guard", false, "rewrite "+guardGolden)

// TestGuardVerdicts checks a hand-written list of corpus leaves against the shipped guard, independent of its patterns.
func TestGuardVerdicts(t *testing.T) {
	g := latestRolesBundle(t).Guard()
	for _, tc := range []struct {
		path    string
		refused bool
	}{
		{"keycloak.realm.clients[0].secret", true},                                // k3s/consumer.yaml:758
		{"keycloak.realm.clients[2].secret", true},                                // k3s/consent-trust-anchor.yaml:248
		{"apisix.routes[0].plugins.openid-connect.client_secret", true},           // k3s/consumer-auth.yaml:286
		{"vault.server.dev.devRootToken", true},                                   // values.yaml
		{"vault.hashicorp.token", true},                                           // values.yaml
		{"fdsc-edc.common.config.vault.hashicorp.token", true},                    // values.yaml
		{"extraManifests[3].stringData.sts-client-secret", true},                  // k3s/dsp-consumer.yaml:326
		{"extraManifests[0].data.password", true},                                 // a Secret manifest's payload
		{"identityhub.superuser.key", true},                                       // k3s/dsp-consumer.yaml:277
		{"decentralizedIam.odrlAuthorization.apisix.apisix.admin.adminKey", true}, // k3s/provider.yaml
		{"keycloak.signingKey.storePassword", true},                               // values.yaml
		{"keycloak.auth.adminPassword", true},                                     // *Password
		{"scorpio.ccs.env[0].valueFrom.secretKeyRef.key", false},                  // a key inside a Secret
		{"scorpio.ccs.env[0].valueFrom.secretKeyRef.name", false},                 // the Secret's name
		{"vault.paths.secret", false},                                             // the Vault KV path
		{"identityhub.credentialSync.key", false},                                 // not secret material
		{"keycloak.tls.secretName", false},                                        // a Secret's name
		{"keycloak.database.existingSecret", false},                               // a Secret's name
		{"decentralizedIam.vcAuthentication.vcverifier.m2m.tokenUrl", false},      // a URL
		{"marketplace.bizEcosystemLogicProxy.propagateToken", false},              // a switch
		{"keycloak.realm.clients[0].secret.name", false},                          // below a secret mapping
		{"identityhub.superuser", false},                                          // the mapping itself
		{"extraManifests[0].kind", false},                                         // outside the payload
		{"identityhub.env.POSTGRES_PASSWORD", true},                               // map-style env, values.yaml:3425
		{"identityhub.env.db_secret", true},                                       // case-insensitive
		{"rainbow.env.API_TOKEN", true},                                           // any env map
		{"keycloak.extraEnv.STORE_PASS", true},                                    // k3s/consumer-gaia-x.yaml:79
		{"identityhub.env.JAVA_TOOL_OPTIONS", false},                              // identityhub-deployment.yaml:30
		{"statusListServer.env.serverDomain", false},                              // values.yaml
		{"identityhub.envValueFrom.POSTGRES_PASSWORD", false},                     // a reference map
		{"identityhub.config.POSTGRES_PASSWORD", false},                           // not an env map
		// k3s/operators.yaml:32: an operator switch that *_secret would match, excluded by enable_*.
		{"decentralizedIam.vcAuthentication.postgres-operator.configKubernetes.enable_cross_namespace_secret", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			p, err := roundtrip.ParsePath(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if got := g.Refuses(p); got != tc.refused {
				t.Errorf("Refuses = %v, want %v", got, tc.refused)
			}
		})
	}
}

// TestGuardEnvVerdicts checks env-style list elements against the shipped guard: a guarded name refuses the element's
// literal value only.
func TestGuardEnvVerdicts(t *testing.T) {
	g := latestRolesBundle(t).Guard()
	for _, tc := range []struct {
		path, name string
		refused    bool
	}{
		{"tm-forum-api.additionalEnvVars[5].value", "POSTGRES_PASSWORD", true}, // AGENTS.md, TMForum on PostgreSQL
		{"scorpio.additionalEnvVars[0].value", "postgres_password", true},      // case-insensitive
		{"x.env[0].value", "CLIENT_SECRET", true},
		{"x.env[0].value", "VAULT_TOKEN", true},
		{"x.env[0].value", "S3_ACCESS_KEY", true},
		{"x.env[0].value", "BAE_LP_SIOP_PRIVATE_KEY_PEM", false}, // k3s/provider.yaml: a file path
		{"x.env[0].value", "GENERAL_NGSILDORQUERYKEY", false},    // values.yaml: a separator
		{"x.env[0].value", "TOKEN_URL", false},
		{"x.env[0].value", "SECRET_NAME", false},
		{"x.env[0].valueFrom", "POSTGRES_PASSWORD", false}, // a Secret reference
		{"x.env[0].name", "POSTGRES_PASSWORD", false},
		{"x.env.value", "POSTGRES_PASSWORD", false}, // not a list element
		{"x.env[0].value", "", false},
	} {
		t.Run(tc.path+"/"+tc.name, func(t *testing.T) {
			p, err := roundtrip.ParsePath(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if got := g.RefusesEnv(p, tc.name); got != tc.refused {
				t.Errorf("RefusesEnv = %v, want %v", got, tc.refused)
			}
		})
	}
}

// TestGuardGlobs checks the glob forms on a small guard.
func TestGuardGlobs(t *testing.T) {
	g, err := compileGuard(&OverrideGuard{
		SecretKeyPatterns: []string{"*Pass*", "key"},
		SecretPaths:       []string{"a.*.b", "c[*].**", "d.**.e"},
		ReferenceKeys:     []string{"keyRef", "c[*].name"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path    string
		refused bool
	}{
		{"x.myPassword", true},
		{"x.Pass", true},
		{"x.pass", false},
		{"x.key", true},
		{"x.keyRef", false},
		{"a.x.b", true},
		{"a.b", false},
		{"a.x.y.b", false},
		{"a[0].b", false},
		{"c[0]", true},
		{"c[1].x.y", true},
		{"c[1].name", false},
		{"c.x", false},
		{"d.e", true},
		{"d.x[2].y.e", true},
		{"d.x.f", false},
		{"items[0]", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			p, err := roundtrip.ParsePath(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if got := g.Refuses(p); got != tc.refused {
				t.Errorf("Refuses = %v, want %v", got, tc.refused)
			}
		})
	}
	if (Guard{}).Refuses(roundtrip.Path{roundtrip.Key("password")}) {
		t.Error("the zero Guard refuses a path")
	}
}

// TestGuardInvalid checks that a glob that does not parse fails the bundle load.
func TestGuardInvalid(t *testing.T) {
	for _, tc := range []struct {
		name, guard string
	}{
		{"pattern with a dot", "secretKeyPatterns: [a.b]"},
		{"empty pattern", `secretKeyPatterns: [""]`},
		{"empty path", `secretPaths: [""]`},
		{"empty segment", "secretPaths: [a..b]"},
		{"bad index", "secretPaths: [\"a[0].b\"]"},
		{"bare index", "referenceKeys: [\"[*]\"]"},
		{"env name with a dot", "secretEnvNames: [a.b]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := guardHead + "overrideGuard:\n  " + tc.guard + "\n"
			_, err := Versions(fstest.MapFS{"1.0.0/bundle.yaml": {Data: []byte(src)}})
			if err == nil || !strings.Contains(err.Error(), "overrideGuard") {
				t.Errorf("err = %v, want an overrideGuard error", err)
			}
		})
	}
}

// TestGuardCorpus pins the scalar leaves of the corpus the shipped guard refuses, so a widened or narrowed pattern
// shows in review. Run with -update-guard to rewrite the list.
func TestGuardCorpus(t *testing.T) {
	g := latestRolesBundle(t).Guard()
	files, err := filepath.Glob(filepath.Join(guardRepoRoot, "k3s", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	files = append(files,
		filepath.Join(guardRepoRoot, "charts", "data-space-connector", "values.yaml"),
		filepath.Join(guardRepoRoot, "charts", "trust-anchor", "values.yaml"))
	var got []string
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := roundtrip.Parse(src)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		rel, _ := filepath.Rel(guardRepoRoot, f)
		for _, l := range roundtrip.Classify(doc, nil) {
			if l.Node.Kind == yaml.ScalarNode && (g.Refuses(l.Path) || g.RefusesEnv(l.Path, envName(doc, l.Path))) {
				got = append(got, fmt.Sprintf("%s: %s", filepath.ToSlash(rel), l.Path))
			}
		}
	}
	slices.Sort(got)
	got = slices.Compact(got)
	text := strings.Join(got, "\n") + "\n"
	if *updateGuard {
		if err := os.WriteFile(guardGolden, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(guardGolden)
	if err != nil {
		t.Fatal(err)
	}
	wantLines := strings.Split(strings.TrimSpace(string(want)), "\n")
	for _, l := range got {
		if !slices.Contains(wantLines, l) {
			t.Errorf("newly refused: %s", l)
		}
	}
	for _, l := range wantLines {
		if !slices.Contains(got, l) {
			t.Errorf("no longer refused: %s", l)
		}
	}
}

// envName is the `name` scalar beside the leaf at p, "" when its parent holds none.
func envName(doc *roundtrip.Document, p roundtrip.Path) string {
	if len(p) == 0 {
		return ""
	}
	parent, err := doc.Lookup(p[:len(p)-1])
	if err != nil || parent.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == "name" {
			return parent.Content[i+1].Value
		}
	}
	return ""
}

// TestGuardFeatureSecretNames checks that every nameFrom of a feature secret or of its key rules is a reference key its
// bundle's guard lets a hand override set: it names a Secret or a key and holds no secret material.
func TestGuardFeatureSecretNames(t *testing.T) {
	got, err := Versions(bundles.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got {
		for _, f := range b.Features {
			for _, s := range f.Secrets {
				names := []string{s.NameFrom}
				for _, r := range s.KeyRules {
					names = append(names, r.NameFrom)
				}
				for _, name := range names {
					if name == "" {
						continue
					}
					t.Run(b.Chart+"/"+name, func(t *testing.T) {
						p, err := roundtrip.ParsePath(name)
						if err != nil {
							t.Fatal(err)
						}
						if b.Guard().Refuses(p) {
							t.Errorf("guard refuses %s, which names a Secret or a key", name)
						}
					})
				}
			}
		}
	}
}
