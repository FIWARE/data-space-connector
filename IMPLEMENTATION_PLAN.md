# Implementation Plan: Support Postgres backed TMForum in the Data Space Connector

## Overview
Add an opt-in way to run the `tm-forum-api` subchart as tmforum-api 3.x on PostgreSQL. The
NGSI-LD/Scorpio-backed 2.x stays the default and is pinned, so a dependency bump can no longer
switch the backend without anyone noticing. Two new Maven/k3s profiles deploy the Postgres variant,
and CI runs the existing `@local` and `@central` integration tests against it.

## Verified facts (read before any step)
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
- The chart always renders `MICRONAUT_ENVIRONMENTS=in-memory` (or `redis`) itself.
  - `defaultConfig.additionalEnvVars` is appended after it and rendered with `toYaml`, so
    `valueFrom.secretKeyRef` works. A user `MICRONAUT_ENVIRONMENTS` comes out as a second, later
    entry, and the kubelet uses the later one. Both `deploy-all-in-one.yaml` and
    `deployment.yaml` read `defaultConfig.additionalEnvVars`.
  - Per-API `apis[].additionalEnvVars` **replaces** that list instead of merging with it.
- Postgres env vars and their defaults:
  - `POSTGRES_HOST` (`localhost`), `POSTGRES_PORT` (`5432`), `POSTGRES_DB` (`tmforum`),
    `POSTGRES_USER` (`tmforum`), `POSTGRES_PASSWORD` (`tmforum`).
  - Pool and timeouts: `POSTGRES_POOL_INITIAL_SIZE` / `_MAX_SIZE`, `POSTGRES_STATEMENT_TIMEOUT`.
  - The schema is fixed to `tmforum` and created by Flyway at startup, so the user must be able
    to create a schema: the database owner can.
  - On Postgres, readiness is `SELECT 1`. No broker and no `contextUrl` are needed; broker
    settings only log a warning.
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
  broker-backed 2.x as the default and that 3.x needs a backend in `MICRONAUT_ENVIRONMENTS`. With
  these pins the rendered default manifests are identical to the current ones (same image, same
  env), so the automatic dependency bump bot becomes a no-op as well.
- Do **not** add `MICRONAUT_ENVIRONMENTS` to the default env list: 2.x does not need it.
  - New entries never go in front of the existing ones. The tracing docs address
    `additionalEnvVars[4]` (`OTEL_SDK_DISABLED`) by index, so that index must not move.
- Below the `additionalEnvVars` list, add a commented example of the Postgres variant (the env
  entries from Step 2, with `secretKeyRef` for the password), following the style of the
  commented exporter examples under `opentelemetry-collector`. Note there that the overlay must
  restate the whole list.
- Add the guard `templates/tm-forum-api-validation.yaml`, gated on `tm-forum-api.enabled`, with no
  output other than a `fail`. It fails when `allInOne.image.tag` or `defaultConfig.image.tag` is
  a non-empty semver `>= 3.0.0-0` (`semverCompare`; ignore tags that are not semver) and
  `defaultConfig.additionalEnvVars` has no `MICRONAUT_ENVIRONMENTS` entry naming one of
  `postgresql` / `scorpio` / `orion-ld`.
  - Put the backend names and the version constraint in `$`-variables at the top of the file:
    named constants, no magic strings.
  - The message points to the new doc from Step 4 (`doc/TMFORUM_STORAGE.md`).
  - Add a `{{- /* ... */}}` comment explaining *why*: 3.x defaults to Postgres and aborts
    startup with the broker settings.
- helm-unittest suite `tests/tm-forum-api-backend_test.yaml`. It targets only the guard
  template, because CI runs without `helm dependency build`. Short header comment, one `it:` per
  behaviour:
  - defaults render (no documents);
  - 3.x tag without the env fails (allInOne tag and defaultConfig tag, one `it:` each);
  - 3.x with `postgresql,in-memory` passes;
  - 3.x with `scorpio,in-memory` passes;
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

### Step 2: k3s overlays and Maven profiles for the Postgres-backed TMForum
Files: new `k3s/tmf-postgres-provider.yaml`, new `k3s/tmf-postgres-consumer.yaml`, `pom.xml`
(root), `it/pom.xml` (only if a deploy-skip entry is needed, see below).
- `k3s/tmf-postgres-provider.yaml`, layered after `k3s/provider.yaml`:
  - Add `decentralizedIam.vcAuthentication.managedPostgres.config.users.tmforum: []` and
    `...databases.tmforum: tmforum`.
  - Set `tm-forum-api.allInOne.image.tag` and `tm-forum-api.defaultConfig.image.tag` to
    `"3.0.1"`.
  - Restate `tm-forum-api.defaultConfig.additionalEnvVars` in full: keep `API_EXTENSION_ENABLED`
    and every OTEL entry in their current order, drop the broker-only `GENERAL_NGSILD*` and
    `GENERAL_ENCLOSEQUERY` entries, then append:
    - `MICRONAUT_ENVIRONMENTS=postgresql,in-memory`;
    - `POSTGRES_HOST=postgres`, `POSTGRES_PORT=5432`, `POSTGRES_DB=tmforum`;
    - `POSTGRES_USER` and `POSTGRES_PASSWORD` via `secretKeyRef` on
      `tmforum.postgres.credentials.postgresql.acid.zalan.do` (keys `username` and `password`).
  - Scorpio stays: it is still the provider's data service.
  - Put a short header comment at the top of the file saying what it does and with which
    profile it is used.
- `k3s/tmf-postgres-consumer.yaml`, layered after `consumer.yaml`, `consumer-auth.yaml` and
  `consumer-tmf.yaml`: the same TMF and Postgres keys for the consumer's central-marketplace TMF.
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
    - the tm-forum-api all-in-one with image `3.0.1` and a later `MICRONAUT_ENVIRONMENTS` entry;
    - no `GENERAL_NGSILD*` env.
  - The Step 1 guard does not fire.
  - `mvn clean deploy -Plocal,tmf-postgres` brings the provider up with tm-forum-api Ready and
    Flyway having created schema `tmforum`, if the container can run k3s; otherwise say so in
    the PR.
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
  - why the whole env list has to be restated;
  - the guard error and what to do about it;
  - the behavioural differences from 2.x (inline refs, versioned refs, hub `409`, `/callback`
    being broker-only);
  - a pointer to the upstream `tmforum-postgresql-migrator` runbook for moving existing data
    (not automated by the chart);
  - the two Maven profiles.
- ADR 0019 (format of the existing ADRs):
  - Decision: keep the 2.x broker as the pinned default and make 3.x on Postgres a values-only
    opt-in.
  - Alternatives rejected: 3.x on Scorpio as the new default (breaks existing data through the
    inline refs, needs a backfill); umbrella templating of TMF env (violates the subchart rule).
  - Follow-up: first-class Postgres keys in the upstream `tm-forum-api` chart, which would remove
    the duplicate `MICRONAUT_ENVIRONMENTS` entry and the list-restating.
  - Add the ADR to the index in `doc/adr/README.md`.
- Release notes: a `## 10.25.0 — PostgreSQL storage for the TM Forum API` section at the top of
  `doc/release-notes/10-x.md`. Cover: no change for default installs (2.x pinned), how to opt in,
  and that upgrading an existing release to Postgres starts with an empty catalogue unless the
  data is migrated.
- `AGENTS.md`: update the "TMForum storage backend" section with anything Steps 1-3 learned.
- Acceptance: `.github/scripts/check-links.sh` passes, the doctoc ToC is updated, and the mkdocs
  build (`docs.yml`, `--strict`) has no nav warnings.
