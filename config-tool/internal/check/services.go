package check

import (
	"slices"

	"github.com/FIWARE/data-space-connector/config-tool/internal/dataspace"
	"github.com/FIWARE/data-space-connector/config-tool/internal/model"
	"github.com/FIWARE/data-space-connector/config-tool/internal/profile"
	"github.com/FIWARE/data-space-connector/config-tool/internal/render"
)

// credentialType returns one finding per credential of a rendered row that fails r's case (ADR 0046, Decision 7): an
// unknown type of an edited or own row, silent while the data space's types are unanswered, or a seed whose preferred
// type the data space lacks, silent while the output already serves the seed. Rows come from the render, so a gated
// row and a role-less profile give none.
func credentialType(b, cat model.Bundle, r model.CheckRule, p profile.Profile, tree render.Tree, v chartValues, answers map[string]any) ([]Finding, error) {
	services, err := render.EffectiveServices(b, p)
	if err != nil {
		return nil, err
	}
	rows := map[string]render.Service{}
	for _, s := range services {
		rows[s.Row.ID] = s
	}
	types := dataspace.CredentialTypes(b, p)
	defined := map[string]bool{}
	for _, t := range types {
		defined[t.Type] = true
	}
	var served map[string]bool
	var out []Finding
	for _, res := range tree.Services {
		s, ok := rows[res.ID]
		if !ok || res.Status == render.ServiceGatedOff {
			continue
		}
		var data []map[string]string
		switch {
		case r.CredentialType.Case == model.CredentialMissing && res.Status == render.ServiceIncomplete:
			if served == nil {
				served = servedServices(b, v, answers)
			}
			if t, ok := firstUndefined(s.Row, defined); ok && !served[s.Row.ID] {
				data = append(data, map[string]string{
					model.MessageService: s.Row.ID, model.MessageFeature: featureTitle(catalogueOr(cat, b), s.Row.Feature),
					model.MessageType: t,
				})
			}
		case r.CredentialType.Case == model.CredentialUnknown && res.Status != render.ServiceIncomplete && types != nil:
			for _, t := range undefinedTypes(s.Row, defined) {
				data = append(data, map[string]string{model.MessageService: s.Row.ID, model.MessageType: t})
			}
		}
		for _, d := range data {
			msg, err := r.RenderMessage(d)
			if err != nil {
				return nil, err
			}
			out = append(out, finding(r, r.Field, "", msg))
		}
	}
	return out, nil
}

// serviceReference returns one warning per openid-connect route of the output whose discovery URL names a verifier
// service the output does not register. It points at the services table.
func serviceReference(b model.Bundle, r model.CheckRule, v chartValues, answers map[string]any) ([]Finding, error) {
	c, ok := b.Services()
	if !ok {
		return nil, nil
	}
	registered := registeredServices(b, v, c)
	var out []Finding
	for _, ref := range outputReferences(c, v, answers) {
		if registered[ref.Service] {
			continue
		}
		msg, err := r.RenderMessage(map[string]string{
			model.MessageHost: ref.Host, model.MessageURI: ref.URI, model.MessageService: ref.Service,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, finding(r, model.AnswerFieldPrefix+c.Answer, "", msg))
	}
	return out, nil
}

// servedServices are the service ids the output both registers and references from an openid-connect route.
func servedServices(b model.Bundle, v chartValues, answers map[string]any) map[string]bool {
	c, ok := b.Services()
	if !ok {
		return nil
	}
	registered, out := registeredServices(b, v, c), map[string]bool{}
	for _, ref := range outputReferences(c, v, answers) {
		out[ref.Service] = registered[ref.Service]
	}
	return out
}

// outputReferences are the service references of the output's routes, on the resolved verifier host.
func outputReferences(c model.CompiledServices, v chartValues, answers map[string]any) []render.ServiceReference {
	routes, _ := v.Final(c.RoutesList).([]any)
	host, _ := answers[c.VerifierHost].(string)
	return render.ServiceReferences(routes, host)
}

// registeredServices are the ids of the output's verifier service registrations: their keys in b's lists table.
func registeredServices(b model.Bundle, v chartValues, c model.CompiledServices) map[string]bool {
	l, _ := b.List(c.RegistrationList)
	regs, _ := v.Final(c.RegistrationList).([]any)
	out := map[string]bool{}
	for _, e := range regs {
		if id, ok := l.KeyOf(e); ok {
			out[id] = true
		}
	}
	return out
}

// undefinedTypes are the credential types row requires that defined lacks, each once in row order.
func undefinedTypes(row model.ServiceRow, defined map[string]bool) []string {
	var out []string
	for _, s := range row.Scopes {
		for _, cr := range s.Credentials {
			if !defined[cr.Type] && !slices.Contains(out, cr.Type) {
				out = append(out, cr.Type)
			}
		}
	}
	return out
}

// firstUndefined is the first credential type of row that defined lacks: a seed's preferred type.
func firstUndefined(row model.ServiceRow, defined map[string]bool) (string, bool) {
	ts := undefinedTypes(row, defined)
	if len(ts) == 0 {
		return "", false
	}
	return ts[0], true
}
