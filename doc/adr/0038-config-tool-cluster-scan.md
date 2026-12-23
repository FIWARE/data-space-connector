# 0038 - Scan the cluster read-only, map findings to modes as bundle data, and mark detected pre-selections

**Status:** Accepted
**Date:** 2026-11-30
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md)
**Superseded in part by:** [ADR 0053](0053-config-tool-installation-detection.md) (the `releases` probe also reads
object labels and aliased charts)

## Context

US-4.3 (#133) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md) asks the tool to look at the cluster of the kube
context chosen on Stage 1 and report cert-manager and its issuers, the Postgres and MongoDB operators, IngressClasses,
StorageClasses, the OTel CRDs and existing connector releases. A finding pre-selects a mode of a Stage 4 dependency
([ADR 0036](0036-config-tool-infrastructure-modes.md), [ADR 0037](0037-config-tool-databases.md)). Every pre-selection
stays editable, the scan is read-only and the screen says so. Without a kubeconfig, every mode is offered and nothing is
pre-selected.

Today `internal/cluster` only reads kubeconfig files and returns context names. `client-go` v0.37.2 is in `go.mod`, but
`k8s.io/apiextensions-apiserver` is not. `profile.InfraChoice{Mode, Answers}` does not record who chose a mode,
while features already do (`FeatureSource`, [ADR 0025](0025-config-tool-profile.md) §7,
[ADR 0028](0028-config-tool-deliberate-choices.md)).

## Decision

### 1. Probes are code, the mapping to modes is data

`internal/cluster` has one probe per finding kind: `certManager`, `postgresOperator`, `mongoOperator`, `ingressClasses`,
`storageClasses`, `otel` and `releases`. The upstream signatures (API group, resource, Deployment labels) are named
constants there. They describe upstream software, not a chart version. The probe vocabulary is a closed list in
`internal/model` (`model.DetectProbes`): each probe id, whether it can feed a mode, and the attributes it can feed into
an answer (`certManager: [clusterIssuer]`). `cluster` imports it, so `model` validates bundles without importing
`client-go`.

### 2. `detect:` on a bundle dependency

```yaml
detect: {probe: certManager, mode: cluster, ownRelease: bundled, answers: {issuer: clusterIssuer}}
```

`mode` is pre-selected when another release, or no release, runs the controller. `ownRelease` is pre-selected when the
target release runs it (decision 3). Model validation refuses an unknown probe, a detect-only probe, a `mode` or
`ownRelease` the dependency does not offer, an answer key that is not a question of `mode` or that is read-only, and an
attribute the probe does not offer.

| Dependency | probe | mode | ownRelease | answers |
|---|---|---|---|---|
| `certManager` | `certManager` | `cluster` | `bundled` | `issuer: clusterIssuer` |
| `postgres` | `postgresOperator` | `cluster` | `bundled` | none |
| `mongo` | `mongoOperator` | `cluster` | `bundled` | none |

An attribute fills its answer only when the scan found exactly one value. With several ClusterIssuers, `issuer` stays
open and the names are offered as suggestions, as in the mockup's `ClusterIssuer [ … ▾ ]`. The trust-anchor bundle
(`model/1.3.6`) has no `detect:`.

### 3. When a probe is found, and who owns it

A probe is `found` when its API group and resource are served (discovery). The operator Deployment, listed cluster-wide
by label, adds its namespace and version when it is visible. The version is the Deployment's `app.kubernetes.io/version`
label where the chart sets one, otherwise the tag of its first container image. A served CRD without a visible
Deployment is still `found`, with "controller not seen", because a denied Deployment list must not hide the CRD.

**Ownership.** Each controller finding records the Deployment's `meta.helm.sh/release-name` and
`meta.helm.sh/release-namespace` annotations. Helm sets them on every object it installs, and subchart objects carry
the parent release. The scan takes the target's release and namespace (`target.release`/`target.namespace`). A finding
whose annotations match them is `OwnRelease`.

**Pre-selection follows the controller, not the CRD:**

- a controller of the target release is seen → `ownRelease` (`bundled`), no answers filled. Otherwise reopening a
  release that bundles cert-manager or an operator would pre-select `cluster`, render `<dep>.enabled: false`, and the
  next `helm upgrade` would delete the operator (for cert-manager also its CRDs and issuers) from under the release;
- only controllers of other releases, or unmanaged ones, are seen → `mode` (`cluster`);
- the CRD is served but no controller is seen (a denied list, or CRDs left behind by an uninstall) → ownership is
  unknown, nothing is pre-selected, and the finding line says why.

### 4. Read-only by construction, and checked

- The scan's `rest.Config` gets `cfg.Wrap(readOnlyTransport)`. `Wrap` chains onto any wrapper the config already
  carries and is applied last, so it is the outermost wrapper of the `WrapTransport` chain: every request passes it
  before any earlier-configured wrapper and the transport. client-go's own wrappers (auth, user agent, impersonation,
  an AuthProvider's `Wrap`) sit outside it, farther from the wire, which the guarantee does not need. It refuses every
  method except `GET` and `HEAD`, so a write cannot leave the process even through a future bug.
- The guard has to be an `http.RoundTripper`, so its file, `internal/cluster/readonly.go`, is the one core file that
  `internal/layering_test.go` lets import `net/http` (that import path only, that file only). The core still serves no
  HTTP.
- Probes only call `List` and discovery. No watch, no `Create`/`Update`/`Patch`/`Delete`/`Apply`.
- Three tests check it: the fake clientsets record actions and every verb must be `get` or `list`; an end-to-end test
  against an `httptest` API server checks that every request method is `GET`; a static AST test refuses those method
  names in the package's non-test files.
- Discovery runs in memory (`discovery.NewDiscoveryClientForConfig`), never through the on-disk cache, so the scan
  writes no file. Exec credential plugins of the kubeconfig still run, because authentication needs them.

### 5. No secret leaves the scan

- **Release Secrets.** The probe lists Secrets with the label selector `owner=helm`, so the server filters, in pages
  (`ListOptions.Limit` = a named page size, following `Continue`), so a big cluster never holds every revision's
  payload at once. Each payload is decoded in memory as Helm does (base64, then gzip when the gzip magic bytes are
  present), through a gzip reader capped by a named constant, into a struct that declares only the release name,
  namespace, revision, status and `chart.metadata.{name,version}`. Per `(namespace, name)` only the metadata of the
  highest `version` is kept. The raw payload and the decoded values are dropped with the page: never kept, returned
  or logged.
- **Cost of reading releases.** A cluster-wide `list secrets` returns every Helm release's full payload, rendered values
  included, and every other Secret the role can see; RBAC cannot narrow a list by label. The minimal `ClusterRole`
  (below) therefore leaves `secrets` out, so `releases` reports `denied` while every other probe works. An optional
  second role adds `list secrets` with that cost spelled out. Releases stored with `HELM_DRIVER=configmap` or `sql`
  are not seen either way, and the finding line says so. (Since [ADR 0053](0053-config-tool-installation-detection.md)
  the probe also reads object labels, so with the minimal role plus `list configmaps` it lists `secrets` as a denied
  part and still finds installations.)
- **Releases reported:** only charts the tool has bundles for (`model.Charts`): `data-space-connector` and
  `trust-anchor`.
- **Errors** are categories: `unreachable`, `unauthorized`, `forbidden`, `timeout`, `failed`, each with a fixed message
  naming the verb and resource (`list deployments.apps in all namespaces was forbidden`). Raw client-go error text is
  never returned, because it contains the server URL and, for a 403, the user name.
  A kubeconfig that cannot be read, or lacks the context, is one more category, `kubeconfig`, so the scan endpoint
  never returns the path or parser text either.
- **The result** holds names, namespaces, versions and booleans only.

### 6. Each probe fails on its own, and the deadlines bind

- `GET /version` first checks reachability under a short named timeout. Failure gives `Result{Reachable: false,
  Reason}`, and no probe runs.
- The probes then run concurrently under one overall named timeout. Each returns `{id, status:
  found|notFound|denied|failed, …}`. A denied or failed probe never fails the scan. A probe whose sub-list is denied,
  such as cert-manager's `Issuer`s, reports what it saw plus the denied part.
- Discovery calls (`ServerVersion`, `ServerResourcesForGroupVersion`) take no context, so cancelling cannot stop them.
  `Scan` therefore never waits on a call past its deadline: the reachability call and each probe run in their own
  goroutine, and `Scan` selects on their result or the deadline. At the deadline it reports every unfinished probe as
  `failed`/`timeout` (an unanswered reachability call gives `Reachable: false`, `timeout`). A late result is dropped
  and never reaches `OnProbe`, so no `scanProbe` event follows `scanDone`. `rest.Config.Timeout` bounds the abandoned
  goroutine.
- The core reports each finished probe through an `OnProbe` callback; the server publishes it on the WebSocket. The
  core knows nothing of HTTP.

### 7. Who decided a mode: `source: detected`

`InfraChoice.Source` is persisted as `source: detected`, still `format: 1`. An absent source means the user chose it or
it was loaded. `detected` is the only valid value and requires a mode. Any user edit of the dependency (mode or answer)
drops it.

Core `internal/detect.Suggest(bundle, result)` decides, per dependency, one `Action`:

- `set` (probe `found` with a controller seen): the mode and the answers to fill;
- `clear` (probe `notFound`): a `detected` choice is reset;
- `keep` (probe `denied` or `failed`, a served CRD without a controller seen, or an unreachable scan): no change, so a
  flaky or partly denied re-scan never drops a pre-selection.

The UI reducer `applyDetection` is the only place that merges a suggestion, and there is no Go `detect.Apply`: no other
production path applies detection, and the decisions live once, in `Suggest`. The reducer touches only a dependency that
has no mode or whose source is `detected`, never a user's or a loaded choice.

- `set` writes the mode and `source: detected` and *replaces* the `detect.answers` keys: it sets those the suggestion
  carries and removes the others. A re-scan that finds two ClusterIssuers where the last found one removes the stale
  `issuer`; an own-release `set` (`bundled`, no answers) removes it too. Answers outside `detect.answers` stay.
- A **reset** (`clear` and the resets below) removes the mode, the `source` and the `detect.answers` keys, and deletes
  the entry when no answer is left. It never leaves a `source` without a mode, which profile validation refuses.
- **Hidden dependencies.** A dependency Stage 4 hides (its `features:` gate is off, such as `mongo` without
  `market.local`) never gets a `set`, and a `detected` choice on it is reset, also when a feature change hides it.
  Render is not feature-gated until US-5.3, so a hidden `mongo` would otherwise render `mongo-operator.enabled` and
  `managedMongo.enabled` that the user never saw. A user's or loaded choice on it is untouched. Each Stage 4 visit
  re-applies the stored scan, so turning the feature on later pre-selects without a new scan. Since [ADR 0044](0044-config-tool-feature-configuration.md)
  a role's render drops a hidden dependency's targets too; the reset still covers profiles without a role.
- **Another cluster.** A change of the kubeconfig or the context on Target, or a switch to a `file` target, resets every
  `detected` choice in the same reducer step that clears the session's scan. A release or namespace change on the same
  context keeps them until the re-scan replaces them. So every `detected` choice comes from the current context, and
  `keep` on an unreachable scan only keeps choices from that context.
- **Another bundle.** The scan is keyed on chart and version as well, and a change of either clears it. The reducer
  skips a suggestion for a dependency the loaded chart does not declare.

### 8. Degraded paths never block

A `file` target and a cluster target without a context do not scan. An unreadable kubeconfig, an unreachable context
or a scan timeout shows the reason on Stage 4, offers every mode and pre-selects nothing new; choices that an earlier
scan of the same context pre-selected stay, and the message says so. None of these is an open question, a finding or an
error that blocks `generate`.

### 9. Detect-only findings

IngressClasses (with the default one and its controller), StorageClasses (with the default one and its provisioner), the
OTel CRDs and the releases feed no Stage 4 dependency yet. Stage 4's summary reports them; US-4.4, US-4.6 and
US-8.6/8.8 consume them later through the same `Result`.

### 10. API

`GET /api/cluster/scan?kubeconfig=&context=&release=&namespace=&chart=&version=&id=` returns `{reachable, reason,
reasonText, context, probes[], suggestions{}}`, where `reasonText` is the fixed message of the `reason` category
(decision 5), never raw client-go text. `id` is a client nonce echoed by the WebSocket events `scanProbe` (`{id, probe,
status}`, per finished probe) and `scanDone` (`{id}`). Bad parameters give 400, an unknown chart or version 404. An
unreadable kubeconfig or an unreachable cluster gives 200 with `reachable: false`: a normal outcome, not an API failure.
The server reaches the cluster through a swappable `Server.clusterClients` factory, as `Server.outbound` does for HTTP
([ADR 0032](0032-config-tool-data-space-parameters.md)), so server tests use the client-go fakes and never a cluster.

### Probes

Discovery and `/version` are non-resource `GET`s, allowed to every authenticated user by the default `system:discovery`
and `system:public-info-viewer` ClusterRoles. Every other call is a `list` in all namespaces (namespaced resources) or
at cluster scope.

| Probe | API calls | Signature constants | Attributes | RBAC |
|---|---|---|---|---|
| `certManager` | discovery `GET /apis/cert-manager.io/v1`; `list deployments.apps/v1`, all namespaces, by label; `list clusterissuers.cert-manager.io/v1`, cluster; `list issuers.cert-manager.io/v1`, all namespaces | group `cert-manager.io`, resources `clusterissuers`, `issuers`; labels `app.kubernetes.io/name=cert-manager`, `app.kubernetes.io/component=controller` | `clusterIssuer` (names); Issuers reported as `namespace/name` | `list` on `deployments`, `clusterissuers`, `issuers` |
| `postgresOperator` | discovery `GET /apis/acid.zalan.do/v1`; `list deployments.apps/v1`, all namespaces, by label | group `acid.zalan.do`, resource `postgresqls`; label `app.kubernetes.io/name=postgres-operator` | none | `list` on `deployments` |
| `mongoOperator` | discovery `GET /apis/mongodbcommunity.mongodb.com/v1`; `list deployments.apps/v1`, all namespaces, by label | group `mongodbcommunity.mongodb.com`, resource `mongodbcommunity`; label `owner=mongodb`, image repository ending in `/mongodb-kubernetes-operator` | none | `list` on `deployments` |
| `ingressClasses` | `list ingressclasses.networking.k8s.io/v1`, cluster | annotation `ingressclass.kubernetes.io/is-default-class` | names, default, `spec.controller` | `list` on `ingressclasses` |
| `storageClasses` | `list storageclasses.storage.k8s.io/v1`, cluster | annotations `storageclass.kubernetes.io/is-default-class` and the beta `storageclass.beta.kubernetes.io/is-default-class` | names, default, `provisioner` | `list` on `storageclasses` |
| `otel` | discovery `GET /apis/opentelemetry.io/v1beta1` and `/apis/opentelemetry.io/v1alpha1` | group `opentelemetry.io`, resources `opentelemetrycollectors` (v1beta1), `instrumentations`, `opampbridges`, `targetallocators` (v1alpha1) | served resources | none |
| `releases` | `list secrets/v1`, all namespaces, `labelSelector=owner=helm`, paged; metadata-only `list deployments.apps/v1` and `list configmaps/v1`, all namespaces, `labelSelector=helm.sh/chart,app.kubernetes.io/instance`, paged ([ADR 0053](0053-config-tool-installation-detection.md)) | label `owner=helm`, type `helm.sh/release.v1`, key `data.release`, top-level chart or a direct dependency `data-space-connector`, `trust-anchor`; labels `helm.sh/chart`, `app.kubernetes.io/{instance,name}`, the connector fingerprint table and the Trust Anchor composition rule | name, namespace, chart, chart version, status, revision, sources | `list` on `deployments`, `configmaps`; `list` on `secrets` (optional role) |

**Upstream signatures, verified** with `helm template` of the versions the umbrella `Chart.yaml` pins:

- **cert-manager `v1.21.3`:** three Deployments (`<release>-cert-manager`, `-cainjector`, `-webhook`), each with
  `app.kubernetes.io/{name,instance,component,version,managed-by}`, `app` and `helm.sh/chart`. The controller is
  `app.kubernetes.io/name=cert-manager`, `app.kubernetes.io/component=controller`, `app.kubernetes.io/version=v1.21.3`.
  CRDs in `cert-manager.io/v1`: `certificates`, `certificaterequests`, `issuers` (namespaced), `clusterissuers`
  (cluster).
- **Zalando `postgres-operator` 1.15.1** (`decentralized-iam` 2.1.30 → `vc-authentication`): Deployment
  `<release>-postgres-operator` with `app.kubernetes.io/{name=postgres-operator,instance,managed-by}` and
  `helm.sh/chart`; no version label, the image is `ghcr.io/zalando/postgres-operator:v1.15.1`. The chart ships the
  `postgresqls.acid.zalan.do` CRD in `crds/`, and the operator registers it itself (`enable_crd_registration: true`).
- **MongoDB `community-operator` 0.13.0:** Deployment named by `operator.name` (default
  `mongodb-kubernetes-operator`), labelled only `owner: mongodb`, pod label `name: <operator.name>`, image
  `quay.io/mongodb/mongodb-kubernetes-operator:0.13.0`. The name is configurable, so the signature is the label plus
  the image repository. CRD `mongodbcommunity.mongodbcommunity.mongodb.com`, `v1`.
- **`opentelemetry-operator` 0.128.0:** `opentelemetrycollectors` serves `v1alpha1` and `v1beta1`; `instrumentations`,
  `opampbridges`, `targetallocators` and `clusterobservabilities` serve `v1alpha1`.

None of the rendered Deployments carries `meta.helm.sh/release-*`; Helm adds them on install and upgrade.

### Minimal read-only `ClusterRole`

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: dsc-config-scan
rules:
  - apiGroups: ["apps"]
    resources: ["deployments"]
    verbs: ["get", "list"]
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

Only `get` and `list` (the scan itself only lists), no `watch`, nothing on `secrets`. Bind it with a
`ClusterRoleBinding` to the user or group of the kube context. [ADR 0053](0053-config-tool-installation-detection.md)
adds `list` on `configmaps` (metadata-only) for the labels source of `releases`.

**Optional, for the `releases` probe:**

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: dsc-config-scan-releases
rules:
  - apiGroups: [""]
    resources: ["secrets"]
    verbs: ["list"]
```

This exposes **every Secret in every namespace** to the holder, and with it every Helm release's rendered values,
passwords included: RBAC cannot restrict a list to `owner=helm`. The tool decodes only the metadata named in decision 5,
but the permission is the holder's, not the tool's. Releases stored with `HELM_DRIVER=configmap` or `sql` are not seen
with or without this role.

## Consequences

- Stage 4 pre-selects the three dependencies from what the cluster runs, marks them as detected, and keeps a user's
  choice through any re-scan.
- The local k3s deployment (`pom.xml`) renders the `operators` release with `helm template` and applies the output, so
  its operators carry no Helm annotations and count as unmanaged. For a `provider` target the scan pre-selects `cluster`
  for all three, as `k3s/provider.yaml` sets (`cert-manager.enabled: false`,
  `decentralizedIam.vcAuthentication.postgres-operator.enabled: false`, `mongo-operator.enabled: false`).
- A release that itself was applied from `helm template` output looks unmanaged too, so its bundled operators
  pre-select `cluster`. The pre-selection is marked and editable, and the finding line names the controller's namespace.
- With the minimal role, `releases` is `denied`; the summary says which role would show them.
- The MongoDB Controllers for Kubernetes (`mongodb-kubernetes`), which also serves the `mongodbcommunity` CRD, is not
  recognized as a controller. Its CRD alone yields `keep`.
- The profile gains an optional `source` per infrastructure choice, still `format: 1`.

## Alternatives

- **The CRD API (`apiextensions.k8s.io`) for CRD presence.** It needs a module not in `go.mod` and `list
  customresourcedefinitions` RBAC; discovery needs neither and tells whether the resource is actually served.
- **Pre-selecting on the CRD alone.** CRDs outlive an uninstall, and a CRD says nothing about ownership: reopening a
  release that bundles an operator would pre-select `cluster` and the next upgrade would remove it.
- **Finding releases by the `helm.sh/chart` label of their objects.** No object of either chart is rendered in every
  configuration. [ADR 0053](0053-config-tool-installation-detection.md) adds it as a second source beside the Secrets,
  with its blind spots listed.
- **Helm SDK `action.List`.** It decodes whole releases, values and manifests included, into memory and the result.
- **Checking permissions first with `SelfSubjectAccessReview`/`SelfSubjectRulesReview`.** Both are `create` calls,
  which the read-only transport refuses; a `denied` probe says the same.
- **A Go `detect.Apply` beside the reducer.** No other production path applies detection; two merges would drift.
- **Watching the cluster.** A scan on Stage 4 entry plus "scan again" is enough and needs no `watch`.
- **client-go's on-disk discovery cache.** It writes under the user's home directory.
