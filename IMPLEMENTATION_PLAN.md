# Implementation Plan: [E4 Infrastructure] US-4.7 — Detect connectors that are not Helm releases (GitOps and aliased charts)

## Overview
The `releases` probe (`config-tool/internal/cluster/probe_releases.go`) only sees Helm release Secrets whose
top-level chart is `data-space-connector` or `trust-anchor`. It misses connectors that Argo CD applied (no release
Secret) and charts aliased under a wrapper chart, so `internal/ownership` wrongly says a cluster-wide dependency is
free. This ticket makes the probe alias-tolerant (Part B) and adds a second, label-based source (Part A). The two
sources are merged per installation, each finding says how it was found, `ownership` and Stage 1 explain it, and a
new ADR records the departure from ADR 0041.

**Design decisions fixed by this plan (steps must not re-open them):**

- **One probe, two sources.** The probe id stays `releases` (`model.ProbeReleases`), so `model.DetectProbes`, bundle
  `detect:` entries, `ownership.releases()` and `names.go` keep reading one probe. Inside it run the *helm* source
  (release Secrets, existing code) and the *labels* source (new). They are merged by the key
  `(namespace, release name, bundle chart)`. This is the only merge key: one instance with evidence for both bundle
  charts (a wrapper, Step 1) stays two findings. The US-4.7 line in `AGENTS.md` still reads "merged per
  (namespace, release)" until Step 4 corrects it. Where the two disagree, this plan wins.
  A source refused with 403 becomes a `Denied` part of the probe (`secrets`, `deployments.apps`, `configmaps`), as
  `probe_operators.go` already does with `DeploymentsResource`. The probe is `StatusDenied` only when every list was
  refused. A non-forbidden error in any source (a corrupt payload, a timeout) still fails the whole probe, as it does
  today. Silently under-reporting installations is the bug this ticket fixes, so a half result must not pass as
  complete.
- **Metadata-only reads.** The labels source uses `k8s.io/client-go/metadata` (`PartialObjectMetadataList`). The
  scan therefore never downloads ConfigMap data or Deployment specs (no values, ADR 0038). `Clients` gains
  `Metadata metadata.Interface`, built in `clientsFor` from the same `readOnly(cfg)` config, so the GET-only
  transport guards it too.
- **`Finding.Sources []string`** (`json:"sources,omitempty"`), sorted, with values `cluster.SourceHelm = "helm"` and
  `cluster.SourceLabels = "labels"`. An installation found both ways is one finding with both sources, and the
  helm finding's fields win (state, revision, `PostgresCluster`). A Helm-installed release normally shows both.
- **Label-only findings:** `Name` = `app.kubernetes.io/instance`, `Namespace` = object namespace, `Detail` = bundle
  chart, `Version` = chart version from the evidence's `helm.sh/chart` (empty for a Trust Anchor found by
  composition), `State`/`Revision` empty, `PostgresCluster` = true
  (unknown, the conservative value `postgresCluster` already uses), and `OwnRelease` from namespace + instance.
- **Fingerprint for an aliased connector.** When the chart label is `<alias>-<semver>` with an alias that is not a
  bundle chart, a connector is recognised by an object that `data-space-connector`'s own templates render with
  `dsc.labels`. Only those objects carry `helm.sh/chart`. The IdentityHub templates do not use `dsc.labels`, so
  they are never in the table. The table is Go data in `internal/cluster` (next to `PostgresClusterKeys`). Each
  entry is a kind plus either a literal name or a name suffix:
  - ConfigMap with suffix `-realm` (`realm.yaml`, name `<keycloak.realm.name>-realm`). It is rendered by default
    (`keycloak.enabled` and `keycloak.realm.import` default to `true`), so it is the entry that finds an aliased
    connector applied with default values. A suffix is weak, so this entry also requires
    `app.kubernetes.io/name == <alias>`.
  - Deployments `status-list-server`, `status-list-redis`, `rainbow`, `dsconfig`, and ConfigMap `dsconfig`. These
    are off by default. Their literal names are specific to this chart, so they do not need the name-label check.
    The name label comes from `dsc.name`, which honours `nameOverride`, so with an override only these entries
    match.
  A Go test checks every entry against `charts/data-space-connector/templates/*.yaml`, so the table cannot drift from
  the chart.
- **Trust Anchor by composition.** `charts/trust-anchor/templates/` renders no Deployment and no ConfigMap: only a
  Job, RBAC, NetworkPolicies and the unlabelled `postgresql` CR `postgres`. So no listed object ever carries
  `helm.sh/chart: trust-anchor-<v>`. A Trust Anchor is therefore recognised by its `trusted-issuers-list` subchart
  Deployment (`helm.sh/chart: trusted-issuers-list-<v>`, from `fiwareCommon.labels.standard`). This counts only when
  the same (namespace, instance) has no connector evidence and no object of a connector-only subchart (the set
  `connectorSubcharts`: `vcverifier`, `credentials-config-service`, `odrl-pap`, `apisix`, `vc-authentication`,
  `odrl-authorization`, `keycloak`, `contract-management`, `tm-forum-api`, `scorpio-broker-aaio`, `fdsc-edc`).
  The connector also ships a TIL, through `decentralizedIam.vcAuthentication`, but always next to `vcverifier`. Such
  a finding has `Detail: trust-anchor` and an empty `Version`, because the TIL's chart version is not the Trust
  Anchor's. A standalone `trusted-issuers-list` release is reported as a Trust Anchor. That errs on the
  conservative side, and the ADR states it.
- **Known blind spots (in ADR 0053, each pinned by a test row):** an aliased connector applied without Helm that has
  Keycloak off or `realm.import: false`, and none of the off-by-default fingerprint components on, renders no
  fingerprint; a Trust Anchor with `trusted-issuers-list.enabled: false`; an aliased connector with `nameOverride`
  whose only fingerprint is the realm ConfigMap; wrapping deeper than one level that is installed with Helm (Step 1
  reads direct dependencies only, and the labels source has the same limits as above). Stage 1 says so in the hint
  that a labels-only lookup can miss such installations (Step 3).
- **Part B reads `chart.metadata.dependencies[]`** (`name`, `alias`, `version`) and `chart.lock.dependencies[]`
  (resolved `name`, `version`) of the release JSON. `chart.dependencies` is not serialized by Helm. A wrapper with a
  bundle chart among its direct dependencies yields a finding of that bundle chart. A disabled dependency
  (`condition` false) still counts. That is conservative, and the ADR states it. Only direct dependencies are read,
  and deeper wrapping is left to the labels source.
- **ADR:** a new ADR `0053-config-tool-installation-detection.md` (next free number at planning time; take the next
  free one if 0053 is taken by then) supersedes the *detection* part of ADR 0041. ADR 0041 and ADR 0038 (probe table
  row) get a short "superseded in part by" note.

## Steps

### Step 1: Alias-tolerant release decoding (Part B)
Make the helm source recognise a bundle chart pulled in as a (possibly aliased) dependency of a wrapper chart.

Files: `config-tool/internal/cluster/probe_releases.go`, `config-tool/internal/cluster/scan.go`,
`config-tool/internal/cluster/scan_test.go`.

- Extend `releaseMeta.Chart` with `Metadata.Dependencies []struct{Name, Alias, Version}` and
  `Lock *struct{Dependencies []struct{Name, Version}}`. Decode nothing else new.
- Add a `bundleChart(meta, opts.ReleaseCharts) (chart, valuesKey, version string, ok bool)` helper. The top-level
  name wins (valuesKey empty, version = chart version). Otherwise take the first dependency, in declaration order,
  whose `Name` is a bundle chart: `valuesKey = cmp.Or(Alias, Name)`, version from the lock entry of that name, else
  the metadata version when it parses as an exact semver (no range), else empty. If a wrapper declares both bundle
  charts, emit one finding per bundle chart. `latestRelease.finding` becomes a slice, with a doc comment that states
  the rule.
- **Postgres switch under an alias:** decode `config` into `map[string]json.RawMessage`. Decode `releaseConfig`
  from the whole map when valuesKey is empty, else from the `valuesKey` entry. The existing tolerance for a type
  error on a user value stays (an `UnmarshalTypeError` below `config.` is no corruption), and so does the conservative
  `true` when the switch is absent. Keep `TestReleaseConfigAccessorsMatchKeys` green.
- Add `Finding.Sources` with the two constants (`SourceHelm`, `SourceLabels`) in `scan.go`. Every helm-source finding
  gets `Sources: []string{SourceHelm}`. Update the `Finding` field docs (`Detail` = the bundle chart, also when
  aliased).
- Tests (table-driven, extend `releaseSecret` with an optional wrapper/dependency shape rather than a new builder):
  a wrapper `my-wrapper` with dependency `data-space-connector` aliased `dsc` (with and without a lock, and with a
  range version and no lock, which gives an empty version) is found with `Detail: data-space-connector`. The alias
  key `dsc.decentralizedIam.vcAuthentication.managedPostgres.enabled: false` gives `PostgresCluster: false`. A
  wrapper with an unrelated dependency is not found. A wrapper with both bundle charts gives two findings.
  Superseded revisions of a wrapper are still skipped.

Acceptance: `cd config-tool && go test ./internal/cluster/... && go vet ./...` passes. Behaviour for plain releases
is unchanged except for the new `sources` field.

### Step 2: Label-based detection source (Part A) and merge
Find connector and Trust Anchor installations from object labels when no release Secret exists, merge them with the
helm source, and degrade per source.

Files: `config-tool/internal/cluster/connect.go`, `config-tool/internal/cluster/probe_releases.go` (or a new
`probe_labels.go` for the labels source, with the merge in `probe_releases.go`), `config-tool/internal/cluster/scan.go`,
`config-tool/internal/cluster/scan_test.go`, `config-tool/internal/cluster/readonly_test.go`,
`config-tool/internal/cluster/fingerprint_test.go` (new).

- `Clients.Metadata metadata.Interface`, built in `clientsFor` with `metadata.NewForConfig` on the read-only
  config. Extend the existing read-only test so a write through the metadata client is refused too.
- Labels source: list `deployments.apps/v1` and `configmaps/v1` metadata in all namespaces, with
  `LabelSelector: "helm.sh/chart,app.kubernetes.io/instance"` (existence) and paging via `opts.ReleasePageSize`. A
  `parseChartLabel("<name>-<semver>")` helper splits at the last `-` that begins a valid semver (`+` was replaced by
  `_` in the label, see `dsc.chart`). Named constants hold the label keys.
- Group the listed objects by (namespace, instance). A group is evidence for a bundle chart by these rules, applied in
  order:
  1. **Chart label.** An object's chart label name is a bundle chart (`data-space-connector-10.24.6`,
     `trust-anchor-1.5.6`). This is the plain Argo-applied connector, for example the default realm ConfigMap. No
     trust-anchor template renders a listed kind today, so in practice this rule fires for the connector only. It
     still holds for both charts.
  2. **Connector fingerprint.** An object's chart label name X is not a bundle chart and `(kind, name)` matches
     `connectorFingerprints` (overview): a literal entry by name alone, the `-realm` suffix entry only with
     `app.kubernetes.io/name == X`. The finding's version comes from X's label.
  3. **Trust Anchor composition.** No rule 1/2 connector evidence in the group, a Deployment whose chart label name
     is `trusted-issuers-list`, and no object whose chart label name is in `connectorSubcharts`.
  Subchart objects (for example `contract-management-3.5.36`) are never evidence on their own. They only veto
  rule 3.
- One finding per (namespace, instance, chart), the merge key. When one key has several versions, keep the highest
  semver. `Sources: [labels]`, other fields as in the overview.
- **Merge:** key `(namespace, name, chart)`. A helm finding absorbs a labels finding with the same key: append
  `labels` to `Sources` and keep everything else from helm. A helm finding of an *uninstalled* release with live
  label objects stays one finding, state `uninstalled` (Helm still holds the name). Sort as today.
- **Failure handling:** each of the three lists (secrets, deployments, configmaps) runs even when another one is
  denied. A 403 adds `secrets`, `DeploymentsResource` or a new `ConfigMapsResource` to `Denied`. All three denied
  gives `StatusDenied`/`Forbidden`. Any other error fails the probe (`failure(err)` / `Failed`). Status is `found`
  when any finding remains, else `notFound` (with `Denied` parts when some were refused).
- Fake clientset: extend `world` with `metadata []runtime.Object` and a `reactMetadata` hook, using
  `k8s.io/client-go/metadata/fake` (`NewSimpleMetadataClient`, with `PartialObjectMetadata` built by a small
  `objectMeta(kind, ns, name, labels)` helper). Add `probeCases` rows / tests for:
  - **Argo-applied:** no release Secrets, a `contract-management` Deployment (subchart label only) plus a
    `dsconfig` ConfigMap labelled `data-space-connector-10.24.6`. Found, sources `[labels]`, name = instance,
    `PostgresCluster` true, state empty.
  - **Aliased and applied, default values:** labels `helm.sh/chart: dsc-10.10.3`, `app.kubernetes.io/name: dsc` on
    ConfigMap `test-realm` (no other fingerprint). Found as `data-space-connector` 10.10.3. The same ConfigMap with
    `app.kubernetes.io/name: other` is not found (the suffix needs the name label). The same labels on a
    non-fingerprint object are not found.
  - **Aliased with `nameOverride`:** Deployment `status-list-server` with `helm.sh/chart: dsc-10.10.3` and
    `app.kubernetes.io/name: my-dsc` is found (a literal entry ignores the name label).
  - **Blind spot, pinned:** an aliased connector with Keycloak off and no fingerprint component on gives no
    finding. Its group holds only subchart Deployments (`contract-management-*`, `vcverifier-*`) and a
    `dsc-10.10.3`-labelled ConfigMap that is not in the table. The test name says it is the documented ADR 0053 blind
    spot, so a later fix flips the row on purpose.
  - **Argo-applied Trust Anchor:** no release Secrets, Deployment `trusted-issuers-list` labelled
    `trusted-issuers-list-0.20.1`, instance `trust-anchor`. Found as `Detail: trust-anchor`, `Version` empty, sources
    `[labels]`. The same Deployment next to a `vcverifier-*` Deployment of the same instance gives no Trust Anchor
    (it is a connector's TIL). The same Deployment next to a `data-space-connector-*` realm ConfigMap gives one
    connector finding and no Trust Anchor.
  - **Both at once:** a release Secret and labelled objects of the same release. One finding, sources
    `[helm, labels]`, helm state and revision kept. A second installation found only by labels in another namespace
    is listed beside it.
  - **Denied Deployment list:** helm findings intact, `Denied` contains `deployments.apps`, status `found`. Also
    secrets denied with labels found (status `found`, `Denied: [secrets]`), all three denied (`denied`), and a
    configmaps list failing with a 500 (probe `failed`).
  - `OwnRelease` set for a labels finding matching `opts.Release`/`opts.Namespace`, and paging of the metadata lists.
  - The no-values guarantee: the test asserts every request of the labels source is a metadata (`PartialObjectMetadata`)
    list.
- `fingerprint_test.go` locates the repo root the way existing tests reach `k3s/`/`charts/`. It asserts:
  - Every `connectorFingerprints` entry has a template in `charts/data-space-connector/templates/` with that
    `kind:` and that includes `dsc.labels` in the object's `metadata.labels`. A literal entry has to match the
    literal `name:`, and the suffix entry a `name:` that ends in it.
  - `trusted-issuers-list` is a direct dependency in `charts/trust-anchor/Chart.yaml`.
  - No `connectorSubcharts` entry is a dependency of `charts/trust-anchor/Chart.yaml`, so the veto never suppresses
    a Trust Anchor through its own subcharts.
  - The direct connector dependencies in `connectorSubcharts` (`keycloak`, `contract-management`, `tm-forum-api`,
    `scorpio-broker-aaio`, `fdsc-edc`) appear in `charts/data-space-connector/Chart.yaml`. The nested ones come from
    `decentralized-iam` 3.0.0 (`vc-authentication`, `odrl-authorization`, and their `vcverifier`,
    `credentials-config-service`, `odrl-pap`, `apisix`) and cannot be checked offline, so the table carries a
    comment naming that version.

Acceptance: `go test ./internal/cluster/...`, `go vet ./...` and the existing `TestScanProbes`,
`TestScanWithSecretsDenied` and `TestOwnRelease` pass, where needed with updated expectations for `sources`/`Denied`.

### Step 3: Ownership, server and Stage 1 consume the merged findings
Carry the detection source through `internal/ownership` and the API to the UI. Explain label-only installations,
and refuse `bundled` on such a cluster.

Files: `config-tool/internal/ownership/ownership.go`, `config-tool/internal/ownership/names.go`,
`config-tool/internal/ownership/ownership_test.go`, `config-tool/internal/ownership/effective.go`,
`config-tool/internal/ownership/effective_test.go` (if affected), `config-tool/internal/check/ownership.go` (+ its test),
`config-tool/internal/server/ownership.go` (+ its test), `config-tool/ui/src/api/ownership.ts`,
`config-tool/ui/src/api/scan.ts`, `config-tool/ui/src/stages/targetText.ts`, `config-tool/ui/src/stages/Participants.tsx`,
`config-tool/ui/src/stages/InfrastructureOwnership*.tsx` (release list text only), the matching `*.test.ts(x)`,
`config-tool/ui/src/test/api.ts`.

- `ownership.Release` gains `Sources []string json:"sources,omitempty"`, copied from the finding. `OtherReleases`
  and `Refusals` need no logic change: a labels finding is a release, so `ReasonOtherRelease` follows. Add tests that
  pin this: a scan with only label findings (Argo case) gives `otherReleases` non-empty and a refusal with
  `ReasonOtherRelease` for every cluster-wide dependency with a bundled mode (`certManager`, postgres operator, ...).
  An aliased helm finding gives the same.
- **Collisions:** a label-only release (no `helm` source) at the target's namespace, name *and chart* is a new
  `CollisionUnmanaged` ("unmanaged"), not `sameRelease`. It can be confirmed like `sameRelease`: the typical case is
  a user regenerating values for their own Argo-deployed connector, which Argo applies with `helm template`, so no
  Helm ownership check applies. The same *Reconfigure the existing release* flag (`ownership.Env.Reconfigure`)
  covers both kinds. Update the `Reconfigure` doc and the `names.go` comment that says only `CollisionSameRelease`
  can be confirmed. `check.releaseCollision` skips `CollisionUnmanaged` exactly as it skips `CollisionSameRelease`
  when `env.Reconfigure` is set, so `generate` is not blocked. The unconfirmed message (`collisionText`) says that it
  was applied without Helm, that *Reconfigure the existing release* confirms it is this installation, and that a
  plain `helm install` over these objects fails unless they are adopted first. Other collision kinds apply
  unchanged. `FreeTarget` already treats every finding's name and namespace as taken. Tests: a label-only finding
  gives `unmanaged`, the `releaseCollision` error disappears with `Reconfigure` and stays without it, and a label-only
  finding of the *other* chart is still `otherChart` and is not confirmable.
- Server: `GET /api/ownership` (or wherever `OtherReleases` is served in `internal/server/ownership.go`) passes
  `sources` through. Test the JSON shape.
- UI: `Release.sources?: string[]` and `ScanFinding.sources`. `releaseText` appends how it was found, for example
  "— found by labels (applied without Helm, e.g. Argo CD)" for labels-only, and nothing extra for helm. Take wording
  from `doc/config-tool/MOCKUPS.md` tone and keep constants in `targetText.ts`. `lookupStatusText` shows a hint when
  the releases probe has `Denied` parts ("Some objects could not be read: …; installations may be missing") instead of
  `noneFoundText`. `noneFoundText` gains one sentence on the blind spots: connectors applied without Helm are found
  by their labels, and an aliased one with Keycloak off can be missed (link to ADR 0053's list via the README). Add
  copy for `CollisionUnmanaged`. In `Participants.tsx` the confirm button and the confirmed state (today
  `c.kind === Collision.SameRelease`) cover `Collision.Unmanaged` too, through one `RECONFIGURABLE` set, and the
  `open` filter uses it as well. Vitest: an Argo-only ownership lists the release with the label hint; a denied-part
  probe shows the partial hint; an unmanaged collision shows its text, offers *Reconfigure the existing release*,
  and leaves the open list once confirmed.

Acceptance: `cd config-tool && go test ./... && go vet ./...` and `cd config-tool/ui && npm test && npx tsc --noEmit`
(or the repo's `npm run lint`/typecheck script, if present) pass.

### Step 4: ADR, documentation and context file
Record the decision and update every place that describes the Stage 1 lookup and the releases probe.

Files: `doc/adr/0053-config-tool-installation-detection.md` (new), `doc/adr/README.md`,
`doc/adr/0041-config-tool-cluster-wide-ownership.md`, `doc/adr/0038-config-tool-cluster-scan.md`,
`doc/config-tool/USER_JOURNEY.md` (Stage 1 "As shipped" paragraph, line ~88), `config-tool/README.md` (probe table row
~939, minimal `ClusterRole` ~955, Stage 1 ~1115), `AGENTS.md` (turn the US-4.7 line from *planned* to *shipped*, state
the merge key as `(namespace, release, chart)` (the plan-phase line says `(namespace, release)`), mention the Trust
Anchor composition rule and the confirmable `unmanaged` collision, and fix any other detail the implementation
changed).

- ADR 0053, in the format of 0041/0038: the context (`sm-dev`, Argo CD, the repo's own `helm template` + apply deploy
  path, aliasing via `dsc.chart`), the decision (two sources in one probe, metadata-only lists, the connector
  fingerprint table with the default-on realm ConfigMap, the Trust Anchor composition rule and its veto set,
  `sources`, the merge key `(namespace, release name, bundle chart)`, per-source `Denied`, label-only defaults,
  `CollisionUnmanaged` confirmable through *Reconfigure*, direct dependencies only, disabled dependencies counted),
  the known blind spots listed in the overview, the consequences, and the alternatives rejected: a separate probe id
  (it would split ownership's single input), typed lists (they pull ConfigMap data and pod specs), keying on chart
  labels alone (it misses aliases), listing the `postgresql` CR for the Trust Anchor (it carries no labels), and an
  unconfirmable unmanaged collision (it would block GitOps users who regenerate their own values). Name ADR 0041's
  Helm-Secrets-only detection as superseded.
- ADR 0041/0038: one "Superseded in part by ADR 0053" line each, plus 0038's `releases` table row (API calls,
  signatures, RBAC: `list` on `secrets`, `deployments`, `configmaps`).
- README: the RBAC section adds `list` on `deployments` (already present) and `configmaps`, and says that the
  ConfigMap list is metadata-only.
- Run `.github/scripts/check-links.sh`. If doctoc headings changed in `doc/README.md`, update the ToC.

Acceptance: the link check passes, and every doc statement that "the lookup reads Helm release Secrets only" is gone
or qualified.

### Step 5: Test consolidation and coverage review

Review every test this ticket added or changed, as a suite rather than step by
step.  This step changes test code and fixtures only.  Production code is
touched only where it must change to be testable; anything larger means the
suite found a defect, which is a finding for the human, not a rewrite here.

**Scope:** the test files in `git diff config-tool...ticket-222/work`, plus the
existing tests covering the code this ticket changed.

**Acceptance criteria:**

- Every behaviour and contract the ticket introduced or changed has at least one
  test that fails if that behaviour regresses.  Check against the ticket's
  acceptance criteria, not against the files that were touched.
- Each level is present where the ticket warrants it, and its absence is stated
  where it does not:
  - **unit** — the logic and its edge cases, failure paths included;
  - **integration** — the contract against real collaborators (API shape,
    schema, persistence, wire format);
  - **end-to-end** — only where the ticket's value is invisible at any
    smaller scope.
- Tests asserting implementation detail are rewritten against the observable
  behaviour, or deleted.
- Near-duplicate tests are folded into one parameterized test.
- No behaviour loses its last covering test; every deletion is justified in the
  PR body.
