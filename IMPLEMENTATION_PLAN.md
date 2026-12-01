# Implementation Plan: [E4 Infrastructure] US-4.6 — One cluster, several participants (cluster-wide ownership)

## Overview
When a cluster already holds a connector or Trust Anchor release, dsc-config refuses to let the new release install
the four cluster-wide dependencies and says why. The four are cert-manager with its fixed-name ClusterIssuers, the
Zalando PostgreSQL operator, the MongoDB operator and the OpenTelemetry operator, the last one new in Stage 4 as
`otelOperator`. A refused dependency is switched to `cluster` (*already in the cluster*), and ticking the Stage 1
checkbox by hand reaches the same state as a scan. Stage 1 lists the releases already there, reports a collision of
the target with one of them as an error, and suggests a namespace and a release name that no connector or Trust Anchor
uses. The scan stays read-only and session-only.

Acceptance criteria (USER_STORIES.md US-4.6, FEATURE_MODEL.md "An operator is cluster-wide"):
- The tool detects the existing release and refuses to let the new one own the cluster-wide operators, with the reason:
  `bundled` is unavailable for the four cluster-wide dependencies and `cluster` is selected.
- Answering the question by hand produces the same state without a cluster.
- Namespace and release name are suggested free. A collision with an existing release is an error with the
  alternative offered.

### Decisions (to confirm when accepting this plan)
- **What refuses `bundled`.** For each dependency with `clusterWide: true` (`certManager`, `postgres`, `mongo` and the
  new `otelOperator` in `model/10.16.0/bundle.yaml`), `bundled` (`model.ModeBundled`) is refused when any of these
  holds and the target release does not itself run the dependency's controller:
  1. `otherRelease`: the `releases` probe found a release of a chart the tool has a bundle for
     (`data-space-connector` or `trust-anchor`, `server.chartNames`) that is not the target release and whose Helm
     status is not `uninstalled`. This is the story's case, and it also covers a cluster where no operator runs yet:
     the operator would otherwise become part of one participant's release and disappear with it;
  2. `foreignController`: the dependency's own probe saw a controller of another release or of no release
     (the case US-4.3 already pre-selects `cluster` for, now also refused);
  3. `declared`: the user ticked *Another connector or Trust Anchor already runs in this cluster* on Stage 1
     (`target.sharedCluster`, FEATURE_MODEL's "or the user says ..."). This covers *File only* targets and scans
     whose `releases` probe was denied or failed.
  An own controller (`Finding.OwnRelease`, US-4.3's `ownRelease` rule) always keeps `bundled`, so reopening the
  release that installed the operator never removes it, even with other participants present.
- **The OpenTelemetry operator is the fourth cluster-wide dependency.** The chart has an `opentelemetry-operator`
  subchart (`opentelemetry-operator.enabled`, default `false`). It installs the `opentelemetry.io` CRDs, and
  release-named ClusterRoles, ClusterRoleBindings and the `<release>-opentelemetry-operator-mutation` webhook with
  `mpod.kb.io`, which intercepts every pod creation in the cluster. Stage 4 has no dependency for it today: `otlp`
  (US-4.5) covers the Collector only. It becomes `otelOperator` (modes `bundled` and `cluster`, gated by
  `obs.tracing`). US-4.3's `otel` probe only reports the served CRDs, so it gains the controller lookup the
  Postgres/Mongo probes already have, and own/foreign controllers then apply to it like to them. A CRD without a
  visible controller (Deployment list denied) is neither own nor foreign, as for the other operators, so only
  `otherRelease`/`declared` can refuse it.
- **cert-manager also owns the issuers.** `templates/cert-manager-issuer.yaml` creates the ClusterIssuers
  `prod-issuer`, `ca-issuer`, `selfsigned-issuer` with fixed names, so two releases with
  `certManagerResources.enabled: true` collide on Helm ownership even without the subchart. `certManager`'s
  `bundled` mode is the only one that sets it, so refusing that mode covers both. No chart change.
- **A refusal selects `cluster`, from a scan or by hand.** Core `ownership.Suggest` merges US-4.3's detection with the
  refusals of all three reasons. Each refused dependency whose choice is unset, `detected` or `refused` gets mode
  `cluster` with the new non-user source `refused` (`profile.SourceRefused`, same rules as `detected`: it requires a
  mode, and any user edit drops it). A `refused` choice whose refusal has gone (checkbox unticked, re-scan) is
  cleared. A `source: user` or loaded choice is never touched, so a user's `bundled` stays and gets the blocking
  `cluster-wide-owner` error (UI and CLI; the CLI only sees `declared`, it never scans). Stage 4 applies the merged
  suggestions of `POST /api/ownership` only, so a tick without a cluster and a scan with another release give the same
  modes. After the switch, US-4.4's *Install first* card covers the case where no operator runs yet.
- **Scan stays session state.** Refusals and collisions are computed, never stored. The profile gains the user's own
  answer `target.sharedCluster` (`yaml:"sharedCluster,omitempty"`) and the source value `refused`, and stays
  `format: 1`, like `role`/`features`.
- **Free names are free cluster-wide.** A namespace is free when no release of a bundled chart lives in it, because
  two connectors in one namespace share fixed-name objects. A release name is free when no connector or Trust Anchor
  release uses it in *any* namespace. Helm scopes release names per namespace, but the subcharts name cluster-scoped
  objects after the release. Rendering `k3s/provider.yaml` gives `<release>-vc-operator-metrics-auth-role` (ClusterRole
  and ClusterRoleBinding). With the observability or operator subcharts enabled it also gives
  `<release>-grafana-clusterrole`, `<release>-kube-state-metrics`, `<release>-prometheus-server`,
  `<release>-opentelemetry-operator-*`, the `<release>-postgres-operator-pod` PriorityClass and the cert-manager roles
  and webhooks. Two releases with the same name therefore collide on Helm ownership even in different namespaces. The
  suggestion keeps a free current value, or else tries `<value>-2`, `<value>-3`, … (bounded, truncated to
  `profile.MaxNamespaceLength`/`profile.MaxReleaseNameLength` before the suffix). It never rewrites the target by
  itself.
- **A collision with an existing release is an error, and reconfiguring is confirmed explicitly.** Rule
  `release-collision` (error, Stage 1) fires when the scan shows a release of a bundled chart that collides with the
  target. It cannot be cleared when the release has the target's name in another namespace, when another release of
  a bundled chart already lives in the target namespace, or when the release has the target's namespace and name but
  is of the *other* chart (e.g. a Trust Anchor where a connector is configured). The fix offered for these is the free
  suggestion. When the release has the target's namespace, name *and* chart, it is the release being reopened. That
  stays an error until the user confirms *Reconfigure the existing release `<name>`* on Stage 1. The confirmation
  is session state (`AppState.reconfigure`, keyed by namespace/release, dropped with the scan when the target changes)
  and is passed to `POST /api/render` next to the scan. The CLI never scans, so it never sees the rule.
- **Out of scope:** public-host clashes between participants that share a `domain.base` (the scan does not read
  Ingresses; `host-collision` stays per-release), the Trust Anchor bundle's own dependencies (`model/1.3.6` has no
  `infrastructure:`), and any write to the cluster.

## Steps

### Step 1: Core ownership judgement, own-release marking, `target.sharedCluster`, ADR 0031
- `internal/cluster/probe_releases.go`: set `Finding.OwnRelease` on the release whose namespace and name equal
  `ScanOptions.Namespace`/`Release`. Update the field's doc in `scan.go` ("a controller installed by, or the release
  of, the scan's target release"). Extend `scan_test.go` with a table case.
- `internal/profile/profile.go`: `Target.SharedCluster bool` (`json:"sharedCluster,omitempty" yaml:"sharedCluster,omitempty"`)
  plus `FieldSharedCluster`. `internal/profile/infrastructure.go`: `SourceRefused InfraSource = "refused"`, validated
  like `SourceDetected`. Tests: strict decode of an old profile without either, round-trip with both, deterministic
  encode, `source: refused` without a mode rejected.
- New core package `internal/ownership` (no `net/http`; `layering_test.go` must still pass), one-line GoDoc each:
  - `type Reason string` with `ReasonOtherRelease`, `ReasonForeignController`, `ReasonDeclared`;
  - `type Release struct{ Name, Namespace, Chart, Version, State string }`, which the UI shows;
  - `type Refusal struct{ Dependency string; Reasons []Reason; Releases []Release; Controllers []cluster.Finding }`;
  - `OtherReleases(scan *cluster.Result) []Release`: release findings that are not `OwnRelease` and not
    `uninstalled`, sorted; nil scan, an unreachable scan or a non-found probe give nil;
  - `Refusals(b model.Bundle, p profile.Profile, scan *cluster.Result) map[string]Refusal`: one entry per
    `clusterWide` dependency that has a `bundled` mode and is refused (rules in *Decisions*), whatever its current mode;
  - `type Collision string` with `CollisionOtherNamespace` (name taken elsewhere), `CollisionNamespaceTaken`
    (another bundled-chart release in the target namespace), `CollisionOtherChart` and `CollisionSameRelease`
    (the only confirmable one); `Collisions(scan *cluster.Result, t profile.Target) []TargetCollision` with the
    colliding `Release` each;
  - `FreeTarget(scan *cluster.Result, t profile.Target) (Suggestion, bool)`: `Suggestion{Namespace, ReleaseName string}`,
    both free cluster-wide as defined in *Decisions*. false when the scan has no usable `releases` probe or the
    target is already free. Name constants (`maxSuffix`, suffix separator), not literals.
  Share one helper for the own/foreign controller test with `internal/detect` and `internal/prerequisites` instead of a
  third copy. Put it on `cluster.Finding` (e.g. `IsOwnController`/`IsForeignController`), so `detect`,
  `prerequisites` and `ownership` all call it and `ownership` can import `detect` (Step 3) without a cycle.
- Table-driven `ownership_test.go`: no scan, unreachable, releases denied, own release only, other DSC release,
  Trust Anchor release, `uninstalled` release ignored, foreign controller, own controller plus other release (not
  refused), declared on File target, non-clusterWide dependency never listed. Collisions: none, same release,
  same name and namespace of the other chart, name taken in another namespace, namespace taken by a differently named
  release. FreeTarget: free, taken namespace → `-2`, `-2` also taken → `-3`, release name taken in *another* namespace
  → `<name>-2` even though the namespace is free, length truncation for 63/53.
- `doc/adr/0031-config-tool-cluster-wide-ownership.md` (format of 0028–0030): context, the three reasons, own-controller
  precedence, why `otherRelease` refuses even with no operator present, ClusterIssuer names, the release-named
  cluster-scoped objects that make release names cluster-wide, the four collision kinds and the session-only
  confirmation, the `refused` source, the OTel operator as the fourth dependency, why the scan is never stored, and
  the out-of-scope list. Add it to `doc/adr/README.md`.
- Acceptance: `cd config-tool && go test ./...` green; `go vet ./...` clean.

### Step 2: The OpenTelemetry operator as the fourth cluster-wide dependency
- `internal/cluster/probe_otel.go`: after the served resources, list the controller Deployment through the existing
  `controllers` helper of `probe_operators.go` (selector
  `app.kubernetes.io/name=opentelemetry-operator,app.kubernetes.io/component=controller-manager`, the upstream chart's
  labels, verified on the rendered 0.128.0 subchart), so its findings carry `OwnRelease` and the namespace. A denied
  Deployment list adds `DeploymentsResource` to `Denied`, as for the other operators. Extend `scan_test.go`.
- `model/10.16.0/bundle.yaml`: dependency `otelOperator` (title *Auto-instrumentation (OpenTelemetry operator)*,
  `clusterWide: true`, `features: [obs.tracing]`, `detect: {probe: otel, mode: cluster, ownRelease: bundled}`), modes
  `bundled` (target `opentelemetry-operator.enabled: true`, warning and doc as for the other cluster-wide modes) and
  `cluster` (target `opentelemetry-operator.enabled: false`). Add an `install:` entry for
  `open-telemetry/opentelemetry-operator` at the Chart.yaml pin `0.128.0`, with release and namespace
  `opentelemetry-operator`, `manager.collectorImage.repository` as in the chart's values, and admission webhook
  certificates from `autoGenerateCert` so the standalone install needs no cert-manager. Verify the flags against the
  chart's `values.yaml` before writing them. Bump `revision:`.
- `doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once`: the OpenTelemetry operator's
  install block, verbatim as `InstallSpec.Commands` composes it (US-4.4's test asserts this), and add
  `opentelemetry-operator.enabled` to the sentence on the operators that are already off by default.
- Tests: the bundle validation still passes, the `internal/prerequisites` doc test now covers four commands,
  `internal/detect` table cases for the `otel` probe (own controller → `bundled`, foreign → `cluster`, CRDs only →
  keep), and a render test that `bundled`/`cluster` write the one key.
- Acceptance: `go test ./...` green.

### Step 3: Ownership suggestions and the blocking rules
- `internal/ownership`: `Suggest(b *model.Bundle, p profile.Profile, scan *cluster.Result) map[string]detect.Suggestion`.
  It starts from `detect.Suggest` when a scan is given. A refused dependency gets `ActionSet`, mode `cluster`, the detect
  answers and `Refused []Reason`. A dependency whose profile choice is `source: refused` and that is no longer refused
  gets `ActionClear`, unless detection sets it. `detect.Suggestion` gains `Refused []string` (`json:"refused,omitempty"`);
  `detect` must not import `ownership`, so the reasons travel as their string values. The own-controller case is
  unchanged. `/api/scan` keeps returning plain detection; it carries no profile.
- New rule kinds in `internal/model/checkrules.go`, empty structs validated like the other kinds (severity must be
  `error`):
  - `ClusterWideOwner` (yaml `clusterWideOwner`, stage `infrastructure`); message refs `{{ .dependency }}` (title),
    `{{ .reasons }}` and `{{ .releases }}` (`name in namespace`, joined);
  - `ReleaseCollision` (yaml `releaseCollision`, stage `target`, field `target.releaseName` or `target.namespace`,
    both added to the addressable fields); message refs `{{ .release }}`, `{{ .namespace }}`, `{{ .chart }}`,
    `{{ .collision }}`.
- `internal/check/check.go`: `Evaluate(b, p, opts render.Options, env ownership.Env)` with
  `Env{Scan *cluster.Result; Reconfigure bool}`. `clusterWideOwner` emits one finding per refused dependency whose
  profile mode is `bundled`, with field `infrastructure.<dep>`. `releaseCollision` emits one per collision, except
  `CollisionSameRelease` while `Reconfigure` is set. Update both callers: `internal/cli/cli.go` passes an empty `Env`
  (only `declared` fires), and `internal/server/render.go` passes the request's. `renderRequest` gains
  `Scan *cluster.Result json:"scan,omitempty"` (documented like `prerequisitesRequest.Scan`) and
  `Reconfigure bool json:"reconfigure,omitempty"`.
- `model/10.16.0/bundle.yaml`: rules `cluster-wide-owner` (stage infrastructure, doc
  `doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once`; the message says that another
  participant's release runs in this cluster, or the operator is already installed, and asks the user to choose
  *already in the cluster*) and `release-collision` (stage target; the message names the release and asks the user to
  use the suggested free names, or to confirm reconfiguring when it is the same release). Document both kinds in the
  bundle's header comment block next to the other rule kinds.
- Tests: `internal/ownership` `Suggest` table, including the pinned equivalence *declared without scan ⇒ the same
  modes as a scan with another release*, the untick case (`refused` cleared, a `user` choice kept), and a `detected`
  `bundled` from an own controller kept. `internal/check` table: refused+bundled → error; refused+cluster → none; own
  controller → none; declared without scan → error; each collision kind; same release with and without `Reconfigure`.
  `internal/model` validation of both kinds (`testdata` invalid/valid fixtures). A server test posts a render with a
  scan holding another release.
- Acceptance: `go test ./...` green. A profile with `infrastructure.postgres.mode: bundled` and `sharedCluster: true`
  fails `dsc-config generate` with the rule's message.

### Step 4: `POST /api/ownership`
- `internal/server/ownership.go`, route in `internal/server/api.go`: body `{profile, scan?}` (same validation and
  token as `POST /api/prerequisites`), response `{otherReleases: [], refusals: {<dep>: Refusal}, suggestions:
  {<dep>: Suggestion}, collisions: [], freeTarget: Suggestion|null}`. It holds names, namespaces, versions and reason
  and collision codes only. Every shown text is UI copy. The scan is not retained after the request.
- `ui/src/api/ownership.ts`: typed client and types mirroring the Go JSON, plus fixtures in `ui/src/test/api.ts`.
- Go handler tests (table: no scan, other release, declared, collision, bad body → 400). Vitest for the client's request
  shape.
- Acceptance: `make test` green.

### Step 5: Stage 1 — existing participants, collisions and free names
- `ui/src/stages/Target.tsx`: a checkbox *Another connector or Trust Anchor already runs in this cluster* bound to
  `target.sharedCluster` (reducer action through the existing `targetSet`, so it is part of the scan key's
  neighbourhood but not the key). For a cluster target with a context, a *Look for connectors in this cluster*
  action reuses the scan hook from `ScanPanel.tsx`. Extract `useScan` into `ui/src/state/` or a shared hook rather than
  duplicating it. It then calls `/api/ownership` and shows:
  - the releases found (`<name>` in `<namespace>`, chart and version, status). When one exists, the checkbox shows as
    detected and ticked, but stays a user answer only if the user ticks it;
  - each collision as an error line next to the namespace or release field, with the free suggestion. For
    `CollisionSameRelease`, a *Reconfigure the existing release `<name>`* confirmation sets `AppState.reconfigure`
    and clears the error;
  - the free suggestion with one *Use these* button that sets namespace and release name. That changes the scan
    key, so the reducer drops the scan and the confirmation as today (`scanTargetChanged`), and Stage 4 re-scans.
  Wording lives in a `targetText.ts`/existing text module, matching `infrastructureText.ts`. A one-line JSDoc on any new
  component.
- Vitest (`Target.test.tsx`, reducer tests): checkbox round-trip, list rendering, each collision kind shown as an
  error, the confirmation clears only `CollisionSameRelease` and is dropped on a target change, *Use these* updates
  the target and clears the scan, no suggestion offered for File only, the denied `releases` probe shows the fixed
  reason text.
- Acceptance: `npm test` and `npm run build` (via `make ui`) green.

### Step 6: Stage 4 — refused `bundled` with the reason, `cluster` selected
- `ui/src/stages/Infrastructure.tsx` (+ `infrastructureText.ts`): Stage 4 fetches `/api/ownership` with the profile and the
  current scan whenever either changes (`sharedCluster` included), debounced like the prerequisites panel. For each
  refused dependency the `bundled` card is disabled and carries one reason line per `Reason`:
  - `otherRelease`: *`<release>` in `<namespace>` already runs a connector or Trust Anchor in this cluster*;
  - `foreignController`: *`<dependency title>` already runs in `<namespace>`*, one line per entry of
    `Refusal.Controllers` (with its version when known), so the copy fits every operator;
  - `declared`: *You said another participant runs in this cluster*;
  each with a link to the mode's `doc`. A dependency the user set to `bundled` also offers *Use the one already in the
  cluster*, which sets mode `cluster` with `source: user`.
- `ui/src/state/scan.ts` `applyDetection`: Stage 4 feeds it the `suggestions` of `/api/ownership` instead of the
  scan's, so the order of the two responses cannot matter. A suggestion with `refused` sets `source: refused` (the
  card says *pre-selected because another participant runs here*). `refused` choices are treated like `detected` ones
  (reset by `ActionClear`, dropped on a user edit, reset when the dependency is hidden).
- Both findings appear through the existing findings list (`Findings.tsx`) with their field anchors. Pass the session
  scan and `reconfigure` in the `/api/render` request body (`useReviewRender.ts` and the render client).
- Vitest: disabled card with each reason (the `foreignController` line for cert-manager and for an operator), switch
  action, own-controller case keeps `bundled` enabled, ticking the checkbox with no scan gives the same infrastructure
  as a scan with another release, unticking clears the `refused` choices only, the render request carries the scan and
  `reconfigure`.
- Acceptance: `make test` green; manual check with `make build` against a k3s cluster holding `k3s/provider.yaml`
  (optional, `internal/cluster/live_test.go` style).

### Step 7: Documentation
- `doc/config-tool/USER_JOURNEY.md`: an *As shipped (US-4.6, ADR 0031)* paragraph under Stage 4 (the four
  dependencies, the `refused` pre-selection), and a sentence under Stage 1 on the existing-release list, the
  shared-cluster checkbox, the collision error with its confirmation and the free suggestion.
- `doc/config-tool/FEATURE_MODEL.md` "An operator is cluster-wide": add the as-shipped precision (own controller
  keeps `bundled`, the refusal selects `cluster` and is an error for a user's `bundled`, the ClusterIssuers and the
  OpenTelemetry operator count as cluster-wide).
- `doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once`: one sentence that dsc-config
  refuses a second owner and that release names must differ across namespaces. `config-tool/README.md`: the new
  endpoint, the profile field and the `refused` source. Release notes entry in `doc/release-notes/10-x.md` only if
  config-tool changes are listed there (follow the precedent of US-4.5).
- `AGENTS.md`: flip the US-4.6 line from *planned* to *shipped* and mention `otelOperator`, `source: refused` and
  `release-collision`.
- Run `.github/scripts/check-links.sh` for the touched docs.
