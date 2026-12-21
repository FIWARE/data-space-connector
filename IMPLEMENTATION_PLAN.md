# Implementation Plan: [E6 Validation] US-6.2 — Take me to the problem (findings that name the field)

## Overview
US-6.1 (#145) shipped the three validation layers and the single `check.Finding` shape. US-6.2 adds three things.

- **Bundle contract.** A bundle rule must name a stage, a field, a consequence and a doc. A rule without one fails the model load.
- **Non-rule findings.** Findings that do not come from a bundle rule (L1 schema, L3 render, the gate's own) get the same content. Their values path or template line is kept as a detail.
- **Navigation.** Clicking any finding goes to its field. That covers Target, Foundations, Stage 4, a Stage 5 feature toggle, a Stage 6 feature page and a key in the Expert editor. `dsc-config validate` prints the same content.

## Decisions (recorded in ADR 0050 by Step 1)
- **`consequence` is a new required rule key; `message` stays.**
  - `message` says what is wrong and what to change. It is a template for the kinds that already template it.
  - `consequence` is fixed text saying what breaks, e.g. *the verifier cannot check issuers without it*. It never restates the guide; `doc` links to the guide.
  - `check.Finding` gains `consequence` (JSON `consequence`).
- **`field` is required on every rule kind.**
  - A kind whose finding always points at one field declares that field (the `when`, precondition, `releaseCollision` and `credentialType` kinds, as today).
  - A kind that computes the field per finding declares the field family as a prefix pattern ending in `*`. These kinds are `distinct`, `didWebHost`, `needs`, `featureConsistency`, `clusterWideOwner*`, `serviceReference` and `valuePrefix`. Examples: `answers.host.*`, `infrastructure.*`, `features.*`, `overrides.<prefix>*`.
  - The loader refuses a pattern that cannot cover what the kind can emit. A test asserts that every emitted finding's field matches its rule's `field`.
  - The checks that refuse a `field` on those kinds today (`internal/model/checkrules.go` ~:445, ~:476, ~:572) are inverted.
- **Findings that come from no rule get their consequence and doc from a Go table.**
  - These are the L1 `schema` findings, the L3 `render-*`/`subchart-schema` findings and the gate's `render-skipped`/`render-not-run`/`layer-failed`.
  - The table is `internal/check/explain.go`: rule id → consequence + repo-relative doc, as named constants. The model holds the rules as data, but these findings belong to the tool's own layers, not to a chart's model.
  - The CLI and the API both read the table, so the text is the same on both.
  - Findings about the tool's environment (`render-skipped`, `render-not-run`, `layer-failed`, `render-dependencies-missing`) point at Review with no field. That is the one documented exception.
  - `render-chart-version` points at `target.chartVersion`.
- **New `Path` and `PathLine` on `check.Finding`.**
  - `Path` is the raw values path, shown as the detail. `PathLine` is that path's line in the composed file, which the Expert editor uses for focus.
  - `Line` and `Template` keep their US-6.1 meaning. `Line` is the template line for L3 and the composed-file line for L1.
  - An L1 message no longer has the path prefixed to it (`overrides/findings.go` `keyPrefix`); the path moves to `Path`.
- **One attribution function serves L1, L3 and `valuePrefix`.** It maps a values path to a field in this order:
  1. the answer that alone wrote it (`render.Tree.Owner`) gives `answers.<id>` or `infrastructure.*` on that foundation's stage;
  2. anything else gives `overrides.<path>`, which is an Expert-editor key on Review.
- **UI navigation reuses the open-question mechanism** (`focusField` in `ui/src/state/reducer.ts`, `fieldElementId`, the per-stage focus `useEffect`).
  - `isFieldId` accepts `features.<id>`, and Stage 5 `Features.tsx` gains the focus effect.
  - `overrides.<path>` dispatches `openExpert` with `{path, line}`, and the Expert editor puts the cursor on that line.

## Steps

### Step 1: Rule contract — required stage, field, consequence and doc; migrate both bundles
Make it impossible to add a rule that does not say where the problem is and what breaks.
- **`internal/model/checkrules.go`:**
  - Add `Consequence string \`yaml:"consequence"\`` to `CheckRule`, with a one-line GoDoc.
  - In `checkCheckRule`, refuse a rule whose `consequence` is missing, and one whose consequence contains a template action (`{{`), since it is fixed text.
  - Require `field` on every kind. For the computed kinds listed in the Decisions:
    - accept an exact field id or a `*`-terminated prefix pattern;
    - check it against what the kind can emit: for `distinct`, the `FieldOf` of every `DistinctIDs` foundation; `didWebHost` → `answers.<did>`; `needs`/`clusterWideOwner*` → `infrastructure.`; `featureConsistency` → `features.`; `serviceReference` → `answers.`; `valuePrefix` → `overrides.<prefix>`;
    - check the stage against the field's stage where the field is addressable (existing `addressable`/`ruleFieldStage`).
  - Add an exported `FieldMatches(pattern, field string) bool`.
  - Remove the "field is for when only" and "takes no field" refusals, and update the `CheckRule` GoDoc.
- **`internal/check/check.go`:** add `Consequence` to `Finding`, and have `finding()` copy `r.Consequence`.
- **Bundles:**
  - Migrate every rule in `config-tool/model/10.16.0/bundle.yaml` (38 rules, `rules:` ~line 788) and `config-tool/model/1.3.6/bundle.yaml` (7 rules, ~line 596).
  - Add the `field` (or pattern) to the 13 rules that lack one: `host-collision` ×2, `did-web-host`, `distinct-db-users`, `keycloak-keystore-path`, `feature-needs-dependency`, `feature-dependency-excluded`, `feature-unsatisfied`, `route-service-unregistered`, and `cluster-wide-owner` and `cluster-wide-owner-unverified` in each bundle.
  - Split each `message` into `message` (what is wrong, what to change) and `consequence` (what breaks).
  - Cut any explanation the linked doc already gives.
  - Bump `revision` (10.16.0: 45→46, 1.3.6: 11→12).
- **Tests:**
  - `internal/model/checkrules_test.go`:
    - A table-driven test over **every shipped bundle** (`model.Versions(bundles.FS)`) asserts each rule has a known stage, a non-empty field, a consequence and a doc. Extend `TestEmbeddedCheckRuleDocs` so the doc's `#anchor`, when present, matches a heading slug of the Markdown file.
    - Add table cases for the new load errors: missing consequence, missing field per kind, a pattern that cannot match, and a template in consequence.
    - Fix the existing fixtures under `internal/model/testdata` and the test bundles in `internal/check` tests that lack these keys.
  - `internal/check`: a test runs `Evaluate` over the existing fixtures that fire every computed kind and asserts `model.FieldMatches(rule.Field, finding.Field)` and a non-empty `Consequence` for every finding.
- **Docs:** write `doc/adr/0050-config-tool-actionable-findings.md` with the Decisions above, and add it to `doc/adr/README.md`.
- **Acceptance:** loading a bundle with a rule lacking any of stage/field/consequence/doc fails. `go test ./...` and `make lint` pass.

### Step 2: L1 and non-rule findings — consequence, doc, field via provenance, raw path as detail
- **`internal/check/explain.go`:**
  - A table keyed by the non-bundle rule ids (`overrides.RuleSchema`, `helmrender.Rule*`, `gate.Rule*`), restated as string constants here to avoid an import cycle, mapping each to a consequence and a doc.
  - The docs are repo-relative paths, e.g. the chart README's values section for `schema` and `doc/config-tool` / PREREQUISITES anchors for the render ones; verify every anchor.
  - `Explain(f Finding) Finding` fills `Consequence`/`Doc` when they are empty.
- **`check.Finding`:** add `Path string` (`json:"path,omitempty"`) and `PathLine int` (`json:"pathLine,omitempty"`), each with a one-line comment.
- **`internal/overrides/findings.go`:**
  - Replace `origin` with an exported `Attribute(path string, tree render.Tree, b model.Bundle, composed roundtrip.Document) (stage, field, pathLine)`.
  - Set `Path` and `PathLine` on every schema finding.
  - Drop the `keyPrefix` message prefix.
  - Call `check.Explain`.
  - `overrides.Check` passes the composed document it already builds.
- **`internal/check/values.go` (`valuePrefix`):** set `Path`/`PathLine` the same way. Keep the field `overrides.<path>`.
- **`internal/gate/gate.go`:**
  - Pass every finding from L1, L2 and L3 through `check.Explain` once, before `check.Sort`.
  - The gate's own `finding()` keeps stage Review and no field.
  - In `internal/helmrender/helmrender.go`, `render-chart-version` points at `target.chartVersion` on stage Target.
- **Tests:**
  - `internal/overrides/findings_test.go` (table):
    - an owned path gets the answer's field and stage, `Path` set, and a message without the path;
    - a hand-edited path gets `overrides.<path>` on Review with the right `PathLine`;
    - an unowned chart key gets the same.
  - `internal/gate/gate_test.go` asserts that every finding the gate emits in its existing cases has a stage, a consequence and a doc, and a field unless its rule id is in the documented environment set.
  - `internal/check/explain_test.go` asserts that every id in the table has a doc that exists, anchor included.
- **Acceptance:** `go test ./...` and `make lint` pass. The `/api/render` and `/api/validate/layers` JSON carries `consequence`, `doc`, `path` and `pathLine`.

### Step 3: L3 — template and line plus a link to the key that produced the failing value
- **`internal/helmrender/location.go`:** add a matcher for the values path that Helm's execution errors name, e.g. `at <.Values.a.b>: nil pointer evaluating ...` and `error calling ... at <.Values.x>`. It strips `.Values.`. A path under a subchart's template is prefixed with the subchart alias when the template sits under `<chart>/charts/<alias>/`. Return it next to the template and line (`locate` → a small `location` struct).
- **`internal/helmrender/helmrender.go`:** set `Finding.Path` for `render-failed` when a path was found. Keep `Template` and `Line`.
- **`internal/gate/gate.go`:**
  - For an L3 finding with a `Path`, call `overrides.Attribute` (Step 2) to set `Field`, `Stage` and `PathLine`.
  - When the path is absent from the composed values, so the value is a chart default no key produced, leave the field empty and keep stage Review with template + line. This is "where the provenance allows it".
- **Fixtures, `internal/helmrender/testdata/`:**
  - Extend the `data-space-connector` test chart with a template that dereferences a nested value, `{{ .Values.broken.leaf.name }}` with `broken.leaf` unset. It yields an execution error naming the template, the line and `.Values.broken.leaf`.
  - Add the line constant next to `failLine`/`parseLine` in `helmrender_test.go`.
- **Tests:**
  - `helmrender_test.go` table rows assert template, line and `Path` for the new fixture, and that the existing `fail`, parse error and malformed manifest rows keep template+line with no `Path`.
  - A `gate` test with a tree whose answer owns `broken.leaf` asserts the finding's `Field` is that answer, and that a hand-written key yields `overrides.broken.leaf`.
  - Tests that need the Helm SDK follow the existing skip rule (`DSC_CONFIG_REQUIRE_HELM`), but the fixture chart has no subcharts and must run unconditionally.
- **Acceptance:** a deliberately broken template produces a finding naming the template and the line, with the key linked when the provenance allows it.

### Step 4: CLI — `dsc-config validate` prints stage, field, consequence and doc for every layer
- **`internal/cli/validate.go`:**
  - Add `-p/--profile`, mutually exclusive with `-f`, exactly one required.
  - With `-p`, run `prepare` + `gate.Validate` as `generate` does (L1, L2 and L3) and print the findings.
  - `-f` keeps running L1+L3 over a file. Update `Short`/`Long`.
- **`internal/cli/cli.go`:** replace the one-line `findingLine` with a `printFinding` block that `generate` and `validate` share. Field labels come from `model.Bundle` foundation labels and dependency titles; fall back to the field id. Every line is left out when its part is empty:

  ```
  error  [rules] Stage 3 Foundations › Base domain (answers.domain.base)
    <message>
    Consequence: <consequence>
    Key: <path> (line N)            # L1/L3/valuePrefix
    Template: <template>:<line>     # L3
    Read more: <doc>
  ```

  Keep the labels and the indentation as named constants.
- **Tests:** table-driven `internal/cli/validate_test.go` and `cli_test.go` (golden strings) cover:
  - an L2 finding from a profile fixture under `internal/cli/testdata`;
  - an attributed L1 finding;
  - an unattributed L1 finding showing `overrides.<path>` and the key line;
  - an L3 finding with template:line;
  - the `-p`/`-f` exclusivity usage error;
  - the exit status, non-zero on an error finding only.
- **Acceptance:** `dsc-config validate -p <profile>` and `-f <file>` print every finding with stage, field, consequence and doc. `go test ./...` and `make lint` pass.

### Step 5: UI — consequence-first finding rows and click-to-field for every layer
- **`ui/src/api/render.ts` (`Finding` type):** add `consequence`, `path?` and `pathLine?`.
- **`ui/src/stages/Findings.tsx` (`FindingRow`):**
  - Show the stage, the field label, the **consequence** as the lead text, then the message, then the raw `path` (and `template:line`) as a `<code>` detail, then `ReadMore`.
  - The `GoTo` button covers every navigable field.
  - Put new copy in the existing text constants module; no inline strings.
- **`ui/src/state/openQuestions.ts`:**
  - `isFieldId`/`fieldStage`/`fieldLabel` accept `features.<id>`. The stage is Features; the label is the feature title from state.
  - Add an `isOverridesField`/`overridesPath` helper for `overrides.<path>`.
- **`ui/src/state/reducer.ts`:** `openExpert` takes an optional `{path, line}` and stores `expertFocus`. `focusField` on a `features.*` id goes to the Features stage. The Stage-6 path (`configurationPage`) stays as it is.
- **`ui/src/stages/Features.tsx`:** give each feature toggle the `fieldElementId('features.<id>')` id and add the same focus `useEffect` as `Foundations.tsx:288` (scrollIntoView, focus, `focusDone`).
- **`ui/src/stages/Expert.tsx` + `YamlEditor.tsx`:** on `expertFocus`, place the CodeMirror cursor on `line` (or on the path's line), scroll it into view, focus the editor, then clear the focus.
- **Tests** (vitest + Testing Library; one table-driven test in `ReviewValidation.test.tsx` and `Review.test.tsx`). Clicking each finding lands on the right focused element:
  - L1 attributed → Foundations field;
  - L1 unattributed → Expert, editor focused at `pathLine` (mock `YamlEditor` if CodeMirror cannot run in jsdom, asserting the line it receives);
  - L2 `when` rule → Stage 4 field;
  - L2 Stage-6 feature question (`answers.<feature>.<q>`) → Configuration page of that feature, field focused;
  - L2 `features.*` → Features toggle focused;
  - L3 with a key → that field;
  - L3 without a key → template:line shown, no Go-to.

  Assert that the consequence and the doc link render and that the raw path shows as the detail.
- **Acceptance:** `npm test`, `npm run lint` and `make ui` pass, and `make test` is green.

### Step 6: Documentation
- `doc/adr/0050-config-tool-actionable-findings.md`: amend it with anything Steps 2–5 settled differently, and add a short "amended by 0050" note to `0049`.
- `doc/config-tool/FEATURE_MODEL.md#validation-rules`: document the rule keys `stage`, `field` (exact or `*` pattern), `message`, `consequence` and `doc`, how L1/L3 findings are attributed, and the environment-finding exception.
- `config-tool/README.md`: update the validation section (finding content, navigation, `validate -p`/`-f`, the output format).
- `doc/config-tool/USER_STORIES.md`: mark US-6.2 shipped in the same style as the earlier stories.
- `AGENTS.md`: change the US-6.2 line from planned to shipped, and adjust it to anything that changed.
- `doc/README.md`: refresh the doctoc ToC if any heading was added.
- **Acceptance:** `.github/scripts/check-links.sh` passes (every relative link and anchor resolves), and `go test ./...` passes (the doc-anchor tests from Steps 1–2).
