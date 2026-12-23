# FIWARE Data Space Connector

## Overview
Umbrella Helm chart repository that bundles all components of the FIWARE Data
Space Connector (DSC) -- identity, DSP (EDC/Rainbow), contract management,
marketplace -- into a single deployable artifact. No application code lives
here; this repo is packaging and integration glue.

## Tech Stack
- Packaging: Helm 3 (umbrella chart with subchart dependencies).
- Components deployed: EDC-based IdentityHub (Java 21), fdsc-edc (Java 21),
  Rainbow DSP (Rust), Keycloak 26.7.x (CloudPirates chart 0.21.19; upstream
  image `docker.io/keycloak/keycloak:26.7.0`), Scorpio Broker (Quarkus/Java),
  TMForum API (Java), Contract Management, Business API Ecosystem, MongoDB,
  HashiCorp Vault, cert-manager, OpenTelemetry Collector.
- Build / Release: GitHub Actions (`.github/workflows/`), helm package +
  publish to `gh-pages`. Top-level `pom.xml` drives local k3s-based
  integration tests (`it/`).
- Test: helm lint, helm template, helm-unittest (`charts/data-space-connector/tests/`),
  k3s integration tests under `it/`.

## Project Structure
```
charts/
  data-space-connector/       # umbrella chart (THE thing)
    Chart.yaml                # dependencies: decentralizedIam, keycloak,
                              # scorpio, tm-forum-api, contract-management,
                              # marketplace, fdsc-edc, vault, did, cert-manager,
                              # opentelemetry-collector
    values.yaml               # ~4190 lines -- every knob lives here
    templates/                # in-chart manifests (see below)
    tests/                    # helm-unittest suites
      tracing_test.yaml       # OTEL tracing tests (33 tests, 361 asserts)
  trust-anchor/               # secondary chart: TIR/TIL, Zalando postgres, and
                              # the consent authority (consent-manager +
                              # consent-facade subcharts, NetworkPolicies).
                              # No values.schema.json; tests in tests/

charts/data-space-connector/templates/
  identityhub-deployment.yaml # EDC IdentityHub (Java, tractusx/identityhub)
  rainbow-deployment.yaml     # Rainbow DSP (Rust, quay.io/wi_stefan/rainbow)
  dsconfig-deployment.yaml    # static /.well-known/data-space-configuration
  dsconfig-cm.yaml / -service.yaml
  identityhub-cm.yaml / -datasource-cm.yaml / -logging.yaml / -ingress.yaml
  identityhub-service.yaml
  participant-registration-job.yaml
  participant-registration.yaml
  mongodb.yaml                # internal MongoDB (when not using operator)
  cert-manager-issuer.yaml, elsi-secret.yaml, issuance-secrets.yaml
  bae-prep-cm.yaml, ca-script.yaml, credentials-script.yaml
  extra-manifests.yaml, realm.yaml
  _helpers.tpl, _realm.tpl

doc/
  README.md                   # docs index
  deployment-integration/     # role-based and scenario-based guides
    observability/README.md   # OTEL tracing guide (architecture, per-component)
  flows/                      # mermaid sequence diagrams
  release-notes/              # per-version changelogs
    9-x.md                    # 9.0.0 breaking changes + 9.1.0 OTEL tracing
  adr/                        # architecture decision records

it/                           # k3s-based integration tests (Maven-driven)
k3s/                          # k3s bootstrap manifests for local dev
  provider.yaml               # 1300 lines, no observability section yet
helpers/                      # reference assets (e.g. Gaia-X trust anchors)
schema/                       # JSON schemas used by components
.github/workflows/            # check.yaml, test.yaml, pre-release.yml,
                              # release.yml, stale-issues.yaml
pom.xml                       # drives local-deploy + integration tests
```

## Build & Test
- Dependency fetch: `helm dependency update charts/data-space-connector`
- Lint: `helm lint charts/data-space-connector`
- Render: `helm template test charts/data-space-connector -f <values>.yaml`
- Unit tests: `helm unittest charts/data-space-connector` (runs in CI). The
  trust-anchor chart lives in its own repo (FIWARE/trust-anchor) and is tested there.
- Values schema: `.github/scripts/values-schema.sh` regenerates
  `values.schema.json` from `values.yaml`; `--check` fails when it is stale
  (requires helm-unittest plugin, pinned to v0.6.3 in CI)
- Integration (local k3s, slow): `mvn -f pom.xml verify`
- CI entry points: `.github/workflows/check.yaml` (lint) and
  `.github/workflows/test.yaml` (helm-unittest + integration).

## Key Conventions
- Every `values.yaml` key carries a `# --` comment (helm-docs format) so
  the values table in `README.md` regenerates cleanly. Keep new values
  documented the same way.
- `values.schema.json` is generated from `values.yaml` and validates this
  chart's own keys: a key that is not in `values.yaml` is refused. Every key
  a template reads must therefore be declared, with a default the template
  treats as unset. Regenerate the schema after any change to `values.yaml`.
  Add a `# @schema` block right above a key when its default does not tell
  the generator enough:
  - an empty default (`key:`) or one that also takes another type:
    `type: [string, "null"]`, `type: [string, integer]`, ...;
  - a map that takes arbitrary keys (annotations, labels, resources,
    security contexts, env maps, ...), and every subchart's key:
    `type: object`, `additionalProperties: true` and `properties: {}`.
  A value removed from under a subchart's key, which the schema cannot
  refuse, gets a `fail` in `templates/removed-values.yaml`.
- Feature toggles follow `<component>.enabled` and `{{- if ... }}` gates
  wrap the entire template file.
- Container env blocks always end with three extension points in this
  order: `env:` (map), `envValueFrom:` (map), `envFrom:` (secrets/
  configmaps lists). New env vars should respect that pattern and not
  clobber user-provided maps -- append, never overwrite.
- Subchart-specific knobs live under the subchart's alias
  (`fdsc-edc:`, `scorpio:`, `keycloak:`, `contract-management:`,
  `marketplace:`, `decentralizedIam:`, `did:`, `vault:`,
  `cert-manager:`, `opentelemetry-collector:`). The umbrella chart only
  overrides values; it does not template the subcharts' manifests.
- Pod security context is strict (runAsNonRoot, readOnlyRootFilesystem,
  drop ALL capabilities). Any new container must match that.
- Chart version (`charts/data-space-connector/Chart.yaml` `version:`)
  follows semver; bump minor for additive features.
- Comment density: values keys get one `# --` line (two-three when a
  contract needs it); templates explain *why* in `{{- /* ... */}}` blocks
  above non-obvious logic; helm-unittest suites open with a short header
  comment and one `it:` per behaviour. Java IT classes carry one-line
  Javadoc on public constants and step methods. Match that, no more.

## Pod Scheduling Fields
- The chart templates 11 workloads of its own (6 Deployments, 5 Jobs). Pods
  that come from subcharts are configured by overriding the subchart's own
  values, never by templating them here -- see the subchart rule above.
- Deployments carry the full block: `nodeSelector`, `affinity`,
  `tolerations`, `topologySpreadConstraints`, `priorityClassName`. Jobs carry
  `priorityClassName` only; spreading a single-pod Job is meaningless.
- Always gate with `{{- with }}`, never a bare `if` plus interpolation. An
  unset value (`""`, `[]`, `{}`) renders nothing, so upgrading an existing
  release is a no-op. `tests/scheduling_test.yaml` pins that behaviour.
- Field indentation is 6 spaces with `nindent 8` in every one of the 11
  files, Jobs included: their podSpec is `spec.template.spec`, same depth as
  a Deployment's. Watch out for `backoffLimit`, which sits at 2 spaces on the
  Job spec -- appending after it puts the field on the wrong object.
- Each workload hangs off the key it already uses for the rest of its config:
  `identityhub`, `identityhub.bootstrap` (shared by the bootstrap and
  rotation Jobs), `rainbow`, `dataSpaceConfig`, `statusListServer`,
  `statusListServer.redis`, `registration`, `tracing` (both otel helper
  Jobs), `vault.unattended`.
- The last one sits inside a subchart's values namespace. That is deliberate:
  `vault-unsealer-deployment.yaml` reads `$p := .Values.vault.unattended`. The
  subchart does not declare the key and ships no `additionalProperties: false`
  schema, so the extra key is inert for it.
- `status-list-server-redis.yaml` holds a Deployment and a Service in one
  file. The fields belong to the Deployment, before the `---`.
- CRs are not templated workloads: scheduling for `mongodb.yaml` goes through
  `managedMongo.spec.statefulSet`, and for `trust-anchor/postgres.yaml`
  through `managedPostgres.config` (the Zalando CR has its own
  `podPriorityClassName`).
- `identityhub-rotation-job.yaml` is deliberately not a Helm hook and its name
  is pinned by `bootstrap.rotation.instance`. Changing
  `identityhub.bootstrap.priorityClassName` while a completed rotation Job of
  the same name exists fails the upgrade with "field is immutable" until the
  instance is bumped. The other five Jobs are hooks with
  `before-hook-creation`, so they are recreated.

## Documentation
- Docs are link-checked by `.github/scripts/check-links.sh` (lychee in Docker, `lychee.toml`, offline): every
  relative link and `#anchor` in Markdown must resolve. `doc/README.md` keeps a
  doctoc ToC between the `START doctoc`/`END doctoc` markers -- update it
  when adding a heading.
- Every architectural decision should be documented in the ADR format in the folder doc/adr
- Every new/modified feature should be documented in the README.md or its corresponding markdown document in doc/

## OpenTelemetry Tracing (from ticket-28)
The chart already has a full OTEL tracing integration (chart version 9.1.0):
- Global `tracing:` block in `values.yaml` (line ~2731) controls
  `OTEL_*` env vars on all workloads.
- `opentelemetry-collector` subchart (v0.152.0) deploys an in-cluster
  Collector; its config lives in `values.yaml` under
  `opentelemetry-collector.config:` (line ~2806).
- `_helpers.tpl` has six helpers: `dsc.otel.defaultEndpoint`,
  `dsc.otel.endpoint`, `dsc.otel.resourceAttributes`, `dsc.otel.env`,
  plus per-subchart variants (`dsc.otel.scorpio.envList`,
  `dsc.otel.fdscEdc.envList`, `dsc.otel.keycloak.secretName`, etc.).
- The Collector currently uses the **subchart's built-in ConfigMap**
  (`opentelemetry-collector.configMap.create: true` is the default) with
  a `debug` exporter only. Commented-out examples for Tempo, Jaeger, and
  Honeycomb exporters are in `values.yaml` (line ~2850).
- The subchart supports `configMap.create: false` +
  `configMap.existingName: "<name>"` to use a custom ConfigMap; the
  `existingName` field is tpl-rendered so template expressions work.
  The ConfigMap **must** use the key `relay` for the collector config YAML.
- Tracing tests live in `charts/data-space-connector/tests/tracing_test.yaml`.

## Keycloak / OID4VCI wallet issuance (10.x)
10.x migrated Keycloak to the CloudPirates chart + KC 26.6.x/26.7.x with the
post-26.4 OID4VCI model. Hard-won gotchas (full detail in `doc/release-notes/10-x.md`):
- **Image:** since 10.4.0 the chart runs the upstream default
  `docker.io/keycloak/keycloak:26.7.0` (CloudPirates chart 0.21.19) and sets **no**
  `keycloak.image` override. The old `quay.io/seamware/keycloak:26.6.3` fork is
  obsolete — 26.7.0 carries both the Liquibase changeset
  `26.7.0-verifiable-credential` (fixes `column ... version does not exist` on a
  reused pre-26.4 DB) and the OID4VCI QR-endpoint fix.
- **Keystore path:** since KC 26.6.4 the `java-keystore` realm key provider only
  reads keystores from `/opt/keycloak/data/<realm-name>/`. Both the Keycloak
  container's `extraVolumeMounts` entry and `keycloak.signingKey.storePath` (and
  `elsi.storePath`) must sit inside that folder; the init container may keep
  writing to its own `/did-material` mount of the same emptyDir.
- **Credential encryption:** the issuer advertises request + response encryption.
  Wallets that encrypt must set the JWE `kid` and must not send a top-level `alg`
  in `credential_response_encryption`; the EUDI wallet needs
  `eudi-lib-ios-openid4vci-swift` ≥ 0.40.0. Lissi does not encrypt (unaffected).
  Response encryption is not disableable via config (RSA token key always offers RSA-OAEP).
- **DCQL:** `jwt_vc_json` uses `meta.type_values` (array of string arrays);
  sd-jwt uses `meta.vct_values` (flat array); `credential_sets` must be non-null.
- **Realm import:** KC does not re-import an existing realm — recreate it to apply
  `keycloak.realm.*` changes. Bitnami→CloudPirates upgrades need the keycloak
  StatefulSet deleted (immutable-field change).
- **Wallet preset + per-user VCs:** `keycloak.realm.wallets` (Lissi/EUDI clients);
  `wallets.issueCredentialsToUsers: true` auto-assigns realm VCs to declared users.

## Consent Management (ticket-109)
Migrated from the Prometheus-X consent-manager (Node, MongoDB, shared consent
key, authority APISIX facade routes) to `dsc-consent-manager` (Java,
PostgreSQL, validates VCVerifier JWTs itself; chart
`oci://quay.io/fiware/helm-charts/dsc-consent-manager`, API base `/v1`,
ports 8080 API / 9090 management).
- Pieces: trust-anchor chart (manager, authority consent-facade,
  NetworkPolicies, setup Job, DB); DSC chart only wires the provider side
  (`consent-facade`, `consent-owner-resolver`) and has no `consentManagement`
  key of its own.
- The consent-manager's database comes from the Zalando operator
  (`managedPostgres.config.databases`), which creates it on every sync, on a
  fresh cluster and an existing volume alike. The setup Job only owns the two
  Secrets (`consent-manager-env`, `consent-manager-signing-keys`); its
  ServiceAccount and RBAC are optional
  (`consentManagement.setup.serviceAccount` / `.rbac`).
- k3s scenario: `k3s/consent-trust-anchor.yaml` (2nd DSC release
  `consent-authority` in ns `trust-anchor`: keycloak issuer, VCVerifier
  service `consent-manager`), `k3s/consent-trust-anchor-components.yaml`
  (trust-anchor chart values), `k3s/consent-provider.yaml` (APISIX
  consent-filter plugin, image `quay.io/seamware/consent-plugin`).
  Run: `mvn clean deploy -Pconsent`; IT:
  `mvn clean integration-test -Ptest,consent,consent-test`.
- IT: `it/src/test/java/.../components/Consent{Environment,StepDefinitions}.java`,
  `it/src/test/resources/it/consent_management.feature` (tag `@consent`).
- Docs: `doc/CONSENT_MANAGEMENT.md`, ADR `doc/adr/0008` (which supersedes
  `0001`-`0005`) + index `doc/adr/README.md`.
- The consent-filter plugin source is NOT in this repo; only its tag and
  route config live here.

## Data Space Eventing (ticket-97 epic)
- Docs: `doc/eventing/architecture.md` is the non-normative "how it works"
  (§3 events, §4 trust, §5 delivery, §6 detection, §7-§9 attribution, reaction,
  reconciliation); the decisions are ADRs 0010-0018, not a register in it. The
  design-phase `ticket.md`/`questions.md` were removed in ticket-106.
- Wire contract of record: FIWARE/contract-management `api/dataspace-events.yaml`
  (`POST`/`OPTIONS /events`, `POST /subscriptions`,
  `DELETE /subscriptions/{subscriptionId}`), code in `org.fiware.iam.dataspace.*`.
  It wins over `specification.md`, which wins over `architecture.md`.
- Interop spec: `doc/eventing/specification.md`.
- Participant side in this chart (ticket-102): CM config lives at `contract-management.dataspace.events`
  (Micronaut tree, kebab-case, verbatim). The CM subchart renders it into its own refreshable ConfigMap
  (no `subPath`); the umbrella never templates it. Feature needs CM ≥ 3.5.4: 3.5.3 sends
  `scopeType=DATASPACE_MEMBERSHIP`, which the TIL rejects with 400, and runs no reconciliation.
- TIL `POST /issuer?scope=&scopeType=` -- `scopeType` enum is `dataspace-membership`.
- APISIX routes are a subchart list (`decentralizedIam.odrlAuthorization.apisix.routes`): the
  umbrella cannot inject a gated route, so the events route is a documented snippet.
- CI runs `helm unittest` without `helm dependency build`: suites can only target `templates/`.
- Trust anchor side (ticket-106): the publisher is the `contract-management` of the
  `consent-authority` release (DSC chart, ns `trust-anchor`, identity `did:web:dataspace-authority.org`,
  key secret `dataspace-authority.org-tls`, OperatorCredential in secret `vc-operator-credential`).
- CM 3.5.4 publisher gotchas: chart `notification.enabled: false` does not disable notifications (set
  env `NOTIFICATION_ENABLED=false`, copying the OTEL `additionalEnvVars` list); the TIR watcher reads
  the Micronaut service `services.trusted-issuers-registry` (no URL key under `tir-watcher`); CM trusts
  `X-Userinfo`, so `/subscriptions` needs a gateway route like `/events`. Management port 9090 serves
  `POST /events` (manual publish, returns `subscriptions` count), `GET /participants-removed`
  (report) and `POST /refresh`; there is no reconcile trigger (it runs once after
  `participant-removed.reconcile.initial-delay`, then every `interval`).
- IT: `StandardStepDefinitions`' `@Before("not @consent and not @eidas")` wipes the provider TIL;
  every new tag must be excluded there. In-cluster, `*.127.0.0.1.nip.io` resolves to Traefik (coredns).

## TMForum access policies (`access-policy` profile)
Scenario profile; no chart template changes, and the only default-value change is the image pin.
- `mvn clean deploy -Plocal,access-policy`; values in `k3s/access-policy-provider.yaml`, profile in
  `pom.xml`, guide `doc/ACCESS_POLICIES.md`, ADR `doc/adr/0020`.
- The feature is released in FIWARE/tmforum-api 3.1.0 (design under its `doc/access-policies/`). It
  decides reads of `ProductOffering`, `ProductSpecification`, `ServiceSpecification`, `Catalog`,
  `Category` against the entity's top-level `accessPolicy`, asking the ODRL-PAP at `POST /validate`
  with action `read` or `use`.
- The `tm-forum-api` dependency is 0.21.1 (appVersion 3.1.2), but
  `charts/data-space-connector/values.yaml` pins `allInOne.image.tag` and `defaultConfig.image.tag`
  to `2.2.1`: a dependency bump must not move every deployment onto the api's 3.x line. The
  scenario restates `tm-forum-api.allInOne.image.tag: 3.1.2`; it is the only image override left.
- The PAP needs appVersion >= 2.0.0 (before it, `odrl:read`/`odrl:use`/`odrl:assignee` are mapped
  for gateway requests only, so JSON-mode evaluation of a forwarded policy denies everything).
  `decentralized-iam` 3.0.3 bundles odrl-pap chart 2.11.9 with appVersion 2.0.1, so the scenario's
  image pin is gone (taiga #218). 2.0.0 also made the permissions of one policy alternatives: a
  policy with several of them now admits a request satisfying any one. Every policy this repo
  creates has exactly one, and a PAP on an older database warns about the untranslated ones at
  startup.
- Configured through the subchart's own keys since chart 0.20.1 (taiga #218):
  `defaultConfig.accessPolicy.*` renders one `ACCESS_POLICY_*` per key set and nothing while
  `enabled` is false. The backend and `replaceOnUpdate` come from the umbrella's defaults since
  0.21.0 (taiga #220). No `JAVA_TOOL_OPTIONS`, no hand-written `ACCESS_POLICY_*`: a duplicate env
  name breaks the strategic-merge patch on upgrade.
- At `use` the entity sent to the PDP is the **offering**, not the order or quote being written
  (3.1.2, taiga #221). So a `use` rule may read the offering's fields or a credential claim, and a
  rule on the order's own fields matches nothing. Up to 3.1.1 the order was sent and the API
  refused up front every `use` rule it could not prove subject-only off the left operand's IRI,
  which `ovc:leftOperand` (a JSON path) never is -- the whole policy was then dropped fail-closed
  and vetoed the others, so the demo's region rule denied every caller at `use`.
  `access-policy.pdp.matches-action` is ignored since 3.1.2 (WARN at boot); this repo never set it,
  and `resource-constraints.*` now only shapes the decision cache key.
- PDP answer contract: odrl-pap replies `{"allow": true|false, "explanation": [...]}` (explanation
  only on a denial) and tmforum-api reads `allow` since 3.1.0 (2026-12-21). Builds before it read a
  `permitted` field the PAP never sent, which made every decision `PDP_UNAVAILABLE` (404 on get,
  503 on list) -- the symptom to expect if the image tag is ever moved back.
- tmforum-api 3.x needs a storage backend named, which the umbrella's defaults now do
  (`storageBackend: scorpio` + `replaceOnUpdate: false`, see the storage section), so the scenario
  only restates the image tag. `in-memory` must stay in `MICRONAUT_ENVIRONMENTS` (the chart puts it
  there): it declares the three caches the filter needs as eager beans.
- `AccessPolicyConfigurationGuard` fails the startup on an enabled filter without
  `jwt.jwks-uri`/`issuer`/`audience`, and on a plain-http jwks uri whose host is not loopback. In
  k3s the key set is therefore fetched from the verifier's ingress through the squid proxy with
  `MICRONAUT_HTTP_SERVICES_JWKS_PROXY_TYPE`/`_ADDRESS`/`_SSL_INSECURE_TRUST_ALL_CERTIFICATES`.
  `aud` is the verifier service a token was requested for -- `data-service` for every demo flow.
- Outgoing clients are named since 3.1.1 (taiga #219): `jwks` (the key set), `notifications` (hub
  delivery), `pdp`, `ngsi`, `ngsihealth`, each under `micronaut.http.services.<id>.*`. Configure
  the one that needs it, never `micronaut.http.client.*`: before 3.1.1 the key set and the hub
  callbacks shared the default client, so the squid route and the trust-all flag hit both. One
  `services.<id>.ssl.*` key replaces the default ssl block whole; `proxy-type: direct` opts a
  named client out of a default-client proxy (`DirectProxyAddressListener`, not gated by
  `access-policy.enabled`); `services.jwks.url`/`.urls`/`.path` fail the boot, the uri comes from
  `access-policy.jwt.jwks-uri`.
- `defaultConfig.additionalEnvVars` replaces the umbrella's list; the four api settings and nine
  OTEL vars are repeated in the overlay before the three k3s-only ones and must be kept in sync.
- Run with `legacy-bindings: false` (otherwise the EDC `productOfferingTerm[].accessPolicy` bodies
  hide every DSP offering) and `default-decision: allow`. Marketplace is off: it forwards no token.
- The caller's identity is `verifiableCredential.issuer`, so the DID of the keycloak that issued the
  credential in the VCVerifier token. Demo identities, no TIL change needed: the consumer's
  `user-credential` is a `UserCredential` (scope `default` at mp-data-service) ->
  `did:web:fancy-marketplace.biz`; the provider's own `user-credential` is a `LegalPersonCredential`
  (scope `legal`) -> `did:web:mp-operations.org`.

## fdsc-edc 2.x multi-dataspace (ticket-202)
- fdsc-edc 2.x runs `controlplane-dcp` as EDC virtual participant contexts,
  with no legacy mode (no `fdsc.participants.*` means DSP returns 404).
  `controlplane-oid4vc` is unchanged: keep its v3 management API and
  `/api/dsp/2025-1`.
- The fdsc-edc chart (umbrella pins `0.7.10`, appVersion 1.8.7) has no 2.x
  chart published, so the image is pinned through
  `fdsc-edc.common.deployment.image.tag: "2.1.1"` -- the oldest 2.x the DSP
  flows work on. The chart has no keys for the new properties. Set them
  via `fdsc-edc.deployment.dcp.config.additionalProperties`: a string rendered
  without indent, so each continuation line needs exactly 4 leading spaces. A
  per-deployment value replaces the `common` one (mergeOverwrite).
- Context id = participant DID, so the IdentityHub STS alias
  `<did>-sts-client-secret` is reused. DSP: `/api/dsp/<ctx>/<profile>/...`;
  management: `.../v5beta/participants/<ctx>/...` with an OAuth2 JWT
  (`edc.iam.oauth2.issuer`/`jwks.url`, scopes `management-api:*`).
- Upstream reference: SEAMWARE/fdsc-edc `docs/multi-dataspace.md`.

## TMForum storage backend (ticket-208)
- Default: image 2.x on Scorpio. Opt-in: 3.x on PostgreSQL, values only; the
  subchart grew the keys for it in 0.21.0 (taiga #220), so no workaround here.
- `tm-forum-api.defaultConfig.storageBackend` (`scorpio`|`postgresql`|`orion-ld`)
  is rendered into the `MICRONAUT_ENVIRONMENTS` the subchart owns, after the
  cache env (`in-memory`|`redis`) and before `defaultConfig.environments`.
  **No backend named = PostgreSQL**, and broker settings without a named broker
  abort startup -- that is what `templates/tm-forum-api-validation.yaml` guards,
  together with `additionalEnvVars` entries that repeat a rendered var
  (`MICRONAUT_ENVIRONMENTS`, `GENERAL_REPLACE_ON_UPDATE`, a `JAVA_TOOL_OPTIONS`
  naming an environment, `POSTGRES_*`/`TMFORUM_OUTBOX_*` on postgres). The guard
  hard-codes the dependency's appVersion (`3.1.2`): bump both together.
- The umbrella sets `storageBackend: scorpio` **and `replaceOnUpdate: false`**:
  naming scorpio activates `application-scorpio.yaml`, present in the 2.x images
  too, which turns replace-on-update on -- wrong for Scorpio 2.x.
- `defaultConfig.postgresql`: `host`, `port`, `database`, `user`,
  `existingSecret` + `userKey`/`passwordKey`, `pool.*`, `statementTimeout`,
  `outboxLease`. Rendered only on the postgres backend; Flyway creates schema
  `tmforum` (user must own the DB). On that backend the subchart drops the
  broker client env (`MICRONAUT_HTTP_SERVICES_NGSI_*`) and the broker health
  check; `GENERAL_REPLACE_ON_UPDATE` and `GENERAL_NGSILD*QUERY*` still render
  and the app logs that it ignores them. Image tags: `allInOne.image.tag` (k3s) and
  `defaultConfig.image.tag`, both pinned to `2.2.1`.
- `additionalEnvVars` is a list: overlays replace it whole, so restate the OTEL
  entries; `[4]` is `OTEL_SDK_DISABLED` and is referenced by index in docs. No
  storage setting belongs in it any more.
- Scenario: `k3s/tmf-postgres.yaml` (+ `-consumer.yaml`), profiles
  `tmf-postgres`/`tmf-postgres-central`, guide `doc/TMFORUM_STORAGE.md`, ADR
  `doc/adr/0019`.

## Important Files
- `charts/data-space-connector/Chart.yaml` -- dependency graph (current
  version 10.24.6).

- `charts/data-space-connector/values.yaml` -- ~4190-line config surface;
  top-level sections start at these approximate line numbers:
  `decentralizedIam` (26), `scorpio` (268), `keycloak` (410),
  `tm-forum-api` (1427), `rainbow` (1820), `contract-management` (1911),
  `dataSpaceConfig` (2079), `managedMongo` (2133), `marketplace` (2152),
  `fdsc-edc` (2362), `identityhub` (2973), `tracing` (3752),
  `opentelemetry-collector` (3878), `consent-facade` (4134),
  `consent-owner-resolver` (4161).
- trust-anchor chart -- in its own repo (FIWARE/trust-anchor), published to
  `oci://quay.io/fiware/helm-charts/trust-anchor`. The build pulls it into
  `target/charts/trust-anchor` (pom property `trust-anchor.chart.version`); the IT
  deploys that pulled chart.
- `charts/data-space-connector/templates/_helpers.tpl` -- shared Helm
  partials (`dsc.labels`, `dsc.otel.*`, etc.).
- `charts/data-space-connector/templates/identityhub-deployment.yaml` --
  reference for how env/volumes/initContainers/OTEL agent are wired.
- `charts/data-space-connector/templates/rainbow-deployment.yaml` --
  simpler deployment with init container pattern.
- `pom.xml` + `it/` -- integration test harness.
- `doc/release-notes/10-x.md` -- follow existing format when adding entries.
- `doc/deployment-integration/observability/README.md` -- OTEL tracing docs.
