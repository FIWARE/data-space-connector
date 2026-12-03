# 0033 - Resolve feature toggles over requires and conflicts in a pure core, ask before turning off or overriding the file, and send unmet needs to Stage 4

**Status:** Accepted
**Date:** 2026-12-03
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#resolving-toggles)
**Amends:** [ADR 0027](0027-config-tool-databases.md) (§ 7)

## Context

US-5.2 (#138) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md). [ADR 0032](0032-config-tool-feature-catalogue.md)
made features write their switches, but a Stage 5 toggle still recorded one `source: user` state and nothing else. A
user could turn `contract.management` on without `contract.tmforum`, or `access.policies` off under `data.external`,
and generate values that cannot start. The catalogue already declares `requires`, `conflicts` and `needs`
([ADR 0032](0032-config-tool-feature-catalogue.md)); nothing read them. A feature that needs a Stage 4 dependency with
no mode chosen was only caught for `market.local` (`mongo-for-local-marketplace`).

## Decision

### 1. A pure resolver between model and profile

Core package `internal/resolve` imports only `internal/model`. It sees plain `map[string]bool` states, never profiles
or sources, so `internal/profile` calls it without a cycle, and the UI, the CLI and the checks share one closure.
`NewGraph` builds the forward `requires` edges, their reverse and the symmetric `conflicts` once per catalogue.

- `Toggle(state, excluded, id, on)`: on pulls in the transitive `requires` closure and pushes out every on feature that
  conflicts with a newly-on one, together with the on features that need it. Off pushes out every on feature that
  transitively requires `id`. An excluded feature is never pulled in.
- Each consequence is a `Change{feature, on, because, relation}` with relation `requires`, `requiredBy` or `conflicts`.
  `because` is the direct parent in the chain, so the UI can say "Contract management needs TMForum contract APIs".
  `Changes` never lists the toggled feature itself.
- The input is never mutated; visited sets make it cycle-safe; BFS runs in catalogue order and `Changes` are sorted by
  catalogue position, so the result is deterministic.

The bundle check refuses a feature whose `requires` closure holds two features that conflict with each other or with
it, and a role whose recommended set (`Offer.Recommends()`) is not closed under `requires` or not free of conflicts.
So a preset on its own is always satisfiable.

### 2. The `dependency` source, and no automatic drop

A feature the resolver moved is recorded as `source: dependency` (the profile stays `format: 1`); the toggled feature
gets `source: user`. Like `user` and `loaded`, `dependency` may enable a not-offered feature. Stage 5 shows such a row
with "On because <requirers> need(s) it", from `FeatureChoice.RequiredBy`.

A feature pulled in as `dependency` stays on when its requirer is turned off. The tool cannot tell whether the user
now wants it for itself, and turning it off silently would drop a component the user saw being turned on. The
explanation line says why it is on, and the user turns it off with one click.

### 3. Preview without side effects, then `confirm`

`ToggleFeature(bundles, id, on, confirm, loaded)` returns **the input profile itself** plus the resolution while a
change needs consent and `confirm` is false. `POST /api/features` is stateless, so cancelling is a no-op by
construction: there is nothing to roll back. Consent (`Resolution.Consent(kept)`) is asked for

- every change that turns a feature off (`requiredBy`, `conflicts`), and
- every change that moves a feature away from a toggle the loaded file set. `kept` is the server's loaded toggles,
  plus each recorded `source: loaded` entry they lack (a profile opened without its values file). The loaded toggles
  include an unrecorded not-offered `false`, so pulling such a feature on asks too.

The toggled feature itself never needs consent: the click is the consent. Pulling in a requirement that changes no
file-set toggle applies at once and is explained in the line under the row.

### 4. `Settle`: fixed entries are never moved

`Settle(state, fixed, excluded)` makes a state satisfy `requires` and `conflicts` wherever that moves no fixed entry.
One pass: a fixed-off feature pushes out its non-fixed requirers; every on feature pulls in its closure, which stops at
a fixed-off one; a feature that is fixed on, or that a fixed-on feature stands behind, beats a conflicting feature that
is neither. A requirement pulled in only for a conflict loser goes off again.

What the fixed entries contradict among themselves stays as recorded and comes back as `Unresolved{feature, other,
relation}`, on `requires` and `conflicts` alike, as does a conflict the input held that no fixed-on feature decides.
Examples: a user `contract.management` on next to a loaded `contract.tmforum` off; a consumer file with
`data.external` on and the not-offered `access.policies` off. The rule `feature-unsatisfied` (§ 7) reports each pair,
and the user settles it in Stage 5.

`ApplyPreset` settles through it with `fixed` = every user entry plus **every** id of the loaded toggles, true or false.
A loaded `false` for a not-offered feature is never recorded as an entry, but it is still the user's file speaking;
were it not fixed, Settle could pull it on and its `renders` would overwrite a key the file set. Settled changes are
recorded as `dependency` and come back as `RoleChange.Resolved`, so the role-change summary explains them. Build order:
preset, loaded, kept dependency overrides (§ 5), user toggles.

### 5. A confirmed override of a loaded toggle survives a re-apply

`ToggleFeature` gets the loaded toggles (§ 3), so it overrides a file-set value only after consent, also an unrecorded
not-offered `false`. The override is recorded as `dependency`. `ApplyPreset` keeps a `dependency` entry across a
re-apply exactly when its id is among the loaded toggles with a different value, and fixes it with its own state, which
beats the loaded value. Every other `dependency` entry is dropped and re-derived by the settle. So a toggle followed by
a re-apply of the same role yields the same state, and the override survives a role switch within the chart.

### 6. `needs`: "off" and "a mode it cannot use"

Core `check.Unmet` yields `Need{feature, dependency, reason}` in catalogue order, then by dependency id:

- **`off`**: the feature is on and the dependency has no chosen mode, no `chartDefault` in force and no `impliedBy` in
  force. A loaded owner switch does not count, as before: the tool does not take the mode choice from the file.
- **`excluded`**: the feature is deliberately on (a recorded `user`, `loaded` or `dependency` entry) and a chosen mode
  excludes it, e.g. `identity.wallets` user-on with `keycloak: external`. A `preset` entry does not count:
  `identity.issuer` is required in every connector role and an external Keycloak excludes it by design.

`model.Dependency` gains `impliedBy: {mode, features}` for a feature that deploys its own dependency. While the mode is
unset and one of `features` is on, the dependency runs in `mode`. `otlp` declares `{mode: bundled, features:
[obs.tracing]}`: the feature renders `opentelemetry-collector.enabled: true` and `bundled` writes nothing.
`chartDefault` cannot say this, because the chart's own default is `false`. `ownership.DefaultMode` returns the
`chartDefault` mode, then the `impliedBy` mode; `EffectiveMode` uses it too, so Stage 4 shows the mode the chart really
runs. The bundle check refuses `impliedBy` with an unknown mode, with a feature that does not list the dependency in
`needs`, on a cluster-wide dependency, and where the mode writes `false` to a path a listed feature renders `true`.
`vault` and `mongo` declare none: their unset mode really is off.

The tool never switches a mode. A need is reported, with a link to Stage 4 at that dependency.

### 7. Rule kinds `needs` and `featureConsistency`

- `needs: {reason: off|excluded}`, two rules split by reason and severity, like `clusterWideOwner` and its
  `-Unverified` twin: `feature-needs-dependency` (error) and `feature-dependency-excluded` (warning), both stage
  `infrastructure`, field `infrastructure.<dep>`, `doc` the dependency's doc. Messages use `{{ .feature }}` and
  `{{ .dependency }}` (titles). They replace `mongo-for-local-marketplace` from ADR 0027 § 7, which is the `off` case
  for `market.local` and `mongo`.
- `featureConsistency: {conflictMessage}`, one rule `feature-unsatisfied` (error, stage `features`). It runs `Settle`
  over the full effective state with every catalogue feature fixed and reports one finding per `Unresolved` pair.
  Fixing only the recorded entries would let Settle quietly pull an unrecorded not-offered feature on and report
  nothing, while the render leaves it off.

Both are dispatched by `check.Evaluate`, so `POST /api/render`, Review and `generate` see them without extra wiring.
Toggles never touch `answers`, `open` or `infrastructure`, so a feature turned off and on again finds its
configuration where it left it.

## Consequences

- Stage 5 can no longer produce a state that breaks a `requires` or a conflict without an error finding saying so.
- Every change beyond the click is explained, either in the dialog before it or in the line under the row after it.
- A user who confirmed an override of a loaded toggle keeps it; a user who did not keeps the file's value.
- Features pulled in stay on until the user turns them off, so a configuration may carry a feature nobody needs now.
- A bundle author who adds `conflicts` has to keep every preset satisfiable; the bundle check says which one is not.
- `mongo-for-local-marketplace` is gone; scripts that matched its id need `feature-needs-dependency`.

## Alternatives

- **Resolve in the UI.** The CLI and the checks would need a second copy, and the two would drift.
- **Resolve inside `internal/profile`.** It would mix sources into the graph walk, and `internal/check` could not reuse
  `Settle` for the consistency rule without dragging sources along.
- **Drop pulled-in features when their requirer goes off.** It turns off components the user saw being turned on,
  without asking. Asking instead adds a dialog to every turn-off.
- **Undo on cancel.** A server-side pending state or an undo stack, where a stateless preview makes cancel free.
- **Force a requirement on over a fixed entry in Settle.** It loses the user's or the loaded file's choice and writes
  over a key the file set.
- **Record a pulled-in override as `user`.** The user clicked another feature, and the row would lose its "On because"
  explanation.
- **Count a loaded owner switch as a mode.** The tool would take the Stage 4 choice from the file, which load does
  not do ([ADR 0026](0026-config-tool-infrastructure-modes.md), [ADR 0027](0027-config-tool-databases.md) § 7).
- **Count `preset` entries for `excluded`.** Every supported external Keycloak would warn, with only a mode change to
  clear it.
