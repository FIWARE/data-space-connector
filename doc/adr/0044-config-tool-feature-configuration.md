# 0044 - Configure each enabled feature on its own Stage 6 page, render only what is on, and write no key for an unanswered question

**Status:** Accepted
**Date:** 2026-12-04
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#configuring-a-feature)
**Amends:** [ADR 0030](0030-config-tool-foundations-render.md) (consequences), [ADR 0031](0031-config-tool-l2-rules.md),
[ADR 0033](0033-config-tool-pinned-hosts.md) (§ 4), [ADR 0037](0037-config-tool-databases.md) (§ 5),
[ADR 0038](0038-config-tool-cluster-scan.md), [ADR 0040](0040-config-tool-external-dependencies.md)

## Context

US-5.3 (#139) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md). Stage 6 was a placeholder. A feature decided only
its own switches ([ADR 0042](0042-config-tool-feature-catalogue.md)), and the `features:` gate on foundations,
infrastructure questions and database rows was display only ([ADR 0033](0033-config-tool-pinned-hosts.md) § 4,
[ADR 0037](0037-config-tool-databases.md) § 5). So a Consumer still got the provider's hosts, and the managed cluster
still got Scorpio's database with `data.scorpio` off. `Feature.Questions` was decoded and unused. The story asks for
one page per enabled feature, in dependency order, with *Ask later* on every field, and for a feature nobody
configured to be listed at review as *using defaults*.

## Decision

### 1. Answer ids are `<feature>.<question>`

A question's answer id is `model.QuestionID(feature, question)`, e.g. `obs.tracing.sampler`. It is stored in
`profile.Answers` like any other answer, and its open field is `answers.<feature>.<question>`. Feature ids
(`identity`, `access`, `data`, `contract`, `market`, `dsp`, `consent`, `ta`, `obs`) and foundation first segments
(`ca`, `dataspace`, `did`, `domain`, `host`, `org`, `proxy`, `resources`, plus the reserved `infra` and `target`) do
not collide. The loader refuses an answer id that equals or prefixes a foundation id, a synthetic id, a reserved ref
or another question's id.

The namespace already holds the toggle answers of `recognize:` rules (`dsp.rainbow.enabled`, `model.ToggleSuffix`), so
the question id `enabled` is reserved, and no answer id may equal a `stage: features` recognize answer. The only
recognize answer that may equal a question's id is that question's own `stage: configuration` rule (§ 7).

### 2. Question types map onto foundation types

| Question type | Answer (`FoundationType`) | Field |
|---|---|---|
| `string` | `string` | text |
| `url` | `url`: http or https, no user info or fragment | text |
| `bool` | `bool` | On / Off radios: unanswered selects neither, so answering with the chart default is one click |
| `number` | `number`: a YAML int or float | numeric |
| `integer` | `integer`: a whole number, a whole JSON float included | numeric |
| `enum` | `choice`, from `options` | radios, one per option |
| `stringList` | `stringList`: non-empty strings, in order, capped | add/remove list |
| `secretRef` | `secretName` | Secret name, never its value |

`number` and `integer` may carry `minimum`; the answer check and the loader enforce it. The two `dsp.edc` replica
questions are `integer` with `minimum: 1`, because the chart schema's `replicaCount` is an integer. `FoundationType.IsString()`
lists `number`, `integer` and `stringList` as not strings, so template refs, `when` conditions, defaults, prefixes,
requirement keys and `value` recognize rules refuse them without a case of their own. A `value` rule may read a number.

`model.compileQuestions` runs after `compileInfrastructure` and appends one synthetic foundation per question:
`Stage: configuration`, `Features: [feature]`, one `copy` target per `renders` path, each with `Features: [feature]`.
`copy` keeps the answer's type. `Bundle.Questions(feature)` returns them in declared order. A `renders` path lies
under one of the feature's `keys`, has no wildcard, is written by no other target, feature switch or question, and
exists in the chart (`model.ChartKeys`, the same test as for `keys` and `renders`).

### 3. `default` is display only

A question's `default` is the chart's own value. The field shows it ("chart default: …") and never pre-fills it. It is
not a derived answer, so an unanswered question writes no key and leaves the chart default in force. An answer equal
to the default does write its key. A test checks every `default` against the chart's `values.yaml`.

Amended by [ADR 0046 §4](0046-config-tool-protected-services.md#4-seeds-are-derived-rows-an-edit-is-a-stored-row): the
seeds of the protected-services table render while their feature is on, like a derived host, although no row was
answered, because the routes are what make the feature reachable.

### 4. A disabled feature contributes no key

When the profile has a role in the catalogue, `render` drops every target whose `Features` holds a feature that is
off (`profile.FeatureOn`), as it already dropped a target a mode excludes. This covers foundation targets, infra
questions, database rows, keyed list elements (a gated element counts as removed), `each` targets and questions. The
rules skip the answers and fields of gated-off foundations the same way, the `distinct` host collision included. The
mode question of a dependency is never dropped.

A target whose path lies under the `keys` of one or more features of the chart is also dropped while all of them are
off (`CompiledTarget.Owners`, `profile.OwnersOff`). That is how a Stage 3 foundation without `features:`, such as
`did.value` at `contract-management.did`, stops writing into a disabled component. A feature that the target's mode
excludes is no owner, because that mode takes its paths over ([ADR 0040](0040-config-tool-external-dependencies.md)).
A mode target may carry its own `features:` for a key only those features use, so the shared operator cluster declares
Scorpio's and the status list server's databases only while those features are on. `access.verification` therefore
owns its components only, which leaves the shared `managedPostgres` unowned. The owner gate is per path, so the rules
and the Secrets list do not apply it: an answer such as `did.value` still renders at its other paths and its rules
keep applying; they skip only what the `features` gate drops.

Two exceptions:

- **The off switch.** A feature's `whenDisabled: render` leaf ([ADR 0042](0042-config-tool-feature-catalogue.md)) is
  the one key a disabled feature writes.
- **No role.** Without a role only a recorded state is on, and gating on it would drop every key of a profile that
  has not reached Stage 2. Nothing is gated, as before, question targets included.

### 5. Pages show exactly what renders

Core package `internal/configuration` returns the pages of `p.Target.Chart`. With a role, a page is a feature
`p.FeatureOn` holds. Without one (§ 4), it is a recorded-on feature, or a feature not excluded by a mode that holds
an answered or kept question, e.g. one a loaded file recognized. So no answer that renders is without a page, and a
profile with no role, no recorded state and no question answer has no pages. A feature with no questions yet still
gets its page, which says the chart defaults apply and links the docs.

Pages come in topological order over `requires` (`resolve.Graph.Order`), catalogue order breaking ties, so
`contract.management` follows `contract.tmforum`. A page's status:

| Status | When |
|---|---|
| `incomplete` | a `required` question is neither answered nor kept (checked first) |
| `defaults` | no question answered or kept, or no questions at all |
| `configured` | otherwise |

`NeedConfiguration` counts the pages that have questions and are not `configured`: the Stage 5 counter and dots. An
unanswered `required` question is also an open question. `POST /api/configuration` returns the pages and the count
without side effects; `GET /api/configuration` lists the question definitions per feature.

### 6. Questions only on features of the bundle's chart

The loader refuses questions on a feature whose `chart` is not the declaring bundle's. A trust-anchor feature's
questions would need the trust-anchor render bundle, which the connector bundle's catalogue cannot reach. So
`ta.onboarding` has no page yet; that is a follow-up.

### 7. Loaded values

`internal/load` back-derives answers only through `recognize:` rules.

- **Scalar questions** (`string`, `url`, `bool`, `number`, `integer`, `enum`, `secretRef`) have exactly one rule at their
  first `renders` path, with `answer: <answer id>` and `stage: configuration`: `toggle` for `bool`, `value` otherwise.
  The loader refuses a scalar question without it. A hand-written value is recognized and becomes the answer, so the
  leaf re-renders instead of being pinned, and a generated file reloads to its answers.
- **`stringList` questions** have no rule: `roundtrip` walks a sequence into index leaves, no marker sits on an item,
  and `readValue` refuses non-scalars.
  - A **hand-written list** is unknown, so `render.pin` pins it whole and it renders as written. The page lists the
    question as *kept*: it counts as answered, and an answer given in Stage 6 does not replace it while the pin holds.
    The field says so and shows the loaded value.
  - A **generated list reloaded without its profile** is owned, so nothing pins it, and its marker lists the answer
    id as `Underived`. The page lists the question as *underived*: it counts as unanswered, the field says the loaded
    file had a value that must be answered again, and Review names it. Reopening the profile restores the answer.

**Writer contract for US-7.1.** No code writes owned markers yet (`dsc-config generate -p` returns
`errGeneratePending`). `Underived` is a marker's answer ids minus those an owned leaf derived, so the warning above
fires only if the writer lists the list question. The writer must therefore list, in each owned marker, every answer
id rendered in its scope, `stringList` question ids included. The tests use hand-built marker fixtures until then.

*Update (#149):* [ADR 0051](0051-config-tool-values-export.md#3-the-writer-closes-every-marker-scope-itself) is that
writer. A scope written only by a `const` target has no answer id, so its marker lists the foundation id instead, and
load skips an id whose compiled targets are all `const` when it counts `Underived`.

## Consequences

- A Consumer no longer gets the provider's hosts, and a disabled feature's database rows, host certificates and
  gated list elements disappear. Profiles with a role render differently from before; profiles without one do not.
- Turning a feature back on restores its keys, because toggles never touch answers.
- Stage 6 needs no code per feature: adding a question is a bundle edit and a `revision` bump.
- `identity.did`, `data.scorpio`, `dsp.rainbow` and `obs.metrics` ship with no questions, because nothing they
  decide is in this chart's values or outside Stages 3 and 4. Their pages say so.
- A hand-written list stays as written until the user removes it from the file; Stage 6 cannot replace it.
- Issuance (US-5.5), policies and protected services (US-5.6), the inherited affordance (US-5.4) and *Advanced*
  (US-5.7) are not part of the pages yet.

## Alternatives

- **A profile field per feature (`features.<id>.answers`).** A second answer store, which save, open, role change
  and the render would all need to learn, where `profile.Answers` and synthetic foundations already work.
- **Default as a derived answer.** Every unanswered question would write the chart default, so every generated file
  would grow keys the user never decided, and a chart default change would be masked.
- **Gate without a role too.** Only recorded features are on without a role, so a profile that has not reached
  Stage 2 would drop every gated key, and a file loaded without a role would lose the keys of its recognized answers.
- **A Go page type per feature.** Ten page components for what is a list of typed fields, and a code change for every
  new question.
- **Read lists back through a marker on the sequence.** `roundtrip` has no node to carry it, and a list rewritten
  item by item would lose a hand edit's comments.
- **Questions on trust-anchor features now.** The trust-anchor bundle has no catalogue, so the render could not
  resolve their answers.
