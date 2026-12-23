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

The feature itself lives in [FIWARE/tmforum-api](https://github.com/FIWARE/tmforum-api) and is
released with 3.1.0; its design, decisions and use cases are in that repository under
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
    * [Flow 2 - an offering restricted to a region](#flow-2---an-offering-restricted-to-a-region)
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

**The entity the PAP is given is the governed one, at both actions**: at `read` the entity being
read, at `use` the offering that carries the policy, rendered exactly as a `GET` on it would answer.
The `ProductOrder` or `Quote` the caller is writing never reaches the PAP; it is named in the audit
record and the log lines, and nothing else - the `403` names the offering. A `use` rule may
therefore read the offering's fields as a `read` rule does, and a rule on an order's own fields -
its `relatedParty`, its items, its prices - matches nothing. Releases before `3.1.2` sent the order instead, and refused up front every `use`
rule they could not prove decides on the caller alone; that refusal is gone.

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

* **tm-forum-api** runs the all-in-one image of the 3.1.2 release. The filter is a decorator
  around the storage port, so it covers every path into the API, with or without a gateway in front.
* **odrl-pap** is the decision point, asked at `POST /validate` in its JSON evaluation mode, which
  understands the TMForum requests from appVersion `2.0.0` on - earlier ones map `odrl:read`,
  `odrl:use` and `odrl:assignee` for gateway requests only, so every forwarded policy denies. The
  umbrella's `decentralized-iam` 3.0.3 brings `2.0.1`, so no image override is needed. Policies
  are *not* registered there: each one travels with the entity and is compiled per request. It
  answers `200 {"allow": true|false, "explanation": [ … ]}` - the explanation only on a denial - and
  `allow` is the field the API reads. Verdicts are cached in the API for 60s per policy body, action
  and caller, so a catalog of many offerings sharing a handful of policies costs a handful of calls.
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
provider's verifier. Each credential is exchanged at the verifier scope that accepts its type:
a `UserCredential` goes to the `default` scope of `mp-data-service`, a `LegalPersonCredential`
to its `legal` scope.

```shell
# Fancy Marketplace's employee, presenting a UserCredential
export PARTNER_CREDENTIAL=$(./doc/scripts/get_credential.sh https://keycloak-consumer.127.0.0.1.nip.io user-credential employee)
export PARTNER_TOKEN=$(./doc/scripts/get_access_token_oid4vp.sh https://mp-data-service.127.0.0.1.nip.io $PARTNER_CREDENTIAL default); echo ${PARTNER_TOKEN}

# the same employee of the same company, presenting its LegalPersonCredential instead
export DACH_CREDENTIAL=$(./doc/scripts/get_credential.sh https://keycloak-consumer.127.0.0.1.nip.io legal-person-credential employee)
export DACH_TOKEN=$(./doc/scripts/get_access_token_oid4vp.sh https://mp-data-service.127.0.0.1.nip.io $DACH_CREDENTIAL legal); echo ${DACH_TOKEN}

# the provider's own employee -> did:web:mp-operations.org, "somebody else" in the flows below
export PROVIDER_CREDENTIAL=$(./doc/scripts/get_credential.sh https://keycloak-provider.127.0.0.1.nip.io user-credential employee)
export PROVIDER_TOKEN=$(./doc/scripts/get_access_token_oid4vp.sh https://mp-data-service.127.0.0.1.nip.io $PROVIDER_CREDENTIAL legal); echo ${PROVIDER_TOKEN}
```

**The caller's identity is the issuer of the credential inside the token**, and the claims a policy
can read are the ones that credential carries. The three tokens differ in both, and the first two
deliberately share an identity - same company, different credential:

| Token | Credential, issued by | Identity the filter resolves | Claims a policy can constrain |
|---|---|---|---|
| `PARTNER_TOKEN` | `UserCredential`, Fancy Marketplace | `did:web:fancy-marketplace.biz` | `email`, `firstName`, `lastName`, `roles` (granted for `did:web:mp-operations.org`) |
| `DACH_TOKEN` | `LegalPersonCredential`, Fancy Marketplace | `did:web:fancy-marketplace.biz` | the same, **plus** `street`, `streetNumber`, `zipcode`, `city` = `Berlin`, `region` = `Berlin`, `country` = `DE` |
| `PROVIDER_TOKEN` | `LegalPersonCredential`, M&P Operations | `did:web:mp-operations.org` | `email`, `firstName`, `lastName`, `roles` (granted for `did:web:fancy-marketplace.biz`) - **no address claims** |

The address claims come from the `legal-person-credential` scope of the consumer's Keycloak
(`k3s/consumer.yaml`), which maps them with `oid4vc-static-claim-mapper`. Add a claim there and a
policy can constrain it; the provider's own realm maps none of them, which is why `PROVIDER_TOKEN`
fails every region rule below.

All three tokens are issued by the provider's VCVerifier, which is the issuer the filter is
configured with. Which verifier service they were requested for does not matter here: `aud` is not
checked, see [Configuration](#configuration).

Two more shell variables keep the flows short:

```shell
export TMF=https://tm-forum-api.127.0.0.1.nip.io/tmf-api/productCatalogManagement/v4
export POLICY_SCHEMA=https://raw.githubusercontent.com/FIWARE/tmforum-api/refs/heads/main/extension-schemas/tmf-access-policy.json
```

`accessPolicy` is a schema extension, so every entity carrying one has to name a `@schemaLocation`
whose schema admits it - the one above - or the write answers `400` without naming the offending
field. The API fetches that schema at every write of a policed entity and caches it, so the
address has to resolve from inside the cluster: a `400` on the first `POST` that carries a policy
is almost always an unreachable or moved schema, not a malformed policy. Check it with
`curl -sI ${POLICY_SCHEMA}` before looking anywhere else. The schema lived on the api's
`access-policy` development branch until the feature was released; that branch is gone, and the
path above is where it lives now. `.../refs/tags/3.1.2/extension-schemas/tmf-access-policy.json`
pins it to the release this scenario runs.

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

### Flow 2 - an offering restricted to a region

Naming one partner by its DID is how a bilateral agreement looks, not how a data space usually
works. The practical rule is a rule about a *property* of the caller, asserted by a credential some
issuer vouched for. Here: an offering only organisations established in Germany, Austria or
Switzerland may see and order.

`ovc:leftOperand` reads a claim of the presented credential at a JSON path, which is what makes this
expressible - the PAP has no dedicated `country` operand. One policy, two permissions carrying the
same constraint: visibility and ordering are separate decisions, and a permission for one does not
grant the other, so restricting only the read would leave the offering orderable by everyone who
can see it, and leaving the `use` permission out would leave it orderable by nobody.

```shell
export DACH_OFFERING=$(curl -k -x localhost:8888 -s -X POST ${TMF}/productOffering \
  -H 'Content-Type: application/json' \
  -d "{
    \"name\": \"M&P K8S Cluster (DACH)\",
    \"lifecycleStatus\": \"Active\",
    \"@schemaLocation\": \"${POLICY_SCHEMA}\",
    \"accessPolicy\": {
      \"@context\": {
        \"odrl\": \"http://www.w3.org/ns/odrl/2/\",
        \"ovc\": \"https://w3id.org/gaia-x/ovc/1/\"
      },
      \"@id\": \"https://mp-operation.org/policy/offering/dach-only\",
      \"odrl:uid\": \"https://mp-operation.org/policy/offering/dach-only\",
      \"@type\": \"odrl:Policy\",
      \"odrl:permission\": [
        {
          \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"vc:any\" },
          \"odrl:action\": { \"@id\": \"odrl:read\" },
          \"odrl:constraint\": {
            \"@type\": \"odrl:Constraint\",
            \"ovc:leftOperand\": \"\$.credentialSubject.country\",
            \"odrl:operator\": { \"@id\": \"odrl:isAnyOf\" },
            \"odrl:rightOperand\": [ \"DE\", \"AT\", \"CH\" ]
          }
        },
        {
          \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"vc:any\" },
          \"odrl:action\": { \"@id\": \"odrl:use\" },
          \"odrl:constraint\": {
            \"@type\": \"odrl:Constraint\",
            \"ovc:leftOperand\": \"\$.credentialSubject.country\",
            \"odrl:operator\": { \"@id\": \"odrl:isAnyOf\" },
            \"odrl:rightOperand\": [ \"DE\", \"AT\", \"CH\" ]
          }
        }
      ]
    }
  }" | jq -r '.id'); echo ${DACH_OFFERING}
```

Read it with each of the three tokens, and without one:

```shell
for who in "DACH:${DACH_TOKEN}" "PARTNER:${PARTNER_TOKEN}" "PROVIDER:${PROVIDER_TOKEN}" "ANONYMOUS:"; do
  printf '%-10s ' "${who%%:*}"
  curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}\n' \
    -H "Authorization: Bearer ${who#*:}" ${TMF}/productOffering/${DACH_OFFERING}
done
```

```
DACH       200
PARTNER    404
PROVIDER   404
ANONYMOUS  404
```

`DACH` and `PARTNER` are the **same organisation** - same identity, same DID. What differs is the
credential presented: the `LegalPersonCredential` asserts `country: DE`, the `UserCredential`
asserts no country at all, so the constraint has nothing to compare and the rule does not match.
That is the lesson of a claim-based policy: it decides on what the caller *presents*, not on who the
caller is. A deployment that means "established in the DACH region" therefore has to say which
credential may assert it, by pairing the claim with a `vc:type` constraint - see
[Writing policies that this PAP understands](#writing-policies-that-this-pap-understands).

`PROVIDER` presents a `LegalPersonCredential` too, but one issued by a realm that maps no address
claims, so it fails the same way.

A denied read is a `404` with the ordinary not-found body, indistinguishable from an id that does
not exist: a caller who may not see an offering does not learn that it is there. The same `404`
answers a `PATCH` or a `DELETE`, which read the entity before they write it.

The `use` permission is the same rule, so the token that may see the offering may order it:

```shell
printf 'DACH     order '
curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}\n' \
  -X POST https://tm-forum-api.127.0.0.1.nip.io/tmf-api/productOrderingManagement/v4/productOrder \
  -H 'Content-Type: application/json' -H "Authorization: Bearer ${DACH_TOKEN}" \
  -d "{\"productOrderItem\": [{\"id\": \"item-1\", \"action\": \"add\",
        \"productOffering\": {\"id\": \"${DACH_OFFERING}\"}}]}"
```

```
DACH     order 201
```

`PARTNER` never gets as far as a `403` for this offering: it may not read it, so the reference in
its order cannot be resolved and the write answers `400` - a denied read looks like a missing
entity to reference validation, the same effect [Flow 5](#flow-5---a-private-catalog-hides-what-it-lists)
shows for a hidden category. An offering that is visible to everyone and orderable by some is
[Flow 4](#flow-4---visible-but-not-orderable).

### Flow 3 - the list stays consistent

The interesting half of the feature. A filter that removed items from a finished response would
leave `X-Total-Count`, the `Link` relations and the `206` status describing a collection the caller
cannot see. Here the page is refilled from storage until it is full, and the counts describe only
the permitted subsequence:

```shell
for who in "DACH:${DACH_TOKEN}" "ANONYMOUS:"; do
  echo "== ${who%%:*}"
  curl -k -x localhost:8888 -s -D - -o /tmp/offerings.json \
    -H "Authorization: Bearer ${who#*:}" ${TMF}/productOffering | grep -i 'x-total-count'
  jq -r '.[].name' /tmp/offerings.json
done
```

```
== DACH
X-Total-Count: 2
M&P K8S Cluster (DACH)
Public offering
== ANONYMOUS
X-Total-Count: 1
Public offering
```

Nothing in the anonymous answer says that something was left out. That is the intent; the audit log
is where the provider sees it ([Flow 6](#flow-6---what-the-audit-log-shows)).

### Flow 4 - visible, but not orderable

An offering the whole data space may browse, but only an organisation that presents a credential of
the right kind may order. The `read` permission admits `vc:any` - the PAP's "any requesting party" -
and the `use` permission requires a `LegalPersonCredential`, which is a statement about the caller
and nothing else.

`vc:type` reads the credential's type array, and `odrl:hasPart` asks whether the array contains the
value:

```shell
export BROWSE_OFFERING=$(curl -k -x localhost:8888 -s -X POST ${TMF}/productOffering \
  -H 'Content-Type: application/json' \
  -d "{
    \"name\": \"Browse-only offering\",
    \"lifecycleStatus\": \"Active\",
    \"@schemaLocation\": \"${POLICY_SCHEMA}\",
    \"accessPolicy\": {
      \"@context\": {
        \"odrl\": \"http://www.w3.org/ns/odrl/2/\",
        \"ovc\": \"https://w3id.org/gaia-x/ovc/1/\"
      },
      \"@id\": \"https://mp-operation.org/policy/offering/browse-legal-person\",
      \"odrl:uid\": \"https://mp-operation.org/policy/offering/browse-legal-person\",
      \"@type\": \"odrl:Policy\",
      \"odrl:permission\": [
        { \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"vc:any\" },
          \"odrl:action\": { \"@id\": \"odrl:read\" } },
        { \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"vc:any\" },
          \"odrl:action\": { \"@id\": \"odrl:use\" },
          \"odrl:constraint\": {
            \"@type\": \"odrl:Constraint\",
            \"odrl:leftOperand\": { \"@id\": \"vc:type\" },
            \"odrl:operator\": { \"@id\": \"odrl:hasPart\" },
            \"odrl:rightOperand\": \"LegalPersonCredential\"
          } }
      ]
    }
  }" | jq -r '.id'); echo ${BROWSE_OFFERING}

# both tokens see it ...
for who in "DACH:${DACH_TOKEN}" "PARTNER:${PARTNER_TOKEN}"; do
  printf '%-8s read  ' "${who%%:*}"
  curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}\n' \
    -H "Authorization: Bearer ${who#*:}" ${TMF}/productOffering/${BROWSE_OFFERING}
done

# ... and only the one presenting the LegalPersonCredential may order it
for who in "DACH:${DACH_TOKEN}" "PARTNER:${PARTNER_TOKEN}"; do
  printf '%-8s order ' "${who%%:*}"
  curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}\n' \
    -X POST https://tm-forum-api.127.0.0.1.nip.io/tmf-api/productOrderingManagement/v4/productOrder \
    -H 'Content-Type: application/json' -H "Authorization: Bearer ${who#*:}" \
    -d "{\"productOrderItem\": [{\"id\": \"item-1\", \"action\": \"add\",
          \"productOffering\": {\"id\": \"${BROWSE_OFFERING}\"}}]}"
done
```

```
DACH     read  200
PARTNER  read  200
DACH     order 201
PARTNER  order 403
```

The refused order names the policy that refused it:

```
{"code":"FORBIDDEN","reason":"Forbidden","message":"The requested operation is not permitted - urn:ngsi-ld:product-offering:4a00… may not be ordered: its access policy https://mp-operation.org/policy/offering/browse-legal-person does not grant use to this caller. Present a credential that this policy accepts, or ask the offering's provider which one it requires.","status":"FORBIDDEN"}
```

Which is exactly the right message here: the caller *can* satisfy the policy, by coming back with
the credential it requires. Three rules of thumb follow from this flow:

* **Restate the restriction on the `use` permission.** A policy with `read` rules only leaves the
  offering unorderable by anyone, and a `use` permission without the restriction makes the
  visibility rule a nicety rather than a control.
* **A `use` rule is judged against the offering, not the order.** The PAP is given the offering that
  carries the policy, as a `GET` on it would answer, so a `use` rule may read the offering's fields
  exactly as a `read` rule may, and a caller cannot satisfy one with what it writes into its own
  order. The flip side: a rule on the order itself - its `relatedParty`, its items, its prices -
  finds no such field on the offering and matches nothing, so "orders of at most ten seats" has no
  form here.
* **A claim of the credential decides an order as well as a read.** `vc:type` is a choice in this
  flow, not a workaround: the region rule of
  [Flow 2](#flow-2---an-offering-restricted-to-a-region) sits on that offering's `use` permission
  too. Releases before `3.1.2` refused any `use` rule they could not prove reads the caller alone,
  which a JSON path never is; such an order answered `403` with *"its access policy ... cannot be
  evaluated for use"*. That message is still in use, but now only for a policy body the API cannot
  read at all - a denial by the PAP says *"does not grant use to this caller"*, as above. See
  [Writing policies that this PAP understands](#writing-policies-that-this-pap-understands).

### Flow 5 - a private catalog hides what it lists

A catalog's policy decides the catalog, the categories in it and every offering in those categories.
The offerings need no policy of their own - which is how a provider restricts a whole preview
catalog with one body.

A third kind of rule, and the one that scales furthest in practice: not where the caller is, but
what its organisation authorised it to do. `vc:role` reads the roles the presented credential
asserts **for the organisation running this PAP** (`GENERAL_ORGANIZATION_DID`, here
`did:web:mp-operations.org`), so a provider can open a catalog to everyone its partners named a
representative, without listing a single DID:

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
      \"@id\": \"https://mp-operation.org/policy/catalog/representatives\",
      \"odrl:uid\": \"https://mp-operation.org/policy/catalog/representatives\",
      \"@type\": \"odrl:Policy\",
      \"odrl:permission\": [
        { \"odrl:assigner\": { \"@id\": \"did:web:mp-operations.org\" },
          \"odrl:assignee\": { \"@id\": \"vc:any\" },
          \"odrl:action\": { \"@id\": \"odrl:read\" },
          \"odrl:constraint\": {
            \"@type\": \"odrl:Constraint\",
            \"odrl:leftOperand\": { \"@id\": \"vc:role\" },
            \"odrl:operator\": { \"@id\": \"odrl:hasPart\" },
            \"odrl:rightOperand\": \"REPRESENTATIVE\" } }
      ]
    }
  }"

# an offering in that category, with no policy of its own. It is written with the partner's token:
# the category now belongs to a catalog that hides it, so an anonymous writer cannot even reference it
export CATALOG_OFFERING=$(curl -k -x localhost:8888 -s -X POST ${TMF}/productOffering \
  -H 'Content-Type: application/json' -H "Authorization: Bearer ${PARTNER_TOKEN}" \
  -d "{\"name\": \"Offering in the preview catalog\", \"lifecycleStatus\": \"Active\",
       \"category\": [ { \"id\": \"${CATEGORY}\" } ]}" | jq -r '.id')

for who in "DACH:${DACH_TOKEN}" "PARTNER:${PARTNER_TOKEN}" "PROVIDER:${PROVIDER_TOKEN}" "ANONYMOUS:"; do
  printf '%-10s offering %s  category %s\n' "${who%%:*}" \
    "$(curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${who#*:}" ${TMF}/productOffering/${CATALOG_OFFERING})" \
    "$(curl -k -x localhost:8888 -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${who#*:}" ${TMF}/category/${CATEGORY})"
done
```

```
DACH       offering 200  category 200
PARTNER    offering 200  category 200
PROVIDER   offering 404  category 404
ANONYMOUS  offering 404  category 404
```

Both of Fancy Marketplace's credentials carry `roles` for `did:web:mp-operations.org`, and its
employee holds `REPRESENTATIVE` there - so unlike the region rule, this one does not care which of
the two was presented. The provider's own employee holds roles too, but targeted at
`did:web:fancy-marketplace.biz`, which this PAP is not: `vc:role` returns nothing and the rule does
not match.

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
access permit to read product-offering urn:ngsi-ld:product-offering:3a46… for did:web:fancy-marketplace.biz: POLICY policyUid=https://mp-operation.org/policy/offering/dach-only …
access deny   to read product-offering urn:ngsi-ld:product-offering:3a46… for did:web:mp-operations.org: POLICY policyUid=https://mp-operation.org/policy/offering/dach-only …
access list   to read ProductOffering for anonymous: COMPLETED, decided 2, permitted 1, denied 1, undecided 0 deniedByReason=[POLICY=1] deniedByPolicy=[https://mp-operation.org/policy/offering/dach-only=1]
access deny   to read category urn:ngsi-ld:category:82c8… for anonymous: POLICY policyUid=https://mp-operation.org/policy/catalog/representatives …
```

The decision source is the field to read: `POLICY` is the PAP's verdict, `DEFAULT_DECISION` an
entity without a policy, and `PDP_UNAVAILABLE` a decision point that did not answer usably - which
is a deployment problem, not a policy one.

With claim-based rules the log is also the only place that distinguishes *"this caller is not
admitted"* from *"this caller did not present the credential the rule reads"*. Both are a `POLICY`
denial with the same `404` on the wire; the difference is the token, and the identity in the line is
the same in either case - as [Flow 2](#flow-2---an-offering-restricted-to-a-region) shows.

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
| `ovc:leftOperand: "$.credentialSubject.<path>"` | **any claim** of the presented credential, addressed by JSON path - `country`, `region`, `city`, `zipcode`, whatever the issuer maps |
| `odrl:leftOperand: { "@id": "vc:type" }` | the credential's type array; use with `odrl:hasPart` |
| `odrl:leftOperand: { "@id": "vc:role" }` | the roles the credential asserts for the organization running this PAP (`GENERAL_ORGANIZATION_DID`); use with `odrl:hasPart` |
| `odrl:leftOperand: { "@id": "vc:currentParty" }` | the credential's issuer, i.e. the caller's identity as a left operand - the form to use with `odrl:isNoneOf` for an exclusion list |
| `json:subjectValue: "$.identity"` | the resolved identity, for the same purpose without reading the credential |
| `odrl:leftOperand: { "@id": "tmf:lifecycleStatus" }` | the governed entity's lifecycle status; at `use` that is the offering being ordered |
| `odrl:dayOfWeek`, `odrl:hourOfDay`, `odrl:dateTime` | decision time, for a preview window |
| `dspace:membershipType` | the membership asserted by a `MembershipCredential` **among the presented credentials** |

Operators: `odrl:eq`, `odrl:neq`, `odrl:isAnyOf` / `odrl:anyOf`, `odrl:isNoneOf`, `odrl:isAllOf`,
`odrl:isPartOf`, `odrl:hasPart`, `odrl:regex`, `odrl:lt` / `lteq` / `gt` / `gteq`. Several
constraints combine under `odrl:and`, `odrl:or` or `odrl:xone` in an
`odrl:LogicalConstraint`, whose members go in an `@list`.

Three limits are worth knowing before writing a claim-based rule:

* **`ovc:leftOperand` and the `vc:` operands read the first presented credential only.** A caller
  that presents several gets a decision on credential one. `dspace:membershipType` is the exception:
  it scans all of them for a `MembershipCredential` - but none of the `mp-data-service` scopes the
  flows use requests one, so that operand decides nothing with these tokens.
* **A missing claim is not `false`, it is undefined**, and an undefined left operand never matches.
  A rule on `country` silently excludes every caller whose credential does not assert one, which is
  the effect [Flow 2](#flow-2---an-offering-restricted-to-a-region) shows. Pair the claim with a
  `vc:type` constraint when it matters which credential asserted it.
* **`vc:country` and `odrl:spatial` are not available here.** `doc/access-policies/POLICY_EXAMPLES.md`
  in tmforum-api uses them, and its own vocabulary table marks both as *new*: this PAP does not
  implement them, and a policy using them resolves to undefined and denies everyone. On
  odrl-pap `2.0.1` the equivalent is `ovc:leftOperand` with a JSON path, as used above.

A rule may constrain the governed entity at either action, because at `use` that entity is the
offering and not the order the caller wrote. What the caller writes cannot be constrained at all:
no operand reaches the order or quote being created.

Give every policy an `odrl:uid`: it is what the audit lines and the `403` message name. Without one
they fall back to the body's digest.

Two things not to do:

* **Do not pin a catalog policy to a resource.** The same body decides the catalog, its categories
  and every offering in them, each time with the entity being read as the resource. A refinement on
  `tmf:resource` or `tmf:resourceId` pinned to the catalog would deny everything it is meant to
  admit.
* **Do not copy the connector's scoping into the top-level policy.** `fdsc-edc`'s access policies
  are scoped with an `odrl:target` that names an asset collection. The API forwards it, and the PAP
  judges that target against the offering at both actions - which an asset collection does not
  describe, so the rule denies everyone. An offering offered on both paths carries both bodies: the
  term's pair as `fdsc-edc` expects it, and the plain top-level `accessPolicy` for the TMForum
  APIs.

## Configuration

Everything is set in
[`k3s/access-policy-provider.yaml`](https://github.com/FIWARE/data-space-connector/blob/main/k3s/access-policy-provider.yaml),
as values of the `tm-forum-api` subchart. Since its chart 0.20.1 the filter has keys of its own
under `tm-forum-api.defaultConfig.accessPolicy`, which render one `ACCESS_POLICY_*` variable per key
set and nothing at all while `enabled` is false. The settings that matter:

| Setting | Value here | Why |
|---|---|---|
| `tm-forum-api.allInOne.image.tag` | `3.1.2` | the chart's appVersion, which `charts/data-space-connector/values.yaml` pins back to `2.2.1` for every other deployment |
| `accessPolicy.enabled` | `true` | with it off, none of the beans exist and the APIs behave as before |
| `accessPolicy.mode` | `enforce` | `observe` decides and logs but filters nothing |
| `accessPolicy.defaultDecision` | `allow` | an entity without a policy stays public, so the other scenarios keep working |
| `accessPolicy.legacyBindings` | `false` | the deprecated default would read `productOfferingTerm[].accessPolicy` - the connector's EDC policy - as a visibility policy and hide every DSP offering |
| `accessPolicy.pdp.url` / `.path` | `http://odrl-pap:8080` + `/validate` | the PAP of the same release |
| `accessPolicy.pdp.timeout` | `5s` | the PAP compiles each policy to rego and pushes it to its OPA before answering |
| `accessPolicy.jwt.jwksUri` | `https://verifier.mp-operations.org/.well-known/jwks` | the API refuses a plain-http key set outside loopback, and the verifier serves https only on its ingress |
| `accessPolicy.jwt.issuer` | `https://verifier.mp-operations.org` | the verifier's public host, which is what it puts into `iss` |
| `accessPolicy.jwt.audience` | `data-service` | **required** while enabled; the verifier puts the service a token was requested for into `aud`, and every flow here takes its token from `mp-data-service` |
| `accessPolicy.jwt.identityClaim` | `verifiableCredential.issuer` | the verifier includes the presented credential whole, so this is the issuing participant's DID |
| `accessPolicy.audit.enabled` / `.listDetail` | `true` + `denied` | the lines of [Flow 6](#flow-6---what-the-audit-log-shows) |

One setting is there because the API's 3.x line changed, not because of access policies:
`countHeader` names the header Scorpio reports the total match count in, which the page refill
needs. The backend itself is not restated - the chart's values already carry
`defaultConfig.storageBackend: scorpio` (3.x defaults to PostgreSQL and refuses to start on broker
settings without a backend named; the subchart renders it after the cache environment, giving
`in-memory,scorpio`) and `replaceOnUpdate: false`, which keeps attribute updates working on Scorpio
below 6.0.0, where naming the broker would otherwise turn them into replaces. See
[TMFORUM_STORAGE.md](./TMFORUM_STORAGE.md).

Three more are there because of k3s alone. `verifier.mp-operations.org` resolves to `127.0.0.1`
inside a pod and its ingress certificate is signed by the cluster CA, so the key-set fetch goes
through the squid proxy and skips the peer check, exactly as the consent-manager does in
`k3s/consent-trust-anchor-components.yaml`. A verifier with a publicly trusted certificate needs
none of this.

Since `3.1.1` the fetch has an HTTP client of its own, so those three settings name it:
`MICRONAUT_HTTP_SERVICES_JWKS_PROXY_TYPE`, `..._PROXY_ADDRESS` and
`..._SSL_INSECURE_TRUST_ALL_CERTIFICATES`. Every outgoing call of the API is on a named client -
`jwks`, `notifications` (hub delivery), `pdp`, `ngsi`, `ngsihealth` - each configured under
`micronaut.http.services.<id>.*`. Configure the one that needs it rather than
`micronaut.http.client.*`: on 3.1.0 the key set and the hub callbacks shared the unnamed default
client, so a proxy or a trust-all flag meant for the verifier applied to every hub callback too.
Two details of the named clients are worth knowing: a single `services.<id>.ssl.*` key replaces the
default ssl block whole instead of merging into it, so repeat every ssl setting that client still
needs, and `services.<id>.proxy-type: direct` is how a client opts out of a proxy set on the
default one.

The limits that bound what one request may cost - `max-scan`, `max-window`, `max-concurrent-lists`,
`decision-ttl` and the rest - have no chart keys, are left at their defaults, and are documented
upstream in `access-policy/README.md`.

## Prerequisites and known gaps

* **The API build has to read the PAP's answer field.** `tmforum-api` 3.1.0 and newer - this
  scenario runs `3.1.2` - reads `allow`, which is what the ODRL-PAP writes. Builds before it read a
  `permitted` field the PAP never sent, and on one of those every policy decision is a PDP failure,
  which fails closed: a `GET` answers `404` with the audit reason `PDP_UNAVAILABLE … PDP answer
  unparsable`, a list `503`, and a write referencing a governed entity `400`. A flow that answers
  that way is a sign the image tag moved.
* **Tokens are a deployment obligation.** A request without a valid token is not rejected, it is
  decided as *anonymous*. Every caller that does not forward the user's token is anonymous too -
  `contract-management`, the EDC connector, the consent facade, and any UI backend that holds the
  user's session. Under `enforce` they get `404` for restricted entities. Give them a token the
  policies admit, or write policies that admit anonymous reads of what they need. This is why the
  marketplace is off in this scenario.
* **What the caller writes is not part of any decision.** Since `3.1.2` the entity sent to the PAP
  at `use` is the offering, not the `ProductOrder` or `Quote` being written, which is what lets a
  `use` rule read a credential claim or the offering's own fields. The order itself is not
  constrainable in exchange: no operand reaches its `relatedParty`, its items or its prices, so a
  rule such as "orders of at most ten seats" has no form. Up to `3.1.1` the order was sent, and
  every `use` rule the API could not prove decides on the caller alone - a claim path among them -
  was refused for every caller before the PAP was asked.

* **Who may write a catalog or category is not decided here.** A catalog passes its policy to
  everything it lists, whoever owns that entity, and the API does not authorize writes. Restrict
  `POST`/`PATCH` on `/catalog` and `/category` at the gateway, as the provider's `mp-tmf-api` route
  does.
* **Not everything is covered.** Reads outside an HTTP request (event handlers, the outbox,
  migrators) pass unfiltered, and notifications to hub and NGSI-LD subscribers are not filtered.
  Restrict `/hub` in front of the API.
* **3.x, pinned per scenario.** The umbrella depends on the `tm-forum-api` chart that carries the
  feature (0.21.1, appVersion `3.1.2`) but pins `allInOne.image.tag` and `defaultConfig.image.tag`
  back to `2.2.1`, so no deployment is moved onto the api's 3.x line by a chart bump: 3.x is a major
  step for the TMForum API itself (selectable storage backends, reworked pagination, PostgreSQL
  support). This scenario is the one place that opts in, by restating the tag.
* **The PAP's permissions are alternatives now.** From appVersion `2.0.0` on, a policy with several
  `odrl:permission` entries admits a request that satisfies any one of them, where an older PAP
  required all. It applies to the gateway policies as much as to the ones that travel with an
  entity. Nothing this chart creates has more than one permission, but a hand-written policy may;
  a PAP started on a database written before `2.0.0` names the policies it has not retranslated in
  a startup warning.
* **The token settings are checked at startup, not at the first request.** An enabled filter
  without `jwt.jwksUri`, `jwt.issuer` or `jwt.audience` aborts the API's startup, and so does a
  `jwksUri` that is plain http on anything but a loopback host: without an audience any token the
  same issuer minted for another relying party would be accepted here, and an http key set can be
  substituted by whoever is on that network path. Both are deliberate, so plan for an https key set
  and one audience per deployment rather than expecting the filter to start without them.

## Enabling it in your own deployment

The scenario file is the template. In your own values:

1. Point `tm-forum-api.allInOne.image.tag` (or `defaultConfig.image.tag`, if the APIs are deployed
   separately) at a build that carries the feature, `3.1.0` or newer - `3.1.2`, what this scenario
   runs, is the first that decides an order against the offering rather than against the order.
   Both keys are pinned to `2.2.1` in the chart's values, so this step is needed even on a chart
   whose appVersion already carries it. The storage backend is already named by the chart's values
   (`defaultConfig.storageBackend`); change it only if yours is not Scorpio.
2. Set `tm-forum-api.defaultConfig.accessPolicy.enabled: true` and the rest of that block. Nothing
   has to be restated: the keys are the subchart's own, and `additionalEnvVars` keeps whatever the
   umbrella set there - in particular `API_EXTENSION_ENABLED`, without which an entity cannot carry
   a policy at all.
3. Point `accessPolicy.jwt.issuer` and `accessPolicy.jwt.jwksUri` at your verifier, over https, and
   set `accessPolicy.jwt.audience` to the verifier service your callers take their tokens from.
   All three are required; see the startup check under [known gaps](#prerequisites-and-known-gaps).
4. Host the policy schema somewhere your API can reach, and point your entities' `@schemaLocation`
   there. A deployment without outbound access to GitHub serves its own copy.
5. Start with `accessPolicy.mode: observe` and `accessPolicy.audit.enabled: true`, read which of
   your callers would lose access, then switch to `enforce`.

An existing deployment whose offerings carry the connector's policies in
`productOfferingTerm[].accessPolicy` should also read the upstream migration note on
`legacy-bindings` before it enables the feature: the deprecated default reads those bodies as
visibility policies.
