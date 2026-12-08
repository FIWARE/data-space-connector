# Implementation Plan: [E5 Features] US-5.6 — Policies and protected services (one table, two outputs)

## Overview
The `access.policies` Stage 6 page gains one table of protected services. Each row is a single answer from which the
render writes both the row's APISIX routes under `decentralizedIam.odrlAuthorization.apisix.routes` and its verifier
service registration under `decentralizedIam.vcAuthentication.vcverifier.registration.services`, so the two cannot
disagree. Rows for `data.scorpio` and `contract.tmforum` come from bundle seeds while those features are on; own
services (`data.external`) are added by in-cluster address. New L2 errors fire when a row requires a credential
type that the data space does not define, or when an enabled seed has no credential and the output does not
already serve it; a warning flags a kept route whose verifier service is not registered. Without a role the table
renders nothing, as feature switches do today.

Acceptance (ticket #142):
- A table with Scorpio, the TMForum API and one own service renders routes and registrations that match
  `k3s/provider.yaml` for the same input. A test asserts this.
- Toggling `data.scorpio` off and on keeps the edited row.
- The credential-type rule fires for the failure it was written for.
- Own services can be added by in-cluster address (host, port, path prefix). The address is complete; the public
  side is deliberately limited until US-5.7 (decision 10): an own row needs a free APISIX host, and the chart's
  default host list leaves one (`host.contractManagement`), plus the host of any removed seed.
- `go test ./...`, the UI suite and `make lint` pass.

### Facts the plan builds on (checked on `ticket-142/work`)
- **Bundle.** `model/10.16.0/bundle.yaml` is at revision 37.
  - `access.policies` has `keys: [decentralizedIam.odrlAuthorization]`.
  - `data.external` has `keys: [...apisix.routes]` and no questions or renders.
  - `data.scorpio` has `questions: []`.
  - The APISIX ingress hosts are the foundations `host.dataService` (hosts[0]), `host.tppDataService`, `host.tppService`,
    `host.tmfApi` (hosts[3]), `host.contractManagement` (hosts[4]), `host.dsp` … `host.consentDataService`.
  - `host.verifier` exists. `dataspace.credentialTypes` is a list answer (`[]any` of `{type, description}`) with no targets.
  - The `lists:` table has no entry for routes or registration services.
  - US-3.6's `each` targets write `proxy_opts.*` and `ssl_verify` into every *loaded* openid-connect route only.
- **Model.** A keyed element's key must be a literal (`model/lists.go` `compileElementTarget`). Values may be nested
  maps and lists (`compileValue`, `expand`, `flattenElement`). Templates hold only text, `{{ .id }}` and `fullname`.
  Questions compile into synthetic foundations (`model/questions.go` `compileQuestions`), and a question's `renders`
  paths may not hold a list index.
- **Profile, render, configuration.**
  - `profile.Answers` is `map[string]any`, and a list answer is `[]any` of `map[string]any`.
  - `render.Render(b, p, Options)` (`render.go`) gates with `resolution.dropped`/`gatedOff`. Keyed elements compose
    in `composeLists` (`elements.go`), `eachLeaves` handles `each` targets, and the pin report is `render.Pins` (`pins.go`).
  - `configuration.Pages` (`configuration.go`) classifies answered, kept, underived, inherited and missing questions.
  - Check kinds are a pointer-field switch in `check.Evaluate` (`check/check.go`). The bundle-time validation is
    `model/checkrules.go`.
- **Acceptance test.** `internal/render/provider_test.go` excludes these leaves today as `US-5.6`:
  `registration.services[*]...trustedParticipantsLists[*]` (8), `apisix.routes[*].host` (18),
  `apisix.routes[*].plugins.openid-connect.discovery`, and the ODRL-PAP `additionalEnvVars[*].value` (the DID in
  `GENERAL_ORGANIZATION_DID`). The BAE SIOP client id is also labelled `US-5.6`.
- **`k3s/provider.yaml`, data-service** (Scorpio, `data-service-scorpio:9090`, host `mp-data-service.*`):
  - Routes: `/.well-known/openid-configuration` is proxied to `verifier:3000` with proxy-rewrite
    `/services/data-service/...`. `/*` runs openid-connect (`client_id: data-service`, discovery
    `https://<host.verifier>/services/data-service/.well-known/openid-configuration`, `bearer_only`, `use_jwks`,
    `client_secret: unused`) and `opa {host: http://localhost:8181, policy: policy/main, with_body: true}`.
  - Registration: `data-service` with scopes `default` (UserCredential, jwt_vc_json), `legal` (LegalPersonCredential,
    dc+sd-jwt with claims) and `operator` (OperatorCredential).
- **`k3s/provider.yaml`, the other two rows.**
  - tmf-api: `tm-forum-api-svc:8080` on `mp-tmf-api.*`, the same shape. Its route's `client_id` is
    `contract-management` (an irregularity), and the registration is `tmf-api`, scope `default`, OperatorCredential.
  - The own service in the test is `contract-management:8080` on `contract-management.*`, scope
    `external-marketplace`, MarketplaceCredential, `trustedIssuersLists: ["*"]`, dcql id `mc-query`. That host also
    carries a second `/*` route (`priority: 100`, `vars`, proxied to the verifier). It is hand-written and not a row.
- **Other values in `k3s/provider.yaml`.**
  - `trustedParticipantsLists` is `https://tir.127.0.0.1.nip.io`, while `tirAddress` has a trailing `/`.
  - Local issuers are `http://trusted-issuers-list:8080` (TIL `fullnameOverride: trusted-issuers-list`).
  - Every route sets `ssl_verify: false`, which the tool never writes (ADR 0035).
  - The protected `/*` routes carry no `proxy-rewrite`; only the discovery routes do.
  - Of the 13 APISIX hosts, 10 carry routes no row renders: `tpp-service` and `tpp-data-service` (TPP), `dsp-*`,
    `dcp-*`, `identityhub-*`, `identityhub-management-*`, `vault-*`, both `*-management` hosts, and
    `mp-data-service-consent`. Only `mp-data-service`, `mp-tmf-api` and `contract-management` are free for rows; the
    last one's extra `priority: 100` route has a key no row produces.
- **Subchart.** The umbrella chart pulls `decentralized-iam` 3.0.0 (not vendored). Step 2 must read its default
  `apisix.routes` and `vcverifier.registration.services` (`helm pull`) and carry any non-empty default as `base`
  elements, because Helm replaces a list whole.

### Decisions (to confirm when accepting this plan, recorded in ADR 0046)
1. **One answer, one table.** The table is the synthetic answer `access.policies.services` (question type
   `serviceTable`, declared under `access.policies.questions`, no `renders`).
   - Its value is a list of rows `{id, feature, address: {host, port, path?}, path, publicHost, scopes: [{name,
     credentials: [{type, format?, query?, issuers?}]}], removed?}`.
   - `id` is the verifier service id and the route `client_id`. `feature` is the seed's feature or `data.external`.
   - `address.path` is the in-cluster path prefix (ticket: "host/port/path prefix"), empty by default. When it is set,
     the protected route rewrites the public path onto it (decision 2, `rewrite`); the seeds leave it empty, so their
     routes match `k3s/provider.yaml`.
   - `publicHost` is the id of one of the hosts the table may use (decision 10), never a literal. A new ingress host is
     the Advanced section's (US-5.7), because the ingress host list is written by index.
   - `path` defaults to `/*`; otherwise it is `/<segments>/*`.
     `format` defaults to `jwt_vc_json`, and `query` to the kebab-cased type without
     `Credential` plus `-query`. `issuers` is `local` (default, the in-cluster TIL) or `any` (`"*"`).
   - The first scope is `defaultOidcScope`.
2. **Bundle `protectedServices:` holds the fan-out.** It has these parts:
   - `routes`: element templates per row. One is the discovery route, the other the protected route with
     openid-connect and opa.
   - `registration`: one element template for a `services` element.
   - `scope`, `credential` and `query`: sub-templates that Go composes into `oidcScopes.<name>`,
     `.credentials[]` and `.dcql.credentials[]`.
   - `query` is a map from format to template, because the dcql shape depends on the format and templates have no
     conditionals: `jwt_vc_json` writes `multiple: true` and `meta.type_values: [[<type>]]`, `dc+sd-jwt` writes
     `multiple: false` and `meta.vct_values: [<type>]` (both as in `k3s/provider.yaml`). Each query template owns
     `id`, `format`, `multiple` and `meta.*`. The row's `format` picks the template.
   - `rewrite`: a sub-template that Go merges into the protected route only when `address.path` is set (templates
     have no conditionals, as for `query`). It writes `plugins.proxy-rewrite.regex_uri:
     ["^{{ .row.pathPrefix }}/(.*)", "{{ .row.address.path }}/$1"]`, where `row.pathPrefix` is a derived row field:
     `path` without its trailing `/*`, empty for `/*`. Both paths are restricted to `[A-Za-z0-9._~/-]`, so they are
     regex-safe without escaping.
   - `hosts`: the allow-list of `host.*` foundation ids that rows may use as `publicHost` (decision 10).
   - Every constant lives in these templates: verifier node `verifier:3000`, OPA host and policy, `jwtInclusion`,
     `authorizationType: DEEPLINK`, `client_secret: unused` and the TIL URL.
   - `seeds`: one row per feature.
   Templates read answers (`{{ .host.verifier }}`) and row fields (`{{ .row.id }}`, `{{ .scope.name }}`,
   `{{ .credential.type }}`), and may template map keys (`"{{ .row.address.host }}:{{ .row.address.port }}": 1`).
   They gain one function, `trimSlash`, for `trustedParticipantsLists: ["{{ trimSlash .dataspace.tirAddress }}"]`.
   Go owns only the iteration (rows × scopes × credentials). The shape of a route is data.
3. **Element identity.**
   - The `lists:` table gains a composite key (`key: [host, uri, priority]`, where a missing field compares as empty)
     for `...apisix.routes`, and `key: id` for `...registration.services`.
   - Rows render through the existing keyed-element path (`composeLists`), so loaded routes with other keys are kept
     and base elements stay.
   - **Evidence is persisted.** The profile's `source` gains `written`: one entry `{list, key, sha256}` per table
     element of the source file that the tool regards as its own. `list` is `routes` or `services`, `key` the element
     key, `sha256` the hash of the element's canonical JSON (sorted keys) as it sits in the file, `each` leaves
     (`proxy_opts.*`, `ssl_verify: true`, decision 6) included. It holds hashes only, never values or secrets, like
     `source.sha256` (ADR 0025 amended; the field is optional, `format` stays 1). A loaded element is
     **tool-written** when `written` holds its list, key and hash. The render reads `p.Source.Written` itself, so the
     CLI's `renderProfile` (`render.Options{Overrides, Catalogue}`, unchanged) and every server endpoint decide the same
     way for the same profile and source file. There is no session-only baseline.
   - **Who records it.** `written` describes one file and changes only when the profile's source does:
     - When the server attaches a values file to the session profile (`POST /api/load`, which now takes the session
       profile, or opening a profile, which restores its source), it records every table element of the file whose
       hash is already in the profile's `written`, or that equals the **attach render**: the profile's effective rows
       rendered over its answers *as they stand at attach time*, with `each` leaves, through the same code path as the
       current render. Entries for elements no longer in the file are dropped. The result sits with the loaded slot,
       and save copies it into `source` next to `sha256` (`prepareProfile`). Without a role, or with no profile in the
       session, the attach render is empty.
     - US-7.1's write records the hash of every table element it writes when it points `source` at the written file.
     - Edits after the attach never change `written`: it says what the file holds, not what the profile now wants.
     - A per-element hash checks itself, so a source file edited on disk (the CLI's *source changed* warning) keeps
       the evidence for the elements still unchanged and loses it for the edited ones, which then count as hand edits.
   - The **seed render** (every seed rendered over the current answers, `each` leaves applied) is used for adoption
     only.
   - Every loaded element whose key is in the current render, or that `written` lists by key, falls in one of four
     cases:

     | Key in current render | Loaded element | Result |
     | --- | --- | --- |
     | yes | tool-written, or equal to the seed render | **adopted**: replaced by the row's current render |
     | yes | differs | **pinned** hand edit: written verbatim, row reported *kept* |
     | no | tool-written | **retired**: dropped from the output and listed in the render's `Retired` report |
     | no | key in `written`, hash differs | kept as loaded (hand edit at a key the table no longer writes), listed as a pin |

     Other loaded elements are untouched (`composeLists` keeps them, base elements stay).
   - **Retirement needs evidence.** Only `written` says that the tool wrote an element, so with an empty one (a
     hand-written file attached without a profile or role, or a file none of whose elements equal the attach render)
     nothing is ever retired: a loaded element equal to the seed render at a key the current render lacks (say the
     `tmf-api` registration of `k3s/provider.yaml` while `contract.tmforum` is off) is untouched. Seed equality only
     ever lets the table *replace* an element at a key it writes anyway. This keeps the ticket's rule that nothing
     the tool did not write is changed.
   - **Same result everywhere.** Because the evidence is in the profile, Stage 7 Review, `POST /api/render` and
     `dsc-config generate -p` retire, adopt and pin the same elements, including after a save and reopen: the reopened
     profile still lists the original file's elements, so the old elements of a renamed or toggled-off row are retired
     and not left next to the new ones.
   - **A referenced registration is never retired.** An openid-connect route that stays in the output but is not
     produced by the current render (an out-of-table route, a pinned or kept-as-loaded route) depends on the
     registration its `discovery` names: a URL on the current `host.verifier` with path
     `/services/<id>/.well-known/openid-configuration`. In `k3s/provider.yaml` the TPP `tpp-data-service` route uses
     `tmf-api` and the `mp-data-service-consent` route uses `data-service`. A registration that would be retired while
     such a route references it stays as loaded instead and is listed as a pin with the reason *referenced by route
     `<host> <uri>`*, so a table change never breaks a route the tool keeps. `client_id` is not a reference: with
     `bearer_only` + `use_jwks` APISIX validates against the discovery document only, and the tmf route in
     `k3s/provider.yaml` works with `client_id: contract-management`. One core function,
     `render.ServiceReferences` (route host, uri, service id), feeds both this exception and the rule
     `route-service-unregistered` (decision 7).
   - Retirement is what makes a change of a key input take effect after a reload: a new `domain.base` or
     `host.dataService`, a row's `path` or `id`, a deleted seed (`removed: true`), a feature toggled off, or
     `access.verification` off (decision 5). In each case the tool's own previous elements leave the file instead of
     staying next to the new ones; Review lists every retired element (service id, list, key) so the user sees what
     the file loses.
   - Adoption likewise makes a row edit, or a change of an input such as `host.verifier`, rewrite the elements.
   - A pinned row is reported *kept* (ADR 0044 §7 semantics) and Stage 6 shows it read-only with the reason: the
     loaded file holds a hand-written version of this service's route or registration. To let the table manage it
     again, the user removes those elements from the file and reloads it. This pinning is intended and ADR 0046
     says so.
4. **Seeds are derived rows; an edit is a stored row.**
   - The effective table is the bundle seeds of features that are on, overlaid by stored rows with the same `id`,
     plus stored own rows.
   - Seeds: `data.scorpio` gives `data-service` on `host.dataService` at `data-service-scorpio:9090`, and
     `contract.tmforum` gives `tmf-api` on `host.tmfApi` at `tm-forum-api-svc:8080`.
   - Each seed has one scope `default` whose credential is the seed's preferred type (`UserCredential`,
     `OperatorCredential`). There is no fallback to another data-space type, because which credential protects a
     service is a security choice the user makes. When the data space does not define the preferred type (or defines
     no types), the seed row is incomplete: it renders nothing (fail closed), the page is `incomplete`, and the error
     `service-credential-missing` blocks generate (decision 7), because the feature would otherwise ship unreachable
     with exit code 0. Stage 6 asks for a type from the picker. The user picks one (stored as an edit), deletes the
     seed, or turns the feature off.
   - A seed renders like a derived host (ADR 0033): this is the deliberate exception to "unanswered writes no key",
     because the routes are what make the feature reachable at all.
   - Deleting a seed row stores `{id, removed: true}`, so it is never silently re-added. *Reset* drops the stored row.
   - Toggling a feature off gates its rows (ADR 0044 §4) but never deletes the stored row, so on again restores the edit.
   - **No role, no table.** Without a role no feature has a state, and the render already writes no feature switch
     (`featureLeaves`, `render/features.go`). The table follows that rule. A role-less profile renders no seeds and no
     stored rows. Loaded routes and registrations stay untouched: the current render writes no table key, and
     a role-less attach records an empty `written`, so nothing is adopted, pinned or retired. `credentialType` stays silent. Role-less profiles (`host-collision-no-role`,
     `production-did-key`, the *no role* case of `TestGenerateFeatureSwitches`) therefore behave exactly as today.
5. **Gating.**
   - Every element of a row, routes and registration alike, carries `features: [access.policies, access.verification,
     <row.feature>]`. The registration also lies under `access.verification`'s keys (owner gate).
   - `access.policies` only `suggests` `access.verification`, so policies on with verification off is a valid profile.
     Its routes would point openid-connect `discovery` at a verifier that is not deployed and fail every request. The
     row therefore renders nothing (fail closed: no route, so APISIX does not expose the service at all), its state is
     `gatedOff` naming `access.verification`, and Stage 6 shows *off: enable Credential verification* with a link to
     Stage 5. A warning rule was considered and rejected: it would still ship routes that cannot work.
   - Own rows render only while `data.external` is on. The page offers *Add own service* only then, with a link to
     Stage 5.
6. **US-3.6 `each` targets also reach rendered elements.** `proxy_opts.*` and the CA's `ssl_verify: true` are written
   into every openid-connect route, generated or loaded, so a proxied provider matches `k3s/provider.yaml`. The tool
   still never writes `ssl_verify: false`.
7. **Rules.**
   - New kind `credentialType` with a `case`, field `answers.access.policies.services`, evaluated over the effective
     rows whose gates are on (row feature, `access.policies`, `access.verification`):
     - `case: unknown`, rule `service-credential-unknown` (error): a row's credential type is not among
       `dataspace.credentialTypes`. It is silent while that answer is unanswered (Stage 3 reports it, and
       `missing` covers the seeds).
     - `case: missing`, rule `service-credential-missing` (error): a seed row has no credential because the data
       space does not define its preferred type or defines no types (decision 4). It fires with credential types
       unanswered too, so an enabled seed can never silently render nothing. An error, not a warning: a generated
       file without the route of an enabled feature is broken, and every remedy (pick a type, delete the seed, turn
       the feature off) is one click away.
       - It is silent when the output already serves the seed. That is the case when a loaded registration with the
         seed's `id` is kept and an openid-connect route in the output references it (`render.ServiceReferences`).
         One example: `k3s/provider.yaml` loaded without a profile. `credentialTypes` cannot be back-derived there
         (US-3.3: no chart key), and its `data-service` elements are kept untouched (decision 3), so the feature is
         reachable and the rule's reason does not apply.
       - **User-visible change:** a role whose preset turns on `access.policies`, `access.verification` and a seeded
         feature (the `provider` preset: `data.scorpio` recommended) cannot generate until Stage 3 defines the
         seed's credential type, or the user picks another one, deletes the seed or turns the feature off. This is
         intended: before US-5.6 such a profile generated a provider whose Scorpio no route protected. The ADR's
         Consequences, the Stage 6 copy and the README (Step 6) say so.
   - New kind `serviceReference`, rule `route-service-unregistered` (warning, stage `configuration`): an
     openid-connect route in the output whose `discovery` names (decision 3, `render.ServiceReferences`) a service id
     that the output's `registration.services` does not hold. The message names the route's host and uri and the id.
     A warning, not an error: the route is hand-written, and the tool cannot tell whether the user meant it. With the
     retirement exception of decision 3 it fires only for a loaded file that lacks the registration in the first
     place, or when verification is off and the registrations are not written.
   - Bundle-time and type checks refuse a duplicate row `id`, two rows on the same `publicHost` (each host has exactly
     one discovery route), a `publicHost` outside `protectedServices.hosts` or on the host of a seed that is not
     removed (decision 10), a bad address host, port or path, a bad `path`, and an empty scope.
8. **Load.** There is no back-derivation of rows from a hand-written file in this story; loaded elements are
   adopted, pinned or retired per decision 3. A file the tool wrote (US-7.1), or one whose elements equal the attach
   render, is listed in the profile's `source.written`, so its row elements are adopted and later edits, renames,
   deletions and toggles take effect, in the GUI and the CLI alike and across a save and reopen. A file attached
   *without* its profile adopts only unedited seed elements; edited rows are pinned until recognition exists, and
   nothing is retired (decision 3), so after a key change the old elements stay next to the new ones and are listed
   as pins until the user removes them. Recognizing rows from a plain values file is a follow-up and is named in the ADR.
9. **Scope edges.**
   - The ODRL-PAP `GENERAL_ORGANIZATION_DID` env element becomes a `did.value` element target (`lists:` entry
     `...odrl-pap.additionalEnvVars`, key `name`), gated on `access.policies`.
   - The BAE SIOP client id is relabelled US-5.7 in the exclusion table.
   - Routes of DSP, DCP, IdentityHub, data-space-configuration, TPP, consent, vault and management stay outside the
     table and stay excluded, each row naming its owning story. The TPP and consent routes reference table
     registrations; decision 3 keeps those registrations and decision 7 warns about a reference nothing registers.
10. **Public hosts: a deliberate limit until US-5.7.**
    - A row's public host has to be free: each row writes the host's `/.well-known/openid-configuration` route, and a
      host that already serves an out-of-table route (DSP's own discovery route on `host.dsp`, for instance) would get
      a second one. The bundle therefore lists the hosts rows may use in `protectedServices.hosts`, an allow-list:
      `host.dataService`, `host.tmfApi`, `host.contractManagement` (Facts). A host added to the bundle later is refused
      until someone puts it on the list.
    - A seed's host stays reserved to that seed while the seed is not `removed`, toggled off included, so turning the
      feature back on never collides with an own row. An own row may therefore use `host.contractManagement`, and the
      host of a removed seed. In practice that is one own service on the chart's default hosts.
    - Owning new ingress hosts was considered and deferred. The table would have to append to `...ingress.hosts`,
      which the `host.*` foundations write by index and US-5.7's Advanced section extends. Doing it here would give
      the list two owners. Once US-5.7 adds hosts, they become selectable by joining the allow-list; the row shape
      does not change.
    - ADR 0046 records the limit. Stage 6 says it next to *Add own service* ("Own services need a free public host;
      more hosts come with the Advanced section"), and *Add own service* is disabled with that reason when no allowed
      host is free.

## Steps

### Step 1: ADR 0046 and design docs
Document the decisions before code.
- Add `doc/adr/0046-config-tool-protected-services.md` in the ADR 0044/0045 format (Context, Decision §1–§10 as
  above, Consequences, Alternatives). The alternatives are per-row synthetic answers, Go-coded route shape, a
  literal public host, a `name`-keyed route list, which would add leaves `k3s/provider.yaml` lacks, pinning every
  differing loaded element (which would silently drop edits to a row the tool itself generated), keeping loaded
  elements at keys the table no longer renders (stale routes after a rename or delete), a session-only baseline
  (`Options.Baseline`: the CLI and a reopened profile would not retire, so Review and `generate` would disagree and
  stale elements would return after a save and reopen), storing the baseline's rows and answers in the profile
  (re-rendered under a later bundle revision they would no longer match the file, so every element would look
  hand-edited; hashes of what the file holds do not drift), comparing without the `each` leaves (every proxied
  route would count as a hand edit), retiring against the seed render without evidence (it would drop elements
  the tool never wrote), retiring a registration that a kept
  route references, `client_id` as a reference, a warning instead of an error for a seed without a credential,
  `service-credential-missing` firing although a loaded file already serves the seed, seeds without a role,
  a warning rule instead of gating rows on `access.verification`, and letting the table own new ingress hosts (two
  owners of `...ingress.hosts`, decision 10). Consequences state the own-service limit of decision 10 and the
  blocking `service-credential-missing` for Provider profiles without credential types (decision 7). Amend ADR 0025
  (`source.written`), ADR 0032 (who seeds `trustedParticipantsLists`), ADR 0035 (`each` on rendered elements) and ADR 0044 (§3 seed exception).
  Add the ADR to the index in `doc/adr/README.md`.
- Update `doc/config-tool/FEATURE_MODEL.md`:
  - the *Configuring a feature* question table (`access.policies` → protected services table; `data.external` →
    rows on the Policy enforcement page);
  - the sentence "policies and protected services (US-5.6) … come later";
  - the cross-cutting exclusion counts, which state what US-5.6 now writes.
- Add an `S6c — Feature configuration: policy enforcement` sketch to `doc/config-tool/MOCKUPS.md`: a table with the
  columns service, in-cluster address (host, port, path prefix), public host and path, credentials (picker), and
  row states seeded / edited / kept / gated off. Add *Add own service* with the free-host note of decision 10, its
  disabled state, and *Reset*. Add its ToC entry.
- Acceptance: `.github/scripts/check-links.sh` passes, and the anchors and doctoc ToCs are updated
  (`doc/README.md` if a heading is added there).

### Step 2: Model: `serviceTable` answer, `protectedServices:` bundle section, composite list keys
Extend `config-tool/internal/model` and the bundle data. No render changes yet.
- New question type `serviceTable` (`questions.go`), allowed only without `renders`/`default`/`inheritsFrom`, and a
  type check `checkServiceTable` next to `checkCredentialTypes` (`foundations.go`). The check covers row shape,
  unique `id`, unique `publicHost`, `publicHost` in `protectedServices.hosts` and not the host of a seed that is not
  `removed`, port 1–65535, a DNS-1123 subdomain host (`svc`, `svc.ns`, `svc.ns.svc.cluster.local`; ADR 0046 § 1),
  `address.path` empty or `/<segments>` without a trailing `/`, `path` `/*` or `/<segments>/*` (both over
  `[A-Za-z0-9._~/-]`), a non-empty `scopes` and non-empty `credentials`, and `format` in {`jwt_vc_json`, `dc+sd-jwt`}. Put the format names, default path `/*` and the `-query` suffix in named constants.
- New `Bundle.ProtectedServices` (`yaml:"protectedServices"`, new file `model/services.go`). Compile it in
  `readBundle` after `lists` and before `questions`:
  - templates are parsed with the reserved row refs `row.*`, `scope.*` and `credential.*`;
  - map-key templates are allowed only here;
  - `trimSlash` is added to the template func map;
  - every answer a template references must exist;
  - every seed `feature` must exist and the seed rows must pass `checkServiceTable`;
  - `query` must hold exactly one template per allowed format constant;
  - `rewrite` may reference only `row.pathPrefix` and `row.address.path`;
  - every `hosts` entry must be a foundation whose targets write `...apisix.ingress.hosts[i]`, and every seed's
    `publicHost` must be on it;
  - the route and registration list paths must be declared in `lists:`;
  - the owners and gating of the element paths are set as for element targets (`setOwners`).
- `lists:` entries gain a composite key: `List.Key` accepts a string or a list, and existing entries stay valid.
  Update `checkElements` and element matching accordingly.
- `model/10.16.0/bundle.yaml`:
  - add `lists:` rows for routes (`key: [host, uri, priority]`) and `registration.services` (`key: id`), with `base`
    from the `decentralized-iam` 3.0.0 defaults if any (check with `helm pull` and record the finding in a bundle comment);
  - add the `protectedServices:` section with templates (including `rewrite`), the `hosts` allow-list and the two
    seeds from the Facts;
  - add the `access.policies` question `services` (type `serviceTable`, label and help from the MOCKUPS wording);
  - add the `...odrl-pap.additionalEnvVars` list row and a `did.value` element target
    `GENERAL_ORGANIZATION_DID` with `features: [access.policies]`;
  - document the new section in the header comment;
  - bump `revision` to 38.
- Table-driven tests in `internal/model`: valid and invalid tables (every refusal above), compile errors for a bad
  template or ref, an undeclared list, an unknown seed feature, a missing or unknown `query` format, a `hosts`
  entry that is not an APISIX host, a seed host off the list, and composite-key parsing.
  Existing bundle tests stay green.
- Acceptance: `go test ./internal/model/...` and `make lint` pass, and the bundle loads.

### Step 3: Render both outputs per row; acceptance against `k3s/provider.yaml`
Implement decisions 3–6 in `config-tool/internal/render`.
- New `render/services.go`:
  - `EffectiveServices(b, p)` returns the seeds of on-features overlaid by stored rows, minus `removed`, each tagged
    `seeded`/`edited`/`own`.
  - Rows whose feature gate is off are skipped as in ADR 0044 §4.
  - Each row expands into keyed elements (routes and the registration, with scopes and credentials composed from the
    sub-templates; the row's `format` picks the `query` template, and `rewrite` is merged only when
    `address.path` is set). These feed `composeLists`, so loaded elements with
    other keys are kept. One function renders a profile's rows into elements *with* its `each` leaves applied; it
    produces the current render, the seed render and the attach render (decision 3). The four cases of decision 3
    are decided against the current render, the seed render and `p.Source.Written`: adopt, pin (reported through
    `render.Pins`), retire (dropped, reported in a new `Result.Retired` list of service id, list path and key) and
    keep-as-loaded. Retirement runs only for elements `written` lists, and skips a registration that
    `ServiceReferences(output)` reports for a route the current render does not produce; that registration is
    pinned with the referencing route as its reason.
  - `ServiceReferences(tree, verifierHost)` lists the openid-connect routes of a rendered tree with the service id
    their `discovery` names (the `/services/<id>/` segment of a URL on `verifierHost`; other discovery hosts are
    ignored).
  - `profile.Source` gains `Written []WrittenElement` (`list`, `key`, `sha256`; omitted when empty). `Validate`
    accepts `list` in {`routes`, `services`} and a 64-hex `sha256`, and refuses duplicate `(list, key)` pairs. Core
    `render.ElementHash` (canonical JSON, sorted keys) and `render.Written(b, p, loaded)` compute the entries for an
    attach (decision 3: prior entries still in the file plus elements equal to the attach render). `render.Options`
    gains nothing: `Render` reads `p.Source.Written`, so `internal/cli` `renderProfile` stays as it is.
  - Provenance names the answer `access.policies.services` and the row id.
- `eachLeaves` also applies to the rendered route elements (decision 6), and composition order puts elements first,
  then `each`. The adoption comparison uses elements after `each` on both sides, so it never sees a half-built route.
- `internal/render/provider_test.go`:
  - add a fixture table of three rows (data-service with its 3 scopes, the `legal` one with format `dc+sd-jwt`,
    tmf-api, own `contract-management`) plus `dataspace.credentialTypes`, `dataspace.tirAddress` and the proxy answers,
    and assert the rendered routes and registrations leaf-by-leaf against `k3s/provider.yaml`, including `multiple`
    and `meta.type_values`/`meta.vct_values` of both formats;
  - narrow the US-5.6 exclusion rows to the elements no row renders, matched by element key and not by index
    (DSP, DCP, IdentityHub, dsconfig, TPP, consent, vault, management, the contract-management `priority: 100` route,
    the BAE and DSP registrations), each relabelled to its owning story;
  - add explicit exclusion rows with reasons for the leaves the tool deliberately does not write: `ssl_verify: false`
    (ADR 0035), the tmf route's `client_id: contract-management` irregularity, the `legal` scope's dcql `claims`
    (US-5.5), and the registration `job.*` keys (US-5.7);
  - the stale-row check must stay active;
  - drop the ODRL-PAP exclusion, now a target;
  - assert `protectedServices.hosts` against the file: every allowed host carries no route outside the fixture's rows
    at a row key, and every other APISIX host carries at least one such route, so the allow-list cannot drift from
    the routes it protects.
- New table-driven tests (`render/services_test.go`):
  - seeds appear when the feature is on and vanish when it is off;
  - **toggling `data.scorpio` off and on keeps an edited `data-service` row**, at profile level and in the rendered
    output;
  - `removed` is honoured;
  - own rows render only with `data.external` on;
  - an own row with `address.path: /api` and `path: /*` writes `regex_uri: ["^/(.*)", "/api/$1"]`, one with
    `path: /v1/*` writes `["^/v1/(.*)", "/api/$1"]`, and one without `address.path` writes no `proxy-rewrite`;
  - an own row on `host.dataService` is refused while the `data-service` seed is on or toggled off, and accepted
    once it is `removed`;
  - with `access.policies` on and `access.verification` off, a row renders neither routes nor registration and is
    `gatedOff` naming `access.verification`;
  - **round trip** (table-driven, every case run once bare and once with the proxy and private-CA answers set, so the
    loaded routes carry `proxy_opts.*`/`ssl_verify: true`): render with the data-service row, attach that output as
    the source of the same profile (which records `written`), save and decode the profile again, then apply one
    change. Nothing is pinned and the row is not *kept* in any case:
    - add the `legal` scope: the new registration scope and the route are written;
    - change `host.verifier`: the discovery URL is rewritten;
    - change `host.dataService`: routes on the new host are written, the old-host routes are retired;
    - rename the row `id`: the old registration is retired;
    - delete the seed (`removed: true`): its routes and registration are retired;
    - toggle `data.scorpio` off: its elements are retired; on again: they are back with the edited row;
    - turn `access.verification` off: routes and registration are retired;
  - a hand-edited loaded element at a key the table no longer renders stays verbatim and is listed as a pin, not
    retired;
  - a hand-edited loaded route (its hash is not in `written`) is pinned, stays verbatim and makes the row *kept*;
  - with an empty `written`, a loaded element equal to the seed's render is adopted, an edited one is pinned;
  - with an empty `written`, nothing is retired: with `contract.tmforum` off, and again with `access.verification` off,
    loading `k3s/provider.yaml` keeps its `tmf-api` registration and routes verbatim and `Result.Retired` is empty;
  - a referenced registration is kept: with `written` recorded, a loaded TPP-style route on `host.tppDataService` whose
    discovery names `tmf-api`, then `contract.tmforum` toggled off: the `tmf-api` routes are retired, the
    registration stays, is listed as a pin naming the TPP route, and is not in `Retired`. The same for deleting the
    `data-service` seed and for renaming it, with a consent-style route that references `data-service`;
  - `ServiceReferences` (table-driven): discovery on the verifier host is a reference, one on another host is not,
    a `client_id` alone is not, a route without openid-connect is not;
  - no seed renders without credential types, nor when the data space lacks the seed's preferred type (no fallback
    to another type);
  - without a role (decision 4) nothing renders: no seed and no stored own or edited row. A loaded
    `k3s/provider.yaml` keeps its routes and registrations verbatim, and `Retired` stays empty, and a role-less attach
    records an empty `written`;
  - `render.Written` (table-driven): an element equal to the attach render is recorded, a prior entry whose element is
    still in the file is kept, one whose element is gone or changed is dropped, and a role-less profile records none;
  - no secret value appears in output.
- Acceptance: `go test ./internal/render/...` passes, including the provider test.

### Step 4: L2 rules `credentialType` and `serviceReference`, page status and kept rows
- `internal/model/checkrules.go`: two new kinds (standalone, with bundle-time validation):
  - `CheckRule.CredentialType` with `case` `unknown|missing` (named constants), whose field must be a `serviceTable`
    answer;
  - `CheckRule.ServiceReference`, which takes no fields.
- `internal/check`: evaluators in a new `check/services.go`, wired into the `Evaluate` switch:
  - `credentialType` iterates `render.EffectiveServices` (rows whose gates are on). `unknown` reports one error per
    unknown type, naming the row id and the type. `missing` reports one error per seed row without a credential,
    naming the row id, the feature and the preferred type. It skips a seed whose id the render result holds as a
    kept registration that `render.ServiceReferences` shows a route referencing (decision 7). Both cases are
    empty without a role (decision 4).
  - `serviceReference` runs `render.ServiceReferences` over the render result and reports one warning per route
    whose service id is not registered in the output.
- Bundle rules (stage `configuration`, a doc link each), revision bump in the same commit if step 2's has merged:
  - `service-credential-unknown`: severity `error`, message with `{{ .service }}` and `{{ .type }}`;
  - `service-credential-missing`: severity `error`, message with `{{ .service }}`, `{{ .feature }}` and
    `{{ .type }}`;
  - `route-service-unregistered`: severity `warning`, message with `{{ .host }}`, `{{ .uri }}` and
    `{{ .service }}`.
- `internal/configuration`: the services question counts as answered when a stored row exists and as kept when a row
  is pinned by a loaded element (decision 3: a hand edit, not a tool-written element). The `Page` gains
  `Services []ServiceRow` (effective rows with state `seeded|edited|own|kept|gatedOff`) so that Stage 6 and Review show exactly what renders (ADR 0044 §5). A seed row
  without a credential, including one whose preferred type the data space lacks, makes the page `incomplete`.
- Tests (table-driven):
  - the rule fires for a row requiring `MarketplaceCredential` when the data space only defines
    `MembershipCredential`, `UserCredential`;
  - it is silent when the type is added, the row's feature is off, or credential types are unanswered;
  - it blocks `generate` (error);
  - `service-credential-missing` fires, blocks `generate` and names the row, once with `dataspace.credentialTypes`
    unanswered and once with a data space defining only `MembershipCredential` (no `UserCredential` for the
    `data-service` seed); it is silent once a type is picked, the seed is `removed`, `data.scorpio` is off, or
    `access.verification` is off (the row is `gatedOff` instead);
  - `service-credential-missing` is silent with `role: provider` and no credential types when the loaded file is
    `k3s/provider.yaml` (kept `data-service` registration and a referencing route). It fires when the loaded file
    holds the registration but no route referencing it. It is silent for a role-less profile (decision 4);
  - **existing tests that pin a non-blocking generate for a provider with `data.scorpio` on** gain
    `dataspace.credentialTypes: [{type: UserCredential}]`. Each one keeps asserting what it asserts today. The
    affected fixtures and tests (checked on `ticket-142/work`) are:
    - `internal/cli/testdata/tir-address-seeded.dscprofile.yaml`, used by `TestGenerateTIRAddressForVerification`
      (*seeded answer*);
    - `internal/cli/testdata/java-memory-limit.dscprofile.yaml`, used by `TestGenerateFeatureSwitches`
      (*provider preset*). The *Scorpio off* and *no role* cases stay green without the change, and its header
      comment gains the credential type next to the TIR address;
    - `internal/check/testdata/verification-on.dscprofile.yaml`, used by `check_test.go` (the TIR-rule table that
      wants no findings or exactly one) and `certmanager_test.go`;
    - the `verificationProfile` helper in `internal/server/render_test.go`, used by `TestRenderTIRAddressFinding`
      (exact findings list), `TestOpenedProfilePassesTIRRule` (`profile_test.go`, wants none) and
      `dataspace_test.go`.
    The blocking tests (`tir-address-missing`, `host-collision`) assert with `Contains`, so they stay green. Step 4
    runs `go test ./...` and fixes any further exact-findings assertion the same way, never by weakening the rule;
  - `route-service-unregistered` warns for a loaded TPP-style route whose discovery names `tmf-api` when the
    loaded file has no `tmf-api` registration, is silent while the registration is written or kept (decision 3),
    and ignores a discovery URL on another host; it never blocks `generate`;
  - the page status and row states are correct for each case, including `gatedOff` naming `access.verification`
    when policies are on and verification is off.
- Acceptance: `go test ./...` and `make lint` pass.

### Step 5: Server API and Stage 6 table UI
- `internal/server/configuration.go`:
  - `GET /api/configuration` includes the `serviceTable` question with the selectable `publicHost` foundations
    (the allow-list: id, label, resolved host, and whether a seed holds it) and the seed definitions;
  - `POST /api/configuration` returns `Page.Services`;
  - `POST /api/render` and the check findings already carry the answer; `POST /api/render` also returns
    `Result.Retired`, which the Review stage lists next to the pins.
  Add handler tests (token required, no side effects).
- Evidence (decision 3): `POST /api/load` takes the session profile (optional) and stores `render.Written` for the
  loaded file with the slot; opening a profile computes it for the restored source from the profile's stored
  `written`; `prepareProfile` copies the slot's entries into `source.written` on save. Handler tests: the
  reload-then-edit round trip, and a save, reopen and edit that still retires the old elements.
- **CLI and server agree.** A test in `internal/cli` renders the same profile and source file through
  `renderProfile`'s path and through `POST /api/render` and asserts the same routes, registrations, pins and
  `Retired`, for the unchanged profile, after `contract.tmforum` is toggled off and after the `data-service` row is
  renamed. `renderProfile` keeps passing `render.Options{Overrides, Catalogue}` only.
- UI:
  - Add `ui/src/stages/ServicesTable.tsx` (one-line JSDoc), used by `QuestionField` for type `serviceTable` on the
    `access.policies` page. Columns: service id, in-cluster address (host, port, path prefix), public host (select
    over the free allowed hosts) and path, scopes with credential types.
  - Credential types come from a multi-select over the `dataspace.credentialTypes` answer only, never free text,
    with a link to Stage 3 when it is empty. Format is a select.
  - Row badges: *seeded*, *edited* with *Reset*, *kept from loaded file* (read-only, with the reason and how to
    hand it back to the table: remove the elements from the file and reload), *off: enable <feature>* (the row's
    feature or Credential verification). Delete
    on a seed stores `removed`. *Add own service* appears only while `data.external` is on, and is disabled with the
    decision 10 reason when no allowed host is free.
  - Inline findings for `service-credential-unknown`, `service-credential-missing` and the type-check errors;
    `route-service-unregistered` shows on Review. Review lists a registration kept for a referencing route with
    that reason, next to the pins.
  - Reuse the table patterns of `CredentialTypesField` (`DataSpacePanel.tsx`) and the focus-trapped
    `ConfirmDialog` for deleting a seeded row.
  - The `data.external` page shows a pointer to the Policy enforcement table.
- Vitest/RTL tests:
  - add, edit and reset rows;
  - the picker only offers data-space types;
  - the toggle-off row stays in state;
  - the removed seed is not re-added;
  - the kept row is read-only;
  - *Add own service* is disabled once the free host is taken.
- Acceptance: `make ui`, `make test` (Go + `npm test`) and `make lint` pass.

### Step 6: Docs, AGENTS.md and full verification
- Add a US-5.6 section to `config-tool/README.md` (the table, seeds, gating, the rule, kept rows). It states the
  user-visible change of decision 7: a Provider cannot generate until Stage 3 defines the seeds' credential types,
  or the seeds are edited, deleted or turned off. Turn the
  FEATURE_MODEL / USER_JOURNEY Stage 6 text from design to shipped. Add a `doc/release-notes` entry only if the
  config-tool section has one.
- In `AGENTS.md`, change the US-5.6 line from *planned* to *shipped* and correct any facts that changed during
  implementation (keys, file names, revision). The line also names, in the same terse style, the mechanisms other
  stories meet in render: the `serviceReference` warning rule; `source.written` (persisted per-element hashes, read by
  `Render`, so CLI and server agree) with adopt/pin/retire and `Result.Retired`; the `protectedServices.hosts`
  allow-list (own rows limited until US-5.7); `each` targets reaching rendered elements; and "no role, no table".
- Run `make ui && make build && make test && make lint` in `config-tool/`, plus `.github/scripts/check-links.sh`.
  Fix whatever fails.
- Acceptance: every check in the ticket's Acceptance list passes, and `k3s/provider.yaml` is unchanged.
