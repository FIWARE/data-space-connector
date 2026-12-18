# 0019 - Keep the broker-backed TMForum API as the pinned default, offer 3.x on PostgreSQL as a values-only opt-in

**Status:** Accepted
**Date:** 2026-12-08
**Applies to:** `FIWARE/data-space-connector`, [tmforum-api](https://github.com/FIWARE/tmforum-api)
**Context doc:** [`../TMFORUM_STORAGE.md`](../TMFORUM_STORAGE.md)

## Context

tmforum-api 2.x stores every TMForum resource in an NGSI-LD broker, which is why the connector
deploys Scorpio. tmforum-api 3.x adds PostgreSQL as a storage backend, next to Scorpio and
Orion-LD, and picks one through Micronaut environments. When none is named it defaults to
PostgreSQL, and it aborts startup when broker settings are present but no broker is named. The
connector sets those broker settings by default (`defaultConfig.ngsiLd.url`, `GENERAL_NGSILD*`).

The `tm-forum-api` chart 0.19.7 ships appVersion 3.0.1 and differs from 0.19.6 (appVersion 2.2.1)
only in that version: it has no keys for PostgreSQL or for the backend. It always renders
`MICRONAUT_ENVIRONMENTS` itself, holding the cache (`in-memory` or `redis`, from `redis.enabled`),
and appends `defaultConfig.additionalEnvVars` after it.

3.x on any backend stores references inline instead of filling them in from their target on read,
so data written by 2.x would need a backfill before 3.x serves it correctly.

## Decision

- The chart depends on `tm-forum-api` 0.19.7 but pins `defaultConfig.image.tag` and
  `allInOne.image.tag` to `2.2.1`. A default install keeps the broker-backed 2.x, and a dependency
  bump can no longer switch the backend unnoticed.
- 3.x on PostgreSQL is opted into through values only: the two image tags and a restated
  `defaultConfig.additionalEnvVars` with the `POSTGRES_*` settings. The umbrella templates nothing
  of the subchart.
- The backend is named through `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=<backend>`. Micronaut
  merges the system property with the env var, so the chart's own `MICRONAUT_ENVIRONMENTS` (the
  cache) stays the only entry of that name.
- `templates/tm-forum-api-validation.yaml` fails the render for any workload on a 3.x tag (an empty
  tag counts as the dependency's appVersion) that names no backend or sets its own
  `MICRONAUT_ENVIRONMENTS`. Workloads on 2.x are not checked.
- CI runs the `@local` and `@central` integration tests against the PostgreSQL variant as well
  (`tmf-postgres`, `tmf-postgres-central`).

## Consequences

- Default installs and upgrades render the same manifests as before.
- Opting in means restating the whole env list, with `OTEL_SDK_DISABLED` kept at index `[4]`
  because the tracing docs in `values.yaml` address it by index.
- An existing release that switches to PostgreSQL starts with an empty catalogue; moving the data
  is a manual step with the upstream migrator.
- A backend named through a `valueFrom` `JAVA_TOOL_OPTIONS` cannot be seen at render time, so the
  guard refuses it; only a literal value counts.
- The guard hard-codes the dependency's appVersion, which must be bumped together with the
  `tm-forum-api` version in `Chart.yaml`.
- An `apis` entry that sets `repository` without `tag` is not checked, because that is the one case
  where the subchart renders the tag verbatim instead of defaulting it to the appVersion.

## Alternatives considered

- **3.x on Scorpio as the new default.** Keeps the broker, but the inline references break data
  written by 2.x unless it is backfilled, which no default upgrade should require.
- **Template the TMForum env in the umbrella chart** (inject the backend and the `POSTGRES_*`
  entries from a structured value). It templates a subchart's configuration from outside, against
  the rule that the umbrella only overrides subchart values.
- **A second `MICRONAUT_ENVIRONMENTS` entry in `additionalEnvVars`.** Two entries with the same
  merge key are refused by server-side apply (Helm 4, Argo CD `ServerSideApply`), can be collapsed
  or dropped by Helm 3's three-way merge on upgrade, and replace the chart's cache environment, so
  `redis.enabled` silently falls back to `in-memory`.
- **Leave the backend unnamed so 3.x defaults to PostgreSQL.** Needs the chart-rendered NGSI URL
  reset to the application default and every `GENERAL_*` entry dropped, which breaks as soon as a
  values file adds one back, and a defaulted backend is exactly what the application warns about.

## Follow-up

First-class PostgreSQL and backend keys in the upstream `tm-forum-api` chart would remove both the
`JAVA_TOOL_OPTIONS` workaround and the need to restate the env list.

On 3.x a `*Ref` returns the fields its writer sent instead of the target's data. Before the opt-in
is recommended for production, confirm that contract management (>= 3.5.4) and the marketplace
resolve every ref by `id` and never use or follow its `name`, `href` or embedded fields, and add an
integration test to the `tmf-postgres*` scenarios that orders with a forged ref `name`/`href` and
checks that the resulting policy and TIL entry use the real offering.
