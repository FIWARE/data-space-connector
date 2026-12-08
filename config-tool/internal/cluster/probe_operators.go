package cluster

import (
	"cmp"
	"context"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Helm's ownership annotations, set on every object of a release, subchart objects included.
const (
	releaseNameAnnotation      = "meta.helm.sh/release-name"
	releaseNamespaceAnnotation = "meta.helm.sh/release-namespace"
	versionLabel               = "app.kubernetes.io/version"
)

// DeploymentsResource names the Deployment list in a probe's Denied parts; when present, the scan could not look for a controller.
const DeploymentsResource = "deployments.apps"

// Upstream signatures of the operators, verified in ADR 0038.
const (
	postgresGroupVersion = "acid.zalan.do/v1"
	postgresResource     = "postgresqls"
	postgresSelector     = "app.kubernetes.io/name=postgres-operator"

	mongoGroupVersion = "mongodbcommunity.mongodb.com/v1"
	mongoResource     = "mongodbcommunity"
	// mongoSelector is generic, so the image repository confirms the operator.
	mongoSelector  = "owner=mongodb"
	mongoImageRepo = "/mongodb-kubernetes-operator"
)

// operator is the signature of an API group served by a CRD and run by a controller Deployment.
type operator struct {
	groupVersion string
	resource     string
	selector     string
	// image, when set, is the suffix a container image repository must end in.
	image string
}

var (
	postgresOperator = operator{groupVersion: postgresGroupVersion, resource: postgresResource, selector: postgresSelector}
	mongoOperator    = operator{
		groupVersion: mongoGroupVersion, resource: mongoResource, selector: mongoSelector, image: mongoImageRepo,
	}
)

func probePostgresOperator(ctx context.Context, c Clients, opts ScanOptions) ProbeResult {
	return probeOperator(ctx, c, opts, postgresOperator)
}

func probeMongoOperator(ctx context.Context, c Clients, opts ScanOptions) ProbeResult {
	return probeOperator(ctx, c, opts, mongoOperator)
}

// probeOperator is Found when op's resource is served. A denied Deployment list keeps it Found
// without a controller; any other failure of the list fails the probe.
func probeOperator(ctx context.Context, c Clients, opts ScanOptions, op operator) ProbeResult {
	served, err := servedResources(ctx, c.Discovery, op.groupVersion)
	if err != nil {
		return failure(err)
	}
	if !slices.Contains(served, op.resource) {
		return ProbeResult{Status: StatusNotFound}
	}
	result := ProbeResult{Status: StatusFound}
	items, err := controllers(ctx, c, opts, op)
	switch {
	case apierrors.IsForbidden(err):
		result.Denied = append(result.Denied, DeploymentsResource)
	case err != nil:
		return failure(err)
	}
	result.Items = items
	return result
}

// controllers lists op's controller Deployments in all namespaces.
func controllers(ctx context.Context, c Clients, opts ScanOptions, op operator) ([]Finding, error) {
	list, err := c.Core.AppsV1().Deployments(metav1.NamespaceAll).List(ctx, metav1.ListOptions{LabelSelector: op.selector})
	if err != nil {
		return nil, err
	}
	var items []Finding
	for _, d := range list.Items {
		image, ok := controllerImage(d, op.image)
		if !ok {
			continue
		}
		items = append(items, Finding{
			Kind:             KindController,
			Name:             d.Name,
			Namespace:        d.Namespace,
			Version:          cmp.Or(d.Labels[versionLabel], imageTag(image)),
			OwnRelease:       ownedBy(d.ObjectMeta, opts),
			ReleaseName:      d.Annotations[releaseNameAnnotation],
			ReleaseNamespace: d.Annotations[releaseNamespaceAnnotation],
		})
	}
	return items, nil
}

// controllerImage returns the image of d's container whose repository ends in suffix, or of its
// first container when suffix is empty.
func controllerImage(d appsv1.Deployment, suffix string) (string, bool) {
	containers := d.Spec.Template.Spec.Containers
	if suffix == "" {
		if len(containers) == 0 {
			return "", true
		}
		return containers[0].Image, true
	}
	for _, ctr := range containers {
		if strings.HasSuffix(imageRepository(ctr.Image), suffix) {
			return ctr.Image, true
		}
	}
	return "", false
}

// ownedBy reports whether Helm installed the object as part of the scan's target release.
func ownedBy(meta metav1.ObjectMeta, opts ScanOptions) bool {
	return opts.Release != "" &&
		meta.Annotations[releaseNameAnnotation] == opts.Release &&
		meta.Annotations[releaseNamespaceAnnotation] == opts.Namespace
}

// imageRepository strips the tag and digest off an image reference.
func imageRepository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		return image[:i]
	}
	return image
}

// imageTag is the tag of an image reference, or empty when it has none.
func imageTag(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		return image[i+1:]
	}
	return ""
}
