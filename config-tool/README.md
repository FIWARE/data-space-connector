# dsc-config

Guided configuration of the FIWARE Data Space Connector charts: `data-space-connector` for participants and
`trust-anchor` for the data space operator ([Operator role](#operator-role-trust-anchor)). Design:
[`doc/config-tool/`](../doc/config-tool/).

## Building

Needs Go (version from `go.mod`) and Node 22 with npm.

```shell
make ui            # npm ci + vite build into ui/dist, which the binary embeds
make build         # ui, then bin/dsc-config[.exe] (pure Go, opens a browser tab)
make cross         # ui, then bin/dsc-config-<os>-<arch> for the five release targets
make build-window  # ui, then bin/dsc-config-window[.exe] with a native window (see below)
make test          # go test ./... and the UI's Vitest suite
make lint          # go vet, and gofmt must list no file
make chart-sync    # copy each bundle's chart values.yaml / values.schema.json / Chart.yaml under model/<version>/chart/
```

The Playwright smoke test runs against a built binary, `bin/dsc-config` (`bin/dsc-config.exe` on
Windows) unless `DSC_CONFIG_BIN` names another one. It starts `dsc-config --no-browser` with the kubeconfig in `ui/e2e/fixtures/`:

```shell
make build
cd ui && npx playwright install chromium && npm run e2e
```

CI (`.github/workflows/config-tool.yaml`) runs the lint, tests and build, `make cross` and the
smoke test on every change under `config-tool/`, and compiles the window build without blocking.

Release binaries are pure Go and open a browser tab. The native window is the opt-in `wails`
build tag ([ADR 0021](../doc/adr/0021-config-tool-window-build-tag.md)); build it on the target
OS with its webview SDK (`libwebkit2gtk-4.1-dev` on Linux) and, except on Windows, CGO. When Wails
reports a failed start (an error, or a panic such as no display), the binary says so on stderr
and opens a browser tab instead; some Wails start-up failures exit the process on their own. The
window has been run on Linux only so far.

## Developing the UI

The Vite dev server proxies `/api` to a running `dsc-config` and adds the run token itself:

```shell
dsc-config --no-browser                    # prints http://127.0.0.1:<port>/?token=...
cd ui && DSC_CONFIG_URL='<printed URL>' npm run dev
```

Open `http://127.0.0.1:5173`. The proxy adds the run token only to requests from the dev server's
own origin: it applies the server's Host, Origin and `Sec-Fetch-Site` rules first and answers `403`
to anything else, so other pages in the browser cannot use it. The server itself has no relaxed
dev mode. The proxy authenticates nothing itself: any local process can send it any
`Host` or `Origin`, so do not run `npm run dev` on a shared host. `npm test`, `npm run lint` and `npm run typecheck` run in `ui/`.

## Running

`dsc-config` with no arguments starts a local server, prints its URL and opens it in the
default browser. Ctrl+C stops it. If no browser opens, or the wrong one does, open the
printed URL yourself. `dsc-config --no-browser` only prints the URL.

`dsc-config generate -p <name>.dscprofile.yaml [-o values.yaml]` writes the values file of a saved
[profile](#profiles) without the GUI (stdout by default). It refuses a profile with an unanswered or malformed Target field, naming the file and the field,
because rendering needs a complete target. A profile with a `source` loads that values file from its own directory and
seeds its answers from it, exactly as reopening the profile in the GUI does. A changed file is still loaded with a
warning, and a missing or broken one gives a warning and renders the answers alone; as `-o`, a broken existing file is
refused rather than replaced. Answers the profile cleared but
whose keys sit in an edited generated run stay in the file; one stderr line names them (ADR 0051 § 8). It prints every
[finding](#printed-findings) to stderr and writes nothing on an error finding; a warning never blocks.

An existing `-o` file is the overrides layer the render is composed over, so its unknown and hand-edited keys stay
(ADR 0051); a symlink and any `.dscprofile.yaml` file, the profile itself included, are refused. A replaced file keeps its mode, and both are written atomically. Stdout gets the
same bytes a file does. After writing a file, `generate` repoints the profile's `source` at it, with the evidence of
the write, only when the file is the profile's source, or the profile has none and the file sits in its directory
(ADR 0051 § 6); stderr says which. An existing file a profile without a source adopts is read under its detected
root and seeds the answers it holds, as opening it would, so the next run gives the same bytes. Any existing file other
than the source is read under its own detected root too, since `source.root` describes the source only. Any other
output leaves the profile untouched, and stdout
never changes it. [Generating a values.yaml](#generating-a-valuesyaml) describes the file it writes.

`dsc-config generate -p <name>.dscprofile.yaml --output-dir <dir> [--overwrite]` writes the
[export bundle](#the-export-bundle) into the existing directory `<dir>`: the values file, the profile beside it and
`NEXT_STEPS.md`, after the same gate, all or nothing. Stdout gets one `created <path>` or `replaced <path>` line per
file. `--output-dir` excludes `-o`. `--overwrite` replaces a profile or `NEXT_STEPS.md` there that is not this
profile's, and never another values file. It is refused without `-p` and `--output-dir`.

`dsc-config generate --trial [--output-dir <dir>]` writes the three files of the
[local trial](#try-it-locally).

`dsc-config validate -p <name>.dscprofile.yaml [--chart-dir d]` runs all three layers over a profile as `generate`
does, without writing anything. `dsc-config validate -f values.yaml [--chart c] [--chart-version v] [--chart-dir d]`
checks a values file without a profile: L1 against the bundle's embedded chart schema and L3, a template render against
`--chart-dir` or `charts/<chart>` of the checkout. The rules (L2) need a profile. The chart comes from the file's header,
else from its top-level keys; the version from the header, else the newest shipped bundle. Exactly one of `-p` and `-f`
is required, a profile names its own chart, and an unknown `--chart` or `--chart-version` is a usage error. Findings
print to stdout as [below](#printed-findings), and only an error finding exits non-zero.

### Printed findings

`generate` and `validate` print each finding as one block: severity, layer, stage and field (labelled as in the wizard,
else its id), then the message, the consequence, the values key with its line in the composed file, the L3 template
with its line, and the guide to read. A line whose part is empty is left out.

```
error   [schema] Stage 3 Foundations › Base domain (answers.domain.base)
  <message>
  Consequence: <consequence>
  Key: <path> (line N)
  Template: <template>:<line>
  Read more: <doc>
```

## Security model

- The server listens on `127.0.0.1` with a random port and answers only for the hosts
  `127.0.0.1:<port>` and `localhost:<port>`.
- The printed URL holds a per-run token that stays valid until the process exits. Do not share
  it. Opening it sets a session cookie; state-changing requests also need the server's own
  `Origin`, and API calls whose `Sec-Fetch-Site` is not `same-origin` are refused.
- The token never goes on a command line. The browser is started with a single-use launch code
  that expires after 60 seconds. On a shared host another account could race for that code, so
  use `--no-browser` there and paste the printed URL into the browser.
- The Target stage reads kubeconfig files (`KUBECONFIG`, else `~/.kube/config`, or the path
  typed in) for context names only. It never connects to a cluster, never returns credentials
  or server URLs, and never stores the kubeconfig path; only the context name joins the answers.
  Every file read, typed or from `KUBECONFIG`, must be a regular file of at most 8 MiB, so a
  device or FIFO (e.g. `KUBECONFIG=<(...)`) is refused unread. A `KUBECONFIG` entry that does
  not exist is skipped; any other failure (permission denied, not a directory) is reported.
  When no default file exists, S1 says so and asks for a path.
  A relative typed path is resolved against the directory `dsc-config` was started in, and S1
  shows the absolute file it read.
- Stage 4 connects to the chosen context to scan it, read-only: every request is a `GET` (the transport refuses any
  other method), errors come back as fixed categories without server URLs or user names, and nothing is cached on disk
  ([Cluster detection](#cluster-detection)).
- Besides the scan, only two requests ever leave the machine, and only when the user presses their button on the Stage 3 *Data space*
  panel: *Check* (one GET to the TIR address) and *Import* (one GET of a data space's descriptor). Both live in
  `internal/server`, take the proxy from `HTTPS_PROXY`/`HTTP_PROXY`/`NO_PROXY`, time out after 10 s and never put the
  URL into an error. The import reads at most 64 KiB and follows up to 5 redirects, none that changes the scheme
  ([ADR 0032](../doc/adr/0032-config-tool-data-space-parameters.md#8-outbound-calls)). With no button pressed the tool
  works offline.

## Package layout

```
cmd/dsc-config/     the binary: GUI with no arguments, CLI subcommands otherwise
internal/server     front end: loopback HTTP API, WebSocket and the embedded UI
internal/cli        front end: cobra commands
internal/launcher   front end: browser tab, or the window under the wails tag
internal/version    core: build identity stamped through -ldflags
internal/model      core: question-model bundles per chart version
internal/profile    core: the answer set and its .dscprofile.yaml format (ADR 0025)
internal/atomicfile core: temp-file-and-rename writes that keep the file mode
internal/cluster    core: kube context names from kubeconfig files, and the read-only cluster scan (ADR 0038)
internal/detect     core: scan findings to Stage 4 mode suggestions, from the bundle's detect: (ADR 0038)
internal/prerequisites core: missing cluster-wide prerequisites and their install commands, never run (ADR 0039)
internal/ownership  core: who may bundle a cluster-wide operator, target collisions and free names (ADR 0041)
internal/render     core: answers to a values tree with provenance, fan-out and diff (ADR 0030)
internal/roundtrip  core: parse / classify / merge / write of a values.yaml, byte-preserving
internal/load       core: owned / recognized / unknown classification and the load report
internal/check      core: L2 rules of the bundle into warnings and blocking errors (ADR 0031)
internal/dataspace  core: data space descriptor parse and import preview, credential types for later stories (ADR 0032)
internal/advanced   core: a feature's keys flattened into typed Advanced rows, schema first, values.yaml below (ADR 0047)
internal/validate   core: coalesced values against the schema of the bundle's embedded chart copy (ADR 0047)
internal/overrides  core: the one overrides layer, its composition with the render, and schema findings (ADR 0047)
internal/helmrender core: L3, a client-only Helm v4 render of the chart plus the subchart-schema pass (ADR 0049)
internal/gate       core: runs L1, L2 and L3 independently and decides whether the result blocks (ADR 0049)
internal/trial      core: local trial descriptor, rendered outputs, production warnings, all-or-nothing write
model/<version>/    question-model bundles, embedded
trial/              local trial descriptor and k3s/ values copies, embedded (ADR 0026)
ui/                 React/TypeScript SPA, built into ui/dist and embedded
```

The core never imports `net/http` or a front-end package; `internal/layering_test.go` fails `go test`
when one does (directly; client-go pulls it in transitively).

## Round-trip

`internal/roundtrip` loads a `values.yaml` and writes it back byte for byte: comments, blank
lines, quoting, anchors, indentation, a BOM, CRLF and a missing final newline all stay. Edits are
byte patches over the source, and `Write` re-parses its own output and returns
`ErrPatchVerification` instead of a wrong file ([ADR 0023](../doc/adr/0023-config-tool-roundtrip-byte-patches.md)).
The only generated part is the header, `# Generated by dsc-config <version> for chart <version>
from <profile> — profile hash <hash>` plus one fixed line; a loaded header is kept as it is
until a new one is set. `Merge` deep-merges overrides; a map over a key inherited through `<<`
writes an explicit key holding the merged map. Refused: a stream with more than one document
(`ErrMultiDocument`), a path through an alias or onto a `<<` value (`ErrAliasPath`), and a value
whose text span cannot be determined safely (`ErrUnsupportedScalar`). A duplicated key resolves
to its last occurrence, as in Helm; the earlier ones stay untouched. The corpus test round-trips
every `k3s/*.yaml` and both charts' `values.yaml`, and edits each of their scalar leaves on its own.

## Loading a values.yaml

*Open an existing values.yaml* on S0 uploads the chosen file's bytes, never a path or decoded
text, to `POST /api/load?name=<basename>`. The body is capped at 8 MiB (413 above it), and a file
`roundtrip` refuses gives 422. `internal/load` classifies every leaf in this order
([ADR 0024](../doc/adr/0024-config-tool-load-classification.md)):

- **owned**: under a `# dsc-config:owned <id>[,<id>...]` marker. The marker sits in the head
  comment of a mapping key and owns that key's subtree and the following siblings, until a blank
  line between siblings, the next sibling with its own head comment, or the end of the mapping.
  Markers count only in a file that carries the generated header.
- **recognized**: a scalar whose path matches a `recognize:` rule of the bundle (see
  [Chart versions](#chart-versions)) and whose derived value is the answer's value.
- **unknown**: everything else, including a matching leaf whose value differs from the answer
  (`differs from <answer> = <value>`): it was pinned by hand and is never overwritten.

The chart's values may sit under a wrapper key, e.g. `dsc:` when Argo CD or an umbrella chart
packages this chart as a dependency. Rule paths are relative to that *root*: the load picks the
mapping, at most three keys deep, whose chart top-level keys (`topLevelKeys` in the bundle)
outnumber its other keys by the widest margin, and `?root=<path>` overrides it (`?root=` is the whole file).
Review names the root and re-reads the file under another candidate; keys outside the root are
unknown. A re-read only swaps the report (stage, answers and the chosen context stay). It is applied
even when the user has left Review meanwhile, as the server's slot follows it too; it is dropped
only when another file was opened or the configuration started over. One re-read runs at a time:
the picker stays disabled until it answers, even across leaving and returning to Review.

Owned leaves back-derive answers too, and before the others, so an owned value always wins.
Pairs `roundtrip` cannot address (a shadowed duplicate key, an alias or complex key) are listed
once each as *skipped*. Recognizing a new key is a bundle change: the epic that adds
a question appends its rule to `model/<version>/bundle.yaml`, without code.

**Chart detection** ([ADR 0048](../doc/adr/0048-config-tool-operator-role.md)). The header names no chart, but a bundle
version names exactly one (`model.Versions` refuses two charts sharing a version). The load picks, in this order:

1. the bundle of the header's chart version, of whichever chart;
2. otherwise the Latest bundle of the chart `load.DetectChart` names: the chart whose `topLevelKeys`, counting only
   keys no other chart declares (`consent-facade` is in both), the best root candidate holds most of, by a lead of at
   least `minChartLead`;
3. otherwise `DefaultChart` (`data-space-connector`), with the note *no chart's own top-level keys prevail in the file*.

The report says why. `POST /api/load` returns the detected chart and version, and the UI makes that chart the target:
loading a trust-anchor file sets target `trust-anchor` and offers only Operator. `dsc-config generate` takes chart and
version from the profile.

The UI lands on Review with the report: counts, derived answers, and each entry with its file
line. Back-derived answers show read-only on their stage's placeholder; only `target.chartVersion`
becomes an answer. Expert / Overrides lists the unknown and skipped entries. The server keeps the
latest load in memory as the overrides layer, and a saved [profile](#profiles) references it; the
load itself writes nothing to disk.

Derived answers of stage `foundations` (today the TIR address, recognized at the verifier's `tirAddress`) are
seeded into the profile as given answers (`load.SeedAnswers`, ADR 0032 Decision 7): the UI copies them from the report
on load, and `POST /api/profile/open` seeds the profile it returns. An answer the profile already holds always wins.
The value then lives in the saved `.dscprofile.yaml`, so the CLI sees it too. A profile saved by an earlier build lacks
it, and a CLI `generate` on it stops at the TIR rule (see [Rules and findings](#rules-and-findings)) until the profile
is opened and saved once in the GUI.

A seeded value that equals its derived default pins nothing, so it is not seeded. That covers every foundation whose
default has refs: a [pinned host](#foundations-stage-3) such as `host.til` = `til.<domain>`, and an
[inherited question](#inherited-fields) ([ADR 0033](../doc/adr/0033-config-tool-pinned-hosts.md),
[ADR 0045](../doc/adr/0045-config-tool-inherited-fields.md#6-loading-does-not-pin-a-value-equal-to-the-inherited-one)).
So a loaded file follows a later change of `domain.base`, and only a host that differs from its default stays pinned.
`render.DerivedAnswers` alone decides this. It judges only the answers the seed adds, against the merged answers, so
a saved override always survives open. `POST /api/load` marks those report answers `derived: true`, judged against
the file's own answers, and the UI skips them on a fresh load only. A root-change re-read seeds every answer not given
yet. `POST /api/profile/open` drops them after seeding, judged against the opened profile, so `target.*` and `infra.*`
sources resolve.

## Profiles

A `.dscprofile.yaml` is the tool's whole state: the answers, the open questions and a reference to
the values file the overrides came from ([ADR 0025](../doc/adr/0025-config-tool-profile.md)).
`internal/profile` encodes it from Go structs, unlike a `values.yaml`, which goes through
`internal/roundtrip`. The output is deterministic: fixed key order, `open` sorted, 2-space indent,
no timestamp and no tool version, so saving twice without a change gives the same bytes. Comments
added by hand are not kept. Decoding is strict: an unknown key, a second document or a `format`
other than 1 is refused.

```yaml
# dsc-config profile: the answer set values.yaml is rendered from. It never holds a secret value.
format: 1
model:              # the question-model bundle it was built with
  chart: data-space-connector
  version: 10.16.0
  revision: 2
catalogue:          # the bundle the roles came from; set by the server, only when it is not `model`
target:
  type: cluster
  context: kind-dsc
  namespace: provider
  createNamespace: true
  releaseName: provider
  chart: data-space-connector
  chartVersion: 10.16.0
  environment: production
  sharedCluster: true # another connector or Trust Anchor runs here (see Cluster-wide ownership); omitted when false
role: provider      # see Roles
features:           # excerpt: every offered or turned-on feature; source is preset, loaded, user or dependency
  data.scorpio:
    enabled: true
    source: preset
answers:            # ids the bundle declares under foundations:, values checked against their type
  domain.base: acme.example.org
infrastructure:     # Stage 4: the chosen mode and its answers per dependency (see Infrastructure)
  certManager:
    mode: cluster
    answers:
      issuer: letsencrypt-prod
  postgres:
    mode: cluster
    source: refused # chosen by the tool (detected or refused); any edit drops it
open:               # fields left open on purpose
  - field: target.context
source:             # the loaded values file: metadata only, never its content
  file: values.yaml
  root: dsc
  sha256: <hex>
  written:          # table elements of the file the tool wrote (ADR 0046): hashes only
    - {list: routes, key: <element key>, sha256: <hex>}
  generated:        # marker runs generate laid (see Generating a values.yaml): hashes only
    - {path: <marker key path>, sha256: <hex>}
secrets: {}         # Epic 8; any entry is refused until then
```

The profile never copies the overrides, because a loaded `values.yaml` may hold plaintext passwords
in keys the tool does not own ([SECRETS.md](../doc/config-tool/SECRETS.md) rule 1). It records only
`source`: the file's base name, the root it was read under, and its SHA-256. **Keep the profile next
to its values file.** Opening a profile reads `<profile dir>/<source.file>` under the recorded
root and restores the overrides layer. A changed file is restored with a note. A missing or
unreadable one is reported on Review, and saving again drops the reference to it. `source.file`
must be a plain base name, so a shared profile cannot make the tool read outside its own directory.
*Generate* writes the profile beside its values in the [export bundle](#the-export-bundle), byte for byte what Save
writes for the same state.

**Save** (rail button, *Save profile* on Review, ⌘S / Ctrl+S) replaces the configuration's own
profile in place, without a prompt, once it has one (opened or saved before). Otherwise it asks for a
path, by default `<dir>/<releaseName or connector>.dscprofile.yaml` in the directory of the latest
recent profile, else the home directory (`defaultName` and `defaultDir` of
`GET /api/profile/recent?releaseName=`). `PUT /api/profile` takes `path`, `overwrite`, `profile`
and the `sourceSha256` of the load report the UI holds:

- Only an absolute path ending in `.dscprofile.yaml` is accepted. Without `overwrite` an existing
  file gives 409, and the dialog asks to confirm *Replace*. The write is atomic (temp file and
  rename, file mode kept; new files are 0644).
- `source` is attached only when `sourceSha256` equals the server's current load. *New
  configuration* drops it, and a hash of another load gives 422.
- The save compares the file next to the target path with the loaded one, and a note says
  when reopening will not find it. The save still goes through, so the file can be copied later.
- A half-finished configuration saves as typed: format errors stay stage errors. Only structural
  errors give 422: `format`, `model`, unknown `target.type` / `target.environment` values,
  unknown `open` ids, `source`, `role`, `features`, `catalogue`, `answers` and `secrets`.

**Open** is the *Open profile* card on S0, a path field, or a click in the *Recent* list. Both use
`POST /api/profile/open` with the same path rule (404 when the file is missing) and land on Review
with the profile's notes. A bundle whose `chart@version` is not shipped, or whose `revision` is
newer than the shipped one, is refused (migration is [US-9.3](../doc/config-tool/USER_STORIES.md#epic-9--changing-a-configuration-later)).
An older revision opens with a note.

**Recent** (`GET /api/profile/recent`) lives in `os.UserConfigDir()/dsc-config/recent.yaml`
(directory 0700, file 0600), or under `$DSC_CONFIG_HOME` when that is set. It holds absolute
paths with name, chart version and save time, newest first, deduplicated by path, at most 10, and
drops entries whose file is gone. Browser storage is not used, because the port, and with it the
origin, changes on every run. A failing list never fails a save or an open: it comes back as a
note, and S0 shows it below the list.

**Open questions.** *Ask later* next to a Target field marks it open; the value stays as
provisional, and unmarking keeps it too. A field is open when it is unanswered or marked, and
it is counted once. The stage rail marks each stage that has one, the footer shows the total, and
Review lists every open question with a link to its field. A marked empty field is open, not an error.
A configuration without a role has one open question on Role.

## Roles

Stage 2 offers five presets ([ADR 0027](../doc/adr/0027-config-tool-role-presets.md)): **Consumer**,
**Provider** and **Consumer + Provider** deploy `data-space-connector`, **Operator** deploys `trust-anchor`, and
**Custom** deploys `data-space-connector` with nothing recommended. A role rates each catalogue feature:
`required` (on, a component the role guide's matrix marks *Required*), `recommended` (on), `available` (off) or
`not-offered` (off, left out of the profile unless the user or a loaded file turns it on, see
[Features](#features-stage-5)). `required` behaves like `recommended` everywhere (`Offer.Recommends()`); only the
badge differs. A role offers only features of its own chart, so Custom does
not offer the trust-anchor features. A catalogue feature of another chart counts as the role's own when the role
chart's Latest bundle declares a body for it: that is how Operator offers `obs.metrics`.
Each card shows a floor of memory and CPU from [Sizing](../doc/deployment-integration/roles/PREREQUISITES.md#sizing),
and the chart version it was measured with. Custom has none, because its footprint depends on the selection.

The presets are data in `model/<version>/bundle.yaml`: `features:` is the catalogue, `roles:` the presets and
`roleMatrix:` maps the components of the matrix in [Deployment by Role](../doc/deployment-integration/roles/README.md)
to feature ids. That matrix is authoritative, and `internal/model/rolematrix_test.go` fails when the bundle disagrees
with it. Changing the matrix therefore means changing the bundle and bumping its `revision`. A feature's `keys` are
`roundtrip` paths, and each names its node with the whole subtree (`keycloak`, not `keycloak.*`). A segment with `*`
is refused. Features may share a key. The trust-anchor bundle declares no roles, so its catalogue comes from the
latest `data-space-connector` release bundle that declares them.

**Per-chart feature bodies** ([ADR 0048](../doc/adr/0048-config-tool-operator-role.md)). The catalogue keeps a
feature's id, title, summary, group, chart, docs, consequence and offers. Its *body* (`keys`, `renders`, `questions`,
`secrets`, `requires`, `conflicts`, `needs`, `suggests`) lives in the bundle of the chart it configures. A bundle
without `roles:` may declare only bodies, each naming a catalogue id. `model.RoleCatalogue(bundles, chart, version)`
returns the catalogue with every body the target's bundle declares merged in (`model.MergeBodies`), and every consumer
(render, rules, requirements, Advanced, Stage 6, the server and the CLI) reads that merged view, so no path reads the
connector's catalogue for a trust-anchor target. Bodies are checked against their own chart's keys.

`GET /api/roles?chart=&version=` lists the roles, the features (`id`, `title`, `summary`, `group`, `consequence`,
`chart`, `keys`, `renders`, `needs`, `docs` and `questions`, the number of its Stage 6 questions) and `groups`, the
group ids in display order, for a target. `POST /api/preset` takes `profile`,
`role` and `sourceSha256`, and returns the profile with the preset applied:

- **Operator switches the chart** to `trust-anchor` and clears `chartVersion`. A notice names the chart and version
  that were dropped, and Target asks for the version again instead of preselecting the latest. Picking another role
  switches back the same way. A switch is refused (422) while a values file is loaded, because the load was classified
  against the current chart. Start a new configuration instead. Changing the chart on Target clears the role.
- **Toggles from a loaded values file win over the preset.** A feature the file switches keeps the file's value as
  `source: loaded`, whatever the preset says, also when the role does not offer it. A file that enables a feature of
  another chart is refused (422), naming the features. The server reads the toggles from its own load, never from the
  request.
- **User toggles win over both** and survive a role switch within the chart. A chart switch drops them, and the
  notice names them (`chartSwitch.droppedChoices`).
- **The preset settles over `requires` and `conflicts`** ([ADR 0043](../doc/adr/0043-config-tool-feature-resolution.md)).
  User entries and every loaded toggle, also an unrecorded not-offered `false`, are fixed and never moved; what the
  settle moves is recorded as `source: dependency`. A `dependency` entry that differs from the loaded file's value is
  a confirmed override from Stage 5 and is kept and fixed across the re-apply; every other one is re-derived. A
  contradiction between fixed entries stays as recorded and is the error `feature-unsatisfied`.
- **Answers survive a role change within the chart**, also those of a feature that goes off. A chart switch keeps
  the target fields except chart and version, every open-question mark, and the answers a `recognize:` rule of the
  old bundle places in Target or Foundations (by a `recognize:` rule or its `foundations:`) that the new bundle also
  declares in `foundations:` (ADR 0030 §9); a dropped answer loses its open-question mark too. `chartSwitch.carriedAnswers` and `chartSwitch.droppedAnswers` list the
  answer ids it kept and dropped, sorted.
- **`change` summarises a role change** when the request profile already has a role (null on the first pick):
  `enabled` and `disabled` list the features whose effective state flips, and `kept` lists the user, loaded and
  dependency toggles that keep it, each with its `source`. `resolved` lists the settle's changes
  (`{feature, on, because, relation}`), which the summary words as *X turned on because Y needs it*. It holds ids only, in catalogue order. The effective state is the
  one Stage 5 shows: the recorded state, else the role's preset value. The call writes no server state, so the UI
  sends it again as the preview of a change ([ADR 0029](../doc/adr/0029-config-tool-role-change.md)).

Changing the role of a configuration that already has one asks first. The dialog shows the summary under *Turns
on*, *Turns off* and *Kept as they are* (with "you set it" or "from your values.yaml"), and for a chart switch
under *Carried over* and *Dropped*. Focus starts on *Keep <role>*, and Escape keeps the old role. The first pick
applies at once. Review lists every role change of the session as *Role changed from X to Y*, and its *summary*
button reopens the same summary, read-only. The record is session state, not part of the profile: starting over
(new, open, load, trial) clears it, and a reopened profile shows none. Titles on Review come from the catalogue of the
current target and fall back to the id for a role or feature that catalogue does not list.

The profile records `role`, `features` (each offered or turned-on feature with `enabled` and `source`) and, when the roles came
from another bundle than `model`, `catalogue`. The server sets `catalogue` on save, as it does `model`, and opening
applies the same revision rules to it.

## Foundations (Stage 3)

Stage 3 asks the cross-cutting answers of the target's bundle once ([ADR 0030](../doc/adr/0030-config-tool-foundations-render.md)).
A foundation's `group` picks its panel. *Organization* holds the display name and the DID, *Data space* the data
space's parameters (below), *Network* `domain.base` and the hosts derived from it, with a link to the resolve-inside-the-cluster prerequisite,
*Platform* the resource profile and *Egress* the forward proxy and the private CA (both below).
Each field has its doc link, *Ask later* (an `answers.<id>` open question on Review) and a *used by N values in M
components* button that lists its targets. Every answer change renders the profile through `POST /api/render`
(debounced). The render on entering the stage is the baseline, and the screen shows the grouped diff of each later
edit, with a hand-edited leaf of the loaded file flagged *pinned, not updated* next to its kept and would-be value.

A host derives as `<component>.<base>`, and `host.did` (the DID document host) as the base itself. Every host can be
overridden ([ADR 0033](../doc/adr/0033-config-tool-pinned-hosts.md)). *Edit* opens the input, and a text that differs
from the derived value pins the host: it becomes a given answer in the profile, shows a `pinned` badge and keeps its
value when the base domain changes. *Reset to derived* drops the answer and shows the derived value again. Pinning
needs no profile field, so it survives save and open. After a base change the diff lists the *Re-derived* answers
(`before → after`) and the answers that are *pinned, not updated* (the kept value and what it would have become).
Review lists every pin, each with its value, what it would take if derived, links to its sources and *Reset* (see
[Inherited fields](#inherited-fields)). The diff and Review name each answer by the label and stage the server
sends, so a Stage 6 field moved by a base change reads *Stage 6 · Status list server domain*. A host whose `features` are off is hidden, unless it is pinned or a finding names it.
There is no path-prefix scheme: every host is a sub-domain of the base domain. Pinning `host.verifier` or `host.did`
moves the ingress host and the URLs, but not the TLS certificate and its key, which stay with US-8.11.

The DID is two answers. `did.method` is a radio group (`did:web` or `did:key`), each option with its note. `did.value`
shows `did:web:<DID document host>` as *derived* with *Edit* while the method is `did:web`; *Edit* opens the input but the DID
stays derived until its text differs from the derived one, and an edited value gets *Reset to derived*. Under `did:key` there is no default and the DID is asked for. A DID must start with `<method>:`, so switching
the method drops a hand-set DID of the other method. The DID reaches the verifier, contract-management, the Keycloak
issuer and the `fdsc-edc.common` participant, issuer, STS client and holder ids; [FEATURE_MODEL.md](../doc/config-tool/FEATURE_MODEL.md#cross-cutting-values)
lists the DID keys left to other stories.

The *Data space* panel holds three answers ([ADR 0032](../doc/adr/0032-config-tool-data-space-parameters.md)):

- `dataspace.tirAddress` (type `url`): the Trust Anchor's TIR. It is the only one that renders, to the verifier's
  `decentralizedIam.vcAuthentication.vcverifier.deployment.verifier.tirAddress`. *Check* sends one GET to it and shows
  *reachable (HTTP n)* or *unreachable: reason*. The result is session state, shown on Review as information that never
  blocks; it is not saved in the profile.
- `dataspace.credentialTypes` (type `credentialTypes`): an ordered list of `{type, description?}` rows with unique
  types, which can be added, moved and removed.
- `dataspace.autoRegistration` (type `bool`): whether the data space registers participants at its Trust Anchor.

Chart 10.16.0 has no key for auto-registration, and its credential-type key sits in the verifier's service
registration list, which the protected services table owns ([Protected services](#protected-services)). So these
two stay answers that write no key; the table's credential rules read the types. Later stories read them through
`dataspace.CredentialTypes` and `dataspace.AutoRegistration`.

*Import from* takes a data space's address (or its `/.well-known/data-space-configuration` URL) and, on *Import*, has
`POST /api/dataspace/import` fetch the descriptor and preview it against the profile. The preview lists each value
that differs from the current answer, each value the answer's type refuses (*Not imported*), the chart's own published
keys (`supported_models`, `supported_protocols`, `authentication_protocols`) and every other key as *Not used*.
Nothing changes until *Apply*. The tool reads three optional top-level keys:

| Descriptor key | Answer | Shape |
|---|---|---|
| `tir_address` | `dataspace.tirAddress` | a URL |
| `credential_types` | `dataspace.credentialTypes` | a list whose elements are a string or `{type, description?}` |
| `participant_registration` | `dataspace.autoRegistration` | `automatic` or `manual` |

No publisher emits these keys yet, the chart's own `dsconfig-cm.yaml` included. A real data space therefore yields an
empty preview today, which says so and asks for the values by hand. `POST /api/dataspace/check` takes `{url}` and
returns `{status, httpStatus?, error?}`; the import takes `{url, profile}` and returns `{url, preview}`, with 502 when
the fetch or the parse fails.

The *Platform* panel asks `resources.profile` (`development`, `production` or `custom`; [ADR 0034](../doc/adr/0034-config-tool-resource-profile.md)).
It derives from Stage 1's environment and stays pending while no environment is chosen. Picking another profile pins it,
and *Reset to derived* follows the environment again. Below the choice, a table shows the requests and limits the
resolved profile sets on Keycloak, Scorpio, the TMForum API, the Trusted Issuers List and contract-management, with
the chart version the figures were measured on and a link to the [sizing guidance](../doc/deployment-integration/roles/PREREQUISITES.md#sizing).
`custom` sets nothing, so the chart's defaults stay in force.

The *Egress* panel declares the forward proxy and the private CA once ([ADR 0035](../doc/adr/0035-config-tool-proxy-and-private-ca.md)).
Each component gets them through its own mechanism: the verifier, Keycloak, the marketplace logic proxy, the
vc-operator and APISIX. Contract Management gets the private CA too, but no proxy.

- `proxy.https` switches the proxy group. While it is empty, `proxy.http` and `proxy.no` do not derive and no proxy
  value renders. `proxy.http` follows `proxy.https`. `proxy.no` derives as soon as Stage 1 names the release and the
  namespace. It is one string that the Go, Keycloak, `proxy-from-env` and lua-resty-http matchers all read: loopback,
  `svc`, `cluster.local`, `<namespace>.svc` and the bare in-cluster service names of the bundle's `noProxyServices`
  table. It stays editable. CIDRs help only the verifier and the vc-operator, so the field asks for the pod and
  service CIDRs. Nothing renders while `proxy.no` is unresolved, so a proxy never goes out without it.
- `ca.privateSecret` names one Secret in the release namespace whose key `ca.crt` holds the PEM bundle. The tool never
  reads it. APISIX then trusts only that file and verifies every route's OpenID provider (`ssl_verify: true`), so a
  route that calls a publicly signed provider needs the public roots appended to `ca.crt`.

Below the fields, a table previews what each component gets: *set* for the proxy, *trusts ca.crt* for the CA, or why a
proxy element or CA mechanism is withheld and which loaded element occupies its path. The CA shows *not in effect*
while the loaded file overrides a value it needs, such as a route's `ssl_verify: false`. Notes then cover what the values cannot reach:
APISIX without an openid-connect route (the per-route values appear once the services table or the loaded file has one), the
marketplace's VC login, which always uses the HTTPS proxy, and the vc-operator's Kubernetes API calls while `proxy.no`
holds no CIDR. Keycloak shows *ignored* while the loaded file sets `keycloak.proxy.spiProxyMappings`. *Create before
installing* lists the Secrets the values reference. No option disables TLS verification, and
`internal/model/insecure_test.go` keeps it that way.

### The `foundations:` section

A bundle's `foundations:` list declares the answers and every chart key they reach; there is no Go code per key.
Each entry has a dotted `id` (the key in the profile's `answers`), `stage`, an optional `group` (`organization`, `dataspace`,
`platform`, `egress` or `network`, the default), `type` (`string`, `hostname`, `domain`, `did` or `url`, each checked by one pattern, `choice`
from its `options`, `bool`, or `credentialTypes`, a list of `{type, description?}`), `label`, `help`, an optional repo-relative `doc` path, an optional `default`, `defaultWhen`
(`{id, equals}`: the default applies only while that answer resolves to `equals`; `{id, set: true}`: while it resolves at all), `prefix` (a template the answer must
start with), an optional `features` list (display only: Stage 3 hides the answer while any listed feature is off; render
is not gated) and `targets`. A `default` is a template over other answers, so `host.keycloak` (`"keycloak.{{ .domain.base }}"`)
exists only while `domain.base` is answered. A default may also read the reserved ref `target.environment`, Stage 1's
environment, which is never an answer and which no target may read. Templates hold only text and `{{ .id }}` actions. A target writes one
value with one of four functions; only `copy` writes a `bool` or a list:

```yaml
- {path: 'keycloak.realm.frontendUrl', fn: tpl, args: ["https://{{ .host.keycloak }}"]}   # render one template
- {path: 'keycloak.ingress.hosts[0].host', fn: copy, args: ["{{ .host.keycloak }}"]}     # the answer, type kept
- path: 'decentralizedIam.odrlAuthorization.apisix.ingress.annotations."cert-manager.io/alt-names"'
  fn: join                                                                               # render each, join with sep
  sep: ","
  args: ["{{ .host.dataService }}", "{{ .host.tmfApi }}"]
- {path: 'keycloak.ingress.hosts[0].paths[0].pathType', fn: const, args: [Prefix]}       # verbatim, only in a list
```

Paths use the round-trip syntax with list indices; quote one in a flow mapping. Helm replaces a list instead of
merging it, so a path indexes into a list only when the targets own it whole: elements `0..n-1` and every key of
each, with `const` for the keys no answer derives. An owned list is emitted all or nothing. A bundle with an unknown
function, a reference to an undeclared id, a cycle among defaults, a path outside `topLevelKeys`, a list index gap
or two targets on one path (except the table's `Only` targets, below) fails to load. A profile's `answers` accepts exactly the declared ids, and `open` accepts
`answers.<id>` for them. `internal/render/provider_test.go` measures the targets against `k3s/provider.yaml`: every
leaf that carries the domain is a target or a row of an exclusion table naming the story that owns it.

Lists that other stories also fill take keyed elements instead ([ADR 0035](../doc/adr/0035-config-tool-proxy-and-private-ca.md)):
`{path, element: {key, value}}` writes the one element whose `name` is `key`, into a list declared in the top-level
`lists:` table with its key field, the fields that must stay `unique` (`mountPath`) and the chart's `base` elements.
The render keeps the loaded elements, replaces the owned ones in place and appends the missing ones; without a loaded
list it writes the base first. Targets that only work together share a `mechanism`, which is withheld whole when one
of its elements would collide with a foreign one. `each: <list>` with `within: <mapping>` writes a key into every
element that has the mapping (APISIX `proxy_opts` and `ssl_verify` per route) and never creates one. `requires: [ids]`
renders a target only while those answers resolve. Defaults may read the reserved refs `target.release` and
`target.namespace`, and the template function `fullname <release> <chart>` follows Helm's fullname rule.

A bundle's `resources:` table sizes components per option of the choice foundation it names (`answer`). It lists the
sized `components` (`id`, `label`, `path` of the `resources` block, `enabledKeys` with their chart defaults, optional
`chartMemoryLimit`), the `unsized` JVM workloads only the `memoryLimit` rule reads (whose path may hold one `*` over a
map's keys, with `fallbackPaths`), `measuredOn`, `doc` and `profiles`: one row per option, `requests` and `limits`
(`cpu`, `memory`) per component. An option without a row (`custom`) sizes nothing. A Go test walks every table path
through `values.schema.json`.

### The render

`render.Render` turns the answers into a `Tree` of scalar leaves sorted by path, each with its provenance: the
foundation, the answers it used, the function and the target's index. A target that references an unanswered id writes
nothing. With a loaded file, a target path that the load classified as unknown or skipped (a hand edit) is
`pinned`: the leaf keeps the loaded value (`kept`), and `rendered` holds what the render would have written. When the
loaded node is not a scalar, there is no kept value and `Nested()` leaves the path to the overrides layer. Owned and
recognized leaves are re-rendered. The JSON of a tree is byte-identical across runs.

The model compiles the `resources:` table into `const` targets of its answer, one per profile, component and leaf,
each with `Only: <option>` and the answer as its ref. The render writes such a target only while the resolved answer
equals its `Only`, so one path may carry one target per option, and `render.Targets` lists each path once
(`resources.profile`: 20 values in 5 components). A loaded `resources` block is not back-derived; it stays unknown and
is pinned.

`GET /api/foundations?chart=&version=` lists the foundations with label, help, doc, type, group, options, default,
`defaultWhen`, prefix, `features` (empty when ungated), stage and their
fan-out (`targets`, `count`, sorted `components`), transitive through derived hosts, and `resources` (the table's
`answer`, `measuredOn`, `doc`, sized components and profiles, without `unsized`; `null` without a table). `POST /api/render` takes
`{profile, sourceSha256, scan, reconfigure}` (`scan` and `reconfigure` optional; see
[Cluster-wide ownership](#cluster-wide-ownership); 422 with field errors when the profile does not validate, or when the sha is not the
loaded file's), renders it with the load the sha names as the overrides layer (none when it is empty, as on save) and
returns `{tree, diff, derived, pins, findings, secrets}`. `tree.withheld` lists the mechanisms that did not
render, and `secrets` (`{namespace, name, keys, purpose}`, from `requirements.Secrets`) the Secrets the values reference; rows that name the same Secret merge their keys into one entry, which keeps the first row's purpose. `derived` (`render.DerivedDiff`) lists the answers whose default
derives from other answers and whose value moved since the previous render: `rederived` (`{id, before, after}`, not
given) and `pinned` (`{id, kept, before, after}`, given, so kept), each with its `label` and `stage`. Its baseline is
dropped on a load, a profile open, a source change and a model change, which return empty lists. `pins`
(`render.Pins`, ADR 0045) lists the answer pins in `FoundationOrder` and then the leaf pins in tree order, each
`{kind: answer|leaf, id|path, value, inherited, sources, foundation, label, stage}`, with every source as
`{id, label, stage}`. An answer pin is a given answer of a foundation whose default reads other answers (`infra.*`
excluded); `sources` holds those refs, reserved ones and condition ids included, so an answered `resources.profile`
is a pin of `target.environment`. A leaf pin's `sources` are the answers its target reads. `derived` and the answer
pins skip a foundation the render silences (every one of its targets dropped by a feature gate); its answer stays
given. The diff groups `added`, `changed`, `removed` and `pinned` entries by foundation, against the
previous render of the same source. A load, a profile open or a render of another source resets that baseline. A
pinned leaf is reported only when its rendered value changes (ADR 0030 §7-8).

### Rules and findings

A bundle's `rules:` are L2 checks across answers ([ADR 0031](../doc/adr/0031-config-tool-l2-rules.md)). Each rule has
an `id`, a `severity` (`warning` or `error`), the `stage` and open `field` it points at, `when` conditions
(`{field, equals}`, all must hold, read on the resolved answers so a derived default counts), a `message` (what to
change), a `consequence` (fixed text, what breaks) and a `doc` path. `stage`, `field`, `consequence` and `doc` are
required on every kind ([ADR 0050](../doc/adr/0050-config-tool-actionable-findings.md)). A kind that computes the field
per finding declares the family as a prefix pattern ending in `*` (such as `answers.host.*`), and the loader refuses a
pattern that does not cover every field the kind can emit. Core package `internal/check` evaluates the rules into
findings. Stage 3 shows a finding under its field, Review lists it with a link back, and `generate` prints it. A warning
never blocks; only an error stops `generate`.

A `when` may also address a feature as `features.<feature id>` with `equals: "on"` or `"off"`, and may use
`unset: true` instead of `equals`, which holds while the resolved answer, given or derived, is absent. Each condition
has exactly one of `equals` and `unset` (ADR 0032 Decision 6).

Two more rule kinds, each used instead of `when` with a `field` pattern ([ADR 0033](../doc/adr/0033-config-tool-pinned-hosts.md)).
`distinct: {prefix}` is an error per pair of foundations under the prefix that resolve to the same host (ignoring case
and a trailing dot); its `message` may use only `{{ .first }}`, `{{ .second }}` (the labels) and `{{ .host }}`.
`didWebHost: {did, host}` fires when a `did:web` DID's host (percent-decoded, without port, before the document path)
is not the resolved host foundation. Neither reads `features`, because every host renders whatever the role. Their
findings point at one field and name the other in `related`, so Stage 3 and Review link both.

`memoryLimit: {components}` ([ADR 0034](../doc/adr/0034-config-tool-resource-profile.md#6-rule-kind-memorylimit)) keeps
`field` and `when` as its precondition and yields one finding naming every listed table component that deploys (each
of its `enabledKeys` true in the render, else the loaded file, else the chart default) and ends up without a memory
limit (none rendered, loaded or at a fallback path, and no `chartMemoryLimit`, which a loaded `null` drops). Its
`message` may use only `{{ .components }}`. Once a role is chosen, [features render their switches](#the-catalogue-in-the-bundle),
so the component of a feature that is off is not named; with no role the chart defaults decide
([ADR 0042](../doc/adr/0042-config-tool-feature-catalogue.md#5-deployment-follows-the-switches)). `check.Evaluate` takes the loaded overrides as `render.Options`.

`caCoverage`, `noProxyCoverage` and `valueSet` ([ADR 0035](../doc/adr/0035-config-tool-proxy-and-private-ca.md#10-l2-rules-and-the-no-insecure-guard))
check the egress fan-out against the final values. The 10.16.0 bundle's rules include the following; the Stage 4 rules
are listed under [Infrastructure](#infrastructure-stage-4) and [Cluster-wide ownership](#cluster-wide-ownership):

- `did-key-in-production` warns when the environment is `production` and the DID method is `did:key`;
- `tir-address-for-verification` is an error on `answers.dataspace.tirAddress` while the feature
  `access.verification` is on and no TIR address is set, because the verifier cannot check issuers without it;
- `host-collision` (`distinct: {prefix: host.}`) is an error when two hosts resolve to the same name, because the
  chart routes by host. It points at the pinned host when exactly one of the pair is pinned, else at the later one;
- `did-web-host` (`didWebHost: {did: did.value, host: host.did}`) is an error on `answers.did.value` when a `did:web`
  DID does not resolve on the DID document host;
- `java-memory-limit` (`memoryLimit`) warns on `answers.resources.profile` while the environment is `production` and a
  deployed Java component, sized by the table or not, has no memory limit. The trust-anchor bundle has the same rule
  over the TIL and both consent components;
- `ca-coverage` (`caCoverage`) is an error while `ca.privateSecret` is set and a deployed component's CA mechanism is
  not in effect in the final values, or an APISIX route keeps `ssl_verify: false`. A withheld mechanism is a
  warning;
- `no-proxy-coverage` (`noProxyCoverage`) warns when `proxy.no` does not bypass an in-cluster service, for example one
  the loaded file renames;
- `keycloak-proxy-mappings` (`valueSet`) warns while the loaded file sets `keycloak.proxy.spiProxyMappings`, which makes
  Keycloak ignore the proxy settings.

`valueSet: {path, unless}` fires while the final values hold a non-empty value other than `false` at `path` and, when
`unless` is given, do not set `true` at `unless`.

`clusterWideOwner: {}` and `clusterWideOwnerUnverified: {}`
([ADR 0041](../doc/adr/0041-config-tool-cluster-wide-ownership.md)) take `field: infrastructure.*` and no `when`; stage `infrastructure`,
severity fixed to `error` and `warning`; one finding per refused cluster-wide dependency whose effective mode is
`bundled`, on `infrastructure.<dep>`; the message may use `{{ .dependency }}`, `{{ .reasons }}`, `{{ .releases }}`.
`releaseCollision: {}` takes `field: target.*` (a finding is on `target.namespace` for a namespace collision, else on
`target.releaseName`), no `when`, stage `target`; the message
may use `{{ .release }}`, `{{ .namespace }}`, `{{ .chart }}`, `{{ .collision }}`.

`needs: {reason}` and `featureConsistency: {conflictMessage}` ([ADR 0043](../doc/adr/0043-config-tool-feature-resolution.md#7-rule-kinds-needs-and-featureconsistency))
take a `field` pattern (`infrastructure.*`, `features.*`) and no `when`. `needs` yields one finding per feature and dependency from `check.Unmet`, on
`infrastructure.<dep>` with the dependency's `doc`, so the link lands on Stage 4; its message may use
`{{ .feature }}` and `{{ .dependency }}` (titles). Reason `off`: the feature is on and the dependency has no chosen
mode, no `chartDefault` and no `impliedBy` in force; a loaded owner switch does not count. Reason `excluded`: a
recorded `user`, `loaded` or `dependency` entry turned the feature on and a chosen mode excludes it; a `preset` entry
does not count. `featureConsistency` settles the full effective state with every catalogue feature fixed and yields
one finding per pair left unresolved: `message` for a `requires` (`{{ .feature }}`, `{{ .other }}`),
`conflictMessage` for a conflict. The 10.16.0 bundle has `feature-needs-dependency` (`off`, error),
`feature-dependency-excluded` (`excluded`, warning) and `feature-unsatisfied` (error, stage `features`). The first
replaces `mongo-for-local-marketplace`.

### Validating before generating

Core package `internal/gate` runs three layers independently ([ADR 0049](../doc/adr/0049-config-tool-layered-validation.md)):
L1 the schema (`internal/validate`, plus a `subchart-schema` pass per enabled subchart), L2 the rules above, and L3 a
`helm template` through the Helm v4 SDK (`internal/helmrender`, client-only, never a `helm` binary, never a download).
Every finding carries a `layer` (`schema`, `rules`, `render`), and an L3 finding carries its `template` and `line`.
When the failing action reads `.Values`, its `path` is that values path (under the alias of the subchart whose template
is rendered, since a helper reads its caller's values), and the finding
points at whoever wrote the longest prefix of it present in the composed values: the answer, else the Expert key
`overrides.<prefix>`. A prefix that is a mapping lacking the next segment counts as no key, so a value no key
produced (a chart default) leaves it on Review with its template.
Only an error finding blocks.

**What a finding carries** ([ADR 0050](../doc/adr/0050-config-tool-actionable-findings.md)).

- Every finding has a stage, a field, a `consequence` (what breaks) and a `doc` (the guide).
- A rule finding takes these from its rule. The findings no rule raises take them from one table in
  `internal/check/explain.go`: L1 `schema`, the L3 `render-*` and `subchart-schema` findings, and the gate's
  `render-skipped`, `render-not-run` and `layer-failed`.
- An L1 finding is attributed like an L3 one: to `answers.<id>` (or the infrastructure field) when one answer alone
  wrote the key, else to `overrides.<path>`.
- The raw values path is `path`, with its line in the composed file as `pathLine` (`overrides.Locate`, also for the
  `valuePrefix` rule). The message no longer repeats the path or the line.
- Findings about the tool's environment have no field and stay on Review: `render-skipped`, `render-not-run`,
  `layer-failed` and `render-dependencies-missing`. `render-chart-version` is on `target.chartVersion`.

**Which chart L3 renders.** `--chart-dir <dir>` (on the GUI and on `validate`), otherwise `charts/<bundle chart>` found
by walking up from the working directory. Without either, L3 is skipped with an `info` finding. A chart whose version is
not the bundle's gives the warning `render-chart-version`. A subchart that is not built is a warning, not a fetch, so
add the Helm repositories of the *Add Helm repositories* step of [`pre-release.yml`](../.github/workflows/pre-release.yml)
and build them in the checkout first:

```shell
helm dependency build charts/data-space-connector
```

For an authoritative local run, pull the chart version the bundle was written for (its packages vendor every
subchart) and pass it:

```shell
helm repo add fiware-dsc https://fiware.github.io/data-space-connector
helm pull fiware-dsc/data-space-connector --version 10.16.0 --untar --untardir /tmp/pinned
dsc-config --chart-dir /tmp/pinned/data-space-connector
```

**API.** `POST /api/validate/layers` takes the body of `POST /api/render` (`profile`, `sourceSha256`, optional `scan`
and `reconfigure`) and returns `{findings, blocking, layers: [{layer, ran, reason}]}`, secret values redacted. Each
finding carries `consequence`, `doc`, `path` and `pathLine` as above, as do the findings of `POST /api/render`. A bad
body or scan gives 400, a profile that does not validate or a stale sha 422. `POST /api/validate` (one uploaded file
against the embedded schema) is unchanged.

**Review.** The validation pane runs the gate when Review opens and on *Validate again*, never on a keystroke (L3
takes seconds). It groups findings by severity, errors first, then by layer, and names why a layer was skipped. Each
row leads with the consequence, then the message, the values path with its line, `template:line` for L3, and a
*Read more* link to the doc. *go* opens the field, the same way as an open question:

- a Stage 3/4 field opens with that field focused;
- `features.<id>` opens the Stage 5 toggle, labelled with the feature's title;
- a feature question `answers.<feature>.<q>` opens its Stage 6 page;
- `overrides.<path>` becomes *open in Expert*, which puts the editor's cursor on `pathLine`.

The gate line reads "Generation blocked: N errors" or "Ready to generate (N warnings)", and Generate stays disabled
while the result blocks.

## Infrastructure (Stage 4)

Stage 4 asks how each dependency the chart shares with the cluster is met
([ADR 0036](../doc/adr/0036-config-tool-infrastructure-modes.md)). A dependency has up to three modes: `bundled`
(installed with the connector), `cluster` (already in the cluster) and `external` (provided by hand). The screen shows
one card per dependency with its modes as a radio group, each mode's note, the chosen mode's warning, its questions
and a *writes N keys* disclosure. Every text is bundle data. A mode nobody chose emits no key, so a profile that
skips Stage 4 renders what it rendered before.

The first dependency is cert-manager, id `certManager`:

| Mode | Writes | Questions |
|---|---|---|
| `bundled` | `cert-manager.enabled`, `cert-manager.crds.enabled`, `certManagerResources.enabled`: `true` | `type` (`selfsigned`, the default, or `prod`) → `certManagerResources.type`; while `prod`: `acmeEmail` → `certManagerResources.acmeEmail` and `ingressClass` → `certManagerResources.ingressClass`; while `selfsigned`: the read-only `namespace` (the release namespace) → `certManagerResources.namespace`. Each ingress gets `cert-manager.io/cluster-issuer: <type>-issuer` |
| `cluster` | `cert-manager.enabled`, `certManagerResources.enabled`: `false` | `issuer`, a ClusterIssuer name, copied to each ingress's `cert-manager.io/cluster-issuer` |
| `external` | as `cluster` | `secret.<ingressId>`, one TLS Secret per ingress, replacing its `tls[0].secretName` (default `<host>-tls`) |

`bundled` carries the warning that a cluster can only have one cert-manager, with a link to
[installing the operators once](../doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once).
`<type>-issuer` is the ClusterIssuer `templates/cert-manager-issuer.yaml` creates, and a test pins that. A namespaced
`Issuer` is not offered; a hand-set `cert-manager.io/issuer` stays an override. In `external`, each Secret is listed
once in *Create before installing* and NEXT_STEPS.md with the keys `tls.crt` and `tls.key`. The tool never creates it.

### PostgreSQL and MongoDB

PostgreSQL (`postgres`) and MongoDB (`mongo`) follow
[ADR 0037](../doc/adr/0037-config-tool-databases.md). MongoDB is shown only while `market.local` is on.

| Dependency | `bundled` | `cluster` | `external` |
|---|---|---|---|
| `postgres` | operator and `managedPostgres` on | operator off, `managedPostgres` on | both off; per component host, port, database, user and Secret |
| `mongo` | `mongo-operator` and `managedMongo` on | operator off, `managedMongo` on | both off; `server`, `serverPort` (`27017`), per component database, user and Secret |

In `bundled` and `cluster` the tool adds Scorpio's (`ngb`, with PostGIS through `preparedDatabases`) and the status
list's (`statuslistdb`) users and databases to the managed cluster's CR, and points the status list server at the
operator's Secret for its role, as `k3s/provider.yaml` does.

In `external` every component is a row: Keycloak, TIL, verifier, PAP, Scorpio, IdentityHub and the status list server
for PostgreSQL, the BAE charging backend and logic proxy for MongoDB. `host` and `port` default to the shared `server`
and `serverPort`, and each row may override them. Database and user default to the chart's and the managed cluster's names.
Keycloak and the verifier read their user from the Secret, so they are not asked for one. The tool never asks for a
password. Each row's Secret is listed once in *Create before installing* and NEXT_STEPS.md with the keys the
component reads (`password`, plus `username` for Keycloak and the verifier). Ports are written as int or string, as
each chart expects. The PAP gets a JDBC URL, and Scorpio's port and database go into `DBPORT`/`DBNAME` in
`scorpio.additionalEnvVars`.

The PostgreSQL `layout` is `perComponent` (one database each) or `shared`. In `shared`, every component other than
Scorpio and IdentityHub uses `sharedDatabase` and is kept apart by a role of its own. The server's administrator
creates a schema of the same name that the role owns (`CREATE SCHEMA <role> AUTHORIZATION <role>`), and PostgreSQL's
default `search_path` puts the tables there. Keycloak also gets `database.schema` (default `keycloak`). Scorpio and
IdentityHub create their tables in `public`, so they keep their own databases (`ngb`, `ih`). Scorpio's role needs
`CREATEDB`, and PostGIS in `template1` or superuser rights, because it creates one database per NGSI-LD tenant.

Rules, all errors in stage `infrastructure`:

| Rule | Fires while |
|---|---|
| `postgis-for-scorpio-cluster` / `-external` | `data.scorpio` is on, the mode is `cluster`/`external` and `clusterPostgis`/`postgis` is not `yes` |
| `postgres-host-unresolved` | `external`, once per shown row whose host resolves neither from the row nor from `server` |
| `postgres-shared-database-unset` | `external`, `shared`, no `sharedDatabase` |
| `distinct-db-users` | `external`, `shared`, two rows resolve to the same user |
| `feature-needs-dependency` | `market.local` is on and no MongoDB mode is chosen (load does not derive it); see [Rules and findings](#rules-and-findings) |
| `mongo-server-unset` | `market.local` is on, `external`, no `server` |

`internal/render/credentials_test.go` checks the no-password rule: every question is a host name, port, database or
user name, Secret name or choice, and every value an `external` profile renders is derived from its answers or is a
declared constant.

### The `infrastructure:` and `ingresses:` sections

```yaml
ingresses:            # every ingress whose TLS the tool owns
  - {id: keycloak, label: Keycloak, path: keycloak.ingress, owner: host.keycloak}
infrastructure:
  - id: certManager   # one id segment
    title: TLS certificates (cert-manager)
    clusterWide: true # bundled must then carry warning and doc
    install:          # required on a cluster-wide dependency with a cluster mode, refused elsewhere
      {repo: jetstack, repoURL: https://charts.jetstack.io, chart: cert-manager, version: v1.21.3,
       release: cert-manager, namespace: cert-manager, set: [crds.enabled=true], why: ..., doc: ...}
    modes:
      - id: bundled
        warning: A cluster can only have one cert-manager. ...
        doc: doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once
        targets: [{path: cert-manager.enabled, fn: const, args: [true]}]
        questions:
          - {id: type, type: choice, default: selfsigned, options: [...], targets: [...]}
          - id: acmeEmail
            type: email
            when: {question: type, equals: prod}
            targets: [{path: certManagerResources.acmeEmail, fn: copy, args: ["{{ .infra.certManager.acmeEmail }}"]}]
        perIngress:   # expanded per ingresses: row, key relative to its path
          - {key: 'annotations."cert-manager.io/cluster-issuer"', fn: tpl, args: ["{{ .infra.certManager.type }}-issuer"]}
      - id: external
        perIngressQuestion:
          {id: secret, type: secretName, key: 'tls[0].secretName', replaces: true,
           requirement: {kind: secret, keys: [tls.crt, tls.key], purpose: ...}}
```

A dependency is `{id, title, help, doc, clusterWide, features, detect, install, components, modes}`. `install:` names the
upstream chart that installs the dependency once (see [Missing prerequisites](#missing-prerequisites)). Every field but
`set` is required, and none but `why` may contain whitespace. `repoURL` is `https://`, `doc` carries an anchor, and a
`set` entry is `key=value` whose only template is `{{ .target.namespace }}`. A mode is `{id, label, note, warning,
doc, development, productionDoc, targets, questions, perIngress, perIngressQuestion, perComponent, requirements}`;
`development: true` marks it *suitable for development* and requires `productionDoc`. A question has a foundation's
fields plus `when`, `readOnly`, `features` and the gated `defaults: [{when, value}]`, of which the first that holds
wins. A `components:` row is `{id, label, note, features, questions, defaults, fixedDefaults, secretKeys, purpose,
targets}`. Each `perComponent` question it asks expands to `infra.<dep>.<question>.<row>`. The row's `defaults` apply
after the question's gated ones, and `fixedDefaults` skips those. A `secretName` question's `requirement` becomes one
Secret per row with its `secretKeys` and `purpose`. `features` hide an item in Stage 4, and with a role the render
and the rules drop it while one of them is off ([Feature gating](#feature-gating)). Infrastructure questions may have a constant default, because the mode gates every target.
`when: {question, equals}` names another question of the same mode, holds only while that answer resolves to
`equals`, and does not chain.

The bundle compiles each dependency into synthetic foundations under the reserved prefix `infra.`: `infra.<dep>.mode`
(a choice without default), `infra.<dep>.<question>` and, per `ingresses:` row, `infra.<dep>.<question>.<ingressId>`.
Templates read them fully qualified (`{{ .infra.certManager.issuer }}`). Each of a mode's targets carries the condition
`infra.<dep>.mode equals <mode>`, plus the question's `when`. Two targets may write one path only when their conditions
exclude each other, so all three modes write `cert-manager.enabled`. A `perIngress` target renders only while the
row's `owner` foundation resolves. `replaces: true` overwrites the owner's unconditional target at that path, whose
template or constant becomes the question's default; switching away from `external` brings `<host>-tls` back.
Compile checks run both ways: every row's owner writes `<path>.tls[0].secretName`, and every such target has a row.
The verifier and DID ingresses are not rows, because their certificate is the signing key (US-8.11).

The synthetic foundations are in `Bundle.CompiledFoundations()`, which render, load ownership and the diff use, but
not in the declared `foundations:` list, so Stage 3 and `GET /api/foundations` never show them. A declared id may not
start with `infra.`.

### Answers, fields and rules

The profile keeps the answers under `infrastructure: {<dep>: {mode, answers: {<question>: value}}}` with local
question ids (`issuer`, `secret.keycloak`), never in `answers`. Validation refuses an unknown dependency, a mode the
dependency does not offer and a question no mode declares, and checks each value against its question's type. The
answers of an inactive mode stay, so switching back restores them; only the active mode renders.

A cluster scan (ADR 0038) can pre-select a mode. The bundle's `detect: {probe, mode, ownRelease, answers}` on a
dependency maps a probe of `internal/cluster` to it: `ownRelease` while the target release runs the controller,
`mode` while only other releases' controllers are seen, and an answer from a probe attribute found exactly once. Core
`internal/detect.Suggest` turns a scan into `set`, `clear` or `keep` per dependency. A pre-selected choice is saved
with `source: detected`, or `source: refused` when the tool switched it because `bundled` is refused (see
[Cluster-wide ownership](#cluster-wide-ownership)); either requires a mode, and any user edit drops it. Render ignores the source.

Every place that names a field uses one scheme: `infrastructure.<dep>` is the mode, `infrastructure.<dep>.<question>`
a question (`model.InfraFieldAnswer` / `InfraAnswerField`). Field errors, *Ask later*, findings and Review links use
it. `answers.infra.*` is refused. An unanswered read-only question does not count as open.

The types `port` (1-65535, kept as a string), `dbName` (`^[A-Za-z_][A-Za-z0-9_]{0,62}$`), `mongoDatabase` and
`mongoUser` come with US-4.2, as does `fn: int`, which writes a template's result as a YAML integer. Rules gain
`notEquals` (holds while the field is unset or resolves to another value), `componentUnset` (one finding per row) and a
`distinct` kind that also compares `dbName` answers under a `when`.

The type `email` is new (`local@domain`; the domain may not be an RFC 2606 example or test name, so
`admins@example.com` cannot be typed); names of Kubernetes objects use `resourceName` and `secretName`. In `bundled` with `prod`, two error rules block `generate` while the answer is unset, because the chart
default would apply and no certificate would ever be issued: `acme-email-for-prod-issuer` (the chart's
`admins@example.com`, which Let's Encrypt refuses) and `acme-ingress-class-for-prod-issuer` (the chart's `nginx`,
wrong on any other controller). A rule's `field` and `when` may name infrastructure fields; an unknown dependency or
question fails the bundle.

Loading a values file does not derive infrastructure answers: several modes write the same keys, so the mode is
ambiguous. Owned infra leaves stay owned and are listed as underived; the mode comes from the saved profile. A loaded
switch that turns a cluster-wide operator on still counts, as a loaded `bundled` (see
[Cluster-wide ownership](#cluster-wide-ownership)).

`GET /api/infrastructure?chart=&version=` lists the dependencies (`{id, title, help, doc, clusterWide, features,
modes}`, empty for a bundle without any; 404 for an unknown bundle). A mode carries `{id, label, note, warning, doc,
development, productionDoc, keys, questions}`, where `keys` are the chart keys it may write. A question carries `{id,
type, label, help, doc, options, defaults, when, readOnly, features, ingress, component}`, where `defaults` lists
`{value, when}` in the order they are tried. A per-ingress question appears once per `ingresses:` row, its id expanded
to `<question>.<ingressId>` and `ingress` naming the row (`{id, label, owner}`). A `perComponent` question appears
once per row that asks it, with `component: {id, label, note, features}`. Stage 4 does not count a hidden question as
open. The answers travel in the profile, so `PUT /api/profile` validates them and `POST /api/render` renders them.

### Cluster detection

When the target is a cluster and a context, release name and namespace are chosen on Target, Stage 4 scans that context
on entry and on *Scan again* ([ADR 0038](../doc/adr/0038-config-tool-cluster-scan.md)). A finding pre-selects a
dependency's mode and marks the card *pre-selected by detection in `<context>`*; every pre-selection stays editable.

**What is probed.** Each probe fails on its own (`found`, `notFound`, `denied`, `failed`):

| Probe | Looks at | Feeds |
|---|---|---|
| `certManager` | API group `cert-manager.io`, its controller Deployment, ClusterIssuers, Issuers | `certManager` mode, `issuer` |
| `postgresOperator` | API group `acid.zalan.do`, the Zalando operator Deployment | `postgres` mode |
| `mongoOperator` | API group `mongodbcommunity.mongodb.com`, the community operator Deployment | `mongo` mode |
| `ingressClasses` | IngressClasses, the default one, the controller | summary only |
| `storageClasses` | StorageClasses, the default one, the provisioner | summary only |
| `otel` | the `opentelemetry.io` CRDs that are served, the OpenTelemetry operator Deployment | `otelOperator` mode |
| `releases` | Helm release Secrets (`owner=helm`) of `data-space-connector` and `trust-anchor`, also as a direct dependency of a wrapper chart; the labels of Deployments and ConfigMaps, for installations applied without Helm ([ADR 0053](../doc/adr/0053-config-tool-installation-detection.md)) | [cluster-wide ownership](#cluster-wide-ownership), Stage 1 collisions |

A served API group is `found`. The controller Deployment adds namespace, version and its
`meta.helm.sh/release-{name,namespace}` annotations: a controller of the target release pre-selects `bundled`, one of
another release (or an unmanaged one) pre-selects `cluster`, and a served CRD with no controller seen pre-selects
nothing. The issuer is filled only when exactly one ClusterIssuer is found; several are offered as suggestions.

**Read-only, and checked.** `Connect` wraps the client transport in a guard that refuses every method but `GET` and
`HEAD`; probes only call `Get`, `List` and discovery, and discovery stays in memory. Three tests in `internal/cluster`
hold this: `TestProbesOnlyGetAndList` (every fake-clientset action is `get` or `list`),
`TestScanThroughConnectIsReadOnlyAndPrivate` (a full scan against an `httptest` API server sees only `GET`) and
`TestNoWriteCallsInPackage` (an AST check refuses `Create`/`Update`/`Patch`/`Delete`/`Apply`/`Watch` in the package).
Release payloads are decoded in memory, page by page, into name, namespace, revision, status, chart name and
version (of the chart, or of a bundle chart among a wrapper's direct dependencies) and the one `postgres` CR switch of
[ADR 0041](../doc/adr/0041-config-tool-cluster-wide-ownership.md) only; they are never kept, returned or logged. The
labels source lists Deployments and ConfigMaps through the metadata client (`PartialObjectMetadataList`), so it never
downloads ConfigMap data or a pod spec. Errors are categories (`unreachable`, `unauthorized`,
`forbidden`, `timeout`, `failed`) with fixed texts, never client-go's error text.

**Minimal `ClusterRole`.** Discovery and `/version` need no extra rights. This role lets every probe run, and
`releases` finds installations by their labels:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: dsc-config-scan
rules:
  - apiGroups: ["apps"]
    resources: ["deployments"]
    verbs: ["get", "list"]
  - apiGroups: [""]
    resources: ["configmaps"]
    verbs: ["list"]
  - apiGroups: ["cert-manager.io"]
    resources: ["clusterissuers", "issuers"]
    verbs: ["get", "list"]
  - apiGroups: ["networking.k8s.io"]
    resources: ["ingressclasses"]
    verbs: ["get", "list"]
  - apiGroups: ["storage.k8s.io"]
    resources: ["storageclasses"]
    verbs: ["get", "list"]
```

The ConfigMap list is metadata-only: the tool reads names and labels, never data. RBAC cannot express that, so the
permission itself would allow reading the data. With this role, `releases` lists `secrets` among its `denied` parts and
reports label-found installations without Helm state, revision or the `postgres` switch (counted as rendering it). To
read Helm releases, add `list` on `secrets` (`apiGroups: [""]`). **That grants every
Secret in every namespace**, every Helm release's rendered values and passwords included, because RBAC cannot narrow a
list by label; the tool reads only the metadata above, but the permission is the holder's. Releases stored with
`HELM_DRIVER=configmap` or `sql` are seen only through their labels. Each refused list (`secrets`, `deployments.apps`,
`configmaps`) is a `denied` part of the probe; `releases` is `denied` only when all three are.

**`detect:` in the bundle.** A dependency maps a probe to its modes:

```yaml
detect: {probe: certManager, mode: cluster, ownRelease: bundled, answers: {issuer: clusterIssuer}}
```

`mode` is pre-selected when another release (or none) runs the controller, `ownRelease` when the target release does;
`answers` fill a question of `mode` from a probe attribute. The probe vocabulary is `model.DetectProbes`; an unknown
probe or attribute, a mode the dependency does not offer, or a read-only or foreign question fails the bundle.
`detect.Suggest` turns a scan into one action per dependency: `set` (mode and answers), `clear` (probe `notFound`:
a detected choice is reset) or `keep` (denied, failed, no controller seen, unreachable: no change).

**`source: detected`.** A pre-selected choice is saved as `infrastructure.<dep>.source: detected` (still `format: 1`).
Any edit of the dependency, mode or answer, drops it, and a re-scan only ever changes choices that have no mode or are
still `detected` or `refused`. A hidden dependency (its feature off) is never pre-selected. Changing the kubeconfig or context, or
switching the target to File, resets every detected choice; a new release or namespace keeps them until the re-scan.

**Degraded paths.** A File target, a cluster target without a context, an unusable kubeconfig, an unreachable context
or a timeout never block: Stage 4 says why, offers every mode and pre-selects nothing new. Choices an earlier scan of
the same context pre-selected stay, and the stage says so. None of these is an open question or a finding.

**API.** `GET /api/cluster/scan?kubeconfig=&context=&release=&namespace=&chart=&version=&id=` returns `{reachable,
reason, reasonText, context, probes, suggestions}`. `id` is a client nonce (letters, digits, `-`, at most 64) that the
WebSocket events echo: `scanProbe` `{id, probe, status}` as each probe finishes, then `scanDone` `{id}`. Bad parameters
give 400 and an unknown chart or version 404; an unusable kubeconfig or an unreachable cluster is a normal outcome,
200 with `reachable: false`. The whole request is bounded by 30 s. Server tests swap `Server.clusterClients` for the
client-go fakes and never reach a cluster.

**Live check.** `internal/cluster/live_test.go` (build tag `livecluster`, never part of `go test ./...`) scans a real
cluster and expects cert-manager with one named ClusterIssuer, and `detect.Suggest` to give `cluster` with that issuer.
With Docker, `kind` and Helm:

```sh
kind create cluster --name dsc-scan --kubeconfig /tmp/kind-kubeconfig
export KUBECONFIG=/tmp/kind-kubeconfig
helm repo add jetstack https://charts.jetstack.io
helm install cert-manager jetstack/cert-manager --version v1.21.3 \
  --namespace cert-manager --create-namespace --set crds.enabled=true --wait
kubectl apply -f - <<'YAML'
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: selfsigned-issuer
spec:
  selfSigned: {}
YAML
DSC_SCAN_CONTEXT=kind-dsc-scan DSC_SCAN_EXPECT_ISSUER=selfsigned-issuer \
  go test -tags livecluster -run TestLiveCertManager -count=1 -v ./internal/cluster/
kind delete cluster --name dsc-scan
```

### Missing prerequisites

A cluster-wide dependency in mode `cluster` has to be installed once, outside the connector's release
([ADR 0039](../doc/adr/0039-config-tool-prerequisite-recommendations.md)). When it is missing, its card shows
*Install `<title>` first*. The panel holds the upstream `repo/chart` link with the pinned version, the `helm repo add` and
`helm install` lines in one block with a *Copy commands* button, the reason, the bundle's `why` line with a link to
[installing the operators once](../doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once),
and the note that dsc-config never runs the command. If the clipboard is missing or refuses, the button selects the
text and says *Press Ctrl+C/⌘C to copy*.

Core `internal/prerequisites.Missing` decides. A dependency is missing when it is shown (all its `features` are on),
its mode is `cluster`, and the scan of its `detect.probe` did not see a controller that the target release does not
own. A controller the release installed itself does not count: switching to `cluster` turns that subchart off, so the
upgrade removes it. `bundled` and `external` never recommend anything.

| Reason | When |
|---|---|
| `notScanned` | no scan (File target, no context, the CLI), or the cluster was unreachable |
| `notFound` | the probe found neither the CRDs nor a controller |
| `noController` | the CRDs are served, but no controller Deployment was seen |
| `ownRelease` | every controller seen belongs to the target release |
| `unknown` | the probe was denied, failed or missing, or the controller Deployments could not be listed |

The command is composed, not stored: `model.InstallSpec.Commands` builds both lines from the dependency's `install:`
block, and `{{ .target.namespace }}` in a `--set` becomes the connector's namespace, or `<your_namespace>` while
it is unknown. `internal/model/prerequisites_doc_test.go` holds the bundle to the doc. `TestInstallCommandsInDoc`
requires every composed command to appear verbatim in PREREQUISITES.md § *Installing the operators once*, after
joining `\` continuations, with the placeholder namespace. `TestInstallVersionsMatchChart` compares the versions with
the umbrella `Chart.yaml` for `cert-manager` and `community-operator`, and it is skipped when the chart version is not
the bundle's. postgres-operator comes in through `decentralizedIam`, so only the doc check covers it.

Nothing in this path runs a command or writes to a cluster. *Run this for me* (US-10.1, iteration 2) is a seam: the
panel renders the button only when it is given an `onRun` callback, and Stage 4 never passes one. Each item of the
response carries the structured `install` spec beside `commands`, so a later run can hand it to the Helm SDK without
parsing a string.

**API.** `POST /api/prerequisites` takes `{profile, scan}`, where `scan` is the UI's last `GET /api/cluster/scan` result
(absent or `null` without one; unknown fields are refused). It returns `{prerequisites: [{dependency, title, reason,
probe, install, commands}]}` in bundle order, never `null`. A malformed body or scan gives 400, and a profile that does
not validate gives 422. The scan stays UI session state (ADR 0038). Stage 4 calls the endpoint, debounced, whenever a
choice, a feature, the namespace or the scan changes, and drops stale answers. A failed call shows no panel and does
not block the stage.

### Cluster-wide ownership

Four dependencies are `clusterWide: true`: `certManager` (its `bundled` also renders the fixed-name ClusterIssuers of
`templates/cert-manager-issuer.yaml`), `postgres`, `mongo` and `otelOperator` (the `opentelemetry-operator` subchart,
modes `bundled` and `cluster`, shown while `obs.tracing` is on). Only one release may install each of them
([ADR 0041](../doc/adr/0041-config-tool-cluster-wide-ownership.md)). Core `internal/ownership` refuses `bundled` for
these reasons, unless the dependency's probe saw a controller of the target release itself:

| Reason | When |
|---|---|
| `otherRelease` | the `releases` probe found another live `data-space-connector` or `trust-anchor` installation: not `uninstalled`, or its labelled objects are still there |
| `foreignController` | the dependency's probe saw a controller of another release, or one without Helm annotations |
| `declared` | the user ticked *Another connector or Trust Anchor already runs in this cluster* (`target.sharedCluster`) |

A refusal is `verified` only when the scan rules out that the target runs the controller: every controller seen is
annotated with a different release, or the CRD is not served. An unannotated controller (`helm template` plus
`kubectl apply`, GitOps), even beside an annotated one, and a missing or failed scan never verify. A verified refusal disables the `bundled` card, and a user's or
loaded `bundled` is the error `cluster-wide-owner`. An unverified one leaves the card selectable, and keeping `bundled`
gives the warning `cluster-wide-owner-unverified`. The CLI never scans, so it only ever sees `declared` and warns.

The rules judge the effective mode (`ownership.EffectiveMode`). A stored mode counts first. An unset `postgres` mode is
`bundled`, because the chart installs the Zalando operator unless the loaded file sets
`decentralizedIam.vcAuthentication.postgres-operator.enabled: false` (the bundle field `chartDefault`). A loaded owner
switch set `true` (`cert-manager.enabled`, `certManagerResources.enabled`, `…postgres-operator.enabled`,
`mongo-operator.enabled`, `opentelemetry-operator.enabled`; computed by `model.Dependency.OwnerSwitches`) is a loaded
`bundled`. It outranks a stored `detected` or `refused` choice, which `ownership.Settle` drops before `generate`,
`POST /api/render` and `POST /api/ownership` render or check. Values are read as the chart receives them
(`render.Values`: the rendered leaf unless pinned, else the loaded file, else the chart default).

`ownership.Suggest` merges US-4.3's detection with the refusals. A refused dependency whose choice is unset, `detected`
or `refused` gets `{mode: cluster, source: refused}`; a `refused` choice whose refusal has gone is cleared. A choice
with an empty `source` (the user's or loaded) and a loaded `bundled` are never switched. Under an unverified refusal, a
dependency is also kept (warning only, a stored `refused` choice cleared) when the scan holds the target's own
release, and an unset `postgres` whose chart default installs the operator is kept when a values file is loaded. So a
newcomer who starts from a copied values file does not get `postgres` pre-selected, while one starting from scratch
does. Stage 4 applies the
suggestions only to a settled scan: a File target, a cluster target that cannot be scanned, or a scan of the current
target that is `done`, `unreachable` or `failed`; an older response than the latest request is dropped.

**Stage 1.** *Look for connectors in this cluster* calls `GET /api/cluster/scan` with `release` and `namespace` both
empty (one empty without the other stays 400) and uses only its `releases` probe. It lists the releases already there,
each with how it was found (`sources`: `helm`, `labels` or both), and offers a free namespace and release name (*Use these*), seeded from the role id or the chart name when a field is
empty, then `<value>-2`, `<value>-3`, …. A release name is free only when no connector or Trust Anchor uses it in any
namespace, because the subcharts name cluster-scoped objects after the release. A namespace is taken by a release of
the same chart, or of the other chart when both render the Zalando CR `postgres` (the probe reads that one switch
from the release's values into `Finding.PostgresCluster`). The rule `release-collision` (error, Stage 1) reports each
collision:

| Kind | When |
|---|---|
| `otherNamespace` | a release of the target's name lives in another namespace |
| `namespaceTaken` | the target namespace holds another release of the same chart, or of the other chart while both render `postgres` |
| `otherChart` | a release of the target's namespace and name is of the other chart |
| `sameRelease` | a release of the target's namespace, name and chart: reopened, or a second participant with the same names; also a labels-only installation while the release Secrets could not be read (`helmUnread`) |
| `unmanaged` | an installation of the target's namespace, name and chart found by its labels only while the release Secrets were read: applied without Helm (e.g. Argo CD); a plain `helm install` over its objects fails unless they are adopted first |
| `uninstalled` | a release of the target's namespace and name was uninstalled with its history kept (`--keep-history`); Helm refuses that name there until the history is purged |

Only `sameRelease` and `unmanaged` can be confirmed, with *Reconfigure the existing release `<name>`*. The confirmation is session
state, dropped with the scan when the target changes, and reaches the rule as `reconfigure` on `POST /api/render`.
The tool never rewrites the target by itself.

**API.** `POST /api/ownership` takes `{profile, sourceSha256, scan}` (scan as for `POST /api/prerequisites`, or the
names-free lookup). It returns `{otherReleases, refusals, suggestions, loadedBundled, collisions, freeTarget}`: lists
and maps are never `null`, and `freeTarget` is `null` when the target is free or nothing can be suggested. A malformed
body or scan gives 400, and a profile that does not validate gives 422. `POST /api/render` takes the same optional
`scan` plus `reconfigure`; the UI sends the current target's scan, else Stage 1's lookup, so a collision shown on
Stage 1 also blocks on Review. Nothing is stored: refusals and collisions are computed on each call, and the profile holds
only `target.sharedCluster` and the `refused` source.

### Vault, tracing and Keycloak

Vault (`vault`), the OTLP collector (`otlp`) and Keycloak (`keycloak`) follow
[ADR 0040](../doc/adr/0040-config-tool-external-dependencies.md). Each has `bundled` and `external`, and no `cluster`
mode: an existing in-cluster Vault or collector is an `external` one with a Service URL. Vault is shown while `dsp.edc`
is on, tracing while `obs.tracing` is on, and Keycloak while `identity.issuer` is on or its `external` mode is chosen.

| Dependency | `bundled` writes | `external` asks | `external` writes |
|---|---|---|---|
| `vault` | `vault.enabled: true` (*suitable for development*) | `address` (`url`), `secret` (`secretName`), `tokenKey` (`secretKey`, default `token`) | `vault.enabled: false`, `vault.hashicorp.{url,existingSecret,existingSecretTokenKey}` and the same three under `fdsc-edc.common.config.vault.hashicorp` |
| `otlp` | nothing | `endpoint` (`url`), `protocol` (`grpc`, the default, or `http/protobuf`), `insecure` (`bool`), `headersSecret` (`secretName`) | `opentelemetry-collector.enabled: false`, `tracing.exporter.otlp.{endpoint,protocol,insecure}` and the env elements below |
| `keycloak` | nothing | `url`, `realm` (`realm`), `issuer`, `credentialEndpoint`, `tokenEndpoint` (`url`, derived from `url` and `realm`) | `keycloak.enabled: false` |

`bundled` of `otlp` and `keycloak` writes nothing, because the subchart switch belongs to `obs.tracing` and
`identity.issuer` ([Features](#the-catalogue-in-the-bundle)), and `external` writes `false` only where the feature cannot switch it on again.
So `otlp` declares `impliedBy: {mode: bundled, features: [obs.tracing]}`: while its mode is unset and `obs.tracing` is
on, it runs `bundled`, and Stage 4 and the `needs` findings say so ([ADR 0043](../doc/adr/0043-config-tool-feature-resolution.md)). Vault
`external` uses token auth only; the chart has no keys for AppRole or Kubernetes auth. `token` is never written, and
the chart's `"root"` default stays inert, because every template prefers `existingSecret`. The unsealer
(`vault.unattended.*`) is untouched. Vault `external` also `omits` the Stage 3 foundation `host.vault`: its APISIX
host, TLS SAN and `cert-manager.io/alt-names` part are dropped, the later elements of the owned lists move up by one,
and its answer stays in the profile.

OTLP `external` writes the endpoint and protocol into the subchart env lists, because those workloads read static env
entries and not the `tracing` block: `QUARKUS_OTEL_EXPORTER_OTLP_TRACES_{ENDPOINT,PROTOCOL}` into
`scorpio.additionalEnvVars`, `OTEL_EXPORTER_OTLP_{ENDPOINT,PROTOCOL}` into `tm-forum-api.defaultConfig.additionalEnvVars`,
`contract-management.additionalEnvVars`, `marketplace.bizEcosystemChargingBackend.extraEnvVars`,
`marketplace.bizEcosystemLogicProxy.additionalEnvVars` and `fdsc-edc.common.deployment.additionalEnvVars`, plus
`OTEL_EXPORTER_OTLP_INSECURE` into the fdsc-edc list only. An fdsc-edc deployment that sets its own
`additionalEnvVars` replaces the common list, endpoint included. Each of these keys is already an element of the chart's list, so an
owned element now takes its base element's place. A loaded list merges: its elements stay and the owned keys it lacks
are appended. A loaded element equal to the chart's base element is replaced, one with another value is pinned (shown
as `pinned` in the Review diff), and a loaded non-sequence withholds every element, which Stage 4 lists under
*Not written because of the loaded file*. The elements that turn tracing on (`QUARKUS_OTEL_ENABLED`,
`OTEL_SDK_DISABLED`) and `tracing.enabled` stay with `obs.tracing`.

**No credential.** Every question is an address, a name or a choice. Each Secret is listed once in *Create before
installing* and NEXT_STEPS.md with its keys; a key may be a template over answers, so the Vault entry names the key the
user typed:

| Secret | Keys | Holds |
|---|---|---|
| `<secret>` (Vault) | `<tokenKey>` (default `token`) | a token with read and write on the KV v2 engine at `/v1/secret`, which must already exist |
| `<headersSecret>` (OTLP) | `OTEL_EXPORTER_OTLP_HEADERS`, `QUARKUS_OTEL_EXPORTER_OTLP_TRACES_HEADERS`, `KC_TRACING_HEADER_AUTHORIZATION` | the authorization header, per reader: the OTel Java agent and SDK workloads, Scorpio, Keycloak (`Bearer <token>`, without the header name) |

The chart has no headers key, so the user adds the OTLP Secret to each traced workload's `envFrom`. Keycloak
`external` registers no Secret, because nothing the tool renders references one; the client credential belongs to
US-5.5.

**Issuance excluded.** Keycloak `external` `excludes: [identity.issuer]`. The compiled mode closes that list over
`requires`, so `identity.wallets` and `identity.eidas` are excluded too. An excluded feature is off and not offered,
and the render, the requirements and the checks skip every item gated on it (Keycloak's database row and ingress TLS
Secret, `host.keycloak`'s part in `host-collision`). The exclusion is computed from the chosen modes and never stored,
so switching back restores the recorded or preset state. A dependency's own exclusion never hides the dependency, so
the user can switch back. Stage 5 shows an excluded feature disabled, with *Provided by the existing Keycloak* and a
link to Stage 4, and `POST /api/features` refuses to turn one on with 409. Core `internal/issuer` (`External`) gives
Stage 6 (US-5.5) the existing Keycloak's URL, realm, issuer and endpoints, derived defaults included.

**Rules**, all in stage `infrastructure`:

| Rule | Severity | Fires while |
|---|---|---|
| `vault-address-unset`, `vault-secret-unset` | error | `dsp.edc` is on, Vault is `external` and the answer is unset (the chart default would send `token: "root"`) |
| `otlp-endpoint-unset` | error | `obs.tracing` is on, `otlp` is `external` and no endpoint is given |
| `otlp-insecure-unset` | warning | as above, `insecure` unset, so the chart's plaintext default applies |
| `keycloak-url-unset`, `keycloak-realm-unset` | warning | Keycloak is `external` and the answer is unset; Stage 6 derives the issuer from them |
| `keycloak-external-references` | warning | a final value still names `<release>-keycloak` or `host.keycloak`, unless that is the existing Keycloak's host |
| `otlp-external-references` | warning | a final value still names `<release>-opentelemetry-collector` |
| `vault-external-references` | warning | a final value still names `<release>-vault` |
| `otel-auto-instrumentation-without-own-operator` | error | `otelOperator` is not `bundled` and the final values turn on `tracing.autoInstrumentation.enabled` but not `opentelemetry-operator.enabled`: the chart's restart hook waits for a webhook only the in-release operator creates. The fix is to turn auto-instrumentation off (`valueSet` with `unless`, which ignores `false`) |

The three `*-external-references` rules use the rule kind `inClusterReference` (`hosts`, `except`, `skip`): one finding per string leaf, map key
or string inside a JSON leaf that names a resolved host as a hostname, outside the `skip` subtrees. The tool does not
rewrite keys it does not own, so the user fixes each by hand: for Keycloak `vcCredentials.issuers[*].{issuerURL,tokenURL}`,
the dashboard's issuer and `identityhub.bootstrap.kidCheck.keycloakUrl`; for tracing a pinned endpoint element, the
APISIX `opentelemetry` plugin and the consent plugin's `audit_otlp_endpoint`; for Vault a loaded APISIX route to
`<release>-vault:8200`.

**Bundle.** Revision 24 adds the three dependencies, the types `secretKey` (a Secret data key, `^[-._a-zA-Z0-9]+$`, at
most 253 characters) and `realm` (the same characters, at most 255), templated requirement keys, `excludes` and `omits`
on a mode (an unknown or repeated id fails the bundle, as does an `infra.*` id in `omits`), `lists:` rows for the
TM Forum, charging backend and fdsc-edc env lists, and the rules above. `GET /api/infrastructure` adds per mode
`excludes` (closed), `omits` and `elements` (the list elements it may write), and per question a `requirement`
(`{keys: [{source, answer}], purpose}`, where `answer` is the answer id a templated key reads).
Revision 26 adds the dependency `otelOperator` with its `install:` entry, the rule
`otel-auto-instrumentation-without-own-operator`, `valueSet` ignoring a final `false` (and its `unless`),
`chartDefault` on `postgres`, `switchNote` on `certManager` and the rules of
[Cluster-wide ownership](#cluster-wide-ownership).

## Features (Stage 5)

Stage 5 lists every feature of the chart the role deploys, and only those
([ADR 0028](../doc/adr/0028-config-tool-deliberate-choices.md)). Features of the other chart never appear, because
their keys do not exist in the target chart. The features are grouped by capability (Identity, Access, Data,
Contracts, Marketplace, Interoperability, Consent, Trust anchor, Observability) in the order of `groups`
([ADR 0042](../doc/adr/0042-config-tool-feature-catalogue.md)). Each row has a checkbox, the title, the one-line
`summary` (which names no component) and a badge: *required*, *recommended*, *optional* or *not offered for <Role>*,
followed by one *needs …* hint naming the `needs` dependencies by their Stage 4 titles (their ids until Stage 4 has
loaded), e.g. *needs PostgreSQL and Vault*. An on feature whose step 6 page has questions shows `⚙ n`, where n
counts that page's open questions (required and unanswered, or marked *ask later*), or a bare `⚙` when none is open; a
feature that is off shows none. A *Values keys* disclosure, closed by default, lists the owned `keys` under *Owns*, the
`renders` as `path: value` under *Writes while on* and, for `whenDisabled: render`, `path: off` under *Writes while
off*. The footer counts *n of m features on* for the target chart.

- A toggle is recorded as `source: user` and stays so, also on a role switch within the chart. It is closed over
  `requires` and `conflicts` ([ADR 0043](../doc/adr/0043-config-tool-feature-resolution.md),
  [Resolving toggles](../doc/config-tool/FEATURE_MODEL.md#resolving-toggles)): every other feature it moves is
  recorded as `source: dependency`, and a `role="status"` line under the row says what changed and why, e.g.
  *Contract management needs TMForum contract APIs and Policy enforcement — both turned on.* An on `dependency` row
  keeps the hint *On because <requirers> need(s) it*. Nothing turns it off when its requirer goes off.
- A feature whose state differs from the preset and did not come from it is a *deliberate choice*. It carries a
  marker such as *recommended on for Provider — you turned it off*, and Review lists it under *Deliberate choices*.
- Turning off a required or recommended feature asks first. The dialog names the feature's `consequence` (or its `summary`) and
  links the role guide. Focus starts on *Keep it on*, Tab stays inside the dialog, and Escape keeps the feature on.
- A toggle that turns other features off, or that changes a toggle the loaded values file set, asks too, in the same
  single dialog: *Turn off TMForum contract APIs?* lists the dependants (*Turn off all three*), a conflict reads
  *X cannot run together with Y*, and an override names the values file. Cancel leaves the store untouched; confirm
  sends the toggle again with `confirm: true`. Every other toggle, including turning on a not-offered feature, applies
  at once.
- Toggles are sent one at a time, each on top of the previous answer, so a quick second click is never lost, unless
  it was clicked while a toggle that needs confirmation was in flight: that click is dropped, since the dialog opens.
- A feature a chosen Stage 4 mode excludes is off and its checkbox disabled, with a note and a link to Stage 4
  ([Vault, tracing and Keycloak](#vault-tracing-and-keycloak)).
- An unmet need shows *needs <dependency> — no mode chosen yet* (or *— its chosen mode cannot run this feature*) next
  to the badge, with a *Stage 4* link. The tool never switches a mode.

`POST /api/features` takes `profile`, `sourceSha256` and an optional `toggle: {feature, enabled, confirm}`, and returns
the profile, `choices` and `resolution`. A choice has `offer`, `preset`, `enabled`, `source`, `deliberate`, while
excluded `excludedBy`, the on features that require it as `requiredBy`, and `needs: [{dependency, mode, met, reason}]`,
judged as the `needs` findings are: `mode` is the chosen mode or default in force, and a loaded owner switch counts for
neither. An off feature's needs are met, except for a deliberately-on feature a chosen mode excludes, which reports
`reason: excluded`. Answers the render refuses do not fail the call; needs are then judged on the loaded values alone.
`resolution` is null without `toggle`, otherwise `changes` (`{feature, on, because, relation}`), the subset needing
`consent`, and `needsConsent`. A toggle that turns other features off, or moves one away from the loaded values file,
needs `confirm: true`; until then the answer carries the request profile unchanged, so cancelling is a no-op. Without
`toggle` it only reads the choices. No role, an unknown feature or a feature of another chart is 422; turning on an
excluded feature is 409. The core returns values only,
and every sentence shown is UI copy or bundle data. A catalogue feature may set `consequence:` in the bundle, and
`go test` requires it on every feature a shipped role recommends.

### The catalogue in the bundle

`features:` in `model/<version>/bundle.yaml` holds one entry per feature
([ADR 0042](../doc/adr/0042-config-tool-feature-catalogue.md)). Decoding is strict, so an unknown field fails the bundle.

| Field | Meaning |
|---|---|
| `id`, `title`, `summary` | `summary` is one line in the user's words; a test refuses any component name in it (matrix components, chart top-level keys, dependency names and aliases) |
| `group` | `identity`, `access`, `data`, `contracts`, `marketplace`, `interop`, `consent`, `operator` or `observability` |
| `chart` | The chart the feature belongs to; only that chart's roles offer it and only its render writes it |
| `requires`, `suggests`, `conflicts` | Other feature ids, never the feature itself, and never one id in both `requires` and `conflicts`. A toggle resolves `requires` and `conflicts` ([ADR 0043](../doc/adr/0043-config-tool-feature-resolution.md)); a closure holding a conflict, or a role preset not closed under `requires` or not free of conflicts, fails the bundle |
| `needs` | `infrastructure:` dependency ids of the feature's chart, shown as *needs …* |
| `keys` | The owned subtrees, as `roundtrip` paths without `*`. Load, the Stage 4 exclusions and the disclosure read them, and with a role a target below them renders only while one of its owning features is on ([Feature gating](#feature-gating)) |
| `renders` | The leaves the feature writes: `{path, value, whenDisabled, off}` |
| `consequence` | What turning it off costs, shown in the confirmation dialog |
| `docs` | A repository path, with an optional `#anchor`, to the guide that explains the feature; a test checks the file exists |
| `since`, `removedIn` | Chart versions (semver), `since` before `removedIn` |
| `questions` | The ordered fields of its Stage 6 page ([Questions in the bundle](#questions-in-the-bundle)) |
| `secrets` | Reserved for US-5.5 and Epic 8: decoded, not yet used |

A render `path` sits under one of the feature's own `keys`, is a scalar leaf, and does not nest within another render
path of the same chart. `whenDisabled` is `omit` (the default) or `render`, and `off` is set exactly when it is
`render`. A switch the chart turns on by default (`true`, or a `Chart.yaml` condition `values.yaml` leaves unset, such
as `fdsc-edc.enabled`) says `render, off: false`; an explicit `false` default says `omit`. A test refuses an `omit`
path that is an unset condition, so an `omit` feature never leaves a default-on subchart running, and another refuses
an `off` switch whose subtree holds a bundled database a mode writes. `data.external` and `ta.onboarding` own keys but
render none; questions configure them.

`internal/render` writes the features after the foundations:

- **State.** On and off are what Stage 5 shows (`profile.FeatureStates`, the same `effectiveState` as
  `POST /api/features`): a recorded feature is what it records, an unrecorded one follows its offer
  (`Offer.Recommends()`), and an excluded one is off. With no role chosen, features render nothing at all.
- **Rule.** An enabled feature writes `value` at each render path, a disabled one writes `off` at its `render` paths
  and nothing elsewhere. A path several features own (`grafana.enabled`, `contract-management.enabled`) takes `value`
  while any owner is on, and `off` only when every owner is off and says `render`. Owners group by `(chart, path)` and
  must agree on `value` and `off`.
- **Scope.** Only features of the target chart render, read from the role catalogue (`profile.CatalogueBundle`), so a
  connector never gets a trust-anchor key.
- **Modes win.** When a Stage 4 mode excludes an owner, or an active mode target writes the same path, the mode's
  value stands (`otlp: external` writes `opentelemetry-collector.enabled: false` while `obs.tracing` is on). The bundle
  check permits only these two overlaps with foundation targets.

Feature leaves carry provenance `feature.<id>` (a shared path lists every owner), and a loaded hand edit at a render
path is pinned like any foundation target. A feature with a single switch no other writer shares has a `recognize:`
toggle rule at it, so a generated file reloads to the same feature states. A feature with several switches
(`dsp.edc`, `access.*`, `obs.*`, `consent.provider`, `identity.vcoperator`), or one sharing a switch
(`contract.management`/`market.central`, `identity.issuer` with the Keycloak mode), has no single state to read back:
its switches load as pinned hand edits, and Stage 5 shows the preset. Open the `.dscprofile.yaml` instead to restore
every toggle. `internal/render/presets_test.go` renders
each preset and compares every feature leaf with `k3s/provider.yaml`, `k3s/consumer.yaml` and `k3s/trust-anchor.yaml`.
The profile never stores a rendered key, only `features: {<id>: {enabled, source}}`.

**Chart keys exist.** `model.ChartKeys` resolves a path through the chart's `values.schema.json` and, below an open
subchart object, through its `values.yaml` and `Chart.yaml` conditions.
`internal/model/chartkeys_test.go` checks every `keys` entry and render path of each chart's latest bundle and fails
with `feature <id>: chart key <path> not in charts/<chart>; fix the path in model/<version>/bundle.yaml, or, if only a subchart's own values declare it, add a SubchartOnlyKeys row in internal/model/chartkeys.go`. A key set only in a
subchart's own values goes in `model.SubchartOnlyKeys`, one row with the subchart, the version the key was checked
against and its default, which the preset reference test reads; re-check the rows on a dependency bump. A row the resolver finds by now fails, so drop it then.

**Bundle.** Revision 27 fills every feature's new fields and `renders`, rewrites the summaries without component
names and moves the matrix's *Required* cells to `required`.

## Feature configuration (Stage 6)

Stage 6 has one page per enabled feature of the target chart
([ADR 0044](../doc/adr/0044-config-tool-feature-configuration.md)), in dependency order over `requires` with catalogue
order as the tie-break (`resolve.Graph.Order`). Each page is an entry under *Configuration* in the rail, and the
footer steps through the pages. A page lists the feature's questions in declared order, each with *Ask later*, the
chart default as a hint (never pre-filled), and *Use the chart default*, which clears the answer. A `secretRef` field
takes the name of an existing Secret, never its value. A feature with no questions yet still gets its page, which says
the chart defaults apply and links the guide. With no feature on, Stage 6 says so and links Stage 5.

- **Which pages.** With a role, every feature that is on. Without one nothing is gated (below), so every recorded-on
  feature plus every feature holding an answered question, e.g. one recognized from a loaded file. No answer that
  renders lacks a page.
- **Status.** `defaults` (no question answered or kept, or no questions), `incomplete` (a `required` question is
  neither answered, kept nor inherited) or `configured`. An inherited value satisfies `required` but configures nothing. Review's *Feature configuration* section lists each page with its status,
  so an untouched feature reads *using defaults*, and names the missing, answered, kept and underived questions.
- **Counter.** A page *needs configuration* while it has questions and is not `configured`. Stage 5 puts a ● before
  the title of each such feature, the Stage 6 rail entry carries the same ●, and the line under the feature list reads
  *n features need configuration*. The `⚙ n` marker is separate: it counts the page's open questions. An unanswered
  `required` question is also an open question.
- **Loaded values.** A scalar question has a `recognize:` rule at its first render path, so a hand-written value
  becomes its answer and re-renders. A `stringList` is not read back: a hand-written list is pinned and renders as
  written (the field says *kept*, and an answer does not replace it), while a generated list reloaded without its
  profile is *underived*: the field and Review say it is dropped unless answered again. Reopening the
  `.dscprofile.yaml` restores the answer.

`GET /api/configuration?chart=&version=` lists, per feature of the bundle's chart in catalogue order, `feature`,
`title`, `summary`, `docs`, `keys` and `questions` (`answerId`, `id`, `label`, `help`, `type`, `options`, `default`,
`minimum`, `required`, `docs`, `renders`, and `inheritsFrom` as `{id, label, stage}` or `null`). `POST /api/configuration`
takes `profile` and `sourceSha256` and returns `pages` (`feature`, `questions`, `answered`, `kept`, `underived`,
`inherited`, `overridden`, `missing`, `status`, all answer ids in question order) and `needConfiguration`. It has no side effects; a profile the render refuses is 422. Core package
`internal/configuration` computes the pages.

### Inherited fields

A question with `inheritsFrom` follows a Stage 3 or Stage 4 answer
([ADR 0045](../doc/adr/0045-config-tool-inherited-fields.md)). The loader compiles it into the derived default
`{{ .<source> }}`, so it renders, diffs and pins like a derived host (`ui/src/chrome/PinnableField.tsx` serves both).
The field shows the value with *inherited from Stage N · <source>*, a link to the source field. *Override* makes a
different value the question's answer (the pin, with a `pinned` badge and *would be … if inherited*), and
*Reset to inherited* drops it. While the source is unanswered the field says it inherits once that answer is given.
A kept loaded value shows as a plain *kept* field.

- **Render.** An unanswered inherited question writes its key once the source resolves. It writes nothing while the
  source is unresolved or its value fails the question's type.
- **Pages and Review.** A page lists `inherited` and `overridden` questions, and Review's *Feature configuration*
  section names them. Review's pin list (`Pins.tsx`) shows answer pins and the hand-edited leaves of the loaded file,
  each with source links and *go ↗*. An answer pin has *Reset*. A leaf pin says *kept from the loaded file — change or
  remove the key there and load it again*, because the profile never copies the file's overrides (ADR 0025).
  A source maps to its field: a reserved ref to Stage 1 (`target.release` → the release name), `infra.*` to Stage 4,
  any other id to its answer field.
- **Gated.** While the question's feature is off, its override is neither diffed nor listed, but stays in the
  profile.

### Feature gating

**Behaviour change for profiles with a role.** When the profile has a role of the catalogue, a feature that is off
contributes no key. The render drops a target in two cases:

- its `features` hold a feature that is off. This covers foundation targets, infrastructure questions, database rows,
  mode targets that carry their own `features:` (Scorpio's and the status list server's databases in the shared
  operator cluster), keyed list elements, `each` targets and questions. A Consumer no longer gets the provider's
  hosts;
- its path lies under the `keys` of one or more features of the chart, and every one of them is off
  (`model.CompiledTarget.Owners`, `profile.Profile.OwnersOff`). A Stage 3 answer such as `did.value` therefore stops
  writing `contract-management.did` once both `contract.management` and `market.central` are off. A feature that a
  chosen mode excludes does not count as an owner, because that mode writes its paths.

The rules skip the answers of gated-off foundations, and the Secrets list leaves out their Secrets. Both judge by
`features` only, not by owners: an answer such as `did.value` still renders at its other paths, so its rules keep
applying. The one key a disabled feature still writes is its own `whenDisabled: render` off switch. A profile without
a role renders as before: nothing is gated, question targets included. Turning a feature back on restores its keys,
because toggles never touch answers.

When you add a `keys` entry to a feature, every target below it is now gated on that feature. That is why
`access.verification` owns its components only, which leaves the shared `managedPostgres` unowned.

### Questions in the bundle

A feature's `questions:` compile into synthetic foundations with answer id `<feature>.<question>`
(`model.QuestionID`, e.g. `obs.tracing.sampler`), stored in `profile.Answers` with the open field
`answers.<feature>.<question>`. Each `renders` path becomes a `copy` target gated on the feature, so the value keeps
its type.

| Field | Meaning |
|---|---|
| `id`, `label`, `help` | `id` is unique in the feature; `enabled` is reserved for the feature's toggle answer |
| `type` | `string`, `url` (http or https, no user info), `bool`, `number`, `integer`, `enum` (with `options`), `stringList`, `secretRef` (a Secret name), `did`, `podSelectors` (a list of pod selector rows) or `serviceTable` ([Protected services](#protected-services)) |
| `default` | The chart default, display only: an unanswered question writes no key; a test checks it against `values.yaml` |
| `inheritsFrom` | A string-typed Stage 3 or `infra.*` foundation id. The question derives its value from it and an unanswered one writes it ([Inherited fields](#inherited-fields)). Only on `string`, `url`, `enum` and `secretRef`, never with `default` |
| `minimum` | For `number` and `integer`; checked on the answer and by the loader |
| `required` | Unanswered, the page is `incomplete` and the question is open |
| `docs` | Optional deep link for the field |
| `renders` | Paths under one of the feature's `keys`, without `*`, without a list index, written by no other target, and present in the chart; load reads the first back |
| `targets` | Further leaves, compiled like foundation targets: `fn` `copy`/`const`/`tpl`, `requires`, indices into a list written whole from index 0, and `element` with a `lists:` row. Each sits under one of the feature's `keys` and gets the feature gate. Load never reads them back, so a value worth reopening needs a `recognize:` rule. `renders` or `targets` must be non-empty |

The loader refuses a question on a feature whose body is not in the question's own bundle, an answer id
that equals or prefixes a foundation id, a synthetic id, a reserved ref or another question's, and a scalar question
without its `stage: configuration` recognize rule. Shipped: `identity.statuslist` (signing, its Secret and the server domain, which inherits `host.statusList`),
`contract.tmforum` (all-in-one, broker URL), `dsp.edc` (EDC and IdentityHub replicas), `dsp.config` (supported
models, protocols and authentication protocols), `obs.tracing` (sampler, its argument, propagators) and
`obs.traceStore` (retention). `identity.did`, `data.scorpio`, `dsp.rainbow` and `obs.metrics` have none, because
nothing they decide is in this chart's values or outside Stages 3 and 4.

**Bundle.** Revision 35 adds the `questions:` above and their `stage: configuration` recognize rules, narrows
`access.verification`'s `keys` to its own components (so the shared `managedPostgres` stays unowned), and gates the
operator cluster's Scorpio and status-list database targets on `data.scorpio` and `identity.statuslist`. Revision 36
adds the `url` question type and declares `contract.tmforum`'s broker URL with it, so an answer with user info is
refused. Revision 37 adds `identity.statuslist.serverDomain` with `inheritsFrom: host.statusList` and its recognize
rule. The `statusListServer.env.serverDomain` target moves to it from `host.statusList`, so an unanswered profile
renders the same file.

### Protected services

The `access.policies` page holds one table of protected services
([ADR 0046](../doc/adr/0046-config-tool-protected-services.md)). Each row is one service, and the render writes both
its APISIX routes (`decentralizedIam.odrlAuthorization.apisix.routes`: the host's discovery route to the verifier and
the protected route with openid-connect and OPA) and its verifier registration
(`decentralizedIam.vcAuthentication.vcverifier.registration.services`, plus `registration.enabled: true`) from the
same row, so the two cannot disagree. The table is the answer `access.policies.services` (question type
`serviceTable`): a list of rows `{id, feature, address: {host, port, path}, path, publicHost, scopes: [{name,
credentials: [{type, format, query, issuers}]}], removed}`. `id` is the verifier service id and the route's
`client_id`, `address` the in-cluster host, port and optional path prefix (a set prefix rewrites the public path onto
it), `path` the public path (`/*` by default), and the first scope the `defaultOidcScope`. A credential's `format` is
`jwt_vc_json` (default) or `dc+sd-jwt`, and `issuers` is `local` (the in-cluster TIL, default) or `any`.

- **Seeds.** While `data.scorpio` is on, the table holds `data-service` (Scorpio at `data-service-scorpio:9090` on
  `host.dataService`, scope `default` with `UserCredential`); while `contract.tmforum` is on, `tmf-api`
  (`tm-forum-api-svc:8080` on `host.tmfApi`, `OperatorCredential`). A seed renders without an answer, like a derived
  host. Editing it stores a row with its id, *Reset* drops the edit, and *Delete* stores `{id, removed: true}`, so it
  never comes back on its own (*Restore* under *Deleted seeded services*). Toggling the feature off and on keeps the
  edit.
- **Own services.** *Add own service* adds a row for `data.external` by its in-cluster address. It is offered only
  while that feature is on. A row needs a free public host from the bundle's `protectedServices.hosts` allow-list
  (`host.dataService`, `host.tmfApi`, `host.contractManagement`), and a seed keeps its host while it is not deleted,
  so the chart's default hosts leave room for one own service. More hosts come with the Advanced section (US-5.7).
- **Gating.** Every element of a row needs `access.policies`, `access.verification` and the row's feature. With
  verification off a row renders nothing, because its routes would point at a verifier that is not deployed; the
  row says *off: enable Credential verification*. **No role, no table**: without a role nothing renders, and loaded
  routes and registrations stay as they are.
- **Credential types.** A row may only require types the data space defines (`dataspace.credentialTypes`, Stage 3).
  `service-credential-unknown` (error) flags a type the data space does not define. A seed whose preferred type is
  not defined has no credential: it renders nothing and `service-credential-missing` (error) blocks `generate`.
  **User-visible change:** a Provider (the preset turns on `data.scorpio` with policies and verification) cannot
  generate until Stage 3 defines `UserCredential`, or the seed gets another type, is deleted or turned off. Before
  US-5.6 such a profile generated a Scorpio no route protected. The rule is silent while the loaded file already
  serves the seed (a kept registration with its id that an openid-connect route references).
- **Loaded routes and registrations.** Rows are not read back from a hand-written file. The profile's
  `source.written` lists, per element of the source file the tool regards as its own, the list, the key and a
  SHA-256 of the element (hashes only, never values). A loaded element at a key the render writes is *adopted*
  (replaced) when `written` lists it or it equals the seed render, otherwise it is a hand edit: it stays verbatim,
  the row says *kept from loaded file* and is read-only. An element `written` lists at a key the render no longer
  writes (renamed or deleted row, feature off) is *retired*: dropped from the output and listed under Review's
  *Removed from the loaded file*. A registration that a kept openid-connect route still references (its
  `discovery` URL names `/services/<id>/`) is never retired but kept and listed as a pin.
  `route-service-unregistered` (warning) names a route in the output whose service nothing registers. Without
  evidence (a file attached without its profile) nothing is retired.
- **Where `written` comes from.** `POST /api/load` takes the session profile as a multipart part next to the file;
  attaching records the file's elements that the profile's `written` already lists or that equal the profile's
  render at attach time. Opening a profile does the same for its source, and saving copies the result into
  `source`. `Render` reads `p.Source.Written` itself, so Review, `POST /api/render` and `dsc-config generate -p`
  retire, adopt and pin the same elements.
- **Proxy and CA.** The US-3.6 `proxy_opts.*` and `ssl_verify: true` reach every openid-connect route, rendered ones
  included.

`GET /api/configuration` gives a `serviceTable` question a `services` object (own feature, credential-types answer,
allowed hosts with the seed reserving each, seeds, formats, issuers). `POST /api/configuration` lists the page's
effective rows under `services` (`id`, `feature`, `kind` seeded/edited/own, `status`, `off`), and the render result
carries `services` and `retired`. `internal/render/provider_test.go` renders Scorpio, the TMForum API and an own
`contract-management` service and compares the routes and registrations with `k3s/provider.yaml`.

**Bundle.** Revision 38 adds the `serviceTable` question, `protectedServices:` (element templates, `hosts`, `seeds`)
and the composite list keys (`[host, uri, priority]` for routes, `id` for services). Revision 39 adds the
`credentialType` and `serviceReference` rules. Revision 40 follows the chart: Scorpio's database is a prepared one,
so the operator modes no longer write `users.ngb`/`databases.ngb`.

## Operator role (trust-anchor)

The Operator deploys the `trust-anchor` chart through the same load, render, validation, round-trip and export paths as
the connector ([ADR 0048](../doc/adr/0048-config-tool-operator-role.md)). Everything below is data in
`model/1.3.6/bundle.yaml`; `internal/render/trustanchor_test.go` renders it and compares every leaf with
`k3s/trust-anchor.yaml` and `k3s/consent-trust-anchor-components.yaml`, with an exclusion table for the k3s-only
leaves.

| Stage | What the Operator gets |
|---|---|
| Foundations | `org.displayName` (no chart key), `domain.base`, `host.tir`, `host.til`, `host.consentManager`, `host.consentFacade` (each gated on its feature), `ca.privateSecret` (the facade's trust) and `resources.profile` (TIL, consent-manager, facade). `host-collision` covers all four hosts |
| Infrastructure | `postgres` (`bundled`, `cluster` as in k3s, `external` for the TIL only; `bundled` and `cluster` optionally ask for the volume size, `managedPostgres.config.volume.size`, chart default 1Gi) and `certManager` (`cluster`, `external`; the chart has no cert-manager to bundle). `consent-authority-external-postgres` is an error: the consent-manager needs `managedPostgres` |
| Features | `ta.registry` (required, TIR ingress and service name), `ta.onboarding` (TIL ingress), `consent.authority` (consent-manager, facade, OID4VP, network policy, setup Job) and `obs.metrics` (`consent-manager.serviceMonitor` and its scrapers) |
| Secrets | class A: `consent-manager-env` and `consent-manager-signing-keys`, created once by the setup Job. Every other Secret (holder key, OperatorCredential, SMTP, CA, external TLS) is an existing one named by a `secretRef` answer |
| Validation | `charts/trust-anchor/values.schema.json`, copied to `model/1.3.6/chart/` by `make chart-sync` |

The volume size has the new type `quantity`: a whole Kubernetes storage size without leading zeros and with an
optional suffix `Ki`…`Ei` or `k`…`E`, such as `10Gi`.

`dsp.config`, `obs.tracing` and `obs.traceStore` stay `not-offered`: the chart has no `dataSpaceConfig`, tracing or
OTEL keys, which the separate `consent-authority` connector release serves. For the same reason the facade's holder
DID is the question `consent.authority.holderDid`, not a `did.*` foundation: the chart has no identity of its own.

**Class-A secrets.** A feature's `secrets:` entry names a Secret the chart creates itself:

| Field | Meaning |
|---|---|
| `name`, `nameFrom` | The chart's default name and the leaf the chart reads it from; the composed value of `nameFrom` wins |
| `keys`, `purpose` | The Secret's keys and why it exists |
| `class` | `bootstrap` (the only class so far) |
| `neededWhen` | The leaf that must read true for the Secret to exist at all (its consumer) |
| `createdBy` | `{kind: job, switches: [...]}`: the chart creates it while every switch reads true |
| `rotation` | `never` |
| `otherwise` | `user`: when `neededWhen` holds but a switch is off, the user creates it, as a normal requirement |
| `keyRules` | Per key: `{key, nameFrom, when}`. `nameFrom` is the leaf that renames the key; `when` is the leaf that must be true or non-empty for the chart to write the key at all. Each rule needs one of the two, and a key has at most one rule |

Every leaf is read from the composed values, so a hand override wins over a feature render. The entries join
`requirements.Secrets` with `createdBy`, and Review shows them as *created once by the chart's setup Job, never
rotated*. No secret value is ever read or written.

## Overrides and the expert escape hatch

An override is a key kept exactly as written, over whatever the answers render
([ADR 0047](../doc/adr/0047-config-tool-overrides.md)). Core package `internal/overrides` holds the one **layer**: a
`roundtrip.Document` (the loaded file, or an empty document) plus the set of hand paths. There is no second store.
Every override has an origin:

- `loaded`: an unknown or skipped key of the load report. A key removed or replaced leaves that set, and one edited in
  place becomes a hand path.
- `hand`: set in this session through an Advanced row or the Expert editor. A hand path pins like an unknown key
  (`load.Result.Hand` feeds the render's hand edits), so a hand edit of a key the tool writes wins and is listed as a
  `conflict`. US-9.4 resolves conflicts; this version only marks them.

Three ways edit the layer, always as byte patches, so comments and positions survive:

- **Advanced** (each Stage 6 page). `internal/advanced` flattens the feature's `keys` into typed rows: from the chart
  schema where it describes a key, else from the leaves of the chart's `values.yaml` (type from the default,
  description from the `# --` comment). A page leaves out every path the tool writes and everything overlapping one,
  keys a narrower `keys` entry of another feature owns, and keys the secret guard refuses. A typed row goes through
  `Layer.Set`; an object or array row and *Add a key* go through `Layer.SetText`, which keeps the typed YAML verbatim,
  re-indented only.
- **Expert** (⌘E). `Compose(layer, tree)` merges the render's `Nested()` over the layer with `roundtrip.Merge`, so the
  overrides win. The result is the file the editor shows, with the units the render wrote marked owned, and the file
  *Generate* writes ([Generating a values.yaml](#generating-a-valuesyaml)). Saving runs `Replace(layer, text, composed)`: an unchanged text returns the layer byte for byte;
  otherwise the new layer is built from the text, every rendered unit the user left alone (or deleted) is taken back,
  every changed or new unit becomes a hand path, and a key the text dropped leaves the layer. `TestCorpusEditorPath`
  runs the corpus through that path.
- **Review**. The *Overrides* panel lists every override with its origin, line and conflict badge; *Remove*
  (`Layer.Remove`) asks first, then the answers or the chart default apply again.

**Retiring owned keys** ([ADR 0051](../doc/adr/0051-config-tool-values-export.md) § 2). When the layer is the
profile's own source, `Compose` deletes each leaf of an old `# dsc-config:owned` run that the render no longer writes,
and drops a mapping only that deletion emptied (`Composed.Retired`). Only writable bundle paths go, never a hand path
or a pinned leaf, and only in a run whose `source.generated` record still matches its hash (`render.RecordedRuns`). A
run edited outside the tool, one without a record, one below or holding an anchor (an alias would change), one whose
list holds an element neither a chart base element nor in `source.written` (ADR 0046), and one whose deletion would
take a comment dsc-config did not write delete nothing: each leaf that would have gone is reported as the non-blocking
warning `retire-kept` with that reason (`Composed.KeptRuns`), is listed in Review's *Overrides* with origin `kept` so
*Remove* deletes it, and the run keeps its old record. An emptied parent that carries a user comment stays as `{}`.
The render, the Expert view and Review's list all compose over the same retiring layer. Opening a profile does not
seed answers whose leaves all sit in recorded runs (`render.OpenAnswers`).

**Refusals.** Every refused edit is a `RefusalError{Path, Reason}`; the server answers 422 with
`{path, reason, message}` and the UI shows one sentence per code: `alias-path`, `merge-key`, `duplicate-key`,
`unsupported-scalar`, `anchor-in-use`, `not-mapping`, `invalid-yaml`, `multi-document`, `secret-key`,
`outside-feature`, `owned-key` (an Advanced path that overlaps a written path; use the Expert editor), `flow-context`
and `schema`.

**Secret guard.** The bundle's `overrideGuard:` names the leaves no hand override may set: `secretKeyPatterns` (final
key), `secretPaths` (path globs: `*` one segment, `**` any number, `[*]` any element), `secretEnvNames` with
`secretEnvMaps` (env entries and env maps), and `referenceKeys`, which name a Secret or a key in one and win over the
rest. `Set`, `SetText` and `Replace` refuse such a value with `secret-key`; set it through a Secret reference instead.
Loaded values stay as loaded, and no override value reaches a log line or the profile. A secret inside a string that
embeds JSON or YAML is out of reach. `internal/model/guard_test.go` pins the verdicts over the corpus.

**Schema.** `overrides.Check` composes, validates against the embedded chart copy (see [Chart versions](#chart-versions)
and `make chart-sync`) and turns errors into `overrides.<path>` findings with `overrides.Findings`. The render response,
the Expert endpoints and the CLI share it. Review lists them with a link to the Expert editor, which marks the line.

**Endpoints.**

| Endpoint | Does |
|---|---|
| `POST /api/advanced` | a feature's Advanced rows with value and origin |
| `GET /api/overrides` | the layer's listing: `path`, `origin`, `line`, `value` preview, `conflict` |
| `POST /api/overrides` | one Advanced edit: `value` for a typed row, `yaml` for text kept as typed |
| `DELETE /api/overrides?path=` | removes one override |
| `POST /api/expert` | the composed text, its `sha256`, the owned lines and the schema findings |
| `PUT /api/expert` | `Replace` with the editor's text; 409 with the fresh text when `baseSha256` is stale |
| `POST /api/validate` | validates an uploaded file against the bundle's embedded schema |

An edit that names no loaded file while the session holds one (or another chart's hand edits) answers 409 with reason
`replaces-layer` until it is sent again with `replaceLoaded: true`.

**Persistence.** The profile never copies overrides (ADR 0025). Hand overrides persist through the written values file
([Generating a values.yaml](#generating-a-valuesyaml)), and a reopened file brings them back as `loaded` overrides.
Until it is generated, saving a profile with hand overrides adds the note "N hand-made overrides live only in this session until the values file is written", and Start (or
Review's root picker) asks before a load or a profile open drops them.

**Bundle.** Revision 41 adds `overrideGuard:`; revision 42 adds `secretEnvNames`' `*_PASS` and `secretEnvMaps`.

## Generating a values.yaml

The written file is `overrides.Compose(layer, tree)` plus a header, the owned markers and their group lines
([ADR 0051](../doc/adr/0051-config-tool-values-export.md)). Core package `internal/export` lays them and writes
through `internal/roundtrip`, so a new file and an existing one take the same path. Review's *Generate*,
`dsc-config generate -o` and the preview of `POST /api/render` produce the same bytes for the same profile and layer,
and `internal/cli/generate_agreement_test.go` pins it.

```yaml
# Generated by dsc-config dev for chart 10.16.0 from provider.dscprofile.yaml — profile hash sha256:999c4e4de05937df
# Keys under a "dsc-config:owned" marker are re-rendered on every save.

decentralizedIam:
  vcAuthentication:
    vcverifier:
      deployment:
        verifier:
          # dsc-config:group Trust Anchor TIR address
          # dsc-config:owned dataspace.tirAddress
          tirAddress: https://tir.example.org/
          # dsc-config:group Organization DID
          # dsc-config:owned did.value
          did: did:web:example.org
          # dsc-config:end
          supportedModes: ["byValue", "byReference"]
```

**Header.** Tool version (`dev` for a local build), the *bundle* version (the chart it was written for), the profile's base name, never a path,
and the profile hash: `sha256:` plus the first 16 hex digits of the SHA-256 of the profile as rendered, with `source`
cleared, so recording the write does not change it. No timestamp: equal input gives equal bytes, and generating onto
the output again gives the same file.

**Markers and groups.** A values file cannot be reordered by feature, because a key's place is its chart path. A
*group* is one run of adjacent rendered sibling units with the same answer ids:

- `# dsc-config:group <label>` is the group's comment: the bundle label of its first id, else the feature title,
  else the id.
- `# dsc-config:owned <ids>` lists every answer id rendered in the run, sorted (a `const` target lists its
  foundation). It sits on the run's first key, never on a parent, and never on a list element.
- `# dsc-config:end` closes a run whose next sibling the tool did not write, so that key reloads as *unknown*.

The writer replaces only its own contiguous tool lines; a comment above them is never touched. Keys follow `Merge`'s
sorted order, the order the Expert view shows.

**An existing file.** The layer is the output file when it exists, else the profile's source, else an empty
document. Rendered units are overwritten; a leaf the render no longer writes is retired as described in
[Retiring owned keys](#overrides-and-the-expert-escape-hatch), only in a run whose `source.generated` record still
matches, else it is kept and reported as `retire-kept`. In a recorded run edited in an editor, every unit generate
rewrites with the profile's value is reported as the non-blocking warning `overwrite-edited`
(`Composed.Overwritten`; the CLI prints it, Review lists it with the other findings) until US-9.4 adds the per-key
choice. The warning is per run, so it also lists a unit of that run rewritten only because its answer changed. A unit outside every recorded run is overwritten by its answer without that warning. Unknown,
recognized and hand-set keys, user comments, order, anchors, quoting, CRLF and the BOM are never touched. A question
nobody answered writes no key, so the chart default stays in force.

**Why a cleared answer stays cleared.** Opening a profile seeds an answer from the file only when one of its leaves lies
outside every recorded run (`render.OpenAnswers`, ADR 0051 § 8). A recorded run was written together with the profile,
so an answer the profile lacks was cleared on purpose and is not seeded back. Its leaf goes with the next generate, or,
when the run was edited since, stays until Review's *Remove* deletes it: the open-profile response lists those ids as
`heldAnswers`, Review shows them as a notice, and the CLI prints one stderr line. A first load, a hand-written file and
a values file loaded without its profile seed as before.

**The profile after a write.** `source` becomes the written file's base name, root and SHA-256, plus `written` (the
table elements written, ADR 0046) and `generated`, one `{path, sha256}` per marker run:

```yaml
source:
  file: values.yaml
  root: ""
  sha256: <hex>
  generated:        # the marker runs generate laid: hashes, never values
    - {path: decentralizedIam.vcAuthentication.vcverifier.deployment.verifier.tirAddress, sha256: <hex>}
```

Only generate writes `generated`; a save carries it over and a new load drops it. The
[export bundle](#the-export-bundle) always writes the profile. Writing the values file alone repoints `source` only when the
output is the profile's source, or the profile has none and the output sits in its directory. Any other output, and
stdout, leave the profile alone with a note naming the source that stays. The profile written is the profile as
rendered, seeded answers included, so its `profile.Hash` equals the header's.

**CLI.** `dsc-config generate -p <profile> -o <file>` composes over an existing `-o` and warns when it is not the
profile's source: its markers count, its records and answers do not, so it retires nothing. Details under
[Running](#running).

**GUI.** Review's *Generate* writes the [export bundle](#the-export-bundle). It is enabled once the gate ran on the
current answers, nothing blocks, a folder is given and the render has named the files. The folder defaults to the
profile's, else the directory of the latest recent profile; the panel lists the three file names. Overwriting the
loaded file asks first. The *YAML* pane shows the values file with owned lines highlighted and its diff against what
was loaded.

| Endpoint | Does |
|---|---|
| `POST /api/render` | also returns `values` (the bytes generate writes onto a new path or the loaded file), `valuesDiff` against the loaded file, the `owned` line ranges and `bundleNames` (`values`, `profile`, `nextSteps`) |
| `POST /api/generate` | the render body plus `profilePath` and exactly one absolute target: `output` writes the values file alone, `dir` the export bundle; `overwrite` replaces a foreign profile or `NEXT_STEPS.md` in `dir`. Runs the gate and writes atomically |

`POST /api/generate` answers `{path, retired, findings, profileUpdated, sourceSha256, profile, note}`; with
`profileUpdated` the UI adopts the returned profile and load. A bundle write always has `profileUpdated` and adds
`files` (one `{kind, path, action}` per file, `action` `created` or `replaced`) and `profilePath`, the session's
profile from now on. A blocking gate gives 422 with the findings. 409 refuses an existing file that is not the loaded
source (`reason: output-exists`, the UI offers *Open…*), any existing values file while the profile is unsaved, a
loaded file changed on disk, and a loaded file of another chart. In bundle mode, 409 `reason: bundle-exists` with
`paths` lists a foreign profile or `NEXT_STEPS.md`, and the UI's *Replace* retries with `overwrite: true`.

### The export bundle

*Generate* in the GUI and `generate -p <profile> --output-dir <dir>` write three files into one existing directory
([ADR 0052](../doc/adr/0052-config-tool-export-bundle.md)). `export.BundleNames` names them, so both front ends agree:

| File | Name |
|---|---|
| values | the base name of the profile's `source.file`, else `values.yaml` |
| profile | the base name of the session's profile, else `<releaseName or connector>.dscprofile.yaml` |
| next steps | `NEXT_STEPS.md`, whose first line `<!-- dsc-config:next-steps <profile name> -->` names its profile |

**The profile always sits beside its values.** It is written every time, byte for byte what Save writes for the same
state (`profile.Prepare`), with `source` naming the values file beside it as
[above](#generating-a-valuesyaml). A directory other than the profile's own is a *save-as*: the old profile and its
values stay as they are. In the GUI the new profile becomes the one in use and enters the recent list; the CLI leaves
the `-p` profile unchanged and names the new one on stderr. An unsaved GUI session needs no Save first; the bundle's
profile becomes its profile.

**Existing files.**

| In the directory | Handling |
|---|---|
| the loaded source | replaced; the GUI asks first |
| the session's own profile | replaced without a prompt, as Save does |
| the bundle's own `NEXT_STEPS.md` | replaced without a prompt |
| another values file | refused (`output-exists`); `overwrite` does not lift it |
| another profile, or a foreign `NEXT_STEPS.md` | refused (`bundle-exists`) until `overwrite` / `--overwrite` |

A `NEXT_STEPS.md` is the bundle's own when its marker names this bundle's profile and that profile is the session's or
does not exist yet, so regenerating into the same directory never prompts. **Hand edits to `NEXT_STEPS.md` are lost
on the next Generate**; edit the profile instead. In an unsaved session (GUI only) nothing in the directory counts as
the session's: an existing values file is refused even with `overwrite` (save the profile beside the loaded file
first, or choose another folder), and any existing profile or `NEXT_STEPS.md` is `bundle-exists`.

**All or nothing.** Every target is checked before the first write, and an existing values file again just before
it. The files are written atomically in the order `NEXT_STEPS.md`, values, profile, since the profile records the
values file's SHA-256. A failure removes the files the call created and restores the ones it replaced, and the
session stays as it was. The report lists each file with its kind and `created` or `replaced`.

**`NEXT_STEPS.md`** (core `internal/nextsteps`, first cut; [US-7.3](../doc/config-tool/USER_STORIES.md#epic-7--output-and-handover)
extends it) is deterministic Markdown with no timestamp, no absolute path and never a secret value:

1. a header naming the tool version, the model bundle and the profile;
2. the Secrets to create, with namespace, name, keys and purpose, and separately the ones the chart creates;
3. the missing cluster prerequisites with their install commands. Without a scan (always so in the CLI) each
   dependency in mode `cluster` is listed as *verify it is installed*;
4. `helm upgrade --install <release> <chartRef> --version <chartVersion> -n <namespace> --create-namespace -f <values
   file>`, to run from the bundle's directory. `chartRef` is bundle data; unanswered parts stay placeholders such as
   `<namespace>`.

## Try it locally

The fourth S0 card produces the values of the [Quick Start](../doc/deployment-integration/local-deployment/LOCAL.md#quick-start):
three releases, in the order `k3s/deploy.sh` installs them. The tool only writes the values files; the namespaces,
operators, CA and infrastructure the Quick Start applies first, and the install itself, stay with the Quick Start.

| Release | Namespace | Chart | File | Same values as |
|---|---|---|---|---|
| `trust-anchor` | `trust-anchor` | `trust-anchor` | `trust-anchor.yaml` | [`k3s/trust-anchor.yaml`](../k3s/trust-anchor.yaml) |
| `provider` | `provider` | `data-space-connector` | `provider.yaml` | [`k3s/provider.yaml`](../k3s/provider.yaml) |
| `consumer` | `consumer` | `data-space-connector` | `consumer.yaml` | [`k3s/consumer.yaml`](../k3s/consumer.yaml) |

The card opens a prerequisite screen: what the trial needs (a local cluster, kubectl and Helm, the Quick Start's
setup, and memory, with a link to [Sizing](../doc/deployment-integration/roles/PREREQUISITES.md#sizing) rather than a
figure) and what it gives. *Generate the three configurations* lands on Review, which shows "Local trial" with a
**Development** badge and lists each release with namespace, `chart@version`, file, source and its values (collapsed).
Stages Target to Configuration are marked skipped (–); choosing one offers *Start a new configuration*. The trial is
fixed, so Save (rail button, Review action and ⌘S) is disabled. *Write files* takes an absolute, existing directory,
by default the one of the latest recent profile.

`dsc-config generate --trial [--output-dir <dir>]` does the same without the GUI (`.` by default); `--trial` excludes
`--profile` and `--output`. It prints one line per written file and the Quick Start link.

**The values are bundled, not rendered** ([ADR 0026](../doc/adr/0026-config-tool-local-trial.md)): the renderer that
turns answers into values does not exist yet. `trial/` holds the descriptor `trial.yaml` and byte-identical copies of
the three `k3s/` files, because `go:embed` cannot reach above the module. A test fails when they drift, or when a
release's `chartVersion` differs from its `charts/*/Chart.yaml`; `make trial-sync` copies the `k3s/` files over them. Each output is the bundled file behind the generated header (profile
`local-trial`) and a two-line development banner naming chart, version and source file. All three files reopen with
*Open values.yaml* against their own chart: every header carries its target's bundle version, and a bundle version
names one chart ([ADR 0048](../doc/adr/0048-config-tool-operator-role.md), amending ADR 0026 §6).

**Nothing is overwritten.** If any of the three files exists, symlinks included, none is written: the CLI fails and
`POST /api/trial/write` answers 409, both naming every existing file. A failure halfway removes the files the run
created.

**Production warnings** are a fixed list in `internal/trial/warnings.go` until Epic 6 validates values: self-signed
certificates, chart-deployed databases, `127.0.0.1.nip.io` host names, `tlsTrustAll`, the example identities, the
published keystore password, the local squid proxy and laptop memory limits. Review lists them as "Production
warnings (N)" with the releases each applies to, and the CLI prints them to stderr as `warning:` lines on every run,
before writing, so a refused run shows them too. Neither can hide them. Each warning carries evidence, a text in the
bundled values or a chart default, and a test fails when a release no longer contains it.

`GET /api/trial` returns the releases with their rendered values and the warnings; `POST /api/trial/write` takes
`{"dir": "<absolute path>"}` and answers 201 with the written files, or 422 for a relative or missing directory.

`TestRenderedValuesTemplate` runs `helm template` on each output against the repo's chart. It skips without `helm` on
`PATH` or without the charts' dependencies; `DSC_CONFIG_REQUIRE_HELM=1` turns the skip into a failure, as in the CI
job `trial-render`. To run it locally, add the Helm repositories listed in the *Add Helm repositories* step of
[`pre-release.yml`](../.github/workflows/pre-release.yml), then, from the repository root:

```shell
helm dependency update charts/data-space-connector
helm dependency update charts/trust-anchor
cd config-tool && DSC_CONFIG_REQUIRE_HELM=1 go test ./internal/trial -run TestRenderedValuesTemplate
```

`TestPresetsRender` (`internal/gate`) applies every role preset, renders it and runs the three layers; an error finding
is a bundle bug. It renders the chart named by `DSC_CONFIG_CHART_DIR_<CHART>` (for example
`DSC_CONFIG_CHART_DIR_TRUST_ANCHOR`), else the checkout's. CI pulls the bundles' pinned versions there, and under
`DSC_CONFIG_REQUIRE_HELM=1` a `render-chart-version` warning fails the test. `DSC_CONFIG_PRESET_OUT=<dir>` writes each
preset's composed values as `<role>.yaml`, which CI then passes to `dsc-config validate`.

## Chart versions

Each supported chart version has a question-model bundle in `model/<version>/bundle.yaml`,
embedded into the binary. Its directory name and `version` must be strict `MAJOR.MINOR.PATCH`
semver, checked and ordered with Helm's own library (`Masterminds/semver`). `GET /api/model`
groups the versions by the bundle's `chart`, and the Target stage offers only the selected chart's.
Per chart, the highest release is the default; a pre-release becomes the default only when that
chart has no release bundled. The layout holds one bundle per version, and `model.Versions` refuses two
charts sharing a version: [chart detection](#loading-a-valuesyaml) resolves a header's version across
all charts, so a shared version would pick one silently.

A bundle's `recognize:` list maps chart keys back to answers when an existing `values.yaml` is
opened (ADR 0024). Each rule has an exact `path`, an `answer` id, a `stage`, a `kind` (`toggle`
for a `!!bool`, `value` for any scalar) and, on `value` rules only, an optional `pattern` with
one capture group. Rules that share an answer must agree on its `stage` and `kind`. A bundle with
an unknown key, an invalid rule or a duplicate path fails to load, and a test checks every
shipped rule path against the chart's `values.yaml`.
`topLevelKeys` lists the chart's top-level values keys, by which a load finds values wrapped
under another chart's key. When it is set, every rule must start with one of them, and a test
keeps the latest bundle's list equal to the chart's `values.yaml`.
`revision` (a positive integer, required) counts changes to a bundle within one chart version.
A profile records `chart`, `version` and `revision` of the bundle it was built with (ADR 0025 §6).
`features:`, `roles:` and `roleMatrix:` hold the [role presets](#roles).
`foundations:` holds the [cross-cutting answers](#foundations-stage-3) and the chart keys they reach.
`roles:` rate the features of `features:`, and `roleMatrix:` needs `roles:`.
Two charts are shipped: `data-space-connector` (`model/10.16.0/`) and `trust-anchor` (`model/1.3.6/`, the
[Operator role](#operator-role-trust-anchor)). A bundle version is the chart version the bundle serves, not the
chart at HEAD (`10.16.0` serves chart 10.24.6, `1.3.6` serves 1.5.6); a change bumps `revision`, not the directory.
The two numbers differ, so no directory per chart is needed ([ADR 0048](../doc/adr/0048-config-tool-operator-role.md)).

Next to each bundle, `model/<version>/chart/` holds the `values.yaml`, `values.schema.json` and
`Chart.yaml` of the chart **at HEAD**, not of that chart version, plus `VERSION`, the `version:` of that `Chart.yaml`, so
`model.ReadChartKeys` works on the copy at runtime. `make chart-sync` refreshes them and a test fails when they drift ([ADR 0047](../doc/adr/0047-config-tool-overrides.md)).
`internal/validate` checks the composed values, coalesced over that `values.yaml` as Helm does (`null` deletes), against
the schema; each error names its path and line. The errors become `overrides.<path>` findings in Review. They block
generate unless the file's header names another bundle than the one it was loaded with; then they warn and name
`VERSION`, the bundle used and the header's bundle. The header's `chartVersion` stays a bundle version.
