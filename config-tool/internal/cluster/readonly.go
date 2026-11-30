package cluster

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrWriteRefused reports a request that readOnlyTransport stopped before it left the process.
var ErrWriteRefused = errors.New("cluster access is read-only: request refused")

// readOnlyTransport lets only GET and HEAD through to next, so a write cannot reach the cluster
// even through a bug in a probe. It is the one file of the core allowed to import net/http.
func readOnlyTransport(next http.RoundTripper) http.RoundTripper {
	return readOnlyRoundTripper{next: next}
}

type readOnlyRoundTripper struct{ next http.RoundTripper }

func (r readOnlyRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	switch req.Method {
	// An empty method means GET for a client request.
	case "", http.MethodGet, http.MethodHead:
		return r.next.RoundTrip(req)
	}
	// A RoundTripper must close the body, even on error.
	if req.Body != nil {
		_ = req.Body.Close()
	}
	return nil, fmt.Errorf("%w: %s", ErrWriteRefused, req.Method)
}
