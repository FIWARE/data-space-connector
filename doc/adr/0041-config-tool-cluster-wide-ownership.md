# 0041 - Refuse bundling a cluster-wide operator beside another participant, block only a verified refusal, and suggest a namespace and release name that are free cluster-wide

**Status:** Accepted
**Date:** 2026-12-01
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md) ("An operator is cluster-wide")
**Amends:** [ADR 0038](0038-config-tool-cluster-scan.md) (§ 3, § 5)
**Superseded in part by:** [ADR 0053](0053-config-tool-installation-detection.md) (releases are no longer found by Helm
release Secrets only; adds the `unmanaged` collision)

## Context

US-4.6 (#136) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md): one cluster often holds several participants,
a Trust Anchor and a few connectors. Four Stage 4 dependencies are cluster-wide: cert-manager with the fixed-name
ClusterIssuers of `templates/cert-manager-issuer.yaml` (`prod-issuer`, `ca-issuer`, `selfsigned-issuer`), the
Zalando PostgreSQL operator, the MongoDB operator and the OpenTelemetry operator, whose
`<release>-opentelemetry-operator-mutation` webhook intercepts every pod creation in the cluster. Only one release may
own each of them. When a participant's release owns one, it disappears with that release, and two releases that both
bundle it collide on Helm ownership.

The repo's reference layout shows both sides. `k3s/operators.yaml` is a connector release `operators` in namespace
`operators` that owns cert-manager, both database operators and `selfsigned-issuer`, and nothing else
(`k3s/deploy.sh` step 2). `provider`, `consumer` and the Trust Anchor must not bundle them; reopening `operators` must
never switch them off, because the next `helm upgrade` would remove the controllers, webhooks and ClusterIssuers every
other participant uses.

The scan of [ADR 0038](0038-config-tool-cluster-scan.md) already sees releases and controllers. It cannot always tell
who owns a controller: the default k3s path ([ADR 0007](0007-test-both-deployment-paths.md), `helm template` plus
`kubectl apply`, as `pom.xml` does) and GitOps tools such as Argo CD leave every object without
`meta.helm.sh/release-*` annotations, so the owner's own controller looks exactly like a foreign one.

## Decision

### 1. Three reasons refuse `bundled`

Core package `internal/ownership` (no `net/http`) returns `Refusals(b, p, scan)`: one entry per dependency with
`clusterWide: true` and a `bundled` mode that is refused, with all reasons that hold:

- `otherRelease`: the `releases` probe found a `data-space-connector` or `trust-anchor` release that is not the
  target and is not `uninstalled`. This refuses even when no operator runs yet, because the operator would otherwise
  become part of one participant's release and leave with it.
- `foreignController`: the dependency's probe saw a controller of another release, or an unannotated one (the case
  ADR 0038 already pre-selects `cluster` for).
- `declared`: the user ticked *Another connector or Trust Anchor already runs in this cluster* on Stage 1
  (`target.sharedCluster`). This covers *File only* targets, the CLI, and scans whose `releases` probe was denied.

A controller of the target release always keeps `bundled`, even with other participants present: reopening the
release that installed an operator never removes it. Releases and controllers are compared with the profile's target
(a controller is own when its Helm annotations name the target's namespace and release), not with the probe's
`OwnRelease` mark, so a lookup made before any name is typed (§ 7), or a scan taken for other names, stays valid.

`detect` and `prerequisites`, which judge a scan for its own target, share the own/foreign tests on `cluster.Finding`
(`IsOwnController`, `IsForeignController`) instead of two copies.

### 2. Only a verified refusal blocks

Following a refusal on the owning release uninstalls the operator, so each `Refusal` carries `Verified`. It is true
only when the scan shows that the target does not run the controller, and only two observations show that:

- every controller seen carries annotations naming a release other than the target;
- the dependency's CRD is not served (probe `notFound`), so nothing runs it.

An unannotated controller is no such evidence (template path, GitOps), and one seen beside another release's
annotated controller keeps the refusal unverified: it may be the target's own. Not seeing a controller is no evidence either:
the lookup matches a label selector and, for Mongo, an image suffix, so a `nameOverride` or a mirrored image hides an
own controller, as `detect` already assumes. Everything else is unverified: no scan, an unreachable one, the
dependency's probe `denied`/`failed`, only unannotated controllers, a served CRD with no controller seen.

A verified refusal disables the `bundled` card, and a user's or loaded `bundled` becomes the blocking error
`cluster-wide-owner`. An unverified one pre-selects `cluster` but leaves `bundled` selectable; keeping it gives the
warning `cluster-wide-owner-unverified`. Warnings never block `generate`. The hand answer therefore cannot block a
`bundled` the user keeps: without a cluster nothing shows who owns the operator. This is a deliberate limit on
"answering by hand produces the same state".

### 3. The effective mode of an unset choice

`infra.<dep>.mode` has no default and an unanswered one writes no key, yet the chart may still install the operator.
The rules judge the effective mode (`ownership.EffectiveMode`, returning a mode and its origin), in this order:

1. the stored mode when its `source` is empty (the user's or loaded), or `detected`/`refused` while no owner switch
   is loaded `true`;
2. `bundled` when the *loaded file* sets an owner switch to `true`. Owner switches are computed from the bundle, with
   no new field: the paths `bundled` writes `const true` and `cluster` writes `const false` (`cert-manager.enabled`,
   `certManagerResources.enabled`, `decentralizedIam.vcAuthentication.postgres-operator.enabled`,
   `mongo-operator.enabled`, `opentelemetry-operator.enabled`). Such a choice is never switched: pre-selecting
   `cluster` would write the switch `false` and uninstall the operator from its owner on the next upgrade. It also
   outranks a stored `detected`/`refused` choice, which was never the user's; `ownership.Settle` drops that choice
   before `generate`, `POST /api/render` and `POST /api/ownership` render or check anything;
3. for an unset mode, the bundle field `chartDefault: {mode, switch}`: `mode` unless the chart values set `switch` to
   `false`. Only `postgres` has it, because `postgres-operator.enabled` defaults to `true` in the decentralized-iam
   subchart; the other three operators are off by default. The field renders nothing. Under an unverified refusal a
   chart-default `bundled` is kept like a loaded one (`ActionKeep`, the unverified warning) when a values file is
   loaded, so an existing release is reopened. When the scan holds the target's own release, every dependency under an
   unverified refusal is kept: that release may run the operators, and pre-selecting `cluster` would uninstall them.
   Only a new configuration gets `cluster` pre-selected there.

### 4. Values are read as the chart receives them

`render.Tree` holds only the leaves of answered foundations, and a pinned leaf carries the rendered value, not the
loaded one. A loaded key no answered foundation writes is missing from it. `check.chartValues` already read values
correctly (rendered leaf unless pinned, else the loaded file, else the chart default); it moves to
`internal/render` as `render.Values` (`NewValues`, `Rendered`, `Loaded`, `Bool`), so `check` and `ownership` share it
without a cycle. `EffectiveMode` and `PostgresCluster` take a `render.Values`, never a bare tree.
A loaded bool is read as Helm's YAML 1.1 reader takes it: an untagged plain `off`/`no`/`n` or `on`/`yes`/`y` counts
in go-yaml v2's casings (lower, capitalised, upper), a quoted or mixed-case one stays a string. The releases probe reads Helm's stored JSON, where that conversion has already happened,
so both sides of the `postgres` test agree.

### 5. The `refused` source

A refusal selects `cluster` with the new non-user source `refused` (`profile.SourceRefused`, the same rules as
`detected`: it requires a mode, any user edit drops it). A `refused` choice whose refusal has gone is cleared. The
profile gains the user's answer `target.sharedCluster` (`omitempty`) and stays `format: 1`. Refusals, collisions and
the scan are computed and never stored, as in ADR 0038.

### 6. The OpenTelemetry operator is the fourth dependency

The chart's `opentelemetry-operator` subchart (default off) installs the `opentelemetry.io` CRDs, release-named
ClusterRoles and the cluster-wide mutating webhook. Stage 4 gains `otelOperator` (modes `bundled` and `cluster`,
gated by `obs.tracing`); `otlp` stays the Collector. Its probe gains the controller lookup the database operators
already have. cert-manager needs no chart change: `certManager`'s `bundled` is the only mode that sets
`certManagerResources.enabled`, so refusing it also covers the fixed-name ClusterIssuers.

### 7. Free names are free cluster-wide

- **Release names.** Helm scopes them per namespace, but the subcharts name cluster-scoped objects after the release:
  `<release>-vc-operator-metrics-auth-role` in every connector, and with observability or operators enabled
  `<release>-grafana-clusterrole`, `<release>-kube-state-metrics`, `<release>-prometheus-server`,
  `<release>-opentelemetry-operator-*`, the `<release>-postgres-operator-pod` PriorityClass and the cert-manager roles
  and webhooks. A name is free when no connector or Trust Anchor release uses it in any namespace.
- **Namespaces.** Two releases of one chart share fixed-name namespaced objects (every connector renders the
  ConfigMap `ca-certs-script`, by default also `dsconfig`, `identityhub*`, `rainbow`, `status-list-server*`). A
  release of the other chart takes the namespace only when both render the Zalando CR `postgres`: a Trust Anchor
  through `managedPostgres.enabled`, a connector through `decentralizedIam.vcAuthentication.managedPostgres.enabled`,
  both default `true`. The repo's `consent-authority` connector lives beside the Trust Anchor only because
  `k3s/consent-trust-anchor.yaml` turns it off. Both sides are read from values: the target through
  `ownership.PostgresCluster` (`render.Values`), an existing release through the `releases` probe (§ 9). The
  `mongodb-admin-password` overlap needs `managedMongo` in both (default off) and is out of scope.
- **Suggestion.** `FreeTarget` keeps a free value, else tries `<value>-2`, `<value>-3`, … up to a bound, truncated to
  the DNS limits (63 for a namespace, 53 for a release name) before the suffix. An empty field is seeded with the role
  id, or with the chart name for no role or `custom`; both are valid DNS-1035 labels. It never rewrites the target.
- **Lookup without names.** Stage 1's *Look for connectors in this cluster* needs only a context: it scans with
  release and namespace both empty (one without the other stays a 400). Only its `releases` probe is used, so a
  cluster that holds `provider` proposes `provider-2` before anything is typed. Stage 4 never takes suggestions from it,
  because detection reads the scan-time `OwnRelease` mark, which a lookup without names never sets. A render (Stage 4's
  findings, Review, `generate`'s blocking) does read it when the current target has no scan of its own: refusals and
  collisions are judged against the target itself (§ 1), so a collision shown on Stage 1 also blocks on Review.

### 8. Collisions

`Collisions(scan, target, postgresCluster)` returns each existing release that collides with the target, as the
Stage 1 error `release-collision`:

| Kind | When | Fix offered |
|---|---|---|
| `otherNamespace` | the target's release name is used in another namespace | free suggestion |
| `namespaceTaken` | another release of the target's chart is in the target namespace, or one of the other chart while both render the CR `postgres` | free suggestion |
| `otherChart` | the target's namespace and name, but the other chart | free suggestion |
| `sameRelease` | the target's namespace, name and chart | *Reconfigure the existing release* or the free suggestion |
| `uninstalled` | the target's namespace and name, held by a release uninstalled with its history kept | free suggestion, or purging the history |

An uninstalled release's objects are gone, so it never refuses a dependency or takes a namespace, but Helm still
holds its name in its namespace: `helm install` refuses to reuse it and `helm upgrade --install` finds no deployed
release. `FreeTarget` therefore skips that name in that namespace too.

`sameRelease` is either the release being reopened or a second participant typed with the same names, so it stays
an error until the user confirms reconfiguring. The confirmation is session state (`AppState.reconfigure`, keyed by
namespace/release, dropped with the scan) and is passed to `POST /api/render` next to the scan. The CLI never scans,
so it never sees the rule.

### 9. Amendments to ADR 0038

- **§ 5.** The `releases` probe reads one value beyond the metadata: whether the release renders the CR `postgres`
  (`Finding.PostgresCluster`). `releaseMeta` declares it as nested typed structs under `config`, one branch per path of
  `cluster.PostgresClusterKeys`, so `json.Decoder` still skips every other value without building it. The leaf is an
  `optionalBool` whose `UnmarshalJSON` never fails: a bool sets it, `null` or any other type leaves it unset (the chart
  default `true`), so an odd user value never turns into a probe failure. `config` is never decoded into a generic
  map, which would pull every user-supplied value, passwords included, into memory. A test keeps the accessors in sync
  with the key table.
- **§ 3.** A controller finding carries the annotations it saw (`Finding.ReleaseName`, `Finding.ReleaseNamespace`,
  names only, empty when unannotated), so § 2 can tell another release's controller from an unannotated one. The
  `releases` probe marks the target's own release `OwnRelease`, as it does for controllers.

## Consequences

- On the Helm path (`deploy.sh`) a `provider` target sees `operators` as another release and controllers annotated
  `operators/operators`: verified refusals, and a kept `bundled` is the error. Reopening `operators` sees its own
  controllers and keeps `bundled`.
- On the template path (`pom.xml`) every controller is unannotated: `provider` gets `cluster` pre-selected with
  unverified refusals. Reopening `operators` is never blocked or switched, because `k3s/operators.yaml` sets the owner
  switches to `true` (§ 3); each dependency gets the unverified warning. The same holds with no cluster, when the
  file is opened as *File only* and the box is ticked.
- A user who keeps `bundled` against an unverified refusal can still generate; the warning says to keep it only if
  this release installed the operator.
- After a switch to `cluster` with no operator running, US-4.4's *Install first* card applies.
- The release probe's decoded struct grows by one boolean per chart; nothing else from `config` is read.

## Alternatives

- **Refuse on any controller seen.** Blocks the owner on the template and GitOps paths, and following the refusal
  uninstalls the operator for every participant.
- **Read the release manifest to find who owns a controller.** Pulls every rendered object, Secrets included, into
  memory, against ADR 0038 § 5.
- **Decode `config` into a generic map.** Same objection; typed structs read exactly one value.
- **Store the refusal or the scan in the profile.** It would go stale with the cluster; recomputing cannot drift.
- **Treat release names as per-namespace.** The release-named cluster-scoped objects of § 7 collide anyway.
- **Rewrite the target to the free suggestion.** The user may mean to reconfigure; the suggestion is offered, never
  applied.

## Out of scope

Public-host clashes between participants sharing a `domain.base` (the scan reads no Ingresses), reading release
manifests or any value but the `postgres` switch, the `mongodb-admin-password` overlap, dependencies of the Trust
Anchor bundle (`model/1.3.6` has no `infrastructure:`), and any write to the cluster.
