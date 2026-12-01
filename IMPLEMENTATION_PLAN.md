# Implementation Plan: [E4 Infrastructure] US-4.6 — One cluster, several participants (cluster-wide ownership)

## Overview
When a cluster already holds a connector or Trust Anchor release, dsc-config refuses to let the new release install
the cluster-wide dependencies (`bundled` mode of every `clusterWide` dependency: cert-manager with its fixed-name
ClusterIssuers, the Zalando PostgreSQL operator, the MongoDB operator) and says why. Stage 1 lists the releases already
there and suggests a namespace and release name no connector uses. The scan stays read-only and session-only.

Acceptance criteria (USER_STORIES.md US-4.6, FEATURE_MODEL.md "An operator is cluster-wide"):
- The tool detects the existing release and refuses to let the new one own the cluster-wide operators, with the reason.
- Namespace and release name are suggested free.

### Decisions (to confirm when accepting this plan)
- **What refuses `bundled`.** For each dependency with `clusterWide: true` (`certManager`, `postgres`, `mongo` in
  `model/10.16.0/bundle.yaml`), `bundled` (`model.ModeBundled`) is refused when any of these holds and the target
  release does not itself run the dependency's controller:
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
- **cert-manager also owns the issuers.** `templates/cert-manager-issuer.yaml` creates the ClusterIssuers
  `prod-issuer`, `ca-issuer`, `selfsigned-issuer` with fixed names, so two releases with
  `certManagerResources.enabled: true` collide on Helm ownership even without the subchart. `certManager`'s
  `bundled` mode is the only one that sets it, so refusing that mode covers both. No chart change.
- **Scan stays session state.** Refusals are computed, never stored. The only new profile field is the user's own
  answer `target.sharedCluster` (`yaml:"sharedCluster,omitempty"`, still `format: 1`, like `role`/`features`).
- **Refused is an error, not a hidden option.** Stage 4 shows the `bundled` card disabled with the reason. A profile that
  already has `bundled` while refused gets a blocking L2 error (rule `cluster-wide-owner`), so `generate` stops in the
  UI and in the CLI (the CLI only sees `declared`, it never scans). Detection switches an undecided or detected mode to
  `cluster`; as in US-4.3 a re-scan never overrides `source: user`. After the switch, US-4.4's *Install first* card
  covers the case where no operator runs yet. Nothing more is needed.
- **Free names.** A namespace is free when no release of a bundled chart lives in it (two connectors in one namespace
  share fixed-name objects). The suggestion keeps the current namespace if it is free, else tries `<ns>-2`, `<ns>-3`, …
  (bounded, truncated to `profile.MaxNamespaceLength` before the suffix), and keeps the release name, which is free in a
  free namespace by Helm's per-namespace scope, truncating it to `profile.MaxReleaseNameLength`. A target that names
  an existing release is legitimate (reopening it), so Stage 1 says *this configures the existing release* and offers
  the free pair as an alternative. It never rewrites the target by itself.
- **Out of scope:** public-host clashes between participants that share a `domain.base` (the scan does not read
  Ingresses; `host-collision` stays per-release), the Trust Anchor bundle's own dependencies (`model/1.3.6` has no
  `infrastructure:`), and any write to the cluster.

## Steps

### Step 1: Core ownership judgement, own-release marking, `target.sharedCluster`, ADR 0031
- `internal/cluster/probe_releases.go`: set `Finding.OwnRelease` on the release whose namespace and name equal
  `ScanOptions.Namespace`/`Release`. Update the field's doc in `scan.go` ("a controller installed by, or the release
  of, the scan's target release"). Extend `scan_test.go` with a table case.
- `internal/profile/profile.go`: `Target.SharedCluster bool` (`json:"sharedCluster,omitempty" yaml:"sharedCluster,omitempty"`)
  plus `FieldSharedCluster`. Tests: strict decode of an old profile without it, round-trip with it, deterministic encode.
- New core package `internal/ownership` (no `net/http`; `layering_test.go` must still pass), one-line GoDoc each:
  - `type Reason string` with `ReasonOtherRelease`, `ReasonForeignController`, `ReasonDeclared`;
  - `type Release struct{ Name, Namespace, Chart, Version, State string }`, which the UI shows;
  - `type Refusal struct{ Dependency string; Reasons []Reason; Releases []Release; Controllers []cluster.Finding }`;
  - `OtherReleases(scan *cluster.Result) []Release`: release findings that are not `OwnRelease` and not
    `uninstalled`, sorted; nil scan, an unreachable scan or a non-found probe give nil;
  - `Refusals(b model.Bundle, p profile.Profile, scan *cluster.Result) map[string]Refusal`: one entry per
    `clusterWide` dependency that has a `bundled` mode and is refused (rules in *Decisions*), whatever its current mode;
  - `FreeTarget(scan *cluster.Result, t profile.Target) (Suggestion, bool)`: `Suggestion{Namespace, ReleaseName string;
    Existing *Release}` where `Existing` is the release the target names, if any. false when the scan has no usable
    `releases` probe or the target is already free. Name constants (`maxSuffix`, suffix separator), not literals.
  Share one helper for the own/foreign controller test with `internal/detect` and `internal/prerequisites` instead of a
  third copy. Move it into `ownership` and have both call it.
- Table-driven `ownership_test.go`: no scan, unreachable, releases denied, own release only, other DSC release,
  Trust Anchor release, `uninstalled` release ignored, foreign controller, own controller plus other release (not
  refused), declared on File target, non-clusterWide dependency never listed; FreeTarget cases: free, taken namespace →
  `-2`, `-2` also taken → `-3`, length truncation for 63/53, existing release reported.
- `doc/adr/0031-config-tool-cluster-wide-ownership.md` (format of 0028–0030): context, the three reasons, own-controller
  precedence, why `otherRelease` refuses even with no operator present, ClusterIssuer names, why the scan is never
  stored, and the out-of-scope list. Add it to `doc/adr/README.md`.
- Acceptance: `cd config-tool && go test ./...` green; `go vet ./...` clean.

### Step 2: Detection and the blocking rule
- `internal/detect/detect.go`: `Suggest` takes the refusals (`Suggest(b, r, refused map[string]ownership.Refusal)` or
  computes them from a passed profile; pick the smaller diff). For a refused dependency it returns `ActionSet` with
  mode `cluster` and the detect answers, where today it would keep, clear or suggest `bundled`. `Suggestion` gains
  `Refused []ownership.Reason` (`json:"refused,omitempty"`), so the UI can say why. The own-controller case is unchanged.
  Update `internal/server/scan.go` to compute refusals from the scan with the query's target. The scan carries no
  profile, so only `otherRelease`/`foreignController` apply there. Table tests in `detect_test.go`.
- New rule kind in `internal/model/checkrules.go`: `ClusterWideOwner *ClusterWideOwnerRule` (yaml `clusterWideOwner`,
  empty struct, validated like the other kinds: severity must be `error`, stage `infrastructure`). The message template
  may use `{{ .dependency }}` (title), `{{ .reasons }}`, `{{ .releases }}` (`name in namespace`, joined).
- `internal/check/check.go`: `Evaluate(b, p, opts render.Options, scan *cluster.Result)`. The new case emits one finding
  per refused dependency whose profile mode is `bundled`, with field `infrastructure.<dep>`. Update both callers:
  `internal/cli/cli.go` passes nil (only `declared` fires), and `internal/server/render.go` passes the request's scan.
  `renderRequest` gains `Scan *cluster.Result json:"scan,omitempty"`, documented like `prerequisitesRequest.Scan`.
- `model/10.16.0/bundle.yaml`: rule `cluster-wide-owner` (severity error, stage infrastructure, doc
  `doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once`). The message says that another
  participant's release runs in this cluster, or the operator is already installed, and asks the user to choose
  *already in the cluster*. Document the kind in the bundle's header comment block next to the other rule kinds. Bump
  the bundle `revision:`.
- Tests: `internal/check` table (refused+bundled → error; refused+cluster → none; own controller → none; declared
  without scan → error), `internal/model` validation of the new kind (`testdata` invalid/valid fixtures), a server test
  posting a render with a scan holding another release.
- Acceptance: `go test ./...` green. A profile with `infrastructure.postgres.mode: bundled` and `sharedCluster: true`
  fails `dsc-config generate` with the rule's message.

### Step 3: `POST /api/ownership`
- `internal/server/ownership.go`, route in `internal/server/api.go`: body `{profile, scan?}` (same validation and
  token as `POST /api/prerequisites`), response `{otherReleases: [], refusals: {<dep>: Refusal}, suggestion:
  Suggestion|null}`. It holds names, namespaces, versions and reason codes only. Every shown text is UI copy. The
  scan is not retained after the request.
- `ui/src/api/ownership.ts`: typed client and types mirroring the Go JSON, plus fixtures in `ui/src/test/api.ts`.
- Go handler tests (table: no scan, other release, declared, bad body → 400). Vitest for the client's request shape.
- Acceptance: `make test` green.

### Step 4: Stage 1 — existing participants and free names
- `ui/src/stages/Target.tsx`: a checkbox *Another connector or Trust Anchor already runs in this cluster* bound to
  `target.sharedCluster` (reducer action through the existing `targetSet`, so it is part of the scan key's
  neighbourhood but not the key). For a cluster target with a context, a *Look for connectors in this cluster*
  action reuses the scan hook from `ScanPanel.tsx`. Extract `useScan` into `ui/src/state/` or a shared hook rather than
  duplicating it. It then calls `/api/ownership` and shows:
  - the releases found (`<name>` in `<namespace>`, chart and version, status). When one exists, the checkbox shows as
    detected and ticked, but stays a user answer only if the user ticks it;
  - when the target names an existing release: *This configures the existing release `<name>`*;
  - the free suggestion with one *Use these* button that sets namespace and release name. That changes the scan
    key, so the reducer drops the scan as today (`scanTargetChanged`) and Stage 4 re-scans.
  Wording lives in a `targetText.ts`/existing text module, matching `infrastructureText.ts`. A one-line JSDoc on any new
  component.
- Vitest (`Target.test.tsx`, reducer tests): checkbox round-trip, list rendering, *Use these* updates target and clears
  the scan, no suggestion offered for File only, the denied `releases` probe shows the fixed reason text.
- Acceptance: `npm test` and `npm run build` (via `make ui`) green.

### Step 5: Stage 4 — refused `bundled` with the reason
- `ui/src/stages/Infrastructure.tsx` (+ `infrastructureText.ts`): Stage 4 fetches `/api/ownership` with the profile and the
  current scan whenever either changes, debounced like the prerequisites panel. For each refused dependency the
  `bundled` card is disabled and carries the reason line per `Reason`: *`<release>` in `<namespace>` already runs a
  connector in this cluster*, *cert-manager already runs in `<namespace>`*, *You said another participant runs in
  this cluster* (link to the mode's `doc`). The card also offers *Use the one already in the cluster*, which sets mode
  `cluster` with `source: user`.
- `ui/src/state/scan.ts` `applyDetection`: honour `Suggestion.refused` (mark the card *pre-selected because another
  participant runs here*).
- The `cluster-wide-owner` finding appears through the existing findings list (`Findings.tsx`) with its field
  anchor. Pass the session scan in the `/api/render` request body (`useReviewRender.ts` and the render client).
- Vitest: disabled card with each reason, switch action, own-controller case keeps `bundled` enabled, render request
  carries the scan.
- Acceptance: `make test` green; manual check with `make build` against a k3s cluster holding `k3s/provider.yaml`
  (optional, `internal/cluster/live_test.go` style).

### Step 6: Documentation
- `doc/config-tool/USER_JOURNEY.md`: an *As shipped (US-4.6, ADR 0031)* paragraph under Stage 4, and a sentence under
  Stage 1 on the existing-release list, the shared-cluster checkbox and the free suggestion.
- `doc/config-tool/FEATURE_MODEL.md` "An operator is cluster-wide": add the as-shipped precision (own controller
  keeps `bundled`, the refusal is an error with the fix offered, and the ClusterIssuers count as cluster-wide).
- `doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once`: one sentence that dsc-config
  refuses a second owner. `config-tool/README.md`: the new endpoint and profile field. Release notes entry in
  `doc/release-notes/10-x.md` only if config-tool changes are listed there (follow the precedent of US-4.5).
- `AGENTS.md`: flip the US-4.6 line from *planned* to *shipped*.
- Run `.github/scripts/check-links.sh` for the touched docs.
