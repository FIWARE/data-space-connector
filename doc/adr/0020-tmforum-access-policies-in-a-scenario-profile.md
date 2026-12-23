# 0020 - Integrate the TMForum access policies as a scenario profile, on a pinned 3.x image

**Status:** Accepted
**Date:** 2026-12-18, revised 2026-12-23
**Applies to:** `FIWARE/data-space-connector`, [tmforum-api](https://github.com/FIWARE/tmforum-api), [odrl-pap](https://github.com/SEAMWARE/odrl-pap)
**Context doc:** [`../ACCESS_POLICIES.md`](../ACCESS_POLICIES.md)

## Context

The ODRL policies a provider attaches to a `ProductOffering` are read by one component only: the
EDC-based connector serving the Dataspace Protocol catalog. A consumer calling the TMForum APIs
directly sees and can order everything. `FIWARE/tmforum-api` closes that gap inside the API, since
3.1.0: a decorator around its storage port decides every read of a governed entity
(`ProductOffering`, `ProductSpecification`, `ServiceSpecification`, `Catalog`, `Category`) against
the ODRL policy the entity carries, delegating the decision to an external policy decision point.

Three things in the connector make it deployable without new components: the ODRL-PAP is already
part of every release and answers `POST /validate`, the VCVerifier already issues the bearer tokens
and publishes their key set, and the TMForum API is already deployed as the all-in-one image whose
env extension point takes arbitrary settings.

One thing keeps it from being a chart default. The feature ships in `tmforum-api` 3.1.0, which is
on the API's 3.x line, a major step for the API itself: selectable storage backends, reworked
pagination, references stored inline. The `tm-forum-api` chart carries 3.1.0 as its appVersion from
0.20.0 on, so a plain dependency bump would move every deployment of this chart onto that line at
once.

Two more were open while this was written and are now closed. The API read `permitted` from the
decision point's answer while the PAP writes `allow`; 3.1.0 reads `allow`. And the ODRL-PAP maps
`odrl:read`, `odrl:use` and `odrl:assignee` for gateway requests only before 2.0.0, so a forwarded
policy denied everything; `decentralized-iam` 3.0.3 bundles the odrl-pap chart `2.11.9`, which
carries appVersion `2.0.1`.

## Decision

- The integration is a **scenario profile** (`mvn clean deploy -Plocal,access-policy`), one values
  file layered onto `k3s/provider.yaml`, like `dsp`, `consent` and `eventing`. No template of this
  chart changes.
- The umbrella depends on the `tm-forum-api` chart that carries the feature (0.21.1) but **pins
  both image tags to the last 2.x** (`tm-forum-api.allInOne.image.tag`,
  `tm-forum-api.defaultConfig.image.tag`). A dependency bump therefore cannot move a deployment
  onto 3.x, and the API's major step stays a decision of its own.
- The scenario values file restates `tm-forum-api.allInOne.image.tag` as the released `3.1.2`. The
  rest of the repository keeps running 2.x. The PAP carries no image override: the umbrella depends
  on `decentralized-iam` 3.0.3, whose odrl-pap chart `2.11.9` has appVersion `2.0.1` already.
- The feature is configured through the subchart's **own values**
  (`tm-forum-api.defaultConfig.accessPolicy`; the storage backend it needs named comes from the
  chart's `defaultConfig.storageBackend`, see [ADR 0019](./0019-tmforum-postgres-opt-in.md)), in line with the
  rule that the umbrella only overrides subchart values and never templates their manifests. Where
  those keys were missing they were **added upstream** rather than worked around here: chart 0.20.1
  renders the `ACCESS_POLICY_*` variables, appends the micronaut environments after the cache
  environment it picks itself, and lets `replaceOnUpdate: false` reach the application.
- Nothing the chart renders is restated in `additionalEnvVars`. A duplicate env name in one
  container has no defined precedence and breaks the strategic-merge patch on upgrade.
- The `permitted`/`allow` mismatch was fixed **upstream in tmforum-api**, not bridged in this
  repository. No translating proxy is deployed. (Carried out: `tmforum-api` 3.1.0, 2026-12-21,
  reads `allow` and keeps a regression test for the superseded field.)
- The scenario runs with `legacy-bindings: false` and `default-decision: allow`.

## Consequences

- The feature can be deployed, demonstrated and tested without any other scenario changing
  behaviour: the two pinned image tags keep every other deployment on the 2.x it ran before.
- While the mismatch stood, every policy decision was a PDP failure and failed closed: a `GET` of a
  policied entity answered `404` with the audit reason `PDP_UNAVAILABLE`, a list `503`. Everything
  else of the chain was in place and was verified against both real components. With 3.1.0 the
  answer field agrees, so the chain decides end to end; an older build still fails that way.
- One pin is left: the 2.x pin in the chart's own values, which goes when the repository adopts 3.x
  as a whole (see the last point), and the scenario's `3.1.0` goes with it. Everything else taiga
  #218 asked for is released - the chart keys in `tm-forum-api` 0.20.1, the PAP in
  `decentralized-iam` 3.0.3.
- That PAP step is a major one for every deployment of this chart, not only this scenario: from
  2.0.0 on the permissions of one policy are alternatives, so a policy with several of them admits
  a request that satisfies any one, where before it required all. Every policy this repository
  creates at the gateway carries exactly one permission, so none of them changes meaning. A PAP
  started on a database written by an older one lists the policies it has not retranslated in a
  startup warning.
- The filter's token settings are checked at startup: an enabled filter without a jwks uri, an
  issuer and an audience does not start, and neither does one whose key set is plain http on a
  non-loopback host. In k3s that forces the fetch onto the verifier's ingress, through the squid
  proxy and without the peer check, which is the route every other component there already takes.
  That route is set on the API's `jwks` HTTP client and reaches nothing else. On 3.1.0 the fetch
  shared Micronaut's unnamed default client with the hub callbacks, so it could not be configured
  without them; 3.1.1 gives each outgoing call its own client id, which was asked for upstream
  (taiga #219) rather than worked around with per-client exemptions here.
- A third upstream gap was closed the same way. Up to 3.1.1 the entity sent to the PAP at `use` was
  the `ProductOrder` or `Quote` the caller was writing, and to keep a caller from deciding about
  itself with fields it had written, the API refused up front every `use` rule it could not prove
  reads the caller alone - a proof taken from the left operand's IRI, which the PAP's claim operand
  `ovc:leftOperand` (a JSON path) never carries. The demo's region rule was therefore undecidable
  at `use`, for the caller it meant to admit as much as for anyone else. 3.1.2 sends the offering
  instead, at `use` as at `read`, and refuses nothing before asking the PAP (taiga #221). The guide
  carries the region rule on a `use` permission again; in exchange no rule can constrain the order
  itself, which nothing could express safely before either.
- `legacy-bindings: false` is what keeps the other scenarios' offerings visible: read as visibility
  policies, the `use`-only EDC bodies in `productOfferingTerm[].accessPolicy` would hide every DSP
  offering from everyone. The cost is that a deployment migrating from the EDC-only bindings has to
  write top-level policies first, which the upstream migrator supports.
- `default-decision: allow` means the scenario restricts only what a demo flow gives a policy to. A
  deployment that wants an unpoliced entity to be invisible sets `deny` and accepts that every
  entity then needs a policy.
- The marketplace is off in this scenario. It holds the user's session and forwards no token, so
  every call it makes is anonymous to the filter - the deployment obligation the guide describes -
  and it is the component least prepared for the API's 3.x line.
- Adopting 3.x for the whole repository is a separate step. It needs the storage backend named for
  every TMForum deployment, `replaceOnUpdate` turned off for Scorpio below 6.0.0, and the
  marketplace and contract-management paths re-tested. Both are chart keys since 0.20.1, so what is
  left of that step is the testing, not the configuration.
