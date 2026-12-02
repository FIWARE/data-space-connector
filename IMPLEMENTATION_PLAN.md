# Implementation Plan: [E5 Features] US-5.1 — The feature catalogue and Stage 5 toggles

## Overview
Much of the catalogue shipped with E2 (#122–#124). `features:` in `model/10.16.0/bundle.yaml` (revision 26) lists all
24 ids, the profile stores `features {enabled, source}`, and Stage 5 shows toggles grouped by offer. US-5.1 adds the rest:
the missing catalogue fields, a `renders:` list per feature with `whenDisabled`, a check that each feature's chart keys
exist, the render of enabled features, a *required / recommended / optional for <role>* badge, a key disclosure, a
footer counter, and summaries that name no component. Dependency resolution on toggle is US-5.2 and stays out of scope.

### Decisions (fixed here; record them in the new ADR 0032 `doc/adr/0032-config-tool-feature-catalogue.md`)
1. **`keys` keeps its meaning, `renders` is new.** `keys` stays the list of subtrees the feature owns. Load, the
   exclusion logic and `provider_test.go` read it, and the UI disclosure shows it. A new `renders:` list holds the leaves
   the feature writes: `{path, value, whenDisabled: omit|render, off}`. `off` is the value written when the feature is
   disabled and `whenDisabled: render`. It is required exactly then.
2. **Render rule.** An enabled, non-excluded feature writes `value` at each render path. A disabled feature writes
   nothing, except at a `whenDisabled: render` path, where it writes `off`. Several features may share a path (for
   example `grafana.enabled`, owned by `obs.traceStore` and `obs.metrics`, and `contract-management.enabled`, owned by
   `contract.management` and `market.central`). The path takes `value` when any owner is on. It takes `off` only when
   every owner is off and every owner says `render`. Otherwise it is omitted. If a Stage 4 mode excludes any owner
   (ADR 0030, e.g. an external Keycloak excludes `identity.issuer`), the path renders nothing, because the mode's own
   targets own that key. All owners of a path must agree on `value`/`off`; the bundle check enforces this.
   **Chart scope.** (a) Only features whose `chart` equals the target chart render; a feature of another chart is
   neither on nor off for this render, so a data-space-connector target never emits a trust-anchor key such as
   `trusted-issuers-list.enabled`. (b) Features are read from the role catalogue (`profile.CatalogueBundle`), not the
   target bundle, because `model/1.3.6/bundle.yaml` has no `features:`; the exclusion still comes from the target
   bundle's Stage 4 modes. (c) Shared-path owners and the `value`/`off` agreement group by `(chart, path)`:
   `consent-facade` is a path in both charts and the two are unrelated.
   **Feature states.** "On" and "off" above come from the state Stage 5 already shows: `effectiveState` in
   `internal/profile/choices.go`, which `FeatureChoices` (the toggles) and `RoleChangeTo` (the role-change summary)
   share (ADR 0019). The render calls the same function through an exported wrapper (Step 4), never its own rule and
   never `p.FeatureEnabled` (which treats every unrecorded feature as off). So the toggle the user sees, the summary
   and the render cannot drift apart. `effectiveState` gives:
   - *Recorded* (`p.Features[id]` exists, any source): `Enabled: true` is on, `Enabled: false` is off.
   - *Not recorded*: the role's preset value, which is on exactly when the offer `Recommends()` (`required` or
     `recommended`, Decision 4) and off otherwise (`available`, `not-offered`, or not listed by the role). This covers
     a profile saved with an older bundle revision: opening it only adds a `RevisionNotes` entry and does not re-apply
     the preset, so a feature that a later revision adds, or makes `recommended`/`required`, is unrecorded there.
     Stage 5 shows it on, and the render writes `value`. An unrecorded `not-offered` feature is off and writes `off`
     at its `render` paths, which is what makes a Consumer actually drop Scorpio, TMForum and contract management.
     A user or a loaded file that turns such a feature on records it (US-2.2).
   - *Excluded* by a chosen mode: off (`effectiveState` already applies the exclusion), and the path then belongs to
     the mode (above).
   The render adds exactly two rules on top: with *no role chosen* (`p.Role == ""`, so `p.Features` is empty) the pass
   renders nothing for any feature, neither `value` nor `off`, because an unanswered role is an unanswered question
   and emits no key (a Stage 3 render before Stage 2, or a load without a role, keeps every chart default); and the
   chart scope (a) above.
   **Mode targets win.** Some infrastructure modes write the same switch as a feature, because the mode decides how the
   dependency is provided while the feature decides whether it is wanted. Whenever a compiled mode target is active
   (its `When` gate holds) at a render path, the feature render is dropped for that path and the mode target's value
   stands; with no active target the feature render applies. Exclusion (above) is the case where the mode owns the
   whole feature; precedence is the per-path case where the feature stays on. Example: `obs.tracing` on with
   `otlp: external` writes `opentelemetry-collector.enabled: false` (the mode), with `otlp: bundled` it writes `true`
   (the feature, since the bundled mode has no target there). The bundle check permits only these two overlaps
   (Step 1).
3. **Key existence (US-11.6 check).** A path resolves through `values.schema.json` `properties`. At an open subchart
   object (`additionalProperties: true`, `properties: {}`), the rest of the path is looked up in the chart's
   `values.yaml` and in the `condition:` entries of `Chart.yaml`. `charts/trust-anchor` ships no schema, so its paths
   resolve against its `values.yaml` and `Chart.yaml` conditions only. Do not generate a schema for the trust-anchor
   chart; that would be a behaviour change for its users. Some keys exist only in a subchart's own values (e.g.
   `decentralizedIam.odrlAuthorization.apisix.enabled`, a `Chart.yaml` condition of odrl-authorization 2.4.4 inside
   decentralized-iam 2.1.30, which the umbrella `values.yaml` does not set). These go in an explicit table in the
   test, one row each with the subchart and the version the key was checked against; `internal/model/resources_test.go`
   already keeps such a table and is the pattern. A failure names the feature and the path.
4. **Badges.** Add the offer `required` to the presets. It behaves like `recommended` everywhere: the preset enables it,
   *Custom* may not use it, and the consequence dialog applies. A new `Offer.Recommends()` replaces every direct
   `== OfferRecommended` comparison (7 Go sites, plus the UI in `api/roles.ts`, `Features.tsx`, `Role.tsx` and
  `state/deliberate.ts`, whose `PRESET_WORDS: Record<Offer, string>` stops compiling without a `required` entry). A
   feature is `required` for a role exactly when the authoritative HTML matrix in
   `doc/deployment-integration/roles/README.md` marks a component mapped to it (`roleMatrix.components`) *Required* for
   that role. The existing matrix test in `internal/model` is extended to assert this. Badge copy: required →
   *required for <Role>*, recommended → *recommended for <Role>*, available → *optional for <Role>*, not-offered →
   *not offered for <Role>*; with no role chosen, an empty preset → *optional*. The copy lives in the UI and the core
   returns the offer only (ADR 0018).
5. **Deployment follows the switches.** `internal/check` decides whether a component is deployed from its
   `enabledKeys`, read as "rendered, else loaded, else the chart default" (`check/memory.go` `deployed`,
   `check/coverage.go`). Until now the tool rendered no switch, so a feature that was off still counted as deployed
   (ADR 0024; bundle comment above `java-memory-limit`). Once Step 4 renders the switches, a feature that is off
   writes `off` and its components drop out of the `java-memory-limit`, `ca-coverage` and `no-proxy-coverage`
   findings. That is intended: a warning about a component that is not deployed is noise. With no role chosen nothing
   renders, so the chart defaults still decide and the findings stay as today. `check` needs no code change for this;
   the change is in what it reads. ADR 0032 records it, and ADR 0024 gets a one-line note pointing there.

## Steps

### Step 1: Catalogue schema in `internal/model`
Extend `model.Feature` (`config-tool/internal/model/roles.go`):
- New fields: `Suggests`, `Conflicts []string`; `Needs []string` (ids under `infrastructure:`); `Docs string` (a repo
  path with an optional `#anchor` into the role guides); `Since`, `RemovedIn string` (semver, chart version);
  `Renders []Render`; and the placeholders `Questions []string` and `Secrets []string`. The placeholders are reserved
  for US-5.3/5.5/5.6 and Epic 8: accepted, decoded, unused. Each new field gets a one-line GoDoc.
- `type Render struct {Path string; Value any; WhenDisabled WhenDisabled; Off any}` with
  `WhenDisabled` constants `WhenDisabledOmit` (`omit`, the default when empty) and `WhenDisabledRender` (`render`).
- Validation, in `checkFeatures`/`checkFeature` (decoding is already strict via `KnownFields(true)` in `model.go`):
  - `requires`, `suggests` and `conflicts` name existing features, never the feature itself, and no id appears in
    both `requires` and `conflicts`.
  - Every `needs` id is an `infrastructure:` dependency of the bundle's chart.
  - `since`/`removedIn` parse as semver, and `since` < `removedIn`.
  - `docs` points to an existing file. Check this in a test that reads the repo, not at load time.
  - Each render path parses as a roundtrip path, is not a wildcard, and sits under one of the feature's own `keys`.
  - `off` is present iff `whenDisabled: render`.
  - All owners of a shared render path agree on `value`/`off`; owners group by `(feature.chart, path)` (Decision 2c).
  - A render path does not collide with a foundation target path (`CompiledFoundations()`). There are two exceptions,
    both for targets gated on an infrastructure mode (Decision 2): the mode `excludes` one of the render's owners, or
    the mode's dependency lists that owner in its `features:` (mode target wins). Any other collision is refused,
    naming the feature, the path and the foundation. Today's overlaps, checked against the bundle's `.enabled`
    targets: `keycloak.enabled` (`keycloak: external` excludes `identity.issuer`) and `opentelemetry-collector.enabled`
    (`otlp: external`, whose dependency lists `obs.tracing`). `opentelemetry-operator.enabled` is not a render at all
    (Step 3). A test row covers each exception and one refused collision.
- Add `OfferRequired` to the offers, add `Offer.Recommends()`, and switch every `OfferRecommended` comparison to it,
  including the preset fallback in `effectiveState` (`profile/choices.go`), which the render shares from Step 4 on.
  `checkRole` refuses `required` on *Custom*, like `recommended`.
- Table-driven tests in `internal/model/roles_test.go`: one row per refusal, each asserting its error text.

Acceptance: `go test ./internal/model/...` is green, the shipped bundle still loads (no data change in this step), and
`make lint` is green.

### Step 2: Chart-key existence check
- Add core helper `internal/model/chartkeys.go`. `ChartKeys` is built from a chart directory (`values.schema.json` if
  present, `values.yaml`, and the `Chart.yaml` conditions) and offers `Has(path) bool` with the resolution rule from
  Decision 3. It is pure: it takes bytes or an `fs.FS` and does no network I/O. It stays in core because US-11.6 will
  reuse it from CI.
- Add test `internal/model/chartkeys_test.go`:
  - A unit table for the resolver: a schema property, an open subchart falling back to `values.yaml`, a condition-only
    key (e.g. `fdsc-edc.enabled`), a missing key, and a trust-anchor key without a schema.
  - The corpus check walks every bundle under `model/` and every feature's `keys` and `renders[].path` against
    `charts/<feature.chart>/`. On failure it reports `feature <id>: chart key <path> not in charts/<chart>
    (values.schema.json/values.yaml)`.
  - A named `subchartOnlyKeys` table (path, subchart, checked version) holds the few keys that exist only in a
    subchart's values.
- Add ADR 0032 (Decisions 1–5) with its row in `doc/adr/README.md`, and a one-line note in ADR 0024 that Decision 5
  of ADR 0032 changes what "deployed" reads once features render.

Acceptance: the corpus check passes on the current bundle, and a deliberately misspelled path in a test fixture fails
with the feature-and-path message.

### Step 3: Catalogue data in `model/10.16.0/bundle.yaml`
- Fill every one of the 24 features: `suggests`, `conflicts`, `needs`, `docs` (a deep link into
  `doc/deployment-integration/roles/**`), `since` (`10.16.0` unless the release notes say earlier), and `renders`.
  Take the relations from `doc/config-tool/FEATURE_MODEL.md#the-feature-catalogue`, and take `needs` from the existing
  `infrastructure:` ids (e.g. `identity.statuslist` → postgres, `market.local` → mongo, `dsp.edc` → vault).
- Choose renders from the chart defaults. An *unset* `enabled` key is not `false`: Helm includes a dependency whose
  `condition:` path has no value, so an unset subchart condition means **on**. Every `Chart.yaml` condition was
  re-checked against `values.yaml` under that rule; `fdsc-edc.enabled` is the only unset one.
  - Default on (`true`, or an unset condition), so `whenDisabled: render, off: false`: `keycloak.enabled`,
    `scorpio.enabled`, `tm-forum-api.enabled`, `contract-management.enabled`, and `fdsc-edc.enabled` (unset; the
    bundle already records it as on, `components` row `edc`: `enabledKeys: {fdsc-edc.enabled: true}`).
  - The access features render the component sub-switches, never `decentralizedIam.vcAuthentication.enabled` or
    `decentralizedIam.odrlAuthorization.enabled`. The vc-authentication subchart also holds the connector's bundled
    Postgres (`managedPostgres`, written by the `postgres` modes for Keycloak and the status list server), so
    switching it off would take that database away from `identity.issuer`/`identity.statuslist`. `k3s/consumer.yaml`
    is the reference: it keeps both subcharts on and turns off the components inside them. So:
    - `access.verification` renders `decentralizedIam.vcAuthentication.vcverifier.enabled` and
      `decentralizedIam.vcAuthentication.trusted-issuers-list.enabled` (both `true` in the umbrella `values.yaml`, so
      `render, off: false`), and `decentralizedIam.vcAuthentication.credentials-config-service.enabled` (explicit
      `false`, so `omit`).
    - `access.policies` renders `decentralizedIam.odrlAuthorization.odrl-pap.enabled` (`true` in the umbrella) and
      `decentralizedIam.odrlAuthorization.apisix.enabled` (unset in the umbrella, `true` in odrl-authorization 2.4.4,
      a `subchartOnlyKeys` row), both `render, off: false`. OPA runs inside the APISIX pod and has no switch of its
      own to render.
    Checked against decentralized-iam 2.1.30 (vc-authentication 1.5.3, odrl-authorization 2.4.4).
  - `vcCredentials.enabled` is rendered by `identity.vcoperator` only (`true`, `omit`), next to `vc-operator.enabled`.
    `templates/vc-operator-resources.yaml` creates CRs whose CRDs only vc-operator installs, so the issuer alone must
    never switch it on. `identity.issuer` drops `vcCredentials` from its `keys` (it keeps `keycloak`): the subtree is
    read only by that template, so it belongs to the operator feature. `k3s/provider.yaml` (both `true`) and
    `k3s/consumer.yaml` (`vcCredentials.enabled: false`, issuer on) agree with this split.
  - Default `false`, so `whenDisabled: omit`: `did`, `statusListServer`, `vc-operator`, `elsi`, `vcCredentials`,
    `marketplace`, `identityhub`, `registration`, `rainbow`, `dataSpaceConfig`, `consent-facade`,
    `consent-owner-resolver`, `tracing`, `opentelemetry-collector`, `tempo`, `grafana`, `prometheus`,
    `fdsc-dashboard`, and `keycloak.realm.wallets.enabled`. All of them carry an explicit `false`.
  - `opentelemetry-operator.enabled` is not rendered by `obs.tracing`: the `otelOperator` modes (`bundled` → `true`,
    `cluster` → `false`) own it, and tracing works without the operator. `obs.tracing` keeps the subtree in `keys`
    for the disclosure only. `opentelemetry-collector.enabled: true` stays an `obs.tracing` render; under
    `otlp: external` the mode target wins (Decision 2). Rewrite the bundle comment above `otlp` ("The switch belongs
    to obs.tracing (US-5.3), so bundled writes nothing") to say that `obs.tracing` renders the collector switch,
    `bundled` writes nothing, and `external` overrides it with `false`.
  - Rewrite the bundle comment above `java-memory-limit` ("the tool renders no enabled key until US-5.3, so a feature
    that is off still deploys") to match Decision 5: features render their switches, and a feature that is off no
    longer deploys once a role is chosen.
  - Before committing the data, run the Step 1 collision check against every render path; it must report exactly
    the two permitted overlaps.
  - Trust-anchor chart: `trusted-issuers-list.enabled` defaults to `true` (render/off), and `consentManagement`,
    `consent-manager` and `consent-facade` default to `false` (omit).
  - `decentralizedIam.enabled`, `decentralizedIam.vcAuthentication.enabled` and
    `decentralizedIam.odrlAuthorization.enabled` stay unrendered (see the access features above). A data test asserts
    that no `render`-path `<subtree>.enabled` has a `<subtree>` that contains a mode target writing a bundled
    database (today `decentralizedIam.vcAuthentication.managedPostgres.*` and `managedMongo.*`), so no feature can
    switch off a subchart that carries a database other features use.
  - `market.central` renders `contract-management.enabled: true` (`render, off: false`), shared with
    `contract.management`, because it owns `contract-management` and US-5.3 configures it there; with `market.central`
    on and `contract.management` off the subchart therefore stays on. Its other settings come from questions.
  - `data.external` and `ta.onboarding` own keys but render none: they are configured by questions (US-5.3). Say so
    in a YAML comment.
  - A data test asserts that no `omit` render path is a `Chart.yaml` condition that `values.yaml` leaves unset, so an
    `omit` feature can never leave a default-on subchart running.
- Rewrite every summary in the user's language with no component name. Wording comes from the S5 mockup and
  `USER_JOURNEY.md`. The current offenders are `identity.issuer` (Keycloak, OID4VCI), `access.verification`
  (VCVerifier), `access.policies` (APISIX + OPA), `market.local` (BAE), `dsp.edc` (EDC/IdentityHub), `dsp.rainbow`,
  `obs.traceStore` (Tempo + Grafana) and `ta.registry`.
- Move the matrix *Required* cells from `recommended` to `required` in the presets (Decision 4).
- Bump `revision` 26 → 27.
- Test in `internal/model`: no `summary` contains a forbidden term. The terms are built from data, not a hand list:
  the `roleMatrix.components` names, the chart top-level keys and the Chart.yaml dependency names/aliases, compared
  case-insensitively as whole words. Allow common words that collide with a component name through a short named
  table. The failure names the feature and the term.

Acceptance: model tests, the matrix test and the key-existence test are all green. `go test ./...` passes; existing
render, load and provider tests are unchanged because nothing renders `renders` yet.

### Step 4: Render enabled features (`internal/render`)
- Add a feature pass (`internal/render/features.go`) to `Render`. It implements Decision 2 including the chart scope:
  it takes the features of the catalogue bundle (`profile.CatalogueBundle`) whose `Chart` is the target chart. Their
  state comes from one exported function in `internal/profile`, `(Profile).FeatureStates(cat, b model.Bundle)
  map[string]FeatureState`, which runs `effectiveState` for every feature of `cat` with the exclusion of the target
  bundle `b` (`p.Exclusion(b).Features`). `FeatureChoices` and `RoleChangeTo` keep calling `effectiveState`, which
  uses `Offer.Recommends()` instead of `== OfferRecommended` from Step 1 on. The pass skips itself when
  `p.Role == ""` and applies the chart scope; it has no state rule of its own. `Render` gets the resolved catalogue
  through a new `Options.Catalogue` (callers fill it from `profile.CatalogueBundle`; empty when no role is chosen).
  It groups owners by `(chart, path)`, and drops a render at any path where a
  compiled mode target is active (mode targets win). It emits `Leaf`s with
  `Provenance{Foundation: "feature.<id>", Fn: "feature"}`; a shared path gets the sorted owner ids in `Answers`.
  Hand-edit pinning (`Options.Overrides`) applies as it does for foundation targets.
- Make sure a generated file reloads to the same feature states. The existing `recognize:` toggle rules (bundle lines
  ~172–179) must stay consistent with the renders, so add a check that every such rule's path is a render path of its
  feature.
- Tests (table-driven, in `internal/render/features_test.go`):
  - Enabling a feature renders its paths.
  - Disabling an `omit` feature renders nothing at its paths, not even `enabled: false`.
  - Disabling a `render` feature writes `off`.
  - A shared path stays on while one owner is on.
  - An excluded feature (external Keycloak) leaves `keycloak.enabled` to the mode target alone.
  - A data-space-connector render with every feature off emits no trust-anchor key (no `trusted-issuers-list.*`,
    `consent-manager.*`, `consentManagement.*`).
  - A trust-anchor render of `ta.registry` on writes `trusted-issuers-list.enabled: true`, and off writes `false`.
  - `market.central` on with `contract.management` off keeps `contract-management.enabled: true`.
  - `dsp.edc` off writes `fdsc-edc.enabled: false`.
  - `access.verification` off writes `vcverifier.enabled` and `trusted-issuers-list.enabled` `false` under
    `decentralizedIam.vcAuthentication`, and never writes `decentralizedIam.vcAuthentication.enabled`; with
    `postgres: bundled` the `managedPostgres.*` leaves are still rendered.
  - `identity.issuer` on with `identity.vcoperator` off emits no `vcCredentials.enabled`; `identity.vcoperator` on
    writes `vcCredentials.enabled: true` and `vc-operator.enabled: true`.
  - A loaded hand edit at a render path is pinned.
  - Feature states: a profile with no role renders no feature leaf at all (in particular no `keycloak.enabled`,
    `scorpio.enabled`, `fdsc-edc.enabled`, `tm-forum-api.enabled`, `contract-management.enabled`,
    `decentralizedIam.vcAuthentication.{vcverifier,trusted-issuers-list}.enabled` or
    `decentralizedIam.odrlAuthorization.{odrl-pap,apisix}.enabled`); a recorded `Enabled: false` writes `off`; under the Consumer preset the unrecorded
    `not-offered` `data.scorpio` writes `scorpio.enabled: false`; the same feature turned on by `source: user`
    writes `true`.
  - Render and Stage 5 agree: a role-chosen profile with a `recommended` (and one with a `required`) feature left
    unrecorded, as after opening a profile of an older bundle revision, renders `value` at that feature's paths, not
    `off`. For every feature of the role's chart, the on/off state behind the rendered leaves equals `Enabled` in
    `FeatureChoices` for the same profile.
  - Mode precedence: `obs.tracing` on with `otlp: bundled` writes `opentelemetry-collector.enabled: true`, and with
    `otlp: external` writes `false` from the mode target (provenance names the mode foundation, not the feature).
    No combination writes `opentelemetry-operator.enabled` from a feature.
- Existing render tests whose profile has no role keep their trees unchanged (no-role rule). Tests that apply a
  preset gain the preset's switch leaves; update those expectations in the same commit and name each changed test in
  the commit message.
- Extend `internal/check` tests (Decision 5), table-driven: with `identity.issuer` off under a chosen role
  (`keycloak.enabled: false` rendered), Keycloak drops out of the `java-memory-limit`, `ca-coverage` and
  `no-proxy-coverage` findings; with no role chosen the same profile's Keycloak is still counted (chart default).
- Reference profiles per preset, table-driven in `internal/render/presets_test.go` (rows: `provider` →
  `k3s/provider.yaml`, `consumer` → `k3s/consumer.yaml`, `operator` → `k3s/trust-anchor.yaml` with the trust-anchor
  target and bundle). For each row, apply the preset and render: every feature leaf (provenance `feature.*`) equals
  the value at that path in the reference file, where an absent path compares as the chart default (the same
  default `check` reads). A mismatch is allowed only through the row's own exclusion table, one line per path with the
  reason. The feature-leaf comparison lives here so that `provider_test.go` keeps comparing foundation targets only.
  The `consumer` row is what catches a switch that turns off a component a recommended feature needs (for example
  `vcAuthentication.enabled`, which takes the bundled Postgres with it).
- Check `internal/check` and the server's render response (`internal/server/render.go`) handle the new provenance
  (`feature.*` has no foundation in `b.Foundation`). Guard every lookup that assumes a foundation exists.

Acceptance: `go test ./...` is green, and the ticket's "enabling renders / disabling removes" criterion is covered by a
named test.

### Step 5: API for Stage 5 (`internal/server`)
- In `GET /api/roles` (`internal/server/role.go`), extend `featureBody` with `group`, `chart`, `keys` (owned subtrees),
  `renders` (`{path, value, whenDisabled}`), `needs`, `docs` and `questions` (a count, 0 until US-5.3). The offers stay
  in `roleBody.features`, now including `required`. Only the badge text is new to the UI; the data is already there.
- `POST /api/features` needs no change in shape. Add a server test that the response features carry the offers of the
  profile's role, and that a role change changes them (the badges follow the role).
- Expose the group order as `groups: [id, ...]` in the roles response. The order comes from the existing `model.Group`
  constants (`roles.go`), which already run in catalogue order; reuse or add one ordered slice there. Group titles are
  UI copy, the same as the badge text (ADR 0018). The UI keeps them in one map, and a Vitest asserts that every group id
  the API returns has a title.
- Update `ui/src/test/api.ts` fixtures and the `ui/src/api/roles.ts` types to match, including `required` in `Offer`.
- `ui/src/state/deliberate.ts`: add `required: 'required for'` to `PRESET_WORDS` (shared by S5 and S7 Review). The
  existing words stay; they read alongside the Decision 4 badge copy (*required for <Role>* / *recommended on for
  <Role>*). Extend its Vitest with a row per offer.

Acceptance: `go test ./internal/server/...` and `npm test` are green.

### Step 6: Stage 5 UI (`ui/src/stages/Features.tsx`)
- Group by capability, in bundle group order, instead of by offer. Each row has the toggle, the title, the one-line
  summary and the badge (Decision 4 copy, with the role title taken from the roles response). A `needs` hint
  (*needs PostgreSQL*) follows the mockup, using the dependency label from the infrastructure response. Show `⚙ n` only
  when `questions > 0`.
- Add a disclosure per feature (`<details>`/`<summary>`, or a button with `aria-expanded`), closed by default. It lists
  `keys`, and `renders` as `path: value`. Keep the existing `ConfirmDialog` flow for turning off a recommended or
  required feature, using `Offer.Recommends` semantics.
- Footer counter: *n of m features on* for the target chart, plus the mockup legend *⚙ n = n questions still open on
  step 6*, shown only when any feature has open questions.
- Vitest in `ui/src/stages/Features.test.tsx` (parameterized with `it.each`):
  - The groups render in order.
  - The badge text per offer, and after a role change.
  - The disclosure is closed by default and lists the keys when opened.
  - The counter updates after a toggle.
  - The summaries contain no component name, using the fixture.

Acceptance: `make ui`, `npm test` and `make lint` are green, and the layout matches MOCKUPS S5 apart from search and
filter, which belong to a later story.

### Step 7: Documentation
- `config-tool/README.md`: document `features:` with every field, `renders`/`whenDisabled`/`off`, the render rule, the
  `required` offer and the key-existence test with its `subchartOnlyKeys` table.
- `doc/adr/0015-config-tool-profile.md`: document `features: {<id>: {enabled, source}}` (strict decode, sources
  `preset`/`user`/`loaded`, saved and restored), and state that the rendered keys are never stored.
- `doc/config-tool/FEATURE_MODEL.md`: link the catalogue table to the bundle and ADR 0032, and note
  `required`/`renders`.
- `AGENTS.md`: replace the US-4.6 "planned" note with "shipped" and add a terse US-5.1 line (ADR 0032, `renders`,
  `required` offer, `ChartKeys`).
- Run `.github/scripts/check-links.sh` if Docker is available.

Acceptance: the docs describe the shipped behaviour, links resolve, and `make test` and `make lint` are green.
