// Package issuer tells Stage 6 (US-5.5) which existing Keycloak to configure credential issuance against, from the
// keycloak dependency's external answers (ADR 0040). It never touches the network.
package issuer

import (
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// Dependency is the Stage 4 dependency whose external mode names an existing Keycloak.
const Dependency = "keycloak"

// Answer ids of the keycloak dependency's external questions.
var (
	URLID                = model.InfraQuestionID(Dependency, "url")
	RealmID              = model.InfraQuestionID(Dependency, "realm")
	IssuerID             = model.InfraQuestionID(Dependency, "issuer")
	CredentialEndpointID = model.InfraQuestionID(Dependency, "credentialEndpoint")
	TokenEndpointID      = model.InfraQuestionID(Dependency, "tokenEndpoint")
)

// Issuer is an existing Keycloak's resolved endpoints; a field is empty while its answer does not resolve.
type Issuer struct {
	URL                string `json:"url"`
	Realm              string `json:"realm"`
	Issuer             string `json:"issuer"`
	CredentialEndpoint string `json:"credentialEndpoint"`
	TokenEndpoint      string `json:"tokenEndpoint"`
}

// External returns the existing Keycloak p names, derived defaults included; false when Keycloak's mode is not
// external. The error is render.Answers'.
func External(b model.Bundle, p profile.Profile) (Issuer, bool, error) {
	if p.Infrastructure[Dependency].Mode != model.ModeExternal {
		return Issuer{}, false, nil
	}
	answers, err := render.Answers(b, p)
	if err != nil {
		return Issuer{}, false, err
	}
	str := func(id string) string {
		s, _ := answers[id].(string)
		return s
	}
	return Issuer{
		URL: str(URLID), Realm: str(RealmID), Issuer: str(IssuerID),
		CredentialEndpoint: str(CredentialEndpointID), TokenEndpoint: str(TokenEndpointID),
	}, true, nil
}
