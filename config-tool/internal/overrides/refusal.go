package overrides

import (
	"errors"
	"fmt"

	"github.com/FIWARE/data-space-connector/config-tool/internal/roundtrip"
)

// Reason is the stable code of a refused override edit (ADR 0047 §9); the UI shows one sentence per code.
type Reason string

// The refusal codes.
const (
	ReasonAliasPath         Reason = "alias-path"
	ReasonMergeKey          Reason = "merge-key"
	ReasonDuplicateKey      Reason = "duplicate-key"
	ReasonUnsupportedScalar Reason = "unsupported-scalar"
	ReasonAnchorInUse       Reason = "anchor-in-use"
	ReasonNotMapping        Reason = "not-mapping"
	ReasonInvalidYAML       Reason = "invalid-yaml"
	ReasonMultiDocument     Reason = "multi-document"
	ReasonSecretKey         Reason = "secret-key"
	ReasonOutsideFeature    Reason = "outside-feature"
	ReasonOwnedKey          Reason = "owned-key"
	ReasonFlowContext       Reason = "flow-context"
	ReasonSchema            Reason = "schema"
)

// secretMessage is the guidance a secret-key refusal carries.
const secretMessage = "set it through a Secret reference"

// RefusalError is an override edit the layer refuses; Path is a file path in roundtrip.ParsePath syntax.
type RefusalError struct {
	Path   string
	Reason Reason
	// Err is the underlying error, if any; its text is the message.
	Err error
}

func (e *RefusalError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("%s: %s", e.Path, e.Reason)
	}
	return fmt.Sprintf("%s: %s: %v", e.Path, e.Reason, e.Err)
}

func (e *RefusalError) Unwrap() error {
	return e.Err
}

// reasons maps the roundtrip errors a user edit can cause to their refusal code, checked in order.
var reasons = []struct {
	err    error
	reason Reason
}{
	{roundtrip.ErrAliasPath, ReasonAliasPath},
	{roundtrip.ErrMergeKey, ReasonMergeKey},
	{roundtrip.ErrUnsupportedScalar, ReasonUnsupportedScalar},
	{roundtrip.ErrAnchorInUse, ReasonAnchorInUse},
	{roundtrip.ErrNotMapping, ReasonNotMapping},
	{roundtrip.ErrFlowContext, ReasonFlowContext},
	{roundtrip.ErrMultiDocument, ReasonMultiDocument},
	{roundtrip.ErrInvalidValue, ReasonInvalidYAML},
}

// refusal wraps err as a RefusalError at p when it is one a user edit causes; other errors pass unchanged.
func refusal(p roundtrip.Path, err error) error {
	if err == nil {
		return nil
	}
	var r *RefusalError
	if errors.As(err, &r) {
		return err
	}
	for _, m := range reasons {
		if errors.Is(err, m.err) {
			return &RefusalError{Path: p.String(), Reason: m.reason, Err: err}
		}
	}
	return err
}

// refuse is a RefusalError at p without an underlying roundtrip error.
func refuse(p roundtrip.Path, reason Reason, msg string) error {
	var err error
	if msg != "" {
		err = errors.New(msg)
	}
	return &RefusalError{Path: p.String(), Reason: reason, Err: err}
}
