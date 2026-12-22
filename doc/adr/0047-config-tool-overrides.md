# 0047 - One overrides layer, edited through Advanced rows, the Expert editor and Review, merged over the render and validated against the bundle's chart schema

**Status:** Accepted
**Date:** 2026-12-16
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#hand-overrides)
**Amends:** [ADR 0019](0019-config-tool-stack.md) (the *Advanced forms* library), [ADR 0023](0023-config-tool-roundtrip-byte-patches.md)
(new `Delete`, `Splice` and `SetText` patches), [ADR 0024](0024-config-tool-load-classification.md) (`load.Result.Hand`,
`load.Report.HeaderChartVersion`)

## Context

US-5.7 (#143) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md): a user must be able to set a chart key the tool
has no question for, so the tool is never a dead end. Each Stage 6 page gets an *Advanced* section generated from
`values.schema.json`, a global *Expert YAML* editor edits the generated file, and anything set there is an override:
kept verbatim, never re-rendered.

What the tool had before this story:

- Overrides arrive only with a loaded `values.yaml`. The server keeps the latest `*load.Result`; `render.Options.Overrides`
  reads it, and `render.pin` pins every rendered leaf that overlaps a *hand edit*, which is the load report's unknown
  and skipped entries ([ADR 0024](0024-config-tool-load-classification.md), [ADR 0045](0045-config-tool-inherited-fields.md)).
- `roundtrip` keeps the source bytes and edits them as byte patches: `Set`, `Lookup`, `Merge` and `Write`, but no
  `Delete` ([ADR 0023](0023-config-tool-roundtrip-byte-patches.md)).
- No function composes the render with the loaded file into bytes; `dsc-config generate` still returns "pending" until
  US-7.1.
- `internal/validate` is a stub, and the chart schema is not embedded in the binary.
- `values.schema.json` describes only the chart's own keys (`identityhub`, `rainbow`, `dataSpaceConfig`, `tracing`,
  ...). Most feature `keys` lie below open subchart keys (`keycloak`, `decentralizedIam`, `fdsc-edc`, `scorpio`, ...)
  that carry `additionalProperties: true` and no `properties`. Trust-anchor has no schema at all.
- The profile never copies the values file's content, because unowned keys may hold plaintext secrets
  ([ADR 0025](0025-config-tool-profile.md#2-overrides-are-referenced-not-copied)).

## Decision

### 1. One layer, two provenances

The overrides layer is a `roundtrip.Document` plus the set of *hand* paths. With a loaded file the layer is that file;
without one it is an empty document with the root `[]`. Every override is listed with its origin: `loaded` (an unknown
or skipped entry of the load report) or `hand` (set in this session).

The layer owns the set of *live* loaded overrides. It starts as the load report's unknown and skipped paths. `Remove`
and `Replace` take an entry out of it when they delete that key, and a loaded override edited in place becomes a hand
path. A key taken out of the layer stays out: removing a later hand edit at that key deletes it instead of restoring
the loaded bytes. The report the render reads is rebuilt from this set (`overrides.Result`), never kept as loaded. Hand edits are
byte patches on the document, so comments and positions survive. There is no second override store.

### 2. Hand paths pin like unknown keys

`load.Result` gains `Hand []string` (file paths in `ParsePath` syntax, root included), and `render.handEdits` appends
it. A hand edit of an owned key therefore wins over the render. The layer flags it as a `conflict`; this story only
marks it, and US-9.4 resolves it.

### 3. Compose is a merge

`overrides.Compose(layer, tree)` parses the layer's bytes and runs `roundtrip.Merge` of `tree.Nested()`, wrapped under
the layer's root, so the overrides win. It returns the bytes plus the *units* the render wrote, with their lines and
whether the old layer had each one (`Prior`). This is "the generated file" the Expert editor shows, and the function
US-7.1 writes to disk.

*Update (#149):* `Compose` also retires owned leaves the render no longer writes, but only in a marker run whose
`source.generated` record still matches; other such leaves are kept and reported as `retire-kept`
([ADR 0051 §2](0051-config-tool-values-export.md#2-only-owned-keys-are-rewritten-or-retired)). A rendered unit edited in
such a run is overwritten and reported as `overwrite-edited`
([§9](0051-config-tool-values-export.md#9-edited-rendered-units-are-overwritten-until-us-94-and-reported)).

### 4. The editor's save is a replace

A *unit* is the granularity at which `Merge` writes: a scalar leaf or a whole list (`Merge` sets non-map values whole,
and the render owns lists whole). Maps are recursed into.

`Replace(layer, text, composed)` builds the new layer **from the text**, so the comments and positions the user typed
survive verbatim, and then takes back what the render put there:

1. Text equal to `composed` (ignoring line separators and a leading BOM, which the editor may normalise) returns the
   layer unchanged, so the file comes back byte for byte.
2. The text is converted to the layer's line separator and BOM and parsed into a new document. A parse error is
   `invalid-yaml` or `multi-document`; a duplicate key that `composed` did not have is `duplicate-key`.
3. Each rendered unit is compared, byte for byte from its key line to the end of its value, with its span in
   `composed`:
   - **equal**: the user left it alone. The old layer's bytes come back when `Prior` is set (a loaded owned leaf that
     the render overwrote gets its loaded value back); a unit the render added is deleted;
   - **different**: a hand path at that unit. A changed list becomes one hand path for the whole list;
   - **absent**: restored as *equal* and reported as *re-rendered*, because deleting a rendered key is not an override.
4. Mappings the render created are deleted bottom-up once step 3 has left them empty. One the user added a key to
   stays.
5. Every other unit is not the render's. New or changed, it is a hand path. Present in `composed` and missing from the
   text, it leaves the layer and is reported, so the chart default applies. This covers a loaded override, a hand
   override, and a loaded recognized or owned leaf that no answer renders. `Replace` never edits the profile's answers
   (like toggles, [ADR 0043](0043-config-tool-feature-resolution.md)).
6. The secret guard (§ 8) runs on every leaf of every new hand unit, list elements included.
7. `Compose` of the new layer must decode to the same values as the text, except for the re-rendered keys.

A unit the render wrote over an alias or a `<<`-inherited value is restored whole when unchanged; an edit inside it is
refused (`alias-path` / `merge-key`), and the user edits the anchor instead. An edit of an anchor is a hand path where
the anchor is defined; the mappings that merge it and the aliases that use it stay unchanged. A changed, added or
deleted `<<` source is refused with `merge-key`. An anchor edit that changes what such a restored unit resolves to is
refused with that unit's code too: the text still holds the render's inlined copy, so the save could not compose back
to it. That anchor is edited in the loaded file. Deleting a whole mapping that merges an anchor reports the keys `<<`
gave it as removed.

### 5. Advanced rows come from the core, not from a form library

`internal/advanced` flattens a feature's `keys` subtrees into typed rows: path, type, enum, default, description,
current value and origin.

- Where the schema describes a key, the row comes from the schema.
- Below an open subchart key, the rows come from the leaves of the chart's `values.yaml`. The type is inferred from the
  default, and the description is the comment above the key without its `# --`.
- *Add a key* takes a path under the feature's keys plus a YAML value. A path that overlaps a written path (§ 6) is
  refused with `owned-key`, which points to the Expert editor.
- A string, number, boolean or enum row stores its value through `Doc.Set`. An object or array row and *Add a key*
  store the YAML **as text**: `Doc.SetText` splices the user's bytes under the key, re-indented only, so comments,
  quoting, flow style and key order stay as typed.
- A set whose value equals the layer's current one changes no bytes but still records a hand path, unless the path
  already is a hand path or a live loaded override. This is how a user confirms a loaded owned leaf (a conflict, § 2).

Two thirds of the feature keys have no schema, and a Go table test can check the flattening; a JSON-Schema form
renderer would cover neither. The UI therefore renders the typed rows itself, which deviates from
[TECH_STACK.md](../config-tool/TECH_STACK.md#libraries) and [ADR 0019](0019-config-tool-stack.md).

### 6. Which keys a page lists

A page lists the leaves under its feature's `keys`, minus:

- every path the tool writes and everything that overlaps one (equal to, below or above a written path). Written paths
  are the targets of every foundation, question and feature `renders` entry, every list in the bundle's `lists:`
  table, the lists `each` targets walk, and the protected-service lists
  ([ADR 0046](0046-config-tool-protected-services.md)). The render composes those lists element by element, so an
  array row would turn the whole list into a pinned hand path and silently drop the rendered elements. They have their
  own fields; the Expert editor still shows them, marked owned. An open map that contains a written path is not one
  YAML value; its other known children are listed as rows. A target gated by `Only` or `When` is a written path only
  while its gate holds under the current answers: with `resources.profile: custom` or a `bundled` Postgres, the
  resources blocks and the `external`-only database keys are rows, and *Add a key* accepts them;
- keys under a narrower `keys` entry of another feature, so each key shows on one page only;
- rows the secret guard refuses (§ 8). The guard judges a row, never a mapping the walk passes through, so
  `token.enabled` stays a row.

### 7. A schema per bundle, validated coalesced

- The `values.schema.json`, `values.yaml` and `Chart.yaml` of the chart a bundle targets are embedded as
  `model/<v>/chart/`, synced by `make chart-sync`, and a Go test fails when they differ from `charts/<chart>/`.
  `Chart.yaml` lets `model.ReadChartKeys` read the copy at runtime. The directory is named after the *bundle* version,
  but its files are the chart at HEAD; `make chart-sync` writes the copied `Chart.yaml`'s `version:` to `chart/VERSION`,
  the only chart version the embedded schema stands for. Trust-anchor ships no schema.
- Values are decoded as Helm reads them, through `sigs.k8s.io/yaml` with YAML 1.1 scalars (an unquoted `yes`/`on`/`off`
  is a boolean), never through the yaml.v3 node tree, so a verdict never differs from Helm's.
- **The header's `chartVersion` keeps its one meaning: a bundle version.** `load.chooseBundle` matches it against the
  bundle versions and [ADR 0024](0024-config-tool-load-classification.md) back-derives it into `target.chartVersion`.
  The field name is kept for compatibility, and no code compares it with `chart/VERSION`.
- `load.Report` gains `HeaderChartVersion`: the header's `chartVersion` as read, empty without a header or the field.
  `ChartVersion` stays the bundle actually used.
- `validate.Values` validates the composed values deep-merged over the embedded `values.yaml` defaults (`null` deletes
  a key, as in Helm), because Helm validates coalesced values. Each error carries its path and its line in the composed
  file. `validate` has no severity.
- `overrides.Findings` turns the errors into findings (field `overrides.<path>`, stage `review`) for the render response
  and the CLI. They are **errors** when the file's own bundle validated it,
  `rep == nil || rep.HeaderChartVersion == "" || rep.HeaderChartVersion == rep.ChartVersion`, and **warnings**
  otherwise:

  | Case (`load.Report.ChartVersionFrom`) | Severity |
  |---|---|
  | `FromHeader`: the header names a bundle this binary ships | error |
  | `FromRequested`: a reopened profile or `generate -p` | error; warning when the header names another bundle |
  | `FromLatest`, no header or no `chartVersion` (a hand-written file) | error |
  | `FromLatest` with a header version this binary lacks | warning |
  | no loaded file | error |

  A warning carries "validated against chart <VERSION> (bundle <used>); this file names bundle <header version>". A
  key another chart accepts therefore never blocks, one this chart refuses is still shown, and reopening a profile never
  changes the severity.

### 8. No secret value through the hatch

The bundle gains `overrideGuard`, matched against a leaf's final segment or its whole path through a glob (`*` one
segment, `**` any number, `[*]` any list element):

- `secretKeyPatterns` (final segment): `password`, `*Password`, `secret`, `clientSecret`, `*ClientSecret`,
  `client_secret`, `*-client-secret`, `*_secret`, `token`, `*Token`, `adminKey`, `apiKey`, `privateKey`;
- `secretPaths`: `identityhub.superuser.key`, `extraManifests[*].stringData.**`, `extraManifests[*].data.**`;
- `referenceKeys`, which name a Secret or a key inside one and win over the patterns: `existingSecret`, `secretName`,
  `secretKey`, `passwordKey`, `existingSecret*Key`, `tokenUrl`, `tokenPath`, ..., `enable_*` (operator switches such
  as `enable_cross_namespace_secret`, which `*_secret` would match), anything below `secretKeyRef`, and the glob
  `**.paths.secret`. There is no blanket `*Key` exclusion, because `adminKey` and `apiKey` are secret material;
- `secretEnvNames`, for Kubernetes env lists, whose leaf is always `value`: the literal `value` of a list element
  whose `name` matches, case-insensitively, `*PASSWORD*`, `*PASSWD*`, `*_PASS`, `*SECRET`, `*TOKEN`, `*_KEY`,
  `*APIKEY` or `*CREDENTIALS` (`POSTGRES_PASSWORD` in `tm-forum-api.additionalEnvVars`). A `valueFrom` reference passes;
- `secretEnvMaps` (`**.env`, `**.extraEnv`), for map-style env blocks such as `identityhub.env`, whose keys are env
  names: a key matching `secretEnvNames` is refused. `envValueFrom` is not an env map, so it passes.

`Set` and `Replace` refuse a hand value at a matching path with `secret-key` ("set it through a Secret reference");
`Replace` checks every leaf of a changed unit. The guard reads a value as Helm does: a mapping's `<<` keys and an alias
of a mapping or list are judged as leaves at the path that uses them, so an anchor edit is also judged wherever a
`<<` or an alias reaches it. A `Set` of an env element's `name` judges the
whole element, so a rename cannot turn a typed `value` into a guarded one. A `secret:` holding a mapping is not a leaf
and never matches. Loaded values stay as loaded, because the tool did not write them, even when an edit moves them to
another list index or renames their element.
Override values never reach a log line or the profile.

### 9. Typed refusals

Every refusal is a `RefusalError{Path, Reason}` with a stable code: `alias-path`, `merge-key`, `duplicate-key`,
`unsupported-scalar`, `anchor-in-use`, `not-mapping`, `invalid-yaml`, `multi-document`, `secret-key`,
`outside-feature`, `owned-key`, `flow-context` (a multi-line `SetText` into a flow mapping) and `schema`. The server
answers 422 with `{path, reason, message}`, and the UI shows one sentence per code.

### 10. Persistence

[ADR 0025](0025-config-tool-profile.md#2-overrides-are-referenced-not-copied) holds: the profile never copies overrides.
Hand overrides live in the layer and persist through the written values file (US-7.1). A reopened file brings them back
as `loaded` overrides, and an edited owned key comes back as a US-9.4 conflict. Until US-7.1 ships, saving a profile
with hand overrides adds the note "N hand-made overrides live only in this session until the values file is written",
and loading another file or opening another profile drops them after a confirmation.

*Update (#149):* US-7.1 shipped: Review's *Generate* and `dsc-config generate -o` write `Compose`'s output
([ADR 0051](0051-config-tool-values-export.md)), so hand overrides now persist through that file. The note above stays
for a profile saved before the file is generated.

## Consequences

- US-7.1 writes `Compose`'s output and puts the *bundle* version in the header's `chartVersion`, the meaning ADR 0024
  gave it, so a generated file reopens with its own bundle and its schema errors block.
- An owned key edited by hand wins and is marked as a conflict; resolving it (*keep mine* / *take the file's*) is
  US-9.4.
- The Expert editor round-trips an unchanged file byte for byte, and the round-trip corpus test runs over its path.
- Advanced YAML values are kept as typed through `SetText`, so the footer "Anything you set here is kept exactly as
  typed and never re-rendered" holds for every row.
- The UI has no JSON-Schema form library; [TECH_STACK.md](../config-tool/TECH_STACK.md#libraries) records the typed
  rows instead. A new row type is a core change plus a UI input.
- The binary embeds each bundle's chart schema and `values.yaml`, so a chart change without `make chart-sync` fails a
  test.
- Lists the render composes element by element (APISIX routes, verifier registrations, env lists) are not Advanced
  rows; they are edited in their own fields or in the Expert editor, where a change pins the whole list.
- A secret inside a string that embeds JSON or YAML is out of the guard's reach.
- Hand overrides are lost when the session ends before US-7.1 writes the values file.

## Alternatives

- **A JSON-Schema form renderer** (as TECH_STACK.md planned). It cannot render the two thirds of feature keys that
  lie below open subchart keys, and its output cannot be checked by a Go table test.
- **Storing overrides in the profile.** It would copy possibly secret values into a file meant to be committed, against
  ADR 0025.
- **A second store for hand edits next to the loaded file.** Two sources would have to be merged with a precedence of
  their own, and a hand edit could not keep the comments around it.
- **Re-encoding the editor's text from the parsed tree.** The yaml.v3 encoder is not byte-faithful
  ([ADR 0023](0023-config-tool-roundtrip-byte-patches.md)).
- **Treating every difference between the editor text and the render as an override.** An untouched owned key would
  pin itself on every save, and the render could never change it again.
- **Comparing the header's `chartVersion` with the chart's `version:`.** It names a bundle, so the two never match on
  a file this binary generated, and every reopened file would demote its schema errors to warnings.
- **Validating the composed file without the chart defaults.** Helm validates coalesced values, so a required key the
  defaults provide would be reported missing.
