# Implementation Plan: [E7 Output] US-7.2 — The profile beside the values file, in the export bundle

## Overview
At the moment, *Generate* writes one `values.yaml`. This ticket makes it write the **export bundle** instead:
`values.yaml`, the `.dscprofile.yaml` beside it and a first `NEXT_STEPS.md`, all in one directory the user picks.
Each file is written atomically, the set is all-or-nothing, and the result is a report of the paths written. Writing
the bundle extends US-7.1 (`internal/export`, `POST /api/generate`, ADR 0051); it does not replace it. The profile
written is byte-identical to what Save writes, and a new ADR 0052 records the decisions.

Facts the steps rely on (verified on `ticket-150/work` = `config-tool` @ 9c04ec78, where US-7.1 #149 is merged):
- **US-7.1 export, already shipped.**
  - `export.Generate(export.NewInput(b, cat, saved, profilePath, tree, layer))` returns
    `Output{Bytes, Source, Retired, ...}`. The header's profile name is `filepath.Base(profilePath)`.
  - Helpers in `internal/export/target.go`: `export.Write` (atomic, through `atomicfile.Write`), `Existing`
    (refuses symlinks and non-regular files), `Repoints`, `IsSource` and `SameFile`.
- **Server generate** (`internal/server/generate.go`, `handleGenerate`).
  - Request: `renderRequest` plus an absolute `output`. Response: `{path, retired, findings, profileUpdated,
    sourceSha256, profile, note}`.
  - Writing onto another existing file gets 409 with `reason: output-exists`, and the UI offers *Open*.
  - The loaded source is checked by sha both before and after L3.
  - When ADR 0051 §6 allows a repoint, `repointLocked` writes the profile (`normalize` + `profile.WriteFile`) and
    replaces the loaded slot.
- **Save** (`PUT /api/profile`, `handleSaveProfile` in `internal/server/profile.go`) runs
  `prepareProfile` (format, model, catalogue, secrets, the `source` from the slot, then `normalize`, then `Validate`)
  and then `profile.WriteFile(path, p, overwrite)`. An existing file without `overwrite` gives 409.
  `neighbourNote` warns when reopening will not find the source. `normalize` is server-only, and the CLI's
  `recordWrite` (`internal/cli/cli.go`) does not call it.
- **CLI.** `generate -p <profile> [-o <file>|-]` lives in `generateProfile`. The flag `--output-dir` exists for
  `--trial` only, and `MarkFlagsMutuallyExclusive(flagProfile, flagOutputDir)` is set. `--trial` writes its three
  files through `trial.WriteAll`, which is all-or-nothing for new files, with `*trial.ExistsError` listing every
  existing target.
- **Profile.** It already records `model {chart, version, revision}` (`profile.ModelRef`) and `target.chartVersion`,
  and `profile.Hash` exists. The ticket says to assert these, not to re-implement them.
- **Inputs for `NEXT_STEPS.md`.**
  - `requirements.Secrets(b, cat, p, values)` lists names and keys only (never content). `values` is
    `validate.Coalesced(chart, composed.Bytes, root)`, as in `internal/server/render.go`.
  - `prerequisites.Missing(b, cat, p, scan)` lists the missing operators; `model.InstallSpec.Commands` composes their
    helm lines.
  - No `NEXT_STEPS.md` writer exists, and its full content is US-7.3.
- **Chart reference.** The chart is published at `oci://quay.io/fiware/helm-charts/<chart>` (root `README.md`). No
  bundle field holds that reference yet. Bundle revisions today: `10.16.0` is at 46, `1.3.6` at 12.
- **ADRs.** The next free number is **0052**. The UI pieces in play are `ui/src/stages/ReviewGenerate.tsx`
  (Generate, output path, overwrite confirm, 409 plus *Open*), `ui/src/api/generate.ts` and
  `ui/src/stages/validationText.ts` (UI copy).

## Steps

### Step 1: ADR 0052 — the export bundle
Documentation only. Write `doc/adr/0052-config-tool-export-bundle.md` in the format of ADR 0051 and add it to
`doc/adr/README.md`. Put an *Update (#150)* note, with a link, under ADR 0051 §6 (bundle mode always writes the
profile) and under ADR 0025 § *Out of scope* (the export bundle is now settled). Decisions to record:

1. **The bundle.** It is a directory `D` and three files:
   - **values:** the base name of the profile's `source.file`, else `values.yaml`;
   - **profile:** the base name of the session's profile, else Save's default
     `<releaseName or connector>.dscprofile.yaml`;
   - **`NEXT_STEPS.md`:** the fixed name `NEXT_STEPS.md`. Its first line is the marker
     `<!-- dsc-config:next-steps <profile base name> -->` (a named constant), which says the file is generated and
     names the profile it belongs to.

   One core helper, `export.BundleNames`, computes these names, and `export.DefaultProfileName(releaseName)` holds
   the default profile name it falls back to. The CLI calls `BundleNames` with the profile it read. The server calls
   it with the *prepared* profile, whose `source` comes from the loaded slot (the UI never sends `source`), and
   returns the result to the UI (`bundleNames` in `POST /api/render`). The Save dialog gets its default name from
   `GET /api/profile/recent?releaseName=` (`defaultName`), because Save can run before any render. So the rule
   exists only in Go and the front ends cannot differ. `sealed-secrets.yaml` (US-8.6) joins the bundle later
   through the same file list.
2. **The profile always sits beside its values.** In bundle mode the profile is always written, with `source`
   naming the values file beside it: base name, root, the sha256 of the written bytes, `written`, `generated`.
   - When `D` is the profile's own directory, this is the ADR 0051 §6 repoint.
   - When `D` is another directory, it is a *save-as*. The new profile `D/<name>` becomes the session's profile and
     enters the recent list. The old profile file and its values stay untouched.

   ADR 0051 §6's rule (repoint only onto the source, or into the profile's own directory) stays unchanged for
   values-only mode (`-o`, `output`).
3. **Layer and existing files.** The layer rule of ADR 0051 §1 is unchanged: the values file in `D` is either the
   loaded source or a new file. A new file composes over the loaded layer, so the overrides and the
   `source.generated` records carry over (ADR 0051 §6). Each kind of existing file is handled this way:
   - **The loaded source:** replaced. The UI asks first, as today.
   - **The session's own profile at its own path:** replaced without a prompt, as Save does.
   - **The bundle's own `NEXT_STEPS.md`:** replaced without a prompt. A `NEXT_STEPS.md` counts as the bundle's own
     when its first line is the marker naming this bundle's profile file and that profile is the session's own
     profile or does not exist yet. That second condition needs a session profile path: in an unsaved session no
     `NEXT_STEPS.md` is ever the bundle's own (see below). So generating again into the same directory (the normal iterate-and-regenerate
     loop) never prompts. The file is generated; hand edits to it are replaced, and the README says so.
   - **Another existing values file:** refused with 409 `output-exists` plus *Open*, as today. `overwrite` does not
     lift this. The front ends check it early, and `export.WriteBundle` checks it again just before writing, so a
     values file that appears during the gate is still refused.
   - **An existing profile that is not the session's, or a foreign `NEXT_STEPS.md`** (no marker, or a marker naming
     another profile): refused with 409 `bundle-exists`, which lists every such path. A confirmed retry with
     `overwrite: true` replaces them; the CLI uses `--overwrite`. This reuses Save's `overwrite`/409 contract.

   **An unsaved session** (no profile path; GUI only, the CLI always has `-p`). `POST /api/load` receives uploaded
   bytes, so the server never learns where the loaded file lives, and `export.IsSource` needs a profile path. In this
   case nothing in `D` counts as the session's own, and the `NEXT_STEPS.md` ownership test is always false (a stale
   marker naming `connector.dscprofile.yaml` beside no profile is still foreign):
   - an existing values file in `D` is refused with 409 `errUnsavedExisting`, as `checkOutput` does today, and
     `overwrite` does not lift it. The message says to save the profile beside the loaded file first (then that file
     is the loaded source and is replaced after the confirm) or to choose another directory;
   - an existing profile or `NEXT_STEPS.md` in `D` is `bundle-exists`, with the usual `overwrite` retry;
   - with no existing files, the bundle is written and its profile becomes the session's profile (as for a
     save-as), so the next Generate into `D` follows the saved-session rules.
4. **Atomic, all-or-nothing, reported.**
   - Every target is checked before anything is written: existence, symlink, regular file, directory exists.
   - Each file goes through `atomicfile.Write`, in the order `NEXT_STEPS.md`, values, profile. The profile comes
     last because it records the values file's sha.
   - On a failure, files this call created are removed and files it replaced get their previous bytes back
     (read during the check). The writer is injectable inside `export`, so tests fail it at any file.
   - Everything that can fail is computed before the first write, including the session's next loaded slot
     (`load.Load` of the values bytes plus its layer). After a successful write only infallible steps remain
     (swap the slot, add the recent entry), so the disk and the session never disagree.
   - The report lists each file with its path, its kind (`values`/`profile`/`nextSteps`) and whether it was
     `created` or `replaced`.
5. **Save's bytes.** The profile written is the profile as rendered (ADR 0051 §6, with seeded answers), shaped by
   one core `profile.Prepare(bundles, p)`. It is all of Save's shaping, moved out of the server's `prepareProfile`:
   `format`, `model` re-derived from `target.chartVersion` (`saveModel`), `catalogue` (`saveCatalogue`: nil without a
   role or when it equals the model), `secrets` reset to `{}`, `open` sorted and nil `answers` filled. `source` stays
   the caller's. `prepareProfile`, `BundleProfile` (so `repointLocked` and the bundle write) and the CLI's `prepare`
   all call it, so the profile file equals what `PUT /api/profile` writes for the same state, byte for byte, also
   for a hand-edited or older profile that passes `Validate`. It carries `model {chart, version, revision}` and
   `target.chartVersion`; tests assert that. The CLI keeps validating first, as Open does (`loadProfile`, then
   `prepare`), so a profile file whose `model.version` differs from `target.chartVersion` is refused by both
   front ends; only Save's in-session state reaches `Prepare` with that mismatch.
6. **`NEXT_STEPS.md`, first cut.** One core function renders it, and US-7.3 extends it. It is deterministic Markdown
   (no timestamp):
   - a header naming the tool version, bundle version and profile;
   - the Secrets to create, with namespace, name, keys and purpose (`requirements.Secrets`). The class-A Secrets
     the chart creates (`createdBy`) are listed separately;
   - the missing cluster prerequisites, with their install commands (`prerequisites.Missing` with the session
     scan; without a scan, each `cluster` dependency is listed as *verify it is installed*);
   - the install command `helm upgrade --install <release> <chartRef> --version <chartVersion> -n <namespace>
     --create-namespace -f <values file>`. `--create-namespace` is always emitted, because it is harmless on an
     existing namespace and keeps the file independent of the scan. `<values file>` is the base name, preceded by
     the fixed sentence (a named constant) *Run this from the directory that holds this file.* An absolute path
     would tie the file to one machine and directory. Unanswered parts stay visible placeholders such as
     `<namespace>`.

   It never contains a secret value. The chart reference is bundle data (`chartRef:`), not Go code.
7. **Values-only mode stays.** `dsc-config generate -o <file>|-` and `POST /api/generate {output}` still write only
   the values file. `--output-dir <dir>` and `{dir}` write the bundle.

Acceptance: `.github/scripts/check-links.sh` passes, and the ADR index is updated.

### Step 2: Bundle data `chartRef` and core `internal/nextsteps`
Files:
- `config-tool/internal/model/` (`Bundle.ChartRef`, validation and tests);
- `config-tool/model/10.16.0/bundle.yaml` (`chartRef: oci://quay.io/fiware/helm-charts/data-space-connector`,
  `revision: 47`);
- `config-tool/model/1.3.6/bundle.yaml` (`chartRef: oci://quay.io/fiware/helm-charts/trust-anchor`,
  `revision: 13`);
- the tests that pin revisions;
- the new package `config-tool/internal/nextsteps` (`nextsteps.go`, `nextsteps_test.go`).

Details:
- `chartRef` stays optional in the loader, so the ~28 fixture bundles under `internal/*/testdata` (model, render,
  check, resolve, profile) need no change. A test in `internal/model` over the shipped bundles under `model/`
  requires it and checks that each `chartRef` ends in `/<chart>`. When it is missing, `NEXT_STEPS.md` renders the
  placeholder `<chart>` in the install command.
- `nextsteps.Input{Bundle, Catalogue model.Bundle; Profile profile.Profile; ProfileName, ValuesFile string;
  Values any; Scan *cluster.Result; ToolVersion string}` and `func Render(in Input) ([]byte, error)` implement
  ADR 0052 §6. Section titles and fixed sentences are named constants. The package GoDoc is one line.
- The core stays free of `net/http`, so `internal/layering_test.go` stays green.

Table-driven tests:
- the install command: always `--create-namespace`, `-f` with the values base name, the run-from sentence;
- a profile with no Secrets, one with user-created and chart-created Secrets, an external dependency's Secret, a
  `cluster` dependency missing with and without a scan, a full and an empty target (placeholders), and a bundle
  without `chartRef` (`<chart>` placeholder);
- the first line is the marker naming the profile file;
- the output is deterministic: two runs, with shuffled map construction, give the same bytes;
- no value that the bundle `Guard` flags, and no answer of a secret-typed question, appears in the output;
- a golden file for the provider example under `testdata/`.

### Step 3: Core bundle writer and `profile.Prepare`
Files:
- `config-tool/internal/profile/` (new `Prepare`, moved from the server's Save shaping, with tests);
- `config-tool/internal/export/bundle.go` and `bundle_test.go`;
- call sites: `internal/server/profile.go` (drop `normalize`, `saveModel`, `saveCatalogue`, `modelRef`,
  `findBundle`), `internal/server/generate.go` and `internal/cli/cli.go` (`prepare`).

Details:
- `profile.Prepare(bundles []model.Bundle, p Profile) Profile` implements ADR 0052 §5: everything
  `prepareProfile` does today except `source` and `Validate`. `prepareProfile` calls it, then sets `source` from the
  slot and validates as now. The CLI's `prepare` calls it in place of `ShippedRevisions`, whose only caller that is
  (it is deleted if none remains), so the CLI hashes and writes the profile Save would write.
- `export.BundleNames(sessionProfile string, p profile.Profile) (values, prof string)` implements ADR 0052 §1; the
  values name comes from `p.Source`, so callers pass a profile whose `source` is set (the CLI's read profile, the
  server's prepared one). Save's default profile name (`<releaseName or connector>.dscprofile.yaml`) moves into
  `export.DefaultProfileName(releaseName string) string`, which `BundleNames` uses, so it lives only in Go: the CLI
  calls it, and the server hands its result to the UI (Steps 5 and 6). Table tests cover a source not named
  `values.yaml`, no source, a session profile path, and a release name with and without a value.
- `type BundleFile struct{ Kind, Path string; Data []byte; Replace bool }` and
  `func WriteBundle(files []BundleFile, overwrite bool) ([]Written, error)` implement ADR 0052 §3–§4.
  - `Replace` marks a file the session owns (the loaded source, the own profile, the own `NEXT_STEPS.md`).
  - `export.OwnNextSteps(path, profileName string, profileOwn bool) (bool, error)` implements the ADR 0052 §3
    ownership test (marker on the first line, naming `profileName`, and `profileOwn`); both front ends use it to set
    `Replace`. `profileOwn` is true when there is a session profile path and the profile target is that profile or
    does not exist; with no session profile path it is false.
  - An existing values file without `Replace` is refused with `*ValuesExistsError{Path}`, whatever `overwrite`
    says (ADR 0052 §3). The front ends check this earlier too, but the gate and L3 run in between, so `WriteBundle`
    is the guard that holds. The error unwraps to `fs.ErrExist`.
  - Any other existing file is refused with `*BundleExistsError{Paths}`, which unwraps to `fs.ErrExist`, unless
    `overwrite` is set.
  - `Written{Kind, Path, Action}` uses `ActionCreated`/`ActionReplaced`.
  - A failure rolls back: created files are removed, and replaced files are restored atomically from the bytes read
    during the check. The per-file write goes through an unexported package variable (default `atomicfile.Write`),
    so tests in `export` and, through a small export-test helper, the server can make it fail on the N-th file.
- `func BundleProfile(saved profile.Profile, out Output, valuesFile string) profile.Profile` returns the profile as
  rendered, with `source` set from `out.Source` and `File` = the values base name, shaped by `profile.Prepare`. It is the one
  place both front ends build the written profile. `repointLocked` and the CLI's `recordWrite` switch to it, so the
  values-only repoint and the bundle produce identical profile bytes.

Table-driven tests:
- all new, all replaced, a mix;
- an existing foreign profile or `NEXT_STEPS.md` refused without `overwrite` (the error lists every path) and
  written with it;
- an existing values file without `Replace` refused with `*ValuesExistsError`, both without and with `overwrite`,
  and nothing written;
- `OwnNextSteps`: marker naming the profile (own), no marker, a marker naming another profile, a marker on a later
  line, a marker beside a foreign profile, and a marker naming a missing profile with no session profile path
  (`profileOwn` false; all foreign);
- a symlink target refused;
- a missing directory;
- rollback, through the injected writer (not a read-only directory, which fails on the first write and does not
  stop root): a failure on file 1, 2 and 3, each with a mix of created and replaced files, leaves the directory
  byte-equal to before (created files gone, replaced files restored, modes kept);
- file modes: new files get `roundtrip.ValuesFileMode` and the profile mode `profile.WriteFile` uses; replaced files
  keep their mode;
- `profile.Prepare` (table): unsorted `open`, nil `answers`, stale `secrets` entries, a stale `catalogue`, a
  catalogue equal to the model (nil), no role (nil), a `target.chartVersion` that differs from `model.version`
  (model follows the target), an unshipped version (revision 0), and idempotence (`Prepare` twice = once);
- `BundleProfile` output, marshalled, equals `profile.Marshal` of the same profile run through `Prepare`, and
  keeps `model {chart, version, revision}` and `target.chartVersion`.

### Step 4: CLI `dsc-config generate -p <profile> --output-dir <dir>`
Files: `config-tool/internal/cli/cli.go`, `cli_test.go`, new `bundle_test.go`.

Flags:
- `--output-dir` is now allowed with `-p`. Drop `MarkFlagsMutuallyExclusive(flagProfile, flagOutputDir)` and add
  `MarkFlagsMutuallyExclusive(flagOutput, flagOutputDir)`.
- Bundle mode is `-p` together with an explicitly set `--output-dir` (`cmd.Flags().Changed`). The default `.`
  stays a `--trial` default only.
- `-o <file>` and the stdout default keep writing only the values file.
- New `--overwrite`, valid only with `-p --output-dir`. Update the help texts.

Flow of `generateBundle`:
1. Compute `export.BundleNames`.
2. Choose the layer:
   - if the values target in `D` is the profile's source, it is that source, as today;
   - if the values target exists and is not the source, stop with an error that suggests `-o` or another
     directory (ADR 0052 §3);
   - otherwise the profile's source layer, or empty.
3. Run the gate. Blocking findings write nothing.
4. Run `export.Generate` with the bundle profile path, so the header names the bundle's profile.
5. Build `NEXT_STEPS.md` with no scan; the CLI never scans.
6. Write everything with `export.WriteBundle`. A `*ValuesExistsError` gives the step 2 error.
7. Print one line per written file (`created`/`replaced` plus the path), as `--trial` does. For a save-as, add one
   stderr line saying the profile at `-p` is unchanged and the new one sits beside its values.

Table-driven tests:
- a bundle into a new directory;
- a bundle into the profile's own directory onto its source (idempotent: the second run, without `--overwrite`,
  replaces values, profile and the own `NEXT_STEPS.md` with equal bytes);
- an existing foreign `NEXT_STEPS.md` (no marker, or another profile's marker) or foreign profile refused without
  `--overwrite` and replaced with it;
- an existing foreign values file refused even with `--overwrite`;
- blocking findings write nothing;
- `-o` and `--output-dir` refused together;
- `-o file` still writes values only;
- the written profile has `model {chart, version, revision}` and `target.chartVersion`, and its `profile.Hash`
  equals the header's;
- a hand-edited profile (unsorted `open`, a stale `catalogue`, a `secrets` entry, an older `model.revision`)
  writes a bundle profile shaped as Save shapes it (the server comparison is in Step 5);
- a profile file whose `target.chartVersion` differs from `model.version` is refused before anything is written,
  as Open refuses it (`Prepare` covers that mismatch in its unit table only);
- reopening the written profile with `prepare` restores the layer from the values beside it, so a second
  `generate -p <new profile> -o -` prints the same values bytes, unknown keys from `k3s/provider.yaml` included.

### Step 5: Server `POST /api/generate` bundle mode, Save identity and agreement tests
Files:
- `config-tool/internal/server/generate.go` and `generate_test.go`, a new `bundle_test.go`;
- `config-tool/internal/server/profile.go` (recent list helper reuse, `defaultName` in `GET /api/profile/recent`);
- `config-tool/internal/cli/generate_agreement_test.go`.

Request and response:
- `generateRequest` gains `dir` (absolute) and `overwrite`. Exactly one of `output` and `dir` is required, else 422.
- `renderResponse` gains `bundleNames: {values, profile, nextSteps}` from `export.BundleNames(req.ProfilePath,
  pr.p)`: the *prepared* profile, never `req.Profile`. The UI's `toProfile` sends no `source`, and only
  `prepareProfile` fills it from the loaded slot, so `req.Profile` would always give `values.yaml`. The UI shows and
  uses the server's names and has no naming rule of its own.
- `recentResponse` (`GET /api/profile/recent`) gains `defaultName` = `export.DefaultProfileName` of the optional
  query parameter `releaseName`. The Save dialog already calls this endpoint when it opens, so it needs no render.
- `generateResponse` gains `files: [{kind, path, action}]` and `profilePath`, which is the profile now in session
  and differs from the request's path on a save-as. The bundle always returns `profileUpdated: true` with the
  profile and `sourceSha256`, plus a `note` on a save-as saying the old profile and its values are unchanged.

Flow of bundle mode in `handleGenerate`:
1. Compute the names with `export.BundleNames(req.ProfilePath, st.saved)` (the prepared profile, as in render).
2. Check the paths. An existing values file that is not the loaded source gets 409 `output-exists`; with no
   profile path (unsaved session) any existing values file gets 409 `errUnsavedExisting` (ADR 0052 §3). A source
   that changed on disk gets 409, as today. The foreign-layer check stays. Set `Replace` on the own profile and,
   through `export.OwnNextSteps`, on the own `NEXT_STEPS.md` (`profileOwn` false without a profile path).
3. Run the gate (422 on blocking).
4. Run `st.generate(bundleProfilePath)`.
5. Render `NEXT_STEPS.md` from the coalesced values and the request's scan.
6. Re-check the sha after L3, as today. Then build the next loaded slot from `out.Bytes`, which are known before the
   write: `load.Load` plus `loadedLayer`, as `repointLocked` does first today. A failure here is a 500 and writes
   nothing (ADR 0052 §4).
7. Run `export.WriteBundle`. `*BundleExistsError` gives 409 with `reason: bundle-exists` and `paths`;
   `*ValuesExistsError` gives the same 409 as step 2 (`output-exists`, or `errUnsavedExisting` without a profile
   path).
8. Only after a successful `WriteBundle`: swap in the slot built in step 6 (layer, `written`, `generated`,
   `resetRender`) and add the profile path to the recent list (`s.addRecent`). Neither step can fail.

Values-only mode (`output`) is unchanged apart from using `export.BundleProfile`.

Tests (table-driven where shapes repeat):
- **Save identity (acceptance):** for a fresh profile and for one with a loaded `k3s/provider.yaml`, generate a
  bundle, then `PUT /api/profile` the returned `profile` with the returned `sourceSha256` to another path. The two
  profile files are byte-identical.
- **Reopen restores (acceptance):** generate a bundle into a new directory from a session that loaded
  `k3s/provider.yaml`, then `POST /api/profile/open` the written profile. The loaded slot is the bundle's values
  file, unknown keys are restored, `POST /api/render`'s `values` equals the written values bytes, and the open
  reports no notes about the source.
- **Report:** `files` lists all three paths with the right `action`, and the files are in `dir`.
- **409s:**
  - a foreign existing profile or `NEXT_STEPS.md` gets `bundle-exists` with every path, and nothing is written;
    a retry with `overwrite: true` writes;
  - a foreign values file gets `output-exists`, and the same happens with `overwrite: true`;
  - a second Generate into the same `dir` without `overwrite` succeeds and reports values, profile and
    `NEXT_STEPS.md` as `replaced` (the own `NEXT_STEPS.md` needs no confirm);
  - an unsaved session (no profile path) with an existing values file in `dir` gets 409 `errUnsavedExisting`, also
    with `overwrite: true`, and nothing is written; into an empty `dir` it writes the bundle and `profilePath` is
    the new profile;
  - an unsaved session with only a `NEXT_STEPS.md` whose marker names the default profile (which does not exist)
    gets `bundle-exists` for it, and a retry with `overwrite: true` writes.
- **Bundle names:** `POST /api/render`'s `bundleNames` for a saved profile, an unsaved one with and without a
  `target.releaseName`, and a loaded source whose file is not named `values.yaml` (e.g. a session that opened a
  profile with source `provider.yaml`: `bundleNames.values` is `provider.yaml`, while the request's `profile`
  carries no `source`, as the UI sends it). They equal the names `POST /api/generate {dir}` writes, and the
  loaded-source case replaces `provider.yaml` in the profile's directory rather than writing a new `values.yaml`.
- **Default name:** `GET /api/profile/recent` returns `defaultName` `connector.dscprofile.yaml` without
  `releaseName` and `<releaseName>.dscprofile.yaml` with it.
- **Save-as:** with `dir` other than the profile's directory, the old profile file is byte-unchanged,
  `profilePath` is the new one and the recent list holds it.
- **Rollback:** a failure injected (through the export writer hook) on the profile write leaves `dir` as it was
  and keeps the loaded slot. A failure of the step 6 load (made to fail through a small test hook around the slot
  build) writes nothing: `dir` is unchanged, and the session keeps its profile path, loaded slot and recent list.
- **Agreement** (extend `internal/cli/generate_agreement_test.go`): the server bundle and `dsc-config generate -p
  <saved profile> --output-dir <other dir>` write byte-identical `values.yaml`, `.dscprofile.yaml` and
  `NEXT_STEPS.md`. This runs on a fresh profile and on one with a loaded source; the server's request carries no
  scan, to match the CLI. A third case starts from a hand-edited profile file that passes `Validate` (unsorted
  `open`, a stale `catalogue`, a `secrets` entry, an older `model.revision`): the CLI bundle's profile equals what
  `PUT /api/profile` writes for that profile, byte for byte.
- **No secrets:** the bundle files contain no value the bundle `Guard` flags.

### Step 6: UI — Review *Generate* writes the bundle
Files: `config-tool/ui/src/stages/ReviewGenerate.tsx` and its test, `ui/src/api/generate.ts` and its test (types for
`dir`, `overwrite`, `files`, `profilePath`, reason `bundle-exists`), `ui/src/api/render.ts` (`bundleNames`),
`ui/src/api/profile.ts` (`fetchRecent` gains an optional `releaseName`, `RecentProfiles` gains `defaultName`) and its test,
`ui/src/chrome/SaveDialog.tsx` and its test (default name), `ui/src/stages/validationText.ts` (UI copy), and
the save context (`ui/src/chrome/saveContext.ts`) so that a save-as adopts the new profile path. Wording follows
`doc/config-tool/MOCKUPS.md#s7--review-and-generate` (*Export bundle writes values.yaml + .dscprofile.yaml +
NEXT_STEPS.md into one folder*).
- The button label becomes *Generate* with the hint from the mockup, and the path field becomes a directory field.
  It defaults to the directory of the profile, else the recent default directory. (The UI never knows the loaded
  file's directory: the browser uploads bytes only.) Below it, the three file names the bundle will use are shown,
  taken from the Review render's `bundleNames` (Generate is disabled while that render is stale, so the names match
  what is written); the UI computes no names. The Save dialog lives in the chrome and can open on any stage, before
  any render, so it does not read a render: the `fetchRecent()` call it already makes passes
  `state.answers.target.releaseName` and takes `defaultName` from the answer. The TS `DEFAULT_PROFILE_NAME` rule in
  `ui/src/api/profile.ts` goes away and `defaultProfilePath` takes the name as given. If `fetchRecent` fails, the
  field stays empty for the user to type, as the directory already does.
- When the session has a profile and the chosen directory is not its directory, a note (UI copy) says the profile
  is written beside the values in the new directory and becomes the one in use, and that the old profile and its
  values file stay as they are. This is the README invariant *keep the profile next to its values file*.
- An unsaved profile no longer needs a prior Save: the bundle writes it. If it loaded a values file, a hint (UI
  copy) says that replacing that file needs a Save beside it first; the `errUnsavedExisting` 409 shows that message
  and offers neither *Open…* nor *Replace*.
- Confirmations through `chrome/ConfirmDialog.tsx`:
  - overwriting the loaded source, as today;
  - a `bundle-exists` 409, which lists the paths and retries with `overwrite: true` after *Replace*.

  An `output-exists` 409 keeps the *Open…* offer.
- On success: list each written file with its action (*created*/*replaced*) and path. Adopt the returned profile,
  `sourceSha256` and `profilePath`, and show the note when there is one. Retired keys and findings are listed as
  today.
- Each new component or helper carries a one-line JSDoc.

Tests (vitest): the directory default (with and without a profile path); the names shown are the render's
`bundleNames`, verbatim; the Save dialog's default is `fetchRecent`'s `defaultName`, verbatim, requested with the
current `releaseName`, on Stage 0 with no render; the different-directory
note, and no note for an unsaved session; the unsaved profile is written without a Save prompt; the unsaved
`errUnsavedExisting` 409 shows its message without *Replace*; success lists three files and adopts `profilePath`;
a regenerate that reports `NEXT_STEPS.md` as replaced shows no confirm; the `bundle-exists` confirm and retry;
`output-exists` still offers *Open*; Generate is disabled while blocking, unvalidated or stale. `npm test` and
`make lint` (eslint, tsc, golangci-lint) are green.

### Step 7: Documentation and context
- `config-tool/README.md`:
  - *Generating a values.yaml*: add a subsection *The export bundle* covering the files and their names,
    save-as, the overwrite and 409 rules (own `NEXT_STEPS.md` replaced, the unsaved case), all-or-nothing, the
    report, and `NEXT_STEPS.md`'s first-cut content (US-7.3 extends it);
  - the CLI table under *Running*: `--output-dir` and `--overwrite` with `-p`;
  - the endpoint table: `dir`, `overwrite`, `files`, `profilePath`;
  - *Profiles*: one line saying that *Generate* writes the profile beside its values, with bytes equal to Save's.
- `doc/config-tool/USER_JOURNEY.md` Stage 7: link ADR 0052 for items 1–3.
- `AGENTS.md`: mark US-7.1 *shipped* and add the US-7.2 line (ADR 0052, `export.WriteBundle`/`BundleNames`/
  `BundleProfile`, `profile.Prepare`, `internal/nextsteps`, bundle `chartRef`, save-as, `bundle-exists`).
- Run `make test`, `make lint` and `go test ./...` from `config-tool/`, and `.github/scripts/check-links.sh`.
