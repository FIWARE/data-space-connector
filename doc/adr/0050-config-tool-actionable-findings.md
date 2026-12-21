# 0050 - Every finding names its field, what breaks and where the guide explains it

**Status:** Accepted
**Date:** 2026-12-21
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#validation-rules)
**Amends:** [ADR 0031](0031-config-tool-l2-rules.md) (rule keys), [ADR 0049](0049-config-tool-layered-validation.md)
(finding shape)

## Context

US-6.2 (#146) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md): a finding must take the user to the problem.
It names the field, says what breaks and links the guide, and clicking it opens the field.

After US-6.1 a rule could leave out its field (the kinds that compute one per finding refused a `field` key), its
`message` mixed what to change with why it matters, and the findings that come from no rule (L1 schema, L3 render,
the gate) carried a values path or a template line in their message and no doc.

## Decision

### 1. Four required rule keys

The model load refuses a rule without `stage`, `field`, `consequence` or `doc`.

- `message` says what is wrong and what to change. Kinds that template it keep doing so.
- `consequence` is fixed text saying what breaks, so it holds no template action (`{{`). It never restates the
  guide; `doc` links the guide, and a `#anchor` in it must be a heading of that file.
- `check.Finding` gains `consequence`, copied from the rule.

### 2. `field` on every kind, exact or a prefix pattern

A kind whose finding always points at one field declares that field. A kind that computes the field per finding
(`distinct`, `didWebHost`, `componentUnset`, `releaseCollision`, `needs`, `featureConsistency`, `clusterWideOwner*`,
`serviceReference`, `valuePrefix`) declares either the one field it can emit or the family as a prefix pattern ending
in `*`, such as `answers.host.*`, `infrastructure.postgres.host.*`, `target.*`, `infrastructure.*`, `features.*` or
`overrides.*`.

- The loader refuses a pattern that cannot cover every field the kind can emit (for `valuePrefix`,
  `overrides.<path>` of each listed path; for `releaseCollision`, both `target.namespace` and `target.releaseName`).
- A finding never carries a pattern: `releaseCollision` emits `target.releaseName` itself instead of echoing its
  rule's field.
- Where `field` is a pattern, the stage is checked against what the kind names: the dependency's stage for
  `componentUnset`/`needs`/`clusterWideOwner*`, Target for `releaseCollision`, Features for `featureConsistency`, the
  matched foundations' stage for `distinct`/`didWebHost`/`serviceReference` and Review for `valuePrefix`.
- `model.FieldMatches(pattern, field)` is the one matcher; a test holds every finding of the `check` tests to it.

### 3. Findings from no rule take their text from a Go table

The L1 `schema`, L3 `render-*`/`subchart-schema` and the gate's `render-skipped`/`render-not-run`/`layer-failed`
findings belong to the tool's own layers, not to a chart's model. `internal/check/explain.go` maps their rule id to a
consequence and a repo-relative doc, so the CLI and the API print the same text. Findings about the tool's
environment (`render-skipped`, `render-not-run`, `layer-failed`, `render-dependencies-missing`) point at Review with
no field; `render-chart-version` points at `target.chartVersion`. A schema finding links the chart's values reference
(`README.md#helm-chart`), every other one [Validating before generating](../../config-tool/README.md#validating-before-generating).
The gate passes every L1, L2 and L3 finding through `check.Explain` once, which fills only an empty consequence or doc.
A gate test holds the table's keys equal to `overrides.RuleSchema`, `helmrender.Rule*` and `gate.Rule*`, so a new id
cannot lose its text.

### 4. The values path is a detail, not the message

`check.Finding` gains `path` (the raw values path) and `pathLine` (its line in the composed file, for the Expert
editor). `line` and `template` keep their ADR 0049 meaning. An L1 message loses its path prefix and line suffix;
front ends print the line next to the path. `overrides.Locate` is the one place a path gets its line: the gate and
`POST /api/render` run it over the L2 findings, so a `valuePrefix` finding, which `check` gives only a `path`, gets its
`pathLine` on both endpoints.

### 5. One attribution for L1 and L3

A values path maps to `answers.<id>` or `infrastructure.*` when one answer alone wrote it (`render.Tree.Owner`), else
to `overrides.<path>`, a key in the Expert editor on Review. L3 first walks the path Helm names up to its longest
prefix present in the composed values. `valuePrefix` findings are not attributed; they already name `overrides.<path>`.

- Helm names the whole chain, including the segment that failed (`at <.Values.broken.leaf.name>`), so an exact lookup
  would never attribute. A prefix that is a mapping lacking the next segment counts as no key.
- When no prefix exists, the value is a chart default no key produced: the finding stays on Review with its template
  and line and no field.
- A path read by a subchart's template is prefixed with that subchart's alias. The alias is taken from the template
  that is rendered (the outermost one), because a helper included from another chart reads its caller's `.Values`.
- `path` always keeps the raw path Helm named; only the attribution uses the prefix.

### 6. Navigation reuses the open-question focus

The UI's `focusField` accepts `features.<id>`, which focuses the Stage 5 toggle, and `overrides.<path>`, which opens
the Expert editor at `pathLine`. A feature question's `answers.<feature>.<q>` keeps reaching its Stage 6 page as before.

- A finding row leads with the consequence, then the message, the raw `path` with its line, an L3 `template:line` and
  the doc link. A `features.*` field is labelled with the catalogue feature's title.
- *Open in Expert* always passes `pathLine`, so an L3 finding attributed to a hand-written prefix opens at that
  prefix's line.
- Expert lists the findings it cannot place under their `path`, not their field, so an attributed L1 finding
  (`answers.*`) still shows its values path there.

### 7. The CLI prints the same content

`dsc-config generate -p` and the new `dsc-config validate -p` (all three layers over a profile, mutually exclusive with
`-f`) print each finding as one block: severity, layer, stage and labelled field, then message, consequence, the key with
its line, the template with its line and the doc. A line whose part is empty is left out. Labels come from the bundle
(foundation labels, dependency titles), else the field id.

## Consequences

- A bundle cannot ship a rule that does not say where the problem is and what breaks; both shipped bundles were
  migrated (10.16.0 revision 46, 1.3.6 revision 12).
- Messages got shorter: the why moved to `consequence`, the explanation to the linked guide.
- Adding a computed rule kind means teaching the loader what fields it can emit.

## Alternatives

- **Keep `field` optional for computed kinds.** Rejected: the bundle could no longer be checked for where a finding
  lands, and the UI would have no field family to show for a rule.
- **Put the non-rule texts in the bundle.** Rejected: they describe the tool's layers and environment, which do not
  change with the chart version.
- **Let `message` carry the consequence.** Rejected: the CLI and the UI show the two apart, and a fixed consequence can
  be checked for templates.
