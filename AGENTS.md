# FIWARE Data Space Connector

## Overview
Umbrella Helm chart repository that bundles all components of the FIWARE Data
Space Connector (DSC) -- identity, DSP (EDC/Rainbow), contract management,
marketplace -- into a single deployable artifact. The chart side is packaging
and integration glue. Since ticket #116 the repo also hosts the configuration
tool `dsc-config` (Go module under `config-tool/`), a guided wizard that
produces the chart's `values.yaml`; design in `doc/config-tool/`.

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
- Config tool (`config-tool/`): Go (cobra CLI, net/http on 127.0.0.1,
  client-go read-only, later Helm SDK + yaml.v3 node API), React 18 + TypeScript
  + Vite UI embedded via `embed.FS`, optional Wails v2 window. Libraries are
  fixed by `doc/config-tool/TECH_STACK.md` / ADR 0019 -- deviating needs an ADR.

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

config-tool/                  # dsc-config Go module (see "Config tool" below)
  cmd/dsc-config/             # binary: GUI (no args) + CLI subcommands
  internal/                   # core library (no HTTP) + internal/server (API)
  ui/                         # React/TS SPA (Vite), built into ui/dist, embedded
  model/<chart-version>/      # question-model bundle per chart version

doc/
  README.md                   # docs index
  config-tool/                # tool design: TECH_STACK, USER_JOURNEY, MOCKUPS,
                              # FEATURE_MODEL, SECRETS, USER_STORIES, prototype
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
.github/workflows/            # check.yaml, test.yaml, config-tool.yaml,
                              # pre-release.yml, release.yml, stale-issues.yaml
pom.xml                       # drives local-deploy + integration tests
```

## Build & Test
- Dependency fetch: `helm dependency update charts/data-space-connector`
- Lint: `helm lint charts/data-space-connector`
- Render: `helm template test charts/data-space-connector -f <values>.yaml`
- Unit tests: `helm unittest charts/data-space-connector` and
  `helm unittest charts/trust-anchor` (both run in CI)
- Values schema: `.github/scripts/values-schema.sh` regenerates
  `values.schema.json` from `values.yaml`; `--check` fails when it is stale
  (requires helm-unittest plugin, pinned to v0.6.3 in CI)
- Integration (local k3s, slow): `mvn -f pom.xml verify`
- CI entry points: `.github/workflows/check.yaml` (lint) and
  `.github/workflows/test.yaml` (helm-unittest + integration).
- Links: `.github/scripts/check-links.sh` (lychee in docker, `lychee.toml`).
- Config tool (from `config-tool/`; see its README):
  `make ui` (npm ci + vite build into `ui/dist`), `make build`, `make test`
  (`go test ./...` + `npm test`), `make cross` (5 targets, CGO_ENABLED=0).
  CI: `.github/workflows/config-tool.yaml`.

## Testing Strategy
- Unit (chart): helm-unittest suites in `charts/*/tests/*_test.yaml`; `helm unittest charts/<chart>`.
- Unit (config tool): Go `*_test.go` beside the code, table-driven; `cd config-tool && go test ./...`. UI: vitest
  `*.test.ts(x)` beside the component; `cd config-tool/ui && npm test`. Cluster code is tested with client-go fakes
  only (`internal/cluster/scan_test.go`: `world.fakes()`, `releaseSecret`, `deployment`, `forbidden` reactors);
  `live_test.go` (build tag `livecluster`, env `DSC_SCAN_CONTEXT`) needs a real cluster and is human-run.
- Integration: k3s + Maven under `it/` (slow, human-run). The config tool has no cluster integration tests.
- End-to-end: the `it/` Cucumber features against a deployed k3s; none for the config tool.
- Fixtures to reuse: `config-tool/ui/src/test/api.ts` (UI API fakes), `config-tool/internal/cluster/scan_test.go`
  helpers, `k3s/*.yaml` as acceptance corpus for render tests.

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
  comment and one `it:` per behaviour. Workflows carry one short "why"
  comment block above a job or a pinned version. Java IT classes carry
  one-line Javadoc on public constants and step methods. Match that, no more.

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

## Config tool (`config-tool/`)
- Layering is fixed: the core (`internal/*` except `internal/server`) never
  imports `net/http`; the web UI and the CLI are two front ends over it.
- The HTTP API binds `127.0.0.1:0` (random port) and requires the per-run token;
  no endpoint writes to a cluster. Only the kube *context name* is ever stored.
- Ticket order of the epic: CT-1 shell (#116) -> CT-2 round-trip (#117) ->
  CT-3 (#118) -> CT-4 profiles (#119) -> CT-5 local trial (#120).
- Doc comments: one-line GoDoc on every exported identifier and package; TSX
  components get a one-line JSDoc. No `@param` echoes.
- `internal/roundtrip` (CT-2, ADR 0023): keeps the source bytes; the yaml.v3 node tree is only
  an index (Line/Column). Edits are byte patches and `Write` re-parses its output to verify it.
  Never re-encode a `yaml.Node` to write a file, because the encoder is not byte-faithful. The
  corpus is `k3s/*.yaml` plus both charts' `values.yaml`. Five k3s files have no trailing
  newline, and none of them uses anchors, so anchors are covered by fixtures in `testdata/`.
- CT-3 (#118, ADR 0024): loading lives in core package `internal/load` (classify each
  leaf owned > recognized > unknown, back-derive answers, build the report). Recognition rules are
  data in `model/<version>/bundle.yaml` under `recognize:`. `POST /api/load` takes the uploaded
  bytes. `profile.Profile` stays untouched because CT-4 extends it in parallel.
- CT-4 (#119, ADR 0025): `.dscprofile.yaml` is struct-encoded
  (yaml.v3, strict decode, deterministic) and is not a round-trip file. It references the loaded values file
  via `source` (name, root, sha256) and never copies overrides or secret values. The server reads and writes
  profiles by path (suffix enforced, atomic writes via `internal/atomicfile`). The recent list sits in
  `os.UserConfigDir()/dsc-config`. The open-question count is the union of unanswered and marked fields.
- CT-5 (#120, ADR 0026): the local trial ships values byte-identical to `k3s/{trust-anchor,provider,consumer}.yaml` in
  `config-tool/trial/` (embedded, `make trial-sync`). Core `internal/trial` renders and writes them all-or-nothing.
- E2 roles (#122, shipped, ADR 0027): the feature catalogue (`features:`), the presets (`roles:`) and
  the component-to-feature map of the role guide's matrix (`roleMatrix:`) are data in `model/10.16.0/bundle.yaml`. The
  trust-anchor chart gets its own minimal bundle (`model/1.3.6/`, no roles). The HTML matrix in
  `doc/deployment-integration/roles/README.md` is authoritative, and a Go test in `internal/model` checks it against the bundle.
  Profile gains `role` + `features {enabled, source}` (still `format: 1`).
- US-2.2 (#123, shipped, ADR 0028): a user toggle sets a sticky `source: user`; not-offered
  features may be enabled by `user`/`loaded`. The core (`SetFeature`, `FeatureChoices`) returns values only, and every
  shown text is UI copy or bundle data (`summary`, `consequence`). Stage 5 is a minimal toggle list; `ui/src/chrome/ConfirmDialog.tsx` traps focus.
- US-2.3 (#124, shipped, ADR 0029): `ApplyPreset` already re-applies; `POST /api/preset`
  has no side effects, so it is the preview too. Core `RoleChangeTo` diffs before/after; answers survive within a chart.
  The Review record of role changes is session state (`AppState.roleChanges`), not a profile field.
- US-3.1 (#125, shipped, ADR 0030): `foundations:` in the bundle (id, type, default
  template, targets with fn `tpl`/`join`/`copy`/`const`); `internal/render` turns answers into a sorted `Tree` with
  provenance, pins non-owned loaded keys. Answer ids are dotted (`domain.base`), open field id `answers.<id>`.
  A given answer overrides its default. `internal/render/provider_test.go` checks targets against `k3s/provider.yaml`
  with an exclusion table, where each row names the story that owns the leaf.
- US-3.2 (#126, shipped): `did.method`/`did.value` foundations, the first L2 rule
  (`rules:` in the bundle, Go type `CheckRule` because `model.Rule` is `recognize:`; core package `internal/check`,
  ADR 0031). Findings are warnings or errors, and only errors block `generate`. Of the 14 DID leaves in provider.yaml,
  only 4 are owned scalars. The rest sit in lists or JSON strings that other stories own. `dataSpaceConfig`/APISIX
  have no DID key.
- US-3.3 (#127, shipped, ADR 0032): `dataspace.*` foundations in group `dataspace`
  (new types `url`, `bool`, `credentialTypes`, the last a list answer). Only `tirAddress` renders (verifier
  `tirAddress`); the chart has no key for auto-registration or credential types, so they stay answers, read via core
  package `internal/dataspace`. Outbound HTTP (TIR check, descriptor import) lives only in `internal/server`, runs only
  on a button press, and goes through the swappable `Server.outbound` transport, so tests never reach the network.
- US-3.4 (#128, shipped, ADR 0033): a pinned host is just a given `host.*` answer (no
  profile field); `render.HandSet` already lists them. New: `host.verifier`/`host.did`, a display-only `feature:` gate on
  foundations (render gating stays US-5.3), `render.DerivedDiff` (re-derived vs. *pinned, not updated*), and a `distinct`
  rule kind for the `host-collision` error. No path-prefix scheme: `<component>.<base>` only.
- US-3.5 (#129, shipped, ADR 0034): `resources.profile` (group `platform`, default
  `{{ .target.environment }}`, a reserved read-only ref) plus a bundle `resources:` table compiled into `Only` targets;
  `custom` renders nothing. A `memoryLimit` rule kind (with `when`) warns in production; `check.Evaluate` takes
  `render.Options`. Figures derive from PREREQUISITES.md#sizing (measured on 10.13.2).
- US-3.6 (#130, shipped, ADR 0035): `proxy.{https,http,no}` and `ca.privateSecret`
  (group `egress`). Most targets are list elements, so the render gains keyed elements (`lists:` table with the chart's
  base elements), `each` targets (APISIX `proxy_opts` in existing routes only), `requires` and the reserved refs
  `target.release`/`target.namespace`. One PEM Secret, key `ca.crt`. Keycloak trusts it via `truststore-paths` (not
  `tls.truststore*`, which is inbound mTLS only). No option ever disables TLS verification.
- US-4.1 (#131, shipped, ADR 0036): Stage 4's `infrastructure:` (dependency, three modes
  `bundled`/`cluster`/`external`, per-mode questions and targets) plus an `ingresses:` table, compiled into synthetic
  foundations `infra.<dep>.mode` / `infra.<dep>.<q>` with `When`-gated targets; `external` per-host Secret names
  `replaces` the host foundations' `tls[0].secretName`. Profile: `infrastructure: {<dep>: {mode, answers}}`.
  Synthetic foundations are in `CompiledFoundations()`, never in the Stage 3 `b.Foundations` list.
- US-4.2 (#132, shipped, ADR 0037): `postgres`/`mongo` deps; a dependency's `components:` rows plus a mode's
  `perComponent:` questions expand to `infra.<dep>.<q>.<row>` (gated `defaults`, `fixedDefaults`, display-only
  `features`). `external` asks host, port, database, user and an existing Secret per component, never a password
  (`internal/render/credentials_test.go`). Layout `perComponent`/`shared` (a role and schema each; Scorpio and
  IdentityHub keep their own databases). PostGIS is confirmed outside `bundled`; rule kinds `notEquals`, `componentUnset`.
- US-4.3 (#133, shipped, ADR 0038): read-only cluster scan in `internal/cluster`
  (GET-only transport, per-probe failure, release payloads decoded in memory only, errors as categories without
  URLs). Bundle `detect:` maps a probe to a mode; core `internal/detect`; profile `infrastructure.<dep>.source: detected`.
  The scan result is UI session state only (`session.scan`), never in the profile.
- US-4.4 (#134, shipped, ADR 0039): bundle `install:` per cluster-wide dependency
  (structured; `model.InstallSpec.Commands` composes the helm lines). PREREQUISITES.md § *Installing the operators
  once* is the reference and a test asserts the composed commands appear there verbatim. Core `internal/prerequisites`
  (`Missing`: mode `cluster` and probe not found, or no scan), `POST /api/prerequisites`. Nothing runs a command.
  Chart.yaml pins cert-manager `v1.21.3` (the doc said v1.21.2).
- US-4.5 (#135, shipped, ADR 0040): deps `vault`/`otlp`/`keycloak` (`bundled` +
  `external`). Vault is token-only; it writes `vault.hashicorp.*` and the `fdsc-edc.common.config.vault.hashicorp.*` mirror and
  never `token`. OTLP has no chart headers key, so its Secret is a requirement only (`OTEL_EXPORTER_OTLP_HEADERS`). An
  external Keycloak is answers only plus `keycloak.enabled: false`, and its mode `excludes: [identity.issuer]`
  (computed, never stored). Core `internal/issuer` serves Stage 6. Requirement keys may be templates.
- US-4.6 (#136, shipped, ADR 0041): core `internal/ownership` judges, from the scan
  (`ReleaseCharts` = every bundled chart, so Trust Anchors count) and the new `target.sharedCluster` answer, whether a
  `clusterWide` dependency's `bundled` mode is refused and why, and suggests a free namespace/release. The probe marks the
  target's own release `OwnRelease`; an own controller always keeps `bundled`. Rule kind `clusterWideOwner` (error);
  `check.Evaluate` and `POST /api/render` take the optional scan like `POST /api/prerequisites`. Fixed-name ClusterIssuers
  (`templates/cert-manager-issuer.yaml`) make `certManagerResources` cluster-wide too.
- US-5.1 (#137, shipped, ADR 0042): `model.Feature` gains `suggests`/`conflicts`/`needs`/
  `docs`/`since`/`removedIn`, placeholders `questions`/`secrets`, and `renders: [{path, value, whenDisabled, off}]`. `keys` stays the
  owned subtrees, and `renders` are the leaves written. A disabled feature writes nothing unless `whenDisabled: render`, and an excluded
  one never writes. New offer `required` (= matrix *Required*), always checked via `Offer.Recommends()`. `model.ChartKeys` checks every
  key against the schema, falling back to `values.yaml`/Chart.yaml conditions below open subcharts and for trust-anchor.
- US-5.2 (#138, shipped, ADR 0043): pure core package `internal/resolve` (imports only
  `model`) closes a toggle over `requires` (transitive, cycle-safe) and `conflicts` and explains each change. Profile source
  `dependency`; `ToggleFeature` returns p unchanged plus the resolution until a change that turns features off is
  confirmed; `ApplyPreset` settles through the same resolver. Toggles never touch `answers`/`infrastructure`. A `needs`
  rule kind in `internal/check` reports an unmet dependency (no mode, no chart default) and links Stage 4; never switches a mode.
- US-5.3 (#139, shipped, ADR 0044): feature `questions:` compile into synthetic answers
  `<feature>.<question>` (`copy` targets, `default` display-only, so an unanswered question writes no key). With a role,
  a target whose `features` holds an off feature is dropped from render and rules (only the `whenDisabled: render` switch
  stays). Core `internal/configuration` orders one Stage 6 page per enabled feature (`resolve.Graph.Order`) with status
  `defaults`/`incomplete`/`configured`.
- US-5.4 (#140, shipped, ADR 0045): question `inheritsFrom: <foundation id>` compiles to the derived default
  `{{ .<id> }}`, so render/`DerivedDiff` treat it like a US-3.4 host: a given answer is the pin (no profile
  field), deleting it resets. An unanswered inherited question writes its key. `render.Pins` (`pins.go`) is the
  one pin report (answer pins + loaded leaf pins). Bundle use: `identity.statuslist.serverDomain` ← `host.statusList`.
- US-5.6 (#142, shipped, ADR 0046): one answer `access.policies.services` (list of row maps, like
  `dataspace.credentialTypes`) plus bundle `protectedServices:` (element templates, per-feature `seeds:`). Each row
  renders its APISIX routes (keyed `[host, uri, priority]`) and its verifier `registration.services` element (keyed
  `id`) from the same row. Seeds of on-features render as derived rows; a stored row with the seed's id is the edit and
  survives toggles. Rule kind `credentialType` (error). Render entry `render.Render` (`render.go`), keyed elements
  `composeLists` (`elements.go`), acceptance `internal/render/provider_test.go` exclusion table.
- US-5.7 (#143, shipped, ADR 0047): one overrides layer, core `internal/overrides` (`Layer`: the loaded doc or an
  empty one, plus `hand` paths). Advanced `Set`, the Expert editor's `Replace` and Review's `Remove` all edit that
  `roundtrip.Document` (new `Delete`). `load.Result.Hand` feeds `render.handEdits`, so hand paths pin like unknown
  keys. `Compose` = `roundtrip.Merge` of `tree.Nested()` over the layer. Chart schema + values.yaml are embedded under
  `model/<v>/chart/` (`make chart-sync`). `internal/validate` validates the coalesced values with jsonschema/v6.
  `internal/advanced` flattens a feature's `keys` into typed rows, with values.yaml as fallback below open subcharts.
  Hand overrides persist only through the written values file (US-7.1); owned-key edits are flagged and resolved in US-9.4.
- US-5.8 (#144, planned, ADR 0048): the Operator role fills `model/1.3.6/bundle.yaml` (trust-anchor). Roles stay in the
  DSC catalogue (roles must equal `KnownRoles`); a feature's body (`keys`/`renders`/`questions`/`secrets`/`needs`) lives in
  the bundle of its chart and is merged into the catalogue for that target. Load detects the chart (header, then
  `topLevelKeys`). The trust-anchor chart has no OTEL/`dataSpaceConfig` keys, so only `obs.metrics` (consent-manager
  `serviceMonitor`) is offered. `Feature.Secrets` models class-A Secrets (`createdBy` switch, `rotation: never`).
  The acceptance test is `internal/render/trustanchor_test.go` against `k3s/trust-anchor.yaml`.
- US-6.1 (#145, planned, ADR 0049): L1 schema (`internal/validate`, `overrides.Findings`), L2 rules (`internal/check`)
  and L3 render (core `internal/helmrender`, Helm SDK, client-only, never fetches subcharts) all yield `check.Finding`
  with a `layer`; core `internal/gate` runs the three independently and decides `Blocking`. The chart comes from
  `--chart-dir` or the checkout (`charts/<bundle chart>`); a version other than the bundle's is a warning. Helm tests
  that need built subcharts skip unless `DSC_CONFIG_REQUIRE_HELM=1` (CI job `trial-render` fetches them).
- US-6.2 (#146, planned, ADR 0050): every bundle rule requires `stage`, `field` (exact id, or a `*` prefix pattern for
  kinds that compute it per finding), `consequence` (fixed text, what breaks) and `doc`; `message` says what to change.
  Non-rule findings (L1/L3/gate) take consequence+doc from `internal/check/explain.go`. `Finding.Path`/`PathLine` keep
  the raw values path; `overrides.Attribute` maps it to an answer via `Tree.Owner`, else `overrides.<path>` (an Expert
  key). The UI reuses `focusField`; `features.*` focuses Stage 5, `overrides.*` opens Expert at the line.
- US-7.1 (#149, shipped, ADR 0051): core `internal/export` = `overrides.Compose` + header (bundle version, profile
  hash) + `# dsc-config:owned` markers on each run of sibling units (never on a parent), written via `roundtrip`
  (new `SetMarker`/`DeleteMarker`). New and existing files share one path. Compose retires owned keys the render no
  longer writes; unknown/recognized/hand keys are never touched. CLI `generate -o` and `POST /api/generate` must be
  byte-identical (agreement test); `POST /api/render` returns `values`/`valuesDiff`.
- US-7.2 (#150, planned, ADR 0052): *Generate* writes the export bundle into one directory: values (source base name,
  else `values.yaml`), the profile beside it (always repointed; another directory is a save-as the session adopts) and
  `NEXT_STEPS.md` (core `internal/nextsteps`, first cut; US-7.3 extends it; bundle `chartRef:`). `export.WriteBundle` is
  all-or-nothing with rollback; a foreign profile/NEXT_STEPS.md gives 409 `bundle-exists` until `overwrite`, and a foreign
  values file stays `output-exists`. One `profile.Prepare` + `export.BundleProfile`, so the profile equals Save's bytes.
  CLI `generate -p --output-dir [--overwrite]`; `-o` stays values only.
- US-4.7 (#222, planned, ADR 0053): the `releases` probe has two sources merged per (namespace, release): Helm
  release Secrets (now also matching a bundle chart among `chart.metadata.dependencies`, i.e. aliased under a wrapper)
  and labels (metadata-only lists via `Clients.Metadata`, `helm.sh/chart` + `app.kubernetes.io/instance`, plus a
  fingerprint table for an aliased umbrella). `Finding.Sources` = `helm`/`labels`; a denied source is a `Denied` part,
  never a failed probe. Label-only installs have no state/revision and `PostgresCluster` true (unknown). Argo CD and
  the repo's own default deploy path (helm template + apply) write no release Secret.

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
- Default: chart `tm-forum-api` image 2.x on Scorpio (`defaultConfig.ngsiLd.url`,
  `GENERAL_NGSILD*` env). Opt-in: 3.x on PostgreSQL via values only -- the
  subchart (0.19.7, appVersion 3.0.1) has no Postgres keys.
- 3.x picks the backend by `MICRONAUT_ENVIRONMENTS` (`postgresql`|`scorpio`|`orion-ld`
  + `in-memory`|`redis`); **none named = PostgreSQL**, and broker settings
  without a named broker abort startup. The chart already renders
  `MICRONAUT_ENVIRONMENTS=in-memory`; an `additionalEnvVars` entry comes later and wins.
- Postgres env: `POSTGRES_HOST/PORT/DB/USER/PASSWORD`, `POSTGRES_POOL_*`; Flyway
  creates schema `tmforum` (user must own the DB). Image tags:
  `allInOne.image.tag` (k3s) and `defaultConfig.image.tag`.
- `additionalEnvVars` is a list: overlays replace it whole, so restate the OTEL
  entries; `[4]` is `OTEL_SDK_DISABLED` and is referenced by index in docs.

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
- `charts/trust-anchor/Chart.yaml` -- trust-anchor chart (version 1.5.6; its
  bundle is `config-tool/model/1.3.6/`, bundle versions are not chart-at-HEAD versions).
- `charts/data-space-connector/templates/_helpers.tpl` -- shared Helm
  partials (`dsc.labels`, `dsc.otel.*`, etc.).
- `charts/data-space-connector/templates/identityhub-deployment.yaml` --
  reference for how env/volumes/initContainers/OTEL agent are wired.
- `charts/data-space-connector/templates/rainbow-deployment.yaml` --
  simpler deployment with init container pattern.
- `pom.xml` + `it/` -- integration test harness.
- `doc/release-notes/10-x.md` -- follow existing format when adding entries.
- `doc/deployment-integration/observability/README.md` -- OTEL tracing docs.
- `doc/config-tool/TECH_STACK.md`, `doc/adr/0019-config-tool-stack.md` --
  config tool architecture, libraries, layout; `MOCKUPS.md` + `mockups/prototype.html`
  for screen layout and wording (take wording, not code, from the prototype).
