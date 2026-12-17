// Package bundles embeds the question-model bundle of every supported chart version. It is not
// named model so that importers of both it and internal/model need no import alias.
package bundles

import "embed"

// FS holds <chart-version>/bundle.yaml for each supported chart version, and under <chart-version>/chart/ the copies
// `make chart-sync` takes of the chart at HEAD (values.yaml, values.schema.json when it has one, Chart.yaml, VERSION).
//
//go:embed */bundle.yaml */chart/*
var FS embed.FS
