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
   `detect: {probe, mode, answers: {<question id>: <attribute>}}`. Model validation refuses:
   - an unknown probe, or one that feeds no mode (the detect-only probes);
   - a mode the dependency does not offer;
   - an answer key that is not a question of that mode, or one that is read-only;
   - an attribute the probe does not offer.

   10.16.0 gets three entries:
   - `certManager` ← `certManager`, mode `cluster`, `answers: {issuer: clusterIssuer}`;
   - `postgres` ← `postgresOperator`, mode `cluster`;
   - `mongo` ← `mongoOperator`, mode `cluster`.

   An attribute fills its answer only when the scan found exactly one value. With several ClusterIssuers, the answer
   stays open and the found names are offered as suggestions, as in the mockup's `ClusterIssuer [ … ▾ ]`.
3. **When a probe is found.** It is `found` when its API group/resource is served (discovery). The operator
   Deployment, listed cluster-wide by label, adds the namespace and version when it is visible. A served CRD with no
   visible Deployment is still `found`, and the finding says "controller not seen", because a denied Deployment list
   must not hide the CRD. Pre-selection follows `found`. The finding line tells the user when to doubt it.
4. **Read-only by construction and verifiably:**
   - The scan's `rest.Config` gets a `WrapTransport` that refuses every method except `GET` (and `HEAD`). A write
     cannot leave the process even through a future bug.
   - Probes only call `Get`/`List` and discovery. No watch, no `Create`/`Update`/`Patch`/`Delete`/`Apply`.
   - Three tests check this: the fake clientsets record actions and every verb must be `get` or `list`; an
     end-to-end test against an `httptest` API server checks that every request method is `GET`; and a static AST
     test refuses those method names in the package's non-test files.
   - Discovery runs in memory (`discovery.NewDiscoveryClientForConfig`), never through the on-disk cache, so the scan
     writes no file. Exec credential plugins of the kubeconfig still run, because authentication needs them.
5. **No secret leaves the scan.**
   - **Release Secrets:** the probe lists Secrets with the label selector `owner=helm`, so the filtering happens on the
     server. For each `(namespace, name)` it keeps the highest `version`. It decodes `data.release` in memory, into a
     struct that declares only the release name, namespace, revision, status and `chart.metadata.{name,version}`,
     through a gzip reader capped by a named constant. The decoded values and the raw payload are never kept,
     returned or logged.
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
     A denied or failed probe never fails the scan. A probe whose sub-list is denied, such as cert-manager's
     `Issuer`s, reports what it saw plus the denied part.
   - The core reports each finished probe through an `OnProbe` callback. The server publishes it on the WebSocket.
     The core knows nothing of HTTP.
7. **Who decided a mode:** `InfraChoice.Source`, persisted in the profile as `source: detected` and still `format: 1`.
   An absent source means the choice is the user's or was loaded. Only `detected` is a valid value, and it requires a mode.
   - Any user edit of the dependency (mode or answer) drops the source.
   - The scan's suggestions are applied only to a dependency that has no mode, or whose source is `detected`.
     Such a dependency gets the suggested mode and answers, with source `detected`.
   - When a re-scan no longer finds a `detected` dependency, it is reset to no mode, and the answers that detection
     filled (the `detect.answers` keys) are removed.
   - An unreachable or failed scan changes no choice.

   The rule is pure. It lives in a core package `internal/detect` (`Suggest(bundle, result)` → per-dependency
   `{mode, answers, options}`), and the UI reducer applies it (`applyDetection`), as it already edits the
   infrastructure map. The reducer has table tests that mirror the Go tests of `Suggest`.
8. **Degraded paths never block:**
   - Target `file`: no scan;
   - cluster target without a context: no scan;
   - an unreadable kubeconfig, an unreachable context, a scan timeout: Stage 4 shows the reason, offers every mode
     and pre-selects nothing.

   None of these is an open question, a finding or an error that blocks `generate`.
9. **Detect-only findings:** IngressClasses (with the default one and the controller), StorageClasses (with the
   default one and the provisioner), the OTel CRDs and the releases map to no Stage 4 dependency yet. They are reported
   on the Stage 4 summary. US-4.4, US-4.6 and US-8.6/8.8 consume them later, through the same `Result`.
10. **API:** `GET /api/cluster/scan?kubeconfig=&context=&chart=&version=&id=` returns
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
- **A minimal read-only `ClusterRole`** a user can grant for a full scan, in the ADR and later in the README.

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
- **Read-only transport:** `rest.Config.WrapTransport` installs `readOnlyTransport`, which refuses every method but
  `GET`/`HEAD` with `ErrWriteRefused`. Set `rest.Config.Timeout` from a named constant.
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
- `classify` over each error kind, and no message contains the server URL;
- the existing `Contexts` tests stay green.

**Acceptance:** `go test ./internal/cluster/...` and `make lint` are green, and `internal/layering_test.go` passes.

### Step 3: `internal/cluster` — the probes and `Scan`
- **In `internal/model`:** add `detect.go` with the probe vocabulary `DetectProbes`, per probe the attributes it
  offers and whether it can feed a mode, with ids as named constants. Only the vocabulary goes here. The bundle's
  `detect:` comes in Step 4.
- **Add `internal/cluster/scan.go`:**
  - `Scan(ctx, Clients, ScanOptions) Result`. `ScanOptions` holds `ReleaseCharts []string`,
    `OnProbe func(ProbeResult)`, and the timeouts as named constants with overridable fields for tests.
  - `Result{Reachable bool, Reason Category, Probes []ProbeResult}`. Each `ProbeResult` has `ID`, `Status`
    (`found`/`notFound`/`denied`/`failed`), `Denied []string` (the parts it could not read, by resource) and
    `Items []Finding`. A `Finding` has `Kind`, `Name`, `Namespace`, `Version`, `Default bool` and `Detail`, the last
    a fixed-vocabulary value such as the controller or provisioner, and every field is a name. `Attributes` gives a
    `map[attribute][]string` for `detect`.
  - Reachability is `Discovery.ServerVersion()` under a short timeout. Then the probes run concurrently
    (`sync.WaitGroup`) under the overall timeout, and `Probes` is sorted by id so the result is deterministic.
- **Add one file per probe group, each with only `Get`/`List`/discovery:**
  - `probe_certmanager.go`:
    - the `cert-manager.io/v1` resources;
    - the controller Deployment, by label and cluster-wide, which gives its namespace and version (label
      `app.kubernetes.io/version`, else the image tag);
    - `ClusterIssuer`s and `Issuer`s through the dynamic client, with the namespace and Ready condition of each.
  - `probe_operators.go`: Zalando (`acid.zalan.do/v1` `postgresqls`) and MongoDB community
    (`mongodbcommunity.mongodb.com/v1`), each with its operator Deployment.
  - `probe_classes.go`: `networking.k8s.io/v1` IngressClasses (default annotation, controller) and `storage.k8s.io/v1`
    StorageClasses (default annotation, provisioner).
  - `probe_otel.go`: the `opentelemetry.io` group, in both `v1beta1` and `v1alpha1`, giving the served resources
    (`opentelemetrycollectors`, `instrumentations`, …).
  - `probe_releases.go`: decision 5, with the decompressed size cap as a named constant.

**Tests** (`scan_test.go`, table-driven over the fakes; build the discovery fake's `Resources` from a helper):
- **One case per probe:** found, not found, and the exact finding fields. cert-manager has 0, 1 and 2 ClusterIssuers
  and one namespaced Issuer. The default IngressClass and StorageClass are marked. The release cases cover the
  highest revision winning, a foreign chart being ignored, and a corrupt payload reported as `failed` for that probe only.
- **RBAC denied:** a `PrependReactor("list", "secrets", …)` returning `apierrors.NewForbidden`. `releases` is `denied`,
  every other probe still reports, and the scan succeeds. Add one case for a denied `issuers` list inside an otherwise
  found cert-manager.
- **Unreachable:** `ServerVersion` errors, so `Reachable` is false, no probe runs and `OnProbe` is never called.
- **Timeout:** one probe blocks until its context ends, so it is `failed` with `timeout`, and the others report.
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
- **`internal/model/infrastructure.go`:** add `Dependency.Detect *Detect` (`{Probe, Mode, Answers map[string]string}`)
  with decision 2's validations. Each error names the dependency.
- **`model/10.16.0/bundle.yaml`:** add the three `detect:` entries of decision 2, document `detect` in the header
  comment block (the infrastructure section), and bump `revision` to 22. The `1.3.6` trust-anchor bundle stays
  untouched.
- **New core package `internal/detect`:**
  - `Suggest(b *model.Bundle, r cluster.Result) map[string]Suggestion`, with
    `Suggestion{Mode, Answers map[string]string, Options map[string][]string, Probe string}`.
  - A dependency whose probe is `found` gets its mode. An attribute with exactly one value fills its answer, and
    `Options` always lists the values.
  - An unreachable result yields no suggestions.
  - Also `Apply(p profile.Profile, b *model.Bundle, s map[string]Suggestion) profile.Profile`, decision 7's rule, so
    that the rule has one Go reference implementation, which the UI reducer mirrors.
- **`internal/profile/infrastructure.go`:**
  - `InfraChoice.Source` (`json:"source,omitempty" yaml:"source,omitempty"`), with the constant `SourceDetected`;
  - `SetInfraMode`/`SetInfraAnswer` clear the source;
  - `validateInfrastructure` refuses a source other than `detected`, and a `detected` source without a mode
    (`infrastructure.<dep>.source`);
  - the profile stays `format: 1`, and a profile without `source` still decodes and saves byte-identically.
- **Tests** (table-driven):
  - the model's `detect` refusals, one row each;
  - `Suggest` over results: found, not found, denied, one or two issuers, unreachable;
  - `Apply`: unset → detected; detected → updated or cleared on a re-scan; a user-chosen mode or a user-edited answer
    is never touched; an unreachable result changes nothing;
  - profile validation and round-trip with and without `source`;
  - `internal/render` ignores `source`: the rendered values of a profile are the same with and without it.

**Acceptance:** `go test ./...` and `make lint` are green, and the existing model, profile and render tests are unchanged.

### Step 5: `GET /api/cluster/scan` with WebSocket progress
Add `internal/server/scan.go` and register `GET /api/cluster/scan` in `api.go`.
- **Query:** `kubeconfig` (the existing `queryKubeconfig`), `context`, `chart`, `version` and `id`. Validate them
  (`id` ≤ a named length, `[A-Za-z0-9-]`).
- **Server-side steps:**
  - resolve the bundle from `s.models`;
  - call `s.clusterClients(kubeconfig, context)`, by default `cluster.Connect`;
  - run `cluster.Scan` under a request-scoped timeout (a named constant), with `ReleaseCharts` from `model.Charts`
    and an `OnProbe` that publishes `Event{Type: "scanProbe", Payload: {id, probe, status}}`;
  - publish `scanDone`.
- **Response:** `{reachable, reason, reasonText, context, probes, suggestions}`. `suggestions` comes from
  `detect.Suggest`.
- **Errors:** a kubeconfig or connect error maps to `reachable: false` with its category, and is never a 5xx with raw
  text.
- **Tests** (`scan_test.go`, using a fake factory with the fake clientsets):
  - a found cert-manager gives a `certManager` suggestion with `issuer`;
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
  - `Session.scan`, holding the last result and the kubeconfig and context it was taken for, with status
    idle/scanning/done/unreachable;
  - reducer actions `scanStarted`, `scanProbe`, `scanFinished` and `applyDetection`. `applyDetection` mirrors
    `detect.Apply`, and its table test mirrors the Go cases;
  - `setInfraMode`/`setInfraAnswer` drop `source`;
  - a context or kubeconfig change on Target clears `Session.scan`;
  - opening a profile keeps `source`.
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
  - **Auto-scan** when Stage 4 is shown with a cluster target and a context and no scan exists for that pair.
  - **Degraded messages**, with no error styling and nothing blocking:
    - *File only — there is no cluster to look at; every mode is offered*;
    - *No kube context chosen on Target*;
    - *Could not reach `<context>`: `<reasonText>`. Every mode is offered, nothing is pre-selected.*
  - **On a dependency card with `source: detected`:** a "pre-selected by detection" badge with the finding line. Any
    edit removes the badge.
  - **A question with suggestion `options`**, such as the certManager `issuer`: the found names are offered as
    choices (a `datalist`), and the field stays a free entry.
- **Tests** (`Infrastructure.test.tsx`, `reducer.test.ts`, `scan.test.ts`):
  - a cert-manager scan pre-selects `cluster` with the issuer and shows the badge and the found line;
  - two issuers are offered and none is filled;
  - a user mode change survives a re-scan;
  - a detected mode is cleared when a re-scan no longer finds it;
  - the File-only, no-context and unreachable messages show, nothing is pre-selected, and nothing counts as open;
  - the read-only line is always shown on a cluster target;
  - a denied probe shows its "could not read" line;
  - progress events with a foreign `id` are ignored.

**Acceptance:** `make ui`, `npm test`, `go test ./...` and `make lint` are green.

### Step 7: Documentation, live-cluster check, ADR accepted
- **`config-tool/README.md`:** a "Cluster detection (Stage 4)" section covering:
  - what is probed;
  - the read-only guarantee and its three tests;
  - the minimal `ClusterRole` from ADR 0028;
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
    own); bundle `detect: {probe, mode, answers}` → core `internal/detect` (`Suggest`, `Apply`); profile
    `infrastructure.<dep>.source: detected` until the user edits it. `GET /api/cluster/scan` + WS `scanProbe`/`scanDone`.
    Release payloads are decoded in memory only; errors are categories, never raw client-go text.
  ```

**Acceptance:**
- `make test` (`go test ./...` and `npm test`) and `make lint` are green.
- The live check passed once against a cluster with cert-manager installed.
- `.github/scripts/check-links.sh` passes, or every new relative link resolves.
