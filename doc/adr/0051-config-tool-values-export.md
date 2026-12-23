# 0051 - The generated values.yaml is the composed file plus a header and markers, and retires only runs the profile recorded

**Status:** Accepted
**Date:** 2026-12-21
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#round-trip-and-provenance)
**Amends:** [ADR 0023](0023-config-tool-roundtrip-byte-patches.md) (marker writes), [ADR 0024](0024-config-tool-load-classification.md)
(scope terminator, const-only marker ids), [ADR 0025](0025-config-tool-profile.md) (`generate` and existing output
files, `source.generated`), [ADR 0044](0044-config-tool-feature-configuration.md) (writer contract),
[ADR 0047](0047-config-tool-overrides.md) (retirement in `Compose`),
[FEATURE_MODEL § Round-trip and provenance](../config-tool/FEATURE_MODEL.md#round-trip-and-provenance) step 4 (marker
and header format, § 3/§ 4) and step 5 (edited owned keys are overwritten and reported until US-9.4, § 9)

## Context

US-7.1 (#149) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md#epic-7--output-and-handover): the generated
`values.yaml` must be readable and reviewable in git. It is grouped and commented, ordered deterministically and stable
between runs with equal input. Its header names the tool, the tool version, the chart version and the profile hash.
A question the user never answered emits no key, so the chart default stays in force.

What the tool had before this story:

- `overrides.Compose(layer, tree)` merges the render over the overrides layer and returns the bytes the Expert view
  shows ([ADR 0047](0047-config-tool-overrides.md#3-compose-is-a-merge)). Nothing writes them to disk:
  `dsc-config generate` returns "pending", and [ADR 0025](0025-config-tool-profile.md#generate-and-existing-output-files)
  left open how `generate` treats an existing output file.
- `roundtrip` writes the header (`SetHeader`) and reads owned markers (`OwnedMarkers`), but no API writes a comment
  line. A marker's scope is its key plus each following sibling key until a blank line or another head comment
  ([ADR 0024](0024-config-tool-load-classification.md)).
- `Compose` only merges. A leaf the render stopped writing stays in the file, so a cleared answer keeps its key.
- The GUI's open-profile handler back-fills every answer the profile lacks from the loaded file
  (`load.SeedAnswers`); the CLI does not seed at all.
- [ADR 0044](0044-config-tool-feature-configuration.md#7-loaded-values) set a writer contract (every rendered answer
  id is listed in its marker), and [ADR 0046](0046-config-tool-protected-services.md) asks the write to record the
  table elements it writes in `source.written`.

## Decision

### 1. One path for a new and an existing file

The written file is `Compose(layer, tree)` plus trivia: the header, the markers and their group comments. The layer
is the output file when it exists, else the profile's source, else `overrides.Empty`.

- The CLI loads an existing `-o` as the layer, against the profile's bundle, and warns when it is not the profile's
  `source`.
- The GUI writes to the loaded source or to a new path. It refuses any other existing file with 409 and points to
  *Open*, so its preview always equals what it writes.

**Answers and records come from the profile's source only.** The answers seeded on open (§ 8) and the run records
(§ 2) are read from the load of the profile's `source`, or from nothing when the profile has none. They are never read
from a layer that is another file. An existing `-o` that is not the source is only the merge target: its markers say
which of its keys the tool owns, but no answer is seeded from it and no record applies to it. So a leaf there whose
answer was cleared is kept and reported as `retire-kept` (§ 6), never re-emitted. The GUI cannot reach this case,
because it refuses such a file.

**Records apply exactly when the layer is the load of the profile's source**, whatever the output path is. Writing
the source onto a new path (CLI `-o new.yaml`, the GUI's new path) composes over the source's bytes with its records,
so it retires the same keys as `POST /api/render`'s preview, which runs before any output path is known, and as a
write back onto the source. Only an existing `-o` that is not the source (CLI only) gets no records.

### 2. Only owned keys are rewritten or retired

The writer overwrites rendered units only. It deletes (*retires*) a leaf the render no longer writes only when all of
these hold, so a key the user wrote is never deleted:

- the leaf sits in an old marker's scope;
- its path is one the current bundle can write: at or below a compiled target, a feature `renders` path or a `lists:`
  key (a *writable path*). A key the user added in an editor below a generated block is in scope but not writable, so
  it is never retired;
- it is not a hand path of this session (`load.Result.Hand`) and not pinned in the tree;
- its run is unchanged since the tool wrote it: the profile's `source.generated` holds an entry for the run's marker
  key whose hash equals the canonical-JSON SHA-256 of the run's current scope (every key/value pair in the marker's
  scope as it sits in the file, the way [ADR 0046](0046-config-tool-protected-services.md) hashes a `written`
  element).

**The run records.** `source.generated` is written **only by generate**: one `{path, sha256}` per marker run it lays,
plus the old record of each *kept* run, carried forward unchanged (below). A profile save or a preset never computes
it. `prepareProfile` carries the session's records over unchanged, and loading a different file drops them. The records
are hashes of what the tool wrote, not of the file, so carrying them past an editor edit is harmless: the edited run no
longer matches. Re-stamping `source.sha256` on a save, which `prepareProfile` does, therefore cannot make an edit pass
as the tool's own.

**In-place leaves.** An `each` target (ADR 0035) patches a leaf into a list element the user's file already holds, for
example an APISIX route's `proxy_opts.https_proxy`. No marker can sit in a list element (§3), so each such leaf is a run
of its own: its record is `{path, sha256}` with the leaf's file path, and its scope is that one leaf. Retirement, kept
runs and open-time seeding (§8) apply to it exactly as to a marker run. Its record is the only proof the tool wrote it,
so an in-place leaf without one is the user's, like a recognized leaf: never retired and never reported `retire-kept`.

**Without a matching record nothing is retired.** When a run has no record or its hash differs, nothing in it is
retired. A leaf that would have been is kept and reported as the non-blocking warning `retire-kept` (consequence and
doc from `internal/check/explain.go`, [ADR 0050](0050-config-tool-actionable-findings.md)), and Review's existing
*Remove* deletes it. Records are per run, not per leaf, to keep the profile small; the cost is that one edited leaf
keeps its whole run, which the warning lists. Back-derivation alone cannot tell an edit from the tool's value, because
it reads the edited leaf. An edited unit the render still writes is overwritten and reported (§ 9).

**Kept runs.** A run that keeps such a leaf is a *kept run*, and it stays recognisable until the user resolves it: the
writer keeps its marker on the same key with the kept leaf's id listed (§ 3) and copies its old `source.generated`
record forward unchanged. Its answer is never seeded back (§ 8). A kept run ends in one of two ways:

- its scope matches the old record again, so the next generate retires the leaf. The generate that keeps the run can
  itself bring that about: it overwrites an edited rendered unit with the profile's value (§ 8), and a terminator cuts
  off a user key that is not writable (§ 3). A run whose only edits were of those two kinds is therefore kept by one
  generate and retired by the next, and the open in between finds it verified and reports nothing;
- the user deletes the kept leaf (Review's *Remove* or the editor), so the next generate lays the run afresh with a
  new record.

A run stays kept, on every later open and generate, only while it holds an edit that a generate does not undo: a kept
leaf whose value differs from what the tool wrote, a writable key the user added in its scope, or a rendered unit whose
answer changed after the record was taken. Per-run records cannot tell the last case from an edit, so it is part of
§ 8's accepted cost. Each time, the kept leaf is reported by `retire-kept` and by the open-time notice (§ 8).

This is how an answer that is cleared again stops emitting its key, across sessions too, provided § 8 holds.
Retirement belongs in `overrides.Compose`, so the Expert view and the file agree on content. Recognized leaves (no
marker) are never retired, because the tool did not write them. Unknown keys, comments, order, anchors, quoting, CRLF
and the BOM are untouched.

### 3. The writer closes every marker scope itself

The scope rule of [ADR 0024](0024-config-tool-load-classification.md) runs a marker's scope over every following
sibling key until a blank line or a head comment, so the writer bounds each run:

- One marker per run of adjacent rendered sibling units with the same id set, on the first unit's own key, never on a
  parent. A blank line or a non-tool head comment already between two units splits the run, and each part gets its
  own marker.
- A run whose next sibling is not a rendered unit, and is not already separated by a blank line or a head comment,
  gets a terminator line `# dsc-config:end` (`roundtrip.MarkerEndPrefix`) directly above that sibling's key. A
  terminator is a head comment, so the existing scope rule ends there without a parser change. Load ignores it.

No sibling the tool did not write is ever in a fresh marker's scope, so it reloads as *unknown*. A key a user adds later
directly below a generated block reloads as *owned*; § 2 still never retires it, and the next generate re-lays the
markers and terminators, so it is *unknown* again.

A kept run (§ 2) differs in one way: its kept leaves count as members of the run when the writer groups and
terminates, so its marker stays on the same key and is not merged with a neighbour, and its ids become the old ids
plus those of the rendered units in its scope. The kept leaf's id therefore stays listed. A user key in its scope is
still cut off by a terminator.

**Ids.** A marker lists the sorted union of `Provenance.Answers` in its scope, per the
[ADR 0044](0044-config-tool-feature-configuration.md#7-loaded-values) writer contract. A scope written only by a `const`
target lists its `Provenance.Foundation`; load skips such an id when it counts *underived*.

**Labels.** Every marker has a label line directly above it: `# dsc-config:group <label>`
(`roundtrip.MarkerLabelPrefix`). The label is the bundle's label for the first id, or the feature title, else the id
itself: bundle data, not Go copy. The fixed prefix lets the writer tell its own lines from a user comment, so replacing
or deleting a marker touches only the contiguous tool lines (label, marker, terminator) and never a user comment above
them. `roundtrip` gains `SetMarker`/`DeleteMarker` and `SetScopeEnd`/`DeleteScopeEnd` as byte patches, amending
[ADR 0023](0023-config-tool-roundtrip-byte-patches.md).

Markers on sequence items stay unsupported (the ADR 0044 alternative): a list unit is marked on its key. An in-place
`each` leaf in a loaded element carries no marker and is recorded on its own path (§2).

**What "grouped" means.** The story asks for keys grouped by feature and foundation with a short comment per group. A
key's place is fixed by its chart path, so a values file cannot be reordered by feature: one feature's keys sit under
several top-level subcharts. A *group* is therefore one labelled marker per run of adjacent rendered units with the
same ids, and its label line is the group's comment. Generated onto `k3s/provider.yaml`, the verifier block reads:

```yaml
decentralizedIam:
  vcAuthentication:
    vcverifier:
      deployment:
        verifier:
          # dsc-config:group Trust Anchor TIR address
          # dsc-config:owned dataspace.tirAddress
          tirAddress: https://tir.127.0.0.1.nip.io/
          # dsc-config:group Organization DID
          # dsc-config:owned did.value
          did: did:web:mp-operations.org
          # dsc-config:end
          supportedModes: ["byValue", "byReference"]
```

`tirAddress` and `did` have different ids, so each is its own run with its own label. `supportedModes` is not a
bundle target, so a terminator keeps it out of the `did.value` scope.

### 4. Header

The existing header format is kept; [ADR 0048](0048-config-tool-operator-role.md) rejected a chart name in it, because
a bundle version names exactly one chart.

- `ToolVersion` is `version.Version`.
- `ChartVersion` is the *bundle* version ([ADR 0047](0047-config-tool-overrides.md#7-a-schema-per-bundle-validated-coalesced)).
- `Profile` is the profile's base name, never a path, so the output does not depend on the platform.
- `ProfileHash` is `sha256:` plus the first `profile.HashLen` (16) hex digits of the SHA-256 of `profile.Marshal` of
  the profile as rendered (§ 6) with `Source` cleared, so recording the write does not change the hash. Answer values
  are normalised first, so a profile decoded from JSON (GUI) and from YAML (CLI) hash equally.

### 5. Determinism

No timestamps. Keys follow `Merge`'s sorted order, the same order the Expert view shows. Marker ids are sorted, and no
map iteration reaches the output. Equal input gives equal bytes, and generating onto the output again gives the same
bytes.

### 6. Gate and evidence

- `gate.Result.Blocking` ([ADR 0049](0049-config-tool-layered-validation.md)) stops every write.
- After a write, `source` is {output base name, root, sha256 of the written bytes, `written` = every table element
  written ([ADR 0046](0046-config-tool-protected-services.md)), `generated` = one record per marker run (§ 2)}.
- **One repoint rule for both front ends.** `source` is repointed only when the output is the profile's current
  source, or the profile has no source and the output sits in the profile's directory (`Source.File` is a base name).
  Writing to any other file leaves the profile untouched, so `-o out.yaml` never silently changes which file the next
  GUI session opens as its layer. The CLI prints one stderr line naming the source that stays. The server leaves the
  profile file and its loaded slot alone and returns `profileUpdated: false` with the same note.
- `source.generated` describes the source file only. It applies whenever the layer is the source (§ 1), so a write
  to a new path retires what a write onto the source would. An existing other file retires nothing and reports
  `retire-kept` instead.
- **The profile written is the profile as rendered.** When `source` is updated, the profile written includes the
  answers seeded on open (§ 8), never the file as read plus a new `source`. Otherwise the seeded answers would be lost
  while their leaves become verified runs, so the next open would not seed them and § 2 would retire them. The CLI
  rewrites the profile atomically; the GUI saves it through the existing profile save. The header's `ProfileHash`
  (§ 4) is computed from that same profile, so `profile.Hash` of the written profile file equals the header hash.
- When the profile is not written (another output, stdout), nothing is recorded, so no seeded answer can be lost. The
  header's `ProfileHash` is still that of the profile as rendered, so it differs from `profile.Hash` of the profile file
  on disk whenever § 8 seeded an answer. The two are equal only when this section writes the profile.

*Update (#150):* the repoint rule above now holds for values-only mode (`-o`, `output`) only. In bundle mode
([ADR 0052 § 2](0052-config-tool-export-bundle.md#2-the-profile-always-sits-beside-its-values)) the profile is always
written beside its values; into another directory that is a save-as.

### 7. Unanswered questions emit no key of their own

A question with no given answer and no active default writes no key. Every emitted leaf's provenance is one of:

- a given answer;
- an active derived default: `resources.profile` from `target.environment`
  ([ADR 0034](0034-config-tool-resource-profile.md)), `infra.*` mode and per-component defaults
  ([ADR 0036](0036-config-tool-infrastructure-modes.md), [ADR 0037](0037-config-tool-databases.md)), an unanswered
  `inheritsFrom` question ([ADR 0045](0045-config-tool-inherited-fields.md));
- a `const` target;
- a feature `renders` switch, `whenDisabled: render` included ([ADR 0042](0042-config-tool-feature-catalogue.md)).

So the chart default stays in force for everything else. This follows from the render plus retirement (§ 2) and is
restated as an invariant with its own test.

### 8. Seeding on open: the profile is authoritative for recorded runs

Under § 2, today's seeding breaks in two ways. An answer cleared and saved is re-seeded on reopen from its own owned
leaf, so it is re-emitted and never retired. And the two front ends render different trees from the same profile file,
because only the GUI seeds. The rule:

- A *recorded run* is a marker run that has a `source.generated` record. It is *verified* when its current canonical
  hash equals that record (§ 2's test).
- Opening a profile seeds a derived answer only if at least one of its `load.Answer.Paths` lies outside every recorded
  run. A record exists only for a run the tool wrote together with the profile (§ 6), and that profile held every
  answer the run lists, or the run rendered it from an active default. So an answer the profile now lacks was cleared
  after the write: the profile wins, and the answer stays missing (or back on its default), whether or not the run has
  since been edited.
- Leaves outside every recorded run keep today's seeding: a hand-written file, a first load, a fresh profile opened on
  a generated file (its records are in another profile). `POST /api/load` of a values file without a profile has no
  records and seeds as today.
- An editor edit to a leaf of a recorded run is not adopted as an answer. A rendered unit is overwritten by the
  profile's value and reported as `overwrite-edited` (§ 9). That overwrite can make the run match its record again
  (§ 2). A unit the render no longer writes is kept (§ 2).
- One core helper, `render.OpenAnswers(b, p, res)` next to `DerivedAnswers` in `internal/render/seed.go`, applies the
  rule and the existing derived-default removal. The server's open-profile handler and the CLI's `prepare` both call
  it, so the CLI now seeds exactly as an open does. The run check is one function, `render.RecordedRuns(res,
  p.Source.Generated)` (each recorded run with its `Verified` flag), which `Compose`'s retirement (§ 2) uses too.
- `res` is the load of the profile's source (§ 1), in both front ends and for every output. A non-source `-o` layer
  is never passed. A profile without a source seeds nothing and has no `HeldAnswers`.

**Accepted cost: retirement is decided per run.** Answers X and Y share a run, and X is cleared in the GUI. X is never
seeded back, but its leaf stays in the file while the run is unverified (§ 2):

- Y's leaf was edited in an editor. The first generate keeps X's leaf, reports `retire-kept` and writes Y back from the
  profile. The run now matches its record, so the next open reports nothing and the next generate retires X. The cost
  is one extra generate.
- X's own leaf was edited, or Y's answer changed after the record was taken. No generate undoes that, so X's leaf stays
  until Review's *Remove* (or the editor) deletes it.

It is not silent, and it stays reported until resolved, because a kept run keeps its record (§ 2). `OpenAnswers`
returns `HeldAnswers`: the ids the profile lacks, with no active default, whose leaves sit in an unverified recorded
run. The name avoids the existing `render.Held` (written table elements). The GUI shows them as a notice on open and the
CLI prints one stderr line, each saying that the key stays in the file until Review's *Remove* (or the editor) deletes
it. Every generate also reports it as `retire-kept`.

### 9. Edited rendered units are overwritten until US-9.4, and reported

FEATURE_MODEL's round-trip step 5 and US-9.4 say an owned key edited between sessions is not overwritten before the
user resolves the conflict. This story does not ship that resolution. Until US-9.4 does, generate **overwrites** a
rendered unit edited in an editor with the profile's value, in both front ends. This amends step 5 for the interim, and
FEATURE_MODEL carries an *Update (#149)* note saying so.

The overwrite is never silent. `Compose` returns each rendered unit that sits in an unverified recorded run (§ 8) and
whose bytes in the layer differ from the bytes it writes in `Composed.Overwritten`. `overrides.Findings` reports each
one as the non-blocking warning `overwrite-edited` (consequence and doc from `internal/check/explain.go`, like
`retire-kept`). The CLI prints it with the other findings, and Review lists it next to the diff. Only recorded runs
are checked, because only a record proves the tool wrote the value. A unit with no record (a hand-written file, a
first load) is overwritten by a given answer as today, without the warning.

The warning is per run, like retirement. In a run that was edited, every unit this generate rewrites is listed, so a
unit rewritten because its answer changed in this session is listed too when a neighbour in its run was edited. In a
kept run, whose old record is carried forward (§ 2), a unit rewritten after an answer change is listed even without an
edit. Both are part of § 8's accepted cost.

**What US-9.4 needs from this.** US-9.4 asks for per-key detection: an owned key whose value differs from the render,
resolved per key before anything is overwritten. A per-run hash cannot tell an edited key from one whose answer
changed since the record (§ 8). So US-9.4 has to extend the records: each `source.generated` entry gains optional
per-unit hashes (`units: [{path, sha256}]`, `omitempty`, still `format: 1`), taken by the same generate from the same
canonical JSON. A unit whose file bytes differ from its own hash was edited; one that matches but differs from the
render changed through its answer. The run hash stays the retirement test. US-9.4 then turns `overwrite-edited` into
its per-key conflicts and holds the write until each is resolved. This ADR rejects per-leaf records for retirement
only (see *Alternatives*); it does not decide US-9.4's design.

## Consequences

- `dsc-config generate -p <profile> -o <file>` and Review's *Generate* write byte-identical files for the same profile
  and layer, and `POST /api/render` returns those bytes as the preview. An agreement test pins it.
- A file the tool wrote can be edited by hand and generated over: unknown keys, comments and order survive. An
  edited owned leaf the render no longer writes is kept and reported as `retire-kept`. One it still writes is
  overwritten with the profile's value and reported as `overwrite-edited` (§ 9); US-9.4 adds conflict handling.
- The profile grows by one `{path, sha256}` per marker run. It still holds hashes only, never values, so
  [ADR 0025](0025-config-tool-profile.md#2-overrides-are-referenced-not-copied) holds, and `format` stays 1.
- A cleared answer stops emitting its key only in a run whose record still matches. One edited leaf keeps its whole
  run until a generate undoes the edit or the user removes the leaf.
- The CLI now seeds answers on `prepare` like the GUI's open, so `render`/`check` output changes for a profile that
  lacks answers its source file derives.
- The header's `ProfileHash` identifies the profile as rendered, not necessarily a file on disk. It matches the profile
  file only after a write that repoints `source` (§ 6); after a write to another output or stdout it differs whenever
  answers were seeded. A later drift check must compare against the rendered profile, or seed the same way first.
- Generated files carry `# dsc-config:group` and `# dsc-config:end` lines; `collectMarkers` needs no change to honour
  them.
- The local trial ([ADR 0026](0026-config-tool-local-trial.md#5-outputs-never-overwrite)) keeps never overwriting; it
  is a separate writer of pre-rendered files.

## Alternatives

- **Refuse an existing output file** (ADR 0025's interim rule). Rejected: the story's file lives in git and is
  regenerated in place, and hand overrides persist only through it ([ADR 0047](0047-config-tool-overrides.md#10-persistence)).
- **A whole-file `source.sha256` check before retiring.** Rejected: a profile save re-stamps it, so an editor edit
  would pass as the tool's own, and any edit to an unknown key would stop all retirement.
- **Per-leaf records for retirement.** Rejected for this story: they grow the profile with one entry per leaf, for a
  case the per-run warning already reports. US-9.4 needs them for per-key conflicts and adds them as an optional
  field of each run record (§ 9).
- **Blocking the write on an edited rendered unit now.** Rejected: without US-9.4's per-key choice (*keep mine* or
  *take the profile's*) the only way out would be deleting the leaf, which loses the edit too. The warning says what
  is overwritten; US-9.4 adds the choice.
- **Dropping the record of a kept run.** Rejected: its cleared answers would then seed as if from a hand-written file
  and come back with no notice.
- **Retiring every owned leaf the render no longer writes.** Rejected: it deletes keys the user added or edited below
  a generated block.
- **Regrouping keys physically by feature** (one block per feature, each repeating the chart paths it needs).
  Rejected: YAML refuses a duplicate key, so two features under one subchart cannot each have a block, and moving keys
  would rewrite the user's file order and break the byte-faithful round-trip of
  [ADR 0023](0023-config-tool-roundtrip-byte-patches.md).
- **The chart's `values.yaml` key order.** Rejected: `Merge` already sorts, the Expert view shows that order, and a
  second order would make the preview and the file differ.
- **Recording cleared answers in the profile (a tombstone list).** Rejected: a new profile field for what the run
  records already prove, and it would have to be pruned by hand.
- **Never seeding from owned leaves.** Rejected: it would lose the answers of a generated file opened with a fresh or
  hand-written profile.
- **Markers on sequence items.** Rejected as in ADR 0044: `roundtrip` walks a sequence into index leaves, and a list
  unit is marked on its key.
