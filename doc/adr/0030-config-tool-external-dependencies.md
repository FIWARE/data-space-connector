# 0030 - Point Vault, the OTLP collector and Keycloak at external services by endpoint and Secret name only, and report what still names the in-cluster component

**Status:** Accepted
**Date:** 2026-12-01
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/USER_JOURNEY.md`](../config-tool/USER_JOURNEY.md#stage-4--infrastructure)

## Context

US-4.5 (#135) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md) lets Stage 4 point the connector at a Vault, an
OTLP collector and a Keycloak that run outside the release. The tool asks for endpoints and the names of existing
Secrets, never for a credential. The modes model of [ADR 0026](0026-config-tool-infrastructure-modes.md) and the
components table of [ADR 0027](0027-config-tool-databases.md) cover certManager, PostgreSQL and MongoDB. Three
things they cannot express:

- the chart reads Vault and the collector endpoint in several places, some of them static env entries in subchart
  lists (`scorpio.additionalEnvVars`, ...) whose keys are already elements of the chart's list;
- an external Keycloak is the credential issuer, so the `identity.issuer` feature and the features that require it
  make no sense while it is chosen;
- an external Vault leaves the APISIX ingress with a public host (`host.vault`) for a component that is gone.

Several keys the tool does not own still name the in-cluster component after the switch: `vcCredentials.issuers[*]`,
the dashboard's Keycloak issuer, `identityhub.bootstrap.kidCheck.keycloakUrl`, the `OTEL_*` endpoints of loaded env
lists and the APISIX route to `<release>-vault:8200` in `k3s/provider.yaml`.

## Decision

### 1. Three dependencies, each `bundled` and `external`

| Dependency | `bundled` writes | `external` asks | `external` writes |
|---|---|---|---|
| `vault` | `vault.enabled: true` | address, existing Secret, token key | `vault.enabled: false`, `vault.hashicorp.{url,existingSecret,existingSecretTokenKey}` and the mirror `fdsc-edc.common.config.vault.hashicorp.*` |
| `otlp` | nothing | endpoint, protocol, `insecure`, header Secret | `opentelemetry-collector.enabled: false`, `tracing.exporter.otlp.{endpoint,protocol,insecure}`, the subchart env elements (§ 5) |
| `keycloak` | nothing | base URL, realm, credential endpoints | `keycloak.enabled: false` |

- **Vault is token-only.** The chart has no keys for AppRole or Kubernetes auth. `token` is never written, so the
  chart's `"root"` default stays inert: every template prefers `existingSecret` (`_helpers.tpl`,
  `identityhub-cm.yaml`, `identityhub-deployment.yaml`). The fdsc-edc subchart reads its own copy of the block, so
  the tool writes both. The unsealer (`vault.unattended.*`) and `vault.server.dev.*` stay untouched.
- **OTLP option b.** The chart has no headers key, so the header Secret is an answer and a requirement, and no chart
  key is invented for it. The Secret holds the authorization header under one key per kind of reader, so one
  `envFrom` serves every workload: `OTEL_EXPORTER_OTLP_HEADERS` (`authorization=Bearer …`) for the OTel Java agent
  and SDK workloads, `QUARKUS_OTEL_EXPORTER_OTLP_TRACES_HEADERS` (the same value) for Scorpio, and
  `KC_TRACING_HEADER_AUTHORIZATION` (`Bearer …`, without the header name) for Keycloak. Keycloak needs its own key
  because it is Quarkus-based and reads its own `tracing-*` options (`tracing-header-<header>`), not the OTel
  variables.
- **OTLP `insecure` has no default.** The bundle refuses defaults on non-string types, so the plan's `default: false`
  cannot be expressed, and an open answer keeps the chart's plaintext default (`tracing.exporter.otlp.insecure: true`,
  fdsc-edc's `OTEL_EXPORTER_OTLP_INSECURE: "true"`). The help text says to answer No for an `https://` endpoint, and
  the warning `otlp-insecure-unset` fires while the answer is open.
- **An unanswered essential question blocks `generate`.** An `external` mode switches the subchart off even when its
  endpoint or Secret is unanswered, and the chart's defaults then name the in-cluster component; for Vault, the
  clear-text `token: "root"` lands in a ConfigMap and is sent to the external Vault. Following `postgres-host-unresolved`
  and `mongo-server-unset` (ADR 0027), the errors `vault-address-unset`, `vault-secret-unset` and `otlp-endpoint-unset`
  refuse that state, gated on the dependency's feature like `mongo-server-unset`. Keycloak's `url` and `realm` only
  warn (`keycloak-url-unset`, `keycloak-realm-unset`): nothing rendered reads them, but Stage 6 derives the issuer
  from them.
- **Keycloak is answers only.** Nothing the tool renders references a Keycloak Secret, so none is registered. The
  client credential belongs to US-5.5, which configures against the issuer through core `internal/issuer`.
- **No `cluster` mode.** An existing in-cluster Vault or collector is an `external` one with a Service URL; it needs
  no operator, so there is no prerequisite to recommend (ADR 0029) and no probe to map (ADR 0028).

### 2. Two answer types

`secretKey` is a Secret data key (`^[-._a-zA-Z0-9]+$`, at most 253 characters). `realm` is a Keycloak realm name (the
same characters, at most 255). Both are string types, so `when` conditions and `copy` targets accept them.

### 3. Templated requirement keys

An entry of a requirement's `key`/`keys` may be a template over answers, like `name`: the Vault Secret must hold the
key the user named. Reserved refs are refused as for `name`. `CompiledRequirement.Resolve` returns the name and the
keys together, and a requirement with an unresolved key ref is left out like one with an unresolved name.

### 4. `excludes` and `omits` on a mode

- `excludes` lists the feature ids a chosen mode forces off and stops offering. The compiled mode carries the closed
  list: the listed features plus, transitively, every feature whose `requires` names one of them. `keycloak`
  `external` excludes `identity.issuer`, which closes over `identity.wallets` and `identity.eidas`. Go and the UI read
  this one list. `Bundle.Excluded(modes)` maps each excluded feature to the excluding dependency. The exclusion is
  computed and never stored, so switching back restores the recorded or preset state. It is not display-only: the
  render, the requirements and the checks skip every item gated on an excluded feature, so compiled targets and
  requirements carry the merged `features` of the question, row, ingress or foundation they come from. A per-ingress
  target, question or requirement also carries the features of the ingress row's owner foundation (`host.keycloak`'s
  `identity.issuer`), so the Keycloak ingress's TLS items go with the Keycloak they serve.
- **A dependency's own exclusion never hides the dependency itself.** `keycloak` is gated on `identity.issuer`, which
  its `external` mode excludes. The features merged onto that mode's own items leave its closed `excludes` out, and
  `Bundle.DependencyGated(dep, modes, on)`, the one predicate for a dependency's visibility, ignores the features its
  own chosen mode excludes. With issuance off and no mode chosen the card is hidden; with `external` chosen it stays,
  so the user can switch back.
- `omits` lists the Stage 3 foundation ids whose items a chosen mode drops, for a component no feature owns, where
  `excludes` cannot express it: `vault` `external` omits `host.vault`, which drops its targets, its open question and
  its part in `host-collision`. The answer stays in the profile. `Bundle.Omitted(modes)` maps each omitted
  foundation to its dependency. `host.vault` writes element 9 of two owned lists (APISIX `ingress.hosts` and
  `ingress.tls[0].hosts`), and owned lists stay contiguous in the model; the render compacts instead, shifting every
  later index down by one and leaving out a `join` arg whose refs are all omitted. A hand-edited owned list is pinned
  whole, so compaction never reorders one. A compacted list is shorter than the one a tool-generated file holds, so
  the render reports its new length in `Tree.Truncated`. Every reader of the final values (`internal/check`) and the
  writer drop the loaded elements at or past it; a list pinned whole is not reported. The APISIX ingress has a single
  TLS Secret, so no requirement changes.
- Model validation refuses an unknown or repeated id in either list, and a synthetic `infra.*` id in `omits`.

### 5. An owned element over a base element

OTLP `external` writes `QUARKUS_OTEL_EXPORTER_OTLP_TRACES_{ENDPOINT,PROTOCOL}` into `scorpio.additionalEnvVars`,
`OTEL_EXPORTER_OTLP_{ENDPOINT,PROTOCOL}` into the TM Forum, contract-management and both marketplace lists, and
`OTEL_EXPORTER_OTLP_{ENDPOINT,PROTOCOL,INSECURE}` into `fdsc-edc.common.deployment.additionalEnvVars` (its chart
default sets `INSECURE` to `"true"`). Each key is already a base element of the list ([ADR 0025](0025-config-tool-proxy-and-private-ca.md)),
so the model now lets an owned element take its base element's place. Two owned elements of one key are refused
unless their targets condition one id on distinct values, as two modes of one dependency do, so they never render
together; this is the rule `checkTargetPaths` already applies to two writers of one leaf.
A mode's own targets and its questions' targets may now write such an element, as a components row already could
([ADR 0027](0027-config-tool-databases.md)); it renders only while the mode is chosen. `each` and `mechanism` stay Stage 3's.
These are keyed-element lists, so a loaded list merges and is never pinned whole:

| Loaded | Result |
|---|---|
| nothing | the chart base, the owned elements replacing their keys in place |
| a sequence | its elements stay, and the owned keys it lacks are appended |
| an element of an owned key equal to the chart's base element | not a hand edit: replaced, and never a source to back-derive an answer |
| an element of an owned key with another value | pinned, shown as `pinned` in the Review diff |
| a non-sequence | every element withheld (`edited`) |

The elements that switch tracing on (`QUARKUS_OTEL_ENABLED`, `OTEL_SDK_DISABLED`) and `tracing.enabled` belong to
`obs.tracing` (US-5.3) and are not written.

### 6. `inClusterReference` warnings instead of rewrites

The tool neither rewrites nor drops keys it does not own. A rule of kind `inClusterReference` (`hosts`, `except`,
`skip`, with `field`/`when` as its precondition) yields one finding per final-values location that names a resolved
host as a hostname: a string leaf, a map key (APISIX upstream `nodes`) or a string inside a JSON-encoded leaf. A
match is bounded by start, `/`, `@`, a quote or whitespace before, and by `:`, `/`, `.`, a quote or the end after, so
`<release>-keycloak-postgres` does not match `<release>-keycloak`. `hosts` and `except` are templates over answers
and the reserved refs; an unresolved one is dropped. An `except` entry is reduced to its hostname, and a host equal
to it, ignoring case, is not searched, so an external component that happens to sit at the derived in-cluster host
is not reported. `skip` lists chart paths whose subtrees are not searched (the disabled subchart's own key). The bundle
has `keycloak-external-references`, `otlp-external-references` and `vault-external-references`. Once US-5.5 writes
the issuer keys from `internal/issuer`, the Keycloak rule stops firing because the values no longer match.
`identity.vcoperator` stays offered: the operator can issue against an external Keycloak, so `excludes` is the
wrong tool for it.

### 7. Who owns the subchart switches

The feature catalogue gives the top-level key `keycloak` to `identity.issuer` and `opentelemetry-collector` to
`obs.tracing`. A dependency must not write the switch (`<key>.enabled`) of a top-level key a feature owns in the
same state, or US-5.3's feature render gating gets a second writer. The rule covers the switch only, not other keys
below a feature-owned key: this ADR writes `tracing.exporter.otlp.*`, the subchart env elements and
`fdsc-edc.common.config.vault.hashicorp.*`. So `bundled` of `keycloak` and `otlp` writes nothing, and `external`
writes `false` only where the owning feature cannot switch the subchart on (`identity.issuer` is excluded; with an
external collector `obs.tracing` must not deploy one). US-5.3 composes by writing a switch or the in-cluster
endpoint only while the feature is on and the dependency is not `external`. For the env elements that condition must
be `infra.otlp.mode` equal to `bundled` (a `bundled` mode question, or a `when` on that value): only owners whose
conditions name one id with distinct values may share an element key, and a "not `external`" condition does not. No feature owns `vault`, so `bundled`
writes `vault.enabled: true` (the chart default is `false`).

## Consequences

- No question can hold a credential: each external Secret is a name plus its keys in `requirements.Secrets`, and
  NEXT_STEPS.md says what goes in it.
- An external Keycloak turns issuance off without touching the profile's feature record.
- After a switch to `external`, keys the tool does not own may still point at the old component. The user sees a
  warning per location and edits them by hand; `generate` is not blocked.
- With `dsp.edc` off, Vault `bundled` still deploys an idle Vault until US-5.3 gates dependency targets on their
  `features`, the same gap every Stage 4 dependency has. Resolved by [ADR 0034](0034-config-tool-feature-configuration.md) § 4 for profiles with a role.

## Alternatives

- **AppRole or Kubernetes auth for Vault.** The chart has no keys for them; adding them is a chart change outside
  this story.
- **Inventing a headers key for OTLP.** The chart would not read it; the Secret as a requirement is honest.
- **Rewriting `vcCredentials`, the dashboard and `kidCheck` to the external Keycloak.** Their shape belongs to
  US-5.5, and a silent rewrite of keys the user may have set by hand is worse than a warning.
- **Storing the exclusion in the profile.** Switching back would have to undo it, and a stale record could survive a
  mode change; computing it from the chosen modes cannot drift.
- **`excludes` for Vault.** No feature owns Vault, so there is nothing to exclude; `omits` drops exactly the host.
