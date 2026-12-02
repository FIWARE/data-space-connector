package cluster

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// The OpenTelemetry operator's group versions: collectors serve v1beta1, the other resources v1alpha1.
var otelGroupVersions = []struct{ groupVersion, version string }{
	{"opentelemetry.io/v1beta1", "v1beta1"},
	{"opentelemetry.io/v1alpha1", "v1alpha1"},
}

// otelSelector matches the controller Deployment of the upstream opentelemetry-operator chart (0.128.0).
const otelSelector = "app.kubernetes.io/name=opentelemetry-operator,app.kubernetes.io/component=controller-manager"

var otelOperator = operator{selector: otelSelector}

// probeOTel reports every resource the opentelemetry.io group serves, per version, and then the operator's
// controllers. A denied Deployment list keeps it Found without a controller, as in probeOperator.
func probeOTel(ctx context.Context, c Clients, opts ScanOptions) ProbeResult {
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
	if result.Status != StatusFound {
		return result
	}
	items, err := controllers(ctx, c, opts, otelOperator)
	switch {
	case apierrors.IsForbidden(err):
		result.Denied = append(result.Denied, DeploymentsResource)
	case err != nil:
		return failure(err)
	}
	result.Items = append(result.Items, items...)
	return result
}
