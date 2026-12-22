package profile

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"testing"
)

// hashPattern is the header form of a profile hash.
var hashPattern = regexp.MustCompile(`^` + HashPrefix + `[0-9a-f]{16}$`)

// answeredProfile is fullProfile with answers of every JSON-sensitive kind.
func answeredProfile() Profile {
	p := fullProfile()
	p.Answers = map[string]any{
		"domain.base": "example.org",
		"replicas":    3,
		"ratio":       1.5,
		"big":         1000000,
		"rows":        []any{map[string]any{"id": "a", "port": 8080}},
	}
	p.Infrastructure = map[string]InfraChoice{
		"postgres": {Mode: "external", Answers: map[string]any{"port.scorpio": 5432, "pool": 1000000}},
	}
	return p
}

func mustHash(t *testing.T, p Profile) string {
	t.Helper()
	h, err := Hash(p)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHashForm(t *testing.T) {
	if HashLen != len(mustHash(t, Profile{}))-len(HashPrefix) {
		t.Errorf("hash length differs from HashLen %d", HashLen)
	}
	if h := mustHash(t, answeredProfile()); !hashPattern.MatchString(h) {
		t.Errorf("Hash = %q, want %s", h, hashPattern)
	}
}

func TestHashEqual(t *testing.T) {
	base := mustHash(t, answeredProfile())
	fromJSON := func(t *testing.T, number bool) Profile {
		data, err := json.Marshal(answeredProfile())
		if err != nil {
			t.Fatal(err)
		}
		var p Profile
		if number {
			dec := json.NewDecoder(bytes.NewReader(data))
			dec.UseNumber()
			err = dec.Decode(&p)
		} else {
			err = json.Unmarshal(data, &p)
		}
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	tests := []struct {
		name string
		p    func(t *testing.T) Profile
	}{
		{"again", func(*testing.T) Profile { return answeredProfile() }},
		{"source ignored", func(*testing.T) Profile {
			p := answeredProfile()
			p.Source = &Source{File: "other.yaml", SHA256: sourceHash, Generated: []GeneratedRun{{"a", sourceHash}}}
			return p
		}},
		{"no source", func(*testing.T) Profile { p := answeredProfile(); p.Source = nil; return p }},
		{"decoded from JSON", func(t *testing.T) Profile { return fromJSON(t, false) }},
		{"decoded from JSON numbers", func(t *testing.T) Profile { return fromJSON(t, true) }},
		{"decoded from YAML", func(t *testing.T) Profile {
			data, err := Marshal(answeredProfile())
			if err != nil {
				t.Fatal(err)
			}
			p, err := Unmarshal(data)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mustHash(t, tt.p(t)); got != base {
				t.Errorf("Hash = %s, want %s", got, base)
			}
		})
	}
}

func TestHashChanges(t *testing.T) {
	base := mustHash(t, answeredProfile())
	tests := []struct {
		name   string
		mutate func(p *Profile)
	}{
		{"answer value", func(p *Profile) { p.Answers["domain.base"] = "example.com" }},
		{"answer number", func(p *Profile) { p.Answers["replicas"] = 4 }},
		{"answer added", func(p *Profile) { p.Answers["extra"] = true }},
		{"nested row", func(p *Profile) { p.Answers["rows"] = []any{map[string]any{"id": "b", "port": 8080}} }},
		{"target", func(p *Profile) { p.Target.Namespace = "other" }},
		{"infrastructure answer", func(p *Profile) { p.Infrastructure["postgres"].Answers["pool"] = 2000000 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := answeredProfile()
			tt.mutate(&p)
			if mustHash(t, p) == base {
				t.Error("hash did not change")
			}
		})
	}
}

func TestHashLeavesProfileAlone(t *testing.T) {
	p := answeredProfile()
	mustHash(t, p)
	if p.Source == nil {
		t.Error("Hash cleared the caller's source")
	}
	if _, ok := p.Answers["replicas"].(int); !ok {
		t.Errorf("replicas = %T, want int", p.Answers["replicas"])
	}
	if v := p.Infrastructure["postgres"].Answers["pool"]; v != 1000000 {
		t.Errorf("infrastructure pool = %T %v, want int 1000000", v, v)
	}
}

func TestSourceGeneratedRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		runs []GeneratedRun
	}{
		{"with runs", []GeneratedRun{{"keycloak", sourceHash}, {"a.b", sourceHash}}},
		{"without runs", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := fullProfile()
			p.Source.Generated = tt.runs
			data, err := Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			back, err := Unmarshal(data)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(back.Source.Generated, tt.runs) {
				t.Errorf("generated = %v, want %v", back.Source.Generated, tt.runs)
			}
			if tt.runs == nil && regexp.MustCompile(`generated:`).Match(data) {
				t.Errorf("an empty generated list is written:\n%s", data)
			}
		})
	}
}
