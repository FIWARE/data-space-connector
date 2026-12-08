package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Probe ids of the read-only cluster scan (ADR 0038). internal/cluster implements exactly these.
const (
	ProbeCertManager      = "certManager"
	ProbePostgresOperator = "postgresOperator"
	ProbeMongoOperator    = "mongoOperator"
	ProbeIngressClasses   = "ingressClasses"
	ProbeStorageClasses   = "storageClasses"
	ProbeOTel             = "otel"
	ProbeReleases         = "releases"
)

// AttrClusterIssuer is the certManager attribute listing the names of the ClusterIssuers found.
const AttrClusterIssuer = "clusterIssuer"

// DetectProbe is what a probe can feed into a bundle's detect: entry.
type DetectProbe struct {
	// FeedsMode is false for the detect-only probes, which no dependency may name.
	FeedsMode bool
	// Attributes are the values the probe can fill into an answer.
	Attributes []string
}

// DetectProbes is the closed probe vocabulary, keyed by probe id. Read-only.
var DetectProbes = map[string]DetectProbe{
	ProbeCertManager:      {FeedsMode: true, Attributes: []string{AttrClusterIssuer}},
	ProbePostgresOperator: {FeedsMode: true},
	ProbeMongoOperator:    {FeedsMode: true},
	ProbeIngressClasses:   {},
	ProbeStorageClasses:   {},
	ProbeOTel:             {FeedsMode: true},
	ProbeReleases:         {},
}

// Detect maps a cluster-scan probe to the mode of the dependency that declares it (ADR 0038).
type Detect struct {
	Probe string `yaml:"probe"`
	// Mode is pre-selected while only controllers of other releases, or unmanaged ones, are seen.
	Mode string `yaml:"mode"`
	// OwnRelease is pre-selected while the target release runs the controller, so an upgrade never removes it.
	OwnRelease string `yaml:"ownRelease"`
	// Answers maps a question of Mode to the probe attribute that fills it when exactly one value is found.
	Answers map[string]string `yaml:"answers"`
}

// checkDetect validates d's detect entry, if any, against the probe vocabulary and d's modes.
func checkDetect(d Dependency) error {
	e := d.Detect
	if e == nil {
		return nil
	}
	p, ok := DetectProbes[e.Probe]
	switch {
	case !ok:
		return fmt.Errorf("probe %q is not one of %s", e.Probe, strings.Join(slices.Sorted(maps.Keys(DetectProbes)), ", "))
	case !p.FeedsMode:
		return fmt.Errorf("probe %q is detect-only and feeds no mode", e.Probe)
	case e.OwnRelease == "":
		return fmt.Errorf("ownRelease is missing")
	}
	if _, ok := d.Mode(e.OwnRelease); !ok {
		return fmt.Errorf("ownRelease %q is no mode of the dependency", e.OwnRelease)
	}
	m, ok := d.Mode(e.Mode)
	if !ok {
		return fmt.Errorf("mode %q is no mode of the dependency", e.Mode)
	}
	for _, q := range slices.Sorted(maps.Keys(e.Answers)) {
		attr := e.Answers[q]
		i := slices.IndexFunc(m.Questions, func(o Question) bool { return o.ID == q })
		switch {
		case i < 0:
			return fmt.Errorf("answers: %q is no question of mode %s", q, e.Mode)
		case m.Questions[i].ReadOnly:
			return fmt.Errorf("answers: question %q is read-only", q)
		case !slices.Contains(p.Attributes, attr):
			return fmt.Errorf("answers: %s: probe %s offers no attribute %q", q, e.Probe, attr)
		}
	}
	return nil
}
