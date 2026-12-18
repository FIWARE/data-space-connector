# 0045 - Compile an inherited field into a derived default, pin it with a given answer, and report every pin in one list

**Status:** Accepted
**Date:** 2026-12-04
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#inherited-fields)
**Amends:** [ADR 0033](0033-config-tool-pinned-hosts.md) (§ 1, § 2), [ADR 0044](0044-config-tool-feature-configuration.md) (§ 3, § 7)

## Context

US-5.4 (#140) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md). A Stage 6 field that repeats a Stage 3 or
Stage 4 value should show that value as *inherited*, link to where it comes from, and let the user override it per
field and reset the override. Review should list every override. US-3.4 ([ADR 0033](0033-config-tool-pinned-hosts.md))
already did this for hosts: a host derives from the base domain, a given answer pins it, `render.HandSet` lists the
pins and `render.DerivedDiff` tells re-derived from pinned answers. Stage 6 questions had no default that the render
uses ([ADR 0044](0044-config-tool-feature-configuration.md) § 3). The pins of a loaded file (hand-edited leaves,
[ADR 0030 § 7](0030-config-tool-foundations-render.md#7-hand-edits-are-pinned-by-load-classification)) appeared only in
the leaf diff.

## Decision

### 1. `inheritsFrom` is a derived default

A feature question may declare `inheritsFrom: <foundation id>`. `model.compileQuestions` compiles it into one default
`{{ .<source> }}` through the same path as a foundation's `default:` (entry `inheritsFrom`). The question then has
`HasDefault()`, `DefaultRefs() == [source]` and a place in `FoundationOrder` after its source, and
`CompiledFoundation.InheritsFrom()` names the source, so no caller re-parses the template. Render, save, open,
`DerivedDiff` and the pin report treat an inherited field exactly like a derived host.

### 2. An unanswered inherited question writes its key

Once its source resolves, an unanswered inherited question writes the source's value, as a derived host does. This
narrows ADR 0044 § 3 ("an unanswered question writes no key") to questions without `inheritsFrom`. When the source
does not resolve, or its value fails the question's type, nothing is written. On the Stage 6 page an unanswered
question that inherits a value satisfies `required`, but it does not make the page *configured*. The page lists it
under `inherited`, and an answered one under `overridden`.

### 3. A pin is a given answer

*Override* works like the US-3.4 *Edit*: only a value that differs from the inherited one becomes an answer in
`profile.Answers`. *Reset to inherited* drops the answer. As in ADR 0033 § 1 there is no profile field, so a pin
survives save and open and the profile stays at `format: 1`.

### 4. Type limits

`inheritsFrom` is allowed on `string`, `url`, `enum` and `secretRef` questions only, because defaults are string
templates (`compileFoundation` refuses them on bool, number and list types). The source must be a string-typed
foundation that is not a question: a Stage 3 one or a Stage 4 synthetic `infra.*` one. `inheritsFrom` and the
display-only `default` are mutually exclusive. The loader refuses each violation with its own error.

### 5. The bundle's use: the status list server domain

`identity.statuslist` gains the question `serverDomain` (*Status list server domain*) with
`inheritsFrom: host.statusList`. It renders `statusListServer.env.serverDomain`, a target that moves off
`host.statusList`. An unanswered profile renders the same bytes as before. A `stage: configuration` recognize rule
reads the key back. Bundle `revision` 36 → 37.

### 6. Loading does not pin a value equal to the inherited one

A recognized question value that equals its inherited value is not seeded as an answer, so loading a generated file
pins nothing. One Go function decides this: `render.InheritedAnswers(b, p, report)`. It judges only the values the
seed *adds*. An answer that is already given (a saved override, a session edit) is never dropped, even when it equals
the derived value. The inherited value is derived over the merged answers, given answers winning, as
`load.SeedAnswers` merges them. The function takes the profile, so `target.*` and `infra.*` sources resolve on open.
An unresolved source never counts as equal, so its value is seeded and shows as a pin.

- `POST /api/load` judges with a zero target and no infrastructure, as a fresh load seeds into empty answers. It sets
  `inherited: true` on each such report answer. The UI reads the flag on a fresh load only (`fileLoaded`).
- A root-change re-read seeds every answer that is not given yet and ignores the flag. The flag was judged against the
  file's own answers, and the session's answers win over them. At worst, a value equal to the derived one becomes a
  visible pin with *Reset*. It is never replaced silently.
- `POST /api/profile/open` seeds the restored report and then drops the ids `InheritedAnswers` returns for the opened
  profile.

*Amended by US-5.8 (#144):* the function is now `render.DerivedAnswers` and covers every foundation whose default has
refs, so a loaded host equal to `<component>.<domain>` is not seeded as a pin either
([ADR 0033](0033-config-tool-pinned-hosts.md)). ADR 0048 records the change.

### 7. One pin report replaces `HandSet`

`render.Pins(b, p, tree, cat)` lists every pin in one shape, `{kind, id|path, value, inherited, sources, foundation,
label, stage}`: first the answer pins in `FoundationOrder`, then the leaf pins in tree order. `POST /api/render` returns
it as `pins`, which replaces `handSet`, with every source as `{id, label, stage}`. The derived diff's `rederived` and
`pinned` entries also carry `label` and `stage`, so Stage 3 can name a Stage 6 field (*Stage 6 · Status list server
domain*) without a client lookup. `Sources` is plural. An inherited field has its one source. A host lists its
`DefaultRefs()`, and a leaf lists the answers its target reads, sorted (empty for a `const` target).

What counts as an answer pin is still US-3.4's rule: a given answer of a foundation with a default whose
`DefaultRefs()` is not empty, `infra.*` ids excluded. `DefaultRefs()` includes reserved refs and `defaultWhen`
condition ids, so an answered `resources.profile` (← `target.environment`) stays a pin, and its source links to the
Stage 1 environment field.

### 8. Leaf pins are reported, not reset

A leaf pin is a hand edit inside the loaded values file. The profile references that file and never copies its
overrides ([ADR 0025](0025-config-tool-profile.md)), so the tool could only un-keep one leaf by recording the released
paths in a new profile field, and that field would go stale as soon as the file changes. Review therefore shows a leaf
pin with its kept and rendered value and the hint *kept from the loaded file — change or remove the key there and load
it again*. *Reset* is offered for answer pins only: derived hosts and inherited fields.

### 9. A silenced foundation is neither diffed nor pinned

A foundation is *silenced* when it has at least one target and the render drops every one of them (an off feature
under a role, or a mode's exclusion). `DerivedDiff` (judged on `next`) and the answer pins of `Pins` skip it. Its
override stays in `profile.Answers` and is listed again once the feature is back on. A foundation without targets
(e.g. `dataspace.autoRegistration`) is never silenced, so nothing changes for today's hosts.

`resolve()` sets no feature gate, because `Render` applied the role's gate from `opts.Catalogue` itself. So one helper,
`resolveGated(b, p, cat)`, sets up resolution plus `p.FeatureGated(cat, b)` and `p.OwnersOff(cat, b)`. `Render`,
`DerivedDiff(b, prev, next, cat)` and `Pins(b, p, tree, cat)` all call it. The zero catalogue gates nothing.

## Consequences

- Stage 3 hosts and Stage 6 inherited fields share one UI component (`ui/src/chrome/PinnableField.tsx`) and one pin
  report. Review lists every pin with its source links, *go ↗*, and *Reset* for answer pins.
- A new inherited field is a bundle edit and a `revision` bump. No code per field.
- Loading a generated file and opening a saved profile give the same pins as before the save.
- `render.HandSet` and the `handSet` response field are gone. Pins of a loaded file now appear in Review, not only in
  the leaf diff.
- A leaf pin can only be released by editing the file. This is deliberate (§ 8).

## Alternatives

- **A profile `pins:` field.** A second record of what a given answer already says, which save, open and role change
  would all have to keep in step.
- **A profile list of released leaf paths.** It would copy part of the file's overrides into the profile, against
  ADR 0025, and goes stale as soon as the file changes.
- **A client-side copy of the seeding rule.** Two implementations of "equal to the inherited value", which drift.
  The server flags the answers, and the UI only reads the flag.
- **Sending the session's answers with a root-change re-read.** It would change the `POST /api/load` request shape
  for a rare action. The worst case without it is one visible, resettable pin (§ 6).
- **Bool and number inheritance.** Defaults are string templates. Typed defaults would need a second default
  mechanism, and no shipped question needs one.
- **Listing a disabled feature's override as a marked pin.** The render writes nothing for it, so Review would offer
  a reset with no visible effect. The override comes back with the feature.
