# 0029 - Recommend the install command of a missing prerequisite from a structured bundle spec, checked against the doc, and never run it

**Status:** Accepted
**Date:** 2026-12-01
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/USER_JOURNEY.md`](../config-tool/USER_JOURNEY.md#stage-4--infrastructure)

## Context

US-4.4 (#134) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md) asks Stage 4 to recommend the exact upstream install
command when a cluster-wide prerequisite is missing, with a copy button, and to say that the tool never runs it.
*Run this for me* is iteration 2 (US-10.1). The three cluster-wide dependencies of Stage 4 are `certManager`, `postgres`
and `mongo` ([ADR 0026](0026-config-tool-infrastructure-modes.md), [ADR 0027](0027-config-tool-databases.md)). Their
mode `cluster` turns the operator subchart off and assumes that someone installed it once, outside every connector
release.

The commands already exist by hand in
[PREREQUISITES.md § Installing the operators once](../deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once).
They had drifted: `charts/data-space-connector/Chart.yaml` pins cert-manager `v1.21.3`, and the doc said `v1.21.2`.
The scan of [ADR 0028](0028-config-tool-cluster-scan.md) says whether a controller runs and which release owns it. The
scan stays UI session state.

## Decision

### 1. A structured spec, composed into the command

A cluster-wide dependency with a `cluster` mode carries an `install:` block in the bundle:

```yaml
install:
  repo: jetstack
  repoURL: https://charts.jetstack.io
  chart: cert-manager
  version: v1.21.3
  release: cert-manager
  namespace: cert-manager
  set: [crds.enabled=true]
  why: cert-manager owns cluster-wide CRDs and webhooks; ...
  doc: doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once
```

`model.InstallSpec.Commands(namespace)` is the only place that turns it into text: `helm repo add <repo> <repoURL>` and
`helm install <release> <repo>/<chart> --version <version> --namespace <namespace> --create-namespace [--set ...]`.
The only template a `set` entry may hold is `{{ .target.namespace }}`. It renders as the connector's namespace, or as
`<your_namespace>` while that is unknown. Model validation requires the block on every cluster-wide dependency
with a `cluster` mode and refuses it anywhere else. It also requires every field except `set`, refuses whitespace in
every field except `why`, and requires an `https://` repo URL and a doc link with an anchor.

| Dependency | Chart | Version | Release / namespace |
|---|---|---|---|
| `certManager` | `jetstack/cert-manager` | `v1.21.3` | `cert-manager` |
| `postgres` | `postgres-operator-charts/postgres-operator` | `1.15.1` | `postgres-operator` |
| `mongo` | `mongodb/community-operator` | `0.13.0` | `mongo-operator` |

### 2. The doc is the reference, and a test enforces it

`internal/model/prerequisites_doc_test.go` composes every bundle command with the placeholder namespace.
`TestInstallCommandsInDoc` asserts that each command appears verbatim in a shell block of PREREQUISITES.md
§ *Installing the operators once*, after it joins `\` continuations and collapses whitespace. That pins the repo,
chart, version, release and flags together. `TestInstallVersionsMatchChart` compares the versions with the direct
dependencies of the umbrella `Chart.yaml` (`cert-manager`, `community-operator`). It is skipped when the chart's
`version` is not the bundle's, because a bundle stays pinned to its chart version. postgres-operator comes in through
`decentralizedIam`, so only the doc check covers it. The doc now says `v1.21.3`.

### 3. When a prerequisite is missing

Core `internal/prerequisites.Missing(bundle, profile, scan)` lists, in bundle order, every dependency that is
shown (all its `features` on), is in mode `cluster`, and whose `detect.probe` did not see a controller that the target
release does not own (`cluster.Finding.OwnRelease == false`). A controller the release installed itself does not
count, because switching to `cluster` turns that subchart off and the upgrade removes it. `internal/detect` makes the
same distinction when it suggests `bundled`. Each item carries one reason:

| Reason | When |
|---|---|
| `notScanned` | no scan, or the cluster was unreachable |
| `notFound` | the probe found neither the CRDs nor a controller |
| `noController` | the CRDs are served but no controller Deployment was seen |
| `ownRelease` | every controller seen belongs to the target release |
| `unknown` | the probe was denied, failed or missing, or the controller Deployments could not be listed |

`bundled` and `external` never produce a recommendation. A recommendation is never a finding and never blocks
`generate`. The user may have installed the operator where the scan cannot see it, and the reason line says so.

### 4. The scan stays session state and travels with the request

`POST /api/prerequisites` takes `{profile, scan}`. `scan` is the UI's last `GET /api/cluster/scan` result, decoded
strictly, and absent or `null` without a scan. The endpoint returns `{prerequisites: [...]}`, never `null`. It only
computes and does not store the scan, so the profile never holds it (ADR 0028). Callers without a scan, the CLI and the
NEXT_STEPS.md export (US-7.x), pass `nil` and get `notScanned` for each dependency in mode `cluster`.

### 5. Nothing runs, and the seam for US-10.1

No code path runs a command or writes to a cluster. The panel says *dsc-config never runs this command*.
`PrerequisitePanel` renders *Run this for me* only when it is given an `onRun` callback, and Stage 4 never passes
one. Each `Prerequisite` carries the structured `InstallSpec` beside the composed `commands`. Iteration 2 can hand
that spec to the Helm SDK (repo, chart, version, release, namespace, values) without parsing a shell line.

## Consequences

- Stage 4 shows, on each card in mode `cluster` whose operator is missing, the upstream chart link, both helm lines
  with one copy button, the reason, the `why` line and the doc link.
- A version bump of an operator touches the bundle and PREREQUISITES.md together, or `go test` fails. A chart bump of
  `cert-manager` or `community-operator` fails the test until the next bundle (pinned to that chart version) follows.
- With no scan, every `cluster` choice shows its command with a reason that says no scan has run, which is noisy but
  never wrong.
- The commands use `helm`; a user on another installer adapts them from the doc.

## Alternatives

- **A literal command string in the bundle.** It is simpler to write, but iteration 2 would have to parse it back into
  the repo, chart, version and flags, and nothing would keep the format the same across dependencies.
- **Parsing the commands out of PREREQUISITES.md at runtime.** The binary would have to embed a doc, and a prose edit
  could break the tool. The test keeps the two in step without coupling the runtime to Markdown.
- **Reading versions from `Chart.yaml` at runtime.** postgres-operator is not a direct dependency, and the tool
  must work without the chart sources.
- **Storing the scan on the server, or in the profile.** The server would need session state, and the profile
  would hold cluster facts (ADR 0028).
- **Treating a served CRD as installed.** CRDs outlive an uninstall, and a CRD says nothing about who owns the
  controller (ADR 0028, Alternatives).
- **A finding or a blocking error.** The scan can miss an operator, for example with a denied Deployment list, so
  blocking `generate` would stop a correct configuration.
