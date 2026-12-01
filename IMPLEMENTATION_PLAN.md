# Implementation Plan: [E4 Infrastructure] US-4.5 — Everything external (endpoints and Secret names, no credentials)

## Overview
Add three Stage 4 dependencies to `config-tool/model/10.16.0/bundle.yaml`: `vault`, `otlp` and `keycloak`. Each gets a
`bundled` mode and an `external` mode. `external` renders only endpoint and Secret-reference keys, disables the
subchart, and registers its Secret with its keys in `requirements.Secrets`. No question can hold a credential.
An existing Keycloak also turns the `identity.issuer` feature off and stops offering it, and a core accessor tells
Stage 6 (US-5.5) which issuer to configure against.

Scope (decided by wistefan on the ticket, 2026-12-01):
- **Vault `external`, token auth only.** The tool asks for the address, an existing Secret and the key the token
  sits under. It writes `vault.enabled: false`, `vault.hashicorp.{url,existingSecret,existingSecretTokenKey}` and
  the hand-copied mirror `fdsc-edc.common.config.vault.hashicorp.{url,existingSecret,existingSecretTokenKey}`.
  `token` is never written, so the chart's `"root"` default stays inert, because every template prefers
  `existingSecret` (`_helpers.tpl:620`, `identityhub-cm.yaml:50`, `identityhub-deployment.yaml:293`). The
  unsealer (`vault.unattended.*`) and `vault.server.dev.*` stay untouched. AppRole and Kubernetes auth are out of
  scope, because the chart has no keys for them.
- **OTLP `external` (option b).** The tool asks for the endpoint, the protocol, `insecure` and the name of the Secret
  that holds the authorization header. It writes `opentelemetry-collector.enabled: false` and
  `tracing.exporter.otlp.{endpoint,protocol,insecure}`. The chart has **no** headers key, so the Secret name stays an
  answer and a requirement, and no chart key is invented for it. The Secret's key is `OTEL_EXPORTER_OTLP_HEADERS`
  (value `authorization=Bearer …`), the standard OTel SDK variable, so the user can mount it through a workload's
  `envFrom`. NEXT_STEPS says so in the purpose text. *Reviewer: the earlier analysis comment with the exact option-b
  wording was not available to the planner. If option b named a different key or wiring, change only the
  requirement's key and purpose in Step 2.*
- **Existing Keycloak, answers only.** The tool asks for the base URL, the realm and the credential endpoints, and
  writes only `keycloak.enabled: false`. The mode `excludes` `identity.issuer`, so that feature is forced off and not
  offered. The exclusion is computed and never stored, so switching back restores the recorded or preset state. No
  Keycloak Secret is registered: nothing the tool renders references one. The client credential belongs to
  US-5.5, which configures against the issuer. ADR 0030 records this.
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
  `internal/requirements/requirements.go` without changing behaviour; its existing tests must pass unchanged.
- **`excludes` on a mode** in `internal/model/infrastructure.go`: `Mode.Excludes []string` (yaml `excludes`), the
  feature ids that a chosen mode forces off and stops offering. At compile time, refuse:
  - an unknown feature id;
  - a feature listed twice;
  - an excluded feature that the same dependency lists in `features:`, because the dependency would hide itself.

  Add the accessor `Bundle.ExcludedBy(feature, modes map[string]string) (dep string, ok bool)` (dependency id →
  chosen mode).
- Document the three additions in the field glossary at the top of `model/10.16.0/bundle.yaml`. Comments only: no
  entries and no revision bump.
- Write `doc/adr/0030-config-tool-external-dependencies.md` in the format of ADR 0027/0029. It records:
  - the token-only Vault and the double write to `vault.hashicorp` and `fdsc-edc.common.config.vault.hashicorp`;
  - OTLP option b, with no chart headers key and the Secret as a requirement only;
  - Keycloak as answers only, with the `excludes` mechanism, the computed exclusion and no Secret until US-5.5;
  - templated requirement keys;
  - the two new types;
  - why `cluster` modes (an existing in-cluster Vault or collector) are left out.

  Add the ADR to `doc/adr/README.md`.
- Acceptance:
  - Table-driven tests in `internal/model` (`foundations_test.go`, `requirements_test.go`,
    `infrastructure_test.go`) cover valid and invalid values of both types, templated keys (a valid key, a
    reserved ref, an unknown ref, resolve and skip) and every `excludes` refusal.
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
    ["{{ .infra.vault.tokenKey }}"]}`. Its purpose is a Vault token with read/write on the connector's KV path.

**`otlp`.** Title "Tracing (OTLP collector)", `features: [obs.tracing]`.
- `bundled`: `opentelemetry-collector.enabled: true`.
- `external`: const `opentelemetry-collector.enabled: false`, plus these questions:
  - `endpoint` (`url`): copied to `tracing.exporter.otlp.endpoint`.
  - `protocol` (`choice` `grpc` | `http/protobuf`, default `grpc`): copied to `tracing.exporter.otlp.protocol`.
  - `insecure` (`bool`, default `false`, help: only for a plaintext `http://` collector): copied to
    `tracing.exporter.otlp.insecure`.
  - `headersSecret` (`secretName`): no target.
  - A requirement `{name: "{{ .infra.otlp.headersSecret }}", key: OTEL_EXPORTER_OTLP_HEADERS}`. Its purpose names
    the `authorization=…` form and says the chart has no key for it, so the user adds the Secret to the workloads'
    `envFrom`.

  `tracing.enabled` is not written; it belongs to the feature (US-5.3).

**`keycloak`.** Title "Credential issuer (Keycloak)". Deliberately no `features:`: see Step 1's self-hide check.
- `bundled`: `keycloak.enabled: true`.
- `external`: const `keycloak.enabled: false`, `excludes: [identity.issuer]`, and these questions, all without
  targets:
  - `url` (`url`): Keycloak's base URL.
  - `realm` (`realm`).
  - `issuer` (`url`): default `{{ .infra.keycloak.url }}/realms/{{ .infra.keycloak.realm }}`.
  - `credentialEndpoint` (`url`): default `…/protocol/oid4vc/credential`.
  - `tokenEndpoint` (`url`): default `…/protocol/openid-connect/token`.

  Defaults are templates over the same dependency's answers.

Tests, table-driven:
- `internal/render/external_test.go`: with each dependency in `external` and every question answered, the render
  writes exactly the listed paths and the subchart switch `false`. With the mode `bundled`, it writes only the
  switch `true`. With no mode, it writes nothing for the dependency. Keycloak `external` writes only
  `keycloak.enabled`. Vault writes both the top-level and the `fdsc-edc` mirror, and never `*.token`.
- Extend `TestDatabasesTakeNoCredentials` in `internal/render/credentials_test.go`. Rename it if it now covers more,
  for example `TestExternalTakesNoCredentials`.
  - Add rows for `vault`, `otlp` and `keycloak`, with sentinels for `url`, `secretKey`, `realm` and `bool`.
  - Extend `credentialFreeTypes` and `declaredConstants` (for example `grpc`).
  - Assert that no rendered leaf whose last key ends in `token` or `password` receives a value. The key-name keys
    `existingSecretTokenKey` and `*Key` are exempt, as the password check already handles them.
  - Assert that the profile bytes hold nothing but sentinels and declared constants.
- `internal/requirements/external_test.go`: in `external`, each of `vault` and `otlp` contributes exactly one
  Secret with its keys. The Vault key follows the `tokenKey` answer. Without the Secret answer, or in `bundled`,
  there is none. Keycloak contributes none.
- Keep these green, updating their exclusion or coverage tables where the new mode targets require it, with each
  row naming US-4.5:
  - `internal/render/provider_test.go` (`TestProviderKeySet` and the rest);
  - `internal/model` coverage and role-matrix tests;
  - the `internal/check` and `internal/load` corpus tests.
- Check that `vault.enabled`, `opentelemetry-collector.enabled` and `keycloak.enabled` interact correctly with
  the `noProxyServices` `enabledKeys` and the `caCoverage` rule components (`keycloak` drops out when disabled).
  Add a test where the behaviour changes.
- Acceptance: `go test ./...` and `make lint` are green, and `helm template` of a values file rendered with all
  three dependencies `external` succeeds. Generate it with a test helper or `dsc-config generate`, and run it once
  manually; this is not a CI test.

### Step 3: Feature exclusion and the external-issuer accessor in the core
- In `internal/profile`, apply `Bundle.ExcludedBy` over `p.Infrastructure`'s chosen modes everywhere a feature's
  effective state is read. Use one helper, for example `func (p Profile) FeatureEnabled(b model.Bundle, id string)
  bool`, and route these callers through it:
  - `FeatureChoices`: an excluded feature reports `Offer: not-offered`, `Enabled: false` and a new field
    `ExcludedBy` (dependency id, json `excludedBy,omitempty`).
  - `SetFeature(…, true)`: refuse an excluded feature with a new `ErrFeatureExcluded`; turning it off stays allowed.
  - `FeaturesOn`: give it a bundle-aware variant, or add the exclusion to its callers in
    `internal/prerequisites/prerequisites.go:46` and `internal/check/check.go:160,290`.
  - `RoleChangeTo` / `role.go`: an excluded feature is off on both sides.

  The stored `features` map is never rewritten, so switching Keycloak back to `bundled` restores the earlier state.
- New core package `internal/issuer`, modelled on `internal/dataspace`, with no HTTP:
  - Answer-id constants for `infra.keycloak.{url,realm,issuer,credentialEndpoint,tokenEndpoint}`.
  - `External(b model.Bundle, p profile.Profile) (Issuer, bool, error)`, through `render.Answers`, so derived
    defaults count. It returns the resolved values when Keycloak's mode is `external`, and `ok=false` otherwise.
    This is the hook Stage 6 / US-5.5 uses.
  - A package GoDoc line.
- Tests, table-driven:
  - `internal/profile/choices_test.go` and `role_test.go`:
    - excluded feature off and not offered, with `excludedBy`;
    - `SetFeature` on an excluded feature refused when turning it on, allowed when turning it off;
    - recorded `source: user` state restored after leaving `external`;
    - preset-recommended `identity.issuer` off under exclusion.
  - `internal/check` and `internal/prerequisites`: a rule or prerequisite gated on `identity.issuer` no longer fires
    under exclusion. The Postgres `keycloak` row, gated on `identity.issuer`, is hidden and not open.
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
  answer, for example Vault's `tokenKey`. Each mode body gets `excludes` (feature ids). Extend
  `internal/server/infrastructure_test.go` table-driven for vault, otlp, keycloak, postgres and certManager.
- `internal/server/role.go` (feature choices): pass `excludedBy` through. `SetFeature`'s `ErrFeatureExcluded` maps
  to 409, following how the existing errors there are mapped. Test it.
- UI:
  - `ui/src/api/infrastructure.ts`, `ui/src/api/features.ts`: types for `requirement` and `excludes`/`excludedBy`.
  - `ui/src/stages/Infrastructure.tsx` and `infrastructureText.ts`: below every Secret-name field, show "This
    Secret must hold the keys …", with the purpose from bundle data. For a templated key, show the live answer.
    Below a mode that excludes features, add a note that it turns issuance off, with the feature titles from bundle
    data. The Keycloak external questions render through the existing field components (`url`, `realm`).
  - `ui/src/stages/Features.tsx`: an excluded feature shows as not offered, with "Provided by the existing
    Keycloak (Stage 4)" UI copy and a link to Stage 4. Its toggle is disabled.
  - Vitest, table-driven where possible: `Infrastructure.test.tsx` (keys shown per dependency, templated key
    follows the answer, exclusion note), `Features.test.tsx` (excluded feature) and `infrastructureText.test.ts`.
- No UI field has `type=password`, and no field is labelled token or password. Add a test that walks every rendered
  Stage 4 input for both external modes and asserts this.
- Acceptance: `make ui`, `make test` (Go and `npm test`) and `make lint` are green.

### Step 5: Documentation
- `config-tool/README.md`: a US-4.5 section in the style of the US-4.2/4.4 sections. It covers:
  - the three dependencies with their modes, questions and rendered keys;
  - the no-credential rule and the requirement keys;
  - the issuance exclusion and `internal/issuer`;
  - the new types and templated requirement keys;
  - the bundle revision 24.
- `doc/config-tool/FEATURE_MODEL.md#integration-modes`: update the Vault, Observability and Keycloak rows to what
  shipped. That means token auth only, the headers Secret listed but not rendered, and Keycloak answers only with
  `identity.issuer` excluded. Link ADR 0030.
- `doc/config-tool/SECRETS.md#b--credentials-of-things-outside-the-chart`: Vault key `<tokenKey>` (default `token`)
  and OTLP `OTEL_EXPORTER_OTLP_HEADERS`. State that AppRole and Kubernetes auth are not offered yet.
- `doc/config-tool/USER_JOURNEY.md#stage-4--infrastructure`: align the "Secret store" and "Observability" lines
  with the modes that shipped, and add the Keycloak line.
- `AGENTS.md`, "Config tool" section: mark US-4.4 shipped and set US-4.5 to shipped, keeping its one-paragraph
  summary.
- Finalise ADR 0030 against what was implemented.
- Acceptance: `.github/scripts/check-links.sh` passes on the changed docs, and every claim matches the bundle and
  the code.
