package cluster

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// The annotations that mark the cluster's default classes; StorageClasses still honour the beta one.
const (
	defaultIngressClassAnnotation     = "ingressclass.kubernetes.io/is-default-class"
	defaultStorageClassAnnotation     = "storageclass.kubernetes.io/is-default-class"
	defaultStorageClassBetaAnnotation = "storageclass.beta.kubernetes.io/is-default-class"
	annotationTrue                    = "true"
)

func probeIngressClasses(ctx context.Context, c Clients, _ ScanOptions) ProbeResult {
	list, err := c.Core.NetworkingV1().IngressClasses().List(ctx, metav1.ListOptions{})
	if err != nil {
		return failure(err)
	}
	result := ProbeResult{Status: StatusNotFound}
	for _, ic := range list.Items {
		result.Status = StatusFound
		result.Items = append(result.Items, Finding{
			Kind:    KindIngressClass,
			Name:    ic.Name,
			Default: ic.Annotations[defaultIngressClassAnnotation] == annotationTrue,
			Detail:  ic.Spec.Controller,
		})
	}
	return result
}

func probeStorageClasses(ctx context.Context, c Clients, _ ScanOptions) ProbeResult {
	list, err := c.Core.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
	if err != nil {
		return failure(err)
	}
	result := ProbeResult{Status: StatusNotFound}
	for _, sc := range list.Items {
		result.Status = StatusFound
		result.Items = append(result.Items, Finding{
			Kind: KindStorageClass,
			Name: sc.Name,
			Default: sc.Annotations[defaultStorageClassAnnotation] == annotationTrue ||
				sc.Annotations[defaultStorageClassBetaAnnotation] == annotationTrue,
			Detail: sc.Provisioner,
		})
	}
	return result
}
