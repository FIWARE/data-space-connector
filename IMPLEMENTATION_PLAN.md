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
     (the case US-4.3 already pre-selects `cluster` for, now also refused). Only the first kind is evidence that the
     target does not own it (see *A refusal never blocks ...*);
  3. `declared`: the user ticked *Another connector or Trust Anchor already runs in this cluster* on Stage 1
     (`target.sharedCluster`, FEATURE_MODEL's "or the user says ..."). This covers *File only* targets and scans
     whose `releases` probe was denied or failed.
  An own controller (`Finding.OwnRelease`, US-4.3's `ownRelease` rule) always keeps `bundled`, so reopening the
  release that installed the operator never removes it, even with other participants present.
- **A refusal never blocks an owner it cannot rule out.** Following the refusal on the release that installed an
  operator removes the subchart on the next `helm upgrade`: the controller and webhook go, and for cert-manager so do
  the ClusterIssuers every participant issues from. So each `Refusal` carries `Verified`. It is true only when the scan
  shows that the target release does not run the controller, and only two observations show that: a controller whose
  Helm annotations name a *different* release was seen, or the dependency's CRD is not served (probe `notFound`, so
  nothing runs it). A controller without `meta.helm.sh/release-*` annotations is no such evidence. ADR 0028
  (Consequences) records that the default k3s path (ADR 0007, `helm template` plus `kubectl apply`, as `pom.xml` does
  for the `operators` release), and any release applied from rendered output (GitOps tools such as Argo CD), leave
  operators unannotated. So the release that owns the operator looks exactly like a foreign one. An unannotated
  controller still gives `ReasonForeignController` and still pre-selects `cluster`, as US-4.3 does, but the refusal stays
  unverified. To tell the two apart, a controller finding carries the annotations it saw (`Finding.ReleaseName`,
  `Finding.ReleaseNamespace`, both empty when unannotated). Not seeing a controller is no evidence either, as in
  `detect.suggest`, which keeps the mode on `!ControllerSeen()`: the lookup matches a label selector and, for Mongo, an image-repository suffix
  (`controllerImage`), so a `nameOverride` or a mirrored image hides an own controller. Everything else is
  unverified: no scan (`declared` alone, the CLI, *File only*), an unreachable scan, the dependency's probe
  `denied`/`failed`, only unannotated controllers seen, a served CRD with no controller seen (Deployment list denied
  or no Deployment matched),
  including when the `releases` probe marks the target's own release `OwnRelease` and another release exists.
  A verified refusal disables the `bundled` card and makes a user's or loaded `bundled` (empty `source`), or an unset
  mode whose effective mode is `bundled` (see *An unset mode counts ...*), the blocking error `cluster-wide-owner`. An unverified one only pre-selects `cluster` for an unset, `detected` or `refused`
  choice whose effective mode is not a loaded `bundled` (see *A loaded values file that turns an operator on ...*). It leaves the
  `bundled` card selectable, and a user's or loaded `bundled` gets the warning
  `cluster-wide-owner-unverified`: ownership could not be verified, keep `bundled` only if this release installed the
  operator. Warnings never block `generate`.
- **An unset mode counts as what the chart does by default.** `infra.<dep>.mode` is a choice without a default, and
  an unanswered one writes no key. For `postgres` the chart then installs the Zalando operator anyway:
  `decentralizedIam.vcAuthentication.postgres-operator.enabled` defaults to `true` in the decentralized-iam subchart
  (PREREQUISITES.md: "both the connector and the Trust Anchor charts install that operator by default"). The other three
  are off by default (`cert-manager.enabled`, `certManagerResources.enabled`, `opentelemetry-operator.enabled`,
  `mongo-operator.enabled` all `false`). So the rules judge the *effective* mode, not the stored one. A dependency gains
  the bundle field `chartDefault: {mode, switch}`, which only `postgres` carries:
  `{mode: bundled, switch: decentralizedIam.vcAuthentication.postgres-operator.enabled}`. `ownership.EffectiveMode`
  returns the profile's mode when one is set. For an unset mode it reads `switch` in the chart values (`render.Values`,
  see *Values are read as the chart receives them*), the way `PostgresCluster` reads its key. When the key is absent or
  `true`, the mode is `chartDefault.mode`,
  and when it is `false` (a loaded values file that turns the operator off) the mode stays unset. A dependency without
  `chartDefault` has no effective mode when unset. The field renders nothing, so the mode stays a choice without a
  default. This closes three gaps that `ownership.Suggest` alone leaves open, because it runs only in Stage 4: the CLI
  with `sharedCluster: true` and no infrastructure choice, a UI user who goes from Stage 1 to Review without opening
  Stage 4, and a loaded values file that never mentions the operator key (the ticket's "the L2 rule fires if a loaded
  profile has it set anyway").
- **A loaded values file that turns an operator on is a loaded `bundled`.** `internal/load` never back-derives
  infrastructure modes, so a values file that sets `cert-manager.enabled: true` (or `certManagerResources.enabled`,
  `mongo-operator.enabled`, `postgres-operator.enabled`, `opentelemetry-operator.enabled`) still leaves the choice
  unset. Pre-selecting `cluster` there would write the switch `false`, and the next upgrade of that release would
  uninstall the operator (for cert-manager, the ClusterIssuers too) that every other participant depends on. Ticking
  the checkbox while editing the first participant's values (`k3s/operators.yaml` as *File only*) is enough to get
  there. So the loaded switch counts as a choice. A dependency's *owner switches* are computed from the bundle, with
  no new field: the paths its `bundled` mode writes `const true` and its `cluster` mode writes `const false`
  (`model.Dependency.OwnerSwitches()`: `cert-manager.enabled` and `certManagerResources.enabled`,
  `decentralizedIam.vcAuthentication.postgres-operator.enabled`, `mongo-operator.enabled`,
  `opentelemetry-operator.enabled`; `cert-manager.crds.enabled` and `managedPostgres`/`managedMongo` are not, because
  `cluster` does not write them `false`). A stored tool suggestion does not outrank the loaded file either: a choice
  with source `detected` or `refused` was never the user's, and both are persisted. US-4.3 already stores
  `{mode: cluster, source: detected}` for an unannotated controller, so a profile saved while reopening
  `k3s/operators.yaml` on the template path holds it today, and ticking the box without the values file stores a
  `refused` one. Such a choice counts as unset whenever an owner switch of its dependency is loaded `true`.
  `ownership.EffectiveMode` returns `(mode, Origin)` and checks, in order: the profile's mode when its `source` is
  empty, or when it is `detected`/`refused` and no owner switch is loaded `true` (`OriginProfile`); else any owner
  switch that the *loaded file* sets to `true` (`render.Values.Loaded`, never the chart default) gives `bundled`
  (`OriginLoaded`); then, for an unset mode, `chartDefault` as above (`OriginChartDefault`). An effective `bundled` of
  origin `OriginLoaded` is treated exactly as a loaded `bundled` choice: `ownership.Suggest` leaves it alone (it
  returns `ActionKeep`, overriding detection as well, so US-4.3's `detected` pre-selection for an unannotated
  controller no longer applies to it either), or returns `ActionClear` when a `detected`/`refused` choice of another
  mode is stored, so the stored suggestion is dropped and the loaded `bundled` comes back. The rules give the
  unverified warning or the verified error. Because the CLI never runs `Suggest`, and the render writes the stored
  mode's targets (`cert-manager.enabled: false` over the loaded `true`), core `ownership.Settle(b, p, res)` drops
  such a stored choice from the profile before anything renders or checks it: `dsc-config generate`,
  `POST /api/render` and `POST /api/ownership` all call it. Only a choice with an empty `source` (the user's) still
  outranks a loaded switch. A new configuration, or a loaded file that only reaches `bundled` through the chart
  default, keeps the pre-selection, so "answering the question by hand produces the same state" still holds for the
  newcomer.
- **Values are read as the chart receives them.** `render.Tree` holds only the leaves of answered foundations: the
  loaded file is not merged into it, and `pin` only marks leaves that already exist. A pinned leaf also carries the
  rendered value, not the loaded one. So a loaded key that no answered foundation writes (an unset postgres mode next
  to a loaded `postgres-operator.enabled: false`, or the k3s `consent-authority` with its loaded
  `managedPostgres.enabled: false`) is missing from the tree, and a pinned one is wrong there. `internal/check` already
  reads values the right way in `chartValues` (`memory.go`): the rendered leaf unless it is pinned, else the loaded
  file, else the chart default. That view moves to `internal/render` as `render.Values` (`render.NewValues(tree,
  opts.Overrides)`, with `Rendered`, `Loaded` and `Bool(path, def)`, the last being `deployed`'s per-key logic), so
  `check` (`memoryLimit` unchanged) and `ownership` share it without a cycle. `ownership.EffectiveMode` and
  `ownership.PostgresCluster` take a `render.Values`, never a bare tree.
- **The repo's reference layout is the acceptance scenario.** `k3s/operators.yaml` is a `data-space-connector` release
  `operators` in namespace `operators` that owns cert-manager, both the Postgres and Mongo operators and the
  `selfsigned-issuer` ClusterIssuer, and installs nothing else (`k3s/deploy.sh` step 2). It is the canonical "owned by
  another release" case, and it is also the release where a wrong refusal does harm. On the Helm path (`deploy.sh`,
  `-Phelm-install`), a `provider` target sees `operators` as another release and controllers annotated
  `operators/operators`. Those refusals are verified, so a `bundled` choice there is the `cluster-wide-owner` error.
  Reopening `operators` sees its own controllers, which keep `bundled` even though `provider`, `consumer` and the
  Trust Anchor are other releases. On the default template path (`pom.xml`), no release Secret exists and every
  controller is unannotated. `provider` then gets `cluster` pre-selected with unverified refusals. Reopening
  `operators` is never blocked and never switched: `k3s/operators.yaml` sets all three owner switches to `true`, so
  its unset choices are loaded `bundled` choices (*A loaded values file that turns an operator on ...*). Nothing is
  pre-selected, the card line says the tool cannot tell which release owns the controller, and each dependency gets
  the `cluster-wide-owner-unverified` warning, never the error. The same holds with no cluster at all, when
  `operators.yaml` is opened as *File only* and the checkbox is ticked (`declared`), and when the reopened profile
  already stores a `detected` or `refused` `cluster` for one of them (saved by today's US-4.3 tool, or after a tick
  without the values file): that choice is dropped and the loaded `bundled` returns.
- **The OpenTelemetry operator is the fourth cluster-wide dependency.** The chart has an `opentelemetry-operator`
  subchart (`opentelemetry-operator.enabled`, default `false`). It installs the `opentelemetry.io` CRDs, and
  release-named ClusterRoles, ClusterRoleBindings and the `<release>-opentelemetry-operator-mutation` webhook with
  `mpod.kb.io`, which intercepts every pod creation in the cluster. Stage 4 has no dependency for it today: `otlp`
  (US-4.5) covers the Collector only. It becomes `otelOperator` (modes `bundled` and `cluster`, gated by
  `obs.tracing`). US-4.3's `otel` probe only reports the served CRDs, so it gains the controller lookup the
  Postgres/Mongo probes already have, and own/foreign controllers then apply to it like to them. A CRD without a
  seen controller (Deployment list denied, or no Deployment matched) is neither own nor foreign, as for the other
  operators, so only
  `otherRelease`/`declared` can refuse it, and that refusal is unverified.
- **cert-manager also owns the issuers.** `templates/cert-manager-issuer.yaml` creates the ClusterIssuers
  `prod-issuer`, `ca-issuer`, `selfsigned-issuer` with fixed names, so two releases with
  `certManagerResources.enabled: true` collide on Helm ownership even without the subchart. `certManager`'s
  `bundled` mode is the only one that sets it, so refusing that mode covers both. No chart change.
- **A refusal selects `cluster`, from a scan or by hand.** Core `ownership.Suggest` merges US-4.3's detection with the
  refusals of all three reasons. Each refused dependency whose choice is unset, `detected` or `refused` gets mode
  `cluster` with the new non-user source `refused` (`profile.SourceRefused`, same rules as `detected`: it requires a
  mode, and any user edit drops it). A `refused` choice whose refusal has gone (checkbox unticked, re-scan) is
  cleared. Infrastructure choices have no `user` source (that exists for features only, US-2.2): a choice with an
  empty `source` is the user's or was loaded, and it is never touched, nor is a choice whose effective mode is a
  loaded `bundled` (`OriginLoaded`; a stored `detected`/`refused` one of another mode is cleared), so a user's or
  loaded `bundled` stays and gets the
  `cluster-wide-owner` error or the `cluster-wide-owner-unverified` warning (see *A refusal never blocks an owner it
  cannot rule out*). The CLI only sees `declared`, because it never scans, so it only ever warns. Stage 4 applies the
  merged suggestions of
  `POST /api/ownership` only, so a tick without a cluster and a scan with another release give the same modes. The
  hand answer cannot block a `bundled` the user keeps, because without a cluster nothing shows who owns the operator.
  This is a deliberate limit on "the same state". After the switch, US-4.4's *Install first* card covers the case where
  no operator runs yet.
- **Ownership suggestions apply only to a settled scan.** `useScan` re-scans after every target change, and
  `scanTargetChanged` drops the scan meanwhile. An ownership request sent in that gap would clear every `refused`
  choice, and the scan's answer would set them again. So Stage 4 applies `/api/ownership` suggestions only when there
  is nothing to wait for. That is a *File only* target, a cluster target that cannot be scanned (a `ScanBlocker`), or a
  scan for the current key whose status is `done`, `unreachable` or `failed`. It never applies them while the scan is
  `scanning`, or while a scannable key has no scan yet. Each request carries a sequence number, and a response older
  than the latest request is dropped, so the order of the responses cannot matter.
- **Scan stays session state.** Refusals and collisions are computed, never stored. The profile gains the user's own
  answer `target.sharedCluster` (`yaml:"sharedCluster,omitempty"`) and the source value `refused`, and stays
  `format: 1`, like `role`/`features`.
- **Free names are free cluster-wide.** A namespace is taken by a release of the *same* chart, because two releases
  of one chart in one namespace share fixed-name objects. Every connector renders the ConfigMap `ca-certs-script`
  (`templates/ca-script.yaml`, ungated), and by default also `dsconfig`, `identityhub*`, `rainbow` and
  `status-list-server*`. A release of the *other* chart takes the namespace only when both render the Zalando CR
  `postgres`. A Trust Anchor renders it through `managedPostgres.enabled` (default `true`), and a connector through
  `decentralizedIam.vcAuthentication.managedPostgres.enabled` (default `true`, values.yaml:34). The bundle's `postgres`
  modes `bundled` and `cluster` both set the connector key to `true`; only `external` sets it to `false`. So a default
  connector beside a Trust Anchor collides on Helm ownership of `postgresql/postgres`. The repo's own layout works only
  because it turns that off: `k3s/deploy.sh` and `pom.xml` install the connector release `consent-authority` into
  namespace `trust-anchor`, and `k3s/consent-trust-anchor.yaml` sets `managedPostgres.enabled: false` because "a second
  `postgres` cluster from this release would be the same object". Both sides of the test are read from values, never
  from a manifest. For the target, `ownership.PostgresCluster(chart, values)` reads the chart's key in the chart values
  (`render.Values`), so a loaded `false` counts as well as the `external` mode, even when no answered foundation
  writes the key. For an existing release, the `releases` probe reads the
  same key from the release's user-supplied values (`config`) and sets `Finding.PostgresCluster`. In both cases an
  absent key means the chart default `true`. The probe declares that one boolean per chart as nested typed structs
  under `releaseMeta.Config` (`json:"config"`), one branch per chart path. Because they are typed structs,
  `json.Decoder` still skips every other value without building it, and nothing else is kept. The leaf is a small
  `optionalBool` type whose `UnmarshalJSON` never fails: a JSON bool sets it, while `null` or any other type
  (a user-supplied string, say) leaves it unset, so one odd value never turns into a corrupt-release probe failure.
  Unset means absent and counts as the chart default `true`. `config` is never decoded into a generic
  `map[string]any`, which would pull every user-supplied value into memory, passwords included (ADR 0028 is amended by
  ADR 0031). The two key paths are one Go table, `cluster.PostgresClusterKeys` (chart name → `[]string` path), which
  `ownership` reads through `render.Values`. The probe maps each chart to an accessor on `releaseMeta`, and a test keeps
  the accessors in sync with the table: for each chart it builds a release whose `config` sets the table's path to
  `false`, decodes it and expects the accessor to report `false`. The other overlap,
  the Secret `mongodb-admin-password`, needs `managedMongo.enabled` in both charts (default `false` in both) and is out
  of scope. A release name is free when no connector or Trust Anchor
  release uses it in *any* namespace. Helm scopes release names per namespace, but the subcharts name cluster-scoped
  objects after the release. Rendering `k3s/provider.yaml` gives `<release>-vc-operator-metrics-auth-role` (ClusterRole
  and ClusterRoleBinding). With the observability or operator subcharts enabled it also gives
  `<release>-grafana-clusterrole`, `<release>-kube-state-metrics`, `<release>-prometheus-server`,
  `<release>-opentelemetry-operator-*`, the `<release>-postgres-operator-pod` PriorityClass and the cert-manager roles
  and webhooks. Two releases with the same name therefore collide on Helm ownership even in different namespaces. The
  suggestion keeps a free current value, or else tries `<value>-2`, `<value>-3`, … (bounded, truncated to
  `profile.MaxNamespaceLength`/`profile.MaxReleaseNameLength` before the suffix). An existing release with the
  target's namespace, name and chart counts as taken too, so the suggestion is offered next to *Reconfigure* (a second
  participant typed as `provider` again in the k3s layout must not be left with reconfiguring as the only fix). It
  never rewrites the target by itself.
- **Free names are proposed before any name is typed.** Both names start empty, and US-4.3's scan is blocked until
  both are set (`ScanBlocker.NoRelease`), so Stage 1's *Look for connectors in this cluster* needs only a context:
  it calls `/api/scan` with release and namespace both empty. The server accepts that pair (one empty without the other
  stays a 400). `ownedBy` is already false for an empty release, so the lookup marks nothing own, and only its
  `releases` probe is used. Ownership compares release findings with the profile's target itself (the probe's
  `OwnRelease` is the same test, kept for display), so the lookup stays valid when the names are typed later. An empty
  field is seeded before the free search: with the role id (`provider`, `consumer`, `consumer-provider`, `operator`),
  or with the chart name (`data-space-connector`, `trust-anchor`) for no role or `custom`. Both are valid DNS-1035
  labels, so the seed can be both the namespace and the release name. A cluster that already holds `provider` thus gets
  `provider-2` before the user types anything. The lookup is session state like the scan. Stage 4 never judges refusals from it, because a
  lookup without names cannot tell an own controller from a foreign one.
- **A collision with an existing release is an error, and reconfiguring is confirmed explicitly.** Rule
  `release-collision` (error, Stage 1) fires when the scan shows a release of a bundled chart that collides with the
  target. It cannot be cleared when the release has the target's name in another namespace, when another release of
  the *same* chart already lives in the target namespace, when a release of the *other* chart lives there and both it
  and the target render the CR `postgres` (see *Free names are free cluster-wide*), or when the release has the target's namespace and name but
  is of the *other* chart (e.g. a Trust Anchor where a connector is configured). The fix offered for these is the free
  suggestion. When the release has the target's namespace, name *and* chart, it is either the release being reopened
  or a second participant given the same names. That stays an error until the user either confirms *Reconfigure the
  existing release `<name>`* on Stage 1 or takes the free suggestion offered next to it. The confirmation
  is session state (`AppState.reconfigure`, keyed by namespace/release, dropped with the scan when the target changes)
  and is passed to `POST /api/render` next to the scan. The CLI never scans, so it never sees the rule.
- **Out of scope:** public-host clashes between participants that share a `domain.base` (the scan does not read
  Ingresses; `host-collision` stays per-release), reading release manifests or any value other than the
  `postgres` CR switch, the `mongodb-admin-password` overlap of a connector and a Trust
  Anchor that both enable `managedMongo` in one namespace, the Trust Anchor bundle's own dependencies (`model/1.3.6` has no
  `infrastructure:`), and any write to the cluster.

## Steps

### Step 1: Core ownership judgement, own-release marking, `target.sharedCluster`, ADR 0031
- `internal/cluster/probe_releases.go`: set `Finding.OwnRelease` on the release whose namespace and name equal
  `ScanOptions.Namespace`/`Release`. Update the field's doc in `scan.go` ("a controller installed by, or the release
  of, the scan's target release"). Add `Finding.PostgresCluster bool` (`json:"postgresCluster,omitempty"`), read from
  the release's `config` at `cluster.PostgresClusterKeys[chart]` (absent → `true`), the only value `releaseMeta`
  declares, as nested typed structs with an `optionalBool` leaf (*Free names are free cluster-wide*). Update its
  "values and manifests are skipped" doc accordingly. Extend `scan_test.go` with table cases: own release marked, a
  connector release with the key unset → true, with `false` → false, with a string or `null` there → true and the
  probe still `found`, a Trust Anchor release with `managedPostgres.enabled: false` → false, plus the sync test of
  the accessors against `PostgresClusterKeys`.
- `internal/cluster/probe_operators.go` `controllers`: set `Finding.ReleaseName`/`Finding.ReleaseNamespace` from the
  Deployment's `meta.helm.sh/release-name`/`-namespace` annotations (`json:"releaseName,omitempty"`,
  `json:"releaseNamespace,omitempty"`, empty when unannotated). Names only, like the release findings. `OwnRelease`
  stays as it is. `scan_test.go`: an annotated controller of another release carries both, an unannotated one neither.
- `internal/profile/profile.go`: `Target.SharedCluster bool` (`json:"sharedCluster,omitempty" yaml:"sharedCluster,omitempty"`)
  plus `FieldSharedCluster`. `internal/profile/infrastructure.go`: `SourceRefused InfraSource = "refused"`, validated
  like `SourceDetected`. Tests: strict decode of an old profile without either, round-trip with both, deterministic
  encode, `source: refused` without a mode rejected.
- Move `check.chartValues` (`internal/check/memory.go`) to `internal/render/values.go` as `render.Values`
  (*Values are read as the chart receives them*): `NewValues(tree Tree, res *load.Result) Values`, `Rendered`,
  `Loaded`, `Bool(p roundtrip.Path, def bool) bool`. `memoryLimit` and its helpers call it unchanged, and the existing
  `internal/check` tests must pass as they are. New `render` test table for `Bool`: rendered leaf, pinned leaf with a
  loaded value, loaded only, absent → default, a loaded non-bool → default.
- New core package `internal/ownership` (no `net/http`; `layering_test.go` must still pass), one-line GoDoc each:
  - `type Reason string` with `ReasonOtherRelease`, `ReasonForeignController`, `ReasonDeclared`;
  - `type Release struct{ Name, Namespace, Chart, Version, State string }`, which the UI shows;
  - `type Refusal struct{ Dependency string; Reasons []Reason; Releases []Release; Controllers []cluster.Finding;
    Verified bool }`, with `Verified` as defined in *Decisions*;
  - `OtherReleases(scan *cluster.Result, t profile.Target) []Release`: release findings whose namespace and name are
    not the target's and whose status is not `uninstalled`, sorted. It compares with `t`, not `OwnRelease`, so a
    lookup without names (*Decisions*) works. A nil scan, an unreachable scan or a non-found probe give nil;
  - `Refusals(b model.Bundle, p profile.Profile, scan *cluster.Result) map[string]Refusal`: one entry per
    `clusterWide` dependency that has a `bundled` mode and is refused (rules in *Decisions*), whatever its current mode;
  - `PostgresCluster(chart string, v render.Values) bool`: whether the target renders the CR `postgres`, the
    chart's `cluster.PostgresClusterKeys` path read through `v.Bool` with default `true`. Callers render the profile
    with the loaded overrides as they already do (`check.Evaluate`, `/api/ownership`), build `render.NewValues` and
    pass the result on as `postgresCluster`;
  - `type Collision string` with `CollisionOtherNamespace` (name taken elsewhere), `CollisionNamespaceTaken`
    (another release of the target's chart in the target namespace, or one of the other chart when it and the target
    both render the CR `postgres`), `CollisionOtherChart` and `CollisionSameRelease` (the only confirmable one);
    `Collisions(scan *cluster.Result, t profile.Target, postgresCluster bool) []TargetCollision` with the colliding
    `Release` each;
  - `FreeTarget(b model.Bundle, p profile.Profile, scan *cluster.Result, postgresCluster bool) (Suggestion, bool)`:
    `Suggestion{Namespace, ReleaseName string}`, both free cluster-wide as defined in *Decisions*. An empty field is
    seeded with `p.Role`, or with `b.Chart.Name` for no role or `custom`. A release with the target's namespace, name
    and chart counts as taken, so `CollisionSameRelease` gets a suggestion too. false when the scan has no usable
    `releases` probe or the (non-empty) target is already free. Name constants (`maxSuffix`, suffix separator), not
    literals.
  Share one helper for the own/foreign controller test with `internal/detect` and `internal/prerequisites` instead of a
  third copy. Put it on `cluster.Finding` (e.g. `IsOwnController`/`IsForeignController`, the latter including
  unannotated controllers as US-4.3 does, plus `IsOtherReleaseController` for an annotated controller of a different
  release, the only kind that verifies a refusal), so `detect`, `prerequisites` and `ownership` all call it and
  `ownership` can import `detect` (Step 3) without a cycle.
- Table-driven `ownership_test.go`: no scan, unreachable, releases denied, own release only, other DSC release,
  Trust Anchor release, `uninstalled` release ignored, foreign controller, own controller plus other release (not
  refused), declared on File target, non-clusterWide dependency never listed, a lookup without names (nothing
  `OwnRelease`) judged against a typed target. `Verified`: other release with the CRD not served → true; controller
  annotated with another release → true; unannotated controller (with or without another release) → refused with
  `foreignController` but false; CRD served, Deployment list visible but no controller matched → false; denied Deployment list
  with own release plus another release → false; dependency probe `failed` → false; declared without scan → false.
  The k3s reference layout (*Decisions*), modelled on `k3s/operators.yaml`: Helm path, target `provider/provider`
  with release `operators/operators` and controllers annotated `operators/operators` for cert-manager, Postgres and
  Mongo → three verified refusals with both `otherRelease` and `foreignController`; Helm path, target
  `operators/operators` with the same controllers (own) and releases `provider`, `consumer`, `trust-anchor` → no
  refusal; template path, no release findings and unannotated controllers, for either target → refusals with
  `foreignController`, all unverified.
  Collisions: none, same release,
  same name and namespace of the other chart, name taken in another namespace, namespace taken by a differently named
  release of the same chart. A connector target in a namespace holding only a Trust Anchor release: with
  `postgresCluster` true (postgres mode unset, `bundled` or `cluster`) → `CollisionNamespaceTaken`; with it false
  (mode `external`, or the k3s `consent-authority` beside `trust-anchor` with its loaded `managedPostgres.enabled:
  false`) → none; a Trust Anchor release whose `PostgresCluster` is false → none either way. A Trust Anchor target
  in a namespace holding a connector release with `PostgresCluster` true → `CollisionNamespaceTaken`, with it false
  (the k3s layout seen from the Trust Anchor) → none. `PostgresCluster`: connector values with the key absent → true,
  `external` mode → false, mode unset with only the loaded `managedPostgres.enabled: false` (no leaf in the tree) →
  false, mode `bundled` with a pinned leaf and the loaded `false` → false; Trust Anchor values absent → true. FreeTarget: free, taken namespace
  → `-2`, `-2` also taken → `-3`, a Trust Anchor's namespace for a default connector → `-2`, kept for an `external`
  one, release name taken in *another* namespace
  → `<name>-2` even though the namespace is free, length truncation for 63/53, the same release (namespace, name and
  chart) → `<name>-2`/`<namespace>-2`, empty names seeded from the role (`provider` free → `provider`; taken →
  `provider-2`), empty names with role `custom` seeded from the chart name.
- `doc/adr/0031-config-tool-cluster-wide-ownership.md` (format of 0028–0030): context, the three reasons, own-controller
  precedence, the effective mode of an unset choice (owner switches loaded `true` first, which are never switched
  because that would uninstall the operator from its owner and which also outrank a stored `detected`/`refused`
  choice, settled away by `ownership.Settle`, then `chartDefault`, and why only `postgres` has one),
  why both value
  reads go through `render.Values` rather than the tree, verified against
  unverified refusals (why an owner it cannot rule out is never blocked, why an unseen controller is no evidence, and
  why an unannotated controller is not either: the `helm template` path of ADR 0007 and GitOps tools leave the owner's
  own controller unannotated, so only another release's annotations verify), the k3s `operators` release as the
  reference scenario on both deploy paths,
  the names-free lookup and its seed, why `otherRelease` refuses even with no operator present, ClusterIssuer names, the
  release-named cluster-scoped objects that make release names cluster-wide, the fixed-name namespaced objects that make
  a namespace per chart (`ca-certs-script`, `postgres`), why a connector may share a Trust Anchor's namespace only when
  one of them does not render the CR `postgres`, the one value the `releases` probe now reads through typed structs
  rather than a generic map, and the release annotations controller findings now carry (both amending ADR 0028), the
  four collision kinds and the session-only confirmation, the `refused` source, the OTel operator as the fourth
  dependency, why the scan is never stored, and the out-of-scope list. Add it to `doc/adr/README.md`.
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
- `internal/model/infrastructure.go`: `Dependency.ChartDefault *ChartDefault` (yaml `chartDefault`,
  `ChartDefault{Mode, Switch string}`). Validation: `mode` is one of the dependency's modes, and `switch` is the path of
  a `const true` target of that mode and one of the dependency's owner switches. `Dependency.OwnerSwitches()
  []roundtrip.Path` (paths `bundled` writes `const true` and `cluster` writes `const false`, *Decisions*); validation:
  every `clusterWide` dependency with both modes has at least one. `model/10.16.0/bundle.yaml`: `chartDefault` on
  `postgres` (*Decisions*), and the field documented in the header's infrastructure block next to `detect`.
  `internal/ownership`: `type Origin string` (`OriginProfile`, `OriginLoaded`, `OriginChartDefault`) and
  `EffectiveMode(d model.Dependency, p profile.Profile, v render.Values) (string, Origin)`: the profile's mode unless
  its `source` is `detected`/`refused` and an owner switch is loaded `true`, else `bundled` when `v.Loaded` holds
  `true` at an owner switch, else, for a dependency with `chartDefault`, `chartDefault.mode` when `v.Bool(switch,
  true)` holds, and unset otherwise. `Settle(b model.Bundle, p
  profile.Profile, res *load.Result) profile.Profile`: a copy of `p` without the `detected`/`refused` choices whose
  dependency has an owner switch loaded `true` (it reads the loaded file only); `internal/cli` `generate`,
  `internal/server/render.go` and `/api/ownership` call it before rendering, and `check.Evaluate` gets the settled
  profile.
- `internal/ownership`: `Suggest(b *model.Bundle, p profile.Profile, scan *cluster.Result, v render.Values)
  map[string]detect.Suggestion`. It starts from `detect.Suggest` when a scan is given. A dependency whose effective
  mode is `bundled` with `OriginLoaded` gets `ActionKeep`, whatever detection or the refusal says, or `ActionClear`
  when the profile stores a `detected`/`refused` choice of another mode for it. Any other refused
  dependency gets `ActionSet`, mode `cluster`, the detect
  answers and `Refused []Reason`. A dependency whose profile choice is `source: refused` and that is no longer refused
  gets `ActionClear`, unless detection sets it. `detect.Suggestion` gains `Refused []string` (`json:"refused,omitempty"`);
  `detect` must not import `ownership`, so the reasons travel as their string values. The own-controller case is
  unchanged. `/api/scan` keeps returning plain detection; it carries no profile.
- New rule kinds in `internal/model/checkrules.go`, empty structs validated like the other kinds, each with the
  severity named below:
  - `ClusterWideOwner` (yaml `clusterWideOwner`, stage `infrastructure`, severity must be `error`): a verified
    refusal; message refs `{{ .dependency }}` (title), `{{ .reasons }}` and `{{ .releases }}` (`name in namespace`,
    joined);
  - `ClusterWideOwnerUnverified` (yaml `clusterWideOwnerUnverified`, stage `infrastructure`, severity must be
    `warning`): an unverified refusal, same message refs;
  - `ReleaseCollision` (yaml `releaseCollision`, stage `target`, field `target.releaseName` or `target.namespace`,
    both added to the addressable fields); message refs `{{ .release }}`, `{{ .namespace }}`, `{{ .chart }}`,
    `{{ .collision }}`.
- `internal/check/check.go`: `Evaluate(b, p, opts render.Options, env ownership.Env)` with
  `Env{Scan *cluster.Result; Reconfigure bool}`. For each refused dependency whose effective mode
  (`ownership.EffectiveMode` on the `render.Values` `Evaluate` already builds, *Decisions*) is `bundled`,
  `clusterWideOwner` emits a finding when the refusal is `Verified` and `clusterWideOwnerUnverified` emits one when it
  is not, both with field `infrastructure.<dep>`. Never both. `releaseCollision` emits one per `ownership.Collisions` entry (with `postgresCluster` from
  `ownership.PostgresCluster` on the same values), except
  `CollisionSameRelease` while `Reconfigure` is set. Update both callers: `internal/cli/cli.go` passes an empty `Env`
  (only `declared` fires), and `internal/server/render.go` passes the request's. `renderRequest` gains
  `Scan *cluster.Result json:"scan,omitempty"` (documented like `prerequisitesRequest.Scan`) and
  `Reconfigure bool json:"reconfigure,omitempty"`.
- `model/10.16.0/bundle.yaml`: rules `cluster-wide-owner` (error) and `cluster-wide-owner-unverified` (warning), both
  stage infrastructure with doc `doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once`.
  The error says that another participant's release runs in this cluster, or the operator is already installed, and
  that the scan shows this release does not run it. It asks the user to choose *already in the cluster*. The warning
  says that another participant runs in this cluster but the tool could not see who runs the operator. It tells the
  user to keep `bundled` only if this release installed it, because switching to *already in the cluster* uninstalls
  the operator from this release on the next upgrade (for cert-manager, also the ClusterIssuers the other
  participants issue from). Then `release-collision` (stage target; the message names the release and asks the user to
  use the suggested free names, or to confirm reconfiguring when it is the same release). Document both kinds in the
  bundle's header comment block next to the other rule kinds.
- Tests: `internal/ownership` `Suggest` table, including the pinned equivalence *declared without scan ⇒ the same
  modes as a scan with another release*, the untick case (`refused` cleared, a choice with an empty `source` kept), and a `detected`
  `bundled` from an own controller kept, and an unverified refusal that still pre-selects `cluster` for an unset choice
  but leaves a loaded `bundled` alone. Loaded owner switches: `k3s/operators.yaml` loaded with `declared` and no scan
  → no suggestion for `certManager`, `postgres` or `mongo` (all `ActionKeep`); the same file on the template-path scan
  (unannotated controllers, no release findings) → `ActionKeep` for all three, overriding detection; on the Helm path
  as `operators/operators` (own controllers) → no `refused` pre-selection; a loaded `certManagerResources.enabled:
  true` alone → `ActionKeep` for `certManager`; a loaded `postgres-operator.enabled: false` with `declared` →
  `cluster` pre-selected; a new configuration (nothing loaded) with `declared` → `cluster` pre-selected for all four.
  Stored tool suggestions against loaded owner switches: `k3s/operators.yaml` loaded with a stored `{mode: cluster,
  source: detected}` for `certManager` on the template-path scan → `ActionClear`; the same with `source: refused` and
  `declared`, no scan → `ActionClear`; the same with an empty `source` (the user's `cluster`) → kept, no suggestion.
  `Settle` table: those two stored choices dropped, the user's one kept, a `detected` `cluster` with the switch loaded
  `false` or absent kept.
  `internal/check` table: verified refusal + bundled → error only; unverified
  refusal + bundled → warning only; refused + cluster → none; own controller → none; denied Deployment list with own
  release plus another release and a loaded `bundled` → warning; CRD served with no controller matched, another
  release and a loaded `bundled` → warning; declared without scan and a loaded `bundled` → warning; other release with
  the CRD not served and a user's `bundled` → error; a controller annotated with another release and a user's `bundled`
  → error; an unannotated controller and a loaded `bundled` → warning; the k3s reference layout: `k3s/operators.yaml`
  loaded as target `operators/operators` with no infrastructure choice (its owner switches only) and `declared`, no
  scan → three warnings and no error; the same on the template path (unannotated controllers, no release findings) →
  three warnings and no error, on the Helm path (own controllers) → nothing, the template path with a stored
  `detected` `cluster` for `certManager` → three warnings (the stored choice settled away) and no `cluster` render of
  `cert-manager.enabled`, and `k3s/provider.yaml` with its three
  modes switched to `bundled` against the Helm-path scan → three errors; each collision
  kind, including a default connector beside a Trust Anchor; same release with and without `Reconfigure`. Effective
  mode: unset postgres mode + declared without scan → warning; unset postgres mode + verified refusal → error; unset
  postgres mode with a loaded `postgres-operator.enabled: false` + declared → none; unset `certManager`, `mongo` and
  `otelOperator` + declared → none; unset `mongo` with a loaded `mongo-operator.enabled: true` + declared → warning.
  `EffectiveMode` table (set mode returned as is with `OriginProfile`, unset with key absent/`true`/`false`, unset
  with the `false` only in the loaded file and no leaf in the tree → unset, no `chartDefault`; unset with an owner
  switch loaded `true` → `bundled`/`OriginLoaded` for each of the four dependencies; a stored `detected` or `refused`
  `cluster` with an owner switch loaded `true` → `bundled`/`OriginLoaded`, the same with an empty `source` →
  `cluster`/`OriginProfile`; postgres unset with the key absent
  → `bundled`/`OriginChartDefault`; a loaded `cert-manager.crds.enabled: true` alone → unset). `internal/model`
  validation of `chartDefault` (unknown mode, `switch` not a `const true` target of that mode, `switch` not an owner
  switch), `OwnerSwitches` per dependency of the bundle, and a `clusterWide` dependency without an owner switch
  rejected.
  `internal/model` validation of both kinds (`testdata` invalid/valid fixtures). A server test posts a render with a
  scan holding another release.
- Acceptance: `go test ./...` green. A profile with `infrastructure.postgres.mode: bundled` and `sharedCluster: true`
  passes `dsc-config generate` and prints the `cluster-wide-owner-unverified` warning, and so does one with
  `sharedCluster: true` and no infrastructure choice at all (the chart default installs the operator). A server render
  with a scan
  holding another release and the Postgres CRD not served (or a Postgres controller annotated with another release)
  returns the `cluster-wide-owner` error. The same render with the CRD served and no controller seen, or with an
  unannotated controller, returns the `cluster-wide-owner-unverified` warning. `dsc-config generate` with
  `k3s/operators.yaml` loaded, `sharedCluster: true` and no infrastructure choice prints three
  `cluster-wide-owner-unverified` warnings and writes all three owner switches as `true`, as loaded. It does the same
  when the profile stores `{mode: cluster, source: refused}` for all three.

### Step 4: `POST /api/ownership`
- `internal/server/ownership.go`, route in `internal/server/api.go`: body `{profile, sourceSha256?, scan?}` (same
  validation and token as `POST /api/prerequisites`; the profile is rendered with the loaded overrides as in
  `POST /api/render`, and `render.NewValues` gives `postgresCluster` and the values `ownership.Suggest` takes), response
  `{otherReleases: [], refusals: {<dep>: Refusal}, suggestions: {<dep>: Suggestion}, loadedBundled: [<dep>],
  collisions: [], freeTarget: Suggestion|null}`, where `loadedBundled` lists the dependencies whose effective mode is
  `bundled` with `OriginLoaded` (after `ownership.Settle`, so a stored `detected`/`refused` choice settled away is
  listed and its suggestion is `ActionClear`). It holds names, namespaces, versions and reason
  and collision codes only. Every shown text is UI copy. The scan is not retained after the request.
- `internal/server/scan.go` `checkScanQuery`: accept `release` and `namespace` both empty, the names-free lookup of
  Stage 1 (*Decisions*). Exactly one of them empty stays a 400, and a non-empty value is still validated like
  `profile.Target`. Table cases for all three.
- `ui/src/api/ownership.ts`: typed client and types mirroring the Go JSON, plus fixtures in `ui/src/test/api.ts`.
- Go handler tests (table: no scan, other release, declared, collision, a default connector beside a Trust Anchor
  (collision) and an `external` one (none), same release with a `freeTarget`, empty names
  with a seeded `freeTarget`, bad body → 400). Vitest for the client's request
  shape.
- Acceptance: `make test` green.

### Step 5: Stage 1 — existing participants, collisions and free names
- `ui/src/stages/Target.tsx`: a checkbox *Another connector or Trust Anchor already runs in this cluster* bound to
  `target.sharedCluster` (reducer action through the existing `targetSet`, so it is part of the scan key's
  neighbourhood but not the key). For a cluster target with a context, a *Look for connectors in this cluster*
  action reuses the scan hook from `ScanPanel.tsx`. Extract `useScan` into `ui/src/state/` or a shared hook rather than
  duplicating it, parameterised by key and session slot. The action needs no names: it scans with release and
  namespace empty and stores the result as `Session.lookup`, keyed by kubeconfig and context only, so typing names
  does not drop it (a context change does). Stage 1 uses the current-key Stage 4 scan when one is `done`, else the
  lookup. It then calls `/api/ownership` with the current target and shows:
  - the releases found (`<name>` in `<namespace>`, chart and version, status), as a read-only *Detected:* list next
    to the checkbox. The checkbox always renders `target.sharedCluster` only, and a click only toggles that answer: a
    scan never ticks it or disables it. While a release is listed, the checkbox carries the hint *Already detected;
    Stage 4 treats the cluster as shared either way*, because the `otherRelease` refusal stays whatever the box says.
    Unticking it then changes nothing in Stage 4, which is correct, since the release is really there;
  - each collision as an error line next to the namespace or release field, with the free suggestion. For
    `CollisionSameRelease`, the free suggestion is offered next to a *Reconfigure the existing release `<name>`*
    confirmation, which sets `AppState.reconfigure` and clears the error;
  - the free suggestion with one *Use these* button that sets namespace and release name, also while both are still
    empty (seeded from the role or chart, *Decisions*). That changes the scan key, so the reducer drops the scan and
    the confirmation as today (`scanTargetChanged`), and Stage 4 re-scans. The lookup is kept.
  Wording lives in a `targetText.ts`/existing text module, matching `infrastructureText.ts`. A one-line JSDoc on any new
  component.
- Vitest (`Target.test.tsx`, reducer tests): checkbox round-trip; a scan that finds a release lists it as *Detected*
  and leaves `sharedCluster` false and the box unticked, then the user ticks it (`true`, hint shown) and unticks it
  (`false` again); list rendering, each collision kind shown as an
  error, `CollisionSameRelease` offers both *Reconfigure* and *Use these*, the confirmation clears only
  `CollisionSameRelease` and is dropped on a target change, *Use these* updates the target and clears the scan but
  keeps the lookup, the lookup runs and suggests names while both are empty, a context change drops the lookup, no
  suggestion offered for File only, the denied `releases` probe shows the fixed
  reason text.
- Acceptance: `npm test` and `npm run build` (via `make ui`) green.

### Step 6: Stage 4 — refused `bundled` with the reason, `cluster` selected
- `ui/src/stages/Infrastructure.tsx` (+ `infrastructureText.ts`): Stage 4 fetches `/api/ownership` with the profile and the
  current scan whenever either changes (`sharedCluster` included), debounced like the prerequisites panel. It applies
  the response only to a settled scan and drops responses older than the latest request (*Decisions*). For each
  verified refusal the `bundled` card is disabled. An unverified refusal leaves it selectable and adds the line
  *Could not see who runs `<dependency title>`; keep this only if this release installed it*. Either way the card
  carries one reason line per `Reason`:
  - `otherRelease`: *`<release>` in `<namespace>` already runs a connector or Trust Anchor in this cluster*;
  - `foreignController`: *`<dependency title>` already runs in `<namespace>`*, one line per entry of
    `Refusal.Controllers` (with its version when known), so the copy fits every operator. For an unannotated
    controller the line adds *not installed by a Helm release, so the tool cannot tell which release owns it*;
  - `declared`: *You said another participant runs in this cluster*;
  each with a link to the mode's `doc`. A dependency whose effective choice is `bundled` (set by the user, or listed in
  `loadedBundled`) also offers *Use the one already in the cluster*, which sets mode `cluster` through the normal user-edit path, leaving `source` empty (it drops a
  `detected`/`refused` source). Its text says that if this release installed the operator,
  switching uninstalls it on the next upgrade (for cert-manager, with the ClusterIssuers the other participants issue
  from). For an unverified refusal the action needs a confirmation in `ConfirmDialog`.
- `ui/src/state/scan.ts` `applyDetection`: Stage 4 feeds it the `suggestions` of `/api/ownership` instead of the
  scan's. A helper `scanSettled(answers, session)` next to `currentScanResult` decides when they may be applied
  (*File only*, a `ScanBlocker`, or a current-key scan that is `done`/`unreachable`/`failed`). A suggestion with `refused` sets `source: refused` (the
  card says *pre-selected because another participant runs here*). `refused` choices are treated like `detected` ones
  (reset by `ActionClear`, dropped on a user edit, reset when the dependency is hidden). A dependency in
  `loadedBundled` shows its `bundled` card as the effective choice, marked *turned on in the loaded values file*,
  without storing a mode.
- Both findings appear through the existing findings list (`Findings.tsx`) with their field anchors. Pass the session
  scan and `reconfigure` in the `/api/render` request body (`useReviewRender.ts` and the render client).
- Vitest: disabled card with each reason (the `foreignController` line for cert-manager and for an operator), an
  unverified refusal leaving a loaded `bundled` selected with the warning line, a `loadedBundled` dependency with
  `sharedCluster` ticked and no scan keeping its unset choice (no `refused` pre-selection) with the loaded marking,
  a stored `detected` `cluster` of a `loadedBundled` dependency cleared by the response's `ActionClear`,
  switch action with its uninstall text (offered for a user's and a `loadedBundled` `bundled`)
  and the confirmation when unverified, own-controller case keeps `bundled` enabled, *scan in progress does not clear
  refused choices* (a target change starts a re-scan, and the ownership response arriving meanwhile changes nothing),
  a stale ownership response dropped, ticking the checkbox with no scan gives the same infrastructure
  as a scan with another release, unticking clears the `refused` choices only, the render request carries the scan and
  `reconfigure`.
- Acceptance: `make test` green. Manual check with `make build` against the k3s data space on both deploy paths
  (optional, `internal/cluster/live_test.go` style; scenario in *Decisions*, *The repo's reference layout*):
  - Helm path (`k3s/deploy.sh`): target `provider/provider` shows `operators` (and the other participants) as other
    releases, the three `bundled` cards are disabled with the `otherRelease` and `foreignController` lines, and a
    `bundled` set by hand is the `cluster-wide-owner` error. Reopening `k3s/operators.yaml` as `operators/operators`
    keeps all three `bundled` cards enabled, with no finding;
  - template path (`mvn ... -Plocal`): target `provider/provider` gets `cluster` pre-selected (`source: refused`)
    with the unannotated-controller line. Reopening `k3s/operators.yaml` as `operators/operators` pre-selects nothing:
    the three `bundled` cards stay enabled, marked as turned on in the loaded file, with the same line and the
    `cluster-wide-owner-unverified` warning each, and `generate` still succeeds with the three switches `true`. The
    same file opened as *File only* with the checkbox ticked gives the same three warnings, and so does reopening a
    profile for it that was saved by today's US-4.3 tool with `detected` `cluster` choices.

### Step 7: Documentation
- `doc/config-tool/USER_JOURNEY.md`: an *As shipped (US-4.6, ADR 0031)* paragraph under Stage 4 (the four
  dependencies, the `refused` pre-selection), and a sentence under Stage 1 on the existing-release list, the
  shared-cluster checkbox, the collision error with its confirmation and the free suggestion.
- `doc/config-tool/FEATURE_MODEL.md` "An operator is cluster-wide": add the as-shipped precision (own controller
  keeps `bundled`, the refusal selects `cluster`, an unset Postgres mode counts as `bundled` because the chart installs
  the operator by default, a loaded values file that turns an operator on counts as a loaded `bundled`, outranks a
  stored `detected`/`refused` choice and is never switched, and for a user's or loaded `bundled` it is an error when the scan rules out
  ownership and a warning otherwise, the ClusterIssuers and the
  OpenTelemetry operator count as cluster-wide).
- `doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once`: one sentence that dsc-config
  refuses a second owner and that release names must differ across namespaces. `config-tool/README.md`: the new
  endpoint, the profile field and the `refused` source. Release notes entry in `doc/release-notes/10-x.md` only if
  config-tool changes are listed there (follow the precedent of US-4.5).
- `AGENTS.md`: flip the US-4.6 line from *planned* to *shipped* and rewrite it to the shipped scope: four
  `clusterWide` dependencies (`otelOperator` new), reasons `otherRelease`/`foreignController`/`declared`, verified
  refusals (`clusterWideOwner`, error) against unverified ones (`clusterWideOwnerUnverified`, warning; an unannotated
  controller never verifies), `source: refused`, the effective mode (`chartDefault` on `postgres`, loaded owner
  switches as `OriginLoaded`, `ownership.Settle`) read through `render.Values`, `releaseCollision` with the
  session-only *Reconfigure*, the names-free Stage 1 lookup and `Finding.PostgresCluster`/`ReleaseName`.
- Run `.github/scripts/check-links.sh` for the touched docs.
