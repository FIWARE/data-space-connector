package cluster

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// requestTimeout bounds every single request of a scan, so a call that ignores its context (as
// client-go's discovery calls do) still ends.
const requestTimeout = 10 * time.Second

// ErrNoContext reports an empty context name, or one the kubeconfig does not define.
var ErrNoContext = errors.New("kube context not found")

// Clients reaches one cluster read-only: every request passes readOnlyTransport.
type Clients struct {
	Core      kubernetes.Interface
	Dynamic   dynamic.Interface
	Discovery discovery.DiscoveryInterface
	// Metadata lists objects without their data or spec, so the labels source never reads values (ADR 0038).
	Metadata metadata.Interface
}

// Connect builds read-only clients for context in kubeconfigPath, or in the default precedence
// when kubeconfigPath is empty. It reads files with the checks of Contexts and sends no request.
func Connect(kubeconfigPath, context string) (Clients, error) {
	cfg, err := restConfig(kubeconfigPath, context)
	if err != nil {
		return Clients{}, err
	}
	return clientsFor(readOnly(cfg))
}

// restConfig resolves context to a rest.Config. Nothing is written back to the kubeconfig: a nil
// ConfigAccess leaves auth providers without a persister.
func restConfig(kubeconfigPath, context string) (*rest.Config, error) {
	_, config, err := load(kubeconfigPath)
	if err != nil {
		return nil, err
	}
	// An empty name would silently fall back to current-context; the Target stage always names one.
	if _, ok := config.Contexts[context]; !ok || context == "" {
		return nil, fmt.Errorf("%w: %q", ErrNoContext, context)
	}
	cfg, err := clientcmd.NewNonInteractiveClientConfig(*config, context, &clientcmd.ConfigOverrides{}, nil).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("kube context %q: %w", context, err)
	}
	return cfg, nil
}

// readOnly sets the request timeout and adds the read-only guard. Wrap is the last change, so the
// guard chains onto any existing wrapper as the outermost one of the WrapTransport chain.
func readOnly(cfg *rest.Config) *rest.Config {
	cfg.Timeout = requestTimeout
	cfg.Wrap(readOnlyTransport)
	return cfg
}

func clientsFor(cfg *rest.Config) (Clients, error) {
	core, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("kubernetes client: %w", err)
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("dynamic client: %w", err)
	}
	// The in-memory client, not the on-disk cached one, so discovery writes no file.
	disc, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("discovery client: %w", err)
	}
	meta, err := metadata.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("metadata client: %w", err)
	}
	return Clients{Core: core, Dynamic: dyn, Discovery: disc, Metadata: meta}, nil
}

// Category is what a failed cluster call is reported as; raw client-go error text never leaves the
// package, since it carries the server URL and, for 403, the user name.
type Category string

// The categories of a failed cluster call.
const (
	Unreachable  Category = "unreachable"
	Unauthorized Category = "unauthorized"
	Forbidden    Category = "forbidden"
	Timeout      Category = "timeout"
	Failed       Category = "failed"
	// Unconfigured is a failed Connect: the kubeconfig is unreadable or does not define the context.
	Unconfigured Category = "kubeconfig"
)

// The fixed message of each category.
const (
	unreachableMessage  = "The cluster could not be reached."
	unauthorizedMessage = "The cluster did not accept the credentials of this context."
	forbiddenMessage    = "The credentials of this context are not allowed to read this."
	timeoutMessage      = "The cluster did not answer in time."
	failedMessage       = "The cluster call failed."
	unconfiguredMessage = "The kubeconfig could not be read, or it does not define this context."
)

// Message is the fixed, user-facing text of c.
func (c Category) Message() string {
	switch c {
	case Unreachable:
		return unreachableMessage
	case Unauthorized:
		return unauthorizedMessage
	case Forbidden:
		return forbiddenMessage
	case Timeout:
		return timeoutMessage
	case Unconfigured:
		return unconfiguredMessage
	default:
		return failedMessage
	}
}

// classify maps a client-go or network error to its Category; anything unrecognised is Failed.
func classify(err error) Category {
	var netErr net.Error
	var opErr *net.OpError
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded),
		errors.As(err, &netErr) && netErr.Timeout(),
		apierrors.IsTimeout(err), apierrors.IsServerTimeout(err):
		return Timeout
	case apierrors.IsUnauthorized(err):
		return Unauthorized
	case apierrors.IsForbidden(err):
		return Forbidden
	case errors.As(err, &opErr), errors.As(err, &dnsErr),
		errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET):
		return Unreachable
	}
	return Failed
}
