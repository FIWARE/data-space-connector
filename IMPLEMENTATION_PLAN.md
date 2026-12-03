# Implementation Plan: [E5 Features] US-5.2 — Dependencies resolved for me (requires, conflicts, infrastructure)

## Overview
Toggling a feature in Stage 5 today records one `source: user` state and nothing else, so a user can
turn on `contract.management` without `contract.tmforum`, or turn `access.policies` off under `data.external`. This
ticket adds a pure core resolver over the catalogue's `requires`/`conflicts` and records pulled-in features as
`source: dependency`. A toggle that turns other features off, or that changes a toggle the loaded values file set, is
only previewed until the user confirms it. Role presets
settle through the same resolver. A `needs` finding sends the user to Stage 4 when a feature's infrastructure
dependency is off. Toggles never touch answers, so re-enabling a feature finds its configuration again.

Facts the steps rely on (verified on `config-tool` @ b5cdd7bf):
- `model.Feature` (`internal/model/roles.go`) already decodes `requires`, `suggests`, `conflicts`, `needs`;
  `checkFeatures` refuses unknown ids, self-references and `requires`+`conflicts` of the same id. No feature of
  `model/10.16.0/bundle.yaml` (revision 27) declares `conflicts`, so conflict tests need a fixture bundle under
  `internal/resolve/testdata/` or `internal/model/testdata/`.
- `requires` chains in the catalogue: `identity.wallets`→`identity.issuer`, `identity.eidas`→`identity.issuer`,
  `data.external`→`access.policies`, `contract.management`→`contract.tmforum`+`access.policies`,
  `market.local`→`contract.tmforum` (needs `mongo`), `market.central`→`contract.tmforum`,
  `consent.provider`→`access.policies`. `needs` ids: `postgres`, `mongo`, `vault`, `otlp`.
- Feature state: `profile.FeatureState{Enabled, Source}` with sources `preset|loaded|user` (`internal/profile/role.go`,
  `knownSources`), `effectiveState` in `internal/profile/choices.go` is the single notion of on (ADR 0032).
  `SetFeature` (choices.go) is the only toggle, called from `internal/server/role.go` `handleFeatures`.
  `ApplyPreset` (role.go) keeps only `source: user` entries across a re-apply. `RoleChangeTo` (rolechange.go) diffs.
- Exclusion: `p.Exclusion(b).Features` (exclusion.go) is already closed over `requires` (ADR 0030); an excluded feature is
  off and cannot be enabled (`ErrFeatureExcluded`).
- "Dependency off": `ownership.EffectiveMode` (`internal/ownership/effective.go`) yields a mode from the profile, a loaded
  owner switch, or `chartDefault` (only `postgres` has one). The existing rule `mongo-for-local-marketplace`
  (bundle `rules:`) already fires for `market.local` with `infrastructure.mongo` unset, and deliberately does not count a
  loaded owner switch. `internal/check` imports `ownership`; `internal/profile` must not (ownership imports profile).
  A feature can deploy its own dependency: `obs.tracing` renders `opentelemetry-collector.enabled: true`, and the
  `otlp` mode `bundled` writes nothing, so an unset otlp mode runs as `bundled`. `chartDefault` cannot express this,
  because the chart's own default is `false` and `checkOwnership` requires an owner switch. `vault` is different: the
  chart default is `vault.enabled: false` and only its `bundled` mode writes `true`, so an unset vault mode is really off.
- `POST /api/features` and `POST /api/preset` are stateless (profile in, profile out), so a cancelled preview can only be a
  no-op. The UI is `ui/src/stages/Features.tsx` (an existing `ConfirmDialog` for turning off a recommended feature),
  copy in `featuresText.ts`, API client `ui/src/api/features.ts`, `FeatureSource` type in `ui/src/state/answers.ts`.
- Out of scope: render gating of foundation targets by feature (`feature:` on foundations stays display-only, US-5.3);
  per-feature questions (`questions:` is reserved, US-5.3). Features pulled in as `dependency` stay on when their
  requirer is turned off. Nothing switches them off automatically, and the explanation line says why they are on.

Rules for every step: the core stays free of `net/http` (`internal/layering_test.go`); the model is data in
`model/10.16.0/bundle.yaml` and any change to it bumps `revision`; no magic constants; table-driven tests; one-line
GoDoc/JSDoc on new exported identifiers, matching the files' existing density. Run from `config-tool/`:
`go test ./...`, `make lint`, and for UI steps `make ui` + `npm test` (in `ui/`).
The US-5.2 line in `AGENTS.md` is a short summary, and this plan wins wherever the two differ. Consent is also needed
for a change that overrides a loaded toggle, not only for one that turns features off. "Unmet" means no mode, no
chart default and no `impliedBy` in force. Settle never overrides a user or loaded entry.

## Steps

### Step 1: Core resolver package `internal/resolve` and bundle satisfiability checks
Add a pure core package `config-tool/internal/resolve` that imports only `internal/model`. It knows nothing about
profiles or sources, so `internal/profile` can call it without an import cycle.

- Types (names indicative, keep them short):
  - `Relation` string constants: `requires` (pulled in because a feature needs it), `requiredBy` (pushed out because
    a feature it needs went off), `conflicts` (pushed out because a conflicting feature went on).
  - `Change{Feature string; On bool; Because string; Relation Relation}`. `Because` is the feature whose change caused
    this one, which for a transitive change is the direct parent in the chain, not the root. `Changes` lists only the
    consequences, never the toggled feature itself: the user's click on it needs no further consent.
  - `Resolution{State map[string]bool; Changes []Change}` plus `Consent(kept map[string]bool) []Change`, the changes
    that need the user's confirmation: every change that turns an on feature off (`requiredBy`/`conflicts`), and every
    change that moves a feature in `kept` away from its value there. Step 2 passes the loaded toggles as `kept`, so
    pulling in a requirement needs no consent unless it overrides a toggle the user's file set.
- `Graph` built once from `[]model.Feature` (`NewGraph`): the forward `requires` edges, the reverse edges and the
  symmetric `conflicts` (a conflict declared on one side holds both ways).
- `(Graph) Toggle(state map[string]bool, excluded map[string]string, id string, on bool) Resolution`:
  - on: turn `id` on, then the transitive `requires` closure; every newly-on feature is a `requires` change. Every on
    feature that conflicts with any newly-on feature goes off (`conflicts`), together with the on features that
    transitively require it (`requiredBy`).
  - off: turn `id` off, plus every on feature that transitively requires it (`requiredBy`).
  - An excluded feature is never turned on. Exclusion is already closed over `requires`, so a toggle of an excluded
    feature is refused by the caller, not here.
  - Never mutates `state`. Cycle-safe through visited sets. Deterministic: BFS in catalogue order, and `Changes`
    sorted by catalogue position.
- `(Graph) Settle(state map[string]bool, fixed map[string]bool, excluded map[string]string) Resolution` makes any state
  satisfy `requires`/`conflicts` wherever that does not change a fixed entry. Presets use it in Step 2, and it doubles
  as the consistency check. Fixed entries (user or loaded choices) never change: Settle only moves non-fixed ones.
  One pass in this order:
  1. A fixed-off feature turns off every non-fixed feature that transitively requires it (`requiredBy`).
  2. Every on feature pulls in its `requires` closure (`requires`). The closure stops at a fixed-off feature. It may pull
     a feature that step 1 turned off back on when a fixed-on feature needs it.
  3. A feature that is fixed on, or that a fixed-on feature requires, beats a conflicting feature that is neither. The
     loser goes off together with its non-fixed dependants (`conflicts`/`requiredBy`).
  4. Whatever the fixed entries contradict among themselves stays as recorded, and is returned in
     `Resolution.Unresolved []Unresolved{Feature, Other string; Relation Relation}`:
     - an on feature that requires a fixed-off one (`requires`), e.g. `contract.management` set on next to a loaded
       `contract.tmforum` off;
     - two conflicting features that both stay on under step 3 (`conflicts`).
     Requires and conflicts are treated alike. Step 3's `feature-unsatisfied` error reports both, and the user settles
     them in Stage 5. The tool never overrides a key the user's file set.
- Add `(Graph) Dependants(id)`, the transitive reverse closure in catalogue order, and `(Graph) RequiredBy(state, id)`,
  the on features that directly require `id`. Steps 2 and 4 use them for the explanation line.
- Model checks in `internal/model/roles.go` (`checkFeatures`/`checkRole`), each with a test row:
  - The transitive `requires` closure of a feature must not contain two features that conflict with each other or with
    it. Such a feature could never be enabled.
  - Every role's recommended set (`Offer.Recommends()`) is closed under `requires` and free of conflicts, so a preset
    on its own is always satisfiable. The current presets pass, as checked against the bundle. If one does not, fix the
    data and bump `revision`.
- Tests (`internal/resolve/resolve_test.go`, table-driven):
  - Every real chain listed in the Overview, both directions, against the real 10.16.0 bundle via `model.Versions`:
    enabling `market.local` from an empty state yields `contract.tmforum` (requires, because `market.local`);
    enabling `contract.management` yields `contract.tmforum` and `access.policies`; disabling `access.policies` with
    `contract.management`, `data.external` and `consent.provider` on lists all three as `requiredBy`; disabling
    `contract.tmforum` with `contract.management` and `market.local` on lists both; disabling `identity.issuer` with
    `identity.wallets` and `identity.eidas` on lists both.
  - Transitive chains and a `requires` cycle (A→B→C→A), a conflict reached through a pulled-in requirement, a conflict
    whose loser has dependants, idempotence (toggling to the current state yields no changes), a determinism check
    (same result over repeated calls with maps in random order) and `Settle` precedence rows. These use a fixture
    bundle in `testdata/` loaded through the normal model loader.
  - `Settle` rows, one per step above, each asserting that no fixed entry changed:
    - A fixed-off requirement with a non-fixed requirer turns the requirer off.
    - A fixed-on feature whose requirement is fixed off leaves both as recorded and yields an `Unresolved` `requires`
      pair. A real-bundle row covers `contract.management` user-on with `contract.tmforum` loaded-off.
    - A fixed-on A requires a non-fixed B, which requires a fixed-off C: B stays on, and `Unresolved` holds (B, C).
    - A fixed-on feature against a non-fixed conflicting one turns the latter and its dependants off.
    - Two fixed-on conflicting features yield an `Unresolved` `conflicts` pair.
- Acceptance: `go test ./internal/resolve/... ./internal/model/...` green; `make lint` green; the layering test passes.

### Step 2: Profile integration — `dependency` source, preview/confirm toggle, preset settling, kept answers
Wire the resolver into `internal/profile` so every write of `p.Features` goes through it.

- `role.go`: add `SourceDependency FeatureSource = "dependency"` to the constants and `knownSources`, so the profile
  stays `format: 1`. `validateRole` allows `dependency` (like `user`/`loaded`) to enable a not-offered feature.
- `choices.go`: replace `SetFeature` with
  `ToggleFeature(bundles, id string, on, confirm bool, loaded map[string]bool) (Profile, resolve.Resolution, error)`:
  - It keeps today's errors (`ErrUnknownFeature`, `ErrFeatureOfOtherChart`, `ErrFeatureExcluded`), and pulling in a
    feature of another chart is refused the same way.
  - It builds the effective state with `effectiveState` and calls `Graph.Toggle`. `id` gets `source: user`, and every
    other change gets `source: dependency` with its new `Enabled`.
  - `loaded` is the same map `ApplyPreset` gets (the server's `loadedToggles`, nil without a loaded file). The kept
    values passed to `Consent` are `loaded`, plus each recorded `source: loaded` entry whose id `loaded` lacks (a
    profile opened without its values file). So a pulled-in requirement that flips a file-set toggle, recorded or
    an unrecorded not-offered `false`, needs consent like a turn-off does.
  - When `len(res.Consent(kept)) > 0 && !confirm`, it returns **p itself, unchanged** with the resolution: that is the
    preview. Cancelling therefore changes nothing.
  - It never touches `Answers`, `Open`, `Infrastructure` or any other field. Update the caller in
    `internal/server/role.go` (Step 4 adds the API fields; until then pass `confirm: true` there to keep today's
    behaviour).
- `FeatureChoice` gains `RequiredBy []string`, the on features that directly require it (from
  `Graph.RequiredBy`), so the UI can word "on because X needs it" for a `dependency` row. `Deliberate` stays as it is:
  a `dependency` state that differs from the preset is deliberate.
- `ApplyPreset` (role.go): after it builds `features` (order below), it runs
  `Graph.Settle` with the exclusion of the target bundle and `fixed` = the user entries plus **every** id of the
  `loaded` argument, true or false. A loaded `false` for a `not-offered` feature is never recorded as an entry
  (`role.go`, `case o != model.OfferNotOffered || loaded[id]`), but it is still the user's file speaking, so it must be
  fixed too. Otherwise Settle could pull it on as `dependency` and its `renders` would overwrite a key the file set.
  The server passes `loadedToggles` on every re-apply, so the map is always at hand. Settled changes are
  recorded as `source: dependency`. They only ever touch preset or dependency entries, because Settle leaves fixed
  entries alone, so a `user`/`loaded` entry keeps its source and state across every re-apply.
  - A confirmed toggle may override a loaded value, and that override must survive a re-apply. Examples: turning
    `contract.management` on over a loaded `contract.tmforum` off pulls it on, and turning a loaded-on
    `contract.tmforum` off pushes a loaded-on `market.local` off. Both become `dependency` entries, and both needed
    consent in `ToggleFeature` (the first because it overrides a file-set toggle, the second because it turns a
    feature off). Rule: a `dependency` entry whose id is in `loaded` with a different value is that confirmed
    override. It is carried across the re-apply and is fixed with its own state, which beats `loaded[id]`. This also
    covers an unrecorded not-offered `false` such as consumer `access.policies`.
  - Every other `dependency` entry (not in `loaded`, or equal to it) is dropped, and the settle re-derives it from
    the user and loaded entries it followed from.
  - Build order: preset, then loaded, then kept dependency overrides, then kept user toggles. `fixed` takes each id's
    resulting state.
  Return the settle changes so `RoleChange` can carry them: add
  `RoleChange.Resolved []resolve.Change` in `rolechange.go`, and list a `dependency` feature that keeps its state under
  `Kept` like a user one.
- Tests (`choices_test.go`, `role_test.go`, `rolechange_test.go`, table-driven):
  - For each Step 1 chain, `ToggleFeature` with `confirm` true records the right sources and states.
  - Disabling a required feature without `confirm`: `profile.Encode` bytes of the result equal those of the input, and
    the returned resolution lists the dependants.
  - Overriding a file-set toggle without `confirm` is a preview too, one row each: `provider` with a loaded
    `contract.tmforum` off (recorded `source: loaded`), user turns `contract.management` on; the same with `loaded`
    nil, so only the recorded entry tells; `consumer` with a synthetic loaded `access.policies` off (unrecorded), user
    turns `data.external` on. Each returns the input's `profile.Encode` bytes and a `Consent` holding the pulled-in
    requirement. Control rows needing no consent: `contract.management` on with `contract.tmforum` loaded on, and with
    no loaded file.
  - Re-enabling keeps the answers. Take a profile with answers (e.g. `host.marketplace`), a mongo
    `infrastructure` choice and an open question. Disable `market.local`, confirm, re-enable: `Answers`, `Open` and
    `Infrastructure` are deep-equal to the start, and the render (`internal/render` features test) of the round trip
    equals the original.
  - A property-style table over every role × a set of user toggles: after `ApplyPreset` every `user`/`loaded` entry is
    unchanged (state and source), and the effective state satisfies every `requires` and `conflicts` except the pairs
    in `Unresolved`.
  - ToggleFeature (confirm) then ApplyPreset (same role, same `loaded`), one row per override direction:
    - `provider` with loaded `contract.tmforum` off, user turns `contract.management` on;
    - `provider` with loaded `contract.tmforum` and `market.local` on, user turns `contract.tmforum` off;
    - `consumer` with a synthetic loaded `access.policies` off (unrecorded), user turns `data.external` on.
    The effective state equals the state after the toggle and `Unresolved` is empty, also after a second re-apply. After
    a switch to another role of the same chart, the overriding entry keeps its source and state.
  - Role `consumer` with a loaded `data.external` on and a loaded `access.policies` off (not-offered, so not recorded).
    The real loader cannot produce this pair, because neither feature has a `kind: toggle` recognize rule. The test
    passes the `loaded` map to `ApplyPreset` directly and says so in a comment:
    `access.policies` stays off with no entry, `data.external` stays loaded-on, and `Unresolved` holds
    (`data.external`, `access.policies`, `requires`).
  - Role `provider` with a loaded `contract.tmforum` off (`tm-forum-api.enabled: false`) and a user
    `contract.management` on: both entries keep their source and state, also after a second re-apply, and
    `Unresolved` holds (`contract.management`, `contract.tmforum`, `requires`). Neither becomes `dependency`.
  - Open/save validation accepts `source: dependency` and refuses an unknown source as before.
- Acceptance: `go test ./internal/profile/... ./internal/render/... ./internal/server/...` green; `make lint` green.

### Step 3: `needs` and consistency findings that link Stage 4
Report what the resolver cannot fix by itself, in `internal/check`, as data-driven rule kinds. Never switch a mode.

- Core helper in `internal/check` (it may import `ownership`, which `profile` cannot):
  `Unmet(b, cat model.Bundle, p profile.Profile, v render.Values) []Need`, where
  `Need{Feature, Dependency string; Reason NeedReason}`. Reason `off` means the feature is on (`p.FeatureOn`) and the
  dependency has no chosen mode, no `chartDefault` in force and no `impliedBy` in force (below). As in
  `mongo-for-local-marketplace`, a loaded owner switch does not count; reuse the `chartDefault` half of
  `ownership.EffectiveMode` (extract a small exported helper there, e.g. `ownership.DefaultMode`, instead of
  duplicating it). Reason `excluded` means the feature was deliberately turned on (a recorded entry with source `user`, `loaded` or
  `dependency`), but a chosen mode's `Excluded` turns it off. That is "set to a mode it cannot use", e.g.
  `identity.wallets` user-on with `keycloak: external`. `preset` entries do not count: `identity.issuer` is `required` in
  every DSC role and keycloak `external` excludes it by design, so counting the preset would warn on every supported
  external Keycloak, with only a mode change to clear it.
  Results come in catalogue order, then by dependency id.
- A dependency a feature deploys itself, as data: `model.Dependency` gains `impliedBy {mode, features}`. While the
  dependency's mode is unset and one of `features` is on, the dependency runs in `mode`, because the feature's own
  `renders` deploy it. In the bundle, `otlp` gets `impliedBy: {mode: bundled, features: [obs.tracing]}`, and its comment
  is updated to match. Feature state is enough here and the rendered tree is not needed: `obs.tracing` owns
  `opentelemetry-collector`, so its render always writes the switch. `ownership.DefaultMode` returns the
  `chartDefault` mode and then the `impliedBy` mode. Two rules about who uses it:
  - `EffectiveMode` uses it too, so Stage 4 shows the mode the chart really runs.
  - The ownership rules are unaffected: they only judge `clusterWide` dependencies, and the model check refuses
    `impliedBy` on a cluster-wide dependency.
  The model check (`checkOwnership` or a sibling) also refuses `impliedBy` when:
  - its mode is not a mode of the dependency;
  - a feature is unknown, or does not list the dependency in `needs`;
  - the mode writes a const `false` to a path one of the features `renders` true.
  `vault` and `mongo` declare nothing, so `dsp.edc`/`market.local` with the mode unset stay errors.
- New rule kinds in `internal/model/checkrules.go`. As with `distinct`/`memoryLimit`, each is a new `CheckRule` field
  counted by its kind validation, and messages are templates rendered by `RenderMessage`. Bundle data goes in
  `model/10.16.0/bundle.yaml` `rules:` (bump `revision`):
  - `needs: {reason: off|excluded}`: two rules of this kind, each with the single `severity` `CheckRule` already has.
    No second severity field is added. `feature-needs-dependency` (`needs: {reason: off}`, severity `error`) and
    `feature-dependency-excluded` (`needs: {reason: excluded}`, severity `warning`) both use stage `infrastructure`.
    This mirrors the `clusterWideOwner`/`clusterWideOwnerUnverified` pair, which also splits one check by severity.
    Each message template names the feature and dependency titles (`{{ .feature }}`, `{{ .dependency }}`). The model
    check refuses a reason other than `off`/`excluded`. Each finding's `field` is `infrastructure.<dep>`, so Review's
    existing stage link lands on Stage 4 at that dependency, and its `doc` is the dependency's `doc`. It replaces
    `mongo-for-local-marketplace`:
    delete that rule and move its tests (`internal/check/mongo_test.go`) to the new rule. Step 6 updates its mentions in
    `config-tool/README.md` and `FEATURE_MODEL.md`; ADR 0027 stays as history.
  - `featureConsistency: {}`: one rule (`feature-unsatisfied`, error, stage `features`). It reports a `requires` that
    is not met, or a conflicting pair both on, in the effective state. It runs `Graph.Settle` over the full effective
    state (`p.FeatureStates`, which covers every catalogue feature) with **every** catalogue feature fixed, and reports
    one finding per `Unresolved` pair. Fixing only the recorded entries is not enough: an unrecorded not-offered feature
    is off in the effective state and in the render, but Settle would quietly pull it on and report nothing.
    Contradictory entries produce one: user or loaded choices `Settle` refuses to override, an unrecorded requirement of
    a user toggle, or a hand-edited profile.
  - The model check refuses an unknown kind, a kind without its message, or `needs` ids that are not dependencies of
    the bundle (already checked for features; keep it).
- `check.Evaluate` dispatches both kinds, so `POST /api/render`, `generate` and Review see them with no extra wiring.
  Error findings block `generate` as today.
- Tests (`internal/check/needs_test.go`, table-driven): `market.local` on with mongo unset → error naming `MongoDB`,
  field `infrastructure.mongo`, stage `infrastructure`. Same with mongo `bundled`/`cluster`/`external` → no finding.
  `identity.issuer` on with postgres unset and the chart default in force → none. Postgres off because the loaded file
  sets `decentralizedIam.vcAuthentication.postgres-operator.enabled: false` with no mode → error. `market.local` off
  → none. `obs.tracing` on with otlp unset → none (`impliedBy`). `obs.tracing` on with otlp `external` → none.
  `dsp.edc` on with vault unset → error naming the secret store, field `infrastructure.vault`. `identity.wallets`
  user-on and `keycloak: external` → the `feature-dependency-excluded` warning. `keycloak: external` with the untouched
  preset (`identity.issuer` recorded on as `preset`) → no finding. Further rows:
  - A fixture profile with a broken `requires` → `feature-unsatisfied`.
  - A user `contract.management` on with a loaded `contract.tmforum` off → `feature-unsatisfied`.
  - Role `consumer`, user `data.external` on, `access.policies` unrecorded (not-offered) → `feature-unsatisfied`.
  - Model-check rows: `impliedBy` with an unknown mode, with a feature that does not need the dependency, and on a
    cluster-wide dependency are each refused. A `needs` rule with an unknown reason is refused.
  - `ownership.EffectiveMode` for otlp unset with `obs.tracing` on yields `bundled`.
- Acceptance: `go test ./...` green (including `internal/model` bundle and doc-link tests); `make lint` green.

### Step 4: Server API — preview/confirm on `POST /api/features`, needs status, preset resolution
Expose Steps 2 and 3 through the loopback API in `internal/server/role.go`, with no server state.

- `handleFeatures` passes `loadedToggles(res)` to `ToggleFeature`, as `handlePreset` already does for `ApplyPreset`.
- `featureToggle` gains `Confirm bool` (`json:"confirm"`). `featuresResponse` gains `Resolution *resolutionBody`
  (null without a toggle) with `changes: [{feature, on, because, relation}]` and `needsConsent bool`. When consent is
  needed and not given, the response's `profile` is the request profile as prepared (`prepareProfile`), and the server
  writes nothing.
- `FeatureChoice` JSON gains `requiredBy` (Step 2) and `needs: [{dependency, mode, met, reason}]` per feature. `mode` is
  the effective mode or empty. `needs` is computed in the handler through `check.Unmet` (plus the effective modes) over
  the loaded values the server already holds, as `POST /api/render` does.
- `presetResponse.change` carries `resolved` (Step 2's `RoleChange.Resolved`).
- Map errors as today (422 for refused toggles). Update `ui/src/api/features.ts`, `ui/src/api/preset` (or wherever the
  preset client lives) and `ui/src/state/answers.ts` (`FeatureSource` gains `'dependency'`) types in the same step, so the
  TypeScript build stays green.
- Tests (`internal/server/role_test.go`, table-driven over `httptest`):
  - Disabling `access.policies` without `confirm` returns `needsConsent: true`, the dependants, and a `profile` whose
    JSON bytes equal those of the request profile after preparation (assert on the bytes).
  - With a loaded values file that sets `tm-forum-api.enabled: false`, enabling `contract.management` without
    `confirm` returns `needsConsent: true` with `contract.tmforum` as a `requires` change and the prepared profile
    bytes unchanged; with `confirm` it records `contract.tmforum` on as `source: dependency`.
  - With `confirm` the dependants are off with `source: dependency`.
  - Enabling `market.local` returns `contract.tmforum` as a `requires` change, and the `needs` entry for `mongo` has
    `met: false` while mongo is unset.
  - A preset re-apply carries `resolved`.
  - `ui/src/api/features.test.ts` covers the new fields.
- Acceptance: `go test ./...`, `npm test`, `make lint` green.

### Step 5: Stage 5 UI — explanation line, dependants and conflict dialogs, Stage 4 link
Make the resolver visible in `ui/src/stages/Features.tsx`. Copy goes in `featuresText.ts` and follows MOCKUPS.md § S5
(the "Turn off TMForum contract APIs?" dialog).

- Toggle flow: `send` posts without `confirm`. If the response has `needsConsent`, open a `ConfirmDialog` and do **not**
  dispatch. Confirming re-sends the same toggle with `confirm: true`; cancelling closes the dialog and leaves the store,
  `features.current` and the choices untouched.
  - The existing "turn off a recommended feature" dialog merges into this one, so only one dialog appears: the
    consequence (or summary) first, then the dependants.
  - Dialog copy: title `Turn off <title>?`, body "<A> and <B> need it. Turning it off turns those off too.",
    "Their configuration is kept, in case you turn them back on.", confirm label `Turn off all <n>` (or
    `Turn it off` without dependants), cancel `Cancel`/`Keep it on`.
- Conflict dialog: turning on a feature that conflicts with an on one asks "<X> cannot run together with <Y>. Turning
  <X> on turns <Y> off." Confirm `Turn on <X>`, cancel leaves both as they were.
- Override dialog: when a consent change moves a feature away from its loaded value, the dialog says so, e.g.
  "Your values file turns <Y> off. <X> needs it, so turning <X> on turns <Y> on and changes that setting." Confirm
  `Turn on <X>`, cancel leaves everything as it was. The UI tells it from the other cases by the change's relation
  (`requires`) and on-state; one dialog lists all consent changes of a toggle.
- Explanation line: after a confirmed or automatic toggle, a `role="status"` line under the toggled row says what
  changed and why, e.g. "Contract management needs TMForum contract APIs and Policy enforcement — both turned on."
  Each row with `source: dependency` and on shows a persistent hint "On because <requiredBy titles> need(s) it". Every
  string is built from UI copy plus bundle titles.
- Needs line: for each `needs` entry with `met: false`, the row shows "needs <dependency title> — <reason text>" with a
  `Stage 4` link button (`goTo` Infrastructure, as the excluded hint already does). It sits next to the existing badge,
  not instead of it.
- `RoleChangeSummary.tsx`/`roleChangeText.ts`: list `resolved` changes ("<X> turned on because <Y> needs it").
- Tests (Vitest, `Features.test.tsx`, `featuresText.test.ts`, `RoleChangeSummary.test.tsx`, with mocked API, table-driven
  via `it.each`):
  - Enabling `market.local` shows the explanation naming TMForum contract APIs.
  - Disabling `contract.tmforum` opens the dialog listing both dependants. Cancel → no `featuresChanged` dispatch and the
    request count is 1. Confirm → second request with `confirm: true`.
  - The conflict dialog, from a mocked conflicting catalogue.
  - The override dialog: a mocked `needsConsent` response for `contract.management` with a `requires` change of
    `contract.tmforum` names the values file. Cancel → no dispatch; Confirm → second request with `confirm: true`.
  - The unmet needs line, whose Stage 4 link dispatches `goTo`.
  - The dialog traps focus (reuse `ConfirmDialog`).
- Acceptance: `make ui`, `npm test`, `make lint`, `go test ./...` green.

### Step 6: Documentation — ADR 0033, feature model, README, AGENTS.md
- `doc/adr/0033-config-tool-feature-resolution.md` (ADR format of 0032). Decisions:
  - The resolver is pure core, sitting between model and profile.
  - The `dependency` source, and why pulled-in features are not dropped automatically.
  - Preview without side effects plus `confirm`, so cancel is a no-op by construction. Consent is asked for every
    change that turns a feature off and for every change that overrides a toggle the loaded file set; the toggled
    feature itself never needs it.
  - The `Settle` precedence: user/loaded entries are never changed, and they beat preset entries. Contradictions
    between fixed entries, on `requires` and `conflicts` alike, stay as recorded and are reported as
    `feature-unsatisfied`. Every loaded toggle is fixed, also a not-offered `false` that is not recorded, and the
    consistency check fixes every catalogue feature of the effective state. The alternative of forcing a requirement on was rejected: it loses the user's or the loaded
    file's choice.
  - A toggle overrides a loaded value only after consent, and `ToggleFeature` gets the loaded toggles for that, so it
    sees an unrecorded not-offered `false` too. The resulting `dependency` entry is kept across a re-apply and fixed
    only when it differs from the loaded value, so `ToggleFeature` and `ApplyPreset` agree. Writing such overrides as
    `user` was rejected: the user clicked another feature, and the row would lose its "on because" explanation.
  - Preset satisfiability enforced by the bundle check.
  - The `needs` definition of "off": no mode, no chart default in force and no `impliedBy` in force; a loaded owner
    switch does not count. `impliedBy` covers a feature that deploys its own dependency (`obs.tracing`/`otlp`).
  - The definition of "a mode it cannot use": a feature deliberately on (source user, loaded or dependency, never
    preset) that the mode excludes. The tool never switches a
    mode.
  - The `needs` rule kind, as two rules split by reason and severity, replaces `mongo-for-local-marketplace`. Answers
    are untouched by toggles.
  - Alternatives considered.
  Add it to `doc/adr/README.md` (range "ADRs 0009 to 0033").
- `doc/config-tool/FEATURE_MODEL.md`: a "Resolving toggles" subsection under the feature catalogue (relations table,
  consent rule, example chains). `doc/config-tool/USER_JOURNEY.md` Stage 5: link the ADR.
- `config-tool/README.md`: Stage 5 behaviour, the new API fields of `POST /api/features`, the `dependency` source in the
  profile format section, the new rule kinds.
- `AGENTS.md`: change the US-5.2 line from *planned* to *shipped*. Correct it where the implementation deviated; at
  least add `impliedBy` to "no mode, no chart default", and state that Settle never overrides user/loaded entries
  and that a `dependency` entry overriding a loaded value survives a re-apply. Its "until a change that turns features
  off is confirmed" becomes "until a change that turns features off or overrides a loaded toggle is confirmed".
- Run `.github/scripts/check-links.sh` (or at least confirm that every new relative link resolves), then
  `go test ./...` (the doc-link tests in `internal/model`), `npm test` and `make lint`.
- Acceptance: every acceptance criterion of the ticket is traceable to a test named in Steps 1–5; docs and links green.
