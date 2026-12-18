# Implementation Plan: [E6 Validation] US-6.1 — Validate before installing (L1 schema, L2 rules, L3 helm template)

## Overview
The ticket text is older than the code: L1 (`internal/validate` plus `overrides.Findings`) and the L2 rule engine
(`internal/check`, 35 bundle rules) are already in place. This plan adds what is missing. Every finding gets a
`layer`, and L1 findings are traced back to the answer that wrote the key. Three L2 rules that no other ticket owns
are added. L3 is new: an in-process Helm SDK render with template and line. A core gate runs the three layers
independently. The ticket also asks for a layered validate endpoint (`POST /api/validate/layers`, ADR 0049),
`dsc-config validate`, a CI job that renders every role preset against the pinned chart, and the Review validation pane.

Ground rules for every step (from the ticket and AGENTS.md):
- The core never imports `net/http` (`internal/layering_test.go`). L3 never touches the network, and nothing runs a `helm` binary.
- Rules are bundle data. A new rule means a bundle entry, a `revision` bump in `model/10.16.0/bundle.yaml` (44 today)
  and one test showing the failure the rule was written for.
- Tests are table-driven, there are no magic constants, and every exported identifier gets a one-line GoDoc / JSDoc.
- From `config-tool/`, run `make test`, `make lint` and `make ui` before each PR. Step 4 must also run `make cross`
  (the Helm SDK has to build with `CGO_ENABLED=0`).

## Steps

### Step 1: ADR 0049 and the layered finding shape
Write down the decisions, then give every finding a layer. Ship no new behaviour beyond that.
- `doc/adr/0049-config-tool-layered-validation.md` plus a row in `doc/adr/README.md` record these decisions:
  - **Finding shape.** Keep one `check.Finding`. Add `Layer` (`schema` | `rules` | `render`, with `cluster`
    reserved for L4/US-6.4) and `Template` (L3 only). `Line` stays.
  - **Package.** `internal/validate` stays the L1 primitive. `overrides` imports it, and `check` cannot import
    `overrides`, so the orchestrator is a new core package `internal/gate`. This answers the ticket's "replace the
    stub in `internal/validate`".
  - **Helm SDK major: v4.** Use `helm.sh/helm/v4` (`pkg/action`, `pkg/chart/loader`), not v3. Helm 3 left security
    support in Nov 2026, the `trial-render` job already runs Helm `v4.2.2`, and v4.3.3 requires exactly our
    `k8s.io/{api,apimachinery,client-go} v0.37.2` (v3.22.2 requires v0.37.1). A scratch module with this repo's
    `go.mod` plus `helm.sh/helm/v4@v4.3.3` built with `CGO_ENABLED=0` while planning. The ADR amends the v3 import
    paths in TECH_STACK.md and ADR 0019. v4 has no `ClientOnly` field; client-only means
    `DryRunStrategy = action.DryRunClient`.
  - **No network for L3.** L3 is client-only. It never downloads subcharts, and missing ones produce a warning finding.
  - **Schema checks stay out of L3's render.** `action.Install` validates the coalesced values against every chart's
    `values.schema.json` before rendering and aborts on the first failure ("values don't meet the specifications of
    the schema(s)"). If that stayed on, any L1 error would hide every template error, and the umbrella schema error
    would come back twice, once from L1 with attribution and once from L3 without template or line. So the render
    sets `SkipSchemaValidation = true`. The umbrella's schema is L1's job. Subchart schemas, which L1 cannot see
    because its embedded copy is the umbrella schema only, are checked in a separate pass in `helmrender`. Aliases,
    conditions and `import-values` are applied only by `chartutil.ProcessDependencies`, and Helm's
    `util.ValidateAgainstSchema` looks values up by `sub.Name()`. On an unprocessed chart that name is the chart name
    (`decentralized-iam`, `scorpio-broker-aaio`, ...), so aliased overrides would never be checked and disabled
    subcharts would be. The pass therefore loads the chart a second time, runs `ProcessDependencies` on that copy with
    the user values, coalesces, and calls `util.ValidateAgainstSchema(sub, coalesced[sub.Name()])` for each remaining
    dependency. The render keeps its own unprocessed load, because `Install.RunWithContext` processes dependencies
    again and a second pass on renamed charts no longer finds the aliased ones. A failure becomes one
    `subchart-schema` error per subchart with `layer: schema`, field `overrides.<alias or name>` and stage `review`.
    The pass runs whether or not the render succeeds, and the render runs whether or not the pass finds anything.
  - **Chart resolution.** The ticket's acceptance and FEATURE_MODEL.md#validation-rules say L3 renders against the
    pinned chart version, the bundle's. Two sources:
    - *CI (the acceptance check):* the `trial-render` job runs `helm pull` on the published charts at the bundle
      versions (`data-space-connector` 10.16.0, `trust-anchor` 1.3.6; both are in the `fiware.github.io/data-space-connector`
      index and their packages vendor every subchart), untars them, and passes them as `--chart-dir`. The tool
      itself stays offline; the network use is the CI job's, like its existing `helm dependency update`.
    - *Local use:* `--chart-dir`, otherwise a walk up from the working directory to `charts/<bundle chart>/Chart.yaml`.
      If no chart is found, L3 is skipped with an `info` finding. If the chart's `version` differs from the bundle's
      (10.24.6 vs 10.16.0 at HEAD today), L3 adds the warning `render-chart-version`, which says to pass the pinned
      chart via `--chart-dir` for an authoritative result.
  - **API.** The layered check gets its own route, `POST /api/validate/layers` (JSON body, the render request).
    `POST /api/validate` stays the Expert editor's raw-YAML L1 check, unchanged. One route with a `Content-Type`
    switch is too fragile, because JSON is valid YAML and a client without the header would silently get the other
    mode. The ADR records this as the reading of the ticket's "layered `POST /api/validate`" and step 7 updates the
    TECH_STACK.md diagram.
  - **Severity.** Errors block generation; warnings and info do not.
- `internal/model`: add the `Layer` type and its constants, next to `Severity` and `Stage`.
- `internal/check/check.go`: add `Layer model.Layer` (`json:"layer"`) and `Template string` (`json:"template,omitempty"`)
  to `Finding`. `Evaluate` stamps `LayerRules`, and `overrides.Findings` stamps `LayerSchema`.
- Sort findings by severity, then layer, then stage, then rule. Update the sort in `check.Evaluate` and any server or
  CLI code that merges findings.
- `ui/src/api/render.ts`: `Finding` gains `layer` and `template?`. Existing UI tests must still pass.
- **Acceptance:** existing tests pass. A table-driven test asserts that every finding from `check.Evaluate` and
  `overrides.Findings` carries its layer.

### Step 2: L1 findings name the stage and field
Trace a schema error back to the answer that produced it.
- `internal/render`: add `Tree.Owner(path roundtrip.Path) (answer string, ok bool)`. A schema error can point at a
  mapping (`additionalProperties`, object type), so the rule must be deterministic. Collect every leaf at or below
  `path`. `ok` is true only when there is at least one leaf, every leaf is owned and unpinned, and they all carry
  the same single answer (`len(Provenance.Answers) == 1`). Any mix (two answers, an owned leaf next to a hand-set,
  loaded or pinned one, a multi-answer leaf, or no leaf at all) gives `ok == false`, and the finding falls back to
  `overrides.<path>`/`review`.
- `internal/overrides/findings.go`: change `Findings` (and `Check`) to also take the `render.Tree` and the bundle.
  - **Owned, unpinned leaf.** Use `Field = "answers." + Provenance.Answers[0]` and the stage of that answer's
    foundation. Synthetic `infra.*` foundations map to `infrastructure`, and feature questions to `configuration`.
    Reuse the existing helpers in `check` (`fieldOf`/`answerID`/`label`), exporting them where needed; do not add a
    second lookup.
  - **Hand-set, loaded, pinned or `const` leaf.** Keep `overrides.<path>` with stage `review`.
- Update the callers: `internal/server/render.go`, `internal/server/overrides.go` and `renderOutput` in `internal/cli/cli.go`.
- **Tests** (table-driven, `internal/overrides`): the key must lie under a typed part of the umbrella schema, not
  under an open subchart key (`fdsc-edc`, `keycloak`, ... are `additionalProperties: true` with no `properties`, so
  L1 never type-checks below them). The answers are typed questions, so build the `render.Tree` directly with a
  wrongly typed leaf and its provenance instead of going through profile validation, which would reject the answer.
  - A wrong-typed owned leaf names `answers.<id>` and its stage: a string at `identityhub.replicaCount`
    (schema `integer`), owned by `dsp.edc.identityhubReplicas` → `configuration`.
  - A wrong-typed infrastructure leaf names the `infrastructure` stage: an integer at
    `certManagerResources.ingressClass` (schema `string`), owned by `infra.certManager.ingressClass`.
  - A wrong-typed hand key keeps `overrides.<path>`/`review`.
  `Tree.Owner` gets its own table: one leaf, a mapping whose leaves share one answer (attributed), a mapping with two
  answers, a mapping mixing an owned and a hand-set leaf, a pinned leaf, and an empty mapping (all fall back).
  The bundle-mismatch warning (ADR 0047 §7) still applies.

### Step 3: L2 rules with no other home
Add the cross-field rules from `doc/config-tool/FEATURE_MODEL.md#validation-rules` that are not shipped yet and that
neither Epic 8 (secrets) nor L4 (in-cluster DNS) owns. Hostname uniqueness (`host-collision`), cluster-wide ownership
(`cluster-wide-owner`), production `did:web` (`did-key-in-production`) and Java memory limits are already shipped. The
"`dsp.edc` ⇒ secret store" half is already covered by `needs: [postgres, vault]` and `feature-needs-dependency`.
1. **`keycloak-keystore-path`** (error). While `identity.issuer` is on, the keystore Keycloak actually reads must
   lie under `/opt/keycloak/data/<keycloak.realm.name>/`. These keys are not owned, so the rule reads the composed
   values. `_realm.tpl` (around line 399) reads `elsi.storePath` only when `elsi.enabled` is true and
   `keycloak.signingKey.storePath` only when it is not, so each path carries its own condition:
   `elsi.storePath` when `elsi.enabled` equals `true`, `keycloak.signingKey.storePath` when it does not. A leftover
   path of the unused branch never blocks.
   - Add a rule kind `valuePrefix` to `model.CheckRule`: a `prefix` template referencing a values path, and `paths`,
     a list of `{path, when}` where `when` is an optional `{path, equals | notEquals}` test on a composed value.
     Load-time validation in `internal/model`.
   - Evaluate it in a new `check.Values(b, cat, p, coalesced any) []Finding`. It is a separate function because
     `Evaluate` has no composed values and `check` cannot import `overrides`. Its input is `validate.Coalesced`, so a
     chart default (realm `test-realm`) counts.
   - The finding's field is `overrides.<path>` in stage `review`.
2. **`edc-did-from-identityhub`** (warning, plain `when`): `features.dsp.edc` on and `features.identity.did` on. With
   DCP, the IdentityHub serves the DID document, so the `did` subchart's document is redundant. Field
   `features.identity.did`.
3. **`selfsigned-issuer-in-production`** (warning, plain `when`): `target.environment` is `production`,
   `infrastructure.certManager` is `bundled`, and `infrastructure.certManager.type` is `selfsigned` (the default
   counts, because rules read resolved answers). Field `infrastructure.certManager.type`.
- Each rule gets a `message` and a `doc` anchor that resolves under the link check. Bump `revision`.
- In the FEATURE_MODEL L2 table, mark these rows shipped with their ids.
- **Tests:** one table-driven test per rule in `internal/check`, with a failing case and a passing case.
  `keycloak-keystore-path` gets cases for a wrong path, a path under another realm name, an unset path (chart
  default, no finding), a feature that is off, a wrong `elsi.storePath` with ELSI off (no finding), a wrong
  `elsi.storePath` with ELSI on (finding), and a wrong `keycloak.signingKey.storePath` with ELSI on (no finding).
  Add a model test for an invalid `valuePrefix` rule, including a malformed per-path `when`. Wire
  `check.Values` into `POST /api/render` and the CLI's `renderOutput` next to the schema findings.

### Step 4: L3 — Helm SDK render in core package `internal/helmrender`
- First, before any code depends on it: add `helm.sh/helm/v4` (the v4.3.x line chosen in ADR 0049) to
  `config-tool/go.mod`, run `go mod tidy`, and confirm that the `k8s.io/*` pins stay at v0.37.2 and that `make cross`
  (5 targets, `CGO_ENABLED=0`) and `make lint` pass. If MVS moves a k8s pin or a target fails, stop and amend
  ADR 0049 before writing the package. Record the binary-size growth in the PR.
- `Locate(start, chart string) (string, error)` walks up from `start` to `charts/<chart>/Chart.yaml`.
- `Render(ctx, Options{ChartDir, Release, Namespace, BundleVersion}, values []byte) ([]check.Finding, error)`:
  - Load with `chart/v2/loader` (`ProcessDependencies` takes a v2 `*chart.Chart`).
  - Call `action.CheckDependencies`. Missing subcharts produce one warning, `render-dependencies-missing`, that names
    them and says to run `helm dependency build`, and the render is skipped. Never use `downloader.Manager`.
  - A `Chart.yaml` version that differs from `BundleVersion` produces a warning, `render-chart-version`.
  - Subchart schema pass (ADR 0049), on a second load of the chart, never the object handed to `Install`:
    `chartutil.ProcessDependencies(copy, userValues)` (aliases, conditions, `import-values`), then
    `util.CoalesceValues(copy, userValues)`, then `util.ValidateAgainstSchema(sub, coalesced[sub.Name()])` for each
    `copy.Dependencies()` entry. Each failure becomes one `subchart-schema` finding (`layer: schema`, field
    `overrides.<sub.Name()>`). The umbrella's own schema is never checked here; that is L1.
  - Render through `action.NewInstall(&action.Configuration{})` with `DryRunStrategy = action.DryRunClient`,
    `SkipSchemaValidation = true`, `Replace` and `IncludeCRDs` (`RunWithContext`, so the caller's timeout applies). Use a named constant for the Kubernetes version, and take release and namespace from the Target.
  - Turn a render error into an error finding `render-failed` with `Template` and `Line`. Parse Helm's
    text/template forms with one documented regexp table: `template: <chart>/templates/<f>:<line>:<col>`,
    `execution error at (<chart>/templates/<f>:<line>:<col>)`, `parse error at (<f>:<line>)` and
    `YAML parse error on <chart>/templates/<f>`, which has no line.
- The package may import the Helm SDK but not `net/http` directly, so `internal/layering_test.go` must stay green.
- **Tests** (`internal/helmrender`, network-free): fixture charts without dependencies under `testdata/`. Cover a chart
  that renders cleanly; a `fail` on a value, which reports template and line; a template parse error; a malformed
  manifest; a `Chart.yaml` declaring a dependency that is not vendored, which gives the warning and no error; a version
  mismatch; and `Locate` from a nested directory and from a directory with no chart. Schema cases: an umbrella with a
  `values.schema.json` gets a value that breaks it plus a template `fail`, and L3 returns only the `render-failed`
  finding, with no schema finding (L1 owns that). A vendored, unpacked subchart under the fixture's `charts/` with
  its own schema gets a wrong value, and L3 returns one `subchart-schema` finding while the templates still render.
  An aliased vendored subchart with its own schema gets a wrong value under its alias, and L3 returns one
  `subchart-schema` finding with field `overrides.<alias>` and still renders (proves the render's own load is
  unprocessed). A vendored subchart whose `condition` is false gets a wrong value, and L3 returns no finding.

### Step 5: Core gate and `POST /api/validate/layers`
- New core package `internal/gate`: `Validate(ctx, Input) Result`.
  - `Input` holds the bundle, catalogue, profile, `render.Tree`, `overrides.Layer`, `ownership.Env`, and the chart
    directory (may be empty).
  - `Result` holds `Findings`, `Blocking bool` (`check.Blocking`) and `Layers []LayerStatus{Layer, Ran bool, Reason}`.
  - The layers run independently. L1 is `overrides.Check`. L2 is `check.Evaluate` plus `check.Values`. L3 is
    `helmrender.Render` on the composed bytes; with no chart directory it is skipped and adds an `info` finding,
    `render-skipped`.
  - If one layer fails internally (for example, compose fails), that layer reports an error finding and the other
    layers still run.
- `internal/server`:
  - The server takes a `ChartDir` option. `cmd/dsc-config` and `internal/cli/gui.go` get a persistent `--chart-dir`
    flag, defaulting to `helmrender.Locate(cwd, bundle chart)`.
  - `POST /api/validate/layers` takes the render request body (`profile`, `sourceSha256`, `scan`) as JSON and
    returns the gate `Result` (ADR 0049).
  - `POST /api/validate` keeps today's Expert behaviour, and `ui/src/api/expert.ts` and its tests stay unchanged.
  - Bound L3 with a named timeout constant. The response never echoes secret values (`secretPaths`).
- CLI `generate -p`: `renderProfile` goes through the gate, so an error from any layer blocks with
  `errBlockingFindings` and a warning does not. The printed line gains the layer and, for L3, `template:line`.
- **Tests:**
  - `internal/gate` (table-driven): an L1 error does not hide L2 findings; an error blocks; a warning only does not
    block; with no chart directory L3 is skipped with an info finding; a compose failure still runs L2. With an
    L1 type error and a template `fail` at the same time (fixture chart from step 4), the schema finding
    (`layer: schema`) and the `render-failed` finding (`layer: render`, with template and line) both come back, each
    exactly once.
  - `internal/server`: `/api/validate/layers` returns the layered result and a bad body gives 4xx;
    `/api/validate` is unchanged, including a JSON body without a `Content-Type` header, which it still treats
    as raw YAML.
  - `internal/cli`: `generate` blocks on a schema error and passes with a warning.

### Step 6: `dsc-config validate` and the CI preset render
- `internal/cli/cli.go`: new `validate` command:
  `dsc-config validate -f <values.yaml> [--chart-version v] [--chart c] [--chart-dir d]`.
  - Detect the chart from the file header, then from `topLevelKeys` (as load does), unless `--chart` is given.
    `--chart-version` defaults to the header's version, then to the newest shipped bundle of that chart.
  - Run L1 against the bundle's embedded chart copy (`model.ChartCopy` + `validate.Values`) and L3 against the
    located or given chart. L2 needs a profile, so it is out of scope here (TECH_STACK.md#decision).
  - Print every finding as one line: severity, layer, field, `template:line`, message, doc.
  - Exit non-zero on any error finding, and zero when there are only warnings or info findings.
- **Tests** (`internal/cli/cli_test.go`, table-driven, fixture chart from step 4):
  - A wrong-typed value exits non-zero, and the output names the path and line.
  - A clean file exits 0.
  - A fixture chart whose template `fail`s reports `template:line`.
  - An unknown `--chart-version` is a usage error.
- Add a helm test in `internal/gate`, gated like `internal/trial/helm_test.go`: it skips unless subcharts are built
  and fails under `DSC_CONFIG_REQUIRE_HELM=1`.
  - The chart directory comes from `DSC_CONFIG_CHART_DIR_<CHART>` (the pinned chart CI pulls), falling back to
    `../charts/<chart>` for local runs.
  - For every role in `model.KnownRoles`, apply the preset with minimal Target answers, render, compose and run L3.
    Assert there are no error findings. Under `DSC_CONFIG_REQUIRE_HELM=1`, also assert there is no
    `render-chart-version` warning, which proves CI rendered the pinned chart.
  - Set one deliberately broken value that passes the schema but trips a template `fail` (for example a key handled by
    `templates/removed-values.yaml`) and assert the finding names that template and its line.
  - A preset that fails on the pinned chart is a bundle bug: fix it in the bundle. A failure that only appears on
    the chart at HEAD is a chart change since the bundle's version: record it in the PR for the next bundle, and do
    not change the 10.16.0 bundle to fit it. Do not weaken the assertion.
- `.github/workflows/config-tool.yaml`, job `trial-render` (it already has the chart repos and network):
  - Add `helm repo add fiware-dsc https://fiware.github.io/data-space-connector` and
    `helm pull fiware-dsc/<chart> --version <bundle version> --untar --untardir $RUNNER_TEMP/pinned` for
    `data-space-connector` 10.16.0 and `trust-anchor` 1.3.6. Read the versions from the bundle directory names, or
    keep them as job env values next to `HELM_VERSION` with a comment tying them to `model/<v>/`.
  - Add `DSC_CONFIG_REQUIRE_HELM=1 DSC_CONFIG_CHART_DIR_<CHART>=<pulled dir> go test ./internal/gate -run <PresetTest> -v`.
  - Add a smoke run of `go run ./cmd/dsc-config validate` with `--chart-dir` set to the pulled
    `data-space-connector` on one preset's composed output, written by the test or by `generate` once US-7.1 lands;
    otherwise run it on a fixture. It must report no `render-chart-version` warning.
  - Give it a one-line "why" comment, matching the workflow's comment density.

### Step 7: Review validation pane and documentation
- UI:
  - `ui/src/api/validate.ts` (`fetchValidation` over `POST /api/validate/layers`, types `ValidationResult`, `LayerStatus`).
  - `ui/src/stages/ReviewValidation.tsx`, with its copy in `validationText.ts` following the existing `*Text.ts`
    pattern. Group findings by severity (errors first), then by layer (L1 schema, L2 rules, L3 render). Each finding
    links to its stage and field; reuse the link logic in `Findings.tsx`/`findingsText.ts`. L3 findings show
    `template:line`. Skipped layers show their reason, for example "no chart directory, start with `--chart-dir`".
  - A gate line reads "Generation blocked: N errors" or "Ready to generate (N warnings)". The Generate action, which
    US-7.1 wires, is disabled while `blocking` is true.
  - Replace the Epic 6 placeholder in `Review.tsx` (`REVIEW_COMING_IN`) for validation. Keep the placeholder only for
    the parts still owned by Epic 7.
  - Run validation when Review opens and on a "Validate again" button, never on every keystroke (L3 takes seconds).
- **UI tests** (`ReviewValidation.test.tsx`, parameterized): grouping order, links to stage and field, template and
  line shown, Generate disabled with an error and enabled with only warnings, and the skipped-layer reason.
- Docs:
  - `doc/config-tool/FEATURE_MODEL.md#validation-rules`: L3 shipped, the `layer` field, chart resolution, the
    version-mismatch warning.
  - `config-tool/README.md`: the `validate` command, `--chart-dir`, `POST /api/validate/layers`, how to build
    subcharts for L3, and how to pull the pinned chart (`helm pull ... --version <bundle> --untar`) for an
    authoritative local run.
  - `doc/config-tool/TECH_STACK.md`: v4 import paths in the libraries table (per ADR 0049) and
    `POST /api/validate/layers` in the architecture diagram.
  - `AGENTS.md`: flip US-6.1 to shipped, and name Helm v4 (`DryRunClient`, `SkipSchemaValidation` plus the
    `subchart-schema` pass), `POST /api/validate/layers` (with `/api/validate` unchanged) and the pinned chart in CI.
  - Update the `doc/README.md` doctoc if headings change, and run `.github/scripts/check-links.sh`.
- **Acceptance:** `make test`, `make lint`, `make ui` and the link check pass.
