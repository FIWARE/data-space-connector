# Feature model

The data the tool is made of: what a *feature* is, which ones exist, what a *role preset*
selects, which values are *cross-cutting*, how an infrastructure dependency can be provided,
and what is validated. The UI in [MOCKUPS.md](MOCKUPS.md) is a rendering of this model; the
stories in [USER_STORIES.md](USER_STORIES.md) are the behaviour around it.

<!-- ToC -->
- [Concepts](#concepts)
- [The feature catalogue](#the-feature-catalogue)
- [Role presets](#role-presets)
- [Cross-cutting values](#cross-cutting-values)
- [Integration modes](#integration-modes)
- [Round-trip and provenance](#round-trip-and-provenance)
- [Validation rules](#validation-rules)
- [Where the model lives](#where-the-model-lives)
<!-- /ToC -->

## Concepts

```
Profile (the answer set, the tool's whole state)
├── target        chart + version, namespace, release, kubeconfig context, environment
├── role          consumer | provider | consumer-provider | operator | custom
├── foundations   the cross-cutting values, answered once
├── infrastructure  one integration mode + its references per dependency
├── features      { featureId: { enabled, source: preset|loaded|user|dependency, answers: {...} } }
├── secrets       { secretName: { mode, keys, fingerprints } } — modes, never values
└── overrides     raw values keys the tool does not own (hand-edited or loaded)

values.yaml  =  render(profile)  ⊕  overrides        (⊕ = deep merge, overrides win)
```

`overrides` is referenced, not copied: the `.dscprofile.yaml` records only the values file's name,
root and SHA-256 under `source`, because unowned keys may hold plaintext secrets. Reopening reads the
file next to the profile again ([ADR 0025](../adr/0025-config-tool-profile.md)).

A **feature** is a capability a user wants, not a component. One feature may enable several
subcharts (`market.local` turns on the BAE, MongoDB and the TMForum API); one subchart may
serve several features (`keycloak` serves issuance, and the wallet preset, and eIDAS). The
feature is the unit of *enable/disable*, of *recommendation*, and of *one configuration page*.

A feature declares:

| Field | Meaning |
|---|---|
| `id`, `title`, `summary` | `dsp.edc`, "Dataspace Protocol (DSP)", one line of what it gives you |
| `group` | Identity · Access · Data · Contracts · Marketplace · Interoperability (`interop`) · Consent · Trust anchor (`operator`, the trust-anchor features `ta.*`) · Observability — shown in this order |
| `requires` / `suggests` / `conflicts` | Other features; a toggle resolves `requires` and `conflicts` ([Resolving toggles](#resolving-toggles)) |
| `needs` | Ids of the chart's Stage 4 infrastructure dependencies (`postgres`, `mongo`, `vault`, `otlp`, `certManager`, …); the bundle refuses any other id |
| `keys` | The chart subtrees it owns |
| `renders` | The leaves it writes: `{path, value, whenDisabled: omit\|render, off}`; `off` is written while the feature is off and `whenDisabled: render` ([ADR 0042](../adr/0042-config-tool-feature-catalogue.md)) |
| `secrets` | The Secrets it needs: name, keys, class (bootstrap / external / identity) and the chart switch that owns them, see [Secret handling](SECRETS.md#what-a-connector-needs) |
| `questions` | The ordered fields of its Stage 6 page; each answer is `<feature>.<question>` ([Configuring a feature](#configuring-a-feature)) |
| `docs` | Deep link into the guide that explains the feature |
| `since` / `removedIn` | Chart versions it exists in |

## The feature catalogue

Toggle defaults differ from the **chart** defaults on purpose: the chart turns several
components on by default for the local demo, the tool starts from the role.

The tables below are the design view. The shipped catalogue is `features:` in
[`model/10.16.0/bundle.yaml`](../../config-tool/model/10.16.0/bundle.yaml), with the exact `keys`, `renders` and
`needs` per feature; [ADR 0042](../adr/0042-config-tool-feature-catalogue.md) fixes the render rule and the
[tool README](../../config-tool/README.md#the-catalogue-in-the-bundle) lists every field. A test checks every key and
render path against the chart's `values.schema.json` and `values.yaml`.

The bundle writes `x.*` as `x`, because a key names its whole subtree, and lists concrete paths instead of
qualifiers such as "+ ingress". Features may share keys (`grafana`, `contract-management`).
A shared key is needed while any feature that lists it is enabled ([ADR 0027](../adr/0027-config-tool-role-presets.md)).
*Needs* lists Stage 4 dependencies (`needs:` in the bundle), *Requires* lists other features (`requires:`).

### Identity

| Feature | Gives you | Chart keys | Needs | Requires |
|---|---|---|---|---|
| `identity.issuer` | Issue Verifiable Credentials to your users so they can prove who they are | `keycloak.*` | postgres | — |
| `identity.did` | Publish your organization's DID document so others can verify what you sign | `did.*` | — | — |
| `identity.statuslist` | Revoke credentials you issued, through a token status list | `statusListServer.*` | postgres | — |
| `identity.vcoperator` | Manage credential definitions as Kubernetes resources | `vc-operator.*`, `vcCredentials.*` | — | — |
| `identity.wallets` | Preset clients for the Lissi and EUDI wallets | `keycloak.realm.wallets.*` | — | `identity.issuer` |
| `identity.eidas` | Sign and check identities with eIDAS qualified certificates | `elsi.*`, `decentralizedIam.vcAuthentication.vcverifier.deployment.eidas` | — | `identity.issuer` |

### Access

| Feature | Gives you | Chart keys | Needs | Requires |
|---|---|---|---|---|
| `access.verification` | Check incoming credentials against the issuers the data space trusts, and hand out access tokens | `decentralizedIam.vcAuthentication.*`, `registration.*` | postgres | — |
| `access.policies` | Enforce the access policies you define on every request to your services | `decentralizedIam.odrlAuthorization.*` | postgres | — |

### Data

| Feature | Gives you | Chart keys | Needs | Requires |
|---|---|---|---|---|
| `data.scorpio` | An NGSI-LD context broker as the data service | `scorpio.*` | postgres (PostGIS) | — |
| `data.external` | Protect data services you run yourself | `decentralizedIam.odrlAuthorization.apisix.routes` | — | `access.policies` |

### Contracts and marketplace

| Feature | Gives you | Chart keys | Needs | Requires |
|---|---|---|---|---|
| `contract.tmforum` | Standard TMForum APIs for product offerings, orders and contracts | `tm-forum-api.*` | postgres | — |
| `contract.management` | Turn orders into access policies automatically | `contract-management.*` | — | `contract.tmforum`, `access.policies` |
| `market.local` | A marketplace of your own, where customers browse and order your offerings | `marketplace.*` | mongo | `contract.tmforum` |
| `market.central` | Publish into the data space's central marketplace | `contract-management.*` (central endpoints) | — | `contract.tmforum` |

### Interoperability

| Feature | Gives you | Chart keys | Needs | Requires |
|---|---|---|---|---|
| `dsp.edc` | Negotiate contracts and transfer data over the Dataspace Protocol, with decentralized identity (DCP) | `fdsc-edc.*`, `identityhub.*` | postgres, vault | — |
| `dsp.rainbow` | The Dataspace Protocol through a lightweight implementation written in Rust | `rainbow.*` | postgres | — |
| `dsp.config` | Serve `/.well-known/data-space-configuration` | `dataSpaceConfig.*` | — | — |

### Consent

| Feature | Gives you | Chart keys | Needs | Requires |
|---|---|---|---|---|
| `consent.provider` | Enforce data-subject consent on provider APIs | `consent-facade.*`, `consent-owner-resolver.*` | — | `access.policies` |
| `consent.authority` *(Operator)* | Run the data space's consent manager | trust-anchor `consentManagement.*`, `consent-manager.*`, `consent-facade.*` | — | — |

### Operator role (trust-anchor chart)

The catalogue (ids, titles, offers) stays in the `data-space-connector` bundle, because roles must be the same five
everywhere. A feature's *body* (`keys`, `renders`, `questions`, `secrets`, `requires`/`conflicts`/`needs`/`suggests`)
lives in the bundle of the chart it configures, and the catalogue merges it in for that target
([ADR 0048](../adr/0048-config-tool-operator-role.md)). The trust-anchor bundle (`model/1.3.6/`) declares four bodies:

| Feature | Gives you | Renders | Stage 6 questions |
|---|---|---|---|
| `ta.registry` | Keep the list of issuers the data space trusts and serve it to every participant | `trusted-issuers-list.enabled` (also `false` when off), the TIR ingress | the Service name |
| `ta.onboarding` | Let new participants register with the data space | the TIL ingress | — (the page links [participant onboarding](../deployment-integration/roles/operator/README.md#participant-onboarding)) |
| `consent.authority` | Run the data space's consent manager | consent-manager, facade and its ingress (`/participants`, `/catalog` only) | identity provider and claim contract, facade OID4VP (holder DID, keys, OperatorCredential), TM Forum URL, network-policy clients, setup Job switches, SMTP Secret |
| `obs.metrics` | Metrics of the consent manager | `consent-manager.serviceMonitor.enabled` | the pods allowed to scrape; requires `consent.authority` |

`dsp.config`, `obs.tracing` and `obs.traceStore` are not offered: the chart has no `dataSpaceConfig`, tracing or OTEL
keys. The separate `consent-authority` connector release serves them, and owns the identity the facade presents, so
the holder DID is a `consent.authority` question rather than a `did.*` foundation. Foundations, Stage 4 and class-A
secrets are listed in the [tool README](../../config-tool/README.md#operator-role-trust-anchor).

### Observability

| Feature | Gives you | Chart keys |
|---|---|---|
| `obs.tracing` | Distributed traces from every component | `tracing.*`, `opentelemetry-collector.*`, `opentelemetry-operator.*` |
| `obs.traceStore` | Store the traces in the cluster and browse them | `tempo.*`, `grafana.*` |
| `obs.metrics` | Metrics and dashboards | `prometheus.*`, `grafana.*`, `fdsc-dashboard.*` |

### Resolving toggles

A toggle in Stage 5 is closed over the catalogue's relations by core package `internal/resolve`
([ADR 0043](../adr/0043-config-tool-feature-resolution.md)). Every feature it moves besides the clicked one is
recorded as `source: dependency`, and the line under the row says which and why.

| Relation | Turning A on | Turning A off |
|---|---|---|
| A `requires` B | B turns on, transitively (`requires`) | — |
| C `requires` A | — | C turns off, transitively (`requiredBy`) |
| A `conflicts` with D (either side declares it) | D turns off, with whatever requires D (`conflicts`) | — |
| A `needs` a dependency | Nothing switches. With no mode, no chart default and no `impliedBy` in force, `feature-needs-dependency` links Stage 4 | — |

**Consent.** A toggle that turns any other feature off, or that moves a feature away from a value the loaded
`values.yaml` set, is only previewed: the profile comes back unchanged and a dialog lists the changes. Confirming
applies them; cancelling changes nothing. The clicked feature itself never asks. Pulling in a requirement the file
did not set applies at once.

Examples from the 10.16.0 catalogue:

- `market.local` on turns `contract.tmforum` on: *Local marketplace needs TMForum contract APIs — turned on.*
- `contract.management` on turns `contract.tmforum` and `access.policies` on. With a values file that sets
  `tm-forum-api.enabled: false`, it asks first, because it changes that setting.
- `access.policies` off with `contract.management`, `data.external` and `consent.provider` on asks to turn off all
  four; `identity.issuer` off does the same for `identity.wallets` and `identity.eidas`.
- A feature pulled in stays on when its requirer goes off; nothing turns it off behind the user's back. Its row
  keeps an *On because …* hint, and the user turns it off like any other.

Presets settle through the same resolver: user and loaded choices are never moved, and a contradiction between them
stays as recorded and is reported as `feature-unsatisfied`. Toggles never touch answers or Stage 4 choices, so a
feature turned on again finds its configuration where it left it.

### Configuring a feature

Each feature that is on gets one Stage 6 page, in dependency order over `requires`
([ADR 0044](../adr/0044-config-tool-feature-configuration.md)). Its `questions:` are typed fields (`string`, `url`, `bool`,
`number`, `integer`, `enum`, `stringList`, `secretRef`, and the table type `serviceTable`), each copied to the `renders` paths under the feature's
`keys`. The answer id is `<feature>.<question>`, e.g. `obs.tracing.sampler`. A question's `default` is the chart's own
value and only shown: an unanswered question writes no key, so a feature nobody configured keeps the chart defaults and
Review lists it as *using defaults*. A page with an unanswered `required` question is *incomplete*; Stage 5's counter
counts the pages with questions that are not *configured*.

With a role, a feature that is off contributes no key, except its own `whenDisabled: render` switch. The render drops
a target in two cases: its `features` hold a feature that is off (foundation, infrastructure, row, mode, list-element,
`each` and question targets), or its path lies under the `keys` of one or more features of the chart and every one
of them is off. So `did.value` stops writing `contract-management.did` once both `contract.management` and
`market.central` are off; a feature a chosen mode excludes is no owner, because that mode writes its paths. The rules
and the Secrets list skip what the `features` gate drops. Without a role nothing is gated.

| Feature | Questions |
|---|---|
| `identity.statuslist` | signing on/off, the signing key's Secret, the server domain (inherited from `host.statusList`) |
| `contract.tmforum` | all-in-one deployment, the NGSI-LD broker URL |
| `dsp.edc` | EDC and IdentityHub replicas |
| `dsp.config` | supported models, protocols and authentication protocols (lists) |
| `obs.tracing` | sampler, its argument, propagators |
| `obs.traceStore` | trace retention |
| `access.policies` | the protected services table ([Protected services](#protected-services)) |
| `data.external` | none of its own: its rows are the own services on the Policy enforcement page |
| `identity.did`, `data.scorpio`, `dsp.rainbow`, `obs.metrics` | none: their settings are Stages 3 and 4 or not in this chart's values |

Trust-anchor features (`ta.*`) have no questions yet; issuance (US-5.5) and *Advanced* (US-5.7) come later.

### Protected services

The Policy enforcement page (`access.policies`) holds one table, the answer `access.policies.services`
([ADR 0046](../adr/0046-config-tool-protected-services.md)). Each row is one service: its id, its in-cluster address
(host, port, path prefix), its public host and path, and the credentials each scope accepts. From the same row the
render writes the service's two APISIX routes (the discovery route and the protected route with openid-connect and OPA)
and its verifier `registration.services` element, so the two cannot disagree. The shape of both lives in the bundle's
`protectedServices:` section.

- **Seeds.** `data.scorpio` seeds `data-service` (`UserCredential`) and `contract.tmforum` seeds `tmf-api`
  (`OperatorCredential`) while the feature is on. An edit stores the row, so turning the feature off and on keeps it;
  deleting a seed stores it as removed, and *Reset* drops the stored row. A seed whose credential type the data space
  does not define renders nothing and is the error `service-credential-missing` until the user picks a type, deletes
  the seed or turns the feature off. So a Provider cannot generate until Stage 3 defines `UserCredential` or the
  `data-service` seed is changed; before US-5.6 it generated a Scorpio no route protected.
- **Own services.** Rows of `data.external`, added by in-cluster address. A row needs a free public host from the
  bundle's allow-list: on the chart's default hosts that is `host.contractManagement`, plus the host of a removed seed.
  More hosts come with the Advanced section (US-5.7).
- **Gating.** A row renders only while `access.policies`, `access.verification` and its own feature are on; without
  verification its routes would point at a verifier that is not deployed. Without a role the table renders nothing.
- **Credentials.** The picker offers the data space's credential types; a row that names another type is the error
  `service-credential-unknown`.
- **Loaded files.** The profile's `source.written` records a hash per route and registration the tool wrote. Such an
  element is replaced by the row's current render, or dropped once no row produces its key any more (Review lists it
  as *Removed from the loaded file*). A loaded element that differs is a hand edit: it is kept, and the row shows *kept* and read-only. A
  registration that a kept route still references is never dropped, and a route whose registration is missing is the
  warning `route-service-unregistered`.

### Inherited fields

A question may declare `inheritsFrom: <foundation id>` ([ADR 0045](../adr/0045-config-tool-inherited-fields.md)). It
then derives its value from that Stage 3 or Stage 4 answer, as a host derives from the base domain: unanswered, it
writes the source's value, so the exception to "an unanswered question writes no key" is deliberate. The field shows
the value as *inherited from Stage N · <source>* with a link to the source. *Override* turns a different value into
the question's own answer, which is the pin, and *Reset to inherited* drops it. There is no profile field for a pin,
so it survives save and open. Only `string`, `url`, `enum` and `secretRef` questions may inherit, and only from a
string-typed foundation that is not a question; `inheritsFrom` excludes `default`. Loading a file whose value equals
the inherited one pins nothing, while a different value loads as an override. The shipped use is
`identity.statuslist.serverDomain` ← `host.statusList`.

Review lists every pin in one list: derived hosts, inherited fields and the hand-edited leaves of the loaded file, each
with its value, what it would be without the pin, and links to its sources. Answer pins have *Reset*. A leaf pin is
reset by changing or removing the key in the file and loading it again, because the profile never copies the file's
overrides ([ADR 0025](../adr/0025-config-tool-profile.md)). A pin whose feature is off is not listed, but its answer is
kept and listed again once the feature is back on.

## Role presets

`Req` required on, `R` recommended on, `o` available off, `–` not offered (off, but the user may turn it on when the
feature belongs to the role's chart, [ADR 0028](../adr/0028-config-tool-deliberate-choices.md)).

| Feature | Consumer | Provider | Consumer + Provider | Operator | Custom |
|---|---|---|---|---|---|
| `identity.issuer` | **Req** | **Req** | **Req** | – | o |
| `identity.did` | **Req** | **Req** | **Req** | – | o |
| `identity.statuslist` | o | o | o | – | o |
| `identity.vcoperator` | o | o | o | – | o |
| `identity.wallets` | o | o | o | – | o |
| `identity.eidas` | o | o | o | – | o |
| `access.verification` | – | **Req** | **Req** | – | o |
| `access.policies` | – | **Req** | **Req** | – | o |
| `data.scorpio` | – | **R** | **R** | – | o |
| `data.external` | – | o | o | – | o |
| `contract.tmforum` | – | o | o | – | o |
| `contract.management` | – | o | o | – | o |
| `market.local` | – | o | o | – | o |
| `market.central` | – | o | o | – | o |
| `dsp.edc` | o | o | o | – | o |
| `dsp.rainbow` | o | o | o | – | o |
| `dsp.config` | o | o | o | – | o |
| `consent.provider` | – | o | o | – | o |
| `consent.authority` | – | – | – | o | – |
| `ta.registry` | – | – | – | **Req** | – |
| `ta.onboarding` | – | – | – | o | – |
| `obs.tracing` | o | o | o | – | o |
| `obs.traceStore` | o | o | o | – | o |
| `obs.metrics` | o | o | o | o | o |

The component matrix in [roles/README.md](../deployment-integration/roles/README.md#component-matrix) is
authoritative: `Required` is **Req** (offer `required`, which behaves like `recommended` and only badges
differently), `Optional` is o, `-` is –, and `Built into X` takes row X's value.
`internal/model/rolematrix_test.go` fails when the bundle disagrees with it. Rows that no matrix component
maps to (`data.scorpio`, `market.*`, `obs.*`, ...) follow this document.

A role offers only features of the chart it deploys. Operator deploys `trust-anchor`, so it offers the three
trust-anchor features and `obs.metrics`, whose trust-anchor body ([above](#operator-role-trust-anchor-chart)) makes it
one of that chart's features; `dsp.config`, `obs.tracing` and `obs.traceStore` stay off. Custom deploys `data-space-connector`:
it offers all of that chart's features and recommends none ([ADR 0027](../adr/0027-config-tool-role-presets.md)).

Changing the role re-applies the new preset only to features whose state came from the old preset: a toggle set by
the user or by a loaded values file keeps its state, and answers stay ([ADR 0029](../adr/0029-config-tool-role-change.md)).

## Cross-cutting values

Asked in [Stage 3](USER_JOURNEY.md#stage-3--foundations). The "fans out to" count is measured
against [`k3s/provider.yaml`](../../k3s/provider.yaml), which is what a fully configured
provider looks like today.

The rows down to the data space's, and the proxy and private CA rows, are shipped as `foundations:` in the bundle ([ADR 0030](../adr/0030-config-tool-foundations-render.md)),
and `internal/render/provider_test.go` measures their counts. That test accounts for every leaf of provider.yaml that
carries the domain: it is either a target or a row of an exclusion table naming the owning story. The TIR address is
the `dataspace.tirAddress` target, which carries the domain without deriving from it. US-5.6's [protected services](#protected-services)
write 5 of the verifier's 8 trusted participant lists (`data-service` 3, `tmf-api` and the own `contract-management`
row 1 each) and 6 of the 18 APISIX `routes[*].host` (two routes per row). The excluded rows are the other 3 lists
(registrations `tpp-service`, `bae` and `dsp`, [ADR 0032](../adr/0032-config-tool-data-space-parameters.md#1-only-the-tir-address-renders)),
the other 12 route hosts (DSP, DCP, IdentityHub, TPP, consent, Vault, the management APIs and the hand-written
`priority: 100` route on `contract-management`), the realm clients (2, US-5.5), the dashboard's provider issuer and TPP's
in-cluster transfer host (1 each, US-5.7: no question covers them, so they stay chart keys for the Advanced section).
The other rows are design.

| Value | Example | Fans out to |
|---|---|---|
| `org.displayName` | `MP Operations` | **1 key** shipped: the Keycloak realm's `displayNameHtml` (provider.yaml sets none) |
| `domain.base` | `mp-operations.org` | **76 keys in 7 components** of the provider profile, through the 22 derived hosts on it: every ingress host and its TLS `secretName` and host list, every `cert-manager.io/*` annotation, public URLs (Keycloak `frontendUrl`, the status list, the dashboard). The other 31 of the 107 leaves that carry the domain are the TIR address and leaves of later stories (see above). The verifier and DID document hosts sit on `mp-operations.org` in provider.yaml; through them and the DID the UI counts 89 keys in 10 components |
| `host.<component>` | `keycloak.mp-operations.org` | derived from `domain.base` as `<component>.<base>` (`host.did` as the base itself); each can be overridden, which pins it: a base change re-derives the others and lists the pinned ones as *pinned, not updated* ([ADR 0033](../adr/0033-config-tool-pinned-hosts.md)). Two hosts on one name are an error; **6 keys** for Keycloak. `host.verifier` and `host.did` leave their TLS certificate to US-8.11 |
| `did.method` / `did.value` | `did:web:mp-operations.org` | **8 keys in 4 components** shipped: verifier `did`, contract-management `did`, Keycloak `issuerDid`, and under `fdsc-edc.common.config` the participant id, `issuerId`, the STS `oauth.clientId` and `secretAlias` (`<did>-sts-client-secret`) and `oid4vp.holder.id`. `did.value` derives `did:web:<host.did>` while the method is `did:web` and must start with `<method>:`. The DID keys left to other stories are listed below the table |
| `dataspace.tirAddress` | `https://tir.dataspace.org` | **1 key** shipped: the verifier's `tirAddress`. A loaded file's value is recognized and back-derives the answer. US-5.6 writes it, without the trailing `/`, as the `trustedParticipantsLists` of each protected service's registration; the verifier's k3s-only TIR registration script has no chart key |
| `dataspace.credentialTypes` | `MembershipCredential`, `UserCredential` | shipped as an **answer only**: the chart key, `...registration.services[*].oidcScopes.*.credentials[*].type`, sits in the service registration list that US-5.6 owns: the protected services table offers these types in its credential picker, and a row naming another type is an error. Also read for Keycloak client scopes and protocol mappers, local TIL entries (US-5.5) and ODRL policies |
| `dataspace.autoRegistration` | `true` | shipped as an **answer only**: chart 10.16.0 has no key for registering at the Trust Anchor (`registration.*` fills the participant's own TIL). Read by US-5.5 and the next-steps page |
| `tls.mode` + `tls.issuer` | cert-manager `ClusterIssuer letsencrypt-prod` | every Ingress `tls`, every `cert-manager.io/*` annotation, the identity keystore |
| `ingress.className` + `ingress.annotations` | `nginx` | every Ingress of the chart and of 6 subcharts |
| `dns.mode` | external-dns annotations, or manual | Ingress annotations |
| `storage.className` | `gp3` | PostgreSQL, MongoDB, Vault, APISIX etcd |
| `resources.profile` | `production` | `resources` of Scorpio, the TMForum API, the TIL, contract-management, Keycloak — the [sizing guidance](../deployment-integration/roles/PREREQUISITES.md#set-memory-limits-on-the-java-components) applied, not re-explained. Shipped ([ADR 0034](../adr/0034-config-tool-resource-profile.md)): defaults to the Stage 1 environment (`development` or `production`); `custom` writes no key and leaves the chart's defaults |
| `images.pullSecrets`, `images.registryMirror` | | `imagePullSecrets` of every component, `keycloak.tokenStatusList.plugin.mavenBaseUrl` |
| `proxy.https`, `proxy.http`, `proxy.no` | `http://proxy.infra.svc.cluster.local:3128` | shipped ([ADR 0035](../adr/0035-config-tool-proxy-and-private-ca.md)): **8, 5 and 8 targets** in 5 components: the verifier, BAE logic proxy and vc-operator `HTTPS_PROXY`/`HTTP_PROXY`/`NO_PROXY` env elements, Keycloak `proxy.*`, and APISIX `proxy_opts` in each existing openid-connect route. `proxy.https` switches the group; `proxy.http` follows it; `proxy.no` derives from the release and namespace and lists every in-cluster form the five clients read |
| `ca.privateSecret` | `corp-ca` (key `ca.crt`) | shipped: **22 targets** in 6 components, one PEM Secret for all: the verifier CA init container, volumes and mount, APISIX `ssl.enabled`/`existingCASecret`/`certCAFilename` plus `ssl_verify: true` on each route, Keycloak `KC_TRUSTSTORE_PATHS` with its volume and mount, BAE `NODE_EXTRA_CA_CERTS`, vc-operator `SSL_CERT_DIR`, Contract Management `JDK_JAVA_OPTIONS` with an init container that imports `ca.crt` into a copy of the JDK trust store |

`provider.yaml` names the DID on 15 lines, one a comment. The DID keys that are not `did.value` targets (US-3.2, [ADR 0031](../adr/0031-config-tool-l2-rules.md#7-the-did-targets-narrow-the-story)):

- the TIL issuer list `registration.issuer[0].did`: US-5.5, the local TIL entries, which also name other participants;
- the verifier's TIR registration script (`initContainers[*].args[*]`): US-3.3 leaves it out, because it is a
  k3s-local registration at the in-cluster TIR with no chart key ([ADR 0032](../adr/0032-config-tool-data-space-parameters.md#1-only-the-tir-address-renders));
- `dataSpaceConfig` and APISIX: none, chart 10.16.0 has no DID key there;
- `keycloak.signingKey.did`: US-5.5, the keystore block; emitted alone it breaks the realm key provider;
- `identityhub.bootstrap.did` and `fdsc-edc.*.config.oid4vp.holder.kid`: US-8.11, because the chart's
  `assertHolderKid` ties the kid to the bootstrap DID and its `keyAlias`;
- the realm's clients, users, client roles and credential mappers: US-5.5; the ODRL-PAP's `GENERAL_ORGANIZATION_DID`
  env element is a `did.value` target (US-5.6), gated on `access.policies`; the BAE proxy's SIOP client id and
  the dashboard's providers: US-5.7.

Each one renders through a declared function, so a change at stage 3 re-renders every
dependent key and the review diff shows all of them. A key the user pinned by hand (an
override) is **not** re-rendered; it is listed as *pinned, not updated* so the user can decide. The same holds for a
Stage 6 field that inherits the value ([Inherited fields](#inherited-fields)).

## Integration modes

Every dependency the chart shares with the cluster carries a mode instead of a boolean.

| Dependency | `bundled` — installed with the connector | `cluster` — already in the cluster | `external` — outside Kubernetes |
|---|---|---|---|
| **PostgreSQL** | `…managedPostgres.enabled: true` + `postgres-operator.enabled: true` | operator off, `managedPostgres` on — the operator is someone else's release | both off; host, port, database, user and existing Secret per component (Keycloak, TIL, verifier, PAP, Scorpio, IdentityHub, status list) |
| **MongoDB** | `mongo-operator.enabled: true` + `managedMongo.enabled: true` | operator off, `managedMongo` on | both off; host and port, plus database, user and existing Secret per BAE component (charging backend, logic proxy) |
| **cert-manager** | `cert-manager.enabled: true` + `certManagerResources` issuers | subchart off, issuer name referenced | both off; the name of a TLS Secret per host |
| **OpenTelemetry operator** | `opentelemetry-operator.enabled: true` | subchart off — the operator is someone else's release | — |
| **Ingress / DNS** | — | ingress class + annotations; external-dns annotations if present | hostnames point somewhere the user manages; the tool only emits the hosts |
| **Vault** | `vault.enabled: true` | — (an in-cluster Vault is `external` with its Service URL) | `vault.enabled: false`; address, token Secret and its key, written to `vault.hashicorp.*` and the `fdsc-edc` mirror; token auth only; drops the `host.vault` ingress host |
| **Observability** | the in-cluster OTel collector (the switch is `obs.tracing`'s) | — (an in-cluster collector is `external` with its Service URL) | `opentelemetry-collector.enabled: false`; endpoint, protocol and `insecure` into `tracing.exporter.otlp.*` and the subchart env entries; the headers Secret is listed, not rendered (the chart has no key for it) |
| **Keycloak** | deployed by the chart | — | `keycloak.enabled: false`; URL, realm and credential endpoints kept as answers for Stage 6; `identity.issuer`, `identity.wallets` and `identity.eidas` are excluded and their items left out of the output |

**Secret delivery** is the sixth dimension of the same idea and has five modes rather than
three — `chart`, `reference`, `generate+apply`, `sealed` and `external`. It is chosen on the
same screen and overridable per Secret; [Secret handling](SECRETS.md#delivery-modes) carries
the table.

Rules the tool enforces:

- An **operator is cluster-wide**: if the tool detects one, or the user says another release
  of the connector or a Trust Anchor runs in this cluster, `bundled` is refused with the
  reason and `cluster` is selected ([PREREQUISITES](../deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once)).
  As shipped ([ADR 0041](../adr/0041-config-tool-cluster-wide-ownership.md)): the four cluster-wide dependencies are
  cert-manager, whose `bundled` also creates the fixed-name ClusterIssuers, the PostgreSQL and MongoDB operators and
  the OpenTelemetry operator. A controller of the target release always keeps `bundled`. The refusal selects `cluster`
  with `source: refused`, never over a choice the user made. The rules judge the effective mode: an unset PostgreSQL
  mode counts as `bundled`, because the chart installs the Zalando operator by default; a loaded values file that turns
  an operator on counts as a loaded `bundled`, outranks a stored `detected` or `refused` choice and is never switched.
  A user's or loaded `bundled` is the error `cluster-wide-owner` when the scan rules out that the target owns the
  operator, and the warning `cluster-wide-owner-unverified` otherwise (no cluster, or a controller without Helm
  annotations).
- `external` **never stores a credential**. It asks for the name of a Secret, and lists that
  Secret in `NEXT_STEPS.md` with the keys it must contain.
- `bundled` is marked *suitable for development* for the databases and Vault, with a link to
  the production guidance.

When a dependency is missing and the user picks `cluster`, the tool shows the upstream
install command and offers to run it (iteration 2) — it never silently installs.

cert-manager's `cluster` mode references a ClusterIssuer by name; a namespaced `Issuer` is not
offered. How the modes compile into chart keys is recorded in
[ADR 0036](../adr/0036-config-tool-infrastructure-modes.md).

Vault, Observability and Keycloak have no `cluster` mode and register their Secrets by name and keys only; keys the
tool does not own that still name the in-cluster component raise a warning instead of being rewritten
([ADR 0040](../adr/0040-config-tool-external-dependencies.md)).

## Round-trip and provenance

Loading an arbitrary `values.yaml` and writing it back without damage is the single property
the tool is trusted or distrusted for.
[ADR 0024](../adr/0024-config-tool-load-classification.md) fixes the marker's scope and the
precedence *owned* > *recognized* > *unknown* that loading applies.

1. **Parse** into a comment-preserving YAML document.
2. **Classify** every leaf: *owned* (a key some enabled feature's render function produces),
   *recognized* (a known toggle or cross-cutting value — its answer is back-derived),
   *unknown* (kept in `overrides` verbatim, with its comments and position).
3. **Render** on save: owned keys from the answer set, overrides merged on top, unknown keys
   written back in their original place.
4. **Mark** owned blocks so a later load can tell them apart:

   ```yaml
   # Generated by dsc-config 0.4.0 for chart 10.16.0 from provider.dscprofile.yaml — profile hash sha256:9f2c1a7b04e3d5c8
   # Keys under a "dsc-config:owned" marker are re-rendered on every save.

   decentralizedIam:
     vcAuthentication:
       vcverifier:
         deployment:
           verifier:
             # dsc-config:group Trust Anchor TIR address
             # dsc-config:owned dataspace.tirAddress
             tirAddress: https://tir.127.0.0.1.nip.io/
             # dsc-config:group Organization DID
             # dsc-config:owned did.value
             did: did:web:mp-operations.org
             # dsc-config:end
             supportedModes: ["byValue", "byReference"]
   ```

   *Update (#149):* every marker carries a `# dsc-config:group` label line, a key the tool did not write is cut off
   by a `# dsc-config:end` terminator, and the profile hash is `sha256:` plus 16 hex digits
   ([ADR 0051 §3](../adr/0051-config-tool-values-export.md#3-the-writer-closes-every-marker-scope-itself),
   [§4](../adr/0051-config-tool-values-export.md#4-header)).

5. **Detect conflicts**: an owned key whose value no longer matches what the profile renders
   was hand-edited between sessions. The tool does not overwrite it; it shows both values and
   asks, per key, *keep mine* or *take the file's* (which converts it into an override).

   *Update (#149):* until US-9.4 ships, generate overwrites such a key with the profile's value and reports it as
   the warning `overwrite-edited`; US-9.4 adds the per-key choice and holds the write until it is made
   ([ADR 0051 §9](../adr/0051-config-tool-values-export.md#9-edited-rendered-units-are-overwritten-until-us-94-and-reported)).

A file with no markers — someone else's `values.yaml` — loads as *recognized + unknown*: the
tool understands the toggles and the cross-cutting values, and carries the rest untouched.

### Hand overrides

The loaded file's unknown keys and the keys set in the tool share one overrides layer, a round-trip document that is
the loaded file or an empty one ([ADR 0047](../adr/0047-config-tool-overrides.md)). Each override has one of two
provenances: `loaded` (carried from the file) or `hand` (set on an *Advanced* row, in the Expert editor, or confirmed
there). A hand path pins like an unknown key, so it wins over the render, and a hand edit of an owned key is marked as a
conflict. `Compose` merges the render into the layer with the overrides winning; that is the generated file. Saving the
Expert editor is a `Replace`: unchanged text returns the layer as it was; otherwise the text becomes the new layer, an
untouched rendered unit (a scalar or a whole list) is taken back, a changed one becomes a hand path, a deleted rendered
key is re-rendered, and a deleted override is removed so the chart default applies. A refusal carries a stable code:
an alias or `<<` path, a new duplicate key, a secret value (set it through a Secret reference), a key the tool writes
from an Advanced row, invalid YAML, or a schema error.

## Validation rules

Four layers, each a separate pass so a failure says which one failed. L1 to L3 are shipped: core package
`internal/gate` runs them independently, and every finding carries its `layer` (`schema`, `rules`, `render`; `cluster`
is reserved for L4), so one failing layer never hides another's findings. Only error findings block `generate`
([ADR 0049](../adr/0049-config-tool-layered-validation.md)). Review runs the gate when it opens and on demand
(`POST /api/validate/layers`). On the command line, `dsc-config generate -p` and `dsc-config validate -p` run all three, and
`dsc-config validate -f` runs L1 and L3 on an existing values file, because L2 needs a profile.

**L1 — schema.** [`values.schema.json`](../../charts/data-space-connector/values.schema.json)
(111 KiB, generated from `values.yaml`) as-is. Types, unknown keys, required fields. The chart
already refuses a key that is not in `values.yaml`, so this is the same gate CI applies. The tool validates the
composed values coalesced over `values.yaml`, against the copy embedded with the bundle; for a file whose header names
another bundle the findings are warnings ([ADR 0047 §7](../adr/0047-config-tool-overrides.md#7-a-schema-per-bundle-validated-coalesced)).
A schema finding is attributed (*What a finding says*, below) to the answer that wrote the key, and a `subchart-schema` pass
validates each enabled subchart's values against that subchart's own schema, which the umbrella render skips.

**L2 — cross-field rules**, the tool's own. The current ones, each from a documented failure:

| Rule | Why |
|---|---|
| `access.verification` on ⇒ `dataspace.tirAddress` set (shipped: `tir-address-for-verification`, an error) | The verifier cannot check issuers without it |
| Public hostnames must differ per component, and resolve inside the cluster | [Hairpin DNS](../deployment-integration/roles/PREREQUISITES.md#public-names-have-to-resolve-inside-the-cluster) |
| Only one release per cluster may own `postgres-operator`, `mongo-operator` or `cert-manager` (shipped: `cluster-wide-owner`, an error) | Cluster-wide resources belong to one release |
| `identity.issuer`: the keystore path must be under `/opt/keycloak/data/<realm>/` (shipped: `keycloak-keystore-path`, an error over the composed values) | KC ≥ 26.6.4 reads realm keystores only from there |
| A feature on ⇒ every dependency it `needs` has a mode, a chart default or an `impliedBy` in force (shipped: `feature-needs-dependency`, an error; it covers `market.local` ⇒ MongoDB) | The BAE has no other store, the EDC no other secret store |
| A feature turned on deliberately is not excluded by a chosen mode (shipped: `feature-dependency-excluded`, a warning) | It stays off, whatever Stage 5 says |
| The feature state satisfies every `requires` and `conflicts` (shipped: `feature-unsatisfied`, an error) | A loaded or hand-edited choice the resolver may not override |
| `data.scorpio` with a PostgreSQL that is not `bundled` ⇒ PostGIS confirmed (shipped: `postgis-for-scorpio-cluster` and `-external`, errors) | Scorpio's queries need it |
| `dsp.edc` on ⇒ a secret store chosen (via `feature-needs-dependency`), and `identity.did` replaced by the IdentityHub (shipped: `edc-did-from-identityhub`, a warning) | DCP serves the DID document from the IdentityHub |
| `environment: production` ⇒ `did:web`, a non-self-signed issuer, memory limits on the Java components (shipped: `did-key-in-production`, `selfsigned-issuer-in-production`, `java-memory-limit`, warnings) | [Sizing](../deployment-integration/roles/PREREQUISITES.md#set-memory-limits-on-the-java-components) |
| A private CA ⇒ every component that calls a public host must trust it (shipped: `ca-coverage`) | The per-component table in PREREQUISITES |
| Every `external` dependency's Secret appears in `NEXT_STEPS.md` | The install fails without it |
| `generatePasswords: true` with a `helm template` or GitOps target | `lookup` is unavailable there, so the value is re-randomised on every render |
| A referenced Secret is missing, or lacks a key the component reads | The component crash-loops on start |
| `sealed` without a Sealed Secrets controller or a certificate | Nothing could decrypt it |
| The same Secret claimed by both the chart and the tool | Two owners, one name |

The L2 rules live in the bundle's `rules:` list (`model/<version>/bundle.yaml`), not in a separate
`rules.yaml`: each is a warning or an error on one open field, raised while all of its `field equals value`
conditions hold over the resolved answers. Only errors block `generate`
([ADR 0031](../adr/0031-config-tool-l2-rules.md)). The model load refuses a rule that lacks any of these keys
([ADR 0050](../adr/0050-config-tool-actionable-findings.md)):

| Key | Holds |
|---|---|
| `stage` | The stage the finding opens. For a `field` pattern it is checked against what the kind names: the dependency's stage for `componentUnset`, `needs` and `clusterWideOwner*`, Target for `releaseCollision`, Features for `featureConsistency`, Review for `valuePrefix`, the matched foundations' stage for `distinct`, `didWebHost` and `serviceReference` |
| `field` | The field the finding points at. A kind that computes the field per finding declares the family as a prefix pattern ending in `*` (`answers.host.*`, `infrastructure.postgres.host.*`, `target.*`, `infrastructure.*`, `features.*`, `overrides.*`), and the loader refuses a pattern that cannot cover every field the kind can emit. A finding always carries an exact field, never a pattern |
| `message` | What is wrong and what to change; kinds that template it keep doing so |
| `consequence` | Fixed text, no template action: what breaks while the finding stands. It never restates the guide |
| `doc` | The repo-relative guide that explains the fix; a `#anchor` in it must be a heading of that file |

The secret-specific rules are listed in full in
[Secret handling](SECRETS.md#validation).

Errors block generation; warnings do not.

**L3 — render** (shipped, core package `internal/helmrender`). `helm template` through the Helm v4 SDK, client-only
(`action.DryRunClient`): no `helm` binary, no cluster, no download. Catches what no rule anticipated, and each finding
names the `template` and `line` that failed. The chart is the one passed with `--chart-dir`, otherwise
`charts/<bundle chart>` found by walking up from the working directory; without either, L3 is skipped with an `info`
finding. A chart whose version is not the bundle's adds the warning `render-chart-version`: the checkout is usually ahead
of the bundle, so the authoritative run is against the pinned chart, which CI pulls and renders every role preset
against. A subchart that is not built is a warning too, never a fetch. When the failing action reads `.Values`, the
finding's `path` is that values path, and it is attributed (*What a finding says*, below) through the longest prefix of it
present in the composed values.

**What a finding says.** Every finding, whatever its layer, names its stage and field, a consequence and a doc, so a
click on it in Review opens the field ([ADR 0050](../adr/0050-config-tool-actionable-findings.md)).

- A rule finding takes them from its rule. A finding no rule raises (L1 `schema`, the L3 `render-*` and
  `subchart-schema` findings, the gate's own) takes its consequence and doc from one table in the tool,
  `internal/check/explain.go`, so the CLI and the UI print the same text.
- A values path is attributed in one way for L1 and L3. When one answer alone wrote the key (`render.Tree.Owner`), the
  field is `answers.<id>` or the infrastructure field, on that answer's stage. Anything else gives `overrides.<path>`,
  a key the Expert editor opens on Review.
- For L3, the path Helm names includes the segment that failed, so the longest prefix present in the composed values
  is attributed instead. When no prefix exists, the value is a chart default no key produced, and the finding stays on
  Review with its template and line.
- The raw values path stays on the finding as a detail (`path`), with its line in the composed file (`pathLine`). It is
  no longer part of the message.
- A `features.<id>` field opens the Stage 5 toggle, and a feature question's `answers.<feature>.<q>` opens its Stage 6
  page.
- One exception: findings about the tool's environment rather than the configuration (`render-skipped`,
  `render-not-run`, `layer-failed`, `render-dependencies-missing`) point at Review with no field. `render-chart-version`
  points at `target.chartVersion`.

**L4 — cluster preflight** (iteration 2). Storage class exists, ingress class exists, CRDs
present, hostnames resolve from inside the cluster, the referenced Secrets exist, enough
allocatable memory for the role's [floor](../deployment-integration/roles/PREREQUISITES.md#sizing).

## Where the model lives

The catalogue, the presets, the cross-cutting fan-out and the L2 rules are **data, not code**:
one bundle per chart version, embedded in the binary and loadable from a file for development.

```
config-tool/model/
  10.16.0/
    features.yaml        catalogue, dependencies, keys, questions
    presets.yaml         the role matrix
    foundations.yaml     cross-cutting values and their render functions
    infrastructure.yaml  the dependencies and their three modes
    secrets.yaml         the Secrets per feature, their keys and the chart switch that owns them
    rules.yaml           the L2 rules (shipped as bundle.yaml rules:, ADR 0031)
    migrations.yaml      how answers move from 10.x to 10.16.0
```

That is what makes the tool survive chart releases: a new chart version ships a new bundle,
and [US-9.3](USER_STORIES.md#epic-9--changing-a-configuration-later) migrates existing
profiles into it.

The bundle sits in this repository next to `values.yaml`, and so does the tool that reads it
([Where the code lives](TECH_STACK.md#where-the-code-lives)). That is what keeps it honest: a
chart change and the question that configures it go in one pull request, and a CI check in the
same checkout asserts that every key the bundle names exists in the chart's schema and that the
role presets still match the component matrix in
[roles/README.md](../deployment-integration/roles/README.md).
