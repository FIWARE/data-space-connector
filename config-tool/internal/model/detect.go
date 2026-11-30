package model

// Probe ids of the read-only cluster scan (ADR 0028). internal/cluster implements exactly these.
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
	ProbeOTel:             {},
	ProbeReleases:         {},
}
