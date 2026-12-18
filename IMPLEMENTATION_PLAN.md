# Implementation Plan: [E6 Validation] US-6.1 — Validate before installing (L1 schema, L2 rules, L3 helm template)

## Overview
The ticket text is older than the code: L1 (`internal/validate` plus `overrides.Findings`) and the L2 rule engine
(`internal/check`, 35 bundle rules) are already in place. This plan adds what is missing. Every finding gets a
`layer`, and L1 findings are traced back to the answer that wrote the key. Three L2 rules that no other ticket owns
are added. L3 is new: an in-process Helm SDK render with template and line. A core gate runs the three layers
independently. The ticket also asks for a layered `POST /api/validate`, `dsc-config validate`, a CI job that renders
every role preset, and the Review validation pane.

Ground rules for every step (from the ticket and AGENTS.md):
- The core never imports `net/http` (`internal/layering_test.go`). L3 never touches the network, and nothing runs a `helm` binary.
- Rules are bundle data. A new rule means a bundle entry, a `revision` bump in `model/10.16.0/bundle.yaml` (44 today)
  and one test showing the failure the rule was written for.
- Tests are table-driven, there are no magic constants, and every exported identifier gets a one-line GoDoc / JSDoc.
- From `config-tool/`, run `make test`, `make lint` and `make ui` before each PR. Step 3 must also run `make cross`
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
  - **No network for L3.** L3 is client-only. It never downloads subcharts, and missing ones produce a warning finding.
  - **Chart resolution.** The chart comes from `--chart-dir`, otherwise from a walk up from the working directory to
    `charts/<bundle chart>/Chart.yaml`. If no chart is found, L3 is skipped with an `info` finding. If the chart's
    `version` differs from the bundle's (10.24.6 vs 10.16.0 today), L3 adds a warning finding.
  - **API.** `POST /api/validate` takes two bodies. A JSON body runs the layers; a raw YAML body is the Expert
    editor's L1 check and is unchanged.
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
- `internal/render`: add `Tree.Owner(path roundtrip.Path) (Leaf, bool)`. It returns the leaf at `path` or the
  nearest leaf below it, because a type error can point at a mapping that contains the leaf.
- `internal/overrides/findings.go`: change `Findings` (and `Check`) to also take the `render.Tree` and the bundle.
  - **Owned, unpinned leaf.** Use `Field = "answers." + Provenance.Answers[0]` and the stage of that answer's
    foundation. Synthetic `infra.*` foundations map to `infrastructure`, and feature questions to `configuration`.
    Reuse the existing helpers in `check` (`fieldOf`/`answerID`/`label`), exporting them where needed; do not add a
    second lookup.
  - **Hand-set, loaded, pinned or `const` leaf.** Keep `overrides.<path>` with stage `review`.
- Update the callers: `internal/server/render.go`, `internal/server/overrides.go` and `renderOutput` in `internal/cli/cli.go`.
- **Tests** (table-driven, `internal/overrides`): a wrong-typed owned leaf names `answers.<id>` and its stage. Use an
  integer key fed by a `copy` target whose answer is a string, for example `dsp.edc.replicas`. A wrong-typed
  infrastructure answer names the `infrastructure` stage. A wrong-typed hand key keeps `overrides.<path>`/`review`.
  The bundle-mismatch warning (ADR 0047 §7) still applies.

### Step 3: L2 rules with no other home
Add the cross-field rules from `doc/config-tool/FEATURE_MODEL.md#validation-rules` that are not shipped yet and that
neither Epic 8 (secrets) nor L4 (in-cluster DNS) owns. Hostname uniqueness (`host-collision`), cluster-wide ownership
(`cluster-wide-owner`), production `did:web` (`did-key-in-production`) and Java memory limits are already shipped. The
"`dsp.edc` ⇒ secret store" half is already covered by `needs: [postgres, vault]` and `feature-needs-dependency`.
1. **`keycloak-keystore-path`** (error). While `identity.issuer` is on, `keycloak.signingKey.storePath` and the ELSI
   `storePath` (confirm the key path in `charts/data-space-connector/values.yaml` around line 387) must lie under
   `/opt/keycloak/data/<keycloak.realm.name>/`. These keys are not owned, so the rule reads the composed values.
   - Add a rule kind `valuePrefix` (`paths`, `prefix` template referencing a values path) to `model.CheckRule`, with
     load-time validation in `internal/model`.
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
  default, no finding) and a feature that is off. Add a model test for an invalid `valuePrefix` rule. Wire
  `check.Values` into `POST /api/render` and the CLI's `renderOutput` next to the schema findings.

### Step 4: L3 — Helm SDK render in core package `internal/helmrender`
- Add `helm.sh/helm/v3` (latest 3.x) to `config-tool/go.mod`. Run `go mod tidy`. Confirm that `make cross` (5 targets,
  `CGO_ENABLED=0`) and `make lint` still pass, and record the binary-size growth in the PR.
- `Locate(start, chart string) (string, error)` walks up from `start` to `charts/<chart>/Chart.yaml`.
- `Render(ctx, Options{ChartDir, Release, Namespace, BundleVersion}, values []byte) ([]check.Finding, error)`:
  - Load with `chart/loader`.
  - Call `action.CheckDependencies`. Missing subcharts produce one warning, `render-dependencies-missing`, that names
    them and says to run `helm dependency build`, and the render is skipped. Never use `downloader.Manager`.
  - A `Chart.yaml` version that differs from `BundleVersion` produces a warning, `render-chart-version`.
  - Render through `action.NewInstall(&action.Configuration{})` with `ClientOnly`, `DryRun`, `Replace` and
    `IncludeCRDs`. Use a named constant for the Kubernetes version, and take release and namespace from the Target.
  - Turn a render error into an error finding `render-failed` with `Template` and `Line`. Parse Helm's
    text/template forms with one documented regexp table: `template: <chart>/templates/<f>:<line>:<col>`,
    `execution error at (<chart>/templates/<f>:<line>:<col>)`, `parse error at (<f>:<line>)` and
    `YAML parse error on <chart>/templates/<f>`, which has no line.
- The package may import the Helm SDK but not `net/http` directly, so `internal/layering_test.go` must stay green.
- **Tests** (`internal/helmrender`, network-free): fixture charts without dependencies under `testdata/`. Cover a chart
  that renders cleanly; a `fail` on a value, which reports template and line; a template parse error; a malformed
  manifest; a `Chart.yaml` declaring a dependency that is not vendored, which gives the warning and no error; a version
  mismatch; and `Locate` from a nested directory and from a directory with no chart.

### Step 5: Core gate and the layered `POST /api/validate`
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
  - `POST /api/validate` with `Content-Type: application/json` and the render request body (`profile`,
    `sourceSha256`, `scan`) returns the gate `Result`.
  - Any other body keeps today's Expert behaviour, and `ui/src/api/expert.ts` and its tests stay unchanged.
  - Bound L3 with a named timeout constant. The response never echoes secret values (`secretPaths`).
- CLI `generate -p`: `renderProfile` goes through the gate, so an error from any layer blocks with
  `errBlockingFindings` and a warning does not. The printed line gains the layer and, for L3, `template:line`.
- **Tests:**
  - `internal/gate` (table-driven): an L1 error does not hide L2 findings; an error blocks; a warning only does not
    block; with no chart directory L3 is skipped with an info finding; a compose failure still runs L2.
  - `internal/server`: JSON mode returns the layered result, raw mode is unchanged, and a bad body gives 4xx.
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
  - For every role in `model.KnownRoles`, apply the preset with minimal Target answers, render, compose and run L3
    against `../charts/<chart>`. Assert there are no error findings; the version-mismatch warning is expected.
  - Set one deliberately broken value that passes the schema but trips a template `fail` (for example a key handled by
    `templates/removed-values.yaml`) and assert the finding names that template and its line.
  - If a preset really fails to render on the chart at HEAD, fix the bundle data, or record the case in the PR.
    Do not weaken the assertion.
- `.github/workflows/config-tool.yaml`, job `trial-render` (it already builds both charts' dependencies):
  - Add `DSC_CONFIG_REQUIRE_HELM=1 go test ./internal/gate -run <PresetTest> -v`.
  - Add a smoke run of `go run ./cmd/dsc-config validate` with `--chart-dir ../charts/data-space-connector` on one
    preset's composed output, written by the test or by `generate` once US-7.1 lands; otherwise run it on a fixture.
  - Give it a one-line "why" comment, matching the workflow's comment density.

### Step 7: Review validation pane and documentation
- UI:
  - `ui/src/api/validate.ts` (`fetchValidation`, types `ValidationResult`, `LayerStatus`).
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
  - `config-tool/README.md`: the `validate` command, `--chart-dir`, the layered `POST /api/validate`, and how to build
    subcharts for L3.
  - `doc/config-tool/TECH_STACK.md`, if the Helm SDK version needs pinning there.
  - `AGENTS.md`: flip US-6.1 to shipped.
  - Update the `doc/README.md` doctoc if headings change, and run `.github/scripts/check-links.sh`.
- **Acceptance:** `make test`, `make lint`, `make ui` and the link check pass.
