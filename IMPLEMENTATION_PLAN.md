# Implementation Plan: [E5 Features] US-5.3 — Stage 6: only configure what is on

## Overview
Stage 6 is a placeholder, and features decide only their own `enabled` switches. Foundation, infrastructure and row
targets ignore the `features:` gate, which today is display only. This ticket makes three changes. A disabled feature
contributes no key. Each feature declares an ordered `questions:` list in the bundle, compiled into synthetic answers
that render through the existing target functions. A generic Stage 6 shows one page per enabled feature, in dependency
order, with a rail entry per page and *Ask later* on every field. An unanswered question writes nothing, and a feature
nobody configured is listed on Review as *using defaults*. The footer counter from Stage 5 resolves against these pages.

Facts the steps rely on (verified on `config-tool` @ ce060512, bundle `model/10.16.0/bundle.yaml` revision 29):
- `model.Feature` (`internal/model/roles.go`) has `Questions []string` and `Secrets []string`, which are decoded but
  unused ("reserved for US-5.3/5.5/5.6"). `keys` are the owned subtrees. `renders` are the switch leaves, checked by
  `checkRenders`/`checkSharedRenders`/`checkRenderCollisions`/`checkKeyRoots`. `model.ChartKeys` (`chartkeys.go`)
  resolves a path against `values.schema.json` and falls back to `values.yaml`/Chart.yaml below open subcharts.
  `SubchartOnlyKeys` lists the hand-checked paths it cannot see.
- Synthetic foundations: `compileInfrastructure(b *Bundle)` (`internal/model/infrastructure.go`) appends compiled
  `infra.*` foundations to `b.foundations`. `CompiledFoundations()`/`Foundation(id)` therefore see them, and
  `render.resolve` accepts their answers. `CompiledTarget.Features` ("the features gating the foundation, question or
  row the target was compiled from") is already carried, and `model.StageConfiguration = "configuration"` exists.
- Foundation id first segments are `ca dataspace did domain host org proxy resources` (plus the reserved `infra`,
  `target`). Feature ids start with `identity access data contract market dsp consent ta obs`, so they do not collide.
- Render (`internal/render/render.go`): `resolution.dropped(f, t)` already drops a target via
  `profile.Exclusion.Drops(t.Features, f.ID)` (modes, ADR 0030). `featureLeaves` (`features.go`) writes a feature's
  `Value` while it is on and its `Off` while it is off with `whenDisabled: render`, and runs only when `p.Role != ""` and
  `opts.Catalogue.Chart != ""`. `profile.FeatureOn(cat, b)`/`FeaturesOn` (`internal/profile/exclusion.go`) are the single
  notion of on, and without a role only a recorded state is on. `composeLists`/`eachLeaves` (`elements.go`) render
  keyed elements and `each` targets. `internal/check/check.go` `droppedFoundation`/`droppedField` skip excluded
  foundations, and `componentUnset` already checks `p.FeaturesOn`.
- `internal/resolve.Graph` (`NewGraph(cat.Features)`) holds the requires edges in catalogue order. It has
  `Dependants`/`RequiredBy`, but no topological order yet.
- Server routes are in `internal/server/server.go` (`POST /api/features`, `POST /api/render`, `GET /api/foundations`
  in `render.go`, `role.go`). Every route is token-checked, and the route table test is in `server_test.go`.
- UI: the rail is static in `ui/src/stages.ts` (`StageId.Configuration` renders a placeholder `comingIn: 'Epic 5 …'`),
  with ids and labels in `state/stageIds.ts`, `chrome/Rail.tsx` and `chrome/Footer.tsx` (`neighbour`). Fields use
  `stages/AnswerField.tsx` with the open-field id `answers.<id>` and `chrome/AskLater.tsx`
  (`fieldLabel(field, state.foundations, state.dependencies)`). Open questions come from `state/openQuestions.ts`
  selectors, and the Stage 5 UI is `stages/Features.tsx` + `featuresText.ts`. Review (`stages/Review.tsx`,
  `useReviewRender.ts`) shows the render diff and findings. No "need configuration" counter exists yet.
- Catalogue entries to configure here, with their `keys`: `identity.did` [did], `identity.statuslist` [statusListServer],
  `data.scorpio` [scorpio], `contract.tmforum` [tm-forum-api], `dsp.edc` [fdsc-edc, identityhub], `dsp.rainbow`
  [rainbow], `dsp.config` [dataSpaceConfig], `obs.tracing` [tracing, opentelemetry-collector, opentelemetry-operator],
  `obs.traceStore` [tempo, grafana], `obs.metrics` [prometheus, grafana, fdsc-dashboard]. `data.scorpio` and
  `ta.onboarding` carry a "Configured by its questions (US-5.3)" comment. `ta.onboarding` is a trust-anchor feature
  and stays out of scope, as do issuance (US-5.5), policies and protected services (US-5.6), the inherited affordance
  (US-5.4) and Advanced (US-5.7).

Decisions (the ADR in Step 8 records them; steps follow them):
1. **Answer ids** are `<feature id>.<question id>` (e.g. `obs.tracing.sampler`). They are stored in `profile.Answers`,
   and the open field is `answers.<feature>.<question>`. The loader refuses an id that equals or prefixes a foundation
   id, a synthetic id, a reserved ref or another question's id. The `<feature>.<question>` namespace already holds the
   toggle answers of `recognize:` rules (`dsp.rainbow.enabled`, `model.ToggleSuffix`, read by `server/role.go`), so
   the question id `enabled` is reserved, and a question answer id must not equal a `stage: features` recognize answer.
   The only recognize answer that may equal a question id is the question's own `stage: configuration` rule
   (Decision 7).
2. **Question types** map onto the existing `FoundationType`s: `string`→`string`, `bool`→`bool`,
   `enum`→`choice` (with `options`), `secretRef`→`secretName`, plus two new types: `number` (a YAML int or float) and
   `stringList` (a list of strings, kept in order). Each `renders:` path compiles to a `copy` target of the answer, so
   the value keeps its type. These are the render functions the foundations use. Neither new type is a string:
   `FoundationType.IsString()` is a blocklist today, so it must list both, or every check that asks "is this a
   string answer" (template refs, `when` conditions, defaults and prefixes, requirement keys, recognize rules) would
   wrongly accept a number or a list.
3. **`default` is display-only**: it is the chart default the field shows. It is never a derived answer, so an
   unanswered question renders no key, and an answer equal to the default does render.
4. **Feature gating**: when the profile has a role in the catalogue, any target whose `Features` contains a feature
   that is off is dropped from the render. That covers foundations, infra questions, rows, elements, `each` targets and
   questions. The rules skip the answers of gated-off foundations the same way. Without a role nothing is gated, as
   today, question targets included. The one key a disabled feature still writes is its own `whenDisabled: render`
   off switch (ADR 0032).
5. **Pages show exactly what renders**: one page per feature of the target chart whose questions render, including
   features with no questions yet (those pages show "nothing to configure yet" plus the docs link). With a role that is
   every feature `p.FeatureOn` holds. Without a role nothing is gated (Decision 4), so it is every recorded-on feature
   (`FeatureOn` without a role) plus every feature that holds an answered question, e.g. one recognized from a loaded
   file. No answer that renders is ever without a page that shows it, and a profile with no role, no recorded state and
   no question answer has no pages. Pages come in topological order over `requires`, with catalogue
   order as the tie-break. A page has one of three statuses:
   - `defaults`: no question answered or kept from the loaded file (Decision 7), or no questions at all.
   - `incomplete`: a `required` question is unanswered.
   - `configured`: otherwise.

   *Need configuration* (Stage 5 dot + footer counter) counts pages that have questions and are not `configured`.
   An unanswered `required` question is also an open question.
6. Questions are only allowed on a feature whose `chart` is the declaring bundle's chart; trust-anchor questions need
   the trust-anchor render bundle and are a follow-up.
7. **Loaded values**: `internal/load` back-derives answers only through `recognize:` rules. A leaf under an owned
   marker without a rule stays owned and underived, and a hand-written leaf without a rule is unknown and pinned
   (`render.pin` keeps the loaded value over the rendered one).
   - Scalar questions (`string`, `bool`, `number`, `enum`, `secretRef`) get one `recognize:` rule at their first
     `renders` path, with `answer: <answer id>` and `stage: configuration`. The kind is `toggle` for `bool` and
     `value` for the others. A hand-written value is then recognized and becomes the answer, so the leaf re-renders
     instead of being pinned, and a generated file reloads to its answers. A loader check refuses a scalar question
     without that rule.
   - `stringList` questions are not back-derived. `roundtrip` walks a sequence into index leaves
     (`supportedModels[0]`, …), no marker can sit on a sequence item, and `readValue` refuses non-scalars. What happens
     to a loaded list depends on where it came from, because `render.pin` pins only from `Report.Unknown`/`Skipped`:
     - **Hand-written list** (no owned marker over it): its leaves are unknown, so `render.pin` pins the list whole
       and it renders exactly as written. The page reports the question as *kept from the loaded file*: for status
       it counts as answered, and an answer given in Stage 6 does not replace it while the pin holds. The field says
       so and shows the loaded value.
     - **Generated list reloaded without its profile**: its leaves are owned, so nothing pins them, and the marker
       lists the question's answer id as `Underived`. This is the same situation as an underived infra answer today:
       the profile has to supply the value. The question counts as unanswered, so the next generate drops the list.
       That must not be silent: the page reports the question as *underived*, the field says the loaded file had a
       value that could not be read back and must be answered again, and Review names it on the page (Step 7).
       With the profile reopened alongside, the answer is in `profile.Answers` and nothing is lost.
     - **Writer contract.** No code writes owned markers yet: `roundtrip.MarkerPrefix` is only read (`findMarker`),
       `render` returns a `Tree`, and `dsc-config generate -p` returns `errGeneratePending` until US-7.1. `Underived`
       is the marker's `AnswerIDs` minus the ids an owned leaf derived (`load/classify.go`), so the warning above
       fires only if the writer lists the list question. The contract the future writer must follow, recorded in
       ADR 0034 (Step 8): an owned marker lists every answer id rendered in its scope, `stringList` question ids
       included. This ticket does not build the writer; its tests use hand-built marker fixtures.

Rules for every step: the core stays free of `net/http` (`internal/layering_test.go`). The model is data in
`model/10.16.0/bundle.yaml`, and every change to it bumps `revision` (check the current value first). No magic
constants, table-driven tests, and a one-line GoDoc/JSDoc on new exported identifiers, matching the files' existing
density. No secret value reaches values, profile or logs: `secretRef` holds a Secret *name* only. Run from
`config-tool/`: `go test ./...`, `make lint`, and for UI steps `make ui` + `npm test` (in `ui/`). This plan wins where
the US-5.3 line in `AGENTS.md` is shorter.

## Steps

### Step 1: Model — `questions:` type, compilation into synthetic answers, loader checks
In `internal/model`, replace `Feature.Questions []string` with `Questions []Question`, where:
`Question{ID, Label, Help, Type QuestionType, Options []Option, Default any, Required bool, Docs string, Renders []string}`.
Leave `Secrets` as is.
- Add `QuestionType` constants `string|bool|number|enum|stringList|secretRef` and a mapping to `FoundationType`. Add
  `TypeNumber` and `TypeStringList` to `FoundationType.Check` (number: int or float, no string; stringList: a list of
  non-empty strings, capped by a named constant). Neither type may be used by a declared foundation unless the
  existing checks already allow it; keep the change minimal.
- `FoundationType.IsString()` (`foundations.go`) is a blocklist (`t != TypeBool && t != TypeCredentialTypes`). Add
  `TypeNumber` and `TypeStringList` to it, so neither counts as a string (Decision 2). Its callers then refuse both
  without further change: the template ref check and the `when` condition check in `foundations.go`, the
  default/prefix checks, `requirements.go` and `infrastructure.go`. Grep for `IsString` and confirm no other caller
  needs a case.
- New file `internal/model/questions.go`: `compileQuestions(b *Bundle)` runs after `compileInfrastructure`. For every
  catalogue feature of `b.Chart` with questions, it appends one `CompiledFoundation` per question: id
  `QuestionID(feature, q)`, `Stage: StageConfiguration`, `Features: [feature]`, one `copy` target per `renders`
  path, with `CompiledTarget.Features = [feature]`. Export `QuestionID` and `(Bundle) Questions(featureID)` (the
  compiled foundations of one feature, in declared order) for core and server.
- Loader checks (errors name `feature/question`), each with a table-driven case in `questions_test.go` using a
  fixture under `internal/model/testdata/`:
  - the id matches the foundation id pattern, is unique within the feature and is not `enabled` (Decision 1);
  - the answer id does not equal or prefix any foundation, synthetic or reserved id, and does not equal a
    `stage: features` recognize answer (Decision 1);
  - every scalar question has exactly one `recognize:` rule at its first `renders` path with its answer id and
    `stage: configuration`, and a `stringList` question has none (Decision 7). `compileQuestions` therefore runs before
    `checkRecognizedFoundations`, which then sees the question's compiled foundation and checks its stage and kind.
    Its `switch` (`model.go` ~L390) falls through to `!f.Type.IsString()`, so after the `IsString` change it refuses
    both new types. Add an explicit `case f.Type == TypeNumber: want = KindValue` before that, so a `value` rule reads
    a number (`scalarValue` already yields int64/float64, which `Check` accepts). `TypeStringList` stays refused by
    the `IsString` fallthrough, which enforces "a `stringList` question has no rule" for any rule that names it;
  - the type is known; `enum` has at least one option and only `enum` has options; `Default` passes the type's
    `Check` (and is one of the options for an enum);
  - type cases that pin the `IsString` change: a `value` rule on a `stringList` question fails; a `value` rule on a
    `number` question loads; a `tpl` target or default that references a `number` or a `stringList` answer fails; a
    `when` condition on either fails;
  - `renders` is not empty, and every path parses, has no wildcard and lies under one of the feature's `keys`;
  - no path is written by a foundation/infra target, a feature `renders` entry or another question
    (reuse `renderOwners`/`checkRenderCollisions`);
  - questions on a feature of another chart are refused (Decision 6);
  - `Docs`, when set, follows the same rule as `Feature.Docs`.
- Extend the existing ChartKeys test (the one that checks feature `keys`/`renders` against the schema) so that it also
  checks every question `renders` path of every shipped bundle. This test answers the acceptance criterion "every
  renders: path exists in values.schema.json". Fall back to `SubchartOnlyKeys` only for paths that are documented
  there.
- Update the comment on `Foundation.Features` / `CompiledFoundation.Features`, and the bundle header comment block
  (lines ~1–160 of `model/10.16.0/bundle.yaml`), to document `questions:`. Do not add question data yet.
- Acceptance: `go test ./internal/model/...` is green, and the shipped bundles still load (none has questions yet).

### Step 2: Render and rules — a disabled feature contributes no key
Turn the display-only feature gate into a render gate (Decision 4).
- `internal/render/render.go`: when `p.Role != ""` and `opts.Catalogue.Chart != ""`, build
  `on := p.FeatureOn(opts.Catalogue, b)`. Extend `resolution` with that predicate (nil means no gating) and make
  `dropped` also return true when any of `t.Features` is off. Apply the same predicate in `composeLists` and
  `eachLeaves` (`elements.go`), so that keyed elements and `each` targets of a disabled feature disappear too. A gated
  list element counts as removed, exactly like an excluded one (`markRemoved`). Keep `featureLeaves` as is: the off
  switch is the only key a disabled feature writes.
- `internal/check/check.go`: extend `droppedFoundation` with the same predicate (`check.Evaluate` already receives the
  catalogue), so rules and open questions ignore answers and fields of gated-off foundations, the `distinct`
  host-collision rule included. Keep the existing rule that the mode question of a dependency is never dropped.
- Update the comments that say gating is "US-5.3" or "display only": `foundations.go` (`Features` fields), the bundle
  header (lines ~31 and ~111–112) and the render package doc. Bump the bundle `revision`, since the meaning of
  `features:` changed.
- Tests (table-driven, `internal/render/gating_test.go` + a case in `internal/check`):
  - with role `provider` and a feature turned off, no leaf of the rendered tree comes from a target whose `Features`
    holds it. The only exception is the feature's `whenDisabled: render` off switch (`Fn == FnFeature`, value `Off`).
    Cover a host foundation, an infra row (e.g. postgres for `data.scorpio`) and a list element;
  - the same profile without a role renders exactly as before;
  - turning the feature back on restores the leaves, because answers are untouched.
- Keep `internal/render/provider_test.go` green. If a gated leaf disappears for the reference profile, fix the
  profile's feature set rather than the gate, and add rows to the exclusion table only with a reason.

### Step 3: Bundle data — questions for the straightforward features
Fill `questions:` in `model/10.16.0/bundle.yaml` for `identity.did`, `identity.statuslist`, `data.scorpio`,
`contract.tmforum`, `dsp.edc`, `dsp.rainbow`, `dsp.config`, `obs.tracing`, `obs.traceStore` and `obs.metrics`, and bump
`revision`.
- Ask only the handful of questions a user actually decides per feature, and default nothing beyond the chart. Good
  candidates, which the step confirms against `charts/data-space-connector/values.yaml`:
  - `dsp.config`: `supportedModels`, `supportedProtocols`, `authenticationProtocols` (stringList).
  - `obs.tracing`: `tracing.sampler` (enum of the OTEL samplers), `tracing.samplerArg` (string) and
    `tracing.propagators` (string).
  - `identity.statuslist`, `dsp.rainbow`, `data.scorpio`, `contract.tmforum`, `dsp.edc`: one or two domain-level
    choices that live under the feature's own key and are not already written by a foundation or infra target. Hosts,
    databases, Vault and OTLP endpoints are Stage 3/4 and stay there. A replica count only where the chart declares
    the key: `identityhub.replicaCount` and the `fdsc-edc` one exist in values.yaml. `rainbow-deployment.yaml` and
    `status-list-server-deployment.yaml` hard-code `replicas: 1`, so those features get no replica question. Scorpio
    and TMForum get one only if `ChartKeys` resolves the subchart key.
  - **A missing chart key means no question.** This step never adds a key to `values.yaml`, the schema or
    `SubchartOnlyKeys` to make a question fit; chart changes are out of scope.
  - `identity.did`, `obs.traceStore`, `obs.metrics`: a few subchart keys, only where `ChartKeys` resolves them.
  A feature may end up with zero questions when nothing fits. It still gets its page, so say why in a YAML comment.
- Each question has `label` and `help` wording in the style of the prototype (take wording, not code), `docs` pointing
  at the role guide where a section exists, and `default` equal to the chart's value.
- Add the `recognize:` rule of every scalar question (Decision 7) next to the existing value rule.
- Remove the "Configured by its questions (US-5.3)" comment where it no longer holds. Keep the `ta.onboarding` one,
  since that is a follow-up.
- Tests:
  - Step 1's schema-path test now covers real data.
  - A new test checks that every question `default` equals the chart's `values.yaml` value at its first `renders`
    path, where that path is in the chart's own `values.yaml`.
  - `internal/render`, table-driven over every question of the bundle: an unanswered question renders no key; an
    answer equal to the chart default renders that key; an answer renders at every `renders` path with the answer's
    type.
  - `internal/load`, table-driven over two fixtures in `internal/load/testdata/`:
    - a marker-carrying file built by hand, as `roundtrip/marker_test.go` does, since no writer exists yet
      (Decision 7): `# dsc-config:owned obs.tracing.sampler` over `tracing.sampler` and
      `# dsc-config:owned dsp.config.supportedModels` over `dataSpaceConfig.supportedModels`, as the writer contract
      demands. The scalar leaf is owned
      and its answer is derived; the list leaves are owned, the list question is listed as underived on its marker,
      and nothing is pinned;
    - a hand-written file that sets `tracing.sampler` and `dataSpaceConfig.supportedModels`: the sampler is
      recognized and answers `obs.tracing.sampler`, and the list index leaves are unknown.
  - `internal/render`, on the hand-written fixture: the recognized scalar re-renders (not pinned), the list is pinned
    whole and keeps the loaded items, and answering the list question leaves the pin in place.

### Step 4: Core — ordered pages and their status (`internal/configuration`)
Add a pure core package `config-tool/internal/configuration`, importing `model`, `profile`, `resolve` and `render`.
`render` is needed only for `Answers`. The package must not import `net/http`.
- `resolve`: add `(g *Graph) Order(ids []string) []string`, a topological sort over `requires` restricted to `ids`,
  with catalogue order as the tie-break. It must be cycle-safe: it terminates, and catalogue order wins on a cycle.
  Add table-driven tests for chains, diamonds and an unrelated feature.
- `configuration.Pages(cat, b model.Bundle, p profile.Profile, loaded Loaded) ([]Page, error)` returns
  `Page{Feature string; Questions []string /* answer ids */; Answered []string; Kept []string /* pinned by the loaded file */; Underived []string /* in a loaded marker, not read back */; Missing []string /* required, neither answered nor kept */; Status Status}`.
  `Loaded{Pinned []string; Underived []string}` is the zero value when nothing is loaded. `Pinned` holds the chart
  paths of the render leaves with `Provenance.Pinned`, and `Underived` the union of the load report markers'
  `Underived` answer ids. A question is kept when one of its `renders` paths, or a path under it, is pinned. A
  question is underived when its answer id is in `Underived` and it is neither answered nor kept; it counts as
  unanswered for the status (Decision 7). The pages follow Decision 5:
  the features of `p.Target.Chart` that `p.FeatureOn(cat, b)` holds, and without a role also the features with an
  answered question. They come in `Order`. The `Status` constants are `defaults`/`incomplete`/`configured`; kept
  counts as answered.
  `NeedConfiguration(pages) int` counts the pages that have questions and are not `configured`.
  As built: a missing `required` question ranks first, so an untouched page holding one is `incomplete`, not
  `defaults`. Without a role a kept question admits its page like an answered one (a pinned leaf renders), and a
  feature a chosen mode excludes never gets a page. A question both kept and answered is listed only in `Kept`.
- Tests:
  - three enabled features give exactly three pages, in dependency order (e.g. `contract.management` after
    `contract.tmforum`);
  - a disabled or excluded feature has no page;
  - an untouched page has status `defaults`, one answered question gives `configured`, and an unanswered `required`
    question gives `incomplete`;
  - without a role, no recorded state and no question answer there are no pages; without a role, a recorded-on
    feature gets its page, and so does a feature with an answered question (Decision 5);
  - a question whose path is in `Loaded.Pinned` is listed in `Kept` and turns an untouched page into `configured`;
  - a list question in `Loaded.Underived` is listed in `Underived`, the page stays `defaults`, and answering it moves
    it to `Answered`;
  - a profile on the trust-anchor chart gets only trust-anchor features.
  The required case needs a fixture bundle, because the shipped data may declare no required question.
- Add the Stage 6 open questions to the core's open-question/unanswered computation used by `generate` if one exists.
  An unanswered required question is unanswered, and the existing `open` marking works on its `answers.<id>` field
  unchanged.

### Step 5: Server API — question definitions and pages
In `internal/server` (new file `configuration.go`, routes registered in `server.go`):
- `GET /api/configuration?chart=&version=` returns the question definitions per feature, in catalogue order. Each
  feature carries `{feature, title, summary, docs, questions: [{answerId, id, label, help, type, options, default,
  required, docs, renders: [{path, component}]}]}`. Use `render.Targets` for `component`, as `handleFoundations` does.
- `POST /api/configuration` takes `{profile, sourceSHA256?}`, prepares the profile like `handleFeatures`
  (`prepareProfile`), and returns `{pages: [...], needConfiguration: n}`. When a loaded file is in play, it renders
  with the same overrides as `POST /api/render` and passes the pinned leaf paths and the
  markers' underived answer ids to `Pages` as `configuration.Loaded`. It has no side effects.
- Every route stays token-checked. Add both routes to the route table test in `server_test.go`, plus handler tests:
  unknown chart/version gives 404; three enabled features give three pages; answering a question changes that page's
  status and makes `POST /api/render` emit the key; an untouched page makes no key appear. Check that a profile save
  and open round trip keeps question answers.
- No secret value: a `secretRef` answer is a name and is logged like any other answer, i.e. not at all.

### Step 6: UI — generic question renderer and the Stage 6 pages
- `ui/src/api/configuration.ts` (+ test): typed clients for both endpoints, following `api/features.ts`.
- State: load the question definitions alongside the foundations (store slice `questions`). Track
  `configurationPage` (the feature id currently shown) in the reducer. `fieldLabel` (used by `AskLater`) resolves
  `answers.<feature>.<question>` to the question label.
- `ui/src/stages/QuestionField.tsx`: one input per type: text (string), checkbox (bool), numeric input (number), radio
  or select (enum), an ordered add/remove list (stringList) and a Secret-name input (secretRef, with the existing
  Secret-name validation and the "name only, never the value" hint). It shows the chart default as placeholder text
  ("chart default: …") and never pre-fills it into the answer. Clearing a field removes the answer, which gives back
  *unanswered*. A kept question (Decision 7) shows the loaded value and says that the loaded file's value stays. An
  underived question says that the loaded file had a value the tool could not read back, and that it is dropped
  unless answered here.
  Every field carries `<AskLater field=…>`.
- `ui/src/stages/Configuration.tsx`: renders the current page with title, summary, guide link and "Chart keys: …"
  (component list) as in MOCKUPS S6a, then its questions in declared order. A page without questions says that the
  feature uses the chart defaults and has nothing to configure yet. Text lives in `configurationText.ts`.
- Rail and footer: `stages.ts` replaces the `Configuration` placeholder with the component. `Rail.tsx` shows one
  sub-entry per page under *Configuration*, from `POST /api/configuration`, with a dot on pages that need
  configuration. `Footer.tsx` Previous/Next walks the pages within Stage 6 before leaving the stage. With no enabled
  feature, Stage 6 says so and links Stage 5.
- `state/openQuestions.ts`: add a `configurationIssues` selector (unanswered required questions plus marked fields).
  Wire it as the stage's `selector`.
- Vitest: three enabled features give three rail sub-entries and three pages; a disabled feature has none; each type
  renders and edits its answer; clearing removes the answer; Ask later marks the field and the label shows in the open
  list; the page walk with Previous/Next works.

### Step 7: UI — Stage 5 counter and the Review *using defaults* list
- `stages/Features.tsx`: show a dot on every enabled feature whose page needs configuration. The footer counter reads
  `N features need configuration` (copy in `featuresText.ts`, singular/plural) from `needConfiguration`, and it
  refreshes when a toggle or an answer changes. Zero hides it.
- `stages/Review.tsx`: add a *Feature configuration* section that lists each page with its status. `defaults` reads
  *using defaults*, `incomplete` names the missing questions and links the page, and `configured` names the answered
  questions and, separately, the ones kept from the loaded file. On any status, a page with underived questions
  names them as *in the loaded file, not read back: answer or it is dropped* and links the page (Decision 7). Without
  a role the section lists the pages of Decision 5, so an answer recognized from a loaded file is never left out.
- Vitest: the counter matches the fixture; answering the last question of a page decrements it; an untouched page
  appears on Review as *using defaults*; an answered page appears as configured; and a page with an underived list
  question names it on Review.
  As built: the counter and dots count the store's pages reclassified by `currentPage` (as the rail does), not the
  server's `needConfiguration`, so they follow an answer before the debounced re-list; a page whose feature was just
  turned off loses its dot at once. Review links every page, and the section is `stages/FeatureConfiguration.tsx`.

### Step 8: ADR, docs and context file
- `doc/adr/0034-config-tool-feature-configuration.md` (format of 0033) records Decisions 1–7, including the answer id
  scheme, the type mapping, display-only `default`, the render and rule gate with its no-role exception and the off
  switch exception, page order and status (with the no-role page rule), the trust-anchor limitation and the loaded
  value handling (recognize rules for scalars, pinned hand-written lists, underived generated lists), plus the writer
  contract for US-7.1: an owned marker lists every answer id rendered in its scope, `stringList` question ids
  included. Add it to `doc/adr/README.md`. Update the
  ADRs that defer to US-5.3 (0020, 0021, 0023, 0024, 0027, 0028, 0030) only where a short "resolved by ADR 0034" note
  is the convention.
- `doc/config-tool/FEATURE_MODEL.md` (the `questions` row and catalogue section), `USER_JOURNEY.md` (Stage 5 counter,
  Stage 6) and `config-tool/README.md` (Stage 6, the new endpoints and the gating behaviour change for role profiles).
- `AGENTS.md`: change the US-5.3 line from *planned* to *shipped* with the ADR number, and change the US-5.2 line to
  *shipped*.
- Run `.github/scripts/check-links.sh` if Docker is available. Run the full `go test ./...`, `make lint`, `make ui` and
  `npm test`.
