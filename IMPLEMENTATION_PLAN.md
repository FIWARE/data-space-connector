# Implementation Plan: [E4 Infrastructure] US-4.4 — Recommend the install command for a missing prerequisite

## Overview
For each cluster-wide Stage 4 dependency (`certManager`, `postgres`, `mongo`) the bundle gains an `install:` block
(upstream repo, chart, pinned version, release, namespace, `--set` values, a "why outside this release" line). A
core package lists the prerequisites that are missing: the mode is `cluster` and the scan did not find the
controller, or there was no scan. Stage 4 shows the exact command with a copy button, and the same list is exposed
for NEXT_STEPS.md. Nothing in this path runs a command or writes to a cluster. *Run this for me* (iteration 2,
US-10.1) stays a seam.

Decisions fixed here (the step agents must not reopen them):
- **The command is composed from structured data, not hand-written.** The bundle carries the structured fields.
  One Go function, `model.InstallSpec.Commands`, turns them into the two lines `helm repo add …` and `helm install
  …`. The format has one source, and iteration 2 can hand the same spec to the Helm SDK without parsing a string.
- **The doc is the reference.** A test composes every bundle command and asserts that it appears verbatim in
  `doc/deployment-integration/roles/PREREQUISITES.md` § *Installing the operators once*, after joining `\`
  continuations and collapsing whitespace. The namespace placeholder is rendered as `<your_namespace>`. That
  asserts the versions, and the repo, chart, release and flags along with them.
- **Version drift exists today:** `charts/data-space-connector/Chart.yaml` pins cert-manager `v1.21.3`, but
  PREREQUISITES.md says `v1.21.2`. The bundle and the doc use `v1.21.3`. A second assertion compares the bundle with
  the `Chart.yaml` dependencies the umbrella chart lists directly (`cert-manager`, `community-operator`). It is
  skipped when `Chart.yaml`'s `version` differs from the bundle's `version`, because a bundle stays pinned to its
  chart version. postgres-operator 1.15.1 comes in through `decentralizedIam` and is covered by the doc check only.
- **The missing signal** comes from the scan probe in the dependency's `detect.probe`. A prerequisite is missing
  when it is visible (all its `features` are on), its mode is `cluster`, and its probe is not `found` with a
  controller seen that this release does not own (`cluster.Finding.OwnRelease == false`). A controller the release
  installed itself does not count: switching to `cluster` turns that subchart off, so the upgrade removes it. This
  is the same distinction `internal/detect` makes (`isOwnController` suggests `bundled`). The reason is one of these:
  - `notScanned`: no scan, or the cluster was unreachable.
  - `notFound`.
  - `noController`: CRDs are served but no controller Deployment was seen.
  - `ownRelease`: every controller seen belongs to this release and goes away when it switches to `cluster`.
  - `unknown`: the probe was denied or failed.

  `bundled` and `external` never produce a recommendation.
- **The scan stays session state in the UI** (ADR 0028). The UI sends the profile and the last `cluster.Result` to a
  new `POST /api/prerequisites`. The CLI and NEXT_STEPS call the core with `nil` and get `notScanned`.

## Steps

### Step 1: Bundle `install:` data, model types, PREREQUISITES.md commands and the sync test
- `config-tool/internal/model/install.go` (new):
  - `type InstallSpec struct { Repo, RepoURL, Chart, Version, Release, Namespace string; Set []string; Why, Doc
    string }`. The yaml keys are `repo`, `repoURL`, `chart`, `version`, `release`, `namespace`, `set`, `why`,
    `doc`.
  - `Dependency` gains `Install *InstallSpec` (`yaml:"install"`).
  - `func (s InstallSpec) Commands(namespace string) []string` returns exactly two lines. The first is `helm repo
    add <repo> <repoURL>`. The second is `helm install <release> <repo>/<chart> --version <version> --namespace
    <namespace> --create-namespace`, followed by ` --set <v>` for each entry of `set`, in order.
  - Each `set` entry may use the single reserved ref `{{ .target.namespace }}`. When `namespace` is empty it
    renders as the named constant `NamespacePlaceholder = "<your_namespace>"`. Any other template content fails
    validation, so no general template engine is needed. Quote `*` the way the doc does (`operator.watchNamespace="*"`).
- Validation in the existing bundle validation path (`compileInfrastructure` or the `Dependency` checks), with a
  table-driven test in `internal/model/install_test.go`:
  - every field except `set` is required;
  - `repoURL` is `https://`;
  - `doc` is a repo-relative path with an anchor, like the dependency's other `doc` fields;
  - `install` is allowed only on a `clusterWide` dependency that has a `cluster` mode;
  - every `clusterWide` dependency with a `cluster` mode must carry `install`;
  - a `set` entry is `key=value` and uses no ref other than `target.namespace`.
- `config-tool/model/10.16.0/bundle.yaml`:
  - Document the `install` field in the header comment block next to `detect`.
  - Add `install:` to the three dependencies:
    - `certManager`: repo `jetstack`, `https://charts.jetstack.io`, chart `cert-manager`, `v1.21.3`, release and
      namespace `cert-manager`, set `crds.enabled=true`.
    - `postgres`: repo `postgres-operator-charts`,
      `https://opensource.zalando.com/postgres-operator/charts/postgres-operator`, chart `postgres-operator`,
      `1.15.1`, release and namespace `postgres-operator`.
    - `mongo`: repo `mongodb`, `https://mongodb.github.io/helm-charts`, chart `community-operator`, `0.13.0`,
      release and namespace `mongo-operator`, set `operator.watchNamespace="*"` and
      `database.namespace={{ .target.namespace }}`.
  - Each `why` is one line on cluster-wide ownership. For example, for certManager: "cert-manager owns cluster-wide
    CRDs and webhooks; a second release that installs it fails on the resources the first one owns."
  - Each `doc` is `doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once`.
  - Bump `revision` 22 → 23.
- `doc/deployment-integration/roles/PREREQUISITES.md` § *Installing the operators once*:
  - Keep the Postgres block. Add a cert-manager block and a MongoDB block in exactly the composed form, one
    `helm repo add` line and the `helm install` line wrapped with `\`. Use `<your_namespace>` for the connector's
    namespace and one sentence on `database.namespace`, linking to LOCAL_MARKETPLACE.md#mongodb.
  - Change the cert-manager version in § *cert-manager* from `v1.21.2` to `v1.21.3`.
- `doc/deployment-integration/roles/provider/LOCAL_MARKETPLACE.md` § *The operator, for a MongoDB deployed by the
  chart* already prints the community-operator command (lines 55-59, `--version` before `-n mongo-operator`). It
  stays there, because it explains the `database.namespace` choice in place, but it is rewritten in the composed
  form (`--namespace`, flag order as `Commands` emits it). The sync test covers it too, so no copy goes untested.
- `config-tool/internal/model/prerequisites_doc_test.go` (new):
  - Locate the repo root the way `internal/render/provider_test.go` does.
  - A table of doc sections that print install commands: (`PREREQUISITES.md`, `### Installing the operators
    once`, all three dependencies) and (`provider/LOCAL_MARKETPLACE.md`, `#### The operator, for a MongoDB deployed
    by the chart`, `mongo`). For each, extract the `shell` fences between that heading and the next heading of the
    same or a higher level, then normalize them (join `\`+newline, collapse whitespace).
  - For each row and each of its dependencies, assert every composed line is contained in the normalized text.
    A further assertion fails if any `helm install … <repo>/<chart>` line for a bundle chart appears in either
    section without matching the composed form, so a stale second copy cannot hide next to a correct one.
  - Add the `Chart.yaml` assertion described in the overview, skipped when the chart version differs.
- **Acceptance:** `go test ./internal/model/...` is green. Changing a version in either the bundle or the doc fails
  the test. `make lint` is green. `.github/scripts/check-links.sh` passes on the edited doc, if Docker is available.

### Step 2: Core package `internal/prerequisites` (the missing list, for Stage 4 and NEXT_STEPS)
- `config-tool/internal/prerequisites/prerequisites.go` (new). Package doc: "lists the cluster-wide prerequisites to
  install before the connector (US-4.4); never runs or writes anything."
  - `type Reason string` with the constants `ReasonNotScanned`, `ReasonNotFound`, `ReasonNoController`,
    `ReasonOwnRelease` and `ReasonUnknown` (JSON values `notScanned`, `notFound`, `noController`, `ownRelease`,
    `unknown`).
  - `type Prerequisite struct { Dependency, Title string; Reason Reason; Probe string; Install model.InstallSpec;
    Commands []string }`, with JSON tags. `Install` is the structured spec, the seam a later `Run` (US-10.1)
    consumes. `Commands` is what is shown and copied.
  - `func Missing(b model.Bundle, p profile.Profile, scan *cluster.Result) []Prerequisite` returns the list in
    bundle order. It applies the rule from the overview:
    - it skips a dependency without `install` and one that is hidden by an off feature. The only Go helper today
      is the unexported `featuresOn` in `internal/check/check.go`, and this package may not import `check`. Move
      it: add `func (p Profile) FeaturesOn(ids []string) bool` to `internal/profile` (one-line GoDoc, unit test in
      `profile`), make `check` call it and delete `featuresOn`, then use it here. Do not copy the logic;
    - the mode comes from `p.Infrastructure[dep].Mode`;
    - the probe comes from `scan.Probes` by `Detect.Probe`. Present means some `Finding` with
      `Kind == cluster.KindController` and `!OwnRelease`. Otherwise, if `ControllerSeen()` (only own controllers),
      the reason is `ownRelease`; if the probe is `found` with no controller, `noController`;
    - the namespace comes from the profile's target namespace and falls back to the placeholder.
  - The package imports `model`, `profile` and `cluster` only. It must stay off `net/http`, and
    `internal/layering_test.go` must pass. `internal/detect` already imports `cluster`, so this is allowed.
- `config-tool/internal/prerequisites/prerequisites_test.go`: one table over the bundle `model/10.16.0` (loaded via
  the embedded model, as the `internal/detect` tests do), covering:
  - each dependency × {bundled, cluster, external, unset};
  - scan nil, unreachable, notFound, found with a foreign controller, found with only this release's controller
    (`ownRelease`), found with both an own and a foreign controller (present), found without a controller, denied,
    failed;
  - mongo with `market.local` off, which is hidden and yields no entry;
  - the namespace present or absent in the mongo command;
  - the exact `Commands` strings for all three dependencies.

  Add a test that `Missing` performs no I/O: the inputs are plain values, so asserting deterministic output for
  equal inputs is enough.
- NEXT_STEPS seam: US-7.3 has not landed. `Missing` is the exported list it will render under *prerequisites to
  install*, next to `requirements.Secrets`. Write no NEXT_STEPS.md file here.
- **Acceptance:** `go test ./...` and `make lint` are green, and the layering test passes.

### Step 3: `POST /api/prerequisites` and the UI API client
- `config-tool/internal/server/prerequisites.go` (new):
  - `POST /api/prerequisites`, registered in `api.go` next to `/api/infrastructure`, behind the existing token
    auth.
  - The request is `{profile, scan}`. `scan` is an optional `cluster.Result`; decode it strictly and with the same
    size limit the other POST handlers use. Follow `handleRender` for decoding and resolving the bundle of the
    profile's chart version.
  - The response is `{prerequisites: [...]}` from `prerequisites.Missing`. Return an empty array, never `null`.
  - The handler only computes: no kube client, no exec, no outbound transport.
- `config-tool/internal/server/prerequisites_test.go`: table-driven cases:
  - cluster mode without a scan returns the certManager entry;
  - a scan with the controller found returns an empty list;
  - a bad body returns 400;
  - a missing token returns 401.
- `config-tool/ui/src/api/prerequisites.ts` + `prerequisites.test.ts`:
  - typed `Prerequisite`, `Reason` and `InstallSpec`, plus `fetchPrerequisites(profile, scan?)` through the
    existing `client.ts`;
  - a test with the mocked fetch, following `scan.test.ts`.
- **Acceptance:** `go test ./internal/server/...` and `npm test` are green.

### Step 4: Stage 4 recommendation panel with copy button and run seam
- `config-tool/ui/src/chrome/CopyButton.tsx` (new, one-line JSDoc):
  - copies a string via `navigator.clipboard.writeText`;
  - shows a transient "Copied" status in an `aria-live="polite"` region;
  - if the clipboard API is missing or rejects, selects the command text and says "Press Ctrl+C to copy" (or the
    platform's equivalent);
  - named constant for the status timeout.
  - Test it in `CopyButton.test.tsx` with a mocked clipboard (success and rejection).
- `config-tool/ui/src/stages/PrerequisitePanel.tsx` (new), rendered inside `DependencyCard` in
  `ui/src/stages/Infrastructure.tsx` below the mode choice, when the response holds an entry for `dep.id`. It shows:
  - the upstream chart (`repo/chart`, linking `repoURL`) and the pinned version;
  - the commands in one `<pre><code>` block with one `CopyButton` for both lines;
  - the bundle's `why` line, and a doc link through the existing `links.ts` helper;
  - a reason line from UI copy keyed by `Reason`, for example "The cluster scan did not find it.", "No cluster scan
    has run; if it is already installed, ignore this." or, for `ownRelease`, "The operator found is installed by
    this release and goes away when you switch to cluster.";
  - the fixed note: "dsc-config never runs this command. It is yours to run before installing the connector."
  - All copy goes in `ui/src/stages/infrastructureText.ts` as named constants.
- Run seam: `PrerequisitePanel` takes an optional `onRun?: (p: Prerequisite) => void`. It renders a *Run this for
  me* button only when `onRun` is given, and Stage 4 never passes it in iteration 1. Add a test that asserts no run
  button is rendered.
- Fetching: in `Infrastructure.tsx`, call `fetchPrerequisites` with the current profile (the same builder the
  render call uses) and `currentScanResult(...)`. Fetch whenever the infrastructure choices, the features, the
  target namespace or the scan change, with a stale-response guard as in the existing effects. A fetch error shows
  nothing and does not block the stage.
- Tests in `PrerequisitePanel.test.tsx` and an extension of `Infrastructure.test.tsx`:
  - postgres `cluster` without a scan shows the command with `--version 1.15.1`;
  - `bundled` shows no panel;
  - the copy button copies both lines joined by `\n`;
  - the mongo command contains the target namespace;
  - the reason line differs per reason (table-driven).
- **Acceptance:** `npm test`, `make ui`, `make test` and `make lint` are green. A manual check with `make build`
  and Stage 4 in `cluster` mode shows the panel. No request leaves 127.0.0.1.

### Step 5: Documentation: README, ADR 0029, AGENTS.md
- `config-tool/README.md`:
  - a new subsection *Missing prerequisites* under *Infrastructure (Stage 4)*, after *Cluster detection*. It covers
    when a recommendation appears (the reason table), that the command is composed from the bundle's `install:`
    block, that the tool never runs it, and the doc-sync test;
  - document `install:` in § *The `infrastructure:` and `ingresses:` sections*;
  - list `POST /api/prerequisites` wherever the API endpoints are listed.
- `doc/adr/0029-config-tool-prerequisite-recommendations.md` (status Accepted, same format as 0028), covering:
  - structured spec vs. a literal command string, with the reason given in the overview;
  - the doc as reference and the test that enforces it;
  - the missing rule and its reasons;
  - the scan stays session state, sent with the request;
  - no execution, and the `onRun` / `InstallSpec` seam for US-10.1.

  Add it to `doc/adr/README.md`.
- `doc/config-tool/USER_JOURNEY.md` § Stage 4: add a short paragraph or a pointer if the stage text does not yet
  mention the recommendation. Keep it to wording, no new design.
- `AGENTS.md`: change the US-4.4 line from *planned* to *shipped*, naming `internal/prerequisites`,
  `model.InstallSpec`, the doc-sync test file and `POST /api/prerequisites`.
- **Acceptance:** `.github/scripts/check-links.sh` passes, if Docker is available. `make test` and `make lint` are
  green.
