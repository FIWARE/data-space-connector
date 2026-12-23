# 0052 - Generate writes an export bundle: the values file, its profile and NEXT_STEPS.md, all-or-nothing

**Status:** Accepted
**Date:** 2026-12-23
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/USER_STORIES.md`](../config-tool/USER_STORIES.md#epic-7--output-and-handover)
**Amends:** [ADR 0025](0025-config-tool-profile.md) (the export bundle was out of scope),
[ADR 0051](0051-config-tool-values-export.md) (§ 6 repoint rule: bundle mode always writes the profile)

## Context

US-7.2 (#150) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md#epic-7--output-and-handover): the answers are
saved next to the values, so whoever edits the configuration next has the context. The `.dscprofile.yaml` is
human-readable, git-friendly, holds no secrets and records the chart version and model bundle it was built with.
[MOCKUPS.md](../config-tool/MOCKUPS.md) calls the set the *export bundle*: `values.yaml`, `.dscprofile.yaml` and
`NEXT_STEPS.md` in one folder.

What the tool had before this story:

- US-7.1 ([ADR 0051](0051-config-tool-values-export.md)) writes one values file (`generate -o`,
  `POST /api/generate {output}`). The profile is rewritten only when § 6 repoints `source`: onto the profile's own
  source, or into the profile's own directory. Any other output leaves the profile alone.
- The profile already records `model {chart, version, revision}` and `target.chartVersion`
  ([ADR 0025](0025-config-tool-profile.md#6-model-bundle-version)). Save (`PUT /api/profile`) shapes it in the
  server's `prepareProfile`; the CLI shapes it differently, so the two could write different bytes.
- `requirements.Secrets` lists the Secrets a configuration needs (names and keys, never values), and
  `prerequisites.Missing` plus `model.InstallSpec.Commands` ([ADR 0039](0039-config-tool-prerequisite-recommendations.md))
  list the missing operators with their install commands. No `NEXT_STEPS.md` writer exists; its full content is
  US-7.3.
- The local trial ([ADR 0026](0026-config-tool-local-trial.md#5-outputs-never-overwrite)) writes three files
  all-or-nothing, but never overwrites.
- No bundle field holds the chart's published reference (`oci://quay.io/fiware/helm-charts/<chart>`).

## Decision

### 1. The bundle is one directory and three files

A bundle is a directory `D` and:

| Kind | File name |
|---|---|
| `values` | the base name of the profile's `source.file`, else `values.yaml` |
| `profile` | the base name of the session's profile, else Save's default `<releaseName or connector>.dscprofile.yaml` |
| `nextSteps` | the fixed name `NEXT_STEPS.md` |

`NEXT_STEPS.md` starts with the marker line `<!-- dsc-config:next-steps <profile base name> -->` (a named constant). It
says the file is generated and names the profile it belongs to.

One core helper, `export.BundleNames`, computes the names, and `export.DefaultProfileName(releaseName)` holds the
default profile name it falls back to. The CLI calls `BundleNames` with the profile it read. The server calls it with
the *prepared* profile, whose `source` comes from the loaded slot (the UI never sends `source`), and returns the
result to the UI (`bundleNames` in `POST /api/render`). The Save dialog gets its default name from
`GET /api/profile/recent?releaseName=` (`defaultName`), because Save can run before any render. The rule therefore
exists only in Go, and the front ends cannot differ. `sealed-secrets.yaml` (US-8.6) joins the bundle later through the
same file list.

### 2. The profile always sits beside its values

In bundle mode the profile is always written. Its `source` names the values file beside it: the base name, root, the
sha256 of the written bytes, `written` and `generated` ([ADR 0051 § 6](0051-config-tool-values-export.md#6-gate-and-evidence)).

- When `D` is the profile's own directory, this is ADR 0051 § 6's repoint.
- When `D` is another directory, it is a *save-as*. The new profile `D/<name>` becomes the session's profile and
  enters the recent list. The old profile file and its values file stay untouched.

ADR 0051 § 6's rule (repoint only onto the source, or into the profile's own directory) stays unchanged for
values-only mode (§ 7).

### 3. The layer, and what happens to existing files

The layer rule of [ADR 0051 § 1](0051-config-tool-values-export.md#1-one-path-for-a-new-and-an-existing-file) is
unchanged: the values file in `D` is either the loaded source or a new file. A new file composes over the loaded
layer, so the overrides and the `source.generated` records carry over. Each kind of existing file in `D`:

| Existing file | Handling |
|---|---|
| The loaded source | Replaced. The UI asks first, as today. |
| The session's own profile at its own path | Replaced without a prompt, as Save does. |
| The bundle's own `NEXT_STEPS.md` | Replaced without a prompt. |
| Another values file | Refused: 409 `output-exists` plus *Open*, as today. `overwrite` does not lift it. |
| A profile that is not the session's | Refused: 409 `bundle-exists`, until `overwrite`. |
| A foreign `NEXT_STEPS.md` | Refused: 409 `bundle-exists`, until `overwrite`. |

- **Own `NEXT_STEPS.md`.** It is the bundle's own when its first line is the marker naming this bundle's profile file,
  and that profile is the session's own profile or does not exist yet. The second condition needs a session profile
  path. So generating again into the same directory, the normal iterate-and-regenerate loop, never prompts. The file
  is generated: hand edits to it are replaced, and the README says so. No marker, or a marker naming another profile,
  makes it foreign.
- **Another values file.** The front ends check it early, and `export.WriteBundle` checks it again just before
  writing, so a values file that appears while the gate runs is still refused.
- **`bundle-exists`** lists every such path. A confirmed retry with `overwrite: true` replaces them; the CLI uses
  `--overwrite`. This reuses Save's `overwrite`/409 contract.

**An unsaved session** (no profile path; GUI only, since the CLI always has `-p`). `POST /api/load` receives uploaded
bytes, so the server never learns where the loaded file lives, and `export.IsSource` needs a profile path. Nothing in
`D` counts as the session's own, and the `NEXT_STEPS.md` ownership test is always false: a stale marker naming
`connector.dscprofile.yaml` beside no profile is still foreign.

- An existing values file in `D` is refused with 409 `errUnsavedExisting`, as `checkOutput` does today, and
  `overwrite` does not lift it. The message says to save the profile beside the loaded file first (that file is then
  the loaded source and is replaced after the confirm) or to choose another directory.
- An existing profile or `NEXT_STEPS.md` in `D` is `bundle-exists`, with the usual `overwrite` retry.
- With no existing files, the bundle is written and its profile becomes the session's profile, as for a save-as. The
  next Generate into `D` follows the saved-session rules.

### 4. Atomic, all-or-nothing, reported

- Every target is checked before anything is written: existence, symlink, regular file, and that `D` exists.
- Each file goes through `atomicfile.Write`, in the order `NEXT_STEPS.md`, values, profile. The profile comes last
  because it records the values file's sha.
- On a failure, the files this call created are removed and the files it replaced get their previous bytes back
  (read during the check). The per-file writer is injectable inside `export`, so tests can fail it at any file.
- Everything that can fail is computed before the first write, including the session's next loaded slot (`load.Load`
  of the values bytes plus its layer). After a successful write only infallible steps remain (swap the slot, add the
  recent entry), so the disk and the session never disagree.
- The report lists each file with its path, its kind (`values`/`profile`/`nextSteps`) and whether it was `created` or
  `replaced`.

### 5. The profile file is Save's bytes

The profile written is the profile as rendered (ADR 0051 § 6, with seeded answers), shaped by one core
`profile.Prepare(bundles, p)`. It is all of Save's shaping, moved out of the server's `prepareProfile`:

- `format`;
- `model` (`saveModel`): the bundle of `target.chartVersion`, else the held model of the same chart, else the
  chart's latest bundle, with the shipped revision (none for an unshipped version, which `Validate` refuses);
- `catalogue`: nil without a role, or when it equals the model;
- `secrets` reset to `{}`;
- `open` sorted, and nil `answers` filled.

`source` stays the caller's. `prepareProfile`, `export.BundleProfile` (used by `repointLocked` and the bundle write)
and the CLI's `prepare` all call it. So the profile file equals what `PUT /api/profile` writes for the same state, byte
for byte, also for a hand-edited or older profile that passes `Validate`. It carries `model {chart, version,
revision}` and `target.chartVersion`, and tests assert both. The CLI keeps validating first, as Open does
(`loadProfile`, then `prepare`), so both front ends refuse a profile file whose `model.version` differs from
`target.chartVersion`. Only Save's in-session state reaches `Prepare` with that mismatch, and `Prepare` makes the model
follow the target.

### 6. `NEXT_STEPS.md`, first cut

One core function renders it (`internal/nextsteps`), and US-7.3 extends it. It is deterministic Markdown with no
timestamp:

1. a header naming the tool version, the bundle version and the profile;
2. the Secrets to create, with namespace, name, keys and purpose (`requirements.Secrets`). The class-A Secrets the
   chart creates (`createdBy`, [ADR 0048](0048-config-tool-operator-role.md#7-class-a-secrets-are-typed-feature-entries))
   are listed separately;
3. the missing cluster prerequisites with their install commands (`prerequisites.Missing` with the session scan).
   Without a scan, each `cluster` dependency is listed as *verify it is installed*;
4. the install command
   `helm upgrade --install <release> <chartRef> --version <chartVersion> -n <namespace> --create-namespace -f <values file>`.

Details of the install command:

- `--create-namespace` is always emitted: it is harmless on an existing namespace and keeps the file independent of
  the scan.
- `<values file>` is the base name, preceded by the fixed sentence (a named constant) *Run this from the directory
  that holds this file.*
- Unanswered parts stay visible placeholders such as `<namespace>`.
- The chart reference is bundle data (`chartRef:`, optional in the loader, required for the shipped bundles), not Go
  code. A bundle without it renders the placeholder `<chart>`.

The file never contains a secret value.

### 7. Values-only mode stays

`dsc-config generate -o <file>|-` and `POST /api/generate {output}` still write only the values file, under ADR 0051.
`dsc-config generate -p <profile> --output-dir <dir> [--overwrite]` and `POST /api/generate {dir, overwrite}` write the
bundle. Review's *Generate* writes the bundle.

## Consequences

- The profile always sits beside the values file it describes, so whoever opens the directory next gets the answers,
  the chart version and the model bundle with it, and *Open* finds the source.
- Generating into another directory is a save-as: the session moves to the new profile. The old directory is left as
  it was, so a stale pair stays consistent with itself.
- Save, the values-only repoint and the bundle write one profile shape. A profile file changes bytes only when its
  content changes, which keeps git diffs small. The CLI's profile bytes may change once, the first time it writes a
  profile that Save would have shaped differently.
- Regenerating into the same directory never prompts. A user who hand-edits `NEXT_STEPS.md` loses the edit on the
  next Generate; the README says so.
- A failed write leaves the directory as it was, and the session unchanged.
- `NEXT_STEPS.md` is portable: no absolute path, no timestamp, no secret value. It must be run from its own
  directory.
- Each shipped bundle gains `chartRef`, so its `revision` is bumped.
- `--output-dir`, used so far by `--trial` only, now also takes `-p`, and it is mutually exclusive with `-o`.

## Alternatives

- **Separate *Export values.yaml* and *Export bundle* buttons**, as the mockup draws them. Rejected for Review: the
  story asks for the profile beside the values, and a values-only button would write values whose profile lives
  elsewhere. Values-only mode stays for the CLI and the API (§ 7).
- **A zip or tar archive.** Rejected: the files are meant to live in git and be regenerated in place, and an archive
  cannot be diffed or round-tripped.
- **Prompting before replacing `NEXT_STEPS.md` every time.** Rejected: it would prompt on every regeneration. The
  marker identifies the tool's own file.
- **Recognising `NEXT_STEPS.md` by its content hash, recorded in the profile.** Rejected: a new profile field for a
  file whose content is fully derived. The marker is enough to tell the tool's file from a foreign one.
- **`overwrite` also replacing another values file.** Rejected: ADR 0051 § 1 composes only over the loaded source or
  a new file. Replacing another file would discard its content without a preview.
- **An absolute `-f` path in the install command.** Rejected: it ties the file to one machine and directory.
- **Omitting `--create-namespace` when the scan found the namespace.** Rejected: the file would depend on the scan,
  and the flag is harmless.
- **The chart reference in Go code.** Rejected: it is chart data, like `install:`, and differs per bundle.
- **Leaving the default profile name in the UI.** Rejected: the CLI needs the same rule, and two copies drift.
- **Writing the profile first.** Rejected: it records the values file's sha, so it is written last, and a failure
  before it rolls everything back.
