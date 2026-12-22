package profile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"math"
)

const (
	// HashLen is the number of hex digits of the profile digest a generated file's header carries.
	HashLen = 16
	// HashPrefix names the digest in the header's profile hash.
	HashPrefix = "sha256:"
)

// Hash is the profile hash of a generated file's header (ADR 0051 § 4): HashPrefix plus the first HashLen hex
// digits of the SHA-256 of Marshal(p) with Source cleared, so recording a write does not change it. Numbers in
// answers and infrastructure answers are normalised first, so a profile decoded from JSON hashes like the same
// profile decoded from YAML.
func Hash(p Profile) (string, error) {
	p.Source = nil
	p.Answers = normaliseAnswers(p.Answers)
	if p.Infrastructure != nil {
		infra := make(map[string]InfraChoice, len(p.Infrastructure))
		for dep, c := range p.Infrastructure {
			c.Answers = normaliseAnswers(c.Answers)
			infra[dep] = c
		}
		p.Infrastructure = infra
	}
	data, err := Marshal(p)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return HashPrefix + hex.EncodeToString(sum[:])[:HashLen], nil
}

// normaliseAnswers returns a copy of answers with normaliseNumbers applied to each value; nil stays nil.
func normaliseAnswers(answers map[string]any) map[string]any {
	if answers == nil {
		return nil
	}
	out := make(map[string]any, len(answers))
	for id, v := range answers {
		out[id] = normaliseNumbers(v)
	}
	return out
}

// normaliseNumbers returns v with every whole number as an int64 and every other number as a float64, since
// Marshal writes a whole float64 unlike the int YAML decodes it to; maps and lists are copied, never changed in place.
func normaliseNumbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return normaliseNumbers(i)
		}
		if f, err := t.Float64(); err == nil {
			return normaliseNumbers(f)
		}
		return t.String()
	case float64:
		if t == math.Trunc(t) && t >= math.MinInt64 && t < math.MaxInt64 {
			return int64(t)
		}
		return t
	case float32:
		return normaliseNumbers(float64(t))
	case int:
		return int64(t)
	case int32:
		return int64(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = normaliseNumbers(e)
		}
		return out
	case map[string]any:
		out := maps.Clone(t)
		for k, e := range out {
			out[k] = normaliseNumbers(e)
		}
		return out
	}
	return v
}
