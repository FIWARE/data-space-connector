# 0019 - Keep the broker-backed TMForum API as the pinned default, offer 3.x on PostgreSQL as a values-only opt-in

**Status:** Accepted
**Date:** 2026-12-08, revised 2026-12-22
**Applies to:** `FIWARE/data-space-connector`, [tmforum-api](https://github.com/FIWARE/tmforum-api)
**Context doc:** [`../TMFORUM_STORAGE.md`](../TMFORUM_STORAGE.md)

## Context

tmforum-api 2.x stores every TMForum resource in an NGSI-LD broker, which is why the connector
deploys Scorpio. tmforum-api 3.x adds PostgreSQL as a storage backend, next to Scorpio and
Orion-LD, and picks one through Micronaut environments. When none is named it defaults to
PostgreSQL, and it aborts startup when broker settings are present but no broker is named. The
connector sets those broker settings by default (`defaultConfig.ngsiLd.url`, `GENERAL_NGSILD*`).

The `tm-forum-api` chart 0.21.0 is the first with keys of its own for this: `defaultConfig.storageBackend`
(rendered into the `MICRONAUT_ENVIRONMENTS` the chart has always owned, next to the cache
environment from `redis.enabled`) and `defaultConfig.postgresql` (rendered into `POSTGRES_*`, with
the credentials from an existing Secret). Before it, the backend had to be smuggled in through
`JAVA_TOOL_OPTIONS=-Dmicronaut.environments=<backend>` and the database through a restated
`additionalEnvVars` list; this connector asked for the keys instead of shipping that workaround.

3.x on any backend stores references inline instead of filling them in from their target on read,
so data written by 2.x would need a backfill before 3.x serves it correctly.

## Decision

- The chart depends on `tm-forum-api` 0.21.1 but pins `defaultConfig.image.tag` and
  `allInOne.image.tag` to `2.2.1`. A default install keeps the broker-backed 2.x, and a dependency
  bump can no longer switch the image unnoticed.
- The chart names the backend it has always used: `defaultConfig.storageBackend: scorpio`, with
  `defaultConfig.replaceOnUpdate: false` next to it, because naming the broker activates the API's
  profile for it, which would otherwise turn replace-on-update on - wrong for the Scorpio 2.x this
  chart deploys.
- 3.x on PostgreSQL is opted into through values only: the two image tags, `storageBackend:
  postgresql` and `defaultConfig.postgresql`. The umbrella templates nothing of the subchart and
  deploys no database.
- `templates/tm-forum-api-validation.yaml` fails the render for a workload on a 3.x tag (an empty
  tag counts as the dependency's appVersion) whose backend is empty, and for an `additionalEnvVars`
  entry that repeats what the subchart renders from those keys.
- CI runs the `@local` and `@central` integration tests against the PostgreSQL variant as well
  (`tmf-postgres`, `tmf-postgres-central`).

## Consequences

- Default installs keep their image and their data in Scorpio. Two env vars are new in every
  deployment, `MICRONAUT_ENVIRONMENTS=in-memory,scorpio` and `GENERAL_REPLACE_ON_UPDATE=false`,
  both of which keep the behaviour the deployment had.
- Opting in touches no env list: nothing of the storage configuration goes through
  `additionalEnvVars`, so `OTEL_SDK_DISABLED` keeps index `[4]` there, which the tracing docs in
  `values.yaml` address by index, and the OpenTelemetry operator keeps `JAVA_TOOL_OPTIONS` to
  itself.
- An existing release that switches to PostgreSQL starts with an empty catalogue; moving the data
  is a manual step with the upstream migrator.
- The guard hard-codes the dependency's appVersion, which must be bumped together with the
  `tm-forum-api` version in `Chart.yaml`.
- An `apis` entry that sets `repository` without `tag` is not checked, because that is the one case
  where the subchart renders the tag verbatim instead of defaulting it to the appVersion.
- On the PostgreSQL backend the subchart drops the broker's client settings
  (`MICRONAUT_HTTP_SERVICES_NGSI_*`) and the broker health check, while `GENERAL_REPLACE_ON_UPDATE`
  and the two `GENERAL_NGSILD*QUERY*` knobs of this chart still render and are ignored. Keeping the
  values themselves in place is what makes a switch back a one-line
  change.

## Alternatives considered

- **3.x on Scorpio as the new default.** Keeps the broker, but the inline references break data
  written by 2.x unless it is backfilled, which no default upgrade should require.
- **Template the TMForum env in the umbrella chart** (inject the backend and the `POSTGRES_*`
  entries from a structured value). It templates a subchart's configuration from outside, against
  the rule that the umbrella only overrides subchart values. This is what asking for the subchart
  keys avoided.
- **Ship the `JAVA_TOOL_OPTIONS` workaround** that the pre-0.21.0 charts forced. It works, but it
  makes every opt-in restate a thirteen-entry env list, collides with the OpenTelemetry operator's
  use of the same variable, and hides the backend from anyone reading the values.
- **A second `MICRONAUT_ENVIRONMENTS` entry in `additionalEnvVars`.** Two entries with the same
  merge key are refused by server-side apply (Helm 4, Argo CD `ServerSideApply`), can be collapsed
  or dropped by Helm 3's three-way merge on upgrade, and replace the chart's cache environment, so
  `redis.enabled` silently falls back to `in-memory`.
- **Leave the backend unnamed so 3.x defaults to PostgreSQL.** Needs the chart-rendered NGSI URL
  reset to the application default and every `GENERAL_*` entry dropped, which breaks as soon as a
  values file adds one back, and a defaulted backend is exactly what the application warns about.

## Follow-up

On 3.x a `*Ref` returns the fields its writer sent instead of the target's data. Before the opt-in
is recommended for production, confirm that contract management (>= 3.5.4) and the marketplace
resolve every ref by `id` and never use or follow its `name`, `href` or embedded fields, and add an
integration test to the `tmf-postgres*` scenarios that orders with a forged ref `name`/`href` and
checks that the resulting policy and TIL entry use the real offering.
