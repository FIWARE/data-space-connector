# Implementation Plan: [E4 Infrastructure] US-4.2 — Reuse an existing database (PostgreSQL per component, MongoDB)

## Overview
Add PostgreSQL and MongoDB to Stage 4 as `infrastructure:` dependencies with the three modes US-4.1 shipped
(ADR 0026). `external` asks host, port, database, user and the name of an existing Secret **per component**, never a
password. A per-dependency `components:` table and `perComponent:` questions make this possible, and they are the only
engine extension. The rest is bundle data: the two layouts (one database per component or a shared one), the PostGIS
statement and rule, the MongoDB rule for the local marketplace, and one Secret requirement per component that lists
the keys the component reads.

## Ground truth (verified on `config-tool` @ 7340838)

All paths start at the root of the `data-space-connector` chart. The line numbers refer to its `values.yaml`.

| Component (row id) | External-mode keys | Secret keys the component reads |
|---|---|---|
| Keycloak (`keycloak`) | `keycloak.database.{host,name,username,existingSecret}`, `keycloak.database.secretKeys.{usernameKey,passwordKey}` (L476-488); the port key is in the subchart and has to be verified | `username`, `password` (the user name is read from the Secret) |
| TIL (`til`) | `decentralizedIam.vcAuthentication.trusted-issuers-list.database.{host,port(int),name,username}`, `.existingSecret.{enabled,name,key}` (L76-91) | `password` |
| Verifier (`verifier`) | `decentralizedIam.vcAuthentication.vcverifier.deployment.database.{host,name}`, `.existingSecret.{name,usernameKey,passwordKey}` (L118-124); no user key, and the port key has to be verified in the subchart | `username`, `password` |
| ODRL PAP (`pap`) | `decentralizedIam.odrlAuthorization.odrl-pap.database.url` (`jdbc:postgresql://<host>:<port>/<db>`), `.username`, `.existingSecret.{enabled,name,key}` (L246-253) | `password` |
| Scorpio (`scorpio`) | `scorpio.db.{dbhost,user}`, `scorpio.db.existingSecret.{enabled,name,key}` (L304-310); the port and database-name keys have to be verified in subchart `scorpio-broker-aaio` 0.5.1 | `password` |
| IdentityHub (`identityhub`) | `identityhub.postgresql.{host,port(string),database}`, `.auth.{username,existingSecret,existingSecretPasswordKey}` (L3493-3506) | `password` |
| Status list (`statusList`) | `statusListServer.postgresql.{host,port(string),database}`, `.auth.{username,existingSecret,existingSecretPasswordKey}` (L1647-1668); `url` stays untouched | `password` |
| BAE charging (`charging`) | `marketplace.bizEcosystemChargingBackend.existingSecret`, `.db.{host,database,user,secretKey}` (L2205-2241); no port key, so it has to be verified whether `host` takes `host:port` | `password` |
| BAE logic proxy (`logicProxy`) | `marketplace.bizEcosystemLogicProxy.existingSecret`, `.db.{host,database,user,secretKey}` (L2293-2303) | `password` |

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
- **PostGIS:**
  - The chart default `managedPostgres` prepares no PostGIS database. The k3s files add `preparedDatabases.ngb.extensions.postgis`.
  - `PREREQUISITES.md#databases` states that an existing PostgreSQL needs PostGIS in Scorpio's database.
- **Subchart keys to verify:** the subcharts are not vendored. To read them, run
  `helm dependency build` into a copy under `/tmp`, never into the repo. Step 1 verifies the keys marked "has to be
  verified" above and puts the final table into the ADR.

## Design decisions (recorded in ADR 0027, Step 1)

1. **The `components:` table on a dependency and `perComponent:` questions on a mode.** They are the per-dependency
   counterpart of `ingresses:` / `perIngressQuestion`.
   - **Row fields:** `{id, label, note, features, questions, defaults, secretKeys, purpose, targets}`.
   - **Expansion:** each `perComponent` question expands per row as `infra.<dep>.<q>.<row>`, for example
     `infra.postgres.host.keycloak`.
   - **`questions`** is the subset of per-component questions the row asks. The verifier has no `user` key, so it omits `user`.
   - **`targets`** are ordinary targets over the row's expanded answers, gated on the mode like every other mode target.
     This keeps the different key shapes (a JDBC URL, an int or string port, Secret key names) as data.
   - **Shared ids:** the shared questions use ids that cannot nest with the expanded ones (`server`, `serverPort`,
   `sharedDatabase`). The existing nesting check refuses `host` next to `host.keycloak`.
2. **Gated defaults.** A per-component question carries an ordered `defaults: [{when: {question, equals}, value}]`.
   The first entry whose `when` holds wins. If none holds, the row's `defaults[<question id>]` applies, and after that
   the question's own `default`. This is how the layout drives the defaults:
   - `database.<row>` defaults to `{{ .infra.postgres.sharedDatabase }}` while `layout` is `shared`, and otherwise to
     the row's database (the chart's name: `keycloakdb`, `tildb`, `ccsdb`, `papdb`, `ngb`, `ih`, `statuslistdb`).
   - `host.<row>` and `port.<row>` default to `server` and `serverPort`.
   - `user.<row>` defaults to the row's user.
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
     an int (TIL, and possibly Keycloak, the verifier and Scorpio). Ports the chart keeps as strings
     (IdentityHub, status list) use `tpl`.
5. **Display-only `features:`** on a dependency, a row and a question. This mirrors US-3.4: Stage 4 hides the item
   while any of its features is off, and a hidden question is not open. Render and rules stay ungated until US-5.3.
   Two uses:
   - MongoDB is `features: [market.local]`.
   - The PostGIS questions are `features: [data.scorpio]`.
6. **PostGIS.** Two choice questions, `operatorPostgis` (cluster) and `postgis` (external), each with options
   `yes`/`no` and no default.
   - The help states the requirement at the point of entry, and so does the Scorpio row's `note`.
   - Two error rules (`postgis-for-scorpio-cluster`, `postgis-for-scorpio-external`) fire while `data.scorpio` is on,
     the mode is that mode, and the question is not `yes`.
   - This needs `notEquals` in `RuleWhen`: the condition holds while the field is unset or resolves to another value.
   - A confirmation is required, because an unconditional error would make Scorpio on an existing database impossible
     to generate.
7. **MongoDB rule.** `mongo-for-local-marketplace` (error) fires while `market.local` is on and
   `infrastructure.mongo` is unset. Load does not derive the mode (ADR 0026), so a loaded file that runs MongoDB still
   needs one explicit choice. The message says so.
8. **Secret records.** The `perComponent` question of type `secretName` carries a nameless `requirement:`, as
   `perIngressQuestion` does. It expands per row with the row's `secretKeys` and `purpose`, gated on the mode and on the
   answer resolving. `requirements.Secrets` already merges the rows and lists each Secret once, which is what US-7.3 and
   US-8.10 consume. The tool's own key-name leaves (`passwordKey`, `usernameKey`, `key`, `secretKey`) are written as
   constants, so the record always matches what the component reads.
9. **Trust-anchor bundle (`model/1.3.6`) is out of scope.** The Operator role follows later.

## Steps

### Step 1: ADR 0027 and the verified key table
Write `doc/adr/0027-config-tool-databases.md` (status Proposed) covering decisions 1–9 above, and add it to the index
in `doc/adr/README.md`. Build the dependencies into `/tmp` (`cp -r charts/data-space-connector /tmp/dsc &&
helm dependency build /tmp/dsc`) and read the subcharts' values and templates for:
- the Keycloak `database.port` key;
- the verifier's `database.port`;
- Scorpio's port and database-name keys, and whether Scorpio creates the PostGIS extension itself;
- whether the BAE `db.host` accepts `host:port`, and if not, the port key;
- whether `templates/mongodb.yaml`'s generated passwords are gated on `managedMongo.enabled`.

Put the final per-component key table, with the int-or-string type of each port, into the ADR. Where a key does not
exist, the row omits that question and the ADR says why. No code changes.
**Acceptance:**
- The ADR states every target path the later steps write, and each path is verified against the chart.
- `.github/scripts/check-links.sh` passes on the new file, or at least every relative link resolves.

### Step 2: Model — `components:` and `perComponent:`, gated defaults, types, `fn: int`, `notEquals`
In `config-tool/internal/model`:
- **`infrastructure.go`:**
  - Add `Dependency.Components []Component`, `Dependency.Features`, `Mode.PerComponent []Question` and `Question.Defaults []GatedDefault`.
  - `Component` has the fields `{ID, Label, Note, Features, Questions, Defaults map[string]string, SecretKeys, Purpose, Targets}`.
  - Add `Question.Features` and a nameless `Question.Requirement` (for `perComponent` questions only).
  - Add `compileComponents`, which expands each question per row (`InfraComponentQuestionID(dep, q, row)`). It reuses
    the per-ingress id and nesting checks.
  - The row targets compile through `compileInfraTarget` with the mode condition.
  - The validations refuse:
    - an unknown question in a row's `questions`;
    - a `defaults` key that is no per-component question of the row;
    - `perComponent` questions without `components`;
    - a row target reading an answer that is not its own row's, its dependency's or a reserved one.
- **`foundations.go`:**
  - Replace `CompiledFoundation.Default`/`DefaultWhen` with an ordered `Defaults` list (keep the accessors that callers
    use) and update `DefaultRefs`/`defaultGate`.
  - Allow a constant default for non-choice questions compiled from `infrastructure:`.
  - Add the types `port` and `dbName` with their patterns as named constants, and `IsString` true for both.
  - Add `fn: int`.
- **`checkrules.go`:** add `RuleWhen.NotEquals` (exactly one of `equals`/`notEquals`/`unset`/`set`, and values
  validated like `equals`).
- **`requirements.go`:** expand the per-component requirement (row `SecretKeys`, row `Purpose`, gated on the mode and
  on the answer).

Tests are table-driven and use fixture bundles under `internal/model/testdata/`. They cover:
- the expansion ids;
- each refusal above, with the error naming the item;
- gated-default order;
- a constant default allowed on an infra question but refused on a Stage 3 foundation;
- the `port` and `dbName` patterns;
- that `notEquals` compiles.

`Bundle.CompiledFoundations()` contains the expanded ids, and `b.Foundations` stays unchanged. The pin test from
ADR 0026 still passes. The bundle data is untouched and the revision stays the same.
**Acceptance:** `go test ./internal/model/...` and `make lint` are green.

### Step 3: Render, check and requirements engine support
- **`internal/render`:**
  - Derive defaults from the ordered list: the first entry whose condition holds and whose refs resolve.
  - Implement `fn: int`. It errors at render time when the result is not an integer, so a bundle bug surfaces in tests.
  - Make sure topological order includes the refs of all gated defaults.
- **`internal/check`:** evaluate `notEquals`. It holds when the field is unset, or when its value is not a string or
  not equal to the given value.
- **`internal/requirements`:** list the per-component Secret rows.
- **`internal/profile`:** validation accepts the expanded `infrastructure.<dep>.<q>.<row>` answers (check
  `Bundle.InfraFieldAnswer`, which splits at the first dot).

Tests are table-driven over a fixture bundle with one dependency, two rows and a layout question. They cover:
- the layout switching the derived `database.<row>`;
- a given row answer overriding every default;
- `int` against `tpl` port output types;
- a requirement appearing only in its mode and only while the Secret answer resolves;
- `notEquals` holding for unset, other and equal values.

**Acceptance:** `go test ./...` and `make lint` are green, and the existing render, provider and certManager tests
are unchanged and passing.

### Step 4: PostgreSQL in the bundle, with PostGIS
Append dependency `postgres` to `infrastructure:` in `config-tool/model/10.16.0/bundle.yaml` and bump `revision`.
Update the header comment block to document `components`, `perComponent`, `defaults`, `features`, the new types,
`fn: int` and `notEquals`.
- **The dependency:** title `PostgreSQL`, `clusterWide: true`, doc `PREREQUISITES.md#databases`.
- **`bundled`:** `development: true`, with `productionDoc: doc/deployment-integration/roles/provider/README.md#databases`,
  plus `warning` and `doc` `PREREQUISITES.md#installing-the-operators-once`. Targets: operator `true`, managed `true`.
- **`cluster`:** operator `false`, managed `true`. Question `operatorPostgis` (`features: [data.scorpio]`).
- **`external`:** operator `false`, managed `false`.
  - Questions: `layout` (choice `perComponent` | `shared`, default `perComponent`), `server` (hostname), `serverPort`
    (port, default `5432`), `sharedDatabase` (dbName, `when: {question: layout, equals: shared}`) and `postgis`
    (`features: [data.scorpio]`).
  - `perComponent`: `host`, `port`, `database`, `user` and `secret`. `secret` is of type `secretName` and carries
    `requirement: {kind: secret}`.
- **`components`:** the 7 rows of the ground-truth table, with each row's `features` (Keycloak `identity.issuer`, TIL
  and verifier `access.verification`, PAP `access.policies`, Scorpio `data.scorpio`, IdentityHub `dsp.edc`, status list
  `identity.statuslist`), its `defaults`, `secretKeys`, `purpose` and targets, exactly as verified in Step 1. The
  Scorpio row gets a `note` that states PostGIS.
- **Rules:** `postgis-for-scorpio-cluster` and `postgis-for-scorpio-external` (decision 6), with stage `infrastructure`
  and doc `PREREQUISITES.md#databases`.
- **Provider profile:** add `postgres: {mode: cluster}` to `internal/render/testdata/provider.dscprofile.yaml` and bump its
  `revision`. Assert that the rendered switches equal `k3s/provider.yaml`'s. Add exclusion rows to
  `internal/render/provider_test.go` only if `checkKeySet` reports new carriers.
- **Tests:**
  - `internal/render/postgres_test.go`, table-driven over mode × layout. Each mode renders exactly its declared keys
    (the switch values plus, for `external`, every row's paths with the derived values) and writes none of the other
    modes' keys. An unset mode writes nothing.
  - `internal/check/postgres_test.go`, with the failure each PostGIS rule was written for: Scorpio on, `external`,
    `postgis` unset or `no`, gives an error that blocks generate. The `yes` case, Scorpio off and `bundled` give no
    finding. The same rows for `cluster`.
  - `internal/requirements`: the 7 Secrets with their keys in `external`, and none in `bundled` or `cluster`.

**Acceptance:** `go test ./...` and `make lint` are green.

### Step 5: MongoDB in the bundle, with the local-marketplace rule
Append dependency `mongo` (title `MongoDB`, `clusterWide: true`, `features: [market.local]`, doc
`doc/deployment-integration/roles/provider/LOCAL_MARKETPLACE.md#mongodb`) and bump `revision`.
- **`bundled`:** `mongo-operator.enabled: true`, `managedMongo.enabled: true`, with `development`, `productionDoc`
  (`LOCAL_MARKETPLACE.md#using-an-existing-mongodb`), `warning` and `doc`.
- **`cluster`:** operator `false`, managed `true`.
- **`external`:** operator `false`, managed `false`, `marketplace.generatePasswords: false` (if Step 1 confirmed it is
  needed).
  - Questions: `server` (hostname) and `serverPort` (port, default `27017`).
  - `perComponent`: `database`, `user` and `secret` (with a requirement).
  - Rows `charging` (`charging_db`/`charging`) and `logicProxy` (`belp_db`/`belp`), with targets per Step 1. That is
    `db.host` as `{{ server }}:{{ serverPort }}` when there is no port key, `existingSecret`, and `db.secretKey: password`.
- **Rule:** `mongo-for-local-marketplace` (decision 7).
- **Provider profile:** add `mongo: {mode: cluster}` and assert the switches against `k3s/provider.yaml`.
- **Tests:**
  - `internal/render/mongo_test.go`, mode-table as in Step 4.
  - `internal/check/mongo_test.go`: `market.local` on with an unset mode gives an error. A set mode, or `market.local`
    off, gives no finding.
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
    - Show the PostGIS question with its help directly under the mode.
    - Show the rule findings of stage `infrastructure` on the card, as the certManager findings already appear.
  - All text is bundle data or UI copy, and no field asks for a password.
- **Tests:**
  - `Infrastructure.test.tsx`:
    - the layout switch changes the displayed database defaults;
    - the Scorpio note and the PostGIS question are visible when `data.scorpio` is on, and hidden when it is off;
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

**Acceptance:**
- `make test` (`go test ./...` and `npm test`) and `make lint` are green.
- `.github/scripts/check-links.sh` passes, or every new relative link resolves.
