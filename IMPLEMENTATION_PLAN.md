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
1. **Answer ids** are `<feature id>.<question id>` (e.g. `dsp.rainbow.dbName`). They are stored in `profile.Answers`,
   and the open field is `answers.<feature>.<question>`. The loader refuses an id that equals or prefixes a foundation
   id, a synthetic id, a reserved ref or another question's id.
2. **Question types** map onto the existing `FoundationType`s: `string`→`string`, `bool`→`bool`,
   `enum`→`choice` (with `options`), `secretRef`→`secretName`, plus two new types: `number` (a YAML int or float) and
   `stringList` (a list of strings, kept in order). Each `renders:` path compiles to a `copy` target of the answer, so
   the value keeps its type. These are the render functions the foundations use.
3. **`default` is display-only**: it is the chart default the field shows. It is never a derived answer, so an
   unanswered question renders no key, and an answer equal to the default does render.
4. **Feature gating**: when the profile has a role in the catalogue, any target whose `Features` contains a feature
   that is off is dropped from the render. That covers foundations, infra questions, rows, elements, `each` targets and
   questions. The rules skip the answers of gated-off foundations the same way. Without a role nothing is gated, as
   today. The one key a disabled feature still writes is its own `whenDisabled: render` off switch (ADR 0032).
5. **Pages**: one page per enabled feature of the target chart, including features with no questions yet. Those pages
   show "nothing to configure yet" plus the docs link. Pages come in topological order over `requires`, with catalogue
   order as the tie-break. A page has one of three statuses:
   - `defaults`: no answered question, or no questions at all.
   - `incomplete`: a `required` question is unanswered.
   - `configured`: otherwise.

   *Need configuration* (Stage 5 dot + footer counter) counts pages that have questions and are not `configured`.
   An unanswered `required` question is also an open question.
6. Questions are only allowed on a feature whose `chart` is the declaring bundle's chart; trust-anchor questions need
   the trust-anchor render bundle and are a follow-up.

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
- New file `internal/model/questions.go`: `compileQuestions(b *Bundle)` runs after `compileInfrastructure`. For every
  catalogue feature of `b.Chart` with questions, it appends one `CompiledFoundation` per question: id
  `QuestionID(feature, q)`, `Stage: StageConfiguration`, `Features: [feature]`, one `copy` target per `renders`
  path, with `CompiledTarget.Features = [feature]`. Export `QuestionID` and `(Bundle) Questions(featureID)` (the
  compiled foundations of one feature, in declared order) for core and server.
- Loader checks (errors name `feature/question`), each with a table-driven case in `questions_test.go` using a
  fixture under `internal/model/testdata/`:
  - the id matches the foundation id pattern and is unique within the feature;
  - the answer id does not equal or prefix any foundation, synthetic or reserved id (Decision 1);
  - the type is known; `enum` has at least one option and only `enum` has options; `Default` passes the type's
    `Check` (and is one of the options for an enum);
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
  - `identity.statuslist`, `dsp.rainbow`, `data.scorpio`, `contract.tmforum`, `dsp.edc`: replica count (number) and
    one or two domain-level choices that live under the feature's own key and are not already written by a foundation
    or infra target. Hosts, databases, Vault and OTLP endpoints are Stage 3/4 and stay there.
  - `identity.did`, `obs.traceStore`, `obs.metrics`: a few subchart keys, only where `ChartKeys` resolves them.
  A feature may end up with zero questions when nothing fits. It still gets its page, so say why in a YAML comment.
- Each question has `label` and `help` wording in the style of the prototype (take wording, not code), `docs` pointing
  at the role guide where a section exists, and `default` equal to the chart's value.
- Remove the "Configured by its questions (US-5.3)" comment where it no longer holds. Keep the `ta.onboarding` one,
  since that is a follow-up.
- Tests:
  - Step 1's schema-path test now covers real data.
  - A new test checks that every question `default` equals the chart's `values.yaml` value at its first `renders`
    path, where that path is in the chart's own `values.yaml`.
  - `internal/render`, table-driven over every question of the bundle: an unanswered question renders no key; an
    answer equal to the chart default renders that key; an answer renders at every `renders` path with the answer's
    type.
  - `internal/load`: a loaded file that sets a question path classifies it as owned, and back-derives the answer
    where `invert` supports `copy`.

### Step 4: Core — ordered pages and their status (`internal/configuration`)
Add a pure core package `config-tool/internal/configuration`, importing `model`, `profile`, `resolve` and `render`.
`render` is needed only for `Answers`. The package must not import `net/http`.
- `resolve`: add `(g *Graph) Order(ids []string) []string`, a topological sort over `requires` restricted to `ids`,
  with catalogue order as the tie-break. It must be cycle-safe: it terminates, and catalogue order wins on a cycle.
  Add table-driven tests for chains, diamonds and an unrelated feature.
- `configuration.Pages(cat, b model.Bundle, p profile.Profile) ([]Page, error)` returns
  `Page{Feature string; Questions []string /* answer ids */; Answered []string; Missing []string /* required, unanswered */; Status Status}`.
  The pages are the enabled features (`p.FeatureOn(cat, b)`) whose `Chart` is `p.Target.Chart`, in `Order`. The
  `Status` constants are `defaults`/`incomplete`/`configured` (Decision 5).
  `NeedConfiguration(pages) int` counts the pages that have questions and are not `configured`.
- Tests:
  - three enabled features give exactly three pages, in dependency order (e.g. `contract.management` after
    `contract.tmforum`);
  - a disabled or excluded feature has no page;
  - an untouched page has status `defaults`, one answered question gives `configured`, and an unanswered `required`
    question gives `incomplete`;
  - without a role there are no pages;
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
  (`prepareProfile`), and returns `{pages: [...], needConfiguration: n}`. It has no side effects.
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
  *unanswered*. Every field carries `<AskLater field=…>`.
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
  questions.
- Vitest: the counter matches the fixture; answering the last question of a page decrements it; an untouched page
  appears on Review as *using defaults*; and an answered page appears as configured.

### Step 8: ADR, docs and context file
- `doc/adr/0034-config-tool-feature-configuration.md` (format of 0033) records Decisions 1–6, including the answer id
  scheme, the type mapping, display-only `default`, the render and rule gate with its no-role exception and the off
  switch exception, page order and status, and the trust-anchor limitation. Add it to `doc/adr/README.md`. Update the
  ADRs that defer to US-5.3 (0020, 0021, 0023, 0024, 0027, 0028, 0030) only where a short "resolved by ADR 0034" note
  is the convention.
- `doc/config-tool/FEATURE_MODEL.md` (the `questions` row and catalogue section), `USER_JOURNEY.md` (Stage 5 counter,
  Stage 6) and `config-tool/README.md` (Stage 6, the new endpoints and the gating behaviour change for role profiles).
- `AGENTS.md`: change the US-5.3 line from *planned* to *shipped* with the ADR number, and change the US-5.2 line to
  *shipped*.
- Run `.github/scripts/check-links.sh` if Docker is available. Run the full `go test ./...`, `make lint`, `make ui` and
  `npm test`.
