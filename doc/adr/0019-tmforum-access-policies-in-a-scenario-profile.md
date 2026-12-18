# 0019 - Integrate the TMForum access policies as a scenario profile, with pinned pre-release images

**Status:** Accepted
**Date:** 2026-12-18
**Applies to:** `FIWARE/data-space-connector`, [tmforum-api](https://github.com/FIWARE/tmforum-api/tree/access-policy), [odrl-pap](https://github.com/SEAMWARE/odrl-pap)
**Context doc:** [`../ACCESS_POLICIES.md`](../ACCESS_POLICIES.md)

## Context

The ODRL policies a provider attaches to a `ProductOffering` are read by one component only: the
EDC-based connector serving the Dataspace Protocol catalog. A consumer calling the TMForum APIs
directly sees and can order everything. `FIWARE/tmforum-api`'s `access-policy` branch closes that
gap inside the API: a decorator around its storage port decides every read of a governed entity
(`ProductOffering`, `ProductSpecification`, `ServiceSpecification`, `Catalog`, `Category`) against
the ODRL policy the entity carries, delegating the decision to an external policy decision point.

Three things in the connector make it deployable without new components: the ODRL-PAP is already
part of every release and answers `POST /validate`, the VCVerifier already issues the bearer tokens
and publishes their key set, and the TMForum API is already deployed as the all-in-one image whose
env extension point takes arbitrary settings.

Three things are not ready. The feature is unreleased, so only a pre-release image carries it
(`quay.io/fiware/tmforum-all-in-one:3.1.0-PRE-217`), and that image is on the API's 3.x line, a
major step for the API itself (selectable storage backends, reworked pagination). The ODRL-PAP maps
`odrl:read`, `odrl:use` and `odrl:assignee` for gateway requests only before 2.0.0, so a forwarded
policy denies everything; the published odrl-pap Helm chart is still on appVersion 1.9.3. And the
API reads `permitted` from the decision point's answer while the PAP writes `allow`.

## Decision

- The integration is a **scenario profile** (`mvn clean deploy -Plocal,access-policy`), one values
  file layered onto `k3s/provider.yaml`, like `dsp`, `consent` and `eventing`. Neither
  `charts/data-space-connector/values.yaml` nor any template changes.
- Both pre-release versions are pinned **in that values file only**:
  `tm-forum-api.allInOne.image.tag` and
  `decentralizedIam.odrlAuthorization.odrl-pap.deployment.image.tag`. The rest of the repository
  keeps running the chart's released versions.
- The feature is configured through `tm-forum-api.defaultConfig.additionalEnvVars`, the subchart's
  env extension point, in line with the rule that the umbrella only overrides subchart values and
  never templates their manifests.
- The micronaut storage backend that 3.x requires is selected with
  `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=in-memory,scorpio` rather than by repeating
  `MICRONAUT_ENVIRONMENTS`, which the subchart hardcodes. A system property wins over the
  environment variable, and duplicate env entries in one container have no defined precedence.
- The `permitted`/`allow` mismatch is fixed **upstream in tmforum-api**, not bridged in this
  repository. No translating proxy is deployed.
- The scenario runs with `legacy-bindings: false` and `default-decision: allow`.

## Consequences

- The feature can be deployed, demonstrated and tested without touching the chart's defaults, and
  no other scenario changes behaviour.
- Until the upstream fix lands, every policy decision is a PDP failure and fails closed: a `GET` of
  a policied entity answers `404` with the audit reason `PDP_UNAVAILABLE`, a list `503`. Everything
  else of the chain is in place and was verified against both real components.
- Both pins are temporary. The API pin goes once the feature is released; the PAP pin goes once
  `FIWARE/helm-charts` ships an odrl-pap chart with appVersion `2.0.1` or newer.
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
  marketplace and contract-management paths re-tested.
