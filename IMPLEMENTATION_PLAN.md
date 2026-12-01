# Implementation Plan: [E4 Infrastructure] US-4.5 — Everything external (endpoints and Secret names, no credentials)

## Overview
Add three Stage 4 dependencies to `config-tool/model/10.16.0/bundle.yaml`: `vault`, `otlp` and `keycloak`. Each gets a
`bundled` mode and an `external` mode. `external` renders only endpoint and Secret-reference keys, disables the
subchart, and registers its Secret with its keys in `requirements.Secrets`. No question can hold a credential.
An existing Keycloak also turns the `identity.issuer` feature off and stops offering it, together with the features
that `requires` it. A core accessor tells Stage 6 (US-5.5) which issuer to configure against.

Scope as the planner understood wistefan's decision on the ticket (2026-12-01). The reviewer could not see that
comment, so **wistefan confirms the token-only Vault and OTLP option b when accepting this plan**. He also confirms
that Keycloak `external` registers no Secret, although the ticket says every external dependency contributes one:
- **Vault `external`, token auth only.** The tool asks for the address, an existing Secret and the key the token
  sits under. It writes `vault.enabled: false`, `vault.hashicorp.{url,existingSecret,existingSecretTokenKey}` and
  the hand-copied mirror `fdsc-edc.common.config.vault.hashicorp.{url,existingSecret,existingSecretTokenKey}`.
  `token` is never written, so the chart's `"root"` default stays inert, because every template prefers
  `existingSecret` (`_helpers.tpl:620`, `identityhub-cm.yaml:50`, `identityhub-deployment.yaml:293`). The
  unsealer (`vault.unattended.*`) and `vault.server.dev.*` stay untouched. AppRole and Kubernetes auth are out of
  scope, because the chart has no keys for them. The mode also `omits` the `host.vault` foundation. Its targets are
  the Vault element of the shared APISIX ingress (`hosts[9]`, the `tls[0].hosts[9]` SAN, the `cert-manager.io/alt-names`
  join), which would expose a public host for a Vault that is no longer in the cluster. Omitting it drops those
  targets, its open question and its part in `host-collision` (Steps 1 and 3). The APISIX ingress has one TLS Secret
  (`ingresses:` row `apisix`, owner `domain.base`), so no per-host Secret exists for `host.vault` and the requirements
  list does not change. A loaded APISIX route to the in-cluster Vault (k3s/provider.yaml:656, upstream node
  `provider-vault:8200`) is not owned and survives. It is harmless once the host is gone, and the
  `vault-external-references` warning (Step 2) tells the user to remove it by hand.
- **OTLP `external` (option b).** The tool asks for the endpoint, the protocol, `insecure` and the name of the Secret
  that holds the authorization header. It writes `opentelemetry-collector.enabled: false` and
  `tracing.exporter.otlp.{endpoint,protocol,insecure}`. That block reaches only the templates that call
  `dsc.otel.endpoint`: the umbrella's own workloads, `keycloak-env-secret.yaml` and `otel-instrumentation.yaml`. The
  subchart workloads carry static env entries in `values.yaml`, so the mode also writes the endpoint and the protocol
  into each of them as keyed list elements (US-3.6's `lists:`):
  - `scorpio.additionalEnvVars`: `QUARKUS_OTEL_EXPORTER_OTLP_TRACES_{ENDPOINT,PROTOCOL}`;
  - `tm-forum-api.defaultConfig.additionalEnvVars`, `contract-management.additionalEnvVars`,
    `marketplace.bizEcosystemChargingBackend.extraEnvVars` and `marketplace.bizEcosystemLogicProxy.additionalEnvVars`:
    `OTEL_EXPORTER_OTLP_{ENDPOINT,PROTOCOL}`;
  - `fdsc-edc.common.deployment.additionalEnvVars`: `OTEL_EXPORTER_OTLP_{ENDPOINT,PROTOCOL,INSECURE}`, because its
    chart default sets `INSECURE` to `"true"`.

  Every one of these keys is already an element of the chart's list (`ENDPOINT` with value `""`, see the `base` of
  the existing `scorpio` and LogicProxy rows). `model.checkElements` refuses an element target whose key is a base
  element (`internal/model/lists.go:306`), so Step 1 lets an owned element replace the base element of its key in
  place. These lists are keyed-element lists, not owned indexed lists, so a loaded list merges and is never pinned
  whole (`compose` in `internal/render/elements.go`):
  - nothing loaded: the chart base with the owned elements replacing their keys in place;
  - a loaded sequence (`k3s/monitoring.yaml:239-253` replaces both marketplace lists with two elements each): its
    elements stay, and the owned keys it lacks are appended. So the endpoint does reach those workloads;
  - a loaded element of an owned key with another value: pinned, reported as `pinned` in the Review diff
    (`render.Diff`, `Change.Element`). When that value names the in-cluster collector, the `otlp-external-references`
    warning names it too. A loaded element equal to the chart's base element of that key is not a hand edit, so
    the owned element replaces it (Step 1);
  - a loaded non-sequence: every element is withheld (`edited`, `Tree.Withheld`), which Stage 4 shows (Step 4).

  The elements that switch a workload's tracing on (`QUARKUS_OTEL_ENABLED`, `OTEL_SDK_DISABLED`) are not written; they
  belong to `obs.tracing` (US-5.3), like `tracing.enabled`. The chart has **no** headers key, so the Secret name stays
  an answer and a requirement, and no chart key is invented for it. The Secret holds the same value
  (`authorization=Bearer …`) under two keys, so one `envFrom` serves both kinds of workload:
  `OTEL_EXPORTER_OTLP_HEADERS` for the OTel Java agent and SDK workloads, and
  `QUARKUS_OTEL_EXPORTER_OTLP_TRACES_HEADERS` for the Quarkus ones (Scorpio). NEXT_STEPS says so in the purpose text,
  which names the workloads that read each key. *Reviewer: the earlier analysis comment with the exact option-b
  wording was not available to the planner. If option b named a different key or wiring, change only the
  requirement's keys and purpose in Step 2.*
- **Existing Keycloak, answers only.** The tool asks for the base URL, the realm and the credential endpoints, and
  writes only `keycloak.enabled: false`. The mode `excludes` `identity.issuer`, so that feature is forced off and not
  offered. So are `identity.wallets` and `identity.eidas`, which `requires` it. The exclusion is computed and never
  stored, so switching back restores the recorded or preset state. It is not display-only: the render, the
  requirements and the checks skip everything gated on an excluded feature (Step 3), and the UI hides it from the same
  compiled list (Step 4). No Keycloak Secret is registered: nothing the tool renders references one. The client
  credential belongs to US-5.5, which configures against the issuer. ADR 0030 records this.
  Keys the tool does not own still name the in-cluster Keycloak: `vcCredentials.issuers[*].{issuerURL,tokenURL}`
  (k3s/provider.yaml:1718, 1720), the dashboard's `fdsc-dashboard.auth.config.providers[id=keycloak].issuer` and
  `fdsc-dashboard.keycloak.url` (1853, 1861) and `identityhub.bootstrap.kidCheck.keycloakUrl`. `identity.vcoperator`
  stays offered, because the operator can issue against an external Keycloak, so `excludes` is the wrong tool. The
  tool neither rewrites nor drops these keys. Instead a warning rule (`keycloak-external-references`, new rule kind
  `inClusterReference`, Steps 1 and 2) names each final-values location that still points at the Keycloak Service
  `<release>-keycloak` or at the resolved `host.keycloak`. Writing them from `internal/issuer` is US-5.5's to decide;
  once it does, the rule stops firing because the values no longer match.
- **Who owns the subchart switches.** The feature catalogue gives the top-level key `keycloak` to `identity.issuer` and
  `opentelemetry-collector` to `obs.tracing`. The rule is about the subchart *switch* (`<key>.enabled`) only: a
  dependency must not write the switch of a top-level key a feature owns in the same state, or US-5.3's feature render
  gating gets a second writer (`checkTargetPaths`) or a fight. It is not a ban on other keys below a feature-owned
  top-level key. This plan writes several: `tracing.exporter.otlp.*` (`tracing` is `obs.tracing`'s), the env elements
  in the subchart lists, and `fdsc-edc.common.config.vault.hashicorp.*` (`fdsc-edc` is `dsp.edc`'s). The existing
  Postgres and certManager rows already write under `keycloak.*`. Where US-5.3 has `obs.tracing` write the in-cluster
  endpoint into the same env elements, it does so only while `otlp` is not `external`, as with the switch. So the `bundled` modes of
  `keycloak` and `otlp` write nothing, and `keycloak.enabled: true` is the chart default anyway. Only `external`
  writes `false`, and only in a state where the owning feature cannot switch the subchart on: `identity.issuer` is
  excluded, and with an external collector `obs.tracing` must not deploy the in-cluster one either. US-5.3 composes
  by writing the switch only while the feature is on and the dependency is not `external`. `vault` is owned by no
  feature (`dsp.edc` owns `fdsc-edc`, `identityhub`, `registration`), so `bundled` writes `vault.enabled: true`. The
  chart default is `false`. With `dsp.edc` off, that still deploys an idle Vault, the same display-only gap every
  Stage 4 dependency has until US-5.3 gates dependency targets on their `features`. ADR 0030 records the ownership.
- Image pull secrets and the registry mirror belong to US-3.1/3.5 and are not touched. There is no chart change.

Conventions to keep: the model is data in the bundle (bump `revision` 23 → 24 when the bundle changes). The core
never imports `net/http`. Tests are table-driven. Doc comments are one-line GoDoc and one-line JSDoc on TSX
components. Constants are named. A question the user never answered emits no key. Build and test from
`config-tool/`: `make ui`, `make build`, `make test`, `make lint`.

## Steps

### Step 1: Model extensions and ADR 0030
Extend `internal/model` so the bundle can express the three dependencies. This step makes no bundle change, so cover
the new code with fixtures in `internal/model/testdata/`.
- **New answer types** in `internal/model/foundations.go`, each with one pattern, a named constant, an entry in
  `knownTypes` and a branch in the type check:
  - `secretKey`: a Kubernetes Secret data key, `^[-._a-zA-Z0-9]+$`, at most 253 characters.
  - `realm`: a Keycloak realm name, the same character set, at most 255 characters.

  Both are string types (`IsString()`), so `when` conditions and `copy` targets accept them.
- **Templated requirement keys** in `internal/model/requirements.go`. An entry of `key`/`keys` may be a template
  over answers, like `name`, for example `"{{ .infra.vault.tokenKey }}"`. Compile it with `parseTemplate`, refuse
  reserved refs as `name` does, and add its refs to the ones that must resolve. `CompiledRequirement.Keys` becomes
  templates or a resolved list. Change `Resolve` to return the keys with the name, so a requirement with an
  unresolved key ref is left out like one with an unresolved name. Update the one caller in
  `internal/requirements/requirements.go` without changing behaviour; its existing tests must pass unchanged. Its
  error path (`strings.Join(r.Keys, ",")`, line 37) formats the keys' template sources, not the compiled templates.
- **`excludes` on a mode** in `internal/model/infrastructure.go`: `Mode.Excludes []string` (yaml `excludes`), the
  feature ids that a chosen mode forces off and stops offering. At compile time, refuse:
  - an unknown feature id;
  - a feature listed twice.

  The compiled mode carries the **closed** list: the listed features plus, transitively, every feature whose
  `requires` names one of them. For `excludes: [identity.issuer]` that adds `identity.wallets` and `identity.eidas`.
  Go and the UI read this one list, so neither side recomputes the closure. Add the accessor
  `Bundle.Excluded(modes map[string]string) map[string]string` (dependency id → chosen mode in, excluded feature →
  excluding dependency out; empty when nothing is excluded).

  A dependency may list in `features:` a feature its own mode excludes (`keycloak` is gated on `identity.issuer` and
  its `external` mode excludes it). **A dependency's own exclusion never hides the dependency itself.** The rule has
  two halves:
  - at compile time, the features merged onto the mode's own questions, targets and requirements leave out that
    mode's closed `excludes`, so `keycloak.enabled: false` and the external Keycloak questions are not skipped by
    Step 3 and not hidden by the UI;
  - at run time, the dependency's own visibility (Stage 4 display and `internal/check`'s open-mode check) ignores
    the features its own chosen mode excludes. So with issuance off and no mode chosen, the Keycloak dependency is
    hidden like any other gated one. With `external` chosen, it stays visible, so the user can switch back.

  Expose this as `Bundle.DependencyGated(dep string, modes map[string]string, on func(string) bool) bool`, the one
  predicate Go uses for a dependency's visibility.
- **`omits` on a mode**, next to `excludes`: `Mode.Omits []string` (yaml `omits`), the Stage 3 foundation ids whose
  items a chosen mode drops because the component they configure is not deployed. It is for a component that no
  feature owns, where `excludes` cannot express it: `vault` `external` omits `host.vault`. At compile time, refuse an
  unknown id, an id listed twice and a synthetic `infra.*` foundation. Add the accessor
  `Bundle.Omitted(modes map[string]string) map[string]string` (omitted foundation id → omitting dependency). Unlike
  `excludes`, an omitted foundation's answer stays in the profile untouched, and nothing is forced off.
- **Owned lists with an omitted element.** `host.vault` writes element 9 of two owned lists (APISIX `ingress.hosts`
  and `ingress.tls[0].hosts`), and owned lists must be contiguous (`foundations.go:1210`). The static check stays as
  it is. Step 3's render compacts instead: in an owned list, every index after an omitted element shifts down by one.
  A `join` arg whose refs are all omitted foundations is left out, so the alt-names join gets no empty part and no
  doubled separator. A hand-edited owned list is pinned whole (`render.go:235`), so compaction never reorders a
  list the user edited.
- **Features on compiled targets and requirements.** Today only display carries a question's, row's, ingress's or
  foundation's merged `features`. Copy that list onto every `CompiledTarget` and `CompiledRequirement` compiled from
  it, so Step 3 can skip them under exclusion. This changes no behaviour yet.
- **An owned element over a base element.** In `internal/model/lists.go` `checkElements`, drop the refusal of an
  element whose key is a base element's key (line 306), and skip that base element in the `unique` comparison. Two
  owned elements of one key stay refused. In `internal/render/elements.go` `compose`:
  - with nothing loaded, the owned element takes its base element's place, so the chart's order is kept;
  - with a loaded sequence, a loaded element equal to the base element of its key counts as unedited, so the owned
    element replaces it instead of being pinned.

  The load classifier (`internal/load/elements.go`) treats such a loaded element as matching the chart, so it is
  neither a hand edit nor a source for back-deriving an answer. Existing rows have no element over a base key, so
  their output does not change.
- **Rule kind `inClusterReference`** in `internal/model/checkrules.go` and `internal/check`: `{hosts, except, skip}`,
  with field and when as its precondition. `hosts` are templates over answers and the reserved refs
  (`target.release`), and a host whose refs do not resolve is dropped. `except` are templates of the same kind that
  resolve to URLs or hostnames. Each is reduced to its hostname (`url.Parse`'s `Hostname()` for a URL, the bare value
  otherwise), and a host equal to one of them, case-insensitively, is dropped before the search. So a reference to
  an external component that happens to sit at the derived in-cluster host is not reported. An unresolved `except`
  entry drops nothing. `skip` lists chart paths whose subtrees are not searched (the
  disabled subchart's own key). It yields one finding of the rule's severity per final-values location that names
  a resolved host as a hostname: a string leaf, a map key (APISIX upstream `nodes`) or a string inside a JSON-encoded
  leaf. A hostname match is bounded by start, `/`, `@`, a quote or whitespace before, and by `:`, `/`, `.`, a quote or
  the end after, so `<release>-keycloak-postgres` does not match `<release>-keycloak`. It searches the same final
  values as `valueSet`. The message may use `{{ .path }}` and `{{ .host }}`. Model validation refuses an empty
  `hosts`, an unknown ref in `hosts` or `except`, a `skip` path outside the chart and a combination with `distinct`/`field`-less forms, as
  `valueSet` does.
- Document these additions in the field glossary at the top of `model/10.16.0/bundle.yaml`. Comments only: no
  entries and no revision bump.
- Write `doc/adr/0030-config-tool-external-dependencies.md` in the format of ADR 0027/0029. It records:
  - the token-only Vault and the double write to `vault.hashicorp` and `fdsc-edc.common.config.vault.hashicorp`;
  - OTLP option b, with no chart headers key and the Secret as a requirement only;
  - Keycloak as answers only, with the `excludes` mechanism, its closure over `requires`, the computed exclusion,
    the render/requirements/check skip of excluded items (Step 3), the rule that a dependency's own exclusion never
    hides the dependency itself, and no Secret until US-5.5;
  - `omits` for a component no feature owns (`host.vault` under Vault `external`), and owned-list compaction;
  - the subchart env elements OTLP `external` writes, the two header keys of its Secret, the owned element over a
    base element, and how a loaded list merges (appended, replaced in place, pinned per element, withheld when
    edited);
  - that keys the tool does not own and that still name a component a mode no longer deploys (the in-cluster
    Keycloak in `vcCredentials`, the dashboard and `kidCheck`; the collector; the Vault APISIX route) are left as they
    are and reported by `inClusterReference` warnings (with `except` for an external component at the derived
    in-cluster host), and that `identity.vcoperator` stays offered;
  - who owns the subchart switches (`keycloak`, `opentelemetry-collector`, `vault`), that the rule covers the switch
    only and not other keys below a feature-owned top-level key, and how US-5.3 composes with `external` (see the
    Overview);
  - templated requirement keys;
  - the two new types;
  - why `cluster` modes (an existing in-cluster Vault or collector) are left out.

  Add the ADR to `doc/adr/README.md`.
- Acceptance:
  - Table-driven tests in `internal/model` (`foundations_test.go`, `requirements_test.go`,
    `infrastructure_test.go`) cover valid and invalid values of both types, templated keys (a valid key, a
    reserved ref, an unknown ref, resolve and skip), every `excludes` refusal, the `requires` closure (direct and
    transitive), `Bundle.Excluded`, every `omits` refusal, `Bundle.Omitted`, and the features copied onto compiled
    targets and requirements.
  - Own exclusion: a fixture dependency gated on a feature its own mode excludes compiles. That mode's targets,
    questions and requirements carry its other features but not the excluded ones (or their `requires` dependents).
    A `DependencyGated` table: feature off and no mode → hidden; feature off and the excluding mode chosen → shown;
    feature on and another mode → shown; feature excluded by a *different* dependency → hidden.
  - The element-over-base rows: model accepts it and still refuses two owned elements of one key. Render with
    nothing loaded replaces in place, a loaded base-equal element is replaced, and a loaded different element is
    pinned. A fixture covers each.
  - `inClusterReference`: model refusals. `internal/check` table: a string leaf, a URL with a port, a
    `.svc.cluster.local` form, a map key, a JSON-encoded string, a non-match on a longer name
    (`<release>-keycloak-postgres`), a skipped subtree, an unresolved host, a host dropped by an `except` URL equal
    in hostname (with a different scheme, port and path), an `except` that differs only in case, and an unresolved
    `except` that drops nothing.
  - `go test ./...` and `make lint` are green.

### Step 2: Bundle entries for vault, otlp and keycloak, with render, requirements and credential tests
Append three dependencies after `mongo` under `infrastructure:` in `config-tool/model/10.16.0/bundle.yaml` and bump
`revision` to 24. None of them is `clusterWide`.

**`vault`.** Title "Secret store (HashiCorp Vault)", doc `doc/deployment-integration/production/VAULT.md`,
`features: [dsp.edc]`. Check which features actually use Vault (IdentityHub, fdsc-edc) against `features:` and the
role matrix, and pick the feature set that matches.
- `bundled`: `vault.enabled: true`, `development: true`, `productionDoc` VAULT.md.
- `external`: const `vault.enabled: false`, plus these questions:
  - `address` (`url`): copied to `vault.hashicorp.url` and `fdsc-edc.common.config.vault.hashicorp.url`.
  - `secret` (`secretName`): copied to both `existingSecret` keys.
  - `tokenKey` (`secretKey`, default `token`): copied to both `existingSecretTokenKey` keys.
  - A mode `requirements:` entry with `{kind: secret, name: "{{ .infra.vault.secret }}", keys:
    ["{{ .infra.vault.tokenKey }}"]}`. Its purpose is a Vault token with read/write on the connector's KV paths.
    It names the mount and paths from `vault.hashicorp.paths` (chart defaults), which must already exist on an
    external Vault, because the bundled one's setup does not run there.
  - `omits: [host.vault]` (see the Overview).

**`otlp`.** Title "Tracing (OTLP collector)", `features: [obs.tracing]`.
- `bundled`: no targets. The switch belongs to `obs.tracing` (see the Overview).
- `external`: const `opentelemetry-collector.enabled: false`, plus these questions:
  - `endpoint` (`url`): copied to `tracing.exporter.otlp.endpoint`.
  - `protocol` (`choice` `grpc` | `http/protobuf`, default `grpc`): copied to `tracing.exporter.otlp.protocol`.
  - `insecure` (`bool`, default `false`, help: only for a plaintext `http://` collector): copied to
    `tracing.exporter.otlp.insecure`.
  - `endpoint` and `protocol` also go as keyed elements into the six subchart env lists named in the Overview, and
    `insecure` into fdsc-edc's `OTEL_EXPORTER_OTLP_INSECURE` element. `scorpio.additionalEnvVars`,
    `contract-management.additionalEnvVars` and `marketplace.bizEcosystemLogicProxy.additionalEnvVars` are already in
    `lists:`. Add rows for `tm-forum-api.defaultConfig.additionalEnvVars`,
    `marketplace.bizEcosystemChargingBackend.extraEnvVars` and `fdsc-edc.common.deployment.additionalEnvVars`, with
    `base` copied from the chart's `values.yaml`, so the existing base test (`internal/render/proxy_test.go`) pins
    them. The elements replace the base elements of their keys in place (Step 1). Check whether fdsc-edc's
    per-deployment `additionalEnvVars` replaces the `common` list. If it does, the purpose text names that case.
  - `headersSecret` (`secretName`): no target.
  - A requirement `{name: "{{ .infra.otlp.headersSecret }}", keys: [OTEL_EXPORTER_OTLP_HEADERS,
    QUARKUS_OTEL_EXPORTER_OTLP_TRACES_HEADERS]}`, both with the same `authorization=…` value. Its purpose says the chart
    has no key for it, so the user adds the Secret to the workloads' `envFrom`. It also names which workloads read
    which key: the OTel Java agent and SDK ones (fdsc-edc, tm-forum-api, contract-management, marketplace, the
    umbrella's own) read the first, Scorpio reads the second. Keycloak gets `OTEL_EXPORTER_OTLP_*` from
    `keycloak-env-secret.yaml`. Before writing its line, check against the Keycloak 26.7 tracing docs which header
    variable it honours, and list that under the matching key.

  `tracing.enabled` is not written; it belongs to the feature (US-5.3).

**`keycloak`.** Title "Credential issuer (Keycloak)", `features: [identity.issuer]`. Its own `external` mode excludes
that feature, which Step 1's own-exclusion rule allows: the dependency is hidden while issuance is off and no mode is
chosen, and stays visible with `external` chosen.
- `bundled`: no targets. The switch belongs to `identity.issuer`, and `true` is the chart default.
- `external`: const `keycloak.enabled: false`, `excludes: [identity.issuer]`, and these questions, all without
  targets:
  - `url` (`url`): Keycloak's base URL.
  - `realm` (`realm`).
  - `issuer` (`url`): default `{{ .infra.keycloak.url }}/realms/{{ .infra.keycloak.realm }}`.
  - `credentialEndpoint` (`url`): default `…/protocol/oid4vc/credential`.
  - `tokenEndpoint` (`url`): default `…/protocol/openid-connect/token`.

  Defaults are templates over the same dependency's answers.

**Rules.** Three `inClusterReference` warnings in `rules:`, stage `infrastructure`, field `infrastructure.<dep>`:
- `keycloak-external-references`: when `infrastructure.keycloak` equals `external`; hosts
  `{{ .target.release }}-keycloak` and `{{ .host.keycloak }}`; except `{{ .infra.keycloak.url }}`; skip `keycloak`.
  The `except` matters because `host.keycloak` still derives `keycloak.<domain.base>` under exclusion while Stage 3
  hides it. A platform Keycloak at that very host would otherwise warn on every correct reference, with no answer the
  user could change. The message names the path and says to point it at the existing Keycloak's issuer.
- `otlp-external-references`: when `infrastructure.otlp` equals `external`; host
  `{{ .target.release }}-opentelemetry-collector`; skip `opentelemetry-collector`. It catches a pinned endpoint
  element, the APISIX `opentelemetry` plugin's `collector.address` (k3s/monitoring.yaml:225) and the
  `audit_otlp_endpoint` inside the consent plugin's JSON (k3s/provider.yaml:550, 554).
- `vault-external-references`: when `infrastructure.vault` equals `external`; host `{{ .target.release }}-vault`;
  skip `vault`. It catches the loaded APISIX route to Vault (k3s/provider.yaml:656).

Tests, table-driven:
- `internal/render/external_test.go`: with each dependency in `external` and every question answered, the render
  writes exactly the listed paths and the subchart switch `false`. With the mode `bundled`, Vault writes only
  `vault.enabled: true`, and `otlp` and `keycloak` write nothing. With no mode, it writes nothing for the
  dependency. Keycloak `external` writes only `keycloak.enabled`. Vault writes both the top-level and the `fdsc-edc`
  mirror, and never `*.token`. OTLP `external` writes the endpoint and protocol elements into all six env lists
  (plus fdsc-edc's `INSECURE`) in the base element's place, and keeps every other base element of those lists.
  Loading `k3s/monitoring.yaml` with `otlp` `external`: both marketplace lists hold their two loaded elements
  followed by the endpoint and protocol elements, and nothing is pinned or withheld. A loaded endpoint element with
  another value stays pinned and shows as `pinned` in `render.Diff`. A model test asserts, for the three new
  dependencies, that no mode target writes
  `<key>.enabled` for a top-level key some catalogue feature lists in `keys:`, except an `external` switch to `false`
  whose mode excludes that feature or whose dependency is gated on it (`keycloak`, `opentelemetry-collector`).
- Extend `TestDatabasesTakeNoCredentials` in `internal/render/credentials_test.go`. Rename it if it now covers more,
  for example `TestExternalTakesNoCredentials`.
  - Add rows for `vault`, `otlp` and `keycloak`, with sentinels for `url`, `secretKey`, `realm` and `bool`.
  - Extend `credentialFreeTypes` and `declaredConstants` (for example `grpc`).
  - Assert that no rendered leaf whose last key ends in `token` or `password` receives a value. The key-name keys
    `existingSecretTokenKey` and `*Key` are exempt, as the password check already handles them.
  - Assert that the profile bytes hold nothing but sentinels and declared constants.
- `internal/requirements/external_test.go`: in `external`, each of `vault` and `otlp` contributes exactly one
  Secret with its keys. The Vault key follows the `tokenKey` answer, and the OTLP Secret carries both header keys. Without the Secret answer, or in `bundled`,
  there is none. Keycloak contributes none. (The exclusion rows of this file come with Step 3.)
- Keep these green, updating their exclusion or coverage tables where the new mode targets require it, with each
  row naming US-4.5:
  - `internal/render/provider_test.go` (`TestProviderKeySet` and the rest), including the new env element leaves;
  - `internal/model` coverage and role-matrix tests;
  - the `internal/check` and `internal/load` corpus tests. Their classification does not change: the load
    classifier only touches elements whose key a target writes (`elementRules`), and no `k3s/*.yaml` file holds any of
    `OTEL_EXPORTER_OTLP_{ENDPOINT,PROTOCOL,INSECURE}` or `QUARKUS_OTEL_EXPORTER_OTLP_TRACES_{ENDPOINT,PROTOCOL}`
    (monitoring.yaml's lists hold `OTEL_SDK_DISABLED` and `OTEL_SERVICE_NAME` only). The provider fixture profile
    sets no `otlp` mode, so `TestProviderKeySet` renders no new element. A load test pins monitoring.yaml's classes.
- `internal/check`: the three reference rules over the loaded `k3s/provider.yaml` (plus `k3s/monitoring.yaml` for
  OTLP). With the mode `external`, Keycloak warns at `vcCredentials.issuers[0].issuerURL`, `…tokenURL`, the
  dashboard provider's `issuer` and `fdsc-dashboard.keycloak.url`, and nothing under `keycloak.*`. OTLP warns at the
  APISIX collector address and both consent-plugin JSON leaves. Vault warns at the APISIX route's upstream node.
  With the mode `bundled` or unset, none fires, and after the user edits a value to the external host, its warning
  goes. With `infra.keycloak.url` `https://keycloak.<domain.base>` (the derived `host.keycloak`), references to
  that host do not warn and references to `<release>-keycloak` still do.
- Check that `vault.enabled`, `opentelemetry-collector.enabled` and `keycloak.enabled` interact correctly with
  the `noProxyServices` `enabledKeys` and the `caCoverage` rule components (`keycloak` drops out when disabled).
  Add a test where the behaviour changes.
- Acceptance: `go test ./...` and `make lint` are green, and `helm template` of a values file rendered with all
  three dependencies `external` succeeds. Generate it with a test helper or `dsc-config generate`, and run it once
  manually; this is not a CI test.

### Step 3: Feature exclusion and the external-issuer accessor in the core
- In `internal/profile`, apply `Bundle.Excluded` over `p.Infrastructure`'s chosen modes everywhere a feature's
  effective state is read. Because the compiled list is closed over `requires`, `identity.wallets` and
  `identity.eidas` are excluded together with `identity.issuer`, each with the same `excludedBy`. Use one helper, for
  example `func (p Profile) FeatureEnabled(b model.Bundle, id string) bool`, and route these callers through it:
  - `FeatureChoices`: an excluded feature reports `Offer: not-offered`, `Enabled: false` and a new field
    `ExcludedBy` (dependency id, json `excludedBy,omitempty`).
  - `SetFeature(…, true)`: refuse an excluded feature with a new `ErrFeatureExcluded`; turning it off stays allowed.
  - `FeaturesOn`: give it a bundle-aware variant, or add the exclusion to its callers in
    `internal/prerequisites/prerequisites.go:46` and `internal/check/check.go:160,290`.
  - `RoleChangeTo` / `role.go`: an excluded feature is off on both sides.

  The stored `features` map is never rewritten, so switching Keycloak back to `bundled` restores the earlier state.
- **Exclusion is not display-only.** Features on a question, row, ingress or foundation gate display only. That
  stays so for a feature that is merely off, which is US-5.3's render gating. An *excluded* feature also removes what
  it gates from the output, because the component it configures is not deployed. Using the `Features` that Step 1
  copies onto compiled targets and requirements, with one shared predicate over `Bundle.Excluded`:
  - `internal/render` skips every target whose `Features` include an excluded feature. That covers the Postgres
    `keycloak` row (`keycloak.database.*`), the `keycloak` ingress row and the `host.keycloak` foundation
    (`keycloak.ingress.*`). Answers still resolve, so a derived default that reads a skipped foundation is
    unaffected.
  - `internal/requirements.Secrets` skips every requirement whose `Features` include an excluded feature. That
    covers the Postgres `keycloak` row's Secret, whose default name `{{ .target.release }}-keycloak-postgres`
    would otherwise resolve, and the `keycloak` ingress row's TLS Secret under certManager `external`. NEXT_STEPS and
    the later US-8.10 missing-Secret check read this list, so they inherit the skip.
  - `internal/check`: open questions, `distinct` (the `host.keycloak` collision) and the other rules skip excluded
    items, as `FeaturesOn` already makes rules gated on the feature stop firing.

  The same predicate also skips everything of a foundation that a chosen mode `omits` (`Bundle.Omitted`):
  - `internal/render` skips its targets, compacts the owned lists they sat in and leaves out `join` args that read
    only omitted foundations (Step 1). Under Vault `external`, APISIX `ingress.hosts` and `tls[0].hosts` lose the
    Vault element, and the alt-names join loses `vault.<domain>`.
  - `internal/check` treats it as not open and leaves it out of `distinct`, so `host.vault` takes no part in
    `host-collision`.
  - `internal/requirements.Secrets` needs no new rule for `host.vault`, which has no requirement of its own. The
    predicate still covers omitted foundations, so a later one with a requirement is skipped too.

  This uses the existing `Features` lists, not `when`: `when` only supports `equals` on one answer and cannot say
  "Keycloak is not `external`" for every item gated on the features that mode excludes.
- New core package `internal/issuer`, modelled on `internal/dataspace`, with no HTTP:
  - Answer-id constants for `infra.keycloak.{url,realm,issuer,credentialEndpoint,tokenEndpoint}`.
  - `External(b model.Bundle, p profile.Profile) (Issuer, bool, error)`, through `render.Answers`, so derived
    defaults count. It returns the resolved values when Keycloak's mode is `external`, and `ok=false` otherwise.
    This is the hook Stage 6 / US-5.5 uses.
  - A package GoDoc line.
- Tests, table-driven:
  - `internal/profile/choices_test.go` and `role_test.go`:
    - excluded feature off and not offered, with `excludedBy`;
    - `identity.wallets` and `identity.eidas`, recorded `enabled: true`, off and not offered with `excludedBy:
      keycloak`, and restored after leaving `external`;
    - `SetFeature` on an excluded feature refused when turning it on, allowed when turning it off;
    - recorded `source: user` state restored after leaving `external`;
    - preset-recommended `identity.issuer` off under exclusion.
  - `internal/check` and `internal/prerequisites`: a rule or prerequisite gated on `identity.issuer` no longer fires
    under exclusion. The Postgres `keycloak` row, gated on `identity.issuer`, is not open, and `host.keycloak` takes
    no part in `host-collision`.
  - `internal/requirements/external_test.go`: Keycloak `external` plus Postgres `external` lists no `keycloak`
    Postgres Secret (the other rows' Secrets stay), and Keycloak `external` plus certManager `external` lists no
    `keycloak` ingress TLS Secret. With Keycloak `bundled`, both are listed again.
  - `internal/render/external_test.go`: Keycloak `external` plus Postgres `external` renders no `keycloak.database.*`
    and no `keycloak.ingress.*`. With Keycloak `bundled`, both render again. Vault `external` with `domain.base`
    answered:
    - APISIX `ingress.hosts` and `tls[0].hosts` have twelve contiguous elements, without the Vault host, and the
      former elements 10–12 now sit at 9–11;
    - the alt-names annotation lacks `vault.<domain>` and has no empty part;
    - with Vault `bundled`, the output equals today's.
  - `internal/check`: under Vault `external`, `host.vault` is not open and a collision with another host is not
    reported.
  - `internal/requirements/external_test.go`: under Vault `external` plus certManager `external`, the APISIX TLS Secret
    is still listed once, and nothing for `host.vault`.
  - `internal/issuer/issuer_test.go`: bundled, unset, external with derived endpoints, and external with given
    endpoints.
- Acceptance: `go test ./...` and `make lint` are green. `internal/layering_test.go` still passes, so the new
  package does not import `net/http`.

### Step 4: Server and UI — Secret keys on Stage 4, exclusion note on Stage 5
- `internal/server/infrastructure.go`: each question that a requirement names gets a `requirement` object
  `{keys, purpose}` on its `questionBody`. That covers:
  - mode `requirements:` whose name is that question;
  - `perComponent` rows, with the row's `secretKeys`/`purpose`;
  - `perIngressQuestion`.

  A templated key is reported as its template source plus the answer id it reads, so the UI can show the current
  answer, for example Vault's `tokenKey`. Each mode body gets `excludes`, the compiled closed list from Step 1, and
  `omits`. Extend
  `internal/server/infrastructure_test.go` table-driven for vault, otlp, keycloak, postgres and certManager.
- `internal/server/role.go` (feature choices): pass `excludedBy` through. `SetFeature`'s `ErrFeatureExcluded` maps
  to 409, following how the existing errors there are mapped. Test it.
- UI:
  - `ui/src/api/infrastructure.ts`, `ui/src/api/features.ts`: types for `requirement` and `excludes`/`excludedBy`.
  - **Exclusion on the client.** Stages 3 and 4 decide visibility from the stored `answers.features`
    (`featureOff` in `ui/src/state/foundations.ts:296`, used by `infraHidden` in `state/infrastructure.ts:90`, by
    `state/scan.ts:70` and by `stages/Foundations.tsx`). Add a pure `excludedFeatures(dependencies,
    infrastructure)` in `state/infrastructure.ts`: the union of the chosen modes' `excludes`, which the server already
    closed over `requires`. `featureOff` takes that set and treats an excluded feature as off. Thread the set into
    every caller above. The UI recomputes the closure nowhere, and it needs no extra round trip: a mode change on
    Stage 4 hides the dependent items at once, matching what the Go side skips. A sibling
    `omittedFoundations(dependencies, infrastructure)` builds the union of the chosen modes' `omits`, and Stage 3
    hides those foundations (`host.vault` under Vault `external`).
  - **A dependency's own exclusion.** The visible-dependencies filter (`state/infrastructure.ts:134`) checks each
    dependency against the excluded set *minus* its own chosen mode's `excludes`, mirroring `DependencyGated`. Its
    mode questions need no special case, because the server sends their `features` without the mode's own
    exclusions (Step 1).
  - `ui/src/stages/Infrastructure.tsx` and `infrastructureText.ts`: below every Secret-name field, show "This
    Secret must hold the keys …", with the purpose from bundle data. For a templated key, show the live answer.
    Below a mode that excludes features, add a note that it turns issuance off, with the feature titles from bundle
    data. The Keycloak external questions render through the existing field components (`url`, `realm`).
  - Stage 4, below the OTLP `external` mode: the render's `Tree.Withheld` entries whose list is one the mode writes
    into (an `edited` loaded list), with the wording `egressText.ts` already uses for withheld elements. The
    `*-external-references` warnings reach Stage 4 through the existing findings display; no new UI is needed.
  - `ui/src/stages/Features.tsx`: an excluded feature shows as not offered, with "Provided by the existing
    Keycloak (Stage 4)" UI copy and a link to Stage 4. Its toggle is disabled.
  - Vitest, table-driven where possible: `Infrastructure.test.tsx` (keys shown per dependency, templated key
    follows the answer, exclusion note), `Features.test.tsx` (excluded feature, and `identity.wallets` excluded
    with it) and `infrastructureText.test.ts`. A Stage 4 test switches Keycloak to `external` with the stored
    `identity.issuer` still `enabled: true`: the Postgres `keycloak` row and the `keycloak` ingress TLS question
    disappear, and they reappear on `bundled`; the Keycloak dependency and its external questions stay visible
    throughout. A table test of the dependency's own visibility: `identity.issuer` off and mode unset → hidden;
    off and `external` → shown, with its questions; off and `bundled` → hidden. A Stage 3 test does the same for
    `host.keycloak`, and for
    `host.vault` under Vault `external`. A unit test of
    `excludedFeatures` and `featureOff` uses the same rows as the Go `Bundle.Excluded` test.
- No UI field has `type=password`, and no field is labelled token or password. Add a test that walks every rendered
  Stage 4 input for both external modes and asserts this.
- Acceptance: `make ui`, `make test` (Go and `npm test`) and `make lint` are green.

### Step 5: Documentation
- `config-tool/README.md`: a US-4.5 section in the style of the US-4.2/4.4 sections. It covers:
  - the three dependencies with their modes, questions and rendered keys;
  - the no-credential rule and the requirement keys;
  - the issuance exclusion and `internal/issuer`;
  - the new types, templated requirement keys, `omits`, the owned element over a base element and the
    `inClusterReference` rule kind with its three warnings (what the user fixes by hand);
  - the bundle revision 24.
- `doc/config-tool/FEATURE_MODEL.md#integration-modes`: update the Vault, Observability and Keycloak rows to what
  shipped. That means token auth only with `host.vault` omitted, OTLP rewiring the umbrella's `tracing` block and the
  subchart env entries with the headers Secret listed but not rendered, and Keycloak answers only with
  `identity.issuer` and its dependents excluded and their items left out of the output. Link ADR 0030.
- `doc/config-tool/SECRETS.md#b--credentials-of-things-outside-the-chart`: Vault key `<tokenKey>` (default `token`)
  and OTLP `OTEL_EXPORTER_OTLP_HEADERS` plus `QUARKUS_OTEL_EXPORTER_OTLP_TRACES_HEADERS`. State that AppRole and Kubernetes auth are not offered yet.
- `doc/config-tool/USER_JOURNEY.md#stage-4--infrastructure`: align the "Secret store" and "Observability" lines
  with the modes that shipped, and add the Keycloak line.
- `AGENTS.md`, "Config tool" section: mark US-4.4 shipped and set US-4.5 to shipped, keeping its one-paragraph
  summary.
- Finalise ADR 0030 against what was implemented.
- Acceptance: `.github/scripts/check-links.sh` passes on the changed docs, and every claim matches the bundle and
  the code.
