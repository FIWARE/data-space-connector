# 0037 - Ask PostgreSQL and MongoDB per component, with a shared layout that separates components by role and schema

**Status:** Accepted
**Date:** 2026-11-27
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md)

## Context

US-4.2 (#132) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md) adds PostgreSQL and MongoDB to Stage 4, with the
three modes of [ADR 0036](0036-config-tool-infrastructure-modes.md). In `external` mode the connector reuses a database
server that someone else runs. Each component reads its connection from its own keys: seven PostgreSQL clients (Keycloak,
TIL, verifier, ODRL PAP, Scorpio, IdentityHub, status list server) and two MongoDB clients (BAE charging backend and logic
proxy), in different shapes: a JDBC URL, a port as int or as string, the user name in values or in the Secret. The ticket
asks for the connection per component, never a password, one database per component or one shared database with a schema
and user per component, and an error when Scorpio's PostGIS is not confirmed.

ADR 0036 has one question set per mode and an `ingresses:` table for the TLS Secrets. It has no table of components,
no defaults that depend on another answer, and no rule that reports per row.

## Decision

### 1. A `components:` table and `perComponent:` questions

A dependency gains `components:`, rows of `{id, label, note, features, questions, defaults, fixedDefaults, secretKeys,
purpose, targets}`. A mode gains `perComponent:`, questions expanded once per row into `infra.<dep>.<q>.<row>` (e.g.
`infra.postgres.host.keycloak`), the counterpart of `perIngressQuestion`. A row's `questions` is the subset it asks:
Keycloak and the verifier read the user name from the Secret and omit `user`. A row's `targets` are ordinary targets over
its expanded answers, gated on the mode, so each component's key shape stays bundle data. The shared questions use ids
that cannot nest with the expanded ones (`server`, `serverPort`, `sharedDatabase`), because the nesting check refuses
`host` next to `host.keycloak`.

### 2. Gated defaults and `fixedDefaults`

A per-component question carries an ordered `defaults: [{when: {question, equals}, value}]`. The first entry whose
`when` holds wins; if none does, the row's `defaults[<question>]` applies, then the question's own `default`. The compiled
foundation's `Default`/`DefaultWhen` becomes an ordered list, and existing foundations compile to a one-element list.

- `database.<row>` defaults to `{{ .infra.postgres.sharedDatabase }}` while `layout` is `shared`, otherwise to the row's
  database (`keycloakdb`, `tildb`, `ccsdb`, `papdb`, `ngb`, `ih`, `statuslistdb`, the managed cluster's names).
- `fixedDefaults` lists questions whose gated entries the row skips, so its own default holds in every layout. Scorpio
  and IdentityHub have `fixedDefaults: [database]` (decision 10).
- `host.<row>` and `port.<row>` default to `server` and `serverPort`.
- `user.<row>` defaults to the managed cluster's role names (`til`, `pap`, `ngb`, `ih`, `statuslist`), deliberately not
  the chart's `postgres`, so the defaults already separate the components in `shared`.
- `schema.<row>` (Keycloak only) defaults to `keycloak` while `layout` is `shared` and is not asked otherwise.
- `secret.<row>` defaults to `{{ .target.release }}-<row>-postgres` (`-mongo` for MongoDB).

### 3. Constant defaults on infrastructure questions

A non-choice infrastructure question may have a constant default (`5432`, `keycloakdb`). The mode gates every target of
the question, so the default renders only in the chosen mode. Stage 3 foundations keep the existing refusal.

### 4. Types `port`, `dbName`, `mongoDatabase` and `mongoUser`, and `fn: int`

- `port` is a string answer of 1-65535, so templates and conditions keep working on it.
- `dbName` is a PostgreSQL identifier, `^[A-Za-z_][A-Za-z0-9_]{0,62}$`, compared exactly (quoted PostgreSQL
  roles are case-sensitive).
- MongoDB names follow MongoDB's looser rules, so an existing managed MongoDB with names like `bae-charging` or
  `svc.marketplace` can be entered as is. `mongoDatabase` is at most 63 bytes without control characters, space or any
  of `/ \ . " $ * < > : | ? # %`. `mongoUser` is non-empty, without whitespace, control characters or any of
  `@ : / ? # [ ] %`. The URI delimiters are refused because the logic proxy
  (`biz-ecosystem-logic-proxy:11.20.3`, `server.js`) concatenates user, password and database into its connection URI
  without percent-encoding. The password sits in the user's Secret, so the tool cannot check it; the logic proxy row's
  Secret `purpose` states the same restriction.
- `fn: int` renders one template and writes a YAML integer. It is used where the component's port is an int (TIL,
  verifier, both BAE components; see the table). Ports kept as strings use `tpl`.

### 5. Display-only `features:`

A dependency, a row and a question may name `features`. Stage 4 hides the item while any of them is off, and a hidden
question is not open. Render and rules stay ungated until US-5.3, as for the hosts of
[ADR 0033](0033-config-tool-pinned-hosts.md). MongoDB is `features: [market.local]`; the PostGIS questions are
`features: [data.scorpio]`.

Resolved by [ADR 0044](0044-config-tool-feature-configuration.md) § 4: with a role, render and rules drop a gated item while one of
its features is off.

### 6. The managed cluster's databases and PostGIS

**`bundled` and `cluster`** keep the Zalando `postgresql` CR that the `vc-authentication` subchart renders from
`decentralizedIam.vcAuthentication.managedPostgres.config`. Its chart default declares no role or database for Scorpio
or the status list server. The tool writes what `k3s/provider.yaml` writes, all map keys that merge with the chart's:

- `users.ngb` and `users.statuslist`, owned one-element lists `[createdb]` (a `const` at index 0);
- `databases.ngb: ngb` and `databases.statuslistdb: statuslist`;
- `preparedDatabases.ngb.extensions.postgis: public`;
- `statusListServer.postgresql.auth.existingSecret: statuslist.postgres.credentials.postgresql.acid.zalan.do`, a
  `const`: the CR's `metadata.name` is fixed to `postgres` (`vc-authentication/templates/postgres.yaml`), and the
  operator names a role's Secret `<role>.<cluster>.credentials.postgresql.acid.zalan.do`. Without it the status list
  server connects without a password, because the chart only reads one while `auth.existingSecret` is set. The other
  `auth` defaults (`username: statuslist`, `existingSecretPasswordKey: password`) already match.

IdentityHub already defaults to `ih.postgres.credentials…`. Scorpio stays on the chart's `postgres` superuser Secret, as in
`k3s/provider.yaml`: its `ngb` role only has `createdb`, and it could not create PostGIS in the tenant databases Scorpio
creates (decision 10). These targets are gated on the mode only, so until US-5.3 they are also written while Scorpio or
the status list server is off, leaving an empty, unused database. Resolved by
[ADR 0044](0044-config-tool-feature-configuration.md) § 4 for profiles with a role: those targets now carry
`features: [data.scorpio]` / `[identity.statuslist]`.

Amended by US-5.6 (bundle revision 40), following `k3s/provider.yaml`: the tool no longer writes `users.ngb` or
`databases.ngb`, so no `ngb` role exists. Scorpio's database is the operator's prepared database `ngb`, of which the
tool writes only `preparedDatabases.ngb.extensions.postgis: public`. Scorpio stays on the `postgres` superuser Secret.
Unlike `k3s/provider.yaml`, the tool does not switch Scorpio to `ngb_owner_user` (`defaultUsers: true`), which the k3s
comments call a choice for local and test environments.

**The PostGIS confirmation.** `bundled` installs the operator, whose Spilo image ships PostGIS, so it asks nothing. Every
other mode asks, because the tool cannot see the image (`cluster`, a `docker_image` the tool cannot see) or the server
(`external`). Question ids are unique per dependency, so there are two choice questions (`yes`/`no`, no default,
`features: [data.scorpio]`): `clusterPostgis` under `cluster` and `postgis` under `external`. Two error rules follow, as a
rule's `when` is an AND-list: `postgis-for-scorpio-cluster` (`data.scorpio` on, mode `cluster`, `clusterPostgis`
not `yes`) and `postgis-for-scorpio-external` (same for `external` and `postgis`). This needs `notEquals` in
`RuleWhen`, which holds while the field is unset or resolves to another value. The rule asks for a confirmation rather
than failing outright, which would make Scorpio on a non-bundled database impossible to generate.

### 7. MongoDB for the local marketplace

`mongo-for-local-marketplace` (error) fires while `market.local` is on and `infrastructure.mongo` is unset: the chart's
default (`mongo-operator.enabled: false`, `managedMongo.enabled: false`) leaves the BAE without a store. Load does not
derive the mode (ADR 0036), so a loaded file that runs MongoDB still needs one explicit choice, and the message says so.

`external` does not write `marketplace.generatePasswords: false`. `templates/mongodb.yaml` creates the password Secrets
only inside `if .Values.managedMongo.enabled`, which `external` switches off, so the key has no effect there.

### 8. Secret records

The `perComponent` question of type `secretName` carries a nameless `requirement:`, expanded per row with the row's
`secretKeys` and `purpose`, gated on the mode and on the answer resolving. `requirements.Secrets` lists each Secret
once. The key-name leaves (`passwordKey`, `usernameKey`, `key`, `secretKey`, `existingSecretPasswordKey`) are written
as constants, so the record always names the keys the component reads.

### 9. Trust-anchor bundle

`model/1.3.6` is out of scope. The Operator role follows later.

### 10. The `shared` layout: one role and one schema per component

The DBA creates one role per component and a schema of the same name owned by it (`CREATE SCHEMA <role> AUTHORIZATION
<role>`). PostgreSQL's default `search_path` is `"$user", public`, so each component creates its tables in its own
schema without a schema key. This holds for every component that does not pin its schema. The images were checked:

| Image | Migrations | Pins the schema? |
|---|---|---|
| `keycloak/keycloak:26.7.0` | Liquibase | No; `keycloak.database.schema` sets `KC_DB_SCHEMA` |
| `fiware/trusted-issuers-list:0.10.0` | Liquibase (micronaut), unqualified changelogs | No |
| `fiware/vcverifier:6.31.0` | `CREATE TABLE IF NOT EXISTS`, unqualified; DSN without `search_path` | No |
| `fiware/odrl-pap:1.7.3` | Hibernate `generation=update`, no `@Table(schema=…)` | No |
| `wi_stefan/status-list-server:1.0.1` | sea-orm-migration, unqualified | No |
| `scorpiobroker/all-in-one-runner:java-4.1.10` | Flyway, DDL qualified with `public.` | **Yes** |
| `tractusx/identityhub:0.5.0-rc1` | Flyway, `defaultSchema` from `org.eclipse.tractusx.edc.postgresql.migration.schema`, default `public` | **Yes** |

A component that pins its schema keeps a database of its own on the shared server. Both exceptions take a database
name, so their rows keep `database` with `fixedDefaults: [database]`: Scorpio keeps `ngb` through `DBNAME`, IdentityHub
keeps `ih`. Their `note`, the `layout` help and the README name them, because the DBA creates those databases next to
the shared one. Keycloak alone exposes a schema key, so its row also asks `schema` in `shared`: the tool cannot see the
role in Keycloak's Secret, and the schema separates it anyway. The verifier's role comes from its Secret too. Its `note`
and `purpose` say that in `shared` the Secret's `username` has to be a role of its own (suggested `ccs`).

Each row's `purpose` names the role and the privileges beyond owning its schema or database:

| Row | Role (default) | Needs |
|---|---|---|
| `keycloak` | from Secret (`keycloak`) | owner of schema `keycloak` (`shared`) or of its database |
| `til`, `verifier`, `pap`, `statusList` | `til`, from Secret (`ccs`), `pap`, `statuslist` | owner of its schema (`shared`) or of its database. PostgreSQL 15+ grants `CREATE` on `public` to the database owner only. The PAP alters its tables at startup, so it must own them |
| `scorpio` | `ngb` | own database `ngb`, `CREATEDB` (one `create database` per NGSI-LD tenant), and PostGIS in `template1`, or a superuser role: every migration runs `CREATE EXTENSION IF NOT EXISTS postgis`, and PostGIS is not a trusted extension |
| `identityhub` | `ih` | own database `ih`, as its owner: Flyway creates its tables in `public` |
| `charging`, `logicProxy` (MongoDB) | `charging`, `belp` | `readWrite` on its database |

**Rule `distinct-db-users`** (error) fires while the mode is `external` and `layout` is `shared`, for every pair of
`user.<row>` answers that resolve to the same value, and names both rows. It reuses the `distinct` kind of
[ADR 0033](0033-config-tool-pinned-hosts.md), widened to `dbName` foundations (all matched foundations of one type),
with `when` as a precondition and the message key `value` beside `host`. Until US-5.3 it also compares rows whose
feature is off, which only collide after a manual override. Resolved by
[ADR 0044](0044-config-tool-feature-configuration.md) § 4 for profiles with a role: those targets now carry
`features: [data.scorpio]` / `[identity.statuslist]`.

### 11. Unanswered servers are errors

`external` switches `managedPostgres`/`managedMongo` off, but a component whose host does not render keeps the chart's
in-cluster default (`postgres`, `mongodb-svc`), which then no longer exists.

- **`postgres-host-unresolved`** uses a new precondition kind `componentUnset: {dependency, question}`, with `when` and
  `field` (the mode) as precondition like `valueSet`. It reports one finding per row that asks `question`, has all its
  `features` on, and whose `infra.<dep>.<question>.<row>` does not resolve. A row answer or the `server` default
  resolves it. Message keys: `component`, `field`. A row whose feature is off is hidden by Stage 4, so it must not block
  `generate`.
- **`postgres-shared-database-unset`** fires while the mode is `external`, `layout` is `shared` and `sharedDatabase` is
  unset. Otherwise `database.<row>` would fall back to the row's own name, and the components would silently not share.
- **`mongo-server-unset`** fires while `market.local` is on, the mode is `external` and `server` is unset. Both rows read
  their host from `server`, so a plain `when` rule covers them.

### Verified target paths

Verified against the umbrella `values.yaml` and its subcharts at the versions `Chart.yaml` pins (`keycloak` 0.22.0,
`decentralized-iam` 2.1.30 with `trusted-issuers-list` 0.19.1, `vcverifier` 4.17.1 and `odrl-pap` 2.11.2,
`scorpio-broker-aaio` 0.5.1, `business-api-ecosystem` 1.2.0). Paths below a row start at its prefix.

| Row | Prefix | host | port (fn) | database | user | Secret | Secret keys |
|---|---|---|---|---|---|---|---|
| `keycloak` | `keycloak.database` | `host` | `port`, string: the subchart's schema types it `string` (`tpl`) | `name` | none: with `existingSecret` the subchart reads `KC_DB_USERNAME` from the Secret | `existingSecret`, `secretKeys.{usernameKey: username, passwordKey: password}`; `shared`: `schema` | `username`, `password` |
| `til` | `decentralizedIam.vcAuthentication.trusted-issuers-list.database` | `host` | `port`, int (`int`) | `name` | `username` | `existingSecret.{enabled: true, name, key: password}` | `password` |
| `verifier` | `decentralizedIam.vcAuthentication.vcverifier.deployment.database` | `host` | `port`, int (`int`): the image's `Port int`, written to its YAML config | `name` | none: `existingSecret.usernameKey` sets `VCVERIFIER_DATABASE_USER` | `existingSecret.{name, usernameKey: username, passwordKey: password}` | `username`, `password` |
| `pap` | `decentralizedIam.odrlAuthorization.odrl-pap.database` | in `url`: `jdbc:postgresql://<host>:<port>/<database>` (`tpl`) | in `url` | in `url` | `username` | `existingSecret.{enabled: true, name, key: password}` | `password` |
| `scorpio` | `scorpio` | `db.dbhost` | `additionalEnvVars[name=DBPORT].value`, string (`tpl`) | `additionalEnvVars[name=DBNAME].value` | `db.user` | `db.existingSecret.{enabled: true, name, key: password}` | `password` |
| `identityhub` | `identityhub.postgresql` | `host` | `port`, string (`tpl`) | `database` | `auth.username` | `auth.{existingSecret, existingSecretPasswordKey: password}` | `password` |
| `statusList` | `statusListServer.postgresql` | `host` | `port`, string (`tpl`) | `database` | `auth.username` | `auth.{existingSecret, existingSecretPasswordKey: password}`; `url` stays untouched | `password` |
| `charging` | `marketplace.bizEcosystemChargingBackend` | `db.host` | `db.port`, int (`int`) | `db.database` | `db.user` | `existingSecret`, `db.secretKey: password` | `password` |
| `logicProxy` | `marketplace.bizEcosystemLogicProxy` | `db.host` | `db.port`, int (`int`) | `db.database` | `db.user` | `existingSecret`, `db.secretKey: password` | `password` |

- **Scorpio's port and database:** the subchart has neither key, but the image reads `DBPORT` (default `5432`) and
  `DBNAME` (default `ngb`). The tool writes them as keyed elements of `scorpio.additionalEnvVars` (key `name`), whose
  base is the four `QUARKUS_OTEL_*` entries of the umbrella's `values.yaml`.
- **Switches.** PostgreSQL: `decentralizedIam.vcAuthentication.postgres-operator.enabled` and
  `decentralizedIam.vcAuthentication.managedPostgres.enabled`. MongoDB: `mongo-operator.enabled` and
  `managedMongo.enabled`. `bundled` writes both `true`, `cluster` operator `false` and managed `true` (what
  `k3s/provider.yaml` sets for both), `external` both `false`.
- **Secrets the BAE reads besides the password:** the charging backend reads `smtpPassword`, `paypalClientSecret` and
  `pluginsIdmPassword`, and the logic proxy `oauthClientSecret`, from the same `existingSecret`, but only while SMTP,
  PayPal, plugins or `oauth.clientId` are configured. The umbrella's defaults configure none of them, so the record lists
  `password`.
- **The BAE's `wait-for-mongodb` init container** probes `mongo --host <db.host>` without the port. On a port other than
  `27017` it gives up after `maxRetries × sleepInterval` (5 minutes) and lets the pod start. The MongoDB `serverPort`
  help says so.

## Consequences

- PostgreSQL and MongoDB are bundle data over a small engine extension: per-component expansion, ordered gated
  defaults, two types, `fn: int`, `notEquals`, a wider `distinct` and `componentUnset`.
- No question asks for a password. Each component gets a Secret record with the keys it reads, for US-7.3 and US-8.10.
- In `shared`, Scorpio and IdentityHub still need databases of their own. The DBA has to create them, which the help
  and the README say.
- Until US-5.3 the managed cluster gets Scorpio's and the status list server's databases even when those are off.
  Resolved by [ADR 0044](0044-config-tool-feature-configuration.md) for profiles with a role.
- The chart's `managedPostgres.config.users` still declares `til`, `ccs`, `pap` and `keycloak` while the components
  connect as `postgres`. The tool leaves this as it is, because `bundled`/`cluster` reproduce `k3s/provider.yaml`.

## Alternatives

- **One connection string per dependency.** The components read different key shapes, and a string would carry the
  password.
- **A schema key per component in `shared`.** Only Keycloak has one. The role-owned schema with the default
  `search_path` needs none.
- **Moving IdentityHub to a schema via `org.eclipse.tractusx.edc.postgresql.migration.schema`** (through
  `identityhub.env`). The property was only read from class-file strings, and its runtime stores rely on `search_path`
  while Flyway would use the property. Its own database is the verified path.
- **`db.host` as `host:port` for the BAE.** The subchart has a `db.port` key that it passes as
  `BAE_*_MONGO_PORT`, and a combined host would break it.
- **Switching Scorpio to the `ngb` role in `bundled`/`cluster`.** It cannot create PostGIS in its tenant databases.
- **An unconditional PostGIS error outside `bundled`.** Scorpio on a reused server could never be generated.
