# TMForum API storage backend

The TMForum API (`tm-forum-api` subchart) holds the product catalogue, offerings, orders and the
other TMForum resources that contract management and the marketplace work on. It can store them in
two places:

| | tmforum-api 2.x (default) | tmforum-api 3.x on PostgreSQL (opt-in) |
|---|---|---|
| Storage | NGSI-LD broker (Scorpio, `defaultConfig.ngsiLd.url`) | a PostgreSQL database, schema `tmforum` |
| Image tag | `2.2.1`, pinned in the chart's `values.yaml` | `3.1.2` |
| Backend selection | `defaultConfig.storageBackend: scorpio`, the chart's default | `defaultConfig.storageBackend: postgresql` |
| Connection | `defaultConfig.ngsiLd.url` | `defaultConfig.postgresql` |
| Schema management | none | Flyway, at startup |

The default stays the broker-backed 2.x. The chart depends on `tm-forum-api` 0.21.1, whose
appVersion is 3.1.2, but pins both image tags to `2.2.1`, so a default install renders the same
image as earlier 10.x releases. Running 3.x is a values-only opt-in; the reasons are in
[ADR 0019](./adr/0019-tmforum-postgres-opt-in.md).

<details>
<summary><strong>Table of Contents</strong></summary>

- [Values for PostgreSQL](#values-for-postgresql)
  - [The database](#the-database)
  - [What the backend does to the rest of the values](#what-the-backend-does-to-the-rest-of-the-values)
  - [What must not go into additionalEnvVars](#what-must-not-go-into-additionalenvvars)
  - [With OpenTelemetry auto-instrumentation](#with-opentelemetry-auto-instrumentation)
  - [One database for all APIs](#one-database-for-all-apis)
- [Render-time guard](#render-time-guard)
- [Differences from 2.x](#differences-from-2x)
- [Moving existing data](#moving-existing-data)
- [Local deployment and CI](#local-deployment-and-ci)

</details>

## Values for PostgreSQL

Set both image tags to a 3.x release, name the backend and point it at a database. Every setting
is a value of the subchart; nothing goes into `additionalEnvVars`.

```yaml
tm-forum-api:
  allInOne:
    image:
      tag: "3.1.2"
  defaultConfig:
    image:
      tag: "3.1.2"
    storageBackend: postgresql
    postgresql:
      host: "<POSTGRES_HOST>"
      port: 5432
      database: tmforum
      # the password, and the user because userKey is set, are read from this Secret
      existingSecret: "<POSTGRES_CREDENTIALS_SECRET>"
      userKey: username
      passwordKey: password
```

Both tags are set because the subchart uses `allInOne.image.tag` for the all-in-one Deployment
(`allInOne.enabled: true`, as in the k3s files) and `defaultConfig.image.tag` for the per-API
Deployments (the default). An API with its own `apis[].repository` uses its own `apis[].tag`. An
API can also take its own `apis[].storageBackend` and `apis[].postgresql`, which are merged over
`defaultConfig`, so one API can sit on a different backend or a different database.

The subchart renders one `POSTGRES_*` variable per key that is set and leaves the application's
default in place for the others: `POSTGRES_HOST` (`localhost`), `POSTGRES_PORT` (`5432`),
`POSTGRES_DB` (`tmforum`), `POSTGRES_USER` (`tmforum`), `POSTGRES_PASSWORD` (`tmforum`). The pool
is `postgresql.pool.initialSize`, `.maxSize`, `.maxAcquireTime` and `.maxCreateConnectionTime`,
the statement timeout `postgresql.statementTimeout` (milliseconds), and `postgresql.outboxLease`
is how long one instance may hold a batch of the notification outbox before another claims the
same rows again (app default `10m`, enough for about 224 hubs per event at the default client
timeouts). Without `existingSecret` no password is rendered at all, and `userKey` requires it.

On PostgreSQL the readiness check is a `SELECT 1`; neither a broker nor `defaultConfig.contextUrl`
is used. If Scorpio only backed the TMForum API, which is the case in a central marketplace with no
NGSI-LD data service, disable it with `scorpio.enabled: false`. Keep Scorpio when it also serves
your data service, as on a provider.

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
With the cluster named `postgres`, as in the k3s files, `postgresql.host` is `postgres` and
`postgresql.existingSecret` is `tmforum.postgres.credentials.postgresql.acid.zalan.do`, whose keys
are `username` and `password`.

**With an external database**, create a database and a user that owns it (or holds `CREATE` on
it), store the credentials in a Secret, name it in `postgresql.existingSecret` with the keys it
uses, and point `postgresql.host`/`.port` at the server.

### What the backend does to the rest of the values

`storageBackend` is rendered into `MICRONAUT_ENVIRONMENTS` next to the cache environment the
subchart picks from `tm-forum-api.redis.enabled` (`redis`, otherwise `in-memory`), deduplicated and
in that order. 3.x selects its storage that way, which is why the backend has to be named at all:
with no environment naming one it falls back to PostgreSQL and aborts on the broker settings this
chart sets. `defaultConfig.environments` is appended after it for any further Micronaut
environment, and naming a second backend there fails the render.

The broker values stay in place on the PostgreSQL backend, and most of what they render does not.
The subchart drops the broker's client settings - `MICRONAUT_HTTP_SERVICES_NGSI_URL`, `_PATH` and
`_READ_TIMEOUT`, rendered from `defaultConfig.ngsiLd` - and the broker health check, which would
otherwise probe a broker the API does not use. What still renders is `GENERAL_REPLACE_ON_UPDATE`
from `defaultConfig.replaceOnUpdate` and the two `GENERAL_NGSILD*QUERY*` knobs; the application
lists them at startup as ignored and carries on. Clearing them is optional, and leaving the values
in place keeps a switch back to the broker a one-line change.

### What must not go into additionalEnvVars

Everything the backend needs is a value of the subchart, and `additionalEnvVars` is appended after
what the subchart renders. An entry that repeats one of those variables is a duplicate env name:
server-side apply (Helm 4's default, Argo CD `ServerSideApply`, `kubectl apply --server-side`)
refuses the Deployment, Helm 3's three-way merge can collapse or drop one of them on upgrade, and
if it is applied, which of the two wins is undefined. The [render-time guard](#render-time-guard)
refuses `MICRONAUT_ENVIRONMENTS`, `GENERAL_REPLACE_ON_UPDATE`, a `JAVA_TOOL_OPTIONS` that names a
Micronaut environment, and on the PostgreSQL backend `POSTGRES_*` and `TMFORUM_OUTBOX_*`.

Values written for chart 0.19.x or 0.20.x move as follows:

| Before | Now |
|---|---|
| `JAVA_TOOL_OPTIONS: -Dmicronaut.environments=postgresql` | `defaultConfig.storageBackend: postgresql` |
| `defaultConfig.environments: [scorpio]` | `defaultConfig.storageBackend: scorpio` |
| `POSTGRES_HOST`, `POSTGRES_PORT`, `POSTGRES_DB` entries | `defaultConfig.postgresql.host`, `.port`, `.database` |
| `POSTGRES_USER`/`POSTGRES_PASSWORD` from a `secretKeyRef` | `defaultConfig.postgresql.existingSecret` with `userKey`/`passwordKey` |

`additionalEnvVars` is a list, so a values file that sets it replaces the chart's list whole: the
remaining entries (`API_EXTENSION_ENABLED`, the `GENERAL_NGSILD*` and the nine `OTEL_*`) have to be
restated. `OTEL_SDK_DISABLED` is at index `[4]` there, which the `tm-forum-api.tracing` comment in
`values.yaml` relies on (`--set tm-forum-api.defaultConfig.additionalEnvVars[4].value=false`). Add
further entries at the end, never in front. On PostgreSQL there is now no reason to touch the list
at all.

### With OpenTelemetry auto-instrumentation

The OpenTelemetry Operator injects its Java agent through `JAVA_TOOL_OPTIONS`, which nothing of the
storage configuration occupies any more, so the two no longer meet. If you follow the
[observability guide](./deployment-integration/observability/README.md#interaction-with-static-otel-env-vars)
and drop the static `OTEL_*` entries from `additionalEnvVars`, keep `API_EXTENSION_ENABLED`;
`--set ...additionalEnvVars[4]` then no longer points at `OTEL_SDK_DISABLED`, and you don't need
it, because the operator configures tracing. The `tm-forum-api` list of `k3s/monitoring.yaml`
restates the chart's 2.x list and can be used on any backend: it carries no storage settings.

### One database for all APIs

With `allInOne.enabled: false` (the default) the subchart deploys one Deployment per API, and
every one of them takes `defaultConfig.postgresql`, so they all point at the same database and
schema unless an `apis[]` entry overrides it. Each runs the same Flyway migrations at startup: they ship in the shared
`storage-postgresql` module, and Flyway serialises concurrent runs with a Postgres advisory lock.
One database serves all APIs; there is no per-API database to provision.

## Render-time guard

`templates/tm-forum-api-validation.yaml` fails the render instead of letting a pod crash-loop or an
upgrade break on a duplicate env name. It refuses two things.

**A 3.x workload with no backend named.** 3.x falls back to PostgreSQL when no Micronaut
environment names a backend, and then aborts startup on the broker settings the chart sets by
default (`ngsiLd.url`, `GENERAL_NGSILD*`). The chart's `defaultConfig.storageBackend` is `scorpio`,
so this only happens to values that clear it. The guard resolves every workload the way the
subchart does: the all-in-one with `allInOne.image.tag`, otherwise every entry of `apis` with its
own `tag` (when it sets `repository`) or `defaultConfig.image.tag`, and its own `storageBackend`
or the default one. An empty `allInOne.image.tag` or `defaultConfig.image.tag` counts as the
appVersion of the dependency, so clearing the pin (`image.tag: ""`) means 3.x. An entry of `apis`
that sets `repository` without `tag` is not checked: the subchart renders that tag verbatim
(`<repository>/<image>:`), so there is no version to judge. Only workloads on a 3.x semver tag are
checked for a backend; 2.x and tags such as `latest` are not.

**An env list that sets what the subchart renders.** This one is checked on every tag, because the
duplicate breaks the same way on 2.x.

| Error | Cause | Fix |
|---|---|---|
| `... must not set MICRONAUT_ENVIRONMENTS (set tm-forum-api.defaultConfig.storageBackend instead)` | the env list has its own `MICRONAUT_ENVIRONMENTS` | name the backend in `storageBackend`, further environments in `defaultConfig.environments` |
| `... must not set GENERAL_REPLACE_ON_UPDATE (set tm-forum-api.defaultConfig.replaceOnUpdate instead)` | the env list has its own `GENERAL_REPLACE_ON_UPDATE` | move the value to `defaultConfig.replaceOnUpdate` |
| `... must not set JAVA_TOOL_OPTIONS-Dmicronaut.environments= (set tm-forum-api.defaultConfig.storageBackend instead)` | a `JAVA_TOOL_OPTIONS` entry names a Micronaut environment, the mechanism before the subchart had a key for it | move the backend to `storageBackend`; other JVM flags in `JAVA_TOOL_OPTIONS` are fine |
| `... must not set POSTGRES_* / TMFORUM_OUTBOX_* (set tm-forum-api.defaultConfig.postgresql instead)` | the env list carries database settings while the backend is `postgresql` | move them to `defaultConfig.postgresql` |
| `... defaults to PostgreSQL and aborts on the broker settings unless a backend is named` | a 3.x workload whose `storageBackend` is empty | set `storageBackend`, or pin the tag back to `2.2.1` |

The message names the API (`tm-forum-api.apis "<name>"`) or `tm-forum-api.allInOne` and the values
key to fix. Only a literal `value` of `JAVA_TOOL_OPTIONS` is inspected; an entry that uses
`valueFrom` cannot be read at render time.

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
- **Duplicate hub registrations get `409`.** 3.x refuses a second registration with the same
  callback and query; a client that re-registers after a restart must treat it as registered.
- **`/callback` is broker-only.** It receives the broker's NGSI-LD notifications and has no role
  on PostgreSQL, where events come from the outbox.

## Moving existing data

Switching an existing release from 2.x to 3.x on PostgreSQL starts with an empty catalogue: the
chart does not migrate the entities from the broker. To keep them, follow the runbook of the
`tmforum-postgresql-migrator` in the upstream [tmforum-api](https://github.com/FIWARE/tmforum-api)
repository before pointing clients at the new backend.

## Local deployment and CI

Two Maven profiles deploy the local data space with tmforum-api 3.1.2 on the operator-managed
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
