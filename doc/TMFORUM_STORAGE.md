# TMForum API storage backend

The TMForum API (`tm-forum-api` subchart) holds the product catalogue, offerings, orders and the
other TMForum resources that contract management and the marketplace work on. It can store them in
two places:

| | tmforum-api 2.x (default) | tmforum-api 3.x on PostgreSQL (opt-in) |
|---|---|---|
| Storage | NGSI-LD broker (Scorpio, `defaultConfig.ngsiLd.url`) | a PostgreSQL database, schema `tmforum` |
| Image tag | `2.2.1`, pinned in the chart's `values.yaml` | `3.0.1` |
| Backend selection | none, 2.x only knows the broker | `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=postgresql` |
| Schema management | none | Flyway, at startup |

The default stays the broker-backed 2.x. The chart depends on `tm-forum-api` 0.19.7, whose
appVersion is 3.0.1, but pins both image tags to `2.2.1`, so a default install renders exactly
what earlier 10.x releases rendered. Running 3.x is a values-only opt-in; the reasons are in
[ADR 0019](./adr/0019-tmforum-postgres-opt-in.md).

<details>
<summary><strong>Table of Contents</strong></summary>

- [Values for PostgreSQL](#values-for-postgresql)
  - [The database](#the-database)
  - [Why the whole list is restated](#why-the-whole-list-is-restated)
  - [Why the backend goes into JAVA_TOOL_OPTIONS](#why-the-backend-goes-into-java_tool_options)
  - [With OpenTelemetry auto-instrumentation](#with-opentelemetry-auto-instrumentation)
  - [One database for all APIs](#one-database-for-all-apis)
- [Render-time guard](#render-time-guard)
- [Differences from 2.x](#differences-from-2x)
- [Moving existing data](#moving-existing-data)
- [Local deployment and CI](#local-deployment-and-ci)

</details>

## Values for PostgreSQL

Set both image tags to a 3.x release and replace `defaultConfig.additionalEnvVars` with a list
that names the backend and the database. The chart's `values.yaml` carries the same list as a
commented example below `tm-forum-api.defaultConfig.additionalEnvVars`.

```yaml
tm-forum-api:
  allInOne:
    image:
      tag: "3.0.1"
  defaultConfig:
    image:
      tag: "3.0.1"
    additionalEnvVars:
      - name: API_EXTENSION_ENABLED                 # [0]
        value: "true"
      - name: JAVA_TOOL_OPTIONS                     # [1] names the backend
        value: "-Dmicronaut.environments=postgresql"
      - name: POSTGRES_HOST                         # [2]
        value: "<POSTGRES_HOST>"
      - name: POSTGRES_PORT                         # [3]
        value: "5432"
      - name: OTEL_SDK_DISABLED                     # [4] must stay at [4]
        value: "true"
      - name: OTEL_SERVICE_NAME
        value: "tm-forum-api"
      - name: OTEL_EXPORTER_OTLP_ENDPOINT
        value: ""
      - name: OTEL_EXPORTER_OTLP_PROTOCOL
        value: "grpc"
      - name: OTEL_TRACES_SAMPLER
        value: "parentbased_traceidratio"
      - name: OTEL_TRACES_SAMPLER_ARG
        value: "1.0"
      - name: OTEL_PROPAGATORS
        value: "tracecontext,baggage"
      - name: OTEL_METRICS_EXPORTER
        value: "none"
      - name: OTEL_LOGS_EXPORTER
        value: "none"
      - name: POSTGRES_DB
        value: "tmforum"
      - name: POSTGRES_USER
        valueFrom:
          secretKeyRef:
            name: "<POSTGRES_CREDENTIALS_SECRET>"
            key: username
      - name: POSTGRES_PASSWORD
        valueFrom:
          secretKeyRef:
            name: "<POSTGRES_CREDENTIALS_SECRET>"
            key: password
```

Both tags are set because the subchart uses `allInOne.image.tag` for the all-in-one Deployment
(`allInOne.enabled: true`, as in the k3s files) and `defaultConfig.image.tag` for the per-API
Deployments (the default). An API with its own `apis[].repository` uses its own `apis[].tag`, and
an API with its own `apis[].additionalEnvVars` uses that list instead of the default one: it must
carry the same entries.

The remaining settings and their defaults in the application are `POSTGRES_HOST` (`localhost`),
`POSTGRES_PORT` (`5432`), `POSTGRES_DB` (`tmforum`), `POSTGRES_USER` (`tmforum`),
`POSTGRES_PASSWORD` (`tmforum`), and for the pool `POSTGRES_POOL_INITIAL_SIZE`,
`POSTGRES_POOL_MAX_SIZE` and `POSTGRES_STATEMENT_TIMEOUT`. On PostgreSQL the readiness check is a
`SELECT 1`; neither a broker nor `defaultConfig.contextUrl` is used. The chart still renders the
broker URL from `defaultConfig.ngsiLd.url`; with the backend named explicitly, 3.x only logs a
warning about it. If Scorpio only backed the TMForum API, which is the case in a central
marketplace with no NGSI-LD data service, disable it with `scorpio.enabled: false`. The broker URL
the chart still renders then points nowhere, which 3.x on PostgreSQL ignores apart from the
warning. Keep Scorpio when it also serves your data service, as on a provider.

### The database

3.x writes into the fixed schema `tmforum` and creates it with Flyway when it starts. The
configured user must therefore be allowed to create a schema in the database; the owner of the
database can.

**With the Postgres operator** the chart already deploys (the Zalando cluster under
`decentralizedIam.vcAuthentication.managedPostgres`), add a user and a database it owns. Helm
merges maps, so an overlay only needs the new keys:

```yaml
decentralizedIam:
  vcAuthentication:
    managedPostgres:
      config:
        users:
          tmforum: []
        databases:
          tmforum: tmforum
```

The operator creates the database on every sync, also on an existing cluster, and the Secret
`tmforum.<cluster>.credentials.postgresql.acid.zalan.do` with the keys `username` and `password`.
With the cluster named `postgres`, as in the k3s files, `POSTGRES_HOST` is `postgres` and
`<POSTGRES_CREDENTIALS_SECRET>` is `tmforum.postgres.credentials.postgresql.acid.zalan.do`.

**With an external database**, create a database and a user that owns it (or holds `CREATE` on
it), store the credentials in a Secret with the keys `username` and `password`, and point
`POSTGRES_HOST`/`POSTGRES_PORT` at the server.

### Why the whole list is restated

`additionalEnvVars` is a list, and Helm replaces lists instead of merging them: a values file that
sets it replaces the chart's default list whole. The Postgres list therefore restates every entry
the default list has, minus the broker-only `GENERAL_NGSILDORQUERYVALUE`,
`GENERAL_NGSILDORQUERYKEY` and `GENERAL_ENCLOSEQUERY`. Their slots 1-3 are reused for
`JAVA_TOOL_OPTIONS`, `POSTGRES_HOST` and `POSTGRES_PORT`, so `OTEL_SDK_DISABLED` stays at index
`[4]`. The `tm-forum-api.tracing` comment in `values.yaml` enables tracing with
`--set tm-forum-api.defaultConfig.additionalEnvVars[4].value=false`, which must keep working. Add
further entries at the end, never in front.

### Why the backend goes into JAVA_TOOL_OPTIONS

3.x selects its backend (`postgresql`, `scorpio` or `orion-ld`) and its cache (`in-memory` or
`redis`) through Micronaut environments. The subchart always renders `MICRONAUT_ENVIRONMENTS`
itself, with the cache only: `redis` when `tm-forum-api.redis.enabled` is set, otherwise
`in-memory`. No subchart key changes it.

A second `MICRONAUT_ENVIRONMENTS` entry in `additionalEnvVars` does not work:

- two env entries with the same name share a merge key, so server-side apply (Helm 4's default,
  Argo CD `ServerSideApply`, `kubectl apply --server-side`) refuses the Deployment;
- Helm 3's three-way merge can collapse or drop one of them on `helm upgrade`;
- if it is applied, it replaces the chart's value, so `redis.enabled: true` silently falls back to
  `in-memory`.

Micronaut also reads the system property `micronaut.environments` and merges it with the env var,
and the 3.x image is a plain JVM image that honours `JAVA_TOOL_OPTIONS`. So
`JAVA_TOOL_OPTIONS=-Dmicronaut.environments=postgresql` names the backend without a duplicate entry,
and the cache keeps following `tm-forum-api.redis.enabled` unchanged. Put any other JVM flags you
need into the same value, separated by spaces. The container log shows
`Picked up JAVA_TOOL_OPTIONS` and `postgresql is selected as storage backend`.

### With OpenTelemetry auto-instrumentation

The OpenTelemetry Operator adds its Java agent to an existing `JAVA_TOOL_OPTIONS` value, so the
backend flag and the agent coexist. Keep `JAVA_TOOL_OPTIONS` a literal `value`: the operator does
not inject into a `valueFrom` entry, and the guard does not accept one. If you follow the
[observability guide](./deployment-integration/observability/README.md#interaction-with-static-otel-env-vars)
and drop the static `OTEL_*` entries, keep `API_EXTENSION_ENABLED`, `JAVA_TOOL_OPTIONS` and all
`POSTGRES_*` entries. `--set ...additionalEnvVars[4]` then no longer points at
`OTEL_SDK_DISABLED`, and you don't need it, because the operator configures tracing. Do not copy
the `tm-forum-api` list of `k3s/monitoring.yaml` onto a 3.x tag: it restates the 2.x list, so it
drops `JAVA_TOOL_OPTIONS` and `POSTGRES_*` and the guard refuses it.

### One database for all APIs

With `allInOne.enabled: false` (the default) the subchart deploys one Deployment per API, and
every one of them gets the same `additionalEnvVars`, so they all point at the same database and
schema. Each runs the same Flyway migrations at startup: they ship in the shared
`storage-postgresql` module, and Flyway serialises concurrent runs with a Postgres advisory lock.
One database serves all APIs; there is no per-API database to provision.

## Render-time guard

`templates/tm-forum-api-validation.yaml` fails the render instead of letting a 3.x pod crash-loop.
3.x defaults to PostgreSQL when no backend is named and then aborts startup on the broker settings
the chart sets by default (`ngsiLd.url`, `GENERAL_NGSILD*`). The guard resolves every workload the
subchart renders the way the subchart does: the all-in-one with `allInOne.image.tag`, otherwise
every entry of `apis` with its own `tag` (when it sets `repository`) or `defaultConfig.image.tag`,
and its own `additionalEnvVars` or the default list. An empty `allInOne.image.tag` or
`defaultConfig.image.tag` counts as the appVersion of the dependency, so clearing the pin
(`image.tag: ""`) means 3.x. An entry of `apis` that sets `repository` without `tag` is not
checked: the subchart renders that tag verbatim (`<repository>/<image>:`), so there is no version
to judge -- such an entry needs its own `tag`. Only workloads on a 3.x semver tag are checked;
2.x and tags such as `latest` are not.

| Error | Cause | Fix |
|---|---|---|
| `... must not set MICRONAUT_ENVIRONMENTS in <list>, the subchart already renders it` | the env list of a 3.x workload has its own `MICRONAUT_ENVIRONMENTS` | remove it and put the backend into `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=<backend>`, e.g. `MICRONAUT_ENVIRONMENTS=postgresql` becomes `JAVA_TOOL_OPTIONS=-Dmicronaut.environments=postgresql` |
| `... defaults to PostgreSQL and aborts on the broker settings unless a backend is named` | a 3.x workload has no `JAVA_TOOL_OPTIONS` naming `postgresql`, `scorpio` or `orion-ld` | add the entry to the list the message names, or pin the tag back to `2.2.1` |

The message names the API (`tm-forum-api.apis "<name>"`) or `tm-forum-api.allInOne` and the list
it checked. Only a literal `value` of `JAVA_TOOL_OPTIONS` is inspected: an entry that uses
`valueFrom` cannot be read at render time and does not count as naming a backend.

One render reports every env list it objects to, so several wrong per-API `additionalEnvVars` can
be fixed in one go. The lists are reported, not the workloads: all APIs share
`defaultConfig.additionalEnvVars`, and one mistake there is one message, not fourteen. When more
than one list is wrong, the first line counts them and names them, and the details follow one per
line underneath.

## Differences from 2.x

3.x on PostgreSQL keeps the entity id format (`urn:ngsi-ld:<type>:<uuid>`) and the event hub
(`POST /hub`, delivered from an outbox, at least once). Clients should expect these differences:

- **References are stored inline.** A `*Ref` is stored as sent and no longer filled in from the
  referenced entity when it is read. Everything in it except the `id` (`name`, `href`, embedded
  attributes) is therefore whatever the writer sent, including a consumer creating a
  `productOrder` through the marketplace route. Readers that act on stored entities (contract
  management, the marketplace UI, policies that inspect TMF data) must load the target by `id` and
  must not trust or follow the other fields of a ref. Whether contract management does so has not
  been verified yet; see the follow-up in [ADR 0019](./adr/0019-tmforum-postgres-opt-in.md#follow-up).
- **Versioned references are checked.** A `*Ref` that carries a `version` must name the current
  version of its target.
- **Duplicate hub registrations get `409`.** 3.0.1 refuses a second registration with the same
  callback and query; a client that re-registers after a restart must treat it as registered.
- **`/callback` is broker-only.** It receives the broker's NGSI-LD notifications and has no role
  on PostgreSQL, where events come from the outbox.

## Moving existing data

Switching an existing release from 2.x to 3.x on PostgreSQL starts with an empty catalogue: the
chart does not migrate the entities from the broker. To keep them, follow the runbook of the
`tmforum-postgresql-migrator` in the upstream [tmforum-api](https://github.com/FIWARE/tmforum-api)
repository before pointing clients at the new backend.

## Local deployment and CI

Two Maven profiles deploy the local data space with tmforum-api 3.0.1 on the operator-managed
cluster `postgres` (see [Local Deployment](./deployment-integration/local-deployment/LOCAL.md)):

- `tmf-postgres` runs the provider's TMForum API on PostgreSQL
  ([k3s/tmf-postgres.yaml](https://github.com/FIWARE/data-space-connector/blob/main/k3s/tmf-postgres.yaml));
  the consumer keeps its defaults. Deploy with `mvn clean deploy -Plocal,tmf-postgres`; run the
  local tests with `mvn clean integration-test -Ptest,tmf-postgres,local-test`.
- `tmf-postgres-central` does the same for both the provider and the consumer's central
  marketplace
  (the same file, plus
  [k3s/tmf-postgres-consumer.yaml](https://github.com/FIWARE/data-space-connector/blob/main/k3s/tmf-postgres-consumer.yaml)
  on the consumer, where Scorpio only backed the TMForum API and is disabled). Deploy with
  `mvn clean deploy -Plocal,tmf-postgres-central`; run the central tests with
  `mvn clean integration-test -Ptest,tmf-postgres-central,central-test`. It sets the same properties as `central` and
  `tmf-postgres`, so do not combine it with either.

CI runs both as the `tmf-postgres` and `tmf-postgres-central` scenarios, rendered and applied as
well as installed as Helm releases.
