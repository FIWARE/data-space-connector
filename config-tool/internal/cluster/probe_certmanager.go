package cluster

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Upstream signature of cert-manager, verified in ADR 0038.
const (
	certManagerGroup        = "cert-manager.io"
	certManagerVersion      = "v1"
	clusterIssuersResource  = "clusterissuers"
	issuersResource         = "issuers"
	certManagerSelector     = "app.kubernetes.io/name=cert-manager,app.kubernetes.io/component=controller"
	readyCondition          = "Ready"
	conditionTrue           = "True"
	conditionFalse          = "False"
	conditionTypeField      = "type"
	conditionStatusField    = "status"
	issuerConditionsField   = "conditions"
	issuerStatusField       = "status"
	certManagerGroupVersion = certManagerGroup + "/" + certManagerVersion
)

var certManager = operator{
	groupVersion: certManagerGroupVersion, resource: clusterIssuersResource, selector: certManagerSelector,
}

// probeCertManager adds the ClusterIssuers and Issuers to the operator probe. A denied issuer list
// is one more Denied part of a Found probe.
func probeCertManager(ctx context.Context, c Clients, opts ScanOptions) ProbeResult {
	result := probeOperator(ctx, c, opts, certManager)
	if result.Status != StatusFound {
		return result
	}
	for _, list := range []struct {
		resource string
		kind     string
	}{{clusterIssuersResource, KindClusterIssuer}, {issuersResource, KindIssuer}} {
		gvr := schema.GroupVersionResource{Group: certManagerGroup, Version: certManagerVersion, Resource: list.resource}
		items, err := c.Dynamic.Resource(gvr).List(ctx, metav1.ListOptions{})
		switch {
		case apierrors.IsForbidden(err):
			result.Denied = append(result.Denied, list.resource+"."+certManagerGroup)
			continue
		case err != nil:
			return failure(err)
		}
		for _, item := range items.Items {
			result.Items = append(result.Items, Finding{
				Kind:      list.kind,
				Name:      item.GetName(),
				Namespace: item.GetNamespace(),
				State:     readiness(item),
			})
		}
	}
	return result
}

// readiness reads an issuer's Ready condition; empty when it reports none.
func readiness(item unstructured.Unstructured) string {
	conditions, _, _ := unstructured.NestedSlice(item.Object, issuerStatusField, issuerConditionsField)
	for _, c := range conditions {
		cond, ok := c.(map[string]any)
		if !ok || cond[conditionTypeField] != readyCondition {
			continue
		}
		switch cond[conditionStatusField] {
		case conditionTrue:
			return StateReady
		case conditionFalse:
			return StateNotReady
		}
	}
	return ""
}
