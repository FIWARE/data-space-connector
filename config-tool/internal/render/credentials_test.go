package render

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
)

const (
	// sentinelPortBase numbers the port sentinels; five digits, so no sentinel contains another.
	sentinelPortBase = 40001
	// jdbcSkeleton is what remains of the PAP's JDBC URL once its sentinels are cut out.
	jdbcSkeleton = "jdbc:postgresql://:/"
	// passwordSuffix and tokenSuffix end a key that would hold a credential, as opposed to a key name
	// (passwordKey, secretKey, existingSecretTokenKey).
	passwordSuffix = "password"
	tokenSuffix    = "token"
)

// credentialFreeTypes are the only answer types an external question may have: none of them can hold a credential.
var credentialFreeTypes = []model.FoundationType{
	model.TypeHostname, model.TypePort, model.TypeDBName, model.TypeMongoDatabase, model.TypeMongoUser,
	model.TypeSecretName, model.TypeChoice, model.TypeURL, model.TypeSecretKey, model.TypeRealm, model.TypeBool,
}

// declaredConstants are the const leaves external writes: the switches, the Secret key names, the keys of the
// env elements, the chosen protocol and a bool answer as element text.
var declaredConstants = []any{true, false, "password", "username", "DBPORT", "DBNAME",
	"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_PROTOCOL", "OTEL_EXPORTER_OTLP_INSECURE",
	"QUARKUS_OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "QUARKUS_OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "grpc", "true"}

// sentinels hands out distinct, valid values per answer type and remembers them.
type sentinels struct {
	strs  []string
	ports map[int]bool
	next  int
}

// of returns a fresh sentinel of type typ for the answer id.
func (s *sentinels) of(t *testing.T, typ model.FoundationType, id string) string {
	t.Helper()
	s.next++
	var v string
	switch typ {
	case model.TypeHostname:
		v = fmt.Sprintf("h%d.sentinel.test", s.next)
	case model.TypePort:
		p := sentinelPortBase + s.next
		s.ports[p] = true
		v = strconv.Itoa(p)
	case model.TypeDBName, model.TypeMongoDatabase, model.TypeMongoUser:
		v = fmt.Sprintf("sentinel_n%d_", s.next)
	case model.TypeSecretName:
		v = fmt.Sprintf("sentinel-s%d-", s.next)
	case model.TypeURL:
		v = fmt.Sprintf("https://u%d.sentinel.test", s.next)
	case model.TypeSecretKey, model.TypeRealm:
		v = fmt.Sprintf("sentinel.k%d.", s.next)
	default:
		t.Fatalf("%s: no sentinel for type %s", id, typ)
	}
	s.strs = append(s.strs, v)
	return v
}

// derived reports whether v is a sentinel, a port sentinel as int, or a string built only from sentinels and
// jdbcSkeleton.
func (s *sentinels) derived(v any) bool {
	switch v := v.(type) {
	case int:
		return s.ports[v]
	case string:
		if v == "" {
			return false
		}
		rest := v
		for _, x := range s.strs {
			rest = strings.ReplaceAll(rest, x, "")
		}
		return rest == "" || rest == jdbcSkeleton
	}
	return false
}

// sentinelAnswers answers every question of dep's external mode, per row included, with a sentinel, and each choice
// or bool with choices.
func sentinelAnswers(t *testing.T, dep model.Dependency, choices map[string]any, s *sentinels) map[string]any {
	t.Helper()
	i := slices.IndexFunc(dep.Modes, func(m model.Mode) bool { return m.ID == model.ModeExternal })
	if i < 0 {
		t.Fatalf("%s has no external mode", dep.ID)
	}
	m := dep.Modes[i]
	answers := map[string]any{}
	for _, q := range m.Questions {
		if q.Type == model.TypeChoice || q.Type == model.TypeBool {
			answers[q.ID] = choices[q.ID]
			continue
		}
		answers[q.ID] = s.of(t, q.Type, q.ID)
	}
	for _, c := range dep.Components {
		for _, q := range m.PerComponent {
			if len(c.Questions) > 0 && !slices.Contains(c.Questions, q.ID) {
				continue
			}
			id := q.ID + "." + c.ID
			answers[id] = s.of(t, q.Type, id)
		}
	}
	return answers
}

// TestExternalTakesNoCredentials pins US-4.2's and US-4.5's rule that the tool never asks for, stores or renders a
// password or token: every question is of a credential-free type, and with every answer a sentinel, nothing else
// reaches the profile bytes or the values but values derived from them and the declared constants.
func TestExternalTakesNoCredentials(t *testing.T) {
	b := providerBundle(t)
	tests := []struct {
		name    string
		dep     string
		choices map[string]any
	}{
		{"postgres per component", postgres, map[string]any{"layout": layoutPer, "postgis": "yes"}},
		{"postgres shared", postgres, map[string]any{"layout": layoutShared, "postgis": "no"}},
		{"mongo", mongo, nil},
		{"vault", vault, nil},
		{"otlp", otlp, map[string]any{"protocol": "grpc", "insecure": true}},
		{"keycloak", keycloakDep, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dep, ok := b.Dependency(tc.dep)
			if !ok {
				t.Fatalf("no dependency %s", tc.dep)
			}
			for _, m := range dep.Modes {
				for _, q := range slices.Concat(m.Questions, m.PerComponent) {
					if !slices.Contains(credentialFreeTypes, q.Type) {
						t.Errorf("%s/%s question %s has type %s, want one of %v", tc.dep, m.ID, q.ID, q.Type, credentialFreeTypes)
					}
				}
			}

			s := &sentinels{ports: map[int]bool{}}
			answers := sentinelAnswers(t, dep, tc.choices, s)
			p := profile.Profile{
				Target:         profile.Target{Namespace: infraNS, ReleaseName: pgRelease},
				Infrastructure: map[string]profile.InfraChoice{tc.dep: {Mode: model.ModeExternal, Answers: answers}},
			}
			tree, err := Render(b, p, Options{})
			if err != nil {
				t.Fatal(err)
			}
			prefix := model.InfraIDPrefix + tc.dep + "."
			rendered := 0
			for _, l := range tree.Leaves {
				// Base elements of a keyed list are the chart's, kept around the dependency's own elements.
				if !strings.HasPrefix(l.Provenance.Foundation, prefix) || l.Provenance.Origin != "" {
					continue
				}
				rendered++
				path := l.Path.String()
				if !s.derived(l.Value) && !slices.Contains(declaredConstants, l.Value) {
					t.Errorf("%s = %#v is neither derived from an answer nor a declared constant", path, l.Value)
				}
				k, _ := l.Path[len(l.Path)-1].Key()
				if k := strings.ToLower(k); strings.HasSuffix(k, passwordSuffix) || strings.HasSuffix(k, tokenSuffix) {
					t.Errorf("%s = %#v: a credential key receives a value", path, l.Value)
				}
			}
			if rendered == 0 {
				t.Fatal("external rendered no leaf")
			}

			raw, err := profile.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			if secrets, _ := doc["secrets"].(map[string]any); len(secrets) != 0 {
				t.Errorf("profile secrets = %v, want none", secrets)
			}
			infra, _ := doc["infrastructure"].(map[string]any)
			choice, _ := infra[tc.dep].(map[string]any)
			if choice["mode"] != model.ModeExternal {
				t.Errorf("profile mode = %v, want %s", choice["mode"], model.ModeExternal)
			}
			saved, _ := choice["answers"].(map[string]any)
			if len(saved) != len(answers) {
				t.Errorf("profile holds %d answers, want the %d given", len(saved), len(answers))
			}
			for id, v := range saved {
				if id := strings.ToLower(id); strings.HasSuffix(id, passwordSuffix) || strings.HasSuffix(id, tokenSuffix) {
					t.Errorf("profile answer %s: a credential field", id)
				}
				if v != tc.choices[id] && !s.derived(v) {
					t.Errorf("profile answer %s = %#v is neither a sentinel nor a chosen option", id, v)
				}
			}
		})
	}
}
