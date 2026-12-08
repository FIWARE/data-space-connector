# 0042 - Features write declared leaves, share Stage 5's state, defer to mode targets, and name only keys their chart declares

**Status:** Accepted
**Date:** 2026-12-02
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md)
**Amends:** [ADR 0034](0034-config-tool-resource-profile.md) (§ 6)

## Context

US-5.1 (#137) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md). E2 ([ADR 0027](0027-config-tool-role-presets.md)
to [ADR 0029](0029-config-tool-role-change.md)) shipped the catalogue ids, the presets and the Stage 5 toggles, but a
feature still writes nothing. Its `keys` name the subtrees it owns. Load, the Stage 4 exclusions
([ADR 0040](0040-config-tool-external-dependencies.md)) and `provider_test.go` read them. A subtree is not a value
to write, though. Several features share a switch (`grafana.enabled` belongs to `obs.traceStore` and `obs.metrics`,
`contract-management.enabled` to `contract.management` and `market.central`), and some Stage 4 modes write the same
switch as a feature. The role guide's matrix also marks components *Required*, which the presets cannot express.

## Decision

### 1. `keys` keeps its meaning, `renders` is new

`keys` stays the list of owned subtrees. A new `renders: [{path, value, whenDisabled, off}]` lists the leaves the
feature writes. `whenDisabled` is `omit` (the default) or `render`, and `off` is the value written while the feature
is off. `off` is set exactly when `whenDisabled: render`. The bundle check refuses a render path that is not a scalar
leaf, that is not under one of the feature's own `keys`, or that nests within another render path of the same chart.

### 2. The render rule

An enabled, non-excluded feature writes `value` at each render path. A disabled feature writes nothing, except at a
`whenDisabled: render` path, where it writes `off`. When several features own a path, it takes `value` if any owner
is on. It takes `off` only if every owner is off and every owner says `render`; otherwise nothing is written. All
owners must agree on `value` and `off`, and owners group by `(chart, path)`: `consent-facade` exists in both charts,
and the two are unrelated.

- **Chart scope.** Only features of the target chart render, so a connector never gets `trusted-issuers-list.enabled`.
  Features come from the role catalogue (`profile.CatalogueBundle`), because the trust-anchor bundle has no
  `features:`. The exclusions come from the target bundle.
- **One notion of on.** On and off are `effectiveState` from `internal/profile/choices.go`, which the toggles and the
  role-change summary already share ([ADR 0029](0029-config-tool-role-change.md)). A recorded feature is what it
  records. An unrecorded one takes its preset: on exactly when the offer `Recommends()`. That covers a profile saved
  with an older bundle revision. An excluded feature is off. The L2 checks and the prerequisites read the same state:
  `p.FeatureOn(cat, b)`, behind `FeaturesOn`, `FeatureEnabled` and `DependencyGated`, runs `effectiveState` over the
  role catalogue. Without a role in the catalogue only a recorded state counts.
- **No role, no render.** With no role chosen, features render nothing at all, so the chart defaults stand.
- **Mode targets win.** When a Stage 4 mode excludes an owner, the path renders nothing from features; the mode owns
  it. When an active mode target writes the same path as a feature, the mode's value stands: `obs.tracing` with
  `otlp: external` writes `opentelemetry-collector.enabled: false`. The bundle check allows only these two overlaps,
  and only at the exact path.

### 3. Every feature path exists in its chart

`model.ChartKeys` (core, pure, built from a chart directory's files) answers `Has(path)`. The path resolves through
`values.schema.json` `properties`, list `items` included. At a node that takes keys it does not list
(`additionalProperties: true`, every subchart alias), the path is looked up in the chart's `values.yaml` and in its
`Chart.yaml` `condition:` paths and their prefixes. `charts/trust-anchor` ships no schema, so its paths resolve
against `values.yaml` and the conditions only. Generating one for it would change behaviour for its users.

A Go test checks every `keys` entry and `renders[].path` of each chart's latest bundle against `charts/<chart>/`, and
fails with `feature <id>: chart key <path> not in charts/<chart>; fix the path in model/<version>/bundle.yaml, or, if only a subchart's own values declare it, add a SubchartOnlyKeys row in internal/model/chartkeys.go`. Older bundles are
skipped, because the repository only holds the current charts. A key set only in a subchart's own values goes in the
`model.SubchartOnlyKeys` table, which names the subchart, the version the key was checked against and its default. A second test
fails a row that `ChartKeys` resolves by now. US-11.6 will reuse `ChartKeys` from CI.

### 4. Offer `required`

The presets gain the offer `required`. It behaves like `recommended` everywhere: the preset enables it, *Custom* may
not use it, and turning it off shows the consequence dialog. `Offer.Recommends()` replaces every comparison with
`recommended`. A feature is `required` for a role exactly when the matrix in
[`../deployment-integration/roles/README.md`](../deployment-integration/roles/README.md) marks a component mapped to
it *Required*. The matrix test enforces this. The badge reads *required*, *recommended*, *optional* or *not offered
for <Role>*. With no role it reads *optional*. The core returns only the offer, and the copy is the UI's
([ADR 0028](0028-config-tool-deliberate-choices.md)).

### 5. Deployment follows the switches

`internal/check` decides whether a component deploys from its `enabledKeys`: the rendered leaf, else the loaded
value, else the chart default ([ADR 0034](0034-config-tool-resource-profile.md) § 6). Once features render their
switches, a feature that is off writes `off`, and its components drop out of `java-memory-limit`, `ca-coverage` and
`no-proxy-coverage`. A warning about a component that does not deploy is noise. `check` needs no code change. With no
role chosen nothing renders, and the findings stay as before.

## Consequences

- A Consumer actually drops Scorpio, TMForum and contract management: their unrecorded `not-offered` features are off
  and write `off`.
- What Stage 5 shows, what the role-change summary lists and what the render writes cannot drift apart.
- A misspelt or removed chart key fails the model tests, not a user's `helm install`.
- A subchart bump can invalidate a `SubchartOnlyKeys` row without a failing test; the row names the version to re-check.
- A bundle author has to declare each written leaf twice, once as an owned subtree in `keys` and once as a
  `renders` path. The check ties the two together.

## Alternatives

- **Write `<key>.enabled` for every owned key.** Several keys are not subcharts (`keycloak.realm.wallets`), and some
  switches are not named `enabled`.
- **Turn `keys` into the written leaves.** Load and the exclusions need the owned subtrees, and they would lose them.
- **A render rule of its own.** It would drift from the toggles the user sees, as the recorded-only rule of
  `p.FeatureEnabled` did for unrecorded features before it moved onto `effectiveState`.
- **Generate a schema for the trust-anchor chart.** It would start refusing keys that its users set today.
- **Pull the subcharts in the test.** That needs network access in `go test`, against the rule that tests never reach
  the network.
