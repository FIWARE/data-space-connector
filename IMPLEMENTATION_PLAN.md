# Implementation Plan: Support Postgres backed TMForum in the Data Space Connector

## Overview
Add an opt-in way to run the `tm-forum-api` subchart as tmforum-api 3.x on PostgreSQL. The
NGSI-LD/Scorpio-backed 2.x stays the default and is pinned, so a dependency bump can no longer
switch the backend without anyone noticing. Two new Maven/k3s profiles deploy the Postgres variant,
and CI runs the existing `@local` and `@central` integration tests against it.

## Verified facts (read before any step)
- Where the "TMForum storage backend" section of `AGENTS.md` disagrees with this plan, the plan
  wins. Two of its lines are known to be wrong: the backend is never named by an
  `additionalEnvVars` `MICRONAUT_ENVIRONMENTS` entry (see `JAVA_TOOL_OPTIONS` below), and the
  `[4]` index is referenced in the `values.yaml` `tm-forum-api.tracing` comment, not in the docs.
- Chart `tm-forum-api` **0.19.6** ships appVersion **2.2.1**. **0.19.7** (the newest published
  chart) ships **3.0.1**. The only difference between the two is the appVersion: there are no
  Postgres or backend keys.
  - Image tags can be overridden via `defaultConfig.image.tag` (per-API deployments) and
    `allInOne.image.tag` (the all-in-one used in k3s). An empty tag means the chart's appVersion.
- 3.x picks its backend through Micronaut environments (`postgresql` | `scorpio` | `orion-ld`) and
  its cache the same way (`in-memory` | `redis`). **If no backend is named, it uses PostgreSQL.**
  - `StorageBackendValidator` aborts startup when the NGSI URL is not the default or any
    broker-only `general.*` key is set and no broker is named. The DSC defaults set both
    (`ngsiLd.url`, `GENERAL_NGSILD*`), so a bare 3.x image crash-loops.
- The chart always renders `MICRONAUT_ENVIRONMENTS` itself, in both `deploy-all-in-one.yaml` and
  `deployment.yaml`: `redis` plus `REDIS_*` when `redis.enabled`, otherwise `in-memory` plus
  `MICRONAUT_CACHES_*`. No chart key changes or suppresses it, and the chart renders no
  `JAVA_TOOL_OPTIONS`.
  - `defaultConfig.additionalEnvVars` is appended after it and rendered with `toYaml`, so
    `valueFrom.secretKeyRef` works. Both templates read `defaultConfig.additionalEnvVars`.
  - A second `MICRONAUT_ENVIRONMENTS` from `additionalEnvVars` is **not** usable. Two entries
    with the same merge key `name` are refused by server-side apply (Helm 4's default, Argo CD
    `ServerSideApply`, `kubectl apply --server-side`), and Helm 3's three-way strategic merge
    patch can collapse or drop them on `helm upgrade`. It would also replace the chart's cache
    environment, so `redis.enabled` would silently fall back to `in-memory`.
  - Micronaut 5.2.3 (`DefaultEnvironmentAndPackageDeducer`) merges the system property
    `micronaut.environments` with the env var `MICRONAUT_ENVIRONMENTS`, and tmforum-api's
    `TmForumApplication.needsDefaultBackend` reads both the same way. The 3.0.1 image is a Jib
    JVM image (entrypoint `java -cp @/app/jib-classpath-file ...`, base
    `ubi9/openjdk-25-runtime`, no `JAVA_TOOL_OPTIONS` set), so the JVM reads `JAVA_TOOL_OPTIONS`.
    **Therefore `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=postgresql` names the backend
    without a duplicate env entry, and the chart's own cache environment (`in-memory` or `redis`)
    stays in effect.** This is how every overlay and example in this plan names the backend.
  - With `postgresql` named explicitly, `StorageBackendValidator` only logs a warning about the
    broker settings the chart still renders (`MICRONAUT_HTTP_SERVICES_NGSI_URL` from
    `defaultConfig.ngsiLd.url`). The abort only happens when the backend is *defaulted*.
  - Per-API `apis[].additionalEnvVars` **replaces** that list instead of merging with it.
  - Per-API images: `deployment.yaml` (rendered only when `allInOne.enabled` is false) uses
    `apis[].repository`/`apis[].tag` when `apis[].repository` is set, otherwise
    `defaultConfig.image.tag | default .Chart.AppVersion`. The all-in-one uses
    `allInOne.image.tag | default .Chart.AppVersion`.
- Postgres env vars and their defaults:
  - `POSTGRES_HOST` (`localhost`), `POSTGRES_PORT` (`5432`), `POSTGRES_DB` (`tmforum`),
    `POSTGRES_USER` (`tmforum`), `POSTGRES_PASSWORD` (`tmforum`).
  - Pool and timeouts: `POSTGRES_POOL_INITIAL_SIZE` / `_MAX_SIZE`, `POSTGRES_STATEMENT_TIMEOUT`.
  - The schema is fixed to `tmforum` and created by Flyway at startup, so the user must be able
    to create a schema: the database owner can.
  - On Postgres, readiness is `SELECT 1`. No broker and no `contextUrl` are needed.
- 3.x on Postgres keeps the entity ID format (`urn:ngsi-ld:<type>:<uuid>`) and `POST /hub`
  (outbox, at-least-once). Differences from 2.x:
  - References are stored inline and are no longer filled from the target on read.
  - A `*Ref` that carries a `version` must name the target's current version.
  - 3.0.1 answers `409` to a duplicate hub registration (same callback and query).
- contract-management (CM) reaches TMF only over HTTP. The ITs clean up TMF through the TMF API
  (`cleanUpTMForum*`), and their direct Scorpio calls only touch data-service entities, not TMF
  entities.
- Local Postgres is the Zalando cluster `postgres` (service `postgres:5432`, PostgreSQL `"16"`)
  under `decentralizedIam.vcAuthentication.managedPostgres.config`, in both `k3s/provider.yaml` and
  `k3s/consumer.yaml`.
  - Adding `users.tmforum: []` and `databases.tmforum: tmforum` makes `tmforum` the database
    owner and creates the secret `tmforum.postgres.credentials.postgresql.acid.zalan.do` (keys
    `username` and `password`).
  - Helm deep-merges maps, so an overlay file only needs the new keys. Lists such as
    `additionalEnvVars` are replaced, so an overlay must restate the whole list.
- Out of scope: migrating data from the broker (upstream `tmforum-postgresql-migrator`, which is
  only documented), moving the default to 3.x on Scorpio, and adding Postgres keys to the upstream
  FIWARE/helm-charts `tm-forum-api` chart (noted as a follow-up in the ADR).

## Steps

### Step 1: Pin the broker default and add a fail-fast guard for 3.x without a backend
Files: `charts/data-space-connector/Chart.yaml`, `charts/data-space-connector/values.yaml`,
`charts/data-space-connector/values.schema.json`, new
`charts/data-space-connector/templates/tm-forum-api-validation.yaml`, new
`charts/data-space-connector/tests/tm-forum-api-backend_test.yaml`.
- Bump the `tm-forum-api` dependency from `0.19.6` to `0.19.7`. In `values.yaml`, pin the
  default image to `"2.2.1"` under both `tm-forum-api.defaultConfig.image.tag` and
  `tm-forum-api.allInOne.image.tag`. Each pin gets a `# --` comment saying it keeps the
  broker-backed 2.x as the default and that 3.x needs a backend named through
  `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=<backend>` (see `doc/TMFORUM_STORAGE.md`). With
  these pins the rendered default manifests are identical to the current ones (same image, same
  env), so the automatic dependency bump bot becomes a no-op as well.
- Do **not** add a backend to the default env list: 2.x does not need it.
  - New entries never go in front of the existing ones. The `tm-forum-api.tracing` comment in
    `values.yaml` (~line 1443) documents `--set ...additionalEnvVars[4].value=false`, so index
    `[4]` must stay `OTEL_SDK_DISABLED` in the default list **and in every overlay or example**
    (see the slot layout in Step 2).
- Below the `additionalEnvVars` list, add a commented example of the Postgres variant (the env
  list from Step 2 in exactly its slot layout, with `secretKeyRef` for the password), following
  the style of the commented exporter examples under `opentelemetry-collector`. Note there that
  the overlay must restate the whole list and keep `OTEL_SDK_DISABLED` at `[4]`, that the backend
  goes into `JAVA_TOOL_OPTIONS` and never into a second `MICRONAUT_ENVIRONMENTS` (the subchart
  renders its own; a duplicate breaks server-side apply and `helm upgrade`), and that the cache
  stays chart-controlled, so `tm-forum-api.redis.enabled: true` keeps working unchanged. Other JVM
  flags a user needs go into the same `JAVA_TOOL_OPTIONS` value.
- Add the guard `templates/tm-forum-api-validation.yaml`, gated on `tm-forum-api.enabled`, with no
  output other than a `fail`. It resolves the *effective* tag and env list of every workload the
  subchart would render, the same way the subchart does, and fails when an effective tag is a
  semver `>= 3.0.0-0` (`semverCompare`; ignore tags that are not semver, e.g. `latest`) and the
  matching env list has no `JAVA_TOOL_OPTIONS` entry whose literal `value` contains
  `-Dmicronaut.environments=` naming one of `postgresql` / `scorpio` / `orion-ld` (a `valueFrom`
  entry cannot be inspected and does not count; the doc says so). For the same 3.x workloads it
  also fails when the env list contains a `MICRONAUT_ENVIRONMENTS` entry, because the subchart
  always renders one and the duplicate breaks server-side apply and `helm upgrade`; that message
  gives the one-line migration (move the value into
  `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=...`). Workloads on 2.x (or a non-semver tag) are
  not checked at all: a 2.x values file that adds `MICRONAUT_ENVIRONMENTS` and deploys with
  client-side apply works today, and a minor bump (10.25.0) must not turn it into a `fail`. The
  workloads are resolved like this:
  - `allInOne.enabled`: tag `allInOne.image.tag`, env `defaultConfig.additionalEnvVars`.
  - otherwise, for each `apis[]` entry: tag `apis[].tag` when `apis[].repository` is set, else
    `defaultConfig.image.tag`; env `apis[].additionalEnvVars` when set, else
    `defaultConfig.additionalEnvVars`. The `fail` message names the offending API.
  - An empty tag resolves to `$chartAppVersion := "3.0.1"`, the appVersion of the pinned
    `tm-forum-api` dependency, with a comment that it must be bumped together with the
    `Chart.yaml` dependency version. This catches a cleared pin (`image.tag: ""`) or an older
    values file, which would otherwise silently run 3.x with the broker settings.
  - Put the backend names, the version constraint, the env names (`JAVA_TOOL_OPTIONS`,
    `MICRONAUT_ENVIRONMENTS`), the `-Dmicronaut.environments=` prefix and `$chartAppVersion` in
    `$`-variables at the top of the file: named constants, no magic strings.
  - The message points to the new doc from Step 4 (`doc/TMFORUM_STORAGE.md`).
  - Add a `{{- /* ... */}}` comment explaining *why*: 3.x defaults to Postgres and aborts
    startup with the broker settings, and a duplicate `MICRONAUT_ENVIRONMENTS` cannot be applied
    reliably; and why 2.x is left alone (no breaking change in a minor release).
- helm-unittest suite `tests/tm-forum-api-backend_test.yaml`. It targets only the guard
  template, because CI runs without `helm dependency build`. Short header comment, one `it:` per
  behaviour:
  - defaults render (no documents);
  - 3.x tag without the env fails (allInOne tag and defaultConfig tag, one `it:` each);
  - empty tag (resolving to `$chartAppVersion`) without the env fails;
  - a per-API `repository`/`tag` of 3.x without the env fails, and passes when that API's own
    `additionalEnvVars` names `postgresql`;
  - 3.x with `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=postgresql` passes;
  - 3.x with `JAVA_TOOL_OPTIONS` carrying other flags around `-Dmicronaut.environments=scorpio`
    passes;
  - 3.x with `JAVA_TOOL_OPTIONS` without `-Dmicronaut.environments=` fails;
  - an `additionalEnvVars` entry `MICRONAUT_ENVIRONMENTS` fails with a 3.x tag, even when
    `JAVA_TOOL_OPTIONS` names a backend;
  - the same entry with the default 2.2.1 pin passes (no new failure on 2.x);
  - a non-semver tag (e.g. `latest`) passes;
  - `tm-forum-api.enabled: false` passes.
- Regenerate the schema with `.github/scripts/values-schema.sh`. The `tm-forum-api` key stays
  `additionalProperties: true`.
- Bump the chart `version` from `10.24.6` to `10.25.0`.
- Acceptance:
  - `helm dependency update` + `helm lint charts/data-space-connector` pass.
  - `helm unittest charts/data-space-connector` passes.
  - `values-schema.sh --check` passes.
  - `helm template` with default values renders the tm-forum-api image `...:2.2.1` and the
    same env list as before (diff the render against `main`).
  - `additionalEnvVars[4]` is still `OTEL_SDK_DISABLED` in the default list and in the
    commented Postgres example.
  - Uncommenting the example renders exactly one `MICRONAUT_ENVIRONMENTS` per container (no
    duplicate env names at all), both with the default cache and with
    `tm-forum-api.redis.enabled: true` (there it stays `redis`).
  - The per-API path (the umbrella default, `allInOne.enabled: false`): `helm template` with the
    `3.0.1` tags and the example's env list renders one Deployment per enabled `apis[]` entry, each
    with image `3.0.1`, the `JAVA_TOOL_OPTIONS` entry, exactly one `MICRONAUT_ENVIRONMENTS` and no
    duplicate env names (check with `yq`), and the guard does not fire.

### Step 2: k3s overlays and Maven profiles for the Postgres-backed TMForum
Files: new `k3s/tmf-postgres-provider.yaml`, new `k3s/tmf-postgres-consumer.yaml`, `pom.xml`
(root), `it/pom.xml` (only if a deploy-skip entry is needed, see below).
- `k3s/tmf-postgres-provider.yaml`, layered after `k3s/provider.yaml`:
  - Add `decentralizedIam.vcAuthentication.managedPostgres.config.users.tmforum: []` and
    `...databases.tmforum: tmforum`.
  - Set `tm-forum-api.allInOne.image.tag` and `tm-forum-api.defaultConfig.image.tag` to
    `"3.0.1"`.
  - Restate `tm-forum-api.defaultConfig.additionalEnvVars` in full. The broker-only
    `GENERAL_NGSILD*` / `GENERAL_ENCLOSEQUERY` entries (slots 1-3) are dropped and their slots
    reused, so the documented `[4]` index still hits `OTEL_SDK_DISABLED`:
    - `[0]` `API_EXTENSION_ENABLED=true` (unchanged);
    - `[1]` `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=postgresql` (the chart's own
      `MICRONAUT_ENVIRONMENTS=in-memory` adds the cache; no second `MICRONAUT_ENVIRONMENTS`);
    - `[2]` `POSTGRES_HOST=postgres`;
    - `[3]` `POSTGRES_PORT=5432`;
    - `[4]`-`[12]` every OTEL entry, unchanged and in its current order (`[4]` =
      `OTEL_SDK_DISABLED`);
    - appended: `POSTGRES_DB=tmforum`, then `POSTGRES_USER` and `POSTGRES_PASSWORD` via
      `secretKeyRef` on `tmforum.postgres.credentials.postgresql.acid.zalan.do` (keys
      `username` and `password`).
  - Scorpio stays: it is still the provider's data service.
  - Put a short header comment at the top of the file saying what it does and with which
    profile it is used.
- `k3s/tmf-postgres-consumer.yaml`, layered after `consumer.yaml`, `consumer-auth.yaml` and
  `consumer-tmf.yaml`: the same TMF and Postgres keys, in the same slot layout, for the consumer's
  central-marketplace TMF.
  `consumer-tmf.yaml` enables Scorpio only as the TMF backend, so set `scorpio.enabled: false`
  here. First check that nothing else on the consumer (`grep -n scorpio k3s/consumer*.yaml`, and
  the CM and marketplace values) points at the consumer's Scorpio; keep Scorpio enabled if
  anything does.
- Root `pom.xml`, two values-only profiles next to `central`/`dsp`, each with a short XML comment
  in the style of the existing ones:
  - `tmf-postgres`: `deploy.provider.values=provider.yaml,tmf-postgres-provider.yaml`. The
    consumer keeps its default values. Run with `-Ptest,tmf-postgres,local-test`.
  - `tmf-postgres-central`: the provider values as in `tmf-postgres`, and
    `deploy.consumer.values=consumer.yaml,consumer-auth.yaml,consumer-tmf.yaml,tmf-postgres-consumer.yaml`.
    Run with `-Ptest,tmf-postgres-central,central-test`. It is standalone (do not combine it
    with `central`) because both profiles set the same properties.
- `it/pom.xml` only needs a matching profile if the deploy profile has to skip something there
  (it does not for values-only profiles; see `central`/`dsp`, which have none). Leave it untouched
  unless the build proves otherwise.
- Acceptance:
  - `helm template` of the provider and the consumer with the new value stacks renders:
    - a `postgresql` CR with the `tmforum` user and database;
    - the tm-forum-api all-in-one with image `3.0.1`, `JAVA_TOOL_OPTIONS` naming `postgresql`
      and exactly one `MICRONAUT_ENVIRONMENTS` (the chart's `in-memory`);
    - no duplicate env names in the container (check with `yq`, not by eye);
    - no `GENERAL_NGSILD*` env;
    - `additionalEnvVars[4]` is `OTEL_SDK_DISABLED` in both overlays.
  - `kubectl apply --server-side --dry-run=server` of the rendered provider Deployment succeeds
    (needs a cluster; otherwise rely on the `helm-install` CI scenario of Step 3).
  - The Step 1 guard does not fire.
  - `mvn clean deploy -Plocal,tmf-postgres` brings the provider up with tm-forum-api Ready and
    Flyway having created schema `tmforum`, if the container can run k3s; otherwise say so in
    the PR. The tm-forum-api log shows `Picked up JAVA_TOOL_OPTIONS` and `postgresql is selected
    as storage backend`.
  - Upgrade path, same cluster: install the provider with the default values (2.x), then
    `helm upgrade` it onto the `tmf-postgres` stack. The rolled pod must run `3.0.1`, and its
    effective env (`kubectl exec ... env` or `kubectl get pod -o yaml`) must show the
    `JAVA_TOOL_OPTIONS` entry and a single `MICRONAUT_ENVIRONMENTS=in-memory`. Report the result
    in the PR.
  - Watch: PostgreSQL is `"16"` while upstream documents 18. If Flyway fails on 16, report it
    and stop; do not bump Postgres for the whole provider.

### Step 3: Run the integration tests against Postgres and add the CI scenarios
Files: `.github/workflows/test.yaml`, and IT sources under
`it/src/test/java/org/fiware/dataspace/it/components/` only if a test depends on broker
behaviour.
- Add to the `scenario` matrix in `.github/workflows/test.yaml`:
  - `{ name: tmf-postgres, profiles: "test,tmf-postgres,local-test" }`;
  - `{ name: tmf-postgres-central, profiles: "test,tmf-postgres-central,central-test" }`.

  Both run for the `template` and the `helm-install` deployment, as all scenarios do (ADR 0007).
  In the post-mortem step, check that tm-forum-api and the provider's `postgres` pod logs are
  collected for these scenarios. Extend the existing generic collection; do not add a second
  mechanism.
- Run `mvn clean integration-test -Ptest,tmf-postgres,local-test`, then the central variant (if
  k3s cannot run in the container, rely on the CI run of the PR). Triage each failure:
  - **3.x semantics.** Inline refs are not filled on read, versioned `*Ref`s must match, and a
    duplicate hub registration gets `409`. Check the CM logs for a `409` on its TMF hub
    subscriptions after restarts. Fix in the IT only when the test assumed broker behaviour. If
    CM itself breaks, record it as a blocker in the PR and the ADR follow-ups; do not patch
    around CM in the chart.
  - **Deployment issues** go back into the Step 2 overlays.
- Do not change the default scenarios: `local`, `central` and `dsp` must keep running the 2.x
  broker image.
- Acceptance: both new CI scenarios are green on the PR, and the existing scenarios are
  unchanged and green.

### Step 4: Documentation, ADR and release notes
Files: new `doc/TMFORUM_STORAGE.md`, new `doc/adr/0019-tmforum-postgres-opt-in.md`,
`doc/adr/README.md`, `doc/release-notes/10-x.md`, `doc/README.md` (doctoc ToC), `mkdocs.yml`
(nav, next to "Marketplace Integration"),
`doc/deployment-integration/local-deployment/LOCAL.md` (profile list around the `helm-install` /
`eventing` paragraphs), `AGENTS.md`.
- `doc/TMFORUM_STORAGE.md`:
  - the two backends and the default;
  - the exact values needed for Postgres (image tags, the env list, a Zalando user/database or
    an external DB, the schema privileges);
  - why the whole env list has to be restated, and the slot layout that keeps
    `OTEL_SDK_DISABLED` at `[4]`;
  - why the backend is named through `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=...` and not a
    second `MICRONAUT_ENVIRONMENTS` (duplicate merge key: server-side apply refuses it, Helm 3
    upgrades can collapse it, and it would override the cache), and that the cache follows
    `tm-forum-api.redis.enabled` unchanged;
  - the two guard errors (both only on 3.x tags) and what to do about them, including that an empty tag counts as the
    dependency's appVersion (3.x), that per-API `tag`/`additionalEnvVars` are checked too, and
    that only a literal `JAVA_TOOL_OPTIONS` `value` is inspected;
  - the behavioural differences from 2.x (inline refs, versioned refs, hub `409`, `/callback`
    being broker-only);
  - a pointer to the upstream `tmforum-postgresql-migrator` runbook for moving existing data
    (not automated by the chart);
  - that with `allInOne.enabled: false` (the default) every per-API Deployment points at the same
    database and schema and runs the same Flyway migrations at startup (they ship in the shared
    `storage-postgresql` module; Flyway serialises concurrent runs with a Postgres advisory lock), so one
    database serves all APIs;
  - the two Maven profiles.
- ADR 0019 (format of the existing ADRs):
  - Decision: keep the 2.x broker as the pinned default and make 3.x on Postgres a values-only
    opt-in.
  - Alternatives rejected: 3.x on Scorpio as the new default (breaks existing data through the
    inline refs, needs a backfill); umbrella templating of TMF env (violates the subchart rule).
  - Backend selection: `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=<backend>`. Rejected: a
    second `MICRONAUT_ENVIRONMENTS` entry (duplicate merge key, see above, and it overrides the
    cache), and leaving the backend unnamed so 3.x defaults to Postgres (needs the chart-rendered
    NGSI URL reset to the app default and all `GENERAL_*` dropped, which is fragile, and a
    defaulted backend is exactly what the app warns about).
  - Follow-up: first-class Postgres and backend keys in the upstream `tm-forum-api` chart, which
    would remove the `JAVA_TOOL_OPTIONS` workaround and the list-restating.
  - Add the ADR to the index in `doc/adr/README.md`.
- Release notes: a `## 10.25.0 — PostgreSQL storage for the TM Forum API` section at the top of
  `doc/release-notes/10-x.md`. Cover: no change for default installs (2.x pinned), how to opt in
  (`JAVA_TOOL_OPTIONS`), that on a 3.x tag the guard rejects a `MICRONAUT_ENVIRONMENTS` entry in
  `tm-forum-api` `additionalEnvVars` (with the one-line move into `JAVA_TOOL_OPTIONS`) while 2.x
  values are not checked, and that upgrading an existing release to
  Postgres starts with an empty catalogue unless the data is migrated.
- `AGENTS.md`: update the "TMForum storage backend" section with anything Steps 1-3 learned. In
  particular, replace the line saying an `additionalEnvVars` `MICRONAUT_ENVIRONMENTS` "comes
  later and wins" with the `JAVA_TOOL_OPTIONS` rule, and say that the `[4]` index is referenced in
  the values.yaml `tm-forum-api.tracing` comment (not in the tracing docs).
- Acceptance: `.github/scripts/check-links.sh` passes, the doctoc ToC is updated, and the mkdocs
  build (`docs.yml`, `--strict`) has no nav warnings.
