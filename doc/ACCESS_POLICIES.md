# Access policies on the TMForum APIs

A provider publishes a `ProductOffering` and attaches ODRL policies to it. Until now exactly one
component read them: the EDC-based connector that serves the Dataspace Protocol catalog. A consumer
that instead calls the TMForum APIs - or a marketplace UI built on them - saw and could order
everything.

The `access-policy` scenario closes that gap. The TMForum API itself decides every read of a
governed entity against the ODRL policy that entity carries, with the connector's ODRL-PAP as the
policy decision point and the connector's VCVerifier as the issuer of the tokens it validates. A
restricted offering is invisible to a caller the policy does not admit, a list omits it and still
returns a full page with honest counts, and an order for an offering the caller may not use is
refused before anything is written.

The feature itself lives in [FIWARE/tmforum-api](https://github.com/FIWARE/tmforum-api/tree/access-policy),
branch `access-policy`; its design, decisions and use cases are in that repository under
`doc/access-policies`. This page is about the connector: how the scenario is wired, what it looks
like when it runs, and what a deployment has to provide.

<!-- TOC -->
* [Access policies on the TMForum APIs](#access-policies-on-the-tmforum-apis)
  * [What is decided](#what-is-decided)
  * [How it is wired in the connector](#how-it-is-wired-in-the-connector)
  * [Demo flows](#demo-flows)
    * [Starting the scenario](#starting-the-scenario)
    * [Prerequisites for the flows](#prerequisites-for-the-flows)
    * [Flow 1 - an entity without a policy stays public](#flow-1---an-entity-without-a-policy-stays-public)
    * [Flow 2 - an offering only one partner may see](#flow-2---an-offering-only-one-partner-may-see)
    * [Flow 3 - the list stays consistent](#flow-3---the-list-stays-consistent)
    * [Flow 4 - visible, but not orderable](#flow-4---visible-but-not-orderable)
    * [Flow 5 - a private catalog hides what it lists](#flow-5---a-private-catalog-hides-what-it-lists)
    * [Flow 6 - what the audit log shows](#flow-6---what-the-audit-log-shows)
  * [Writing policies that this PAP understands](#writing-policies-that-this-pap-understands)
  * [Configuration](#configuration)
  * [Prerequisites and known gaps](#prerequisites-and-known-gaps)
  * [Enabling it in your own deployment](#enabling-it-in-your-own-deployment)
<!-- TOC -->

## What is decided

Five entity types carry a policy and are governed: `ProductOffering`, `ProductSpecification`,
`ServiceSpecification`, `Catalog` and `Category`. Each carries at most one ODRL policy, as a
top-level `accessPolicy` field, and the API asks the PDP with one of two ODRL actions:

| Action | Asked when | Which policies | A denial means |
|---|---|---|---|
| `read` | every `GET`, every list, before every `PATCH`/`DELETE`, and for every reference a write names | the entity's own, those of what it is composed of, and those of every catalog and category it sits in | `404`, or omission from a list; a reference to it answers `400` |
| `use` | creating or patching a `ProductOrder` or `Quote`, per referenced offering | the offering's own and its composed ones; **no** catalog or category | `403`, naming the offering |

An entity without a policy is not asked about at all: it falls back to `default-decision`, which
this scenario leaves at `allow`, so everything the other local scenarios create stays visible.

The policy body is opaque to the API. It is forwarded to the PAP exactly as the entity carries it,
together with the entity itself and the caller's validated token, and the PAP decides. The API
resolves no party, reads no claim and implements no rule.

## How it is wired in the connector

Three components of the release that are already there, connected:

```
            Authorization: Bearer <token from the VCVerifier>
 caller  ────────────────────────────────────────►  tm-forum-api  (access-policy filter)
                                                         │  │
      validates the token's signature, issuer, expiry     │  │  POST /validate
      against the VCVerifier's JWKS  ◄───────────────────-┘  │  { policy, action, entity, subject }
                                                             ▼
                                                        odrl-pap  ──►  OPA
```

* **tm-forum-api** runs the all-in-one image of the `access-policy` build. The filter is a decorator
  around the storage port, so it covers every path into the API, with or without a gateway in front.
* **odrl-pap** is the decision point, asked at `POST /validate` in its JSON evaluation mode. Policies
  are *not* registered there: each one travels with the entity and is compiled per request. Verdicts
  are cached in the API for 60s per policy body, action and caller, so a catalog of many offerings
  sharing a handful of policies costs a handful of calls.
* **VCVerifier** issues the bearer tokens and publishes the key set the filter validates them with.
  The caller's identity is the issuer of the credential inside the token - the DID of the
  participant whose Keycloak issued it.

The scenario's values are in
[`k3s/access-policy-provider.yaml`](https://github.com/FIWARE/data-space-connector/blob/main/k3s/access-policy-provider.yaml);
every setting is commented there and summarised under [Configuration](#configuration).

## Demo flows

Everything below runs against the local `access-policy` scenario, on the provider's TMForum API. It
is reached directly at `tm-forum-api.127.0.0.1.nip.io`, without the API gateway - which is the point
of the feature: the decision is the API's, not a gateway's, and dropping the gateway gains the
caller nothing.

!!! warning "Needs a tmforum-api build that reads the PAP's answer"

    The pinned pre-release `3.1.0-PRE-217` expects the decision point to answer `{"permitted": …}`,
    while the ODRL-PAP answers `{"allow": …}`. Until the api accepts the PAP's field, every decision
    is a PDP failure: a `GET` of a policied entity answers `404` with the audit reason
    `PDP_UNAVAILABLE … PDP answer unparsable`, and a list answers `503`. See
    [Prerequisites and known gaps](#prerequisites-and-known-gaps); raise
    `tm-forum-api.allInOne.image.tag` to the build that carries the fix.

### Starting the scenario

```shell
mvn clean deploy -Plocal,access-policy
```

This is the standard local deployment - trust anchor, provider, consumer - with the provider's
TMForum API switched to the access-policy build and its ODRL-PAP to a version whose JSON
evaluation mode understands the requests. Nothing else changes: the identities, credentials and
trusted issuers lists of the standard local data space are what the flows below authenticate with.
The marketplace is off in this scenario.

### Prerequisites for the flows

The local hosts serve self-signed certificates and resolve through the squid proxy of the `infra`
namespace, so every command carries `-k -x localhost:8888`.

Create a holder identity for the wallet the scripts emulate, once, in the repository root:

```shell
mkdir cert
chmod o+rw cert
docker run -v $(pwd)/cert:/cert quay.io/wi_stefan/did-helper:0.1.1
# unsecure, only do that for demo
sudo chmod -R o+rw cert/private-key.pem
```

Get a credential for each participant's employee and exchange it for an access token at the
provider's verifier. **The caller's identity is the issuer of the credential inside the token**, so
the consumer's employee is `did:web:fancy-marketplace.biz` and the provider's own is
`did:web:mp-operations.org` - those are the two parties the policies below name.

Each credential is exchanged at the verifier scope that accepts its type: the consumer's
`user-credential` is a `UserCredential` and goes to the `default` scope, the provider's is a
`LegalPersonCredential` and goes to `legal`.

```shell
# the partner: Fancy Marketplace's employee -> did:web:fancy-marketplace.biz
export PARTNER_CREDENTIAL=$(./doc/scripts/get_credential.sh https://keycloak-consumer.127.0.0.1.nip.io user-credential employee)
export PARTNER_TOKEN=$(./doc/scripts/get_access_token_oid4vp.sh https://mp-data-service.127.0.0.1.nip.io $PARTNER_CREDENTIAL default); echo ${PARTNER_TOKEN}

# the provider's own employee -> did:web:mp-operations.org, "everybody else" in the flows below
export PROVIDER_CREDENTIAL=$(./doc/scripts/get_credential.sh https://keycloak-provider.127.0.0.1.nip.io user-credential employee)
export PROVIDER_TOKEN=$(./doc/scripts/get_access_token_oid4vp.sh https://mp-data-service.127.0.0.1.nip.io $PROVIDER_CREDENTIAL legal); echo ${PROVIDER_TOKEN}
```

Both tokens are issued by the provider's VCVerifier, which is the issuer the filter is configured
with. Which verifier service they were requested for does not matter here: `aud` is not checked,
see [Configuration](#configuration).

Two more shell variables keep the flows short:

```shell
export TMF=https://tm-forum-api.127.0.0.1.nip.io/tmf-api/productCatalogManagement/v4
export POLICY_SCHEMA=https://raw.githubusercontent.com/FIWARE/tmforum-api/refs/heads/access-policy/extension-schemas/tmf-access-policy.json
```

`accessPolicy` is a schema extension, so every entity carrying one has to name a `@schemaLocation`
whose schema admits it - the one above - or the write answers `400` without naming the offending
field.

### Flow 1 - an entity without a policy stays public

The baseline. Nothing is restricted by default, and an unpoliced entity costs no decision at all.

```shell
export PUBLIC_OFFERING=$(curl -k -x localhost:8888 -s -X POST ${TMF}/productOffering \
  -H 'Content-Type: application/json' \
  -d '{"name": "Public offering", "lifecycleStatus": "Active"}' | jq -r '.id'); echo ${PUBLIC_OFFERING}

# visible without any token at all
curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}\n' ${TMF}/productOffering/${PUBLIC_OFFERING}
```

```
200
```

The audit log says why - `DEFAULT_DECISION`, no PDP call:

```shell
kubectl logs -n provider deployment/provider-tm-forum-api-all-in-one | grep access-audit | tail -1
```

```
access permit to read product-offering urn:ngsi-ld:product-offering:19eb… for anonymous: DEFAULT_DECISION
```

### Flow 2 - an offering only one partner may see

The provider publishes an offering that only `did:web:fancy-marketplace.biz` may see and order. One
policy, two permissions: visibility and ordering are separate decisions, and a permission for one
does not grant the other.

```shell
export PARTNER_OFFERING=$(curl -k -x localhost:8888 -s -X POST ${TMF}/productOffering \
  -H 'Content-Type: application/json' \
  -d "{
    \"name\": \"M&P K8S Cluster (partner preview)\",
    \"lifecycleStatus\": \"Active\",
    \"@schemaLocation\": \"${POLICY_SCHEMA}\",
    \"accessPolicy\": {
      \"@context\": { \"odrl\": \"http://www.w3.org/ns/odrl/2/\" },
      \"@id\": \"https://mp-operation.org/policy/offering/partner-preview\",
      \"odrl:uid\": \"https://mp-operation.org/policy/offering/partner-preview\",
      \"@type\": \"odrl:Policy\",
      \"odrl:permission\": [
        {
          \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"did:web:fancy-marketplace.biz\" },
          \"odrl:action\": { \"@id\": \"odrl:read\" }
        },
        {
          \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"did:web:fancy-marketplace.biz\" },
          \"odrl:action\": { \"@id\": \"odrl:use\" }
        }
      ]
    }
  }" | jq -r '.id'); echo ${PARTNER_OFFERING}
```

Read it as the partner, as somebody else, and without a token:

```shell
for who in "PARTNER:${PARTNER_TOKEN}" "PROVIDER:${PROVIDER_TOKEN}" "ANONYMOUS:"; do
  printf '%-10s ' "${who%%:*}"
  curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}\n' \
    -H "Authorization: Bearer ${who#*:}" ${TMF}/productOffering/${PARTNER_OFFERING}
done
```

```
PARTNER    200
PROVIDER   404
ANONYMOUS  404
```

A denied read is a `404` with the ordinary not-found body, indistinguishable from an id that does
not exist: a caller who may not see an offering does not learn that it is there. The same `404`
answers a `PATCH` or a `DELETE`, which read the entity before they write it.

### Flow 3 - the list stays consistent

The interesting half of the feature. A filter that removed items from a finished response would
leave `X-Total-Count`, the `Link` relations and the `206` status describing a collection the caller
cannot see. Here the page is refilled from storage until it is full, and the counts describe only
the permitted subsequence:

```shell
for who in "PARTNER:${PARTNER_TOKEN}" "ANONYMOUS:"; do
  echo "== ${who%%:*}"
  curl -k -x localhost:8888 -s -D - -o /tmp/offerings.json \
    -H "Authorization: Bearer ${who#*:}" ${TMF}/productOffering | grep -i 'x-total-count'
  jq -r '.[].name' /tmp/offerings.json
done
```

```
== PARTNER
X-Total-Count: 2
M&P K8S Cluster (partner preview)
Public offering
== ANONYMOUS
X-Total-Count: 1
Public offering
```

Nothing in the anonymous answer says that something was left out. That is the intent; the audit log
is where the provider sees it ([Flow 6](#flow-6---what-the-audit-log-shows)).

### Flow 4 - visible, but not orderable

An offering everyone may browse, but only a named partner may order. The `read` permission admits
`vc:any` - the PAP's "any requesting party" - and the `use` permission names somebody else:

```shell
export BROWSE_OFFERING=$(curl -k -x localhost:8888 -s -X POST ${TMF}/productOffering \
  -H 'Content-Type: application/json' \
  -d "{
    \"name\": \"Browse-only offering\",
    \"lifecycleStatus\": \"Active\",
    \"@schemaLocation\": \"${POLICY_SCHEMA}\",
    \"accessPolicy\": {
      \"@context\": { \"odrl\": \"http://www.w3.org/ns/odrl/2/\" },
      \"@id\": \"https://mp-operation.org/policy/offering/browse-only\",
      \"odrl:uid\": \"https://mp-operation.org/policy/offering/browse-only\",
      \"@type\": \"odrl:Policy\",
      \"odrl:permission\": [
        { \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"vc:any\" },
          \"odrl:action\": { \"@id\": \"odrl:read\" } },
        { \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"did:web:big-partner.org\" },
          \"odrl:action\": { \"@id\": \"odrl:use\" } }
      ]
    }
  }" | jq -r '.id'); echo ${BROWSE_OFFERING}

# the partner sees it ...
curl -k -x localhost:8888 -s -o /dev/null -w 'read  %{http_code}\n' \
  -H "Authorization: Bearer ${PARTNER_TOKEN}" ${TMF}/productOffering/${BROWSE_OFFERING}

# ... and cannot order it
curl -k -x localhost:8888 -s -w '\norder %{http_code}\n' \
  -X POST https://tm-forum-api.127.0.0.1.nip.io/tmf-api/productOrderingManagement/v4/productOrder \
  -H 'Content-Type: application/json' -H "Authorization: Bearer ${PARTNER_TOKEN}" \
  -d "{\"productOrderItem\": [{\"id\": \"item-1\", \"action\": \"add\",
        \"productOffering\": {\"id\": \"${BROWSE_OFFERING}\"}}]}"
```

```
read  200
{"code":"FORBIDDEN","reason":"Forbidden","message":"The requested operation is not permitted - urn:ngsi-ld:product-offering:4a00… may not be ordered: its access policy https://mp-operation.org/policy/offering/browse-only does not grant use to this caller. Present a credential that this policy accepts, or ask the offering's provider which one it requires.","status":"FORBIDDEN"}
order 403
```

Ordering the offering of [Flow 2](#flow-2---an-offering-only-one-partner-may-see), whose policy does
grant `use` to the partner, answers `201` with the same request. Two rules of thumb follow from
this:

* **Restate the restriction on the `use` permission.** A policy with `read` rules only leaves the
  offering unorderable by anyone, and a `use` permission without the restriction makes the
  visibility rule a nicety rather than a control.
* **A `use` rule must decide on the caller alone.** At `use` the resource is the order the caller
  wrote, so a rule that reads a resource field would let the caller decide about itself. The API
  refuses such a policy for every order without asking the PAP.

### Flow 5 - a private catalog hides what it lists

A catalog's policy decides the catalog, the categories in it and every offering in those categories.
The offerings need no policy of their own - which is how a provider restricts a whole preview
catalog with one body.

```shell
export CATEGORY=$(curl -k -x localhost:8888 -s -X POST ${TMF}/category \
  -H 'Content-Type: application/json' \
  -d '{"name": "Preview category", "lifecycleStatus": "Active"}' | jq -r '.id')

curl -k -x localhost:8888 -s -o /dev/null -X POST ${TMF}/catalog \
  -H 'Content-Type: application/json' \
  -d "{
    \"name\": \"Partner Preview Catalog\",
    \"lifecycleStatus\": \"Active\",
    \"category\": [ { \"id\": \"${CATEGORY}\" } ],
    \"@schemaLocation\": \"${POLICY_SCHEMA}\",
    \"accessPolicy\": {
      \"@context\": { \"odrl\": \"http://www.w3.org/ns/odrl/2/\" },
      \"@id\": \"https://mp-operation.org/policy/catalog/partner-preview\",
      \"odrl:uid\": \"https://mp-operation.org/policy/catalog/partner-preview\",
      \"@type\": \"odrl:Policy\",
      \"odrl:permission\": [
        { \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"did:web:fancy-marketplace.biz\" },
          \"odrl:action\": { \"@id\": \"odrl:read\" } }
      ]
    }
  }"

# an offering in that category, with no policy of its own. It is written with the partner's token:
# the category now belongs to a catalog that hides it, so an anonymous writer cannot even reference it
export CATALOG_OFFERING=$(curl -k -x localhost:8888 -s -X POST ${TMF}/productOffering \
  -H 'Content-Type: application/json' -H "Authorization: Bearer ${PARTNER_TOKEN}" \
  -d "{\"name\": \"Offering in the preview catalog\", \"lifecycleStatus\": \"Active\",
       \"category\": [ { \"id\": \"${CATEGORY}\" } ]}" | jq -r '.id')

for who in "PARTNER:${PARTNER_TOKEN}" "PROVIDER:${PROVIDER_TOKEN}" "ANONYMOUS:"; do
  printf '%-10s offering %s  category %s\n' "${who%%:*}" \
    "$(curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${who#*:}" ${TMF}/productOffering/${CATALOG_OFFERING})" \
    "$(curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${who#*:}" ${TMF}/category/${CATEGORY})"
done
```

```
PARTNER    offering 200  category 200
PROVIDER   offering 404  category 404
ANONYMOUS  offering 404  category 404
```

Two things worth noticing. A catalog policy is asked at `read` only, so it cannot restrict ordering
on its own - but an offering the catalog hides cannot be ordered either, because the order path
reads the offering first. And a reference to a hidden entity is treated like an unknown id: the
anonymous `POST` above would have answered `400`, not `403`.

### Flow 6 - what the audit log shows

With `audit.enabled` the API writes one line per decision, and one summary per list. The scenario
sets `audit.list-detail: denied`, so a list adds a record for each entity it dropped:

```shell
kubectl logs -n provider deployment/provider-tm-forum-api-all-in-one | grep access-audit | tail -4
```

```
access permit to read product-offering urn:ngsi-ld:product-offering:3a46… for did:web:fancy-marketplace.biz: POLICY policyUid=https://mp-operation.org/policy/offering/partner-preview …
access deny   to read product-offering urn:ngsi-ld:product-offering:3a46… for did:web:someone-else.org: POLICY policyUid=https://mp-operation.org/policy/offering/partner-preview …
access list   to read ProductOffering for anonymous: COMPLETED, decided 2, permitted 1, denied 1, undecided 0 deniedByReason=[POLICY=1] deniedByPolicy=[https://mp-operation.org/policy/offering/partner-preview=1]
access deny   to read category urn:ngsi-ld:category:82c8… for anonymous: POLICY policyUid=https://mp-operation.org/policy/catalog/partner-preview …
```

The decision source is the field to read: `POLICY` is the PAP's verdict, `DEFAULT_DECISION` an
entity without a policy, and `PDP_UNAVAILABLE` a decision point that did not answer usably - which
is a deployment problem, not a policy one.

This log is also how a deployment is migrated. Switching
`ACCESS_POLICY_MODE` to `observe` decides and logs exactly as above but filters and refuses
nothing, so a provider can see which of its callers would lose access - the ones that forward no
token show up as `anonymous` - before it turns `enforce` on.

## Writing policies that this PAP understands

The API forwards the body untouched, so what a rule may say is the PAP's vocabulary, not the API's.
These are the forms used above, all of them evaluated by the ODRL-PAP in its JSON mode:

| Form | Means |
|---|---|
| `odrl:assignee: { "@id": "did:web:…" }` | the caller's identity, the issuer of the credential in its token |
| `odrl:assignee: { "@id": "vc:any" }` | any caller, an anonymous one included |
| `odrl:action: { "@id": "odrl:read" }` / `odrl:use` | which of the two decisions the rule answers |
| a `vc:type` / `vc:role` refinement on the assignee | the type of the presented credential, or a role it carries for the PAP's organization |
| `dspace:membershipType` | the membership asserted by a `MembershipCredential` in the token |

Give every policy an `odrl:uid`: it is what the audit lines and the `403` message name. Without one
they fall back to the body's digest.

Two things not to do:

* **Do not pin a catalog policy to a resource.** The same body decides the catalog, its categories
  and every offering in them, each time with the entity being read as the resource. A refinement on
  `tmf:resource` or `tmf:resourceId` pinned to the catalog would deny everything it is meant to
  admit.
* **Do not copy the connector's scoping into the top-level policy.** `fdsc-edc`'s access policies
  are scoped with an `odrl:target` that names an asset collection. Such a rule constrains the
  resource, and the API refuses it at `use` for every order. An offering offered on both paths
  carries both bodies: the term's pair as `fdsc-edc` expects it, and the plain top-level
  `accessPolicy` for the TMForum APIs.

## Configuration

Everything is set in
[`k3s/access-policy-provider.yaml`](https://github.com/FIWARE/data-space-connector/blob/main/k3s/access-policy-provider.yaml)
through the subchart's env extension point, because the TMForum API is a third-party subchart that
this umbrella does not template. The settings that matter:

| Setting | Value here | Why |
|---|---|---|
| `tm-forum-api.allInOne.image.tag` | `3.1.0-PRE-217` | the chart's appVersion has no access-policy module |
| `ACCESS_POLICY_ENABLED` | `true` | with it off, none of the beans exist and the APIs behave as before |
| `ACCESS_POLICY_MODE` | `enforce` | `observe` decides and logs but filters nothing |
| `ACCESS_POLICY_DEFAULT_DECISION` | `allow` | an entity without a policy stays public, so the other scenarios keep working |
| `ACCESS_POLICY_LEGACY_BINDINGS` | `false` | the deprecated default would read `productOfferingTerm[].accessPolicy` - the connector's EDC policy - as a visibility policy and hide every DSP offering |
| `ACCESS_POLICY_PDP_URL` / `_PATH` | `http://odrl-pap:8080` + `/validate` | the PAP of the same release |
| `ACCESS_POLICY_JWT_JWKS_URI` | `http://verifier:3000/.well-known/jwks` | in-cluster, so key refreshes do not leave through the egress proxy |
| `ACCESS_POLICY_JWT_ISSUER` | `https://verifier.mp-operations.org` | the verifier's public host, which is what it puts into `iss` |
| `ACCESS_POLICY_JWT_AUDIENCE` | unset | the local flows get their tokens from several verifier services, so `aud` is not checked; set it where every caller of the API uses the same one |
| `ACCESS_POLICY_JWT_IDENTITY_CLAIM` | `verifiableCredential.issuer` | the verifier includes the presented credential whole, so this is the issuing participant's DID |
| `ACCESS_POLICY_AUDIT_ENABLED` | `true` | the lines of [Flow 6](#flow-6---what-the-audit-log-shows) |
| `decentralizedIam.…odrl-pap.deployment.image.tag` | `2.0.1` | earlier versions map `odrl:read`, `odrl:use` and `odrl:assignee` for gateway requests only, so every forwarded policy denies |

Three settings are there because the API's 3.x line changed, not because of access policies:
`JAVA_TOOL_OPTIONS` names the storage backend (`-Dmicronaut.environments=in-memory,scorpio`, since
3.x refuses to start without one and the chart hardcodes the variable the API would otherwise read),
`GENERAL_REPLACE_ON_UPDATE=false` keeps attribute updates working on Scorpio below 6.0.0, and
`countHeader` names the header Scorpio reports the total match count in, which the page refill needs.

The limits that bound what one request may cost - `max-scan`, `max-window`, `max-concurrent-lists`,
`decision-ttl` and the rest - are left at their defaults and documented upstream in
`access-policy/README.md`.

## Prerequisites and known gaps

* **The decision point's answer field.** The pinned API build reads `permitted` from the PDP's
  answer, the ODRL-PAP writes `allow`. Until that is reconciled every policy decision is a PDP
  failure, which fails closed: a `GET` answers `404`, a list `503`, and a write referencing a
  governed entity `400`. Everything else of the chain - the schema extension, the policy's
  round-trip through Scorpio, the composition walk, the request the API sends and the verdict the
  PAP computes for it - works; this is one field name.
* **Tokens are a deployment obligation.** A request without a valid token is not rejected, it is
  decided as *anonymous*. Every caller that does not forward the user's token is anonymous too -
  `contract-management`, the EDC connector, the consent facade, and any UI backend that holds the
  user's session. Under `enforce` they get `404` for restricted entities. Give them a token the
  policies admit, or write policies that admit anonymous reads of what they need. This is why the
  marketplace is off in this scenario.
* **Who may write a catalog or category is not decided here.** A catalog passes its policy to
  everything it lists, whoever owns that entity, and the API does not authorize writes. Restrict
  `POST`/`PATCH` on `/catalog` and `/category` at the gateway, as the provider's `mp-tmf-api` route
  does.
* **Not everything is covered.** Reads outside an HTTP request (event handlers, the outbox,
  migrators) pass unfiltered, and notifications to hub and NGSI-LD subscribers are not filtered.
  Restrict `/hub` in front of the API.
* **A pre-release, pinned per scenario.** `3.1.0-PRE-217` is a major step for the TMForum API itself
  (selectable storage backends, reworked pagination, PostgreSQL support). It is pinned in this
  scenario only; the rest of the repository stays on the chart's released version.
* **The PAP pin is temporary.** `FIWARE/helm-charts`' odrl-pap chart still ships appVersion `1.9.3`.
  Drop `decentralizedIam.odrlAuthorization.odrl-pap.deployment.image.tag` once a chart with
  appVersion `2.0.1` or newer is released.

## Enabling it in your own deployment

The scenario file is the template. In your own values:

1. Point `tm-forum-api.allInOne.image.tag` (or `apis[].image`, if the APIs are deployed separately)
   at a build that carries the feature.
2. Add the `ACCESS_POLICY_*` variables to `tm-forum-api.defaultConfig.additionalEnvVars`. That list
   replaces the umbrella's, so copy the entries from
   [`values.yaml`](https://github.com/FIWARE/data-space-connector/blob/main/charts/data-space-connector/values.yaml)
   along with yours - in particular `API_EXTENSION_ENABLED`, without which an entity cannot carry a
   policy at all.
3. Point `ACCESS_POLICY_JWT_ISSUER` and `ACCESS_POLICY_JWT_JWKS_URI` at your verifier, and set
   `ACCESS_POLICY_JWT_AUDIENCE` if every caller of this API uses the same verifier service.
4. Host the policy schema somewhere your API can reach, and point your entities' `@schemaLocation`
   there. A deployment without outbound access to GitHub serves its own copy.
5. Start with `ACCESS_POLICY_MODE: observe` and `ACCESS_POLICY_AUDIT_ENABLED: true`, read which of
   your callers would lose access, then switch to `enforce`.

An existing deployment whose offerings carry the connector's policies in
`productOfferingTerm[].accessPolicy` should also read the upstream migration note on
`legacy-bindings` before it enables the feature: the deprecated default reads those bodies as
visibility policies.
