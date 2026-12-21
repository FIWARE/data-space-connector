# 0049 - Validation runs in three independent layers (schema, rules, render) that report one finding shape

**Status:** Accepted
**Date:** 2026-12-18
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#validation-rules)
**Amends:** [ADR 0019](0019-config-tool-stack.md) and [`TECH_STACK.md`](../config-tool/TECH_STACK.md#libraries)
(Helm SDK v4 instead of v3), [ADR 0031](0031-config-tool-l2-rules.md) (findings gain a layer),
[ADR 0047](0047-config-tool-overrides.md) (schema findings are layer `schema`)

## Context

US-6.1 (#145) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md): before anything is installed, the composed
values pass L1 (the chart's `values.schema.json`), L2 (the tool's cross-field rules) and L3 (`helm template` against
the pinned chart). Each layer reports independently, so a failure says which layer failed, and errors block
generation.

What the tool had before this story:

- L1: `internal/validate` validates the composed values coalesced over the embedded `values.yaml`, and
  `overrides.Findings` turns its errors into `check.Finding`s with a line (ADR 0047).
- L2: `internal/check` evaluates the bundle's `rules:` (ADR 0031).
- No L3, and nothing on a finding that says which layer it came from. The render response and the CLI append the
  schema findings to the rule findings.

## Decision

### 1. One finding shape, with a layer

`check.Finding` stays the only finding type. It gains `layer` (`schema` | `rules` | `render`; `cluster` is reserved
for L4, US-6.4) and `template` (the chart template of an L3 finding, empty otherwise). `line` stays: the composed
file's line for L1, the template's line for L3. `check.Evaluate` stamps `rules` and `overrides.Findings` stamps
`schema`. Merged findings sort by severity, layer, stage and rule id (`check.Sort`).
An L1 error below keys that one answer alone wrote (`render.Tree.Owner`: every leaf owned, unpinned and from that
single answer) names `answers.<id>` (or the infrastructure field) and that answer's stage, and its message starts
with the values path, so the chart key stays visible; any other stays `overrides.<path>` on Review.

Amended by [ADR 0050](0050-config-tool-actionable-findings.md): a finding also carries `consequence`, `path` and
`pathLine`. The values path moves from the L1 message to `path` (§4), every finding gets a consequence and a doc (§3),
and L3 findings are attributed the same way as L1 (§5).

### 2. Packages

`internal/validate` stays the L1 primitive. `overrides` imports `check`, so `check` cannot run L1, and the
orchestrator is a new core package `internal/gate`. It runs the three layers independently and decides whether the
result blocks. L3 is the core package `internal/helmrender`. Neither imports `net/http`.

### 3. Helm SDK v4

L3 uses `helm.sh/helm/v4` (`pkg/action`, `pkg/chart/loader`), not v3. Helm 3 left security support in November 2026.
The `trial-render` CI job already runs Helm `v4.2.2`. Helm v4.3.3 requires exactly this module's
`k8s.io/{api,apimachinery,client-go} v0.37.2`, while v3.22.2 requires v0.37.1. A scratch module with this repo's
`go.mod` plus `helm.sh/helm/v4@v4.3.3` builds with `CGO_ENABLED=0`. v4 has no `ClientOnly` field: client-only
means `DryRunStrategy = action.DryRunClient`. This amends the v3 import paths in ADR 0019 and TECH_STACK.md.

### 4. L3 never uses the network

L3 is client-only and never runs a `helm` binary. It never downloads subcharts: a missing one is a warning finding,
not a fetch.

### 5. Schema checks stay out of L3's render

`action.Install` validates the coalesced values against every chart's `values.schema.json` before rendering and
aborts on the first failure. Left on, any L1 error would hide every template error, and the umbrella's schema error
would come back twice: once from L1 with its field and line, once from L3 without either. So the render sets
`SkipSchemaValidation = true`, and the umbrella's schema stays L1's job.

Subchart schemas, which L1 cannot see because its embedded copy is the umbrella schema only, are checked in a separate
pass in `helmrender`. Aliases, conditions and `import-values` are applied only by `chartutil.ProcessDependencies`,
and `util.ValidateAgainstSchema` looks values up by `sub.Name()`. On an unprocessed chart that is the chart name
(`decentralized-iam`, `scorpio-broker-aaio`, ...), so aliased overrides would never be checked and disabled subcharts
would be. The pass therefore loads the chart a second time, runs `ProcessDependencies` on that copy with the user
values, coalesces, and validates each remaining dependency against `coalesced[sub.Name()]`. The render keeps its own
unprocessed load, because `Install.RunWithContext` processes dependencies itself, and a second pass over renamed
charts no longer finds the aliased ones. A failure is one `subchart-schema` error per subchart, layer `schema`, field
`overrides.<alias or name>`, stage `review`. The pass and the render run regardless of each other's result.

### 6. Which chart L3 renders

L3 renders against the pinned chart version, the bundle's.

- **CI, the acceptance check.** The `trial-render` job runs `helm pull` on the published charts at the bundle versions
  (`data-space-connector` 10.16.0, `trust-anchor` 1.3.6), whose packages vendor every subchart, untars them and
  passes them as `--chart-dir`. The network use is the CI job's, like its existing `helm dependency update`; the tool
  stays offline.
- **Local use.** `--chart-dir`, otherwise a walk up from the working directory to `charts/<bundle chart>/Chart.yaml`.
  Without a chart, L3 is skipped with an `info` finding. When the chart's `version` is not the bundle's (the checkout
  is ahead of the bundle most of the time), L3 adds the warning `render-chart-version`, which says to pass the pinned
  chart via `--chart-dir` for an authoritative result.

### 7. A route of its own

The layered check is `POST /api/validate/layers` (JSON body: the render request). `POST /api/validate` stays the
Expert editor's raw-YAML L1 check, unchanged. One route switched on `Content-Type` is fragile: JSON is valid YAML, so
a client without the header would silently get the other mode. This is how the ticket's "layered
`POST /api/validate`" is read.

### 8. Severity

Errors block generation; warnings and `info` findings do not. `model.SeverityInfo` (`info`) is added now and ranks
after `warning`, so `check.Sort` puts it last. It is reserved for the gate and L3 (for example `render-skipped`): a
bundle rule may still declare only `error` or `warning`, and the model refuses `info` there. The UI's `Severity` type
gains `info` too.

### 9. Rules over composed values

Some cross-field rules read chart keys that no answer owns, such as the Keycloak keystore paths. The rule kind
`valuePrefix` reads them from the composed values coalesced over the chart's `values.yaml`, so a chart default counts.
`check.Evaluate` has no composed values, and `check` cannot import `overrides`, so these rules run in a separate
`check.Values`, next to the L1 findings. They stay L2 findings, on `overrides.<path>` in stage `review`.

## Consequences

- The UI's `Finding` type carries `layer` and `template`; the Review pane can group by layer.
- A template error shows even when the schema fails, and a schema error is reported once, with its field and line.
- Locally, L3 against the checkout is advisory whenever the chart moved past the bundle; only the pinned chart is
  authoritative.
- Helm tests that need built subcharts skip unless `DSC_CONFIG_REQUIRE_HELM=1`; the `trial-render` CI job sets it.

## Alternatives

- **Helm SDK v3.** Out of security support, and its `k8s.io` requirement differs from the module's.
- **Shelling out to `helm template`.** Version-dependent output and no typed errors (ADR 0019).
- **Keeping Helm's schema validation in the render.** The first L1 error would hide every template error.
- **Fetching subcharts in L3.** Breaks the air-gapped requirement and makes a check depend on the network.
- **A layer-specific finding type per layer.** Every consumer (render response, CLI, Review) would merge three types.
- **One `/api/validate` route switched on `Content-Type`.** See §7.
