# 0053 - Find connector and Trust Anchor installations by Helm release Secrets and by object labels, aliased charts included

**Status:** Accepted
**Date:** 2026-12-23
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md) ("An operator is cluster-wide")
**Supersedes in part:** [ADR 0041](0041-config-tool-cluster-wide-ownership.md) (detection by Helm release Secrets
only), [ADR 0038](0038-config-tool-cluster-scan.md) (§ 5 and the `releases` probe row)

## Context

US-4.7 (#222) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md). The `releases` probe of
[ADR 0038](0038-config-tool-cluster-scan.md) read only Helm release Secrets whose top-level chart is
`data-space-connector` or `trust-anchor`. [ADR 0041](0041-config-tool-cluster-wide-ownership.md) builds on it: a
release found there refuses `bundled` for a cluster-wide operator, takes names and namespaces, and collides on Stage 1.
Three common ways to install a participant leave no such Secret:

- **GitOps.** Argo CD renders the chart with `helm template` and applies the objects, so no release Secret exists. On
  `sm-dev` the connectors are deployed that way, and the lookup reported the cluster free while it was not.
- **The repo's own default deploy path** ([ADR 0007](0007-test-both-deployment-paths.md)): `pom.xml` renders with
  `helm template` and applies the manifests with the k3s-maven-plugin.
- **Aliasing.** A wrapper chart lists `data-space-connector` as a dependency under an alias. The release Secret names
  the wrapper, and `dsc.chart` writes `helm.sh/chart: <alias>-<version>` on the connector's own objects, because a
  subchart's `.Chart.Name` is its alias.

In each case `ownership` saw no other participant, so it let a second release bundle cert-manager or an operator that
another participant already owns.

## Decision

### 1. One probe, two sources

The probe id stays `releases` (`model.ProbeReleases`), so `model.DetectProbes`, bundle `detect:` entries,
`ownership.releases()` and `names.go` keep reading one probe. It runs two sources:

- **helm**: the release Secrets, as before (§ 2 adds aliasing).
- **labels**: metadata-only lists of Deployments and ConfigMaps in all namespaces, selector
  `helm.sh/chart,app.kubernetes.io/instance` (existence), paged (`ScanOptions.MetadataPageSize`, kubectl's 500). They go
  through `k8s.io/client-go/metadata` (`PartialObjectMetadataList`), so the scan never downloads ConfigMap data or a pod
  spec, and no value leaves the cluster (ADR 0038 § 5). `Clients.Metadata` is built from the same `readOnly(cfg)`
  config as the other clients, so the GET-only transport guards it too.

Findings are merged by **`(namespace, release name, bundle chart)`**, the only merge key. A helm finding absorbs the
labels finding of the same key and keeps its own state, revision and `PostgresCluster`. One installation with evidence
for both bundle charts stays two findings. `Finding.Sources` (`json:"sources,omitempty"`, sorted) says how each was
found: `helm` (`cluster.SourceHelm`), `labels` (`cluster.SourceLabels`) or both, which is the normal case for a Helm
install. A release uninstalled with `--keep-history` whose objects still carry labels stays one finding with state
`uninstalled`, because Helm still holds its name.

### 2. Aliased charts in a release Secret

The release decoder reads `chart.metadata.dependencies[]` (`name`, `alias`, `version`) and
`chart.lock.dependencies[]` (resolved `name`, `version`); Helm does not serialize `chart.dependencies`. A bundle chart
at the top level is the only match. Otherwise each bundle chart among the wrapper's **direct** dependencies yields one
finding of that chart: the version comes from `Chart.lock`, else from an exact version constraint, else stays empty.
The postgres switch is read below each declaration's values key (alias, else name), and any declaration that renders
the CR `postgres` makes it true. A dependency disabled by its `condition` still counts, the conservative reading.
Deeper wrapping is left to the labels source.

### 3. What the labels of one installation show

Objects are grouped by `(namespace, app.kubernetes.io/instance)`. `parseChartLabel` splits `helm.sh/chart` at the last
`-` that begins a valid semver, restoring the `+` that `dsc.chart` writes as `_`. A group is evidence for a bundle chart
by these rules:

1. **Chart label.** An object's chart name is a bundle chart. Every object of the connector's own templates that uses
   `dsc.labels` qualifies.
2. **Connector fingerprint.** The chart name is not a bundle chart (an alias) and the object is in
   `connectorFingerprints` (`internal/cluster/probe_labels.go`), the objects that `data-space-connector`'s own templates
   render with `dsc.labels`:

   | Kind | Name | Rendered by default |
   |---|---|---|
   | ConfigMap | suffix `-realm` (`realm.yaml`, `<keycloak.realm.name>-realm`) | yes (`keycloak.enabled`, `keycloak.realm.import`) |
   | Deployment | `status-list-server`, `status-list-redis`, `rainbow`, `dsconfig` | no |
   | ConfigMap | `dsconfig` | no |

   A suffix is weak, so the realm entry also needs `app.kubernetes.io/name` equal to the chart label's name (`dsc.name`
   honours `nameOverride`). The literal names are specific to this chart and need no such check. The IdentityHub
   templates do not use `dsc.labels` and are not in the table. `fingerprint_test.go` checks every entry against
   `charts/data-space-connector/templates/*.yaml`, so the table cannot drift from the chart.
3. **Trust Anchor by composition.** `charts/trust-anchor/templates/` renders no Deployment and no ConfigMap, so nothing
   listed ever carries `helm.sh/chart: trust-anchor-<v>`. A group counts as a Trust Anchor when it holds a
   `trusted-issuers-list` Deployment, has no connector evidence from rules 1 and 2, and holds no object of a
   connector-only subchart (`connectorSubcharts`: `vcverifier`, `credentials-config-service`, `odrl-pap`, `apisix`,
   `vc-authentication`, `odrl-authorization`, `keycloak`, `contract-management`, `tm-forum-api`,
   `scorpio-broker-aaio`, `fdsc-edc`). The connector ships a TIL too, through `decentralizedIam.vcAuthentication`, but
   always next to `vcverifier`. A standalone `trusted-issuers-list` release is therefore reported as a Trust Anchor,
   which errs on the conservative side.

A subchart object is never evidence on its own; it only vetoes rule 3. When one key shows several versions, the highest
semver wins.

### 4. Label-only findings

`Name` is the instance label, `Namespace` the object namespace, `Detail` the bundle chart, and `Version` the chart
version from the evidence's label (empty for a Trust Anchor by composition, since the TIL's version is not the Trust
Anchor's). `State` and `Revision` are empty. `PostgresCluster` is `true`: unknown without the values, the same
conservative value `postgresCluster` uses. `OwnRelease` is set from namespace and instance, as for helm findings.

### 5. Per-source denial

Each of the three lists (`secrets`, `deployments.apps`, `configmaps`) runs even when another is refused. A 403 becomes
a `Denied` part of the probe (`SecretsResource`, `DeploymentsResource`, `ConfigMapsResource`); the probe is `denied`
only when all three are. Any other error, a corrupt payload or a timeout, fails the whole probe: silently
under-reporting installations is the bug this ADR fixes, so a half result must not pass as complete.

### 6. Collisions with an installation applied without Helm

`ownership.Release` carries `Sources` and `HelmUnread` (the probe's `Denied` holds `secrets`). A new kind joins the
collision table of ADR 0041 § 8:

| Kind | When | Fix offered |
|---|---|---|
| `unmanaged` | the target's namespace, name and chart, found by labels only while the release Secrets were read | *Reconfigure the existing release* or the free suggestion |

It is typically the user's own GitOps connector whose values are being regenerated, so it is confirmable like
`sameRelease` (`Collision.Reconfigurable`). The message says that a plain `helm install` over its objects fails unless
they are adopted first. A labels-only finding while the Secrets could not be read may be a Helm release, so it collides
as `sameRelease` with `HelmUnread` set, and the UI says *found by labels (Helm releases could not be read)* instead of
*applied without Helm*. A release counts as live when it is not uninstalled or its labels were found; only live
releases refuse a dependency, take a namespace or appear among the other releases.

### 7. Stage 1

The lookup lists each release with how it was found. When nothing is found, the hint names the blind spot below. When
some lists were denied, the hint names them in plain words (Helm release Secrets, Deployments, ConfigMaps) and asks for
*Another connector or Trust Anchor already runs in this cluster* only when nothing was found.

### Known blind spots

The first is pinned by a test row in `internal/cluster/probe_labels_test.go`, so a later fix flips it on purpose. The
others follow from the rules above; the test consolidation of US-4.7 pins them as well.

- An aliased connector applied without Helm, with Keycloak off or `keycloak.realm.import: false` and none of the
  off-by-default fingerprint components on, renders no fingerprint.
- An aliased connector with `nameOverride` whose only fingerprint is the realm ConfigMap.
- A Trust Anchor with `trusted-issuers-list.enabled: false`.
- A connector wrapped more than one level deep and installed with Helm: the decoder reads direct dependencies only,
  and the labels source has the limits above.
- Releases stored with `HELM_DRIVER=configmap` or `sql` (unchanged from ADR 0038), unless their labels are found.

## Consequences

- An Argo CD or `helm template` connector, aliased or not, now refuses `bundled` for the operators it owns, takes its
  names and namespace, and collides on Stage 1.
- A Helm install shows `sources: [helm, labels]`; a GitOps one `[labels]`. The UI marks the latter.
- The scan needs `list` on `configmaps` in addition to `deployments` (already in the minimal role) and the optional
  `secrets`. The ConfigMap list is metadata-only, so it reads no data.
- With only the minimal role (no `secrets`), connectors are still found by labels, without state, revision or the
  postgres switch.
- A label-only Trust Anchor or connector always counts as rendering the CR `postgres`, so it may take a namespace a
  values read would have left free.
- The `releases` probe sends three paged lists instead of one.

## Alternatives

- **A separate probe id for labels.** It would split `ownership`'s single input and every `detect:` reader.
- **Typed lists of Deployments and ConfigMaps.** They pull ConfigMap data and pod specs, values included, against
  ADR 0038 § 5.
- **Keying on chart labels alone.** It misses every aliased connector, whose labels name the alias.
- **Listing the `postgresql` CR for the Trust Anchor.** The CR `postgres` carries no labels, so it names no instance.
- **An unconfirmable `unmanaged` collision.** It would block GitOps users who regenerate their own values.

## Out of scope

Argo CD `Application` objects, Flux `HelmRelease` objects, owner references, and any write to the cluster.
