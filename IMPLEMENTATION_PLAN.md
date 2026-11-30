# Implementation Plan: [E4 Infrastructure] US-4.3 — Detect what is in the cluster (read-only scan)

## Overview
Give `dsc-config` a read-only cluster scan for Stage 4. The scan uses the kube context chosen on Stage 1 and reports
cert-manager and its issuers, the Zalando and MongoDB operators, IngressClasses, StorageClasses, the OpenTelemetry CRDs
and existing connector and trust-anchor releases. A finding pre-selects a dependency's mode, as bundle data, and marks
it as pre-selected. Every pre-selection stays editable, and a user's change survives a re-scan. Without a reachable
cluster, every mode is offered, nothing is pre-selected, and the screen says why.

## Ground truth (verified on `config-tool` @ 9cf8efc)

- **`internal/cluster`** (`cluster.go`) only reads kubeconfig files and returns context names:
  - `readRegular` refuses non-regular files and files over `maxKubeconfigBytes` (8 MiB);
  - `fromPrecedence` merges only `Contexts` and `CurrentContext`, not clusters or users;
  - `Kubeconfig` carries no credentials or server URLs.

  `client-go`/`apimachinery` v0.37.2 are in `go.mod`. `k8s.io/apiextensions-apiserver` is **not**, so CRD presence goes
  through discovery (`ServerResourcesForGroupVersion`), not through the CRD API. The fakes
  (`k8s.io/client-go/kubernetes/fake`, `dynamic/fake`, `discovery/fake`) come with `client-go`.
- **WebSocket:** `internal/server/progress.go` has `Progress.Publish(Event{Type, Version, Payload})` and fans out to
  `/api/ws` (`api.go` `handleWebSocket`). `ui/src/api/client.ts` exports `connectProgress`, which no screen uses yet.
- **Routes:** `GET /api/cluster/contexts` (`handleContexts`) takes `?kubeconfig=`. The UI keeps the kubeconfig path in
  session state only (`ui/src/state/answers.ts` `Session.kubeconfig`), and the profile keeps the context name
  (`profile.Target.Context`). `Target.Type` is `file` or `cluster`, and only `cluster` has a context.
- **Infrastructure (ADR 0026/0027):** the dependencies in `model/10.16.0/bundle.yaml` (`revision: 21`) are
  `certManager`, `postgres` and `mongo`, each with modes `bundled`/`cluster`/`external`. certManager `cluster` asks
  `issuer` (a ClusterIssuer; "a namespaced Issuer is not offered"). postgres `cluster` asks `clusterPostgis`, and mongo
  `cluster` asks nothing. The bundle is decoded with `KnownFields(true)`.
- **Profile:** `profile.InfraChoice{Mode, Answers}` (`internal/profile/infrastructure.go`) has no source.
  Features already carry one (`FeatureSource` preset/loaded/user, ADR 0015 §7 and 0018), and that is the model to copy.
  The UI mirror is `InfraChoice` in `ui/src/state/answers.ts`, edited by `setInfraMode`/`setInfraAnswer` in
  `ui/src/state/infrastructure.ts`, reducer actions of the same names.
- **Layering:** `internal/layering_test.go` refuses a direct `net/http` import in the core and allows it in core
  tests (`httptest`). `client-go` pulls `net/http` in transitively, which is allowed.
- **Release labels:** Helm 3 release Secrets (type `helm.sh/release.v1`) carry the labels `owner=helm`, `name`,
  `status` and `version`. The chart name is only in the payload `data.release`, which is base64 of gzip of JSON, with
  `chart.metadata.{name,version}`. The objects of our charts carry `helm.sh/chart` (`dsc.labels`, `trust-anchor.labels`),
  but no object is rendered in every configuration, so those labels cannot replace the payload.

## Design decisions (recorded in ADR 0028, Step 1)

1. **Probes are code, and the mapping to modes is data.** `internal/cluster` holds one probe per finding kind:
   `certManager`, `postgresOperator`, `mongoOperator`, `ingressClasses`, `storageClasses`, `otel` and `releases`. The
   probe vocabulary, meaning the probe ids and the attributes each one can feed into an answer, is a closed list in
   `internal/model` (`model.DetectProbes`, for example `certManager: [clusterIssuer]`). `cluster` imports it, so the
   bundle can be validated without importing `client-go` into `model`. The upstream signatures (API group, resource,
   Deployment labels) are named constants in `internal/cluster`. They describe upstream software, not this chart version.
2. **`detect:` on a bundle dependency** maps findings to a mode:
   `detect: {probe, mode, ownRelease, answers: {<question id>: <attribute>}}`. `mode` is pre-selected when another
   release (or no release) runs the controller; `ownRelease` is pre-selected when the target release runs it
   (decision 3). Model validation refuses:
   - an unknown probe, or one that feeds no mode (the detect-only probes);
   - a `mode` or `ownRelease` the dependency does not offer;
   - an answer key that is not a question of `mode`, or one that is read-only;
   - an attribute the probe does not offer.

   10.16.0 gets three entries:
   - `certManager` ← `certManager`, mode `cluster`, ownRelease `bundled`, `answers: {issuer: clusterIssuer}`;
   - `postgres` ← `postgresOperator`, mode `cluster`, ownRelease `bundled`;
   - `mongo` ← `mongoOperator`, mode `cluster`, ownRelease `bundled`.

   An attribute fills its answer only when the scan found exactly one value. With several ClusterIssuers, the answer
   stays open and the found names are offered as suggestions, as in the mockup's `ClusterIssuer [ … ▾ ]`.
3. **When a probe is found, and who owns it.** It is `found` when its API group/resource is served (discovery). The
   operator Deployment, listed cluster-wide by label, adds the namespace and version when it is visible. A served CRD
   with no visible Deployment is still `found`, and the finding says "controller not seen", because a denied Deployment
   list must not hide the CRD.
   - **Ownership:** each controller finding records the Deployment's `meta.helm.sh/release-name` and
     `meta.helm.sh/release-namespace` annotations, which Helm sets on every object it manages (subchart objects carry
     the parent release). The scan takes the target's release and namespace (`target.release`/`target.namespace`).
     A finding whose annotations match them is marked `OwnRelease`.
   - **Pre-selection follows the controller, not the CRD:**
     - a controller of the target release is seen → `ownRelease` (`bundled`), with no answers filled. Without this,
       reopening a release that bundles cert-manager or an operator would pre-select `cluster`, render
       `<dep>.enabled: false`, and the next `helm upgrade` would delete the operator (and, for cert-manager, its CRDs
       and issuers) from under the release;
     - only controllers of other releases (or unmanaged ones) are seen → `mode` (`cluster`);
     - the CRD is served but no controller is seen (denied list, or CRDs left behind by an uninstall) → ownership is
       unknown, so nothing is pre-selected and the finding line says why.
4. **Read-only by construction and verifiably:**
   - The scan's `rest.Config` gets `cfg.Wrap(readOnlyTransport)`, which chains onto any wrapper the config already
     carries and is applied last, so it is the outermost wrapper *of the `WrapTransport` chain*, and every request
     passes it before any earlier-configured wrapper or the transport. It is not outermost overall: client-go's own
     wrappers (auth, user agent, impersonation, an AuthProvider's `Wrap`) sit outside it, farther from the wire. The
     guarantee does not need more. It refuses every method except `GET` (and `HEAD`), so a write cannot leave the
     process even through a future bug.
   - Probes only call `Get`/`List` and discovery. No watch, no `Create`/`Update`/`Patch`/`Delete`/`Apply`.
   - Three tests check this: the fake clientsets record actions and every verb must be `get` or `list`; an
     end-to-end test against an `httptest` API server checks that every request method is `GET`; and a static AST
     test refuses those method names in the package's non-test files.
   - Discovery runs in memory (`discovery.NewDiscoveryClientForConfig`), never through the on-disk cache, so the scan
     writes no file. Exec credential plugins of the kubeconfig still run, because authentication needs them.
5. **No secret leaves the scan.**
   - **Release Secrets:** the probe lists Secrets with the label selector `owner=helm`, so the filtering happens on the
     server, in pages (`ListOptions.Limit` = a named page size, following `Continue`), so a big cluster never holds
     every revision payload at once. For each `(namespace, name)` it keeps the highest `version`. It decodes
     `data.release` in memory, into a struct that declares only the release name, namespace, revision, status and
     `chart.metadata.{name,version}`, through a gzip reader capped by a named constant. The decoded values and the raw
     payload are dropped with the page; they are never kept, returned or logged.
   - **Cost of reading releases:** cluster-wide `list secrets` returns every Helm release's full payload, rendered
     values included, and every other Secret the role can see. The recommended minimal `ClusterRole` therefore leaves
     `secrets` out: `releases` then reports `denied` and every other probe works. An optional second rule adds
     `list secrets`, with that cost spelled out (ADR and README). Releases stored with `HELM_DRIVER=configmap` or `sql`
     are not seen; the finding line says so.
   - **Releases reported:** only those whose chart name is one the tool has bundles for (`model.Charts`):
     `data-space-connector` and `trust-anchor`.
   - **Errors:** an error is reported as a category (`unreachable`, `unauthorized`, `forbidden`, `timeout`, `failed`),
     each with a fixed message naming the verb and resource. Raw client-go error text is never returned, because it
     contains the server URL and, for 403, the user name.
   - **The result** contains names, namespaces, versions and booleans only.
6. **Each probe fails on its own.**
   - First `GET /version` checks reachability, with a short timeout. Failure gives
     `Result{Reachable: false, Reason}`, and no probe runs.
   - Then the probes run concurrently under one overall timeout. Each one returns `{id, status: found|notFound|denied|failed, …}`.
   - **The timeouts bind even calls that ignore the context.** client-go's discovery calls (`ServerVersion`,
     `ServerResourcesForGroupVersion`) take no context, so cancelling one cannot stop them. `Scan` therefore never
     waits on a call past its deadline: the reachability call and each probe run in their own goroutine, and `Scan`
     selects on their result or the deadline. At the deadline it stops waiting and reports every unfinished probe as
     `failed` with `timeout` (an unanswered reachability call gives `Reachable: false`, `timeout`). A result that
     arrives late is dropped and never reaches `OnProbe`, so no `scanProbe` event follows `scanDone`. The abandoned
     goroutine is itself bounded by `rest.Config.Timeout` (Step 2), so it ends soon after.
     A denied or failed probe never fails the scan. A probe whose sub-list is denied, such as cert-manager's
     `Issuer`s, reports what it saw plus the denied part.
   - The core reports each finished probe through an `OnProbe` callback. The server publishes it on the WebSocket.
     The core knows nothing of HTTP.
7. **Who decided a mode:** `InfraChoice.Source`, persisted in the profile as `source: detected` and still `format: 1`.
   An absent source means the choice is the user's or was loaded. Only `detected` is a valid value, and it requires a mode.
   - Any user edit of the dependency (mode or answer) drops the source.
   - Core `internal/detect.Suggest(bundle, result)` decides everything about the scan, per dependency, as an
     `Action`:
     - `set` (probe `found` with a seen controller, decision 3): the mode and the answers to fill;
     - `clear` (probe `notFound`): a `detected` choice is reset to no mode, and the answers detection filled (the
       `detect.answers` keys) are removed;
     - `keep` (probe `denied` or `failed`, a served CRD with no controller seen, or an unreachable scan): no change.
       A flaky or partly denied re-scan never drops a pre-selected mode.
   - The UI reducer (`applyDetection`) is the only place that merges a suggestion into the choices, and it only
     guards who decided: `set`/`clear` touch a dependency that has no mode or whose source is `detected`, never a
     user's or a loaded choice. There is no second Go implementation of that merge (no `detect.Apply`): no production
     path besides the UI applies detection, and the decisions themselves live once, in `Suggest`.
   - **What the merge writes:**
     - `set` sets the mode and `source: detected`, and *replaces* the `detect.answers` keys: it sets those the
       suggestion carries and removes the rest. So a re-scan that finds two ClusterIssuers where the last one found
       one removes the stale `issuer`, and an own-release `set` (`bundled`, no answers) removes it too. Answers
       outside `detect.answers` (other modes' answers the choice already kept) stay.
     - **A reset** (`clear`, and the hidden-dependency and other-cluster resets below) removes the mode, the
       `source` and the `detect.answers` keys, and deletes the dependency's entry when no answer is left. A reset
       never leaves a `source` behind, so it can never produce the `detected` source without a mode that profile
       validation refuses (Step 4).
   - The reducer also guards *which* dependency and *which* cluster:
     - **Hidden dependencies:** a dependency that Stage 4 hides (`infraHidden`: its `features:` gate is off, such as
       `mongo` without `market.local`) never gets a `set`, and a `detected` choice on it is reset as by `clear`. A
       feature change that hides a dependency resets its `detected` choice the same way. Render is not feature-gated
       until US-5.3, so without this a hidden `mongo` would render `mongo-operator.enabled`/`managedMongo.enabled`
       that the user never saw. A user's or a loaded choice on a hidden dependency is untouched (today's behaviour).
       Each Stage 4 visit re-applies the stored scan's suggestions, so turning the feature on later pre-selects
       without a new scan.
     - **Another cluster:** a `detected` choice belongs to the cluster that produced it. A change of the kubeconfig or
       the context on Target, or a switch of the target to `file`, resets every `detected` choice as `clear` does (no
       mode, the `detect.answers` keys removed), in the same reducer step that clears `Session.scan`. A release or
       namespace change on the same context keeps them, and the re-scan replaces them. So every `detected` choice is
       from the current Target context, and `keep` on an unreachable scan only keeps choices from that same context
       (a flaky re-scan, or a reopened profile whose context is down).
     - **Another bundle:** suggestions come from one chart version's `detect:` entries, so the scan is keyed on the
       chart and version too, and a change of either clears it (a chart switch already drops every choice). The
       reducer also skips a suggestion for a dependency the loaded chart does not declare.
8. **Degraded paths never block:**
   - Target `file`: no scan;
   - cluster target without a context: no scan;
   - an unreadable kubeconfig, an unreachable context, a scan timeout: Stage 4 shows the reason, offers every mode
     and pre-selects nothing new. Choices that an earlier scan of the same context pre-selected stay (decision 7),
     and the message says so.

   None of these is an open question, a finding or an error that blocks `generate`.
9. **Detect-only findings:** IngressClasses (with the default one and the controller), StorageClasses (with the
   default one and the provisioner), the OTel CRDs and the releases map to no Stage 4 dependency yet. They are reported
   on the Stage 4 summary. US-4.4, US-4.6 and US-8.6/8.8 consume them later, through the same `Result`.
10. **API:** `GET /api/cluster/scan?kubeconfig=&context=&release=&namespace=&chart=&version=&id=` returns
    `{reachable, reason, context, probes[], suggestions{}}`.
    - `id` is a client nonce that the WebSocket events echo:
      - `scanProbe` with `{id, probe, status}` for each probe as it finishes;
      - `scanDone` with `{id}` at the end.
    - Bad parameters give 400. An unknown chart or version gives 404. An unreadable kubeconfig or an unreachable
      cluster gives **200** with `reachable: false`, because it is a normal outcome, not an API failure.
    - The server reaches the cluster through a swappable `Server.clusterClients` factory, as `Server.outbound` does
      for HTTP, so server tests use the fakes and never a real cluster.

## Steps

### Step 1: ADR 0028 — read-only cluster scan and detected pre-selection
Write `doc/adr/0028-config-tool-cluster-scan.md` (status Proposed) covering decisions 1–10, and update the index in
`doc/adr/README.md`, which says that ADRs 0009 to 0027 belong to the config tool, so that it reaches 0028.
- **Probe table:** the probe id, the API calls (verb + group/version/resource, scope), the signature constants, the
  attributes it offers, and the RBAC each call needs.
- **For the upstream signatures**, verify the Deployment labels of the cert-manager, Zalando postgres-operator and
  MongoDB community-operator charts with `helm template` into `/tmp`, never in the repo, and record them.
- **A minimal read-only `ClusterRole`** (`get`/`list` on everything but `secrets`), in the ADR and later in the
  README, plus an optional second rule with cluster-wide `list secrets` for the `releases` probe, stating that it
  exposes every Secret and every release's rendered values, and that `HELM_DRIVER=configmap`/`sql` releases are not
  seen either way.

No code changes.
**Acceptance:**
- The ADR names every API call the scan makes, and every one of them is `get` or `list`.
- `.github/scripts/check-links.sh` passes on the new file, or at least every relative link resolves.

### Step 2: `internal/cluster` — connect read-only to a chosen context
Add `internal/cluster/connect.go`:
- **`Connect(kubeconfigPath, context string) (Clients, error)`.** `Clients` is
  `{Core kubernetes.Interface, Dynamic dynamic.Interface, Discovery discovery.DiscoveryInterface}`.
  - It reads the files through the existing `readRegular`, so the regular-file and 8 MiB rules stay.
  - For the default precedence, `fromPrecedence` now also merges `Clusters` and `AuthInfos`, first wins as in
    clientcmd. The merge stays in one function, shared with `Contexts`, so `Contexts` behaves exactly as before.
  - It sets `LocationOfOrigin` and calls `clientcmd.ResolveLocalPaths`, so relative certificate paths resolve against
    the file.
  - It builds the config with `clientcmd.NewNonInteractiveClientConfig` for the named context. An empty or unknown
    context is `ErrNoContext`.
- **Read-only transport:** `cfg.Wrap(readOnlyTransport)`, as the last change to the config, never a plain assignment
  to `WrapTransport`, so it chains onto any existing wrapper and is the outermost one of the `WrapTransport` chain
  (client-go's auth and user-agent wrappers still sit outside it, decision 4). It refuses every method but
  `GET`/`HEAD` with `ErrWriteRefused`. Set `rest.Config.Timeout` from a named constant. A `RoundTripper` cannot be
  written without naming `net/http` types, so the guard sits alone in `readonly.go`, and `internal/layering_test.go`
  allows exactly that file to import exactly `net/http`.
- **`classify(err) Category`** maps client-go and network errors to `unreachable`, `unauthorized`, `forbidden`,
  `timeout` or `failed` (`apierrors.IsForbidden`, `IsUnauthorized`, `net.Error` timeouts, `context.DeadlineExceeded`).
  Each category has a fixed message as a named constant.

Update the package doc, which today says "never connects": the package now connects read-only, only from `Connect`.
**Tests** (table-driven, `httptest` allowed in core tests):
- `Connect` against an `httptest` TLS server, through a kubeconfig written to `t.TempDir()`: an explicit file, the
  default precedence with the cluster in one file and the user in another, an unknown context, and a relative CA path;
- a kubeconfig over 8 MiB, and a FIFO (`cluster_unix_test.go`), are still refused;
- `readOnlyTransport` passes `GET` and refuses `POST`/`PUT`/`PATCH`/`DELETE` without sending them (the test server
  counts requests);
- with a pre-existing recording `WrapTransport` on the config, a `GET` still passes through it, and a `POST` is
  refused before the recording wrapper sees it and never reaches the test server, so the guard is the outermost
  wrapper of the `WrapTransport` chain (the test asserts nothing about client-go's own wrappers outside it);
- `classify` over each error kind, and no message contains the server URL;
- the existing `Contexts` tests stay green.

**Acceptance:** `go test ./internal/cluster/...` and `make lint` are green, and `internal/layering_test.go` passes.

### Step 3: `internal/cluster` — the probes and `Scan`
- **In `internal/model`:** add `detect.go` with the probe vocabulary `DetectProbes`, per probe the attributes it
  offers and whether it can feed a mode, with ids as named constants. Only the vocabulary goes here. The bundle's
  `detect:` comes in Step 4.
- **Add `internal/cluster/scan.go`:**
  - `Scan(ctx, Clients, ScanOptions) Result`. `ScanOptions` holds `ReleaseCharts []string`, the target `Release` and
    `Namespace` (for `OwnRelease`, decision 3), `OnProbe func(ProbeResult)`, and the timeouts and the release page
    size as named constants with overridable fields for tests.
  - `Result{Reachable bool, Reason Category, Probes []ProbeResult}`. Each `ProbeResult` has `ID`, `Status`
    (`found`/`notFound`/`denied`/`failed`), `Denied []string` (the parts it could not read, by resource) and
    `Items []Finding`. A `Finding` has `Kind`, `Name`, `Namespace`, `Version`, `Default bool`, `OwnRelease bool` and
    `Detail`, the last a fixed-vocabulary value such as the controller or provisioner, and every field is a name. `Attributes` gives a
    `map[attribute][]string` for `detect`.
  - Reachability is `Discovery.ServerVersion()` under a short timeout. Then the probes run concurrently under the
    overall timeout, and `Probes` is sorted by id so the result is deterministic.
  - Decision 6's bound: each call runs in a goroutine that sends on a buffered channel (so a late sender never blocks),
    and `Scan` selects on the channel or the deadline instead of waiting on a `sync.WaitGroup`. Unfinished probes are
    `failed`/`timeout`. A guard (closed after the deadline, under a mutex with `OnProbe`) drops late results.
- **Add one file per probe group, each with only `Get`/`List`/discovery:**
  - `probe_certmanager.go`:
    - the `cert-manager.io/v1` resources;
    - the controller Deployment, by label and cluster-wide, which gives its namespace and version (label
      `app.kubernetes.io/version`, else the image tag) and its Helm release annotations (`OwnRelease`);
    - `ClusterIssuer`s and `Issuer`s through the dynamic client, with the namespace and Ready condition of each.
  - `probe_operators.go`: Zalando (`acid.zalan.do/v1` `postgresqls`) and MongoDB community
    (`mongodbcommunity.mongodb.com/v1`), each with its operator Deployment and its `OwnRelease` mark.
  - `probe_classes.go`: `networking.k8s.io/v1` IngressClasses (default annotation, controller) and `storage.k8s.io/v1`
    StorageClasses (default annotation, provisioner).
  - `probe_otel.go`: the `opentelemetry.io` group, in both `v1beta1` and `v1alpha1`, giving the served resources
    (`opentelemetrycollectors`, `instrumentations`, …).
  - `probe_releases.go`: decision 5, with the decompressed size cap as a named constant.

**Tests** (`scan_test.go`, table-driven over the fakes; build the discovery fake's `Resources` from a helper):
- **One case per probe:** found, not found, and the exact finding fields. cert-manager has 0, 1 and 2 ClusterIssuers
  and one namespaced Issuer. The default IngressClass and StorageClass are marked. The release cases cover the
  highest revision winning, a foreign chart being ignored, a corrupt payload reported as `failed` for that probe only,
  and a list spanning several pages (`Limit`/`Continue` honoured through a list reactor).
- **Ownership:** for cert-manager and both operators, a controller Deployment annotated with the target release and
  namespace is `OwnRelease`; the same release name in another namespace, another release, and no annotation are not.
- **RBAC denied:** a `PrependReactor("list", "secrets", …)` returning `apierrors.NewForbidden`. `releases` is `denied`,
  every other probe still reports, and the scan succeeds. Add one case for a denied `issuers` list inside an otherwise
  found cert-manager.
- **Unreachable:** `ServerVersion` errors, so `Reachable` is false, no probe runs and `OnProbe` is never called.
- **Timeout:** one probe blocks until its context ends, so it is `failed` with `timeout`, and the others report.
- **Timeout, context ignored:** a discovery fake (a wrapper around the discovery fake) whose
  `ServerResourcesForGroupVersion` blocks on a channel and ignores every context, released only at the end of the test.
  `Scan` returns within the overall timeout (plus a small margin), that probe is `failed`/`timeout`, the others
  report, and once the channel is released no late `OnProbe` call happens. A second row blocks `ServerVersion` the
  same way, which gives `Reachable: false` with `timeout` within the short timeout.
- **No write verb (`readonly_test.go`):**
  - run every probe case and assert that every recorded action of the core and dynamic fakes has verb `get` or `list`;
  - an end-to-end `Scan` through `Connect` against an `httptest` API server that serves canned discovery and list
    JSON, where every request must be `GET` with no `watch=true`;
  - a `go/ast` walk over the non-test files of `internal/cluster`, which refuses any call to a selector named `Create`,
    `Update`, `UpdateStatus`, `Patch`, `Apply`, `Delete`, `DeleteCollection` or `Watch`.
- **Privacy:** the JSON of a `Result` built from a release Secret whose values hold a sentinel password does not
  contain the sentinel or the server URL.

**Acceptance:** `go test ./...` and `make lint` are green.

### Step 4: Bundle `detect:`, `internal/detect`, profile `source: detected`
- **`internal/model/infrastructure.go`:** add `Dependency.Detect *Detect`
  (`{Probe, Mode, OwnRelease string; Answers map[string]string}`, yaml keys `probe`, `mode`, `ownRelease`, `answers`)
  with decision 2's validations. `ownRelease` is required, because without it decision 3's safeguard has no mode to
  pre-select. Each error names the dependency.
- **`model/10.16.0/bundle.yaml`:** add the three `detect:` entries of decision 2, document `detect` in the header
  comment block (the infrastructure section), and bump `revision` to 22. The `1.3.6` trust-anchor bundle stays
  untouched.
- **New core package `internal/detect`:**
  - `Suggest(b *model.Bundle, r cluster.Result) map[string]Suggestion`, with
    `Suggestion{Action (set|clear|keep), Mode, Answers map[string]string, Options map[string][]string, Probe string}`.
  - Decisions 3 and 7: a seen foreign controller gives `set` with `detect.mode`; a seen own-release controller gives
    `set` with `detect.ownRelease` and no answers; a served CRD with no controller seen, `denied` and `failed` give
    `keep`; `notFound` gives `clear`. An attribute with exactly one value fills its answer (only for `mode`), and
    `Options` always lists the values.
  - An unreachable result gives `keep` for every dependency with a `detect:`.
  - No `Apply`: the merge into the choices is the UI reducer's alone (decision 7).
- **`internal/profile/infrastructure.go`:**
  - `InfraChoice.Source` (`json:"source,omitempty" yaml:"source,omitempty"`), with the constant `SourceDetected`;
  - `SetInfraMode`/`SetInfraAnswer` clear the source;
  - `validateInfrastructure` refuses a source other than `detected`, and a `detected` source without a mode
    (`infrastructure.<dep>.source`);
  - the profile stays `format: 1`, and a profile without `source` still decodes and saves byte-identically.
- **Tests** (table-driven):
  - the model's `detect` refusals, one row each: an unknown probe, a detect-only probe, a `mode` the dependency does
    not offer, a missing `ownRelease`, an `ownRelease` the dependency does not offer, an answer key that is not a
    question of `mode`, a read-only answer key, and an attribute the probe does not offer;
  - the 10.16.0 bundle decodes (`KnownFields(true)`) with all three entries, `ownRelease: bundled` included;
  - `Suggest` over results, one row each: foreign controller found (`set` `cluster`), own-release controller found
    (`set` `bundled`, no issuer), CRD served but controller not seen (`keep`), not found (`clear`), denied (`keep`),
    failed/timeout (`keep`), one or two issuers, unreachable (`keep` everywhere);
  - profile validation and round-trip with and without `source`;
  - `internal/render` ignores `source`: the rendered values of a profile are the same with and without it.

**Acceptance:** `go test ./...` and `make lint` are green, and the existing model, profile and render tests are unchanged.

### Step 5: `GET /api/cluster/scan` with WebSocket progress
Add `internal/server/scan.go` and register `GET /api/cluster/scan` in `api.go`.
- **Query:** `kubeconfig` (the existing `queryKubeconfig`), `context`, `release`, `namespace`, `chart`, `version` and
  `id`. Validate them (`id` ≤ a named length, `[A-Za-z0-9-]`; `release` and `namespace` as the profile validates
  them, both required). The UI never sends an empty release or namespace (Step 6), so a 400 here is a client bug,
  not a degraded path.
- **Server-side steps:**
  - resolve the bundle from `s.models`;
  - call `s.clusterClients(kubeconfig, context)`, by default `cluster.Connect`;
  - run `cluster.Scan` under a request-scoped timeout (a named constant), with `ReleaseCharts` from `model.Charts`,
    the target `Release`/`Namespace`, and an `OnProbe` that publishes `Event{Type: "scanProbe", Payload: {id, probe, status}}`;
  - publish `scanDone`.
- **Response:** `{reachable, reason, reasonText, context, probes, suggestions}`. `suggestions` comes from
  `detect.Suggest`.
- **Errors:** a kubeconfig or connect error maps to `reachable: false` with its category, and is never a 5xx with raw
  text.
- **Tests** (`scan_test.go`, using a fake factory with the fake clientsets):
  - a found cert-manager gives a `certManager` suggestion with `issuer`;
  - a cert-manager controller annotated with the request's `release`/`namespace` gives `set` `bundled`;
  - a denied probe is reported while the others report;
  - an unreachable cluster and a missing kubeconfig give 200 with `reachable: false` and no suggestions;
  - a bad `id` or `context` gives 400, and an unknown chart gives 404;
  - the token guard applies;
  - a test WebSocket subscriber receives one `scanProbe` per probe and then `scanDone` with the request's `id`;
  - no response body contains the fake server URL.

**Acceptance:** `go test ./...` and `make lint` are green.

### Step 6: Stage 4 UI — detection summary, pre-selection marks, degraded paths
- **`ui/src/api/scan.ts` (+ test):** the types and `fetchScan(params, signal)`.
- **`ui/src/state/`:**
  - `InfraChoice.source?: 'detected'`;
  - `Session.scan`, holding the last result, the key it was taken for (kubeconfig, context, release, namespace,
    `chart`, `chartVersion`), and the status idle/scanning/done/unreachable. The suggestions come from the bundle of
    the request's chart and version (decision 10), so they belong to that key;
  - reducer actions `scanStarted`, `scanProbe`, `scanFinished` and `applyDetection`. `applyDetection` merges the
    `Suggest` actions (decision 7) and is the only implementation of that merge. It takes the suggestions and the
    ids of the dependencies Stage 4 hides (`infraHidden` with the current features). It skips every suggestion whose
    dependency is not in `state.dependencies` (none are before `infrastructureLoaded`), so it never writes a choice
    the chart does not declare, which profile validation refuses (`is not a known dependency`). Its table test: a
    suggestion for an undeclared dependency → no entry written; unset + `set` →
    detected; detected + `set` → updated; detected with `issuer: a` + `set` with two issuers (no answer, options
    `b`, `c`) → `issuer` removed, both offered; detected `cluster` with `issuer: a` + own-release `set` `bundled` →
    `issuer` removed; detected + `clear` → no mode, no `source`, detected answers removed, and the entry gone when
    nothing is left (a kept answer of another mode keeps the entry, without `source`); detected + `keep`
    (denied, failed, controller not seen, unreachable) → unchanged; a user's or a loaded choice + any action →
    unchanged; a hidden dependency: unset + `set` → still unset, detected + `set` or `keep` → reset as by `clear`,
    a user's choice → unchanged. Every reset row also asserts that no choice is left with a `source` but no mode,
    the shape Step 4's `validateInfrastructure` refuses. A second table, over Target changes:
    - kubeconfig or context changed, or the target switched to `file`: `Session.scan` is cleared and every
      `detected` choice is reset as by `clear`, while a user's or loaded choice stays;
    - release name or namespace changed: `Session.scan` is cleared and `detected` choices stay;
    - `chart` or `chartVersion` changed (a role preset's chart switch, `roleApplied` with a `chartSwitch`):
      `Session.scan` is cleared. `roleApplied` already empties `infrastructure` and `dependencies` then, so no
      `detected` choice is left, and the next Stage 4 visit re-scans for the new bundle instead of re-applying the
      old one's suggestions (for example `certManager`/`postgres` after a switch to `trust-anchor`, whose bundle has
      no `infrastructure:`);
    - any other Target answer: nothing changes.

    A third: a feature change that hides `mongo` resets a `detected` mongo choice and keeps a user's one;
  - `setInfraMode`/`setInfraAnswer` drop `source`;
  - a change of any of the six key fields (kubeconfig, context, `releaseName`, `namespace`, `chart`, `chartVersion`) clears
    `Session.scan`, so ownership (decision 3) is never judged against a release the user has since renamed. The next
    visit to Stage 4 re-scans with the new key. A detected mode is a `detected` choice, so the re-scan's `set` replaces
    it (for example `cluster` becomes `bundled` when the new release turns out to own the controller), and its `clear`
    removes it. A user's or loaded choice is untouched, as always;
  - a change of the kubeconfig or the context, or a switch to `file`, also resets every `detected` choice (decision
    7), because those findings were about another cluster;
  - each Stage 4 visit with a finished scan dispatches `applyDetection` again with the stored suggestions, so a
    dependency that a feature change has just shown gets its pre-selection without a new scan;
  - `source` survives every place that rebuilds a choice as `{mode, answers}`, because TypeScript does not flag the
    optional field when it is dropped, and a dropped `source` turns a detected choice into a sticky user choice:
    - `infraChoices` in `ui/src/api/profile.ts` copies `source`, and the `Profile.infrastructure` type beside it
      declares it, so opening a profile keeps it (and saving writes it);
    - `declaredInfrastructure` in `ui/src/state/infrastructure.ts`, which rebuilds every kept entry when anything is
      pruned, copies `source` only while the pruned choice still has a mode, so it never produces a `detected` source
      without a mode. Reducer test: a detected choice survives an `infrastructureLoaded` that prunes one of its
      answers with `source` intact, and a detected choice whose mode is pruned loses its `source`.
- **`ui/src/stages/Infrastructure.tsx` + `infrastructureText.ts`** (every text is UI copy or bundle data):
  - **The detection panel at the top**, per MOCKUPS S4:
    - "Found in `<context>`: …" and "Not found: …" lines from the probes, for example *cert-manager v1.21 found in
      `cert-manager`, ClusterIssuers: `a`, `b`*, with IngressClasses and StorageClasses (default marked), the OTel CRDs
      and the existing releases (name, namespace, chart and version);
    - a "Could not read: …" line for each denied part;
    - a **[Scan again]** button;
    - while scanning, the per-probe progress from `connectProgress`, filtered by the request's `id`, with an
      `aria-live` region.
  - **A permanent read-only line:** *Detection only reads the cluster (get and list). Nothing is written to it until
    you press Install.*
  - The scan request sends the target's release and namespace from the Target answers.
  - **Auto-scan** when Stage 4 is shown with a cluster target, a context, a non-empty release name and namespace, and
    no scan exists for that (kubeconfig, context, release, namespace, chart, chartVersion) key. **[Scan again]** is disabled while any of
    them is missing. With an empty release name or namespace there is no scan and no request, so the server's 400 is
    never hit, and detected modes from an earlier scan stay as they are (`keep`).
  - **Degraded messages**, with no error styling and nothing blocking:
    - *File only — there is no cluster to look at; every mode is offered*;
    - *No kube context chosen on Target*;
    - *Enter the release name and namespace on Target to detect what is in the cluster* (either one empty);
    - *Could not reach `<context>`: `<reasonText>`. Every mode is offered, nothing is pre-selected.* when no
      `detected` choice exists;
    - *Could not reach `<context>`: `<reasonText>`. Every mode is offered. The choices an earlier scan of
      `<context>` pre-selected stay, marked on their cards.* when one does (a flaky re-scan or a reopened profile;
      after decision 7 a `detected` choice is always from the current context).
  - **On a dependency card with `source: detected`:** a "pre-selected by detection in `<context>`" badge with the
    finding line, if the session has one. Any edit removes the badge.
  - **A question with suggestion `options`**, such as the certManager `issuer`: the found names are offered as
    choices (a `datalist`), and the field stays a free entry.
- **Tests** (`Infrastructure.test.tsx`, `reducer.test.ts`, `scan.test.ts`):
  - a cert-manager scan pre-selects `cluster` with the issuer and shows the badge and the found line;
  - two issuers are offered and none is filled;
  - a user mode change survives a re-scan;
  - a detected mode is cleared when a re-scan reports its probe `notFound`, and kept when the probe is `denied` or
    `failed`;
  - a cert-manager of the target release pre-selects `bundled`, not `cluster`;
  - the File-only, no-context and unreachable messages show, nothing is pre-selected, and nothing counts as open;
  - the read-only line is always shown on a cluster target;
  - a denied probe shows its "could not read" line;
  - progress events with a foreign `id` are ignored;
  - an empty release name or namespace: no scan request is made, the release line shows, [Scan again] is disabled,
    nothing is pre-selected, and nothing counts as open;
  - a scan, then a release name or namespace change on Target: `Session.scan` is cleared, the return to Stage 4
    re-scans with the new values, and a detected `cluster` turns into `bundled` when the controller's release
    annotations now match (a user's choice stays as it was);
  - a scan of context A pre-selects cert-manager `cluster` with an issuer, then Target switches to an unreachable
    context B: `certManager` has no mode, no issuer and no badge, and the "nothing is pre-selected" message shows;
  - a scan, then a role preset switches the chart to `trust-anchor`: `Session.scan` is cleared, Stage 4 writes no
    `certManager`/`postgres` choice from the old suggestions, and the saved profile validates;
  - the same scan of A, then Target switches to File only: no detected choice and no badge remain, and the File-only
    message shows; a user's choice made before the switch stays;
  - a reopened profile with `source: detected` whose context is unreachable: the choice stays with its badge, and the
    message says that earlier pre-selections stay;
  - the MongoDB operator is found with `market.local` off: `mongo` stays without a mode, so the profile has no
    `infrastructure.mongo` and the render emits no `mongo-operator.enabled` or `managedMongo.enabled`; with `market.local`
    turned on afterwards, the next Stage 4 visit pre-selects `cluster` without a new scan request.

**Acceptance:** `make ui`, `npm test`, `go test ./...` and `make lint` are green.

### Step 7: Documentation, live-cluster check, ADR accepted
- **`config-tool/README.md`:** a "Cluster detection (Stage 4)" section covering:
  - what is probed;
  - the read-only guarantee and its three tests;
  - the minimal `ClusterRole` from ADR 0028 (without `secrets`), and the optional `list secrets` rule with its cost;
  - `detect:` in the bundle;
  - `source: detected`;
  - the degraded paths;
  - `GET /api/cluster/scan` and the `scanProbe`/`scanDone` events.
- **`doc/config-tool/USER_JOURNEY.md#stage-4--infrastructure` and `MOCKUPS.md#s4--infrastructure`:** only where the
  shipped behaviour differs, for example the read-only line and the several-issuers case.
- **A live check**, opt-in and never in `go test ./...`:
  - `internal/cluster/live_test.go` behind the build tag `livecluster`. It uses `$KUBECONFIG` and `$DSC_SCAN_CONTEXT`
    and asserts that cert-manager is found with the issuer named by `$DSC_SCAN_EXPECT_ISSUER`, and that the
    `detect.Suggest` result is `cluster` plus that issuer.
  - Run it once against a `kind` or k3d cluster in Docker, with cert-manager installed from its Helm chart and one
    self-signed `ClusterIssuer`. Document the commands in the README and record the run in the PR.
- **ADR 0028** to Accepted.
- **Root `AGENTS.md`:** step agents must not edit it, so the line goes to a plan-mode agent through
  `[plan-update]`. Replace the US-4.3 bullet with:
  ```
  - US-4.3 (#133, shipped, ADR 0028): read-only scan in core `internal/cluster` (`Connect` + `Scan`, GET-only transport,
    probes certManager/postgresOperator/mongoOperator/ingressClasses/storageClasses/otel/releases, each failing on its
    own); bundle `detect: {probe, mode, ownRelease, answers}` → core `internal/detect.Suggest` (set/clear/keep; a
    controller of the target release → `bundled`, only `notFound` clears); the UI reducer is the only merge and skips hidden dependencies; scans keyed on context + release + chart version, a new context or File only resets `detected`. Profile
    `infrastructure.<dep>.source: detected` until the user edits it. `GET /api/cluster/scan` + WS `scanProbe`/`scanDone`.
    Release payloads are decoded in memory only, paged; errors are categories, never raw client-go text.
  ```

**Acceptance:**
- `make test` (`go test ./...` and `npm test`) and `make lint` are green.
- The live check passed once against a cluster with cert-manager installed.
- `.github/scripts/check-links.sh` passes, or every new relative link resolves.
