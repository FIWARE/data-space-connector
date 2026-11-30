# Implementation Plan: [E4 Infrastructure] US-4.2 — Reuse an existing database (PostgreSQL per component, MongoDB)

## Overview
Add PostgreSQL and MongoDB to Stage 4 as `infrastructure:` dependencies with the three modes US-4.1 shipped
(ADR 0026). `external` asks host, port, database, user and the name of an existing Secret **per component**, never a
password. A per-dependency `components:` table and `perComponent:` questions make this possible. The other engine
changes are small: gated defaults, two types, `fn: int`, `notEquals`, a `distinct` rule widened to user names, and a
`componentUnset` rule kind. The rest is bundle data:
- the two layouts: one database per component, or a shared one with a role and a schema per component;
- the managed cluster's Scorpio and status list databases with PostGIS in `bundled`/`cluster`;
- the PostGIS statement and rule for every mode that is not `bundled` (`cluster` and `external`), the
  unanswered-server rules for `external`, and the MongoDB rule for the local marketplace;
- one Secret requirement per component that lists the keys the component reads.

## Ground truth (verified on `config-tool` @ 7340838)

All paths start at the root of the `data-space-connector` chart. The line numbers refer to its `values.yaml`.

| Component (row id) | External-mode keys | Secret keys the component reads |
|---|---|---|
| Keycloak (`keycloak`) | `keycloak.database.{host,port(string),name,existingSecret,schema}`, `keycloak.database.secretKeys.{usernameKey,passwordKey}` (L476-488; `port` and `schema` verified in subchart `cloudpirates/keycloak` 0.22.0, where `schema` sets `KC_DB_SCHEMA`). No user key: with `existingSecret` set, the subchart reads `KC_DB_USERNAME` from the Secret, and `database.username` only fills the Secret the subchart generates when `existingSecret` is empty | `username`, `password` |
| TIL (`til`) | `decentralizedIam.vcAuthentication.trusted-issuers-list.database.{host,port(int),name,username}`, `.existingSecret.{enabled,name,key}` (L76-91) | `password` |
| Verifier (`verifier`) | `decentralizedIam.vcAuthentication.vcverifier.deployment.database.{host,name}`, `.existingSecret.{name,usernameKey,passwordKey}` (L118-124); no user key. Verified in Step 1: `.port` is an int (the image's `Port int`, written to its YAML config) | `username`, `password` |
| ODRL PAP (`pap`) | `decentralizedIam.odrlAuthorization.odrl-pap.database.url` (`jdbc:postgresql://<host>:<port>/<db>`), `.username`, `.existingSecret.{enabled,name,key}` (L246-253) | `password` |
| Scorpio (`scorpio`) | `scorpio.db.{dbhost,user}`, `scorpio.db.existingSecret.{enabled,name,key}` (L304-310). Verified: subchart `scorpio-broker-aaio` 0.5.1 has no port or database key, but the image the umbrella runs (`scorpiobroker/all-in-one-runner:java-4.1.10`, Quarkus) reads `DBPORT` (default `5432`) and `DBNAME` (default `ngb`). The tool sets both as keyed elements of `scorpio.additionalEnvVars` (key `name`, L355-369, base: the four `QUARKUS_OTEL_*` entries), with string values | `password` |
| IdentityHub (`identityhub`) | `identityhub.postgresql.{host,port(string),database}`, `.auth.{username,existingSecret,existingSecretPasswordKey}` (L3493-3506). Verified in Step 1: the image pins schema `public` (Flyway `defaultSchema`) | `password` |
| Status list (`statusList`) | `statusListServer.postgresql.{host,port(string),database}`, `.auth.{username,existingSecret,existingSecretPasswordKey}` (L1647-1668); `url` stays untouched | `password` |
| BAE charging (`charging`) | `marketplace.bizEcosystemChargingBackend.existingSecret`, `.db.{host,database,user,secretKey}` (L2205-2241). Verified in Step 1: the subchart has `.db.port` (int, default `27017`) | `password` |
| BAE logic proxy (`logicProxy`) | `marketplace.bizEcosystemLogicProxy.existingSecret`, `.db.{host,port(int),database,user,secretKey}` (L2293-2303) | `password` |

- **PostgreSQL switches:**
  - `decentralizedIam.vcAuthentication.postgres-operator.enabled`. The umbrella chart has no top-level `postgres-operator` key, and the umbrella values do not set this one, so the subchart default applies.
  - `decentralizedIam.vcAuthentication.managedPostgres.enabled`, `true` by default (L34).
  - `k3s/provider.yaml` sets operator `false` and managed `true`. That is the **`cluster`** mode.
- **MongoDB switches:**
  - `mongo-operator.enabled`, `false` by default (L2126).
  - `managedMongo.enabled`, `false` by default (L2131).
  - `k3s/provider.yaml` sets operator `false` and managed `true`. That is the **`cluster`** mode.
  - An unset Mongo mode therefore leaves the BAE without a store. That is what *none* means in the rule.
- **Mongo `external`** follows `doc/deployment-integration/roles/provider/LOCAL_MARKETPLACE.md#using-an-existing-mongodb`, which also sets `marketplace.generatePasswords: false`.
- **The managed cluster's databases:** `bundled` and `cluster` keep the Zalando CR that this chart renders from
  `decentralizedIam.vcAuthentication.managedPostgres.config`.
  - Its default (L36-63) declares users and databases for TIL (`tildb`), verifier (`ccsdb`), PAP (`papdb`), Keycloak
    (`keycloakdb`), IdentityHub (`ih`) and the issuer. It has none for Scorpio and none for the status list server.
  - `k3s/provider.yaml` L20-31 adds `users.{ngb,statuslist}: [createdb]`, `databases.{ngb: ngb, statuslistdb: statuslist}`
    and `preparedDatabases.ngb.extensions.postgis: public`. `provider/README.md` L116 documents this as the way Scorpio
    gets PostGIS.
  - So in these two modes the tool writes these keys itself (decision 6). They are map keys and merge with the chart's maps.
- **PostGIS:**
  - In `bundled`/`cluster` the tool renders the PostGIS extension through `preparedDatabases` (see above). That only
    requests the extension, and creating it fails if the operator's image lacks PostGIS.
  - `PREREQUISITES.md#databases` states that an existing PostgreSQL needs PostGIS in Scorpio's database. The ticket
    asks for the statement and an error rule whenever PostgreSQL is **not `bundled`**, so `cluster` (an operator that
    someone else installed, with a `docker_image` the tool cannot see) asks as well as `external`.
- **Question ids** are unique per dependency across all its modes (`checkQuestionID` with the dependency-wide `seen`
  map in `compileInfrastructure`), so `cluster` and `external` cannot share one `postgis` question.
- **Unanswered server:** `external` switches `managedPostgres`/`managedMongo` off, but a component whose `host` target
  does not render keeps the chart's in-cluster default (`postgres`, `mongodb-svc`), which no longer exists. The bundle
  already guards this kind of gap with an error rule (`acme-email-for-prod-issuer`: mode plus `unset`).
- **Shared database:** the chart's external defaults use the user `postgres` for every component. With one database and
  equal users, every component writes into `public`, so the Flyway/Liquibase history tables and the EDC tables of the
  IdentityHub and the status list server collide. Of the components, only Keycloak exposes a schema key
  (`database.schema`, verified in Step 1).
- **Scorpio pins `public` and creates databases** (verified in the `java-4.1.10` image):
  - Its Flyway migrations qualify their DDL with `public.` (e.g. `CREATE TABLE public.subscriptions`,
    `ALTER TABLE public.entity`), so a schema per role cannot separate it. It needs a database of its own in every
    layout.
  - `ClientManager` runs `create database "…"` once per NGSI-LD tenant, so its role needs `CREATEDB`.
  - Each migration runs `CREATE EXTENSION IF NOT EXISTS postgis`. A tenant database is a copy of `template1`, and
    PostGIS is not a trusted extension. So either PostGIS already exists in `template1`, or Scorpio's role must be a
    superuser. This is why `k3s/provider.yaml` keeps Scorpio on the `postgres` superuser: `preparedDatabases` prepares
    `ngb` only.
- **Subchart keys to verify:** the subcharts are not vendored. To read them, run
  `helm dependency build` into a copy under `/tmp`, never into the repo. Step 1 verifies the keys marked "has to be
  verified" above and puts the final table into the ADR.

## Design decisions (recorded in ADR 0027, Step 1)

1. **The `components:` table on a dependency and `perComponent:` questions on a mode.** They are the per-dependency
   counterpart of `ingresses:` / `perIngressQuestion`.
   - **Row fields:** `{id, label, note, features, questions, defaults, fixedDefaults, secretKeys, purpose, targets}`.
   - **Expansion:** each `perComponent` question expands per row as `infra.<dep>.<q>.<row>`, for example
     `infra.postgres.host.keycloak`.
   - **`questions`** is the subset of per-component questions the row asks. Keycloak and the verifier read the user
     name from the Secret (`usernameKey`), so both omit `user`. Their Secret requirement lists `username`.
   - **`targets`** are ordinary targets over the row's expanded answers, gated on the mode like every other mode target.
     This keeps the different key shapes (a JDBC URL, an int or string port, Secret key names) as data.
   - **Shared ids:** the shared questions use ids that cannot nest with the expanded ones (`server`, `serverPort`,
   `sharedDatabase`). The existing nesting check refuses `host` next to `host.keycloak`.
2. **Gated defaults.** A per-component question carries an ordered `defaults: [{when: {question, equals}, value}]`.
   The first entry whose `when` holds wins. If none holds, the row's `defaults[<question id>]` applies, and after that
   the question's own `default`. This is how the layout drives the defaults:
   - `database.<row>` defaults to `{{ .infra.postgres.sharedDatabase }}` while `layout` is `shared`, and otherwise to
     the row's database (the chart's name: `keycloakdb`, `tildb`, `ccsdb`, `papdb`, `ngb`, `ih`, `statuslistdb`).
   - **`fixedDefaults`** lists question ids whose gated defaults the row skips, so the row's own default applies in
     every layout. Scorpio and IdentityHub have `fixedDefaults: [database]` and keep `ngb`/`ih` in `shared` (decision 10).
   - `host.<row>` and `port.<row>` default to `server` and `serverPort`.
   - `user.<row>` defaults to the row's role, named as in the managed cluster: `til`, `pap`, `ngb` (Scorpio), `ih`
     (IdentityHub), `statuslist`. These defaults differ deliberately from the chart's `postgres`, so that the shared
     layout keeps the components apart (decision 10). Keycloak (`keycloak`) and the verifier (`ccs`) take their role
     from the Secret, and the row's `purpose` names the suggested role.
   - `schema.<row>` (Keycloak only, decision 10) defaults to `keycloak` while `layout` is `shared`, and is not asked otherwise.
   - `secret.<row>` defaults to `{{ .target.release }}-<row>-postgres`.

   The compiled foundation's single `Default`/`DefaultWhen` becomes an ordered list. The existing foundations compile to
   a one-element list, so their behaviour does not change.
3. **Constant defaults on infrastructure questions.** A non-choice infrastructure question may have a constant default
   (`5432`, `keycloakdb`). The mode gates every target of the question, so a constant default never renders unless the
   user chose that mode. Stage 3 foundations keep the existing refusal.
4. **New types and a new fn.**
   - `port`: a string answer of 1–65535, so templates and conditions keep working.
   - `dbName`: a PostgreSQL/MongoDB identifier, `^[A-Za-z_][A-Za-z0-9_]{0,62}$`.
   - `fn: int` renders one template and writes it as a YAML integer. It is used wherever the chart's default port is
     an int (TIL, verifier, both BAE components; verified in Step 1). Ports kept as strings (Keycloak, whose subchart
     schema types it `string`, Scorpio's `DBPORT`, IdentityHub, status list) use `tpl`.
5. **Display-only `features:`** on a dependency, a row and a question. This mirrors US-3.4: Stage 4 hides the item
   while any of its features is off, and a hidden question is not open. Render and rules stay ungated until US-5.3.
   Two uses:
   - MongoDB is `features: [market.local]`.
   - The PostGIS questions (`clusterPostgis`, `postgis`) are `features: [data.scorpio]`.
6. **PostGIS and the managed cluster's databases.**
   - **`bundled` and `cluster`:** the tool renders the CR that the operator reconciles, so it creates the databases
     and requests the extension itself. It writes, under `decentralizedIam.vcAuthentication.managedPostgres.config`,
     `users.ngb` and `users.statuslist` (owned one-element lists `[createdb]`, a `const` under index 0, because the chart
     declares neither list), `databases.ngb: ngb`, `databases.statuslistdb: statuslist` and
     `preparedDatabases.ngb.extensions.postgis: public`, exactly as `k3s/provider.yaml` does.
   - **Credentials in `bundled`/`cluster`:** creating the `statuslist` role is not enough. The status list server only
     reads a password when `statusListServer.postgresql.auth.existingSecret` is set (chart default `""`,
     `status-list-server-deployment.yaml` L50/L62), so it would connect as `statuslist` with an empty password. The tool
     therefore also writes `statusListServer.postgresql.auth.existingSecret` as the operator's Secret for that role,
     `statuslist.postgres.credentials.postgresql.acid.zalan.do`, as `k3s/provider.yaml` L1798-1806 does. It is a `const`:
     Step 1 verified that the managed cluster's name is fixed to `postgres`. The other `auth` leaves already
     match by default (`username: statuslist`, `existingSecretPasswordKey: password`). IdentityHub already defaults to
     `ih.postgres.credentials…`. Scorpio stays on the chart's `postgres` superuser Secret, as `k3s/provider.yaml` does.
     It cannot switch to the `ngb` role: that role only has `createdb`, so it could not create PostGIS in the tenant
     databases Scorpio creates (see ground truth). The ADR records this.
   - These targets are gated on the mode only. Until US-5.3 gates render by feature, they are also written while Scorpio or the status list server
     is off, which leaves an empty, unused database. That is harmless, and the ADR names US-5.3 as the story that
     removes it.
   - **The PostGIS confirmation follows the ticket: every mode that is not `bundled` asks.** In `bundled` this
     release installs the operator, whose image (Spilo) ships PostGIS, so there is nothing to confirm.
     - **`cluster`:** a choice question `clusterPostgis` (`yes`/`no`, no default, `features: [data.scorpio]`). Its help
       says that the tool requests the extension in the managed cluster, and that the cluster's operator image must
       ship PostGIS for that to work (Spilo does; a custom `docker_image` may not). Its own id, because question ids are
       unique per dependency.
     - **`external`:** a choice question `postgis` (`yes`/`no`, no default, `features: [data.scorpio]`). The help states
       the requirement at the point of entry, and so does the Scorpio row's `note`.
   - Two error rules, one per mode, because a rule's `when` is an AND-list and the two modes read different
     questions:
     - `postgis-for-scorpio-cluster` fires while `data.scorpio` is on, the mode is `cluster`, and `clusterPostgis` is
       not `yes`;
     - `postgis-for-scorpio-external` fires while `data.scorpio` is on, the mode is `external`, and `postgis` is not
       `yes`. The extension belongs in Scorpio's own database (`database.scorpio`, `ngb` by default) in both layouts,
       and in `template1` for the tenant databases, unless Scorpio's role is a superuser. The `postgis` help and
       the Scorpio row's `note` say so.
   - This needs `notEquals` in `RuleWhen`: the condition holds while the field is unset or resolves to another value.
   - A confirmation is required, because an unconditional error would make Scorpio on a non-bundled database
     impossible to generate.
7. **MongoDB rule.** `mongo-for-local-marketplace` (error) fires while `market.local` is on and
   `infrastructure.mongo` is unset. Load does not derive the mode (ADR 0026), so a loaded file that runs MongoDB still
   needs one explicit choice. The message says so.
8. **Secret records.** The `perComponent` question of type `secretName` carries a nameless `requirement:`, as
   `perIngressQuestion` does. It expands per row with the row's `secretKeys` and `purpose`, gated on the mode and on the
   answer resolving. `requirements.Secrets` already merges the rows and lists each Secret once, which is what US-7.3 and
   US-8.10 consume. The tool's own key-name leaves (`passwordKey`, `usernameKey`, `key`, `secretKey`) are written as
   constants, so the record always matches what the component reads.
9. **Trust-anchor bundle (`model/1.3.6`) is out of scope.** The Operator role follows later.
10. **Separation in the `shared` layout: one role and one schema per component.** The ticket asks for "one shared
    database with a schema/user per component".
    - **Mechanism:** each component connects with a role of its own. The user's DBA creates, for each role, a schema
      of the same name that the role owns (`CREATE SCHEMA <role> AUTHORIZATION <role>`). PostgreSQL's default
      `search_path` is `"$user", public`, so each component creates its tables in its own schema, without a schema
      key in the chart. The `layout` help and the README state this, including the DBA statement.
    - **Exceptions get a database of their own.** The mechanism only holds for a component that does not pin its
      schema: no `public.`-qualified DDL, no `currentSchema` in its JDBC URL, no Flyway/Liquibase `schemas` or
      `defaultSchema`. Scorpio and IdentityHub pin `public` (verified in Step 1; the other five images do not):
      - If the component takes a database name, the row keeps `database` with `fixedDefaults: [database]`, so it keeps
        its own default in `shared`. Scorpio keeps `ngb` through `DBNAME`, IdentityHub keeps `ih`.
      - If it takes none, the row omits `database`, and its `purpose` names the fixed database.
      - The row's `note` says that it needs its own database on the shared server. The `layout` help and the README
        name every exception, because the DBA creates that database next to the shared one.
    - **Privileges:** a row's `purpose` names the role and every privilege the component needs beyond owning its
      schema or database. For Scorpio that is `CREATEDB`, plus PostGIS in `template1` or a superuser role (see ground
      truth). Step 1 records the others.
    - **Defaults:** the per-row user defaults of decision 2 are distinct, so the default answers already separate the
      components.
    - **Keycloak** also exposes `database.schema`. In `shared` the row asks `schema` (default `keycloak`), so Keycloak
      is separated even though the tool cannot see the role in its Secret. Step 1 checks the other components for a
      schema key. A row that has one asks `schema` the same way, and the ADR lists them.
    - **Verifier:** the tool cannot see its role, which comes from the Secret. Its `note` and its Secret `purpose` say
      that in `shared` the Secret's `username` has to be a role of its own (suggested: `ccs`).
    - **Rule `distinct-db-users`** (error, stage `infrastructure`): fires while the mode is `external` and `layout` is
      `shared`, for every pair of `user.<row>` answers that resolve to the same value. It reuses the `distinct` kind,
      widened in Step 2 in three ways:
      - it accepts `dbName` foundations, besides `hostname`. All matched foundations have one type, and `dbName`
        compares exactly, because PostgreSQL role names are case-sensitive once quoted;
      - it takes `when` as a precondition;
      - its message gains the key `value`, beside `host`.
      Until US-5.3, the rule also compares the rows of components whose feature is off. Such a collision is only
      possible after a manual override, and the message names both rows.
11. **An unanswered server in `external` is an error.** It mirrors `acme-email-for-prod-issuer`.
    - **PostgreSQL, rule `postgres-host-unresolved`** (error, stage `infrastructure`). It fires once per component row
      whose `host.<row>` does not resolve while the mode is `external`. A row answer resolves it, and so does the
      `server` default. So an explicit host on every shown row passes without `server`, and an unanswered `server`
      with no row host fails. The finding names the row.
    - **New precondition kind `componentUnset: {dependency, question}`**, with `when` and `field` (the mode) as its
      precondition, like `valueSet`. It reports one finding for each row of the dependency's `components:` that asks
      `question`, has all of its `features` on, and has an expanded answer `infra.<dep>.<question>.<row>` that does
      not resolve. Message keys: `component` (row label), `field`. Skipping a row whose feature is off matches
      decision 5: Stage 4 hides that row, and a hidden field must not block `generate`. A plain `when` rule cannot do
      this without one copy per row.
    - **Shared database, rule `postgres-shared-database-unset`** (error). It fires while the mode is `external`,
      `layout` is `shared`, and `sharedDatabase` is unset. Without it, decision 2's gated default for
      `database.<row>` would fall through to the row's own database name, and the components would silently not share
      a database. Rows with `fixedDefaults: [database]` are meant to keep their own database, so the rule does not
      concern them.
    - **MongoDB, rule `mongo-server-unset`** (error, a plain `when` rule). It fires while `market.local` is on, the
      mode is `external`, and `server` is unset. Both rows read `db.host` from `server`, so one condition covers them.

## Steps

### Step 1: ADR 0027 and the verified key table
Write `doc/adr/0027-config-tool-databases.md` (status Proposed) covering decisions 1–11 above, and add it to the index
in `doc/adr/README.md`. Build the dependencies into `/tmp` (`cp -r charts/data-space-connector /tmp/dsc &&
helm dependency build /tmp/dsc`) and read the subcharts' values and templates for:
- the Keycloak keys, already verified while fixing the plan review (`cloudpirates/keycloak` 0.22.0: `database.port`
  is a string the template `toString`s, `database.schema` sets `KC_DB_SCHEMA`, and with `existingSecret` the user name
  comes from the Secret); record them;
- the Scorpio findings, already verified while fixing the plan review (chart 0.5.1 and the image
  `all-in-one-runner:java-4.1.10`): `DBPORT`/`DBNAME` through `additionalEnvVars`, `public.`-qualified migrations,
  one `create database` per tenant, and `CREATE EXTENSION IF NOT EXISTS postgis` in every migration; record them;
- the verifier's `database.port`;
- a schema key in the TIL, verifier, PAP, IdentityHub and status list server charts (decision 10);
- whether the image of each of those five pins its schema: `public.`-qualified DDL in its migrations, `currentSchema`
  in its JDBC URL, or Flyway/Liquibase `schemas`/`defaultSchema` (read the config files in the image, as was done for
  Scorpio). Each one that does becomes an exception under decision 10, and the ADR lists it;
- the privileges each component's role needs beyond owning its schema or database (for example `CREATEDB`), for the
  rows' `purpose`;
- whether the BAE `db.host` accepts `host:port`, and if not, the port key;
- whether `templates/mongodb.yaml`'s generated passwords are gated on `managedMongo.enabled`;
- the managed cluster's name in the Zalando CR (fixed `postgres`, or derived), which fixes the operator Secret names
  `<role>.<cluster>.credentials.postgresql.acid.zalan.do` used in decision 6.

Put the final per-component key table, with the int-or-string type of each port, into the ADR. Where a key does not
exist, the row omits that question and the ADR says why. A missing database key follows decision 10's fallback, so the
component keeps its own database in both layouts. No code changes.
**Acceptance:**
- The ADR states every target path the later steps write, and each path is verified against the chart.
- `.github/scripts/check-links.sh` passes on the new file, or at least every relative link resolves.

### Step 2: Model — `components:` and `perComponent:`, gated defaults, types, `fn: int`, `notEquals`
In `config-tool/internal/model`:
- **`infrastructure.go`:**
  - Add `Dependency.Components []Component`, `Dependency.Features`, `Mode.PerComponent []Question` and `Question.Defaults []GatedDefault`.
  - `Component` has the fields `{ID, Label, Note, Features, Questions, Defaults map[string]string, FixedDefaults, SecretKeys,
    Purpose, Targets}`.
  - Add `Question.Features` and a nameless `Question.Requirement` (for `perComponent` questions only).
  - Add `compileComponents`, which expands each question per row (`InfraComponentQuestionID(dep, q, row)`). It reuses
    the per-ingress id and nesting checks.
  - The row targets compile through `compileInfraTarget` with the mode condition.
  - The validations refuse:
    - an unknown question in a row's `questions`;
    - a `defaults` key that is no per-component question of the row;
    - a `fixedDefaults` entry that the row does not ask, that has no gated `defaults`, or that has no row default;
    - `perComponent` questions without `components`;
    - a row target reading an answer that is not its own row's, its dependency's or a reserved one.
- **`foundations.go`:**
  - Replace `CompiledFoundation.Default`/`DefaultWhen` with an ordered `Defaults` list (keep the accessors that callers
    use) and update `DefaultRefs`/`defaultGate`.
  - Allow a constant default for non-choice questions compiled from `infrastructure:`.
  - Add the types `port` and `dbName` with their patterns as named constants, and `IsString` true for both.
  - Add `fn: int`.
- **`checkrules.go`:**
  - Add `RuleWhen.NotEquals` (exactly one of `equals`/`notEquals`/`unset`/`set`, and values validated like `equals`).
  - Widen `distinct` (decision 10): `checkDistinct` accepts `hostname` or `dbName` foundations, all of one type; a
    `distinct` rule may carry `when` as its precondition; `distinctKeys` gains `value`. Check that
    `checkRuleFoundation` accepts the synthetic infrastructure foundations shown in stage `infrastructure`.
  - Add the precondition kind `componentUnset: {dependency, question}` (decision 11). It needs `when` and `field`. It
    refuses an unknown dependency, a dependency without `components:`, and a `question` that is no `perComponent`
    question of it. Its message keys are `component` and `field`.
- **`requirements.go`:** expand the per-component requirement (row `SecretKeys`, row `Purpose`, gated on the mode and
  on the answer).

Tests are table-driven and use fixture bundles under `internal/model/testdata/`. They cover:
- the expansion ids;
- each refusal above, with the error naming the item;
- gated-default order, and a `fixedDefaults` row skipping the gated entries;
- a constant default allowed on an infra question but refused on a Stage 3 foundation;
- the `port` and `dbName` patterns;
- that `notEquals` compiles;
- a `distinct` rule over `dbName` foundations with a `when` compiles, and one that mixes `hostname` and `dbName` is
  refused;
- a `componentUnset` rule compiles, and each of its refusals names the rule.

`Bundle.CompiledFoundations()` contains the expanded ids, and `b.Foundations` stays unchanged. The pin test from
ADR 0026 still passes. The bundle data is untouched and the revision stays the same.
**Acceptance:** `go test ./internal/model/...` and `make lint` are green.

### Step 3: Render, check and requirements engine support
- **`internal/render`:**
  - Derive defaults from the ordered list: the first entry whose condition holds and whose refs resolve. A row's
    `fixedDefaults` compile its expanded question without the gated entries.
  - Implement `fn: int`. It errors at render time when the result is not an integer, so a bundle bug surfaces in tests.
  - Make sure topological order includes the refs of all gated defaults.
- **`internal/check`:**
  - Evaluate `notEquals`. It holds when the field is unset, or when its value is not a string or not equal to the
    given value.
  - Evaluate a `distinct` rule's `when` before comparing. Compare `dbName` values exactly, and hostnames as today.
  - Evaluate `componentUnset`: while its precondition holds, one finding per row that asks the question, has all its
    features on, and whose expanded answer is absent from the resolved answers.
- **`internal/requirements`:** list the per-component Secret rows.
- **`internal/profile`:** validation accepts the expanded `infrastructure.<dep>.<q>.<row>` answers (check
  `Bundle.InfraFieldAnswer`, which splits at the first dot).

Tests are table-driven over a fixture bundle with one dependency, two rows and a layout question. They cover:
- the layout switching the derived `database.<row>`, except on a row with `fixedDefaults: [database]`;
- a given row answer overriding every default;
- `int` against `tpl` port output types;
- a requirement appearing only in its mode and only while the Secret answer resolves;
- `notEquals` holding for unset, other and equal values;
- `distinct` over `dbName` firing only while its `when` holds;
- `componentUnset` firing for an unresolved row, not for a row resolved by a row answer or by a default, not for a
  row whose feature is off, and not while its precondition fails.

**Acceptance:** `go test ./...` and `make lint` are green, and the existing render, provider and certManager tests
are unchanged and passing.

### Step 4: PostgreSQL in the bundle, with PostGIS
Append dependency `postgres` to `infrastructure:` in `config-tool/model/10.16.0/bundle.yaml` and bump `revision`.
Update the header comment block to document `components`, `perComponent`, `defaults`, `features`, the new types,
`fn: int`, `notEquals` and `componentUnset`.
- **The dependency:** title `PostgreSQL`, `clusterWide: true`, doc `PREREQUISITES.md#databases`.
- **`bundled`:** `development: true`, with `productionDoc: doc/deployment-integration/roles/provider/README.md#databases`,
  plus `warning` and `doc` `PREREQUISITES.md#installing-the-operators-once`. Targets: operator `true`, managed `true`,
  the managed cluster's Scorpio and status list entries with PostGIS, and the status list server's
  `auth.existingSecret` for the operator's `statuslist` Secret (decision 6).
- **`cluster`:** operator `false`, managed `true`, and the same managed-cluster entries and status list Secret.
  Question: `clusterPostgis` (choice `yes`/`no`, no default, `features: [data.scorpio]`), with decision 6's help.
- **`external`:** operator `false`, managed `false`.
  - Questions: `layout` (choice `perComponent` | `shared`, default `perComponent`; the help states decision 10's
    role-and-schema mechanism and names Scorpio and IdentityHub as the exceptions that need their own database), `server` (hostname), `serverPort`
    (port, default `5432`), `sharedDatabase` (dbName, `when: {question: layout, equals: shared}`) and `postgis`
    (choice `yes`/`no`, no default, `features: [data.scorpio]`).
  - `perComponent`: `host`, `port`, `database`, `user` (dbName), `schema` (dbName, `when: {question: layout, equals:
    shared}`) and `secret`. `secret` is of type `secretName` and carries `requirement: {kind: secret}`. Only rows with a
    schema key (Keycloak only, per Step 1) list `schema`. Keycloak and the verifier do not list `user`.
- **`components`:** the 7 rows of the ground-truth table, with each row's `features` (Keycloak `identity.issuer`, TIL
  and verifier `access.verification`, PAP `access.policies`, Scorpio `data.scorpio`, IdentityHub `dsp.edc`, status list
  `identity.statuslist`), its `defaults`, `secretKeys`, `purpose` and targets, exactly as verified in Step 1. The
  verifier row gets a `note` that states the role it needs in `shared`.
  - **Scorpio row:** `fixedDefaults: [database]` (default `ngb`). Targets: `scorpio.db.{dbhost,user}`,
    `scorpio.db.existingSecret.{enabled,name,key}`, and keyed elements `DBNAME` and `DBPORT` (both `tpl`, string values)
    of `scorpio.additionalEnvVars`. Add that list to `lists:` with key `name` and the four `QUARKUS_OTEL_*` entries of
    `values.yaml` as `base`, which the existing base pin test then checks. Its `note` says that Scorpio needs a database
    of its own in both layouts, with PostGIS in it, and its `purpose` names `CREATEDB`, plus PostGIS in `template1`
    or a superuser role (decision 10).
  - **IdentityHub row:** `fixedDefaults: [database]` (default `ih`). Its `note` says that it needs a database of its
    own in both layouts, and its `purpose` that the role owns that database (Flyway creates its tables in `public`).
  - **Other rows' `purpose`:** the per-row privileges table of ADR 0027.
- **Rules:** `postgis-for-scorpio-cluster` and `postgis-for-scorpio-external` (decision 6), `distinct-db-users`
  (decision 10), `postgres-host-unresolved` (`componentUnset: {dependency: postgres, question: host}`) and
  `postgres-shared-database-unset` (decision 11), all with stage `infrastructure` and doc `PREREQUISITES.md#databases`.
- **Provider profile:** add `postgres: {mode: cluster}` to `internal/render/testdata/provider.dscprofile.yaml` and bump its
  `revision`. Assert that the rendered switches and the managed cluster's `users.{ngb,statuslist}`,
  `databases.{ngb,statuslistdb}`, `preparedDatabases.ngb.extensions.postgis` and
  `statusListServer.postgresql.auth.existingSecret` equal `k3s/provider.yaml`'s. These leaves become owned, so drop any
  exclusion row in `internal/render/provider_test.go` that covered them. Add new rows only if
  `checkKeySet` reports new carriers (`volume.storageClass` stays unowned).
- **Tests:**
  - `internal/render/postgres_test.go`, table-driven over mode × layout. Each mode renders exactly its declared keys
    (the switch values, the managed-cluster entries and the status list `auth.existingSecret` for `bundled`/`cluster`;
    for `external`, every row's paths with the derived values, Keycloak's `database.schema` in `shared` only, and
    Scorpio's `DBNAME` and IdentityHub's `database` staying `ngb`/`ih` in `shared` while the other rows take `sharedDatabase`) and
    writes none of the other modes' keys. An unset mode writes nothing.
  - `internal/check/postgres_test.go`:
    - the failure the PostGIS rules were written for: Scorpio on, `cluster` with `clusterPostgis` unset or `no`, and
      `external` with `postgis` unset or `no`, each give an error that blocks generate. The `yes` cases, Scorpio
      off, and `bundled` give no finding;
    - `postgres-host-unresolved`: `external` with `server` unset and no row hosts gives one error per shown row,
      naming it. `server` set, an explicit host on every shown row without `server`, a hidden row (feature off)
      without a host, `bundled` and `cluster` give no finding;
    - `postgres-shared-database-unset`: `external`, `shared`, `sharedDatabase` unset gives an error; `perComponent`
      or a set `sharedDatabase` gives none;
    - `distinct-db-users`: `shared` with two rows overridden to the same user gives an error naming both rows. The
      defaults, and the same override in `perComponent`, give no finding.
  - `internal/requirements`: the 7 Secrets with their keys in `external`, and none in `bundled` or `cluster`.

**Acceptance:** `go test ./...` and `make lint` are green.

### Step 5: MongoDB in the bundle, with the local-marketplace rule
Append dependency `mongo` (title `MongoDB`, `clusterWide: true`, `features: [market.local]`, doc
`doc/deployment-integration/roles/provider/LOCAL_MARKETPLACE.md#mongodb`) and bump `revision`.
- **`bundled`:** `mongo-operator.enabled: true`, `managedMongo.enabled: true`, with `development`, `productionDoc`
  (`LOCAL_MARKETPLACE.md#using-an-existing-mongodb`), `warning` and `doc`.
- **`cluster`:** operator `false`, managed `true`.
- **`external`:** operator `false`, managed `false`. Not `marketplace.generatePasswords`: Step 1 found the generated
  Secrets gated on `managedMongo.enabled`, so the key has no effect here.
  - Questions: `server` (hostname) and `serverPort` (port, default `27017`).
  - `perComponent`: `database`, `user` and `secret` (with a requirement).
  - Rows `charging` (`charging_db`/`charging`) and `logicProxy` (`belp_db`/`belp`), with targets per Step 1. That is
    `db.host` from `server`, `db.port` from `serverPort` (`fn: int`), `existingSecret`, and `db.secretKey: password`.
    The `serverPort` help says that the BAE's `wait-for-mongodb` init container ignores the port (ADR 0027).
- **Rules:** `mongo-for-local-marketplace` (decision 7) and `mongo-server-unset` (decision 11).
- **Provider profile:** add `mongo: {mode: cluster}` and assert the switches against `k3s/provider.yaml`.
- **Tests:**
  - `internal/render/mongo_test.go`, mode-table as in Step 4.
  - `internal/check/mongo_test.go`:
    - `market.local` on with an unset mode gives an error. A set mode, or `market.local` off, gives no finding.
    - `mongo-server-unset`: `external` with `server` unset gives an error that blocks generate. A set `server`,
      `bundled`, `cluster`, or `market.local` off give no finding.
  - Requirements: 2 Secrets with key `password` in `external` only.

**Acceptance:** `go test ./...` and `make lint` are green.

### Step 6: API and Stage 4 UI — layout, per-component table, PostGIS at the point of entry
- **`internal/server/infrastructure.go`:**
  - `GET /api/infrastructure` returns `features` per dependency, row and question.
  - For a `perComponent` question it returns one entry per row it applies to, carrying `component: {id, label, note,
    features}`, alongside the existing `ingress`.
  - It still never returns synthetic foundations. Extend `infrastructure_test.go`.
- **UI:**
  - **`ui/src/api/infrastructure.ts`:** the new fields.
  - **`ui/src/stages/Infrastructure.tsx` + `infrastructureText.ts`:**
    - Hide a dependency, row or question whose features are off (MongoDB without `market.local`), and do not count it
      as open.
    - Show the shared questions first, then a per-component table: one row per component, with columns host, port,
      database, user and Secret. A derived value shows as derived, and the user can override it.
    - Show the row `note` inline. For Scorpio, the PostGIS statement sits next to the fields where the database is entered.
    - Show the PostGIS question with its help directly under the `cluster` mode (`clusterPostgis`) and under the
      `external` mode (`postgis`).
    - Show the `schema` column only in the `shared` layout, and only for the rows that ask it.
    - Show the rule findings of stage `infrastructure` on the card, as the certManager findings already appear.
  - All text is bundle data or UI copy, and no field asks for a password.
- **Tests:**
  - `Infrastructure.test.tsx`:
    - the layout switch changes the displayed database defaults;
    - the Scorpio note and the PostGIS question are visible when `data.scorpio` is on, and hidden when it is off;
    - `cluster` and `external` each show their PostGIS question when `data.scorpio` is on, and `bundled` shows none;
    - MongoDB is hidden without `market.local`;
    - a per-component override reaches the profile under `infrastructure.postgres.answers["host.keycloak"]`.
  - API client tests.

**Acceptance:** `make ui`, `npm test`, `go test ./...` and `make lint` are green.

### Step 7: No-credential test, documentation, AGENTS.md
- **`internal/render/credentials_test.go`:** one test, table-driven over `postgres` and `mongo`.
  - Every question of every mode, its `perComponent` questions included, has a type in {`hostname`, `port`, `dbName`,
    `secretName`, `choice`}.
  - A profile with distinct sentinel values in `external` is rendered and saved with `profile.Write`. Every rendered
    leaf under the dependencies' target paths must be one of the sentinels, a value derived from them (the JDBC URL,
    `host:port`), or a declared constant (`true`/`false`, the Secret key names).
  - No other string reaches the profile bytes or the values. Assert in particular that no key ending in `password`
    receives a value. `existingSecret*Key`, `key` and `secretKey` hold only key names.
- **Docs:**
  - `config-tool/README.md`: Stage 4 now covers PostgreSQL and MongoDB, the layouts, PostGIS, the rules and the Secret
    records.
  - `doc/config-tool/FEATURE_MODEL.md#integration-modes`: the MongoDB row becomes host/port plus database, user and
    Secret per BAE component, instead of a connection string.
  - Set ADR 0027 to Accepted.
- **Root `AGENTS.md`:** mark US-4.2 shipped in one dense line.
  Step agents must not edit `AGENTS.md`, so this goes to a plan-mode agent through `[plan-update]`. Replace the
  US-4.2 bullet with:
  ```
  - US-4.2 (#132, shipped, ADR 0027): `postgres`/`mongo` deps; a dependency's `components:` rows plus a mode's
    `perComponent:` questions expand to `infra.<dep>.<q>.<row>` (gated `defaults`, `fixedDefaults`, display-only
    `features`). `external` asks host, port, database, user and an existing Secret per component, never a password
    (`internal/render/credentials_test.go`). Layout `perComponent`/`shared` (a role and schema each; Scorpio and
    IdentityHub keep their own databases). PostGIS is confirmed outside `bundled`; rule kinds `notEquals`, `componentUnset`.
  ```

**Acceptance:**
- `make test` (`go test ./...` and `npm test`) and `make lint` are green.
- `.github/scripts/check-links.sh` passes, or every new relative link resolves.
