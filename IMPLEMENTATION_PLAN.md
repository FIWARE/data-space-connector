# Implementation Plan: [E5 Features] US-5.8 — The Operator role on the trust-anchor chart

## Overview
The goal is that the Operator role produces a complete trust-anchor `values.yaml` through the same load, render, validation,
round-trip and export paths as data-space-connector. Today only the trust-anchor bundle's version and two foundations exist, and four
code paths quietly assume data-space-connector: load picks the bundle, feature bodies come from the DSC catalogue, the schema
is missing, and the trial header is written for DSC only. The plan fixes those generically and then fills
`config-tool/model/1.3.6/bundle.yaml`: foundations, infrastructure, features with Stage 6 questions, and class-A
secrets. The acceptance gate is a test that reproduces `k3s/trust-anchor.yaml`.

## Decisions taken while planning
These are recorded in a new ADR 0048 in Step 9.
- **No bundle layout change.** Bundle versions are chart versions the bundle serves, not the chart at HEAD (DSC `10.16.0`
  serves chart 10.24.6). The trust-anchor bundle stays `model/1.3.6/` (its chart is now 1.5.6) and gets its `revision`
  bumped. `1.3.6` and `10.16.0` do not collide, so the ticket's directory-per-chart fallback is not needed. The
  README says so. Chart detection relies on this (Step 1 resolves the header's version across all charts), so a
  model test refuses two charts sharing a bundle version instead of letting a future collision pick one silently.
- **One catalogue, per-chart feature bodies.** Roles must equal `KnownRoles`, so the trust-anchor bundle cannot carry
  its own `roles:`. The catalogue therefore stays in the DSC bundle (`model.RoleCatalogue`) and keeps each feature's
  id, title, summary, group, chart, docs and consequence. The *body* of a feature (`keys`, `renders`, `questions`,
  `secrets`, `requires`/`conflicts`/`needs`) lives in the bundle of the chart it configures, and the catalogue merges it
  in for that target. This one generic rule replaces the many places that read the catalogue today (see Step 2).
- **What the Operator gets of `dsp.config` and `obs.*`.** The trust-anchor chart has no `dataSpaceConfig`, `tracing` or
  OTEL keys. Those are served by the separate `consent-authority` DSC release. So `dsp.config`, `obs.tracing` and
  `obs.traceStore` stay `not-offered` for the Operator, and no OTLP dependency is declared. `obs.metrics` gets a
  trust-anchor body: `consent-manager.serviceMonitor` (present in dsc-consent-manager 0.1.1) and
  `consentManagement.networkPolicy.metricsScrapers`, requiring `consent.authority`. The Operator rates it
  `available`.
- **Validation.** The trust-anchor chart gains a generated `values.schema.json` (Step 7). Without it, L1 validation is
  a silent no-op for the Operator, which is exactly the "only works for data-space-connector" bug the ticket names.
- **Class-A secrets.** These extend the existing `Feature.Secrets` placeholder (`[]string`) into typed entries
  that say which chart switches make the chart create the Secret (all must be true), which leaf names it, and what
  happens otherwise. The output reuses
  `requirements.Secrets`, so there is no parallel mechanism.

## Steps

### Step 1: Chart detection on load, and chart-neutral plumbing
Make every entry point resolve the bundle of the file's own chart. This step changes no bundle content.
- `config-tool/internal/load/load.go`: `chooseBundle` (around `:218-243`) only considers `DefaultChart`. Make it pick the
  chart in this order:
  1. The `# dsc-config` header's chart version, resolved across the bundles of *all* charts. The header names no
     chart (`roundtrip.Header` holds only `ToolVersion`, `ChartVersion`, `Profile`, `ProfileHash`; line 1 reads
     `for chart <version>`), and its format stays as it is: a version identifies exactly one bundle, so it
     identifies the chart too. This makes the "no layout change" decision load-bearing, so
     `internal/model` gains a test (and `model.Load` a check) that refuses two charts sharing a bundle version.
     A header version that matches no bundle of any chart falls through to rule 2, with the existing
     `noteNoBundle` note.
  2. Otherwise the chart whose Latest bundle's `topLevelKeys` match the most top-level keys that belong to that chart
     alone. `consent-facade` is in both lists, so it does not count.
  3. Otherwise `DefaultChart`.

  Put the scoring in a small exported helper, `load.DetectChart`, with a named constant for the tie rule. A tie or no
  match falls back to `DefaultChart` with a report note.
- `POST /api/load` (`internal/server/api.go:181`) returns the detected chart and version. In the UI
  (`ui/src/state/answers.ts`, `ui/src/stages/Role.tsx:150`), the loaded file's chart becomes the target, so loading
  a trust-anchor file locks the role to Operator instead of refusing it with `ErrChartSwitchLoaded`.
- `internal/trial/trial.go:138` writes the header chart version for every chart, not only DSC. That only helps
  together with rule 1 above: the trust-anchor trial target carries `chartVersion: 1.3.6`, which today
  `chooseBundle` ignores, and which rule 1 resolves to the trust-anchor bundle. The trial test asserts that a
  rendered trust-anchor trial file loads against `trust-anchor`/`1.3.6` with `FromHeader`. The comment there
  ("a DefaultChart version", ADR 0026 §6) changes, and ADR 0048 amends that sentence of ADR 0026 §6.
- `internal/cli/cli.go:75` help text is chart-neutral. `generate` must take chart and version from the profile. Check
  this with a trust-anchor profile fixture.
- `internal/load/corpus_test.go` and `internal/overrides/corpus_test.go` classify each corpus file against the
  bundle of its own detected chart. Add a table-driven `DetectChart` test that covers every `k3s/*.yaml`, both charts'
  `values.yaml`, wrapped values, header-wins and an ambiguous file.
- Acceptance: `go test ./...`, `npm test` and `make lint` are green. Loading `k3s/trust-anchor.yaml` in the UI shows
  target `trust-anchor` and offers only Operator.

### Step 2: Per-chart feature bodies merged into the catalogue
Make the target chart's bundle the source of a feature's body. This is the generic fix for the paths that read the DSC
catalogue only.
- `internal/model/roles.go`:
  - Add the merged view, for example `RoleCatalogue(bundles, chart, version)` returning the catalogue with each feature
    whose body the target bundle declares replaced by that body. Ids, titles and ratings still come from the
    catalogue.
  - Validation:
    - A body in a bundle without `roles:` must name a catalogue id, and may carry only body fields (`keys`, `renders`,
      `questions`, `secrets`, `requires`, `conflicts`, `needs`, `suggests`).
    - A role of chart C may offer a feature whose catalogue `chart` differs from C only when C's Latest bundle
      declares a body for it. Relax `:578` accordingly.
    - `checkCharts` (`:662-697`) checks bodies against their own bundle.
- `internal/model/questions.go:108`: questions are allowed on a body in the chart's own bundle.
- Consumers that must see the merged view:
  - `profile/role.go` (`CatalogueBundle`), `profile/choices.go:38-47` (`ToggleFeature`), `profile/exclusion.go:59-93`
    (gating). An id the target bundle declares is a real feature, never "off by unknown offer".
  - `render/features.go`, `check/check.go`, `check/needs.go`, `advanced/advanced.go`,
    `requirements/requirements.go`, `configuration/configuration.go`, and in `server/` `role.go`, `render.go`,
    `configuration.go`, `ownership.go`, `prerequisites.go`, `overrides.go`, plus `cli/cli.go:212`.
- Bundles:
  - Move the bodies of `ta.registry`, `ta.onboarding` and `consent.authority` from `model/10.16.0/bundle.yaml` into
    `model/1.3.6/bundle.yaml` under `features:`. They keep their current `renders` and the `ta.onboarding` keys, and
    drop the comment at `10.16.0/bundle.yaml:540`.
  - Bump both `revision`s. Profiles recorded with the old revision must still open (ADR 0025 §6).
- Tests, table-driven:
  - The merged catalogue for each `(chart, version)`.
  - A body naming an unknown id, a body field in the catalogue-only position, and a duplicate body all fail to load.
  - `render/presets_test.go` stays green for the Operator row.
  - Update `server/role_test.go:50` and the `profile/*_test.go` fixtures that pin the old shape.
- Acceptance: toggling `ta.onboarding` on a trust-anchor target writes the same renders as before, and Stage 6 lists
  its page from `GET /api/configuration`.

### Step 3: Trust-anchor foundations, ingresses and resources
Give the Operator the same cross-cutting answers as DSC, using the same ids where they mean the same thing. All of it
is data in `model/1.3.6/bundle.yaml`; bump `revision`.
- `foundations:`
  - `org.displayName` stays and still writes no key, because the chart has none. Say so in its `help`.
  - `domain.base` keeps its id.
  - New `host.tir` (default `tir.{{ .domain.base }}`, gated `features: [ta.registry]`) targets the ingress at
    `trusted-issuers-list.ingress.tir`: `hosts[0].host`, the `cert-manager.io/common-name` and
    `cert-manager.io/alt-names` annotations, `tls[0].secretName` and `tls[0].hosts[0]`. Copy the shape of DSC's
    `host.til` (`10.16.0/bundle.yaml:2337`).
  - `host.til` (default `til.{{ .domain.base }}`, gated `[ta.onboarding]`) does the same under
    `trusted-issuers-list.ingress.til`.
  - `resources.profile` reads the reserved `target.environment` ref.
- `ingresses:` gets `tir` and `til` with owners `host.tir` and `host.til`, and `consentFacade` with owner
  `host.consentFacade` (Step 5), so the certManager modes of Step 4 annotate or `replace` all three alike.
- `resources:` sizes the TIL at `trusted-issuers-list.deployment.resources`, and, when `consent.authority` is on,
  the consent-manager (`consent-manager.deployment.resources`) and the facade (`consent-facade.deployment.resources`).
  The development row equals the k3s files: the TIL as in `k3s/trust-anchor.yaml` (100m/128Mi requests, 300m/512Mi
  limits), both consent components as in `k3s/consent-trust-anchor-components.yaml` (100m/256Mi, 500m/512Mi). Production follows `doc/deployment-integration/roles/PREREQUISITES.md#sizing`, with the source recorded
  in a comment.
- `recognize:` rules back-derive `domain.base`, `host.tir` and `host.til` from the ingress hosts. Every rule path is
  checked against the chart by the existing test.
- `internal/model/chartkeys.go` `SubchartOnlyKeys`: add a row for every new path below the TIL subchart that
  trust-anchor's `values.yaml` does not declare, with the subchart default (`ingress.*.enabled: false`).
- Rule: the existing `distinct` kind (prefix `host.`) gives `host-collision` over `host.tir` and `host.til`, and
  over the consent hosts Step 5 adds.
- Update the tests that pin the old trust-anchor emptiness:
  - `server/foundations_test.go:89` and `:250`
  - `dataspace/dataspace_test.go:260` and `:289`
  - `render/derived_test.go:184`
- Acceptance: a trust-anchor target shows the hosts on Stage 3, and render writes the TIR and TIL hosts with
  provenance.

### Step 4: Trust-anchor infrastructure (PostgreSQL, cert-manager)
Stage 4 for the Operator, as data in `infrastructure:`. Bump `revision`.
- `postgres` (`clusterWide`, `detect: postgresOperator`, the same `install:` as DSC,
  `chartDefault: {mode: bundled, switch: postgres-operator.enabled}`):
  - `bundled` writes `postgres-operator.enabled: true` and `managedPostgres.enabled: true`.
  - `cluster` writes `postgres-operator.enabled: false` and keeps `managedPostgres.enabled: true`. This is
    `k3s/trust-anchor.yaml`.
  - `external` writes both false and asks, per component, for host, port, database, user and an existing Secret,
    never a password.
  - `components:`: only `til` (`trusted-issuers-list.database.{host,port,name,username,existingSecret.name,existingSecret.key}`).
    There is deliberately no `consentManager` row: in `bundled`/`cluster` the Zalando operator creates its database
    from `managedPostgres.config.databases` and the chart's default `consent-manager.config.database.url` already
    names it, so there is nothing to ask; in `external` the rule below makes the combination an error, so a
    question there could only be answered in a state that cannot be generated.
  - An optional `bundled`/`cluster` question `volumeSize` writes `managedPostgres.config.volume.size`.
- `certManager`: the chart has no cert-manager subchart, so there are only two modes. `cluster` asks for the
  ClusterIssuer, which goes into `perIngress` annotations; `external` asks for a TLS Secret per host (`replaces`).
  If `internal/model/infrastructure.go` refuses a `clusterWide` dependency without `bundled`, or `checkOwnership`
  (`:252`) needs an owner switch, relax it for dependencies with no `bundled` mode and add a table row to
  `infrastructure_test.go`.
- `rules:`: a `consent-authority-external-postgres` error when `consent.authority` is on and the postgres mode is
  `external`. The setup Job reads the Zalando Secret, and the chart says the consent-manager *requires
  `managedPostgres.enabled`*. There is no rule kind for this; it is a standalone `when` rule (`Field` plus `When`,
  no kind block), shaped like `postgis-for-scorpio-external` in `10.16.0/bundle.yaml`:
  `field: infrastructure.postgres`, `when: [{field: features.consent.authority, equals: "on"},
  {field: infrastructure.postgres, equals: external}]`. The feature gate is a `RuleWhen` over the reserved
  `features.<id>` field (`model.FeatureFieldPrefix`, checked in `checkWhen`, `internal/model/checkrules.go`), so
  nothing in `checkrules.go` changes. Add a table row to the `internal/check` tests: feature on/off × the three
  modes, an error only for on + `external`.
- `internal/cluster/probe_releases.go:49-58` and `internal/trial/warnings.go`: keep the hard-coded trust-anchor
  PostgreSQL key consistent with the bundle, or read it from the bundle.
- Update `server/infrastructure_test.go:109` and add trust-anchor rows to the render infrastructure, postgres and
  certmanager tests.
- Acceptance: Stage 4 for an Operator target lists PostgreSQL and cert-manager. A scan of a cluster with another
  connector or Trust Anchor refuses `bundled` (`internal/ownership`).

### Step 5: Operator features and their Stage 6 pages
Fill the bodies moved in Step 2 with questions, and add `obs.metrics`. Bump `revision` in both bundles.
- `ta.registry` (required): renders `trusted-issuers-list.enabled` (`whenDisabled: render`) and
  `trusted-issuers-list.ingress.tir.enabled: true`. Questions: `fullnameOverride`, read-only display of the TIR URL
  derived from `host.tir`.
- `ta.onboarding`: renders `trusted-issuers-list.ingress.til.enabled: true`. Its page explains that the TIL
  management API is how participants are registered, with a link to
  `doc/deployment-integration/roles/operator/README.md#participant-onboarding`. Drop the "no switch" comment.
- `consent.authority`: keeps its three `renders`. The list below covers every leaf of
  `k3s/consent-trust-anchor-components.yaml`; what it leaves out is named as an exclusion row in Step 8.
  - Consent-manager:
    - `consent-manager.config.consentManagerUrl`, a `tpl` target `https://{{ .host.consentManager }}` on a new
      foundation `host.consentManager` (type `hostname`, default `consent-manager.{{ .domain.base }}`, gated
      `features: [consent.authority]`). It is not an `inheritsFrom` question: a `host.*` answer is a bare hostname,
      and the key wants a URL. `host.consentManager` has no ingress in this chart (the authority's APISIX in the
      `consent-authority` release publishes it), so it is not in `ingresses:`.
    - `consent-manager.config.contractServiceUrl`, a derived `tpl` render
      `http://consent-facade.{{ .target.namespace }}.svc.cluster.local:8080` with `requires: [target.namespace]`
      (the facade name is pinned by the chart's `fullnameOverride`). Without a namespace it writes nothing and the
      chart default `http://consent-facade:8080` applies.
    - `consent-manager.identityProviders.primary.{issuer,discoveryUrl,audience}`.
    - `consent-manager.identityProviders.primary.claims.{userIdentifier,participantIdentifier,roles}` (lists) and
      `.roleMapping.{user,participant,catalog}`: the verifier's claim contract. Their `default` is display-only and
      shows the contract of `doc/CONSENT_MANAGEMENT.md`, so an unanswered one writes no key.
  - Facade:
    - The facade ingress and `consent-facade.selfUrl` come from a new foundation `host.consentFacade` (type
      `hostname`, default `consent-facade.{{ .domain.base }}`, gated `features: [consent.authority]`), shaped like
      `host.tir`: `ingress.hosts[0].host`, the common-name/alt-names annotations, `tls[0].secretName`,
      `tls[0].hosts[0]`, plus `selfUrl` as a `tpl` target `https://{{ .host.consentFacade }}`. The same foundation
      is the only writer of `hosts[0]`: the fixed paths are its `const` targets `ingress.hosts[0].paths[0]:
      /participants` and `paths[1]: /catalog`, as DSC's `statusListServer.ingress.hosts[0].paths[0]` already does
      (`10.16.0/bundle.yaml:2317`). The other facade endpoints expose contract relations and must stay internal, as
      the k3s comment says. The feature renders only `consent-facade.ingress.enabled: true`.
    - `consent-facade.tmForum.url`.
    - OID4VP, which the facade needs to call a provider's OID4VP-protected TM Forum API:
      - `holderDid` (type `did`, no default, `required`) renders `oid4vp.holder.id`, and has two `targets:`
        (mechanism below): `oid4vp.enabled: true` and `oid4vp.credentialsFolder: /credential-repo`, both `const`
        with `requires: [consent.authority.holderDid]`. It is a feature question, not a `did.*` foundation:
        the trust-anchor chart has no identity of its own. The DID belongs to the separate `consent-authority` DSC
        release (`did:web:dataspace-authority.org` in k3s), and a `did.value` foundation would assert an identity
        this chart does not have. The help text points at that release. An unanswered `holderDid` leaves the page
        `incomplete`.
      - `clientId` (display default `tmf-api`, the verifier service id of the DSC TM Forum API), `scopes` (list,
        display default `[default]`) and `signatureAlgorithm` (enum, display default `ECDH-ES`).
      - `signingKeySecret` renders `oid4vp.signingKey.secretName`. `operatorCredentialSecret` has no `renders`
        and three `targets:` that write the whole owned list `oid4vp.credentials`: `[0].secretName` (`copy`),
        and `[0].secretKey: credential` and `[0].fileName: operator-credential.jwt` (`const`, `requires` the
        question). Because back-derivation reads only `renders`, a `recognize:` rule reads
        `[0].secretName` back on load; the Step 8 full-path test covers it. Both Secrets are created by the `consent-authority` release, so they are class-B `requirements` entries
        (key `tls.key` for the holder key, `credential` for the OperatorCredential), like `smtp.existingSecret`.
    - Trust, through the US-3.6 foundation `ca.privateSecret`, added to the trust-anchor bundle with the same id and
      meaning (one PEM Secret, key `ca.crt`), gated `features: [consent.authority]`. It writes
      `consent-facade.truststore.{enabled: true, caSecret.name}` (JVM truststore) and the PEM for OID4VP client
      identification: the `root-ca` element of `deployment.additionalVolumes` and of
      `deployment.additionalVolumeMounts` (keyed on `name` through the `lists:` table, as US-3.6 does), and
      `oid4vp.trustAnchors[0]`, the mount path as a named constant (`/etc/ssl/cacert.pem`). Unset, it writes none
      of them. Add a `lists:` row for each list and a `SubchartOnlyKeys` row for each path the trust-anchor
      `values.yaml` does not declare.
  - Network policy and setup:
    - `consentManagement.networkPolicy.consentManagerClients` (list of rows).
    - `consentManagement.signingKey.generate`.
    - `consentManagement.smtp.existingSecret`, a class-B requirement.
    - `consentManagement.setup.serviceAccount.create` and `.rbac.create`.

  Each question uses the `copy` target type, and an unanswered one writes no key. Question ids are
  `consent.authority.<question>` (US-5.3).

  **Mechanism for gated extra targets.** `compileFeatureQuestion` (`internal/model/questions.go`) gives a question
  only copy targets from `renders`, with no `const`, no `requires` and no list index, so the OID4VP leaves above do
  not compile today. Extend `FeatureQuestion` with `targets: []Target`, the foundation target type:
  - each entry compiles through the same `compileTarget` as a foundation target, so `fn` (`copy`/`const`/`tpl`),
    `requires`, list indices into a list written whole from index 0, and `element` (with a `lists:` row) follow
    the foundation rules unchanged;
  - each path must sit under one of the feature's `keys`, and gets the question's `Features` gate, as `renders` do;
  - `renders` or `targets` must be non-empty (the "renders is missing" check changes accordingly); `renders` keep
    their copy-only, index-free rule, because they are also what load reads back;
  - compiled questions are already in the `all` list that `checkTargetPaths` checks, so a leaf written twice by a
    question target and a foundation target fails the bundle.

  Table-driven tests in `internal/model/questions_test.go`: a const with and without `requires`, an index into an
  owned list (complete and with a gap), a path outside the feature's keys, `targets` only, and a collision with a
  foundation target. Option (b), gated `consent.*` foundations, was rejected: these answers belong on the
  feature's Stage 6 page, and foundations would put them on Stage 3 for every Operator.
- `obs.metrics` (trust-anchor body): renders `consent-manager.serviceMonitor.enabled: true` and asks for
  `consentManagement.networkPolicy.metricsScrapers`. `requires: [consent.authority]`.
- `model/10.16.0/bundle.yaml` `roles:`:
  - The Operator rates `obs.metrics` `available`. `dsp.config`, `obs.tracing` and `obs.traceStore` stay
    `not-offered`.
  - Check `internal/model/rolematrix_test.go` against `doc/deployment-integration/roles/README.md`, and update the
    matrix only if the test demands it.
- UI:
  - `ui/src/stages/Configuration.tsx:67` shows the catalogue title, summary and docs for every chart's pages, not the
    bare id.
  - `ui/src/stages/infrastructureText.ts:54` and `Role.tsx:87` copy works for trust-anchor.
  - Vitest cases for an Operator target.
- Update `configuration/configuration_test.go:349-371` (Operator pages now have questions and statuses).
- Acceptance: Stage 6 for the Operator shows the TIR/TIL, onboarding, consent authority and metrics pages, in
  `resolve.Graph.Order`, with status `defaults`/`incomplete`/`configured`.

### Step 6: Class-A secrets for the consent authority
Model `consent-manager-env` and `consent-manager-signing-keys` as bootstrap credentials the chart creates, following
`doc/config-tool/SECRETS.md#a--bootstrap-credentials-the-chart-can-generate-itself`.
- `internal/model/roles.go:72`: `Feature.Secrets` becomes `[]FeatureSecret`:
  - `name`, the chart's default name, and `nameFrom`, the values leaf the chart reads the name from. The name
    shown is that leaf's composed value, falling back to `name`, so a loaded file that renames the Secret is listed
    under the name the chart actually uses.
  - `keys`, `purpose`, `class` (`bootstrap` only for now, a named constant).
  - `neededWhen: <path>`: the Secret exists only while this leaf reads true (the workload that consumes it).
    False means nothing is listed.
  - `createdBy: {kind: job, switches: [<path>, ...]}`: the chart creates the Secret while *every* switch reads
    true. A single switch cannot express the signing-keys Secret, whose Job step runs only under two.
  - `rotation: never`.
  - Optional `otherwise: user`: when `neededWhen` holds but a switch is false, the user creates the Secret.

  Every leaf is read from the composed values (render tree over the overrides layer, chart default as fallback),
  so a hand override wins over a feature render: `consent-manager.enabled: false` set by hand turns
  `neededWhen` false and lists nothing, even with `consent.authority` on. Validate every `nameFrom`, `neededWhen`
  and switch path against `ChartKeys`, and reject unknown fields (`KnownFields`). No shipped bundle uses the old
  `[]string`, so check that before changing the type.
- `consent.authority` in `model/1.3.6/bundle.yaml`, matching `charts/trust-anchor/templates/consent-manager-setup-job.yaml`
  (the whole Job is gated on `consent-manager.enabled`, line 2) and the name helpers in `_helpers.tpl:81-93`:
  - `consent-manager-env`: `nameFrom: consent-manager.secrets.existingSecret`, `neededWhen: consent-manager.enabled`,
    `switches: [consent-manager.enabled]`, never rotated.
  - `consent-manager-signing-keys`: `nameFrom: consent-manager.signingKeys.secretName`,
    `neededWhen: consent-manager.enabled`, `switches: [consent-manager.enabled,
    consentManagement.signingKey.generate]`, `otherwise: user`.
- `internal/requirements/requirements.go`:
  - `Secrets` also lists the feature secrets of on-features (gated like requirements, then by `neededWhen`).
  - Add a field, for example `CreatedBy`, so Review and the server (`server/render.go:241`) show "created once by
    the chart's setup Job, never rotated".
  - When a switch is off and `otherwise: user` is set, the Secret becomes a normal user-created requirement.
  - No secret value is ever read or written.
- The `overrideGuard`: confirm that `consent-manager.secrets.existingSecret` and `signingKeys.secretName` are
  reference keys, not secret leaves (`internal/model/guard_test.go`).
- `profile/format.go:196-198` keeps refusing profile `secrets:` entries. This step is bundle data only.
- Tests, table-driven: `consent-manager.enabled` true and false (false, also as a hand override with the feature
  on, lists nothing), `signingKey.generate` true, false and absent (chart default), a Secret renamed through
  `consent-manager.secrets.existingSecret` / `signingKeys.secretName` (listed under the new name), and the feature
  off (nothing listed). The UI test checks the "created by the chart" badge on Review.
- Acceptance: Review for an Operator profile with the consent authority on lists both Secrets as chart-created. With
  `signingKey.generate: false`, the signing-keys Secret appears as a requirement the user creates.

### Step 7: A values schema for the trust-anchor chart
Make L1 validation behave for trust-anchor as it does for DSC.
- `.github/scripts/values-schema.sh`: take the chart directory as an argument (default stays data-space-connector).
  Then generate and `--check` `charts/trust-anchor/values.schema.json` as well, and wire that into the same workflow
  step as the DSC check.
- `charts/trust-anchor/values.yaml`: add `# @schema` blocks:
  - Every subchart key (`postgres-operator`, `trusted-issuers-list`, `consent-facade`, `consent-manager`) and the
    open maps (`managedPostgres.config`, `podLabels`, `annotations`, `resources`, list-of-object entries) get
    `type: object`, `additionalProperties: true`, `properties: {}`.
  - Nullable defaults (`activeDeadlineSeconds`, `ttlSecondsAfterFinished`) get `type: [integer, "null"]`.
- `global`: helm-schema injects a `global` object on its own (the DSC schema has it without a `values.yaml`
  entry), so Helm's injected key is accepted. Assert that it is present in the generated trust-anchor schema too.
- Do not hand-bump `charts/trust-anchor/Chart.yaml`: its `version:` is owned by the release bot (`Update helm chart
  versions`, e.g. 12de9dda 1.5.5 -> 1.5.6). Step 9's release note names no version.
- Every values file the repo installs the chart with must pass `helm lint` and `helm template` against the new
  schema, not only the k3s pair. Before writing the schema, grep `pom.xml`, `k3s/deploy.sh`, `it/` and
  `.github/workflows/` for every `-f`/values list given to `charts/trust-anchor`. Known today:
  - `k3s/trust-anchor.yaml`
  - `k3s/trust-anchor.yaml` + `k3s/consent-trust-anchor-components.yaml` (`pom.xml:539`, `:585`)
  - `charts/trust-anchor/examples/trust-anchor.yaml`, which `pom.xml:688` copies as the reference profile's
    trust-anchor values (`deploy.trustAnchor.values`, `pom.xml:665`)

  Each is checked in a loop in the same workflow step as the schema `--check`, so a later values file fails CI
  rather than an install. `helm unittest charts/trust-anchor` stays green, and a new helm-unittest case shows a
  mistyped own key being refused.
- `config-tool`:
  - `make chart-sync` copies the schema into `model/1.3.6/chart/`, and the `Makefile:34` comment changes.
  - `internal/validate/validate_test.go` gets trust-anchor rows (valid file, mistyped `consentManagement` key, `null`
    deletion).
  - `internal/model/chartcopy_test.go` stays green.
  - Advanced (`internal/advanced`) now reads trust-anchor types from the schema.
- Acceptance: a trust-anchor values file with an unknown own key gives an `overrides.<path>` finding that blocks
  generate, as it does for DSC.

### Step 8: Reproduction and full-path acceptance tests
The acceptance gate the story asks for.
- New `internal/render/trustanchor_test.go`, modelled on `provider_test.go`:
  - Constants: values file, profile fixture, chart, version.
  - `referenceValues`: `domain.base` = `127.0.0.1.nip.io`, `infra.postgres.mode` = `cluster`,
    `infra.certManager.mode` = `cluster` with issuer `selfsigned-issuer`, `resources.profile` = `development`,
    and `ta.onboarding` on.
  - An `exclusion` table whose rows name a story and a reason, where a stale row fails.
  - It renders the Operator profile fixture `testdata/trust-anchor.dscprofile.yaml`, then demands, leaf by leaf, that:
    - every leaf of `k3s/trust-anchor.yaml` is rendered with the same value or excluded;
    - every rendered leaf is in the file or equals the chart default.
  - Expected exclusions, kept minimal:
    - `traefik.ingress.kubernetes.io/router.tls` and `cert-manager.io/private-key-algorithm`, which are k3s-only
      annotations no story owns, as in the provider.
    - The rendered `tls[]` blocks, which k3s leaves out and the tool always writes for cert-manager.

    Do not change `k3s/*.yaml` to make the test pass.
  - A second row renders `k3s/trust-anchor.yaml` layered with `k3s/consent-trust-anchor-components.yaml`, with
    `consent.authority` on and its Step 5 questions answered (`holderDid` = `did:web:dataspace-authority.org`,
    `ca.privateSecret` = `dataspace-authority.org-tls`, `target.namespace` = `trust-anchor`, ...). It pins
    `host.consentManager` = `consent-manager.dataspace-authority.org` and `host.consentFacade` =
    `consent-facade.dataspace-authority.org` as given answers (US-3.4), because k3s puts them under
    `dataspace-authority.org` while `domain.base` is `127.0.0.1.nip.io`. It applies the
    same rule as the first row: every leaf of the layered file is rendered with the same value, or excluded by a
    row that names a story and a reason, and a stale row fails. Its expected exclusions, kept minimal:
    - `consent-manager.config.extraEnv.*` and `consent-facade.oid4vp.proxy.*`: the k3s squid egress. US-3.6 models
      the proxy for the DSC chart only, and k3s needs it because `*.nip.io` resolves to 127.0.0.1 inside pods.
      `MICRONAUT_HTTP_CLIENT_SSL_INSECURE_TRUST_ALL_CERTIFICATES` is never rendered by any story, because no option
      disables TLS verification (US-3.6).
    - `consent-facade.deployment.podSecurityContext.*` and `.securityContext.*`: the image's uid 185, which is not a
      user answer. If the facade chart's default differs, that is a chart-default gap for
      `charts/trust-anchor/values.yaml`, recorded as a follow-up, not a question.
    - `consent-manager.deployment.replicaCount`: no story asks for replicas (US-3.5 sizes resources only).
    - The k3s-only facade ingress annotations `traefik.ingress.kubernetes.io/router.tls` and
      `cert-manager.io/private-key-algorithm`, as in the first row.

    Every other leaf (OID4VP, truststore, `additionalVolumes`/`additionalVolumeMounts`, `contractServiceUrl`,
    `claims`/`roleMapping`, ingress `paths`/`tls`, both `deployment.resources`) has a Step 3 or Step 5 target. A
    leaf the test finds without one is a missing target, not a new exclusion row.
- `render/presets_test.go`: the Operator row gets `demoOn("ta.onboarding", roleOperator)` for the TIL ingress.
- Full path, table-driven over both charts, for example `internal/server/fullpath_test.go` or a CLI test: load the
  reference file (`k3s/provider.yaml`, `k3s/trust-anchor.yaml`), then:
  1. Check that the detected chart is the right one.
  2. Check the classification: owned/recognized/unknown counts are non-zero and nothing is mis-chart.
  3. Back-derive the answers.
  4. Render and compose over the overrides layer.
  5. Validate.
  6. `generate`, and require the written file to reload byte-stable (`roundtrip`).
  7. Save the profile, reopen it and generate again, and require the same output.
- Extend `internal/load/corpus_test.go`, `internal/overrides/corpus_test.go` and `internal/roundtrip/roundtrip_test.go`
  so that `charts/trust-anchor/values.yaml` and the trust-anchor k3s files go through the trust-anchor bundle.
- Acceptance: `go test ./...` passes with the new tests, and the reproduction test fails if a target path in
  `model/1.3.6/bundle.yaml` is broken.

### Step 9: Documentation, ADR and final lint pass
- `config-tool/README.md`:
  - *Chart versions*: two charts, why the layout stays, and the trust-anchor bundle's contents. Replace the
    "only `topLevelKeys` and two foundations" sentence.
  - *Roles*: per-chart feature bodies.
  - *Loading*: chart detection.
  - A short *Operator role (trust-anchor)* section listing its foundations, infrastructure, features, class-A
    secrets and schema.
- `doc/config-tool/FEATURE_MODEL.md` (`#operator-role-trust-anchor-chart`, the role table), `SECRETS.md` (class-A
  entries are now modelled), `USER_JOURNEY.md` (Operator row and Stage 6), and
  `doc/deployment-integration/roles/operator/README.md` (link to the tool).
- New `doc/adr/0048-config-tool-operator-role.md`. It records:
  - per-chart feature bodies;
  - no layout change, and chart detection by resolving the header's version across all charts (amends ADR 0026 §6);
  - which features are not offered and why;
  - why the facade's holder DID is a `consent.authority` question and not a `did.*` foundation;
  - feature-question `targets:` (gated `const`/`copy`/`tpl` targets, owned-list indices, elements), and why they
    were chosen over gated foundations;
  - URL keys derive from `host.*` foundations by `tpl` targets, never by `inheritsFrom`, which copies a bare host;
  - the class-A secret model (`nameFrom`, `neededWhen`, all-of `switches`, read from the composed values);
  - the trust-anchor schema.

  Add it to `doc/adr/README.md` and change "ADRs 0019 to 0047" to "0019 to 0048".
- Trust-anchor chart change note: trust-anchor changes are recorded in the DSC release-notes file of the release that
  ships them (`doc/release-notes/11-x.md`), so the note goes there, as a bullet in the existing `## 11.0.0` section
  next to the "trust-anchor chart 2.0.0" bullet. The note names no version. It says that the trust-anchor chart now
  ships a values schema, which refuses unknown own keys that Helm used to ignore. Leave the existing "trust-anchor
  chart 2.0.0" line untouched: `11-x.md` describes the unreleased 11.0.0 breaking change (it says 11.0.0 while the
  DSC `Chart.yaml` still reads 10.24.6), and 2.0.0 is the matching major bump for the consent-manager migration, not a stale number.
  Which version the release ships is the maintainer's call and out of scope here; the question stays on the PR for
  wistefan. Add a `doc/README.md` doctoc entry only if a heading is added.
- `AGENTS.md`: mark US-5.8 shipped and fix the trust-anchor chart version.
- Run `make ui`, `make build`, `make test`, `make lint`, `helm lint`/`helm unittest` for both charts,
  `.github/scripts/values-schema.sh --check` for both charts, and `.github/scripts/check-links.sh`.
- Acceptance: everything is green, and the README documents the second chart.
