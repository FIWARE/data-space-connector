package render

import (
	"testing"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// TestTreeOwner checks that a path is attributed to an answer only when that answer alone wrote every leaf below it.
func TestTreeOwner(t *testing.T) {
	const (
		replicas = "dsp.edc.identityhubReplicas"
		domain   = "domain.base"
	)
	owned := func(path, answer string) Leaf {
		return Leaf{Path: mustPath(t, path), Provenance: Provenance{Answers: []string{answer}}}
	}
	with := func(l Leaf, edit func(*Provenance)) Leaf {
		edit(&l.Provenance)
		return l
	}
	tests := []struct {
		name   string
		leaves []Leaf
		path   string
		want   string
	}{
		{"one leaf", []Leaf{owned("a.b", replicas)}, "a.b", replicas},
		{"mapping of one answer", []Leaf{owned("a.b", domain), owned("a.c[0]", domain), owned("x", replicas)}, "a", domain},
		{"mapping of two answers", []Leaf{owned("a.b", domain), owned("a.c", replicas)}, "a", ""},
		{"owned next to a hand-set leaf", []Leaf{owned("a.b", domain),
			with(owned("a.c", domain), func(p *Provenance) { p.Pinned = true })}, "a", ""},
		{"owned next to a loaded element", []Leaf{owned("a[0].b", domain),
			with(owned("a[1].b", domain), func(p *Provenance) { p.Origin = OriginLoaded })}, "a", ""},
		{"pinned leaf", []Leaf{with(owned("a.b", domain), func(p *Provenance) { p.Pinned = true })}, "a.b", ""},
		{"multi-answer leaf", []Leaf{with(owned("a.b", domain), func(p *Provenance) { p.Answers = append(p.Answers, replicas) })}, "a.b", ""},
		{"const leaf", []Leaf{with(owned("a.b", domain), func(p *Provenance) { p.Answers = []string{} })}, "a.b", ""},
		{"empty mapping", []Leaf{owned("a.b", domain)}, "c", ""},
		{"sibling with a shared prefix", []Leaf{owned("ab", domain)}, "a", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Tree{Leaves: tt.leaves}.Owner(mustPath(t, tt.path))
			if got != tt.want || ok != (tt.want != "") {
				t.Errorf("Owner(%s) = %q, %t; want %q", tt.path, got, ok, tt.want)
			}
		})
	}
	if got, ok := (Tree{Leaves: []Leaf{owned("a", domain)}}).Owner(roundtrip.Path{}); !ok || got != domain {
		t.Errorf("Owner(root) = %q, %t; want %q", got, ok, domain)
	}
}
