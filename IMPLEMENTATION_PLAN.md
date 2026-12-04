# Implementation Plan: [E5 Features] US-5.4 — See what is inherited (and override it per field)

## Overview
A feature question may declare `inheritsFrom: <foundation answer id>`. The loader compiles it into the same derived
default that US-3.4's hosts use (`{{ .<source> }}`). The render, `HandSet`, `DerivedDiff`, save and open therefore
treat an inherited field exactly like a derived host. A given answer is the override (the pin), and dropping it is
*Reset to inherited*. A single `render.Pins` report then lists every pin in the same shape: pinned answers (derived
hosts and inherited fields) and pinned leaves from a loaded file. Stage 6 shows the inherited value with its source
link, *Override* and *Reset*. Review shows the pin report.

**Decisions settled here (record them in ADR 0035):**
- **An unanswered inherited question writes its key** once its source resolves. The value *is* the foundation's, as
  for a derived host. This narrows ADR 0034 §3 ("an unanswered question writes no key") to questions without
  `inheritsFrom`. If the source does not resolve, or the inherited value fails the question's type, nothing is written.
- **No new profile field.** A pin is a given answer in `profile.Answers` (ADR 0023 §1), so it survives save/open and
  the profile stays at `format: 1`.
- **Override behaves like the US-3.4 *Edit*.** Only a value that differs from the inherited one becomes an answer.
- **Type limits.** `inheritsFrom` is allowed on `string`, `url`, `enum` and `secretRef` questions only. Defaults are
  string templates (`compileFoundation` refuses them on bool, number and list types). The source must be a
  string-typed, non-question foundation: a Stage 3 one, or a Stage 4 synthetic `infra.*` one. `inheritsFrom` and the
  display-only `default` are mutually exclusive.
- **The bundle's use.** `identity.statuslist` gains the question `serverDomain` with `inheritsFrom: host.statusList`,
  rendering `statusListServer.env.serverDomain`. That target moves off `host.statusList`, so an unanswered profile
  renders the same bytes as today. Bump the bundle `revision` 36 → 37.
- **Loading.** A recognized question value that equals its inherited value is not seeded as an answer, so loading a
  generated file does not pin it. A value that differs is seeded and is reported as a pin.

## Steps

### Step 1: Model — `inheritsFrom` on feature questions
Files: `config-tool/internal/model/questions.go`, `internal/model/foundations.go` (accessor only),
`internal/model/questions_test.go`, `internal/model/testdata/` (fixtures).

- Add `InheritsFrom string \`yaml:"inheritsFrom"\`` to `FeatureQuestion`, with a one-line doc comment.
- In `compileFeatureQuestion` / `compileQuestions`, when `InheritsFrom` is set, compile one default
  `{{ .<source> }}` through the existing `setDefaults` path (entry name `inheritsFrom`). That gives the question
  `HasDefault()`, `DefaultRefs() == [source]` and a place in `FoundationOrder` / `topoOrder` after its source.
  Validate the reference in `compileQuestions`, after `all` is assembled, so Stage 4 synthetic foundations can be
  sources. Each refusal has its own error naming the question:
  - the source id is unknown;
  - the source is itself a configuration-stage question;
  - the source is not string-typed (`FoundationType.IsString`);
  - the question type is not one of `string`/`url`/`enum`/`secretRef` (name these allowed types in an unexported
    var, not a literal list inline);
  - `default` is also set.
- Add an accessor `func (f CompiledFoundation) InheritsFrom() string` ("" when none), stored on the compiled
  foundation, so callers never re-parse the template.
- Table-driven tests: a valid inherited question compiles with `DefaultRefs() == [source]` and is ordered after its
  source. Each refusal above produces its error. A Stage 4 `infra.*` source is accepted. Do not touch the shipped
  bundle in this step, so render output is unchanged.

Acceptance: `go test ./internal/model/...` green; `make lint` green.

### Step 2: Bundle use, render behaviour and Stage 6 page status
Files: `config-tool/model/10.16.0/bundle.yaml`, `internal/render/questions_test.go` (or a new
`internal/render/inherit_test.go`), `internal/render/provider_test.go`, `internal/configuration/configuration.go` + test,
`internal/load/seed.go` or a new `internal/render/seed.go`, `internal/server/profile.go`.

- Bundle: move `{path: 'statusListServer.env.serverDomain', fn: copy, ...}` off `host.statusList`. Add question
  `serverDomain` (type `string`, label, help, `inheritsFrom: host.statusList`,
  `renders: [statusListServer.env.serverDomain]`) to `identity.statuslist`. Add its `value` recognize rule
  (`stage: configuration`, ADR 0034 §7) and bump `revision: 37`. `model.ChartKeys` and the catalogue tests must still
  pass.
- Render (no new code expected; prove it with table-driven tests over a minimal profile):
  - unanswered + source resolved → the key carries the source value;
  - the source changes → the key follows;
  - answered (pinned) → the key keeps the answer when the source changes;
  - answer deleted (reset) → the key follows again;
  - source unresolved → no key;
  - feature off with a role → no key.
  - `HandSet` lists the pinned question. `DerivedDiff` lists it as *pinned, not updated*, and as *re-derived* after
    a reset.
  - `provider_test.go` stays green against `k3s/provider.yaml` with the target moved.
- Loading: add a core helper, e.g. `render.DropInherited(b, answers) map[string]any`. It removes every given answer
  of an `inheritsFrom` question whose value equals the value derived over the remaining answers. It lives in
  `render`, not `load`, because `render` already imports `load`. Call it in `internal/server/profile.go` right after
  `load.SeedAnswers`. Test both cases: a generated `serverDomain` reloads unpinned, and a hand-edited one reloads
  pinned.
- `internal/configuration`: add `Inherited []string` (unanswered inherited questions whose value resolves) and
  `Overridden []string` (answered inherited questions) to `Page`. An inherited value satisfies `Required`, so the
  question is not *missing*. It does not make the page *configured*: only given answers and kept values do. Update
  the table-driven tests.

Acceptance: `go test ./...` green; an existing profile without the new answer renders byte-identical keys.

### Step 3: One pin report for derived hosts, inherited fields and loaded hand edits — server API
Files: `config-tool/internal/render/handset.go` (→ `pins.go`), `internal/render/*_test.go`,
`internal/server/render.go`, `internal/server/configuration.go`, server tests.

- Replace `HandSet`/`HandSetAnswer` with `render.Pins(b, p, tree) ([]Pin, error)`. `Pin` has:
  - `Kind`: `answer` or `leaf`, as named constants;
  - `ID` (answer pins) or `Path` (leaf pins);
  - `Value`: the kept value (for a leaf, only when `Provenance.Kept`);
  - `Inherited`: the derived value for an answer pin, `Provenance.Rendered` for a leaf pin;
  - `Source`: the answer it follows. For an answer pin this is `InheritsFrom()` when set, otherwise the
    non-reserved `DefaultRefs()`. For a leaf pin it is `Provenance.Foundation` / `Answers`.

  Answer pins come first, in `FoundationOrder`, and leaf pins follow in tree order. Keep US-3.4's rule that a
  constant default (a choice) is not a pin. Leaf pins reuse `Provenance.Pinned` as `PinnedPaths` does; do not add a
  second pin detection.
- `renderResponse`: replace `handSet` with `pins`. `featureQuestionBody` gains `inheritsFrom`. `pagesResponse`
  carries the new `Page` fields.
- Table-driven tests: a derived host, an inherited question and a loaded hand-edited leaf each produce a `Pin` of the
  same shape. Reset removes the pin. Pins survive a profile save/open round trip through the server handlers.

Acceptance: `go test ./...` green; `internal/layering_test.go` still passes (no HTTP in core).

### Step 4: UI — inherited field, override/reset, Review pin list
Files: `config-tool/ui/src/api/render.ts`, `ui/src/api/configuration.ts`, `ui/src/stages/Foundations.tsx`,
`ui/src/stages/QuestionField.tsx`, `ui/src/stages/configurationText.ts`, `ui/src/stages/HandSet.tsx` (→ `Pins.tsx`),
`ui/src/stages/handSetText.ts` (→ `pinsText.ts`), `ui/src/stages/FeatureConfiguration.tsx`, `ui/src/stages/Review.tsx`,
`ui/src/state/reducer.ts` (`seedAnswers`), `ui/src/test/api.ts`, matching `*.test.ts(x)`.

- Extract the pin/reset behaviour of `DerivedField` in `Foundations.tsx` into one shared component (e.g.
  `ui/src/chrome/PinnableField.tsx`). It shows the derived value, *Edit/Override*, the `pinned` badge, and
  *Reset to …* with the value it returns to. Stage 3 hosts and Stage 6 inherited questions both use it; do not write
  a second implementation.
- `QuestionField`: when `q.inheritsFrom` is set, resolve the source value with the client resolver Stage 3 already
  uses. Render the shared field with *inherited from Stage N · <source label>* (copy in `configurationText.ts`; the
  stage title comes from the source's stage). The source label is a link that dispatches `focusField` on
  `answerFieldId(source)`. Wire *Override* and *Reset to inherited*. A pinned field shows `pinned [reset]`
  (MOCKUPS.md *Recurring elements*).
- Review: `Pins.tsx` replaces `HandSet.tsx`. It lists every pin with its label (foundation/question label, or the
  path for a leaf), the pinned value, the source and the value it would inherit, plus a *go ↗* link.
  `FeatureConfiguration` adds *inherited* / *overridden* lines per page.
- `seedAnswers` in `reducer.ts` mirrors the server: it does not seed a question answer equal to its inherited value.
- Vitest, table-driven where possible:
  - the field follows its source until overridden, then never again;
  - reset restores the inherited value;
  - Review lists the overridden field with its source and pinned value;
  - a derived host still pins and resets as before.

Acceptance: `make ui`, `npm test` and `make lint` green.

### Step 5: Docs, ADR 0035 and final verification
Files: `doc/adr/0035-config-tool-inherited-fields.md`, `doc/adr/README.md` (index), `doc/config-tool/FEATURE_MODEL.md`
(questions table + *Cross-cutting values*), `doc/config-tool/USER_JOURNEY.md` (Stage 6 inherited fields),
`config-tool/README.md`, `AGENTS.md` (mark US-5.4 shipped).

- ADR 0035 covers:
  - `inheritsFrom` compiled as a derived default;
  - the narrowed "unanswered writes no key" rule, citing ADR 0034 §3;
  - pin = given answer, so there is no profile field (cite ADR 0023 §1);
  - the type limits;
  - the `serverDomain` choice and the moved target;
  - load seeding that drops values equal to the inherited ones;
  - the single `render.Pins` report replacing `HandSet`.
  It also lists the alternatives: a profile `pins:` field, and bool/number inheritance.
- Run `make test` and `make lint` from `config-tool/`, plus `.github/scripts/check-links.sh` if docker is available.

Acceptance: all suites and lint green; docs index lists ADR 0035.
