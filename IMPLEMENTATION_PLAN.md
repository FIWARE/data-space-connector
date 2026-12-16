# Implementation Plan: [E5 Features] US-5.7 — The expert escape hatch (schema-driven Advanced, Expert YAML)

## Overview
Today an override only arrives with a loaded `values.yaml`. This ticket lets the user create one, so the tool is never
a dead end. There are three ways in:
- an **Advanced** section on every Stage 6 page, generated from the chart's `values.schema.json` (with `values.yaml` as
  a fallback below open subcharts);
- a global **Expert YAML** editor (CodeMirror 6) over the composed file;
- **Review**, which lists every override with where it came from and lets the user remove it.

All three edit the one overrides layer the loaded file already fills. That layer is a `roundtrip.Document`. It is kept
verbatim and never re-rendered, and the render is merged into it through `roundtrip.Merge`, so the overrides win. The
schema validates the composed values, so a bad value is caught before `generate`.

Acceptance (ticket #143):
- A key set in the Advanced form appears verbatim in the output, survives a change to the foundations, and is listed
  as an override.
- The Expert editor round-trips a file byte for byte when nothing changes. The corpus test is extended over the
  editor's path.
- An invalid value is caught by the schema before generation.
- `go test ./...`, the UI suite and `make lint` pass.

### Facts the plan builds on (checked on `ticket-143/work`)
- **The overrides layer today.**
  - `internal/server/server.go` keeps `loaded *load.Result` (under `loadMu`). That is the latest `POST /api/load`, or
    the source an opened profile restored. `overridesFor(res, chart)` (`server/render.go`) hands it to
    `render.Options.Overrides`.
  - The CLI builds the same thing in `cli.loadSource`.
  - `render.pin` (`render/render.go` ~l.399) pins every rendered leaf that overlaps a hand edit. `handEdits(r)` is
    `r.Report.Unknown` plus `r.Report.Skipped`.
  - `render.PinnedPaths` and `render.NewValues(tree, res)` read the same `*load.Result`.
  - `Tree.Nested()` leaves out a pinned leaf without a kept value, so a `roundtrip.Merge` of `Nested()` over the loaded
    document lets the overrides win.
- **roundtrip.**
  - `Merge(doc, map[string]any)` and `Document.Set`, `Lookup`, `Write` exist. There is **no `Delete`**.
  - The typed errors in `roundtrip/document.go` are `ErrAliasPath`, `ErrAnchorInUse`, `ErrNotMapping`,
    `ErrUnsupportedValue`, `ErrUnsupportedScalar`, `ErrMultiDocument`, `ErrPatchVerification` and `ErrPatchConflict`.
  - Duplicate keys do not fail `Parse`. They are skipped pairs (`roundtrip.Skipped`, fixture
    `testdata/duplicate-keys.yaml`).
  - `TestCorpusRoundTrip` (`roundtrip_test.go`) and `corpus_edit_test.go` cover `k3s/*.yaml` and both charts'
    `values.yaml`.
- **Generation is not wired.** `cli.generate` still returns `errGeneratePending` ("writing values.yaml lands with
  US-7.1"), and `writeOutput` carries a `TODO(render)` about precedence. No function yet composes the render with the
  loaded file into bytes. This ticket adds that composition (`overrides.Compose`). US-7.1 keeps the header, markers,
  grouping and writing to disk.
- **validate.** `internal/validate` is a stub: `Validate(ctx, []byte) error` returns `ErrNotImplemented`.
  `POST /api/validate` (`server/api.go`, `handleValidate`) answers 501 for it.
- **Schema.**
  - `charts/data-space-connector/values.schema.json` is draft-07: 400 `type`, 324 `description` and 230 `default`
    entries.
  - Most feature `keys` sit below **open subchart keys**, which have `additionalProperties: true` and no
    `properties`: `keycloak`, `did`, `scorpio`, `decentralizedIam`, `fdsc-edc`, `tm-forum-api`,
    `contract-management`, `marketplace`, `vc-operator`, `consent-facade` and others.
  - Only the chart's own keys are described: `identityhub`, `rainbow`, `dataSpaceConfig`, `statusListServer`,
    `registration`, `elsi`, `tracing`, `vcCredentials`, …
  - `charts/trust-anchor` has no schema.
  - The schema is not embedded in the binary today. `model.ChartKeys` reads it from the chart directory in tests only.
    The model FS is `config-tool/model/embed.go` (`//go:embed */bundle.yaml`).
- **Bundle.**
  - `model/10.16.0/bundle.yaml` is at `revision: 40`. Features carry `keys:`; for example `identity.issuer: [keycloak]`
    and `data.external: [decentralizedIam.odrlAuthorization.apisix.routes]`, which lies inside
    `access.policies: [decentralizedIam.odrlAuthorization]`.
  - Postgres components already use a `secretKeys:` field for Secret data key names. Do not reuse that name.
- **UI.**
  - `ui/src/stages/Expert.tsx` shows the carried-over list (`Overrides.tsx`) and a disabled "Edit YAML" button.
  - Stage 6 pages render in `ui/src/stages/Configuration.tsx`.
  - Review is `ui/src/stages/Review.tsx`; `FeatureConfiguration.tsx` is its Stage 6 section.
  - `ui/package.json` has no CodeMirror and no form library.
- **Libraries fixed by TECH_STACK.md / ADR 0019.**
  - `santhosh-tekuri/jsonschema/v6`, which is draft-07 and is not yet in `go.mod`.
  - `sigs.k8s.io/yaml` for the schema path.
  - CodeMirror 6 with the YAML mode.
  - "A JSON-Schema form renderer" (see Decision 5).

### Decisions (to confirm when accepting this plan; recorded in ADR 0047)
1. **One layer, two provenances.** The overrides layer is a `roundtrip.Document` together with the set of *hand*
   paths:
   - with a loaded file, the layer is that file;
   - without one, it is an empty document with the root `[]`.
   - Every override is listed with its origin: `loaded` (an unknown or skipped entry of the load report) or `hand`
     (set here).
   - The layer owns the set of *live* loaded overrides. It starts as the load report's unknown and skipped paths.
     `Remove` and `Replace` take an entry out of it when they delete that key, and a loaded override edited in place
     becomes a hand path. The report render reads is rebuilt from this set (Step 3, `Result`), never kept as loaded.
   - Hand edits are byte patches on that document, so comments and positions survive.
   - No second override store exists.
2. **Hand paths pin like unknown keys.** `load.Result` gains `Hand []string` (file paths in `ParsePath` syntax, root
   included), and `render.handEdits` appends it. A hand edit of an owned key therefore wins. The layer flags it as a
   `conflict` for US-9.4 to resolve; this ticket only marks it.
3. **Compose = Merge.** `overrides.Compose(layer, tree)` parses the layer's bytes and runs `roundtrip.Merge` of
   `tree.Nested()`, wrapped under the layer's root. It returns the bytes plus the *units* the render wrote, with their
   lines (see Decision 4 for what a unit is). This is "the generated file" the Expert editor shows, and the function
   US-7.1 will write to disk.
4. **The editor's save is a replace.** The comparison *unit* is the granularity at which `Merge` writes: a scalar
   leaf, or a whole list (`Merge` sets non-map values whole, `merge.go`; the render already owns lists whole). Maps
   are recursed into. `Composed.Rendered` lists every unit the render wrote, with `Prior`: whether the old layer had
   that unit, and its byte span there.

   `Replace(l, text, composed)` builds the new layer **from the text**, so the comments and positions the user typed
   survive verbatim, and then takes back what the render put there:
   1. If `text` equals `composed` (ignoring line separators and a leading BOM, which the editor may normalise), return
      `l` unchanged. The file comes back byte for byte.
   2. Convert `text` to the layer's line separator and BOM, then parse it into a new document `N`. Parse errors become
      `invalid-yaml` / `multi-document`. A duplicate key that `composed` did not have becomes `duplicate-key`.
   3. For each rendered unit, compare its span in `N` with its span in `composed` (bytes of the key line through the
      end of the value, after step 2's normalisation):
      - **equal** — the user left it alone. Splice the old layer's bytes for that unit back into `N` when `Prior` is
        set (an owned loaded leaf the render overwrote, loaded `a` / rendered `b`, gets `a` back). Delete it from `N`
        when `Prior` is unset (a render-added key, list keys included). The span is byte-equal to the composed one,
        so its indentation context is the old layer's and the splice is safe.
      - **different** — a hand path at that unit. A changed list becomes one hand path for the whole list.
      - **absent** — a rendered key the user deleted. Restore it as in *equal*, and report it as re-rendered,
        because absence is not an override.
   4. Mappings that `composed` has and the old layer lacks (the render created them) are deleted from `N` bottom-up
      once step 3 has left them empty. A mapping the user added a key to stays.
   5. Every other unit is not the render's, so `N` already holds the user's bytes for it, which are the old layer's
      bytes where nothing changed:
      - new in `text` or different from `composed`: a hand path;
      - in `composed` but not in `text`: removed from the layer and reported. This covers a loaded override, a hand
        override, and a loaded leaf that is neither (a *recognized* leaf, or an *owned* one whose question is now
        unanswered). The chart default then applies. The profile's answers are untouched: no answer renders that
        leaf, by definition, and `Replace` never edits the profile (like toggles, ADR 0043).
   6. Run the secret guard (Decision 8) on every leaf of every new hand unit, list elements included.
   7. Verify: `Compose` of the new layer decodes to the same values as `text`, except for the re-rendered keys.

   A unit that the render wrote over an alias or a `<<`-inherited value (`mergeAlias` / `mergeInherited`) is restored
   whole when unchanged. Editing inside it is refused with `alias-path` / `merge-key`: the user edits the anchor.
   The hand set of the new layer is the old one, plus the new hand paths, minus the removed ones.
5. **Advanced rows come from the core, not from a form library.** `internal/advanced` flattens a feature's `keys`
   subtrees into typed rows: path, type, enum, default, description, current value and origin.
   - Where the schema describes a key, the row comes from the schema.
   - Below an open subchart key, the rows come from the leaves of the chart's `values.yaml`: the type is inferred from
     the default, and the description is the comment above the key with `# --` stripped.
   - A free *Add a key* row takes a path under the feature's keys plus a YAML value.
   - Two thirds of the feature keys have no schema, and a Go table test can check the flattening. A JSON-Schema form
     renderer would cover neither, so the UI renders typed rows itself. ADR 0047 records this deviation from
     TECH_STACK.md, and the step updates the TECH_STACK row.
6. **Which keys a page lists.** These are the leaves under the feature's `keys`, minus:
   - every path a foundation or question target writes (those have their own fields);
   - keys under a narrower `keys` entry of another feature, so each key shows on one page only;
   - keys the secret guard refuses (Decision 8).
7. **Schema per bundle, validated coalesced.**
   - `values.schema.json` and `values.yaml` of the chart a bundle targets are embedded as `model/<v>/chart/`, synced
     by `make chart-sync`. A Go test fails when they differ from `charts/<chart>/`.
   - The directory is named after the *bundle* version, but its files are the charts at HEAD (today
     data-space-connector 10.24.6 and trust-anchor 1.5.6), so `model/1.3.6/chart/` is not the 1.3.6 chart. The
     README section and the sync target say so.
   - `make chart-sync` also writes `model/<v>/chart/VERSION`, the `version:` of the copied `Chart.yaml`. This is the
     only chart version the embedded schema represents, and every validate result names it.
   - Schema errors block generate only when the file targets that version. The targeted version is the loaded file's
     header `chartVersion` when it has one. Otherwise it is `chart/VERSION`, because a new file is generated for the
     chart this binary ships with. The profile's `target.chartVersion` names the *bundle* (10.16.0), which serves a
     range of chart versions, so it cannot be used here.
   - On a mismatch, the schema findings are downgraded to warnings and carry the note "validated against chart
     <VERSION>; this file targets <header version>". A key that the older or newer chart accepts therefore never
     blocks, and one that it refuses is still shown.
   - Trust-anchor (`model/1.3.6/chart/`) ships `values.yaml` only.
   - `validate.Values` validates the composed values deep-merged over the embedded `values.yaml` defaults, where `null`
     deletes a key as in Helm, because Helm validates coalesced values. Each error carries its path and its line in
     the composed file.
   - The render response and the CLI append these errors as error findings (field `overrides.<path>`, stage
     `review`), so `check.Blocking` stops generate. On a chart-version mismatch (above) they are appended as warnings.
8. **No secret value through the hatch.** The bundle gains `overrideGuard`. It matches a leaf's final segment, or its
   whole path through a glob (`*` one segment, `**` any number, `[*]` any list element), because a final segment
   alone cannot tell IdentityHub's `superuser.key` from a Secret reference's `key:`.
   - `secretKeyPatterns` (final segment): `password`, `*Password` (`storePassword`, `keyPassword`), `secret` (Keycloak
     realm client secrets, `k3s/consumer.yaml:758`), `clientSecret`, `*ClientSecret`, `client_secret` (APISIX
     openid-connect, `k3s/consumer-auth.yaml:286`), `*-client-secret`, `*_secret`, `token`, `*Token` (Vault
     `devRootToken`), `adminKey` (APISIX, `k3s/provider.yaml`, `k3s/monitoring.yaml`), `apiKey`, `privateKey`.
     A `secret:` that holds a mapping (a volume or `valueFrom` source) is not a leaf, so it is never matched.
   - `secretPaths` (path globs): `identityhub.superuser.key` (`k3s/dsp-consumer.yaml:277`),
     `extraManifests[*].stringData.**` and `extraManifests[*].data.**` (a Secret manifest's payload, e.g.
     `sts-client-secret` in `k3s/dsp-consumer.yaml:326`).
   - `referenceKeys`, which name a Secret, a key inside one, or something that only looks like a secret, and win over
     the patterns: `existingSecret`, `secretName`, `targetSecretName`, `secretKey`, `passwordKey`, `usernameKey`,
     `existingSecretKey`, `existingSecretPasswordKey`, `existingSecretTokenKey`, `targetSecretKey`, `secretKeys`,
     `tokenUrl`, `tokenURL`, `tokenPath`, `tokenPeriod`, `tokenPolicyName`, `provisionToken`, `propagateToken`, and
     anything below `secretKeyRef`. Path globs are allowed here too: `**.paths.secret` (the Vault KV path
     `secret: /v1/secret`). There is no blanket `*Key` exclusion: `adminKey` or `apiKey` are secret material.
   - `Set` and `Replace` refuse a hand value at a matching path, with the reason "set it through a Secret reference".
     `Replace` checks every leaf of a changed unit, so a secret inside an edited list (a realm client) is caught.
   - A secret inside a string that embeds JSON or YAML is out of the guard's reach. ADR 0047 states that limit.
   - Loaded values stay as loaded, because the tool did not write them.
   - Override values never reach a log line or the profile.
9. **Typed refusals.** Every refusal is a `RefusalError{Path, Reason}`. `Reason` is a stable code:
   - `alias-path` (from `ErrAliasPath`), `merge-key` (a `<<` value or an inherited key), `duplicate-key` (a new
     duplicate in the editor text), `unsupported-scalar` (`ErrUnsupportedScalar`), `anchor-in-use`, `not-mapping`;
   - `invalid-yaml`, `multi-document`, `secret-key`, `outside-feature`, `schema`.
   - The server maps a refusal to 422 with `{path, reason, message}`, and the UI shows a sentence per code.
10. **Persistence.** ADR 0025 holds: the profile never copies overrides. Hand overrides live in the layer and persist
    through the written values file (US-7.1). A reopened file brings them back as `loaded` overrides, and an edited
    owned key comes back as a US-9.4 conflict.
    - Until US-7.1 ships, saving the profile with hand overrides adds the note "N hand-made overrides live only in
      this session until the values file is written".
    - Loading another file or opening another profile drops them, after a `ConfirmDialog`.

## Steps

### Step 1: ADR 0047 and the design docs
Record the decisions before any code.
- `doc/adr/0047-config-tool-overrides.md`, in the format of 0046: Context, Decision (the ten decisions above), and
  Consequences (US-7.1 writes `Compose`'s output; US-9.4 resolves conflicts; the deviation from a form library).
  Add it to the index in `doc/adr/README.md`.
- `doc/config-tool/FEATURE_MODEL.md` § *Round-trip and provenance*: one paragraph on hand overrides (two
  provenances, `Compose`, `Replace` semantics, the refusals).
- `doc/config-tool/USER_JOURNEY.md` § Stage 6: replace "*Advanced* comes with US-5.7" with the behaviour: collapsed
  by default, search, *only changed*, *Add a key*, the "kept exactly as typed" line. Add a short Expert paragraph to
  the journey (rail entry, owned keys marked, save).
- `doc/config-tool/TECH_STACK.md` *Libraries*: the *Advanced forms* row becomes "typed rows flattened by the core from
  `values.schema.json`, falling back to `values.yaml` (ADR 0047)". Also add the CodeMirror packages to the *Editor*
  row.
- Acceptance: `.github/scripts/check-links.sh` passes, including anchors. Update the doctoc ToC in `doc/README.md`
  only if a heading there changes.

### Step 2: roundtrip — `Delete` and typed refusals
Everything later relies on this. It lives in `config-tool/internal/roundtrip/` only.
- `func (d *Document) Delete(p Path) error` removes a mapping pair as a byte patch.
  - It removes the key line through the end of its value, including the comment lines directly attached above the key.
    It leaves the neighbours' bytes untouched. The last pair of a block mapping leaves `{}` for its parent only when
    the parent would otherwise become `null`.
  - A pair in a flow mapping is removed together with its separator.
  - It returns `ErrNotFound`, `ErrAliasPath` (the path runs through an alias), `ErrAnchorInUse` (the value defines an
    anchor that is used elsewhere), and a new `ErrMergeKey` for a key that is only inherited through `<<`.
  - A list element is not deletable here; return `ErrInvalidPath`. `Replace` works on whole lists, because `Merge`
    writes lists whole (Decision 4), so it deletes or restores the list's key, never an element.
  - The result is verified by re-parse, like `Set`.
- `func (d *Document) Splice(p Path, from *Document) error` replaces the pair at `p` (key line through end of value)
  with the bytes of the same pair in `from`, or inserts them where `from` has them when `d` lacks the key. This is
  `Replace`'s restore of an old-layer unit. It refuses with `ErrAliasPath` / `ErrMergeKey` like `Delete`, and is
  verified by re-parse.
- `func PairSpan(d *Document, p Path) ([]byte, bool)` returns those bytes, so `Replace` compares units by span.
- `func DuplicateKeys(d *Document) []Path` returns the paths with more than one key in the same mapping. It reuses
  `walkPairs` / `shadowingKey`, so `Replace` can refuse a duplicate the user introduced (Decision 9).
- Tests, table-driven:
  - `Delete` over the fixtures (block, flow, CRLF, BOM, no trailing newline, anchors, merge keys).
  - A corpus test: for every file in the corpus, delete every top-level key in turn, then check that `Write` re-parses,
    that the key is gone, and that every other top-level key's bytes are unchanged.
- Acceptance: `go test ./internal/roundtrip/...` and `make lint` pass.

### Step 3: core `internal/overrides` — the layer, compose, replace, remove
Create a new core package (no `net/http`; `layering_test.go` still passes). Its contents:
- `Layer`, built with `FromLoad(res *load.Result)` or `Empty()`. It owns a `*roundtrip.Document`, the root, the
  original loaded document (parsed once from the loaded bytes and never patched; `Remove` splices from it), the load
  report, the set of live loaded override paths (Decision 1) and the ordered hand paths. It is a value with clone
  semantics: every mutator returns a new `Layer`, so a refused edit leaves the old one intact.
- `Set(path roundtrip.Path, value any) (Layer, error)` calls `Doc.Set(root+path)`, records `hand`, and maps roundtrip
  errors to `RefusalError`.
- `Remove(path) (Layer, error)`:
  - A hand edit over a loaded value restores that entry verbatim with `Doc.Splice(root+path, original)`. Scalars and
    blocks alike come back with their quoting, number style and comments. A path through an alias or `<<` is refused
    by `Splice`'s own errors (`alias-path` / `merge-key`).
  - Otherwise the key is deleted (`Doc.Delete`).
  - A loaded override is deleted too, so the render or the chart default applies, and its path leaves the live
    loaded set.
- `Compose(l Layer, tree render.Tree) (Composed, error)` follows Decision 3. `Composed{Bytes, Rendered
  []RenderedUnit{Path, Line, Prior bool, Inherited bool}, Created []Path}`: the units the render wrote (scalars and
  whole lists of `tree.Nested()`, under the root), whether the layer had each one, whether it came through an alias
  or `<<`, and the mappings the merge created. An empty layer plus an empty tree gives empty bytes.
- `Replace(l Layer, text []byte, c Composed) (Layer, ReplaceReport, error)` runs Decision 4's steps in order. The
  step-1 shortcut is a separate function, so the corpus test can call the diff (`replaceDiff`) on unchanged text too.
  - `ReplaceReport` lists the hand paths it added, the overrides it removed, and the rendered keys it will re-render.
- `List(l Layer, tree render.Tree) []Override` returns `{Path, Origin (loaded|hand), Line, Value preview, Conflict
  bool}`. `Conflict` means a hand path overlaps a rendered, owned leaf.
- `Result(l Layer) *load.Result` is the view render reads: the current document, `Hand` filled, and a report whose
  `Unknown`/`Skipped` (and their counts) are filtered to the live loaded set. `List`, `render.handEdits` and
  `render.PinnedPaths` therefore stop seeing a removed override, and the render writes at that path again. Add the field
  `Hand []string` to `load.Result` (`internal/load/load.go`) and append it in `render.handEdits`
  (`render/render.go`).
- The secret guard (Decision 8):
  - Add `overrideGuard: {secretKeyPatterns, secretPaths, referenceKeys}` to `model/10.16.0/bundle.yaml` and
    `model/1.3.6/bundle.yaml`, and bump each `revision`.
  - Add the Go type and its validation in `internal/model` (a glob that does not parse fails the bundle load).
  - Add `Layer.Set` / `Replace` refusals with reason `secret-key`.
  - A table test with a hand-written list of corpus leaves, independent of the patterns, asserts each verdict:
    - refused: `keycloak.realm.clients[*].secret` (`k3s/consumer.yaml:758`,
      `k3s/consent-trust-anchor.yaml:248`), the APISIX `client_secret` (`k3s/consumer-auth.yaml:286`), Vault
      `devRootToken` and `token` (`values.yaml`), `extraManifests[*].stringData.sts-client-secret`
      (`k3s/dsp-consumer.yaml:326`), `identityhub.superuser.key` (`k3s/dsp-consumer.yaml:277`), APISIX `adminKey`,
      `storePassword`;
    - allowed: `secretKeyRef.key`, the Vault `paths.secret`, `identityhub.credentialSync.key`, `secretName`,
      `existingSecret`, `tokenUrl`, `propagateToken`.
  - A second test walks every leaf of the embedded `values.yaml` files and the k3s corpus and pins the set of paths
    the guard refuses, so a widened or narrowed pattern shows up in review.
  - A `Replace` row edits a realm client's `secret` inside the `clients` list and is refused.
- Tests, table-driven:
  - **Acceptance 1:** for a `k3s/provider.yaml` profile, `Set` a key the bundle has no question for (e.g.
    `identityhub.deployment.replicaCount`).
    - `Compose` contains it verbatim.
    - Change a foundation answer (e.g. `domain.base`) and re-render: the key is still there with its bytes.
    - `List` shows it as `hand`.
  - A hand `Set` on an owned leaf is pinned: the composed output keeps the hand value, and `Conflict` is true.
  - **Acceptance 2 (the editor's path over the corpus, with a real render):** for every corpus file of the DSC chart,
    `load` back-derives the answers, then render, `FromLoad` → `Compose`. Same style as
    `internal/load/corpus_test.go`. Three variants per file:
    - *unchanged*: `Replace(composed, composed)` takes the step-1 shortcut. The layer's bytes equal the file, and a
      second `Compose` gives identical bytes. This is the byte-for-byte check.
    - *unchanged, through the diff*: `replaceDiff(composed, composed)` skips the shortcut. The layer's bytes still
      equal the file and no hand path was added. This proves that every render-added unit is deleted again, every
      rendered-over-loaded unit gets its loaded bytes back, and every created mapping is removed.
    - *one edit*: append `zzOverride: 1` under the root of `composed` and call `Replace`. The layer's bytes equal the
      file with only that change (the expectation is a `Set` of `zzOverride` on a copy of the file), `Hand` is exactly
      that one path, and a second `Compose` is stable. Where the file has a rendered-over-loaded unit, a fourth
      variant edits the first one: the layer gets the file plus that one value, as one hand path.
    The empty-tree variants stay only for the trust-anchor files (no render).
  - The same chain on `roundtrip/testdata/crlf.yaml` and `bom.yaml`, with the text converted to LF and the BOM
    dropped (what the editor may send): still a no-op, and the layer keeps CRLF and the BOM.
  - `Replace`, table-driven, one row per case in Decision 4: a changed scalar with an added comment (comment and
    position kept), a new key, a render-added key left unchanged (deleted again), a rendered-over-loaded scalar left
    unchanged (loaded bytes back), a rendered list left unchanged and the same list with one element changed (one hand
    path for the list), a user key added inside a render-created mapping (mapping kept), a deleted hand override, a
    deleted loaded override, a deleted rendered key (re-rendered, reported), a deleted loaded leaf that is neither an
    override nor rendered (removed from the layer, answers unchanged), and an edit inside a unit written over an
    alias (`alias-path`), plus a loaded override edited in place (it moves from the live loaded set to `Hand`).
  - Every refusal code, triggered from the fixtures (alias path, `<<`, duplicate, secret key).
  - `Remove` restores a loaded value byte for byte: the layer's bytes equal the loaded file after a hand edit over a
    single-quoted scalar and over a block with comments is removed. It also deletes a hand-only key.
  - A removed loaded override is gone everywhere, after `Remove` and after `Replace` step 5 alike: `List` omits it,
    `Result(l).Report.Unknown` lacks it, `render.PinnedPaths` no longer lists it, and a rendered leaf that overlaps it
    is no longer pinned, so `Compose` writes the rendered value there.

### Step 4: embedded chart schema and `internal/validate`
- `config-tool/model/10.16.0/chart/values.schema.json` and `values.yaml` are copies of
  `charts/data-space-connector/`. `model/1.3.6/chart/values.yaml` is a copy of `charts/trust-anchor/values.yaml`.
- `model/embed.go` embeds `*/chart/*`.
- Add a `chart-sync` target to the `Makefile`, next to `trial-sync`. It also writes `chart/VERSION` from the chart's
  `Chart.yaml` (Decision 7).
- Add a Go test (in `internal/model`) that fails with "run make chart-sync" when a copy differs. `model.ChartKeys` can
  then be built from the embedded FS (`ReadChartKeys(fs.Sub(...))`) as well.
- Replace the `internal/validate` stub (no HTTP):
  - Signature: `Values(chart fs.FS, composed []byte, root roundtrip.Path) (Result, error)`, where
    `Result{SchemaVersion string, Errors []Error}` names the `chart/VERSION` it validated against. The caller compares
    it with the file's header `chartVersion` and picks error or warning severity (Decision 7); `validate` stays
    severity-free.
  - Coalesce the composed values over `values.yaml`. `null` deletes, and maps merge recursively.
  - Convert through `sigs.k8s.io/yaml` to JSON form and validate with `github.com/santhosh-tekuri/jsonschema/v6`
    (draft-07, compiled once per chart FS and cached).
  - Each `Error` is `{Path, Line, Message}`, and the line comes from `roundtrip.Lookup` on the composed document.
  - Without a schema (trust-anchor) it returns nil.
  - Keep `ErrNotImplemented` out. Change the server's `handleValidate` minimally so it still compiles; it is wired in
    Step 6.
- Also add `validate.Field(chart fs.FS, path, value) error`: one value against the sub-schema at `path`, used by
  Advanced before `Set` (reason `schema`). It returns nil below open subchart keys.
- Add `github.com/santhosh-tekuri/jsonschema/v6` (and `sigs.k8s.io/yaml` as a direct dependency) to `go.mod`, and run
  `go mod tidy`.
- Tests, table-driven:
  - Every `k3s/*.yaml` for the DSC chart validates clean.
  - An invalid value fails with its path and line: a string at `identityhub.deployment.replicaCount`, an enum outside
    its set, an unknown key under a closed object (`identityhub.nosuchkey`).
  - `null` deletes a default without a false `required` error.
  - **Acceptance 3** at core level: a hand `Set` of an invalid value composes, and `validate.Values` reports it.
  - Chart version, one row each: a file without a header and a file whose header names `chart/VERSION` get blocking
    errors; a file whose header names another version gets the same findings as warnings with the version note.
    The test reads `chart/VERSION` instead of hard-coding it.
  - A test in `internal/model` fails ("run make chart-sync") when `chart/VERSION` differs from the chart's
    `Chart.yaml` `version:`.

### Step 5: core `internal/advanced` — a feature's remaining keys as typed rows
New core package. `Fields(b model.Bundle, chart fs.FS, feature string, v render.Values, l overrides.Layer)
([]Field, error)` follows Decisions 5 and 6.
- `Field{Path, Type ("string"|"integer"|"number"|"boolean"|"object"|"array"|"any"), Enum, Default, Description,
  Source ("schema"|"values"), Value, Origin ("default"|"loaded"|"hand")}`.
- `object` covers maps with `additionalProperties`, edited as YAML text. Each closed schema object is walked to its
  leaves.
- Descriptions are the schema `description`. Below open subcharts they are the `values.yaml` comment block above the
  key, with `# --` and `# @schema` lines stripped.
- Exclude the targets of every foundation, question and render in `b.CompiledFoundations()` and in feature `renders`,
  plus narrower `keys` of other features and guarded secret keys. Factor the "paths the tool writes" set out of
  `model/coverage.go` if one already exists there; do not write a second walker.
- `Field.Value` is `render.Values.Final(path)` when set, else nil (the default stays shown, never pre-filled).
- Also `Count(b, chart, feature) int` for the collapsed summary "Advanced (N chart keys)".
- Tests, table-driven:
  - `identityhub` rows come from the schema with types, enums and defaults.
  - `scorpio` rows come from `values.yaml` with inferred types.
  - `access.policies` excludes `apisix.routes`, which belongs to `data.external`.
  - No row is a question target, and none is a guarded secret key.
  - Trust-anchor features work with `values.yaml` only.

### Step 6: server API and CLI wiring
In `config-tool/internal/server/` and `internal/cli/`:
- Replace `Server.loaded *load.Result` with `overrides overrides.Layer`, still under `loadMu`.
  - `POST /api/load` and profile open build it with `FromLoad`. A new session starts `Empty()`.
  - `overridesFor` returns `overrides.Result(layer)`, so every existing render path (`render.go`, `configuration.go`,
    `role.go`, `ownership.go`) sees hand edits without further change.
- New endpoints (token-guarded like the rest; none of them writes a file or touches a cluster):
  - `GET /api/advanced?feature=&chart=&version=` returns the rows from Step 5, plus `count`. The body carries the
    session profile, as `POST /api/configuration` does; if a GET cannot carry it, make it `POST /api/advanced`.
  - `POST /api/overrides` takes `{path, value}` or `{path, yaml}`. It checks `validate.Field` first, then `Layer.Set`.
  - `DELETE /api/overrides?path=` calls `Layer.Remove`.
  - `GET /api/overrides` returns `List` with origins and conflicts.
  - `POST /api/expert` takes `{profile, scan?}` and returns `{text, sha256, owned: [{path, line}], findings}`, where
    `findings` are the validate errors with their lines.
  - `PUT /api/expert` takes `{profile, text, baseSha256}`. It recomposes; a mismatching `baseSha256` gets 409 with the
    fresh text. Otherwise it calls `Replace` and returns the `ReplaceReport`.
  - A `RefusalError` becomes 422 with `{path, reason, message}`.
- `POST /api/render` appends the validate errors as findings (Decision 7), so Review and the footer block generate.
- `POST /api/validate` calls `validate.Values` on the posted text against the session chart.
- `PUT /api/profile` adds the hand-override note (Decision 10). Next to the existing `note*` constants in
  `server/profile.go`, add the count-only note "%d hand-made overrides live only in this session until the values file
  is written".
- CLI: `renderOutput` (`cli/cli.go`) builds the layer from `loadSource`, composes it, and appends the validate
  findings, so `dsc-config generate -p` reports an invalid loaded override as an error before the still-pending write.
  Replace the `TODO(render)` comment in `writeOutput` with a pointer to `overrides.Compose` (ADR 0047).
- Never log an override value. Add a test that asserts the server log carries no value set through
  `POST /api/overrides`.
- Tests (`httptest`, table-driven, `*_test.go` next to the handlers):
  - The three acceptance flows end to end through the API.
  - 409 on a stale editor save.
  - 422 per refusal reason.
  - A load after hand edits replaces the layer.
  - `/api/render` blocks on a schema error.

### Step 7: UI — the Advanced section on every feature page
In `config-tool/ui/src/`:
- `api/advanced.ts` and `api/overrides.ts`, typed clients with tests (follow `api/configuration.ts`).
- `stages/Advanced.tsx` is a `<details>` collapsed by default. Its summary reads "Advanced (N chart keys)".
  - Expanded, it shows a search box (path and description), an *only changed* toggle and one typed row per field.
  - Input per type: a text input for strings, a number input for integers and numbers, a checkbox for booleans, a
    select for enums, and a YAML textarea for objects and arrays.
  - Each row shows the type, the default ("default …" / "not set") and an origin badge (`hand` / `loaded`), plus
    *Remove* for overridden rows.
  - The footer line "Anything you set here is kept exactly as typed and never re-rendered." (MOCKUPS.md S6) is the
    wording.
- *Add a key*: a path under the feature's keys plus a YAML value.
- A refusal shows its reason sentence next to the row. Keep all strings in a `advancedText.ts` with one sentence per
  reason code.
- Mount it at the end of each page in `stages/Configuration.tsx`. A successful set or remove refetches the render
  (the hook `useReviewRender` / the existing render refresh) and the fields.
- Tests (vitest + Testing Library):
  - Collapsed by default.
  - Search filters, and *only changed* filters.
  - A set posts a typed value; an object posts YAML.
  - A refusal shows its sentence.
  - The count shows in the summary.
- Acceptance: `npm test`, `npm run lint` and `npm run typecheck` pass.

### Step 8: UI — the Expert YAML editor
- Add `codemirror`, `@codemirror/lang-yaml`, `@codemirror/lint`, `@codemirror/state` and `@codemirror/view` to
  `ui/package.json`, and update `package-lock.json`.
- `ui/src/stages/YamlEditor.tsx` is a thin wrapper that creates an `EditorView` in a ref, with:
  - the YAML language;
  - a lint source fed from the server's findings (line plus message);
  - line decorations plus a gutter marker for owned lines, with the tooltip "Written by the tool from your answers;
    editing it creates a conflict (resolved on Review)".
  - the `EditorState.lineSeparator` facet set to the separator detected in the composed text. CodeMirror splits on
    `\r\n`/`\r`/`\n` and joins with `\n` by default, so a CRLF file would otherwise come back with other bytes. The
    BOM stays a character of the document. `Replace` tolerates both anyway (Decision 4).
  - Keep the mapping from `owned`/findings to decorations and diagnostics in pure functions (`expertText.ts`,
    `expertMarks.ts`), so jsdom tests do not depend on CodeMirror layout.
- `stages/Expert.tsx`:
  - Replace the disabled button with the editor, loaded from `POST /api/expert`.
  - *Save* sends `PUT /api/expert` with `baseSha256`. It shows the `ReplaceReport` (new overrides, removed overrides,
    "re-rendered: deleting a rendered key is not an override") and refusals with their reason sentence.
  - A 409 offers to reload the text.
  - *Validate* calls `POST /api/validate`.
  - Keep the carried-over list (`Overrides.tsx`) under the editor.
- Tests:
  - The editor mounts with the composed text.
  - Save without changes sends the identical text, and the report says nothing changed: table-driven over an LF,
    a CRLF and a BOM text (`expertText.ts` separator detection plus the mounted editor's `doc.toString()`).
  - Owned lines are marked (pure-function test).
  - A schema finding becomes a diagnostic.
  - Refusal and 409 paths.
- Acceptance: the UI suite, lint and typecheck pass, and `make ui` still builds (check the bundle size warning, if any).

### Step 9: UI — overrides on Review, then docs
- `stages/Review.tsx` gains an *Overrides* panel built from `GET /api/overrides`.
  - One row per override: the key, its origin ("hand-edited here" / "loaded from <file>"), the line, a conflict badge
    with "resolved in a later version (US-9.4)" for owned keys, and a *Remove* button.
  - *Remove* uses `chrome/ConfirmDialog.tsx`.
  - Schema errors from the render findings show in the existing findings list, linked to the Expert view.
- `stages/Start.tsx` / the load flow shows a `ConfirmDialog` before a load or profile open drops hand overrides
  (Decision 10).
- `config-tool/README.md`: a new section *Overrides and the expert escape hatch*, placed after *Protected services*,
  covering:
  - the layer and its provenances, `Compose`, `Replace`, `Remove`;
  - the refusal codes and the secret guard (`overrideGuard`);
  - the embedded chart files and `make chart-sync`;
  - the new endpoints;
  - persistence (Decision 10).
  Update *Package layout* with `internal/overrides`, `internal/advanced` and `internal/validate`.
- `AGENTS.md`: mark US-5.7 shipped, and correct the bullet if names changed during implementation.
- Tests: the Review panel lists both origins, *Remove* calls DELETE after confirmation, and a conflict badge shows.
- Final check from `config-tool/`: `make test` (`go test ./...` plus `npm test`), `make lint`, `make build`, and
  `.github/scripts/check-links.sh`.
