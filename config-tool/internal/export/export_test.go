package export

import (
	"bytes"
	"math/rand"
	"slices"
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Tests of the writer (ADR 0051). Every case generates through the CLI's pipeline (helpers_test.go).

// shuffleRuns is how often determinism rebuilds the profile's maps in a random order.
const shuffleRuns = 20

// genCase is a profile and the file it is generated onto (nil: a new file).
type genCase struct {
	name string
	p    func(t *testing.T, e env) profile.Profile
	src  func(t *testing.T) []byte
}

// genCases are the profiles the generic properties are checked on.
func genCases() []genCase {
	provider := func(t *testing.T, e env) profile.Profile { return readProfile(t, providerProfile) }
	return []genCase{
		{name: "target only, new file", p: func(t *testing.T, e env) profile.Profile { return e.targetProfile() }},
		{name: "provider role, new file", p: func(t *testing.T, e env) profile.Profile {
			return e.withRole(t, e.targetProfile(), model.RoleProvider)
		}},
		{name: "provider answers, new file", p: provider},
		{name: "provider answers onto provider.yaml", p: provider,
			src: func(t *testing.T) []byte { return readFile(t, providerValues) }},
		{name: "provider role and answers onto provider.yaml", p: func(t *testing.T, e env) profile.Profile {
			return e.withRole(t, readProfile(t, providerProfile), model.RoleProvider)
		}, src: func(t *testing.T) []byte { return readFile(t, providerValues) }},
	}
}

// source is c's source file, nil for a new file.
func (c genCase) source(t *testing.T) []byte {
	if c.src == nil {
		return nil
	}
	return c.src(t)
}

func TestGenerateDeterministic(t *testing.T) {
	e := providerEnv(t)
	for _, c := range genCases() {
		t.Run(c.name, func(t *testing.T) {
			p, src := c.p(t, e), c.source(t)
			want, _ := e.generate(t, p, src)
			rng := rand.New(rand.NewSource(1))
			for range shuffleRuns {
				got, _ := e.generate(t, shuffled(p, rng), src)
				if !bytes.Equal(got.Bytes, want.Bytes) {
					t.Fatalf("shuffled profile gave other bytes:\n%s", lineDiff(want.Bytes, got.Bytes))
				}
				if !slices.EqualFunc(got.Source.Generated, want.Source.Generated, func(a, b profile.GeneratedRun) bool { return a == b }) {
					t.Fatalf("records differ: %v vs %v", got.Source.Generated, want.Source.Generated)
				}
			}
		})
	}
}

func TestGenerateIdempotent(t *testing.T) {
	e := providerEnv(t)
	for _, c := range genCases() {
		t.Run(c.name, func(t *testing.T) {
			first, p := e.generate(t, c.p(t, e), c.source(t))
			second, _ := e.generate(t, p, first.Bytes)
			if !bytes.Equal(first.Bytes, second.Bytes) {
				t.Fatalf("second generate changed the file:\n%s", lineDiff(first.Bytes, second.Bytes))
			}
			if len(second.Retired) != 0 {
				t.Errorf("second generate retired %v", second.Retired)
			}
		})
	}
}

func TestGenerateHeader(t *testing.T) {
	e := providerEnv(t)
	for _, c := range genCases() {
		t.Run(c.name, func(t *testing.T) {
			p := c.p(t, e)
			out, _ := e.generate(t, p, c.source(t))
			d, err := roundtrip.Parse(out.Bytes)
			if err != nil {
				t.Fatal(err)
			}
			h := d.Header()
			hash, err := profile.Hash(p)
			if err != nil {
				t.Fatal(err)
			}
			want := roundtrip.Header{ToolVersion: testToolVersion, ChartVersion: e.b.Version, Profile: testProfileName, ProfileHash: hash}
			if h != want {
				t.Errorf("header %+v, want %+v", h, want)
			}
		})
	}
}

// shuffled is p with its maps rebuilt in an order drawn from rng.
func shuffled(p profile.Profile, rng *rand.Rand) profile.Profile {
	p.Answers = shuffledMap(p.Answers, rng)
	p.Features = shuffledMap(p.Features, rng)
	p.Infrastructure = shuffledMap(p.Infrastructure, rng)
	p.Secrets = shuffledMap(p.Secrets, rng)
	return p
}

// shuffledMap copies m inserting its keys in an order drawn from rng; nil stays nil.
func shuffledMap[V any](m map[string]V, rng *rand.Rand) map[string]V {
	if m == nil {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	rng.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	out := make(map[string]V, len(m))
	for _, k := range keys {
		out[k] = m[k]
	}
	return out
}

// lineDiff shows the changed lines of before and after for a failure message.
func lineDiff(before, after []byte) string {
	var b bytes.Buffer
	for _, l := range Diff(before, after) {
		switch l.Op {
		case DiffDelete:
			b.WriteString("- " + l.Text + "\n")
		case DiffInsert:
			b.WriteString("+ " + l.Text + "\n")
		}
	}
	return b.String()
}
