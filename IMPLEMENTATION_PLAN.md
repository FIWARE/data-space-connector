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
  generated file does not pin it. A value that differs is seeded and is reported as a pin. Only values the seed
  *adds* are judged: an answer already given (a saved override, a session edit) is never dropped, even when it equals
  the derived value. The derived value is computed over the merged answers, given answers winning, exactly as
  `load.SeedAnswers` merges them. One Go function decides this; the server flags the answer in the load report and
  the UI only reads the flag, and only on a fresh load (see Step 4 for the root-change re-read).
- **What counts as an answer pin stays US-3.4's `HandSet` rule, unchanged:** a given answer of a foundation that has
  a default with a non-empty `DefaultRefs()`, `infra.*` ids excluded. `DefaultRefs()` includes reserved refs and
  `defaultWhen`/`AskedWhen` condition ids, so an answered `resources.profile` (← `target.environment`) stays a pin,
  as `TestHandSetResourceProfile` asserts today. US-5.4 does not change that.
- **Leaf pins are reported, not reset, from the tool.** A leaf pin is a hand edit inside the loaded values file. The
  profile references that file and never copies its overrides (ADR 0015), so un-keeping one leaf would need a new
  profile field listing released paths. That field would also go stale as soon as the file changes. Review therefore
  shows a leaf pin with its rendered value and says how to reset it: remove or change the key in the file and load it
  again. *Overrides can be reset* applies to answer pins: derived hosts and inherited fields.
- **A silenced answer is neither diffed nor pinned.** `DerivedDiff` and `HandSet` loop over `FoundationOrder` with
  no feature gate, which was harmless while no configuration-stage question had a default. A foundation is
  *silenced* in a resolution when it has at least one target and the render drops every one of them
  (`resolution.dropped`: an off feature under a role, or an exclusion). `DerivedDiff` (judged on `next`'s resolution)
  and the answer pins of `Pins` skip a silenced foundation. Its override stays in `profile.Answers` untouched and is
  listed again once the feature is back on. A foundation without targets (e.g. `dataspace.autoRegistration`) is never
  silenced, and one with a single surviving target stays listed, so nothing changes for today's hosts.
  The role half of `resolution.dropped` (`r.gated`, `r.ownersOff`) is set today only inside `Render`, from
  `opts.Catalogue`; `resolve()` leaves it nil. So the setup moves into one unexported helper,
  `resolveGated(b, p, cat model.Bundle)` (`resolve` plus `p.FeatureGated(cat, b)` / `p.OwnersOff(cat, b)`), which
  `Render`, `DerivedDiff` and `Pins` all call, and both of the latter take the role catalogue:
  `DerivedDiff(b, prev, next, cat)` and `Pins(b, p, tree, cat)`. The server already holds `cat` in `handleRender`.
  The zero bundle gates no feature, exactly as `Render` with a zero `Options.Catalogue` does today.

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
a new `internal/render/seed.go`, `internal/render/render.go` (`resolveGated`, `silenced`) + `derived.go` + `handset.go`
(catalogue parameter, `silenced`), their existing callers' tests, `internal/load/load.go` (`Answer.Inherited` only),
`internal/server/profile.go`, `internal/server/render.go` (pass `cat` to `DerivedDiff`/`HandSet`),
`internal/server/api.go` (`handleLoad`).

- Bundle: move `{path: 'statusListServer.env.serverDomain', fn: copy, ...}` off `host.statusList`. Add question
  `serverDomain` (type `string`, label, help, `inheritsFrom: host.statusList`,
  `renders: [statusListServer.env.serverDomain]`) to `identity.statuslist`. Add its `value` recognize rule
  (`stage: configuration`, ADR 0034 §7) and bump `revision: 37`. `model.ChartKeys` and the catalogue tests must still
  pass.
- Render (no new render code except `resolution.silenced` below; prove it with table-driven tests over a minimal
  profile):
  - unanswered + source resolved → the key carries the source value;
  - the source changes → the key follows;
  - answered (pinned) → the key keeps the answer when the source changes;
  - answer deleted (reset) → the key follows again;
  - source unresolved → no key;
  - feature off with a role → no key.
  - `HandSet` lists the pinned question. `DerivedDiff` lists it as *pinned, not updated*, and as *re-derived* after
    a reset.
  - feature off with a role (and, separately, an exclusion that drops the feature): changing `domain.base` lists
    `serverDomain` in neither `DerivedDiff.Rederived` (unanswered) nor `DerivedDiff.Pinned` (answered). This needs the
    silenced check and the catalogue plumbing from *Decisions*: add `resolveGated(b, p, cat)` in `render.go` and make
    `Render` use it instead of setting `r.gated`/`r.ownersOff` itself. Add an unexported `resolution.silenced(f)`
    built on `resolution.dropped` (the render's own gate, not a second one). `DerivedDiff(b, prev, next, cat)` and
    `HandSet(b, p, cat)` resolve through `resolveGated` and skip a silenced foundation; `DerivedDiff` judges it on
    `next`. `handleRender` passes the `cat` it already computed. Without `cat` the feature-off rows would not
    detect anything, so they are the test that the plumbing is in place.
  - a zero catalogue: `DerivedDiff`/`HandSet` list exactly what they list today (existing tests, updated for the new
    parameter only).
  - a host foundation with some targets dropped by an exclusion but one left is still diffed (no regression).
  - `provider_test.go` stays green against `k3s/provider.yaml` with the target moved.
- Loading: add one core helper, `render.InheritedAnswers(b model.Bundle, p profile.Profile, r load.Report)
  ([]string, error)`. It takes the profile, not a bare answer map, because `resolve` builds its namespace from the
  profile: the reserved `target.*` refs from `p.Target` and the `infra.*` answers from `p.InfraAnswers()`. It returns
  the ids of report answers of `inheritsFrom` questions that are **absent from `p.Answers`** and whose value equals
  the question's value derived through `resolve` over a copy of `p` whose `Answers` are
  `load.SeedAnswers(r, p.Answers)` with that id removed. Given answers are therefore never judged, and they win over
  the report's when the source is derived. A source that does not resolve (e.g. an `infra.*` answer the profile does
  not hold) yields no derived value (`resolution.resolved` already gates the default), so the report's value is not
  equal and is seeded: the safe side, a visible pin. It lives in `render`, not `load`, because `render` already
  imports `load`. This is the only implementation of the rule; both callers use it:
  - `internal/server/profile.go` calls it with the opened profile (target and infrastructure included) *before*
    `load.SeedAnswers`, then seeds and deletes the returned ids from the result. A saved override stays, whatever
    value it has.
  - the `POST /api/load` handler (fresh load and root-change re-read alike) calls it with a profile holding only the
    report's chart (zero target, no answers, no infrastructure), because the request carries none, and sets a new
    `load.Answer.Inherited bool` (`json:"inherited,omitempty"`) on each returned entry. That judges against the
    file's own answers, which is the session a fresh load starts (`fileLoaded` seeds into empty answers). A question
    whose source needs the target or infrastructure is then never flagged, so it is seeded and shows as a resettable
    pin. `load` only declares the field; the server fills it, so `load` still does not import `render`. The request
    shape of `POST /api/load` does not change.

  Test both callers with one shared table:
  - a generated `serverDomain` reloads unpinned (dropped / flagged);
  - a hand-edited one reloads pinned (kept / not flagged);
  - profile open: a saved override equal to the current derived value survives (not judged, because it is given);
  - profile open: a file value equal to the file-derived value but different from the value derived with the
    profile's own `host.statusList` is kept, because the profile's answer wins in the merge;
  - a fixture question with `inheritsFrom: infra.<dep>.<q>`: on profile open with that infra answer set, a file value
    equal to it is dropped; on `POST /api/load` (no infrastructure) the same value is not flagged and is seeded;
  - a fixture source whose default reads `target.release`: judged against the profile's target on open, and not
    flagged by `POST /api/load` with its zero target.
- `internal/configuration`: add `Inherited []string` (unanswered inherited questions whose value resolves) and
  `Overridden []string` (answered inherited questions) to `Page`. An inherited value satisfies `Required`, so the
  question is not *missing*. It does not make the page *configured*: only given answers and kept values do. Update
  the table-driven tests.

Acceptance: `go test ./...` green; an existing profile without the new answer renders byte-identical keys.

### Step 3: One pin report for derived hosts, inherited fields and loaded hand edits — server API
Files: `config-tool/internal/render/handset.go` (→ `pins.go`), `internal/render/handset_test.go` (→ `pins_test.go`),
`internal/render/infrastructure_test.go`, `internal/profile/pinned_test.go` (both call `render.HandSet` today),
`internal/model/` (label helper + test), `internal/server/render.go`, `internal/server/configuration.go`, server tests.

- Replace `HandSet`/`HandSetAnswer` with `render.Pins(b, p, tree, cat model.Bundle) ([]Pin, error)`. `cat` is the
  role catalogue, carried over from Step 2's `HandSet(b, p, cat)`, so the answer pins resolve through `resolveGated`
  and see the role's feature gate. `Pin` has:
  - `Kind`: `answer` or `leaf`, as named constants;
  - `ID` (answer pins) or `Path` (leaf pins);
  - `Value`: the kept value (for a leaf, only when `Provenance.Kept`);
  - `Inherited`: the derived value for an answer pin, `Provenance.Rendered` for a leaf pin;
  - `Sources []string`: every id the derived value depends on, sorted. For an answer pin it is `[InheritsFrom()]`
    when set, otherwise `DefaultRefs()` taken as is. That list deliberately keeps:
    - reserved refs (`target.environment`, `target.release`, `target.namespace`), which name Stage 1 fields, so an
      answered `resources.profile` has `Sources == [target.environment]`;
    - `defaultWhen`/`AskedWhen` condition ids, because they pick which default applies, so the value follows them
      too.

    Because the pin rule requires a non-empty `DefaultRefs()` (see *Decisions*), `Sources` is never empty for an
    answer pin. For a leaf pin it is `Provenance.Answers`, which is empty for a `const` target.
  - `Foundation`: the owning answer id for a leaf pin (`Provenance.Foundation`); for an answer pin, its own `ID`.
  - `Label` and `Stage`: the bundle label and stage of `ID` (answer pin) or `Foundation` (leaf pin), from the helper
    below. Labels are bundle data, so the core may carry them (ADR 0018).

  No single "primary" source is picked anywhere: the server sends all `Sources`, and the UI shows each one as its
  own link (Step 4).
- Label helper: `model.Bundle.AnswerLabel(id) (label string, stage Stage, ok bool)`. It covers declared Stage 3
  foundations, Stage 4 synthetic `infra.*` questions and Stage 6 feature questions, because `CompiledFoundation` has
  no label and `/api/foundations` serves only `b.Foundations`. It also covers the three reserved refs with
  `StageTarget` and their Stage 1 field labels, since they can appear in `Sources`. A table-driven test asserts that
  every id in `CompiledFoundations()` and every reserved ref yields `ok` and a non-empty label.
- Each pin's `Sources` go out as `[{id, label, stage}]`, labelled by the same helper, so the UI needs no label lookup.
- `DerivedDiff` labels: the render response wraps each `rederived` and `pinned` entry with `label` and `stage` from
  `AnswerLabel`. `DerivedChange`/`PinnedAnswer` stay unchanged in the core, and the server adds the labels. Without
  this, Stage 3 shows the raw id `identity.statuslist.serverDomain` once that question has a derived default.

  Answer pins come first, in `FoundationOrder`, and leaf pins follow in tree order. The answer-pin condition is
  `HandSet`'s, moved over verbatim (an ungated constant default, i.e. empty `DefaultRefs()`, is a choice, not a pin).
  Answer pins skip a silenced foundation (`resolution.silenced` over `resolveGated(b, p, cat)`, Step 2), so a
  disabled feature's override is not listed, neither marked nor reset; it reappears when the feature is on again.
  Leaf pins need no extra gate, because a dropped target renders no leaf. Leaf pins reuse `Provenance.Pinned` as
  `PinnedPaths` does; do not add a second pin detection.
- `renderResponse`: replace `handSet` with `pins`; `handleRender` passes its `cat` to `Pins`. `featureQuestionBody` gains `inheritsFrom`. `pagesResponse`
  carries the new `Page` fields.
- Table-driven tests:
  - a derived host, an inherited question and a loaded hand-edited leaf each produce a `Pin` of the same shape;
  - a host whose template reads two answers lists both in `Sources`;
  - `TestHandSetResourceProfile` is kept and moved to `pins_test.go` as `TestPinsResourceProfile`. Its assertion
    stays: a given `resources.profile` is a pin whose `Inherited` is the environment's profile. It now also asserts
    `Sources == [target.environment]`. The un-given case still lists nothing;
  - a foundation with a `defaultWhen` lists the condition id in `Sources`;
  - an answered `serverDomain` with `identity.statuslist` off under a role is absent from `Pins`, and present again
    after the feature is turned back on, with the same value;
  - reset removes the pin;
  - a loaded hand-edited leaf is still a pin after a profile save/open, and it is gone after a load of the same
    file without that key. (An unrecognized key kept at its rendered value stays a pin: the render keeps every
    unknown loaded leaf, and the kept value no longer follows its sources.);
  - pins survive a profile save/open round trip through the server handlers;
  - the render response labels a re-derived `identity.statuslist.serverDomain` with its question label and stage 6.
- Between this step and Step 4 the Review pin list is empty, because `Review.tsx` still reads `result?.handSet`.
  That is accepted on the work branch, and Step 4 switches it to `pins`.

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
- Review: `Pins.tsx` replaces `HandSet.tsx`. It lists every pin with its server-sent `label` (plus the path for a
  leaf), the pinned value, the value it would inherit and every entry of `Sources` as its own link, with the
  server-sent label. One helper, `sourceFieldId(id)`, maps a source to the field `focusField` takes: a reserved ref
  to its Stage 1 field (`target.release` → `releaseName`), an `infra.*` id to its Stage 4 field, anything else to
  `answerFieldId(id)`. There is no link when `Sources` is empty. Each pin also gets a *go ↗* link.
  - An answer pin offers *Reset*, which dispatches the same answer removal as the field's *Reset to …*.
  - A leaf pin offers no reset. Instead it shows the hint *kept from the loaded file — change or remove the key there
    and load it again* (copy in `pinsText.ts`).
- Stage 3 `DerivedDiff` in `Foundations.tsx` uses the server-sent `label` on each `rederived`/`pinned` entry instead
  of `labelOf(state.foundations, id)`, and names the stage for an entry from another stage (*Stage 6 · Status list
  server domain*). The entry stays in the Stage 3 diff, because the edit that moved it was made there.
  `FeatureConfiguration` adds *inherited* / *overridden* lines per page.
- `seedAnswers` in `reducer.ts` takes an option to skip report answers flagged `inherited` (Step 2). It does not
  compare values itself, so the rule has a single Go implementation.
  - `fileLoaded` (`loadedAnswers`) skips flagged entries. It seeds into empty answers, so the server judged against
    exactly the answers the session gets.
  - `rootChanged` ignores the flag and seeds every entry that is not given yet, as today. The session already holds
    answers that win over the file's, so the flag, judged against the file's own answers, may be wrong there: the
    file's `serverDomain` could differ from what the session derives. Seeding it keeps the file's value. At worst a
    value equal to the derived one becomes a visible pin in Review, with *Reset*, and is never silently replaced.
    Sending the session's answers with the re-read was rejected: it would change the `POST /api/load` request shape
    for a rare action.
- Vitest, table-driven where possible:
  - the field follows its source until overridden, then never again;
  - reset restores the inherited value;
  - Review lists the overridden field with its source and pinned value;
  - a derived host still pins and resets as before;
  - Stage 3: changing the domain lists the unanswered inherited field by its label under *re-derived*, and after an
    override under *pinned, not updated*;
  - Review: a pin with two `Sources` shows two links, and a leaf pin with none shows no source link;
  - Review: an answered `resources.profile` links its source to the Stage 1 environment field;
  - Review: an answer pin's *Reset* removes the answer, and a leaf pin shows the reload hint and no *Reset*;
  - `fileLoaded` skips an entry flagged `inherited` and seeds the same entry unflagged;
  - `rootChanged` seeds a flagged entry that is not given, and never overwrites a given one.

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
  - load seeding that drops values equal to the inherited ones, decided by `render.InheritedAnswers` alone. Only
    newly seeded values are judged, against the merged answers, so a saved override always survives open. The UI
    reads the report's `inherited` flag on a fresh load only, and a root-change re-read seeds without it;
  - the single `render.Pins` report replacing `HandSet`, with plural `Sources` and server-sent labels (also on the
    Stage 3 derived diff);
  - the answer-pin rule kept from US-3.4: `Sources` include reserved refs and condition ids, so an answered
    `resources.profile` stays a pin;
  - leaf pins are reported but not reset from the tool, and why (ADR 0015: the profile does not copy overrides);
  - a silenced foundation (every target dropped by the render's gate) is left out of `DerivedDiff` and of the
    answer pins, while its override stays in the profile. The role gate is set up once in `resolveGated`, so
    `DerivedDiff` and `Pins` take the role catalogue like `Render` does;
  - `InheritedAnswers` takes the profile, so `target.*` and `infra.*` sources resolve on open; `POST /api/load`
    judges with a zero target and no infrastructure, and an unresolved source leaves the value seeded as a pin.
  It also lists the alternatives: a profile `pins:` field, a profile list of released leaf paths, a client-side copy
  of the seeding rule, sending the session's answers with a root-change re-read, bool/number inheritance, and
  listing a disabled feature's override as a marked pin.
- Run `make test` and `make lint` from `config-tool/`, plus `.github/scripts/check-links.sh` if docker is available.

Acceptance: all suites and lint green; docs index lists ADR 0035.
