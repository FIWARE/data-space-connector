# 0046 - One table of protected services renders both the APISIX routes and the verifier registrations, and retires only what the profile says the tool wrote

**Status:** Accepted
**Date:** 2026-12-08
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#protected-services)
**Amends:** [ADR 0025](0025-config-tool-profile.md) (§ 1, § 2), [ADR 0032](0032-config-tool-data-space-parameters.md) (§ 1,
§ 2), [ADR 0035](0035-config-tool-proxy-and-private-ca.md) (§ 4), [ADR 0044](0044-config-tool-feature-configuration.md) (§ 3)

## Context

US-5.6 (#142) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md). A provider protects each service twice: an
APISIX route under `decentralizedIam.odrlAuthorization.apisix.routes` runs openid-connect and OPA in front of it, and
an element of `decentralizedIam.vcAuthentication.vcverifier.registration.services` tells the verifier which credentials
the service accepts. The two lists must agree on the service id, the verifier host and the path, and today a user edits
them separately. The `access.policies` Stage 6 page should hold one table of services from which both are written.
Services the chart deploys (Scorpio, the TMForum API) should be pre-filled, own services added by in-cluster address.

What the tool had before this story:

- Keyed list elements with literal keys, the `lists:` table and per-element `each` targets
  ([ADR 0035](0035-config-tool-proxy-and-private-ca.md)). The `lists:` table has no entry for routes or registration
  services, and `each` writes `proxy_opts.*` and `ssl_verify` only into loaded openid-connect routes.
- Feature questions compiled into synthetic answers, gated by the role's feature state
  ([ADR 0044](0044-config-tool-feature-configuration.md)), and pins of a loaded file reported in one list
  ([ADR 0045](0045-config-tool-inherited-fields.md)).
- The list answer `dataspace.credentialTypes` with no targets ([ADR 0032](0032-config-tool-data-space-parameters.md)).
- An acceptance test, `internal/render/provider_test.go`, that excludes the routes' hosts (18), the registrations'
  `trustedParticipantsLists` (8), the openid-connect `discovery` and the ODRL-PAP `GENERAL_ORGANIZATION_DID` as
  US-5.6's.

Helm replaces a list whole, and both lists also hold elements no table row produces: in `k3s/provider.yaml` 12 of the
18 route hosts belong to routes for DSP, DCP, IdentityHub, TPP, consent, Vault and the management APIs, or to the
hand-written `priority: 100` route on `contract-management` (the 19th route, the data space configuration's, has no
host), and the registrations of
`tpp-service`, `bae` and `dsp` serve them. A loaded file may hold hand edits of the table's own elements. The story
therefore has to decide which loaded element the table may replace or drop, and the profile never copies the file's
content ([ADR 0025](0025-config-tool-profile.md)).

## Decision

### 1. One answer holds the table

The table is the synthetic answer `access.policies.services`, a question of the new type `serviceTable` declared under
`access.policies.questions`, without `renders`, `default` or `inheritsFrom`. Its value is a list of rows:

```yaml
- id: data-service                 # verifier service id and route client_id
  feature: data.scorpio            # a seed's feature, or data.external for an own service
  address: {host: data-service-scorpio, port: 9090, path: ""}   # in-cluster; path is a prefix
  path: /*                         # public path, /* or /<segments>/*
  publicHost: host.dataService     # a host foundation id, never a literal
  scopes:
    - name: default                # the first scope is defaultOidcScope
      credentials:
        - type: UserCredential
          format: jwt_vc_json      # default; or dc+sd-jwt
          query: user-query        # default: kebab-cased type without Credential, plus -query
          issuers: local           # default: the in-cluster TIL; or any ("*")
  removed: false                   # true deletes a seed (§ 4)
```

`address.host` is a DNS-1123 subdomain (lower-case alphanumerics, `-` and `.`, at most 253 characters, each label at
most 63), so a service in another namespace is written `svc.ns` or `svc.ns.svc.cluster.local`; a single label names a
Service in the release's namespace. `address.port` is 1–65535.

`address.path` is empty by default. When it is set, the protected route rewrites the public path onto it (§ 2,
`rewrite`). Both paths are restricted to `[A-Za-z0-9._~/-]`, so they are regex-safe without escaping. A new ingress
host is the Advanced section's (US-5.7), because the ingress host list is written by index (§ 10).

### 2. The fan-out is bundle data

The bundle gains `protectedServices:`. Go owns only the iteration over rows, scopes and credentials; the shape of a
route and a registration is data:

| Part | Holds |
|---|---|
| `routes` | Element templates per row: the discovery route (`/.well-known/openid-configuration` proxied to the verifier with a proxy-rewrite onto `/services/<id>/…`) and the protected route (openid-connect with `bearer_only`, `use_jwks`, `client_secret: unused`, plus `opa`) |
| `registration` | The template of one `services` element, and `enabled`: the verifier's registration switch `decentralizedIam.vcAuthentication.vcverifier.registration.enabled`. Only the vcverifier subchart declares it (default `false`), and without it the chart registers nothing, so the render writes it `true` whenever a registration element renders. Nothing else may write it, and its owner must be the registration list's |
| `scope`, `credential` | Sub-templates composed into `oidcScopes.<name>` and `.credentials[]` |
| `query` | One template per format, because the dcql shape depends on it and templates have no conditionals: `jwt_vc_json` writes `multiple: true` and `meta.type_values: [[<type>]]`, `dc+sd-jwt` writes `multiple: false` and `meta.vct_values: [<type>]`. The row's `format` picks one |
| `rewrite` | Merged into the protected route only when `address.path` is set: `plugins.proxy-rewrite.regex_uri: ["^{{ .row.pathPrefix }}/(.*)", "{{ .row.address.path }}/$1"]`, where `row.pathPrefix` is `path` without its trailing `/*` (empty for `/*`) |
| `hosts` | The allow-list of `host.*` foundation ids a row may use as `publicHost` (§ 10) |
| `verifierHost` | The answer whose value is the URL host of the protected route's `discovery` template (`host.verifier`). The bundle check refuses a template that puts any other value there, or whose path, like the discovery route's `proxy-rewrite.uri`, is not `/services/{{ .row.id }}/.well-known/openid-configuration` (`model.DiscoveryPathPrefix`/`DiscoveryPathSuffix`, which render also matches against). `render.ServiceReferences` reads a route's service id from a discovery URL on that host (§ 3, § 7), so no foundation id is hard-coded in Go |
| `seeds` | One row per feature (§ 4) |

Every constant lives in these templates: the verifier node `verifier:3000`, the OPA host and policy, `jwtInclusion`,
`authorizationType: DEEPLINK`, `client_secret: unused` and the TIL URL. Templates read answers (`{{ .host.verifier }}`)
and the reserved row refs `row.*`, `scope.*` and `credential.*`, and only here may a template produce a map key
(`"{{ .row.address.host }}:{{ .row.address.port }}": 1`). They gain one function, `trimSlash`, for
`trustedParticipantsLists: ["{{ trimSlash .dataspace.tirAddress }}"]`: `k3s/provider.yaml` writes the TIR address with a
trailing `/` in `tirAddress` and without it in the lists.

### 3. Loaded elements are adopted, pinned or retired on persisted evidence

**Identity.** The `lists:` table gains a composite key, `key: [host, uri, priority]` (a missing field compares as
empty), for `...apisix.routes`, and `key: id` for `...registration.services`. Rows render through the keyed-element path
of ADR 0035, so loaded routes with other keys and the base elements stay.

**Evidence.** The profile's `source` gains `written`: one entry `{list, key, sha256}` per element of the source file
that the tool regards as its own. `list` is `routes` or `services`, `key` the element key, and `sha256` the hash of the
element's canonical JSON (sorted keys) as it sits in the file, `each` leaves (§ 6) included. It holds hashes only, like
`source.sha256`; the field is optional and `format` stays 1. A loaded element is **tool-written** when `written` holds
its list, key and hash. `render.Render` reads `p.Source.Written` itself, so the CLI (`render.Options` unchanged) and
every server endpoint decide the same for the same profile and file.

**Who records it.** `written` describes one file and changes only when the profile's source does:

- Attaching a values file to the session profile (`POST /api/load`, which now takes the session profile, or opening a
  profile, which restores its source) records every table element of the file whose hash `written` already holds, or
  that equals the **attach render**: the profile's effective rows rendered over its answers as they stand at attach
  time, with `each` leaves, through the same code path as the render. Entries for elements no longer in the file are
  dropped. Save copies the result into `source` next to `sha256`. Without a role, or without a profile in the session,
  the attach render is empty.
- Reading the same file again under another root (Review's root picker, `POST /api/load?reread`) is not a new
  attach: the server keeps the entries it already holds for those bytes, minus the elements the new root no longer
  shows. When the attach render fails, opening a profile likewise keeps its stored entries still in the file.
- US-7.1's write records every table element it writes when it points `source` at the written file.
- Edits after the attach never change `written`: it says what the file holds, not what the profile now wants.
- A per-element hash checks itself. After the file is edited on disk, the unchanged elements keep their evidence and
  the edited ones count as hand edits.

The **seed render** (every seed over the current answers, `each` leaves applied) is used for adoption only. Every loaded
element whose key is in the current render, or that `written` lists by key, falls in one of four cases:

| Key in current render | Loaded element | Result |
| --- | --- | --- |
| yes | tool-written, or equal to the seed render | **adopted**: replaced by the row's current render |
| yes | differs | **pinned** hand edit: written verbatim, the row reported *kept* |
| no | tool-written | **retired**: dropped from the output and listed in `Result.Retired` |
| no | key in `written`, hash differs | kept as loaded, listed as a pin |

Other loaded elements are untouched. A second loaded element at a key the table writes is retired only when `written`
holds it, and is otherwise kept as loaded and listed as a pin. A list the table composes is written whole
(`Tree.Replaced`): its leaves are the final list, kept loaded elements included at their new indices, so no loaded node
of a shifted or shortened element survives the overlay the checks and the writer read.

- **Retirement needs evidence.** With an empty `written` (a hand-written file attached without a profile or role, or a
  file none of whose elements equal the attach render) nothing is retired. A loaded element equal to the seed render at
  a key the current render lacks, say the `tmf-api` registration of `k3s/provider.yaml` while `contract.tmforum` is off,
  is untouched. Seed equality only lets the table replace an element at a key it writes anyway, so nothing the tool did
  not write is changed.
- **Retirement makes key changes take effect.** A new `domain.base` or `host.dataService`, a row's new `path` or `id`,
  a removed seed, a feature turned off or `access.verification` off (§ 5) drops the tool's previous elements instead of
  leaving them next to the new ones. Review lists every retired element (service id, list, key). Adoption likewise
  makes a row edit, or a new `host.verifier`, rewrite the elements.
- **Same result everywhere.** Stage 7 Review, `POST /api/render` and `dsc-config generate -p` retire, adopt and pin the
  same elements, also after a save and reopen.
- **A referenced registration is never retired.** An openid-connect route that stays in the output but is not
  produced by the current render depends on the registration its `discovery` names: a URL on the current
  `host.verifier` with path `/services/<id>/.well-known/openid-configuration`. In `k3s/provider.yaml` the TPP
  `tpp-data-service` route uses `tmf-api` and the `mp-data-service-consent` route uses `data-service`. A registration
  that would be retired while such a route references it stays as loaded and is listed as a pin with the reason
  *referenced by route `<host> <uri>`*. `client_id` is not a reference: with `bearer_only` and `use_jwks` APISIX validates
  against the discovery document only, and the tmf route of `k3s/provider.yaml` works with `client_id:
  contract-management`. One core function, `render.ServiceReferences` (route host, uri, service id), feeds both this
  exception and the rule `route-service-unregistered` (§ 7).
- **A pinned row is kept.** It is reported *kept* (ADR 0044 § 7) and Stage 6 shows it read-only with the reason: the
  loaded file holds a hand-written version of this service's route or registration. To let the table manage it again,
  the user removes those elements from the file and loads it again. This pinning is intended.

### 4. Seeds are derived rows; an edit is a stored row

The effective table is the bundle seeds of the features that are on, overlaid by stored rows with the same `id`, plus
the stored own rows.

| Feature | Seed `id` | `publicHost` | `address` | Credential of scope `default` |
|---|---|---|---|---|
| `data.scorpio` | `data-service` | `host.dataService` | `data-service-scorpio:9090` | `UserCredential` |
| `contract.tmforum` | `tmf-api` | `host.tmfApi` | `tm-forum-api-svc:8080` | `OperatorCredential` |

- A seed's credential is its preferred type, with no fallback to another data-space type: which credential protects a
  service is a security choice the user makes. When the data space does not define the preferred type, or defines no
  types, the seed row is incomplete: it renders nothing (fail closed), the page is *incomplete*, and the error
  `service-credential-missing` (§ 7) blocks generate. Stage 6 asks for a type from the picker; the user picks one
  (stored as an edit), deletes the seed or turns the feature off.
- A seed renders like a derived host ([ADR 0033](0033-config-tool-pinned-hosts.md)). This is the deliberate exception
  to "an unanswered question writes no key" (ADR 0044 § 3), because the routes are what make the feature reachable.
- Deleting a seed row stores `{id, removed: true}`, so it is never silently added again. *Reset* drops the stored row.
- Turning a feature off gates its rows (ADR 0044 § 4) but never deletes the stored row, so turning it on again restores
  the edit.
- **No role, no table.** Without a role no feature has a state, and the render writes no feature switch
  (`render/features.go`). A role-less profile renders no seeds and no stored rows; the attach records an empty
  `written`, so loaded routes and registrations are neither adopted, pinned nor retired, and `credentialType` stays
  silent. Role-less profiles behave exactly as before this story.

### 5. Rows render only with policies and verification on

Every element of a row, routes and registration alike, carries `features: [access.policies, access.verification,
<row.feature>]`, and the registration also lies under `access.verification`'s keys. `access.policies` only `suggests`
`access.verification`, so policies on with verification off is a valid profile, but its routes would point `discovery`
at a verifier that is not deployed and fail every request. The row therefore renders nothing (no route, so APISIX does
not expose the service at all), its state is *gated off* naming `access.verification`, and Stage 6 shows *off: enable
Credential verification* with a link to Stage 5. Own rows render only while `data.external` is on; the page offers
*Add own service* only then, with a link to Stage 5.

### 6. `each` targets reach rendered elements

`proxy_opts.*` and the private CA's `ssl_verify: true` ([ADR 0035](0035-config-tool-proxy-and-private-ca.md) § 4) are
written into every openid-connect route, generated or loaded, so a proxied provider matches `k3s/provider.yaml`. The
tool still never writes `ssl_verify: false`.

### 7. Two credential errors and one reference warning

The new rule kind `credentialType` has a `case`, field `answers.access.policies.services`, and is evaluated over the
effective rows whose gates are on (row feature, `access.policies`, `access.verification`):

- `case: unknown`, rule `service-credential-unknown` (error): a row's credential type is not among
  `dataspace.credentialTypes`. It is silent while that answer is unanswered, because Stage 3 reports it and `missing`
  covers the seeds.
- `case: missing`, rule `service-credential-missing` (error): a seed row has no credential, because the data space
  does not define its preferred type or defines none (§ 4). It fires with credential types unanswered too, so an
  enabled seed never silently renders nothing. It is silent when the output already serves the seed: a loaded
  registration with the seed's `id` is kept and an openid-connect route on the seed's own public host references it
  (`render.ServiceReferences`). That is the case for `k3s/provider.yaml` loaded without a profile, whose
  `credentialTypes` cannot be back-derived (no chart key, ADR 0032) and whose `data-service` elements stay untouched
  (§ 3). A reference from another host does not count: a consent or TPP route that keeps the registration alive (§ 3)
  exposes a different route, so a seed whose own routes were retired still fires. The render computes this once
  (`ServiceResult.Served`); the rule and the Stage 6 page both read it, so a served seed is shown *kept*, not
  incomplete, and the page agrees with `generate`.

The new rule kind `serviceReference`, rule `route-service-unregistered` (warning, stage `configuration`), fires for an
openid-connect route in the output whose `discovery` names a service id that the output's `registration.services` does
not hold, and names the route's host and uri and the id. With the retirement exception of § 3 it fires only for a
loaded file that lacks the registration in the first place, or while verification is off and no registration is
written. It is a warning because the route is hand-written and the tool cannot tell what the user meant.

Bundle-time and type checks refuse a duplicate row `id`, two rows on one `publicHost` (each host has exactly one
discovery route), a `publicHost` outside `protectedServices.hosts` or on the host of a seed that is not removed (§ 10),
an address host that is not a DNS-1123 subdomain (§ 1), a bad port or address path, a bad `path`, and an empty scope.

### 8. No back-derivation of rows

This story recognizes no rows in a hand-written file; loaded elements are adopted, pinned or retired per § 3. A file
the tool wrote (US-7.1), or one whose elements equal the attach render, is listed in `source.written`, so edits,
renames, deletions and toggles take effect, in the GUI and the CLI and across a save and reopen. A file attached without
its profile adopts only unedited seed elements; edited rows are pinned and nothing is retired, so after a key change
the old elements stay next to the new ones and are listed as pins until the user removes them. Recognizing rows from a
plain values file is a follow-up.

### 9. Scope edges

- The ODRL-PAP `GENERAL_ORGANIZATION_DID` env element becomes a `did.value` element target (`lists:` entry
  `...odrl-pap.additionalEnvVars`, key `name`), gated on `access.policies`.
- The BAE SIOP client id moves to US-5.7 in the exclusion table.
- The routes of DSP, DCP, IdentityHub, the data space configuration, TPP, consent, Vault and the management APIs stay
  outside the table and stay excluded, each exclusion row naming its owning story. The TPP and consent routes reference
  table registrations; § 3 keeps those registrations and § 7 warns about a reference nothing registers.

### 10. Public hosts stay limited until the Advanced section

Each row writes its host's `/.well-known/openid-configuration` route, so a row's public host has to be free: a host
that already serves an out-of-table discovery route (DSP's own on `host.dsp`, for instance) would get a second one.
`protectedServices.hosts` is therefore an allow-list: `host.dataService`, `host.tmfApi` and `host.contractManagement`,
the three APISIX hosts of `k3s/provider.yaml` that carry no out-of-table route at a key a row produces
(`[host, /.well-known/openid-configuration, ""]` or `[host, <row path>, ""]`). The hand-written `priority: 100` route
on `contract-management` has another key, so it does not block the host. A host added
to the bundle later is refused until it joins the list.

A seed's host stays reserved to that seed while the seed is not removed, toggled off included, so turning the feature
on again never collides with an own row. An own row may use `host.contractManagement` and the host of a removed seed;
on the chart's default hosts that is one own service. Stage 6 says so next to *Add own service* ("Own services need a
free public host; more hosts come with the Advanced section"), and the button is disabled with that reason when no
allowed host is free. Once US-5.7 adds ingress hosts, they become selectable by joining the allow-list; the row shape
does not change.

## Consequences

- A table with Scorpio, the TMForum API and one own service renders routes and registrations equal to those of
  `k3s/provider.yaml` for the same input, minus `ssl_verify: false` (never written, [ADR 0035](0035-config-tool-proxy-and-private-ca.md)), the tmf route's
  `client_id: contract-management` (a row writes its own id, `tmf-api`) and the `legal` scope's dcql `claims` (US-5.5),
  which stay exclusion rows. The registration switch `registration.enabled: true` is asserted against the file too. The exclusion table of `provider_test.go` shrinks to those leaves and the out-of-table
  routes and registrations.
- A new seeded service, a change of the route shape or a new credential format is a bundle edit and a `revision` bump.
- **Own services are limited** to free hosts on the allow-list: one on the chart's default hosts, plus the host of each
  removed seed, until US-5.7 (§ 10).
- **A Provider can no longer generate without credential types.** A role whose preset turns on `access.policies`,
  `access.verification` and a seeded feature (the Provider preset recommends `data.scorpio`) is blocked by
  `service-credential-missing` until Stage 3 defines the seed's credential type, or the user picks another type,
  deletes the seed or turns the feature off. Before this story such a profile generated a Scorpio that no route
  protected.
- A loaded file's edits to a table element are kept and shown, never overwritten silently. Releasing one means editing
  the file, as for leaf pins (ADR 0045 § 8).
- Without evidence the tool never drops a loaded element, so a hand-written file attached without its profile can end
  up with old and new elements side by side after a key change; Review lists them as pins.
- `source.written` adds hashes, not values, to the profile; ADR 0025's rule that the profile never copies the file's
  content holds.

## Alternatives

- **Per-row synthetic answers** (`access.policies.services.<id>.*`). Row ids are user data, so the set of answer ids
  would change at run time, and the two outputs would still be fed from many answers.
- **A route shape coded in Go.** Every shape change would be a code change; as data it is reviewed next to the
  `k3s/provider.yaml` it must match.
- **A literal public host per row.** It would bypass the derived hosts, their pins and the `host-collision` rule, and
  the ingress host list would get a second writer.
- **A `name`-keyed route list.** It would add `name` leaves that `k3s/provider.yaml` lacks.
- **Pinning every loaded element that differs from the render.** An edit to a row the tool itself generated would be
  silently dropped in favour of the old file content.
- **Keeping loaded elements at keys the table no longer renders.** A rename or delete would leave stale routes and
  registrations in the output.
- **A session-only baseline** (`Options.Baseline`). The CLI and a reopened profile would not retire, so Review and
  `generate` would disagree and stale elements would return after a save and reopen.
- **Storing the baseline's rows and answers in the profile.** Re-rendered under a later bundle revision they would no
  longer match the file, so every element would look hand-edited. Hashes of what the file holds do not drift.
- **Comparing without the `each` leaves.** Every proxied route would count as a hand edit.
- **Retiring against the seed render without evidence.** It would drop elements the tool never wrote.
- **Retiring a registration that a kept route references.** The kept route would fail every request.
- **`client_id` as a reference.** APISIX validates against the discovery document only; `k3s/provider.yaml`'s tmf route
  shows that `client_id` may name another service.
- **A warning for a seed without a credential.** The generated file would lack the route of an enabled feature and
  still exit 0.
- **`service-credential-missing` firing although a loaded file already serves the seed.** It would block a working
  provider over an answer the file cannot back-derive.
- **Any referencing route counting as serving the seed.** A consent route alone would silence the error after the
  seed's own routes were retired, and Scorpio's public route would vanish without a finding.
- **Seeds without a role.** Every role-less profile would change its output, against the rule that without a role
  nothing is gated or switched.
- **A warning rule instead of gating rows on `access.verification`.** It would still ship routes that cannot work.
- **Letting the table own new ingress hosts.** It would append to `...ingress.hosts`, which the `host.*` foundations
  write by index and US-5.7's Advanced section extends: two owners of one list.
