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
  - A kind whose finding always points at one field declares that field (the `when` and precondition kinds and `credentialType`, as today).
  - A kind that computes the field per finding declares the field family as a prefix pattern ending in `*`. These kinds are `distinct`, `didWebHost`, `componentUnset`, `releaseCollision`, `needs`, `featureConsistency`, `clusterWideOwner*`, `serviceReference` and `valuePrefix`. Examples: `answers.host.*`, `infrastructure.postgres.host.*`, `target.*`, `infrastructure.*`, `features.*`, `overrides.*`.
    - `componentUnset` emits one field per components row (`check.go` `componentUnset`: `infrastructure.<dep>.<question>.<row>`), so its pattern is `infrastructure.<dep>.<question>.*`.
    - `releaseCollision` emits `target.namespace` on a namespace collision and `target.releaseName` otherwise (`check/ownership.go` `collisionField`), so its pattern must cover both `releaseCollisionFields`, e.g. `target.*`. `collisionField` returns `r.Field` today for the release-name case, which after the migration would emit the literal `target.*`; it must return `model.FieldTargetReleaseName` explicitly. No other kind echoes `r.Field` once its rule field becomes a pattern (the `when`/precondition kinds and `credentialType` keep exact fields).
    - `valuePrefix` emits `overrides.` + each `paths[].path` (`check/values.go`); its `prefix` is a value template, not a values path. Its pattern must cover `overrides.<path>` for every listed path. The one shipped rule, `keycloak-keystore-path`, checks `elsi.storePath` and `keycloak.signingKey.storePath`, which share no path prefix, so it declares `overrides.*`.
  - The loader refuses a pattern that cannot cover what the kind can emit. A test asserts that every emitted finding's field matches its rule's `field` and contains no `*`.
  - Where `field` is a pattern, the stage check is anchored on what the kind names, not on `field`: the dependency's stage for `componentUnset`/`needs`/`clusterWideOwner*` (`addressable("infrastructure.<dep>")`), Target for `releaseCollision`, Features for `featureConsistency`, the matched foundations' stage for `distinct`/`didWebHost`/`serviceReference` (as today), Review for `valuePrefix`.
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
  - An L1 message no longer has the path prefixed to it (`overrides/findings.go` `keyPrefix`) nor the ` (line N)` suffix (`lineSuffix`); the path moves to `Path`, the line stays in `Line`/`PathLine`. Front ends print the line next to the path, so it is never shown twice.
- **One attribution function serves L1 and L3.** It maps a values path to a field in this order:
  1. the answer that alone wrote it (`render.Tree.Owner`) gives `answers.<id>` or `infrastructure.*` on that foundation's stage;
  2. anything else gives `overrides.<path>`, which is an Expert-editor key on Review.
  - L3 first walks the path Helm named up to its longest prefix present in the composed values and attributes that prefix (Step 3); `Path` keeps the raw path.
  - `valuePrefix` is not attributed: its field stays `overrides.<path>` (it checks a chart key, which matches its declared `overrides.*` pattern). It sets only `Path` inside `check` (no import of `overrides`); `overrides.Locate` fills `PathLine` in the gate and in `/api/render` (Step 2).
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
    - check it against what the kind can emit: for `distinct`, the `FieldOf` of every `DistinctIDs` foundation; `didWebHost` → `answers.<did>`; `componentUnset` → `FieldOf(InfraComponentQuestionID(dep, q, row))` for every components row of the dependency that asks the question; `releaseCollision` → both `releaseCollisionFields`; `needs`/`clusterWideOwner*` → `infrastructure.`; `featureConsistency` → `features.`; `serviceReference` → `answers.`; `valuePrefix` → `overrides.<path>` for every `paths[].path`;
    - check the stage: an exact field against its own stage (existing `addressable`/`ruleFieldStage`); a pattern against the anchor named in the Decisions. `componentUnset` today runs through `checkWhenRule`, which takes the stage from `r.Field`; it gets the dependency's stage instead, and its `when` fields are still checked as before.
  - Remove the refusals that forbid a `field` on these kinds (~:446 `valuePrefix`, ~:477 `distinct`/`didWebHost`, ~:573 "field is for releaseCollision and credentialType only"), and update the `CheckRule` GoDoc.
  - The `releaseCollisionFields` membership check (~:567) becomes a coverage check: the declared field (exact or `target.*`) must match both `releaseCollisionFields` via `FieldMatches`, or the migrated `release-collision` rules fail to load.
  - Add an exported `FieldMatches(pattern, field string) bool`.
- **`internal/check/ownership.go`:** `collisionField` returns `model.FieldTargetReleaseName` instead of `r.Field` for every collision other than `CollisionNamespaceTaken`.
- **`internal/check/check.go`:** add `Consequence` to `Finding`, and have `finding()` copy `r.Consequence`.
- **Bundles:**
  - Migrate every rule in `config-tool/model/10.16.0/bundle.yaml` (38 rules, `rules:` ~line 788) and `config-tool/model/1.3.6/bundle.yaml` (7 rules, ~line 596).
  - Add the `field` (or pattern) to the 13 rules that lack one: `host-collision` ×2, `did-web-host`, `distinct-db-users`, `keycloak-keystore-path`, `feature-needs-dependency`, `feature-dependency-excluded`, `feature-unsatisfied`, `route-service-unregistered`, and `cluster-wide-owner` and `cluster-wide-owner-unverified` in each bundle.
  - Change the `field` of the rules whose kind now takes a pattern but declare an exact id today: `postgres-host-unresolved` (10.16.0 `infrastructure.postgres.server`, 1.3.6 `infrastructure.postgres` → `infrastructure.postgres.host.*`), every other `componentUnset` rule likewise, each `releaseCollision` rule (`target.releaseName` → `target.*`), and `keycloak-keystore-path` gets `overrides.*`.
  - Split each `message` into `message` (what is wrong, what to change) and `consequence` (what breaks).
  - Cut any explanation the linked doc already gives.
  - Bump `revision` (10.16.0: 45→46, 1.3.6: 11→12).
- **Tests:**
  - `internal/model/checkrules_test.go`:
    - A table-driven test over **every shipped bundle** (`model.Versions(bundles.FS)`) asserts each rule has a known stage, a non-empty field, a consequence and a doc. Extend `TestEmbeddedCheckRuleDocs` so the doc's `#anchor`, when present, matches a heading slug of the Markdown file.
    - Add table cases for the new load errors: missing consequence, missing field per kind, a pattern that cannot match, and a template in consequence.
    - Fix the existing fixtures under `internal/model/testdata` and the test bundles in `internal/check` tests that lack these keys.
  - `internal/check`: a test runs `Evaluate` over the existing fixtures that fire every computed kind and asserts `model.FieldMatches(rule.Field, finding.Field)`, that `finding.Field` contains no `*`, and a non-empty `Consequence` for every finding. A `releaseCollision` row with a release-name collision asserts the field `target.releaseName`.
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
  - Drop the `keyPrefix` message prefix and the `lineSuffix` message suffix (the line is in `Line`/`PathLine`).
  - Call `check.Explain`.
  - `overrides.Check` passes the composed document it already builds.
- **`internal/check/values.go` (`valuePrefix`):** set `Path` only; keep the field `overrides.<path>`. `check` cannot call `overrides.Attribute` (`internal/overrides` imports `internal/check`, so that is a cycle), and `check.Evaluate` has only `render.Values`, not the composed document a line needs.
- **`internal/overrides`:** add `Locate(findings []check.Finding, composed roundtrip.Document) []check.Finding`, which fills `PathLine` for every finding with a `Path` and no `PathLine` (a path absent from the composed file keeps 0). It is the one place a values path gets its line; `Attribute` uses the same lookup.
- **Callers of `Locate`:**
  - `gate.Validate` (it imports both packages and composes the values for L1) runs it over the L2 findings.
  - `/api/render` (`internal/server/render.go`) runs L2 without the gate, but already calls `overrides.Check`, which returns the composed document; it runs `Locate` over the `check.Evaluate` findings too, so the UI gets `pathLine` from both endpoints.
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
  - `internal/gate/explain_test.go` (the gate imports `check`, `overrides` and `helmrender`, so it can see every source constant) asserts that the set {`overrides.RuleSchema`, every `helmrender.Rule*`, every `gate.Rule*`} equals the key set of the `check` table, so a renamed or added id fails the build instead of silently losing its consequence and doc. `check` exports the key set (`ExplainedRules() []string`) for that test.
- **Acceptance:** `go test ./...` and `make lint` pass. The `/api/render` and `/api/validate/layers` JSON carries `consequence`, `doc`, `path` and `pathLine`.

### Step 3: L3 — template and line plus a link to the key that produced the failing value
- **`internal/helmrender/location.go`:** add a matcher for the values path that Helm's execution errors name, e.g. `at <.Values.a.b>: nil pointer evaluating ...` and `error calling ... at <.Values.x>`. It strips `.Values.`. A path under a subchart's template is prefixed with the subchart alias when the template sits under `<chart>/charts/<alias>/`. Return it next to the template and line (`locate` → a small `location` struct).
- **`internal/helmrender/helmrender.go`:** set `Finding.Path` for `render-failed` when a path was found. Keep `Template` and `Line`.
- **`internal/gate/gate.go`:**
  - For an L3 finding with a `Path`, walk up the path Helm named to the **longest prefix that exists in the composed values**, then call `overrides.Attribute` (Step 2) on that prefix to set `Field`, `Stage` and `PathLine`. Helm names the whole chain including the segment that failed (`at <.Values.broken.leaf.name>`), and that full path is never in the values, so an exact lookup would never attribute.
  - `Path` keeps the raw path Helm named; only the attribution uses the prefix.
  - When no prefix (other than the root) exists in the composed values, so the value is a chart default no key produced, leave the field empty and keep stage Review with template + line. This is "where the provenance allows it".
- **Fixtures, `internal/helmrender/testdata/`:**
  - The `data-space-connector` fixture chart is shared: `helmrender_test.go` renders it as `basicChart` and expects clean renders, and `gate/gate_test.go` and `server/layers_test.go` use it as `fixtureChart`. The broken expression is therefore gated like `fail`/`malformed`: append to `templates/configmap.yaml`, after the `fail` block, `{{- if .Values.brokenPath }}` / `  name: {{ .Values.broken.leaf.name }}` / `{{- end }}`, and declare `brokenPath: false` in the fixture's `values.yaml` (no `broken` key). Clean renders stay clean.
  - Two value sets drive it, both with `brokenPath: true`, and each must really error:
    - **key present:** `broken.leaf: "x"` (a scalar). Evaluating `.name` on a string is a type error (`can't evaluate field name in type ...`) naming `.Values.broken.leaf.name`; the longest existing prefix is `broken.leaf`, so attribution lands on whoever wrote it.
    - **key unset:** no `broken` key. The nil-pointer error names `.Values.broken.leaf.name`; no prefix exists, so the finding stays on Review with template + line and no field.
    - A map at `broken.leaf` is not used: `.name` on a missing map key renders `<no value>` without an error.
  - Pin the exact error text of both cases in the test before relying on the matcher; if Helm phrases the scalar case without `at <.Values...>`, the matcher gains that form.
  - Add the line constant (`brokenLine`, the guarded `name:` line) next to `failLine`/`parseLine` in `helmrender_test.go`; `failLine` is unchanged because the new block comes after it.
- **Tests:**
  - `helmrender_test.go` table rows assert template, line and `Path` (`broken.leaf.name`) for both value sets, and that the existing `fail`, parse error and malformed manifest rows keep template+line with no `Path`.
  - A `gate` table test over the scalar case: a tree whose answer writes `broken.leaf: "x"` gives that answer's field and stage; the same value hand-written in the overrides layer gives `overrides.broken.leaf` on Review with its `PathLine`; the unset case gives no field, stage Review. All three keep `Path` = `broken.leaf.name`.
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
  - Show the stage, the field label, the **consequence** as the lead text, then the message, then the raw `path` with `(line <pathLine>)` (and `template:line`) as a `<code>` detail; the message no longer carries the line, then `ReadMore`.
  - The `GoTo` button covers every navigable field.
  - Put new copy in the existing text constants module; no inline strings.
- **`ui/src/state/openQuestions.ts`:**
  - `isFieldId`/`fieldStage`/`fieldLabel` accept `features.<id>`. The stage is Features; the label is the feature title from state.
  - Add an `isOverridesField`/`overridesPath` helper for `overrides.<path>`.
- **`ui/src/stages/expertMarks.ts`:** `findingMessage` keys the message by `f.path` (falling back to `schemaPath(f.field)` only when `path` is empty), so an attributed L1 finding (field `answers.x`) still shows its values path among Expert's unplaced findings (`Expert.tsx:215`). Add a row for it to `expertMarks.test.ts`.
- **`ui/src/state/reducer.ts`:** `openExpert` takes an optional `{path, line}` and stores `expertFocus`. `focusField` on a `features.*` id goes to the Features stage. The Stage-6 path (`configurationPage`) stays as it is.
- **`ui/src/stages/Features.tsx`:** give each feature toggle the `fieldElementId('features.<id>')` id and add the same focus `useEffect` as `Foundations.tsx:288` (scrollIntoView, focus, `focusDone`).
- **`ui/src/stages/Expert.tsx` + `YamlEditor.tsx`:** on `expertFocus`, place the CodeMirror cursor on `line` (or on the path's line), scroll it into view, focus the editor, then clear the focus.
- **Tests** (vitest + Testing Library; one table-driven test in `ReviewValidation.test.tsx` and `Review.test.tsx`). Clicking each finding lands on the right focused element:
  - L1 attributed → Foundations field;
  - L1 unattributed → Expert, editor focused at `pathLine` (mock `YamlEditor` if CodeMirror cannot run in jsdom, asserting the line it receives);
  - L1 attributed, shown among Expert's unplaced findings → keyed by its `path`, not its `answers.*` field;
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
