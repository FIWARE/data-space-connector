package cluster

import (
	"context"
)

// The OpenTelemetry operator's group versions: collectors serve v1beta1, the other resources v1alpha1.
var otelGroupVersions = []struct{ groupVersion, version string }{
	{"opentelemetry.io/v1beta1", "v1beta1"},
	{"opentelemetry.io/v1alpha1", "v1alpha1"},
}

// probeOTel reports every resource the opentelemetry.io group serves, per version.
func probeOTel(ctx context.Context, c Clients, _ ScanOptions) ProbeResult {
	result := ProbeResult{Status: StatusNotFound}
	for _, gv := range otelGroupVersions {
		served, err := servedResources(ctx, c.Discovery, gv.groupVersion)
		if err != nil {
			return failure(err)
		}
		for _, name := range served {
			result.Status = StatusFound
			result.Items = append(result.Items, Finding{Kind: KindResource, Name: name, Version: gv.version})
		}
	}
	return result
}
