# Architecture Decision Records

Short records of decisions that are expensive to reverse or easy to re-litigate. Format is
[MADR](https://adr.github.io/madr/)-lite: context, decision, consequences, alternatives.

| # | Decision | Status | Also in |
|---|---|---|---|
| [0001](0001-oid4vp-for-participant-authentication.md) | Authenticate participants to the consent-manager over OID4VP | Accepted | |
| [0002](0002-reuse-facade-oid4vp-client.md) | Reuse the consent-facade's OID4VP client instead of implementing or importing OID4VP in Go | Accepted | `consent-facade` |
| [0003](0003-token-endpoint-not-consent-proxy.md) | The facade exposes an internal token endpoint, not a consent proxy | Accepted | `consent-facade` |
| [0004](0004-map-oid4vp-tokens-to-participants-by-did.md) | Map OID4VP tokens to participants by DID | Accepted | |
| [0005](0005-vc-based-participant-onboarding.md) | Onboard participants with a verifiable credential, not client credentials | Proposed | |
| [0006](0006-eidas-validation-in-vcverifier.md) | Validate eIDAS certificate chains inside VCVerifier, not in an external DSS service | Accepted | |
| [0007](0007-test-both-deployment-paths.md) | Test the charts both rendered and applied, and installed as Helm releases | Accepted | |
| [0009](0009-config-tool-stack.md) | Build the configuration tool as a Go core with an embedded web UI, in this repository | Proposed | |
| [0010](0010-config-tool-secret-handling.md) | The configuration tool creates secrets, but never stores their values | Proposed | |
| [0011](0011-config-tool-window-build-tag.md) | Release binaries of the configuration tool open a browser tab; the native window is an opt-in build tag | Proposed | |
| [0012](0012-config-tool-semver-library.md) | Order the configuration tool's model bundles with Masterminds/semver, the library Helm uses | Proposed | |
| [0013](0013-config-tool-roundtrip-byte-patches.md) | Round-trip values.yaml through byte patches over the source, with yaml.v3 only as the index | Proposed | |
| [0014](0014-config-tool-load-classification.md) | Load an existing values.yaml through owned markers, data-driven recognition rules and a load report | Accepted | |
| [0015](0015-config-tool-profile.md) | Keep the configuration tool's state in a deterministic, secret-free profile, saved and opened by absolute path | Proposed | |
| [0016](0016-config-tool-local-trial.md) | Ship the local trial as bundled Quick Start values with a trial descriptor and hard-coded production warnings | Proposed | |
| [0017](0017-config-tool-role-presets.md) | Keep role presets as bundle data, checked against the role guide's component matrix | Proposed | |
| [0018](0018-config-tool-deliberate-choices.md) | Keep user feature toggles sticky, scoped to the role's chart, with the core returning values only | Proposed | |
| [0019](0019-config-tool-role-change.md) | Re-apply a role's preset to untouched features only, keep answers, and confirm the change from a summary | Proposed | |
| [0020](0020-config-tool-foundations-render.md) | Keep foundations as bundle data rendered by a closed function set into a tree with provenance, pinning hand edits | Proposed | |
| [0021](0021-config-tool-l2-rules.md) | Keep L2 rules as bundle data, evaluated in the core into warnings and blocking errors addressed by open field | Proposed | |
| [0022](0022-config-tool-data-space-parameters.md) | Render only the TIR address, keep credential types and auto-registration as answers for later stories, and send outbound requests only on a button press | Proposed | |
| [0023](0023-config-tool-pinned-hosts.md) | Pin an overridden host as a given answer, report it in an answer-level diff, check host collisions, and keep hosts sub-domains of the base domain | Proposed | |
| [0024](0024-config-tool-resource-profile.md) | Default the resource profile from the environment, keep the sizing table as bundle data compiled into per-profile targets, and warn about Java components without a memory limit in production | Proposed | |
| [0025](0025-config-tool-proxy-and-private-ca.md) | Declare the egress proxy and the private CA once, fanned out through keyed list elements, per-element targets and gated targets, withholding a mechanism that would collide | Proposed | |
| [0026](0026-config-tool-infrastructure-modes.md) | Model Stage 4 dependencies as three modes compiled into mode-gated synthetic foundations, with one ingresses table and replacing TLS Secret names | Proposed | |
| [0027](0027-config-tool-databases.md) | Ask PostgreSQL and MongoDB per component through a components table, keep a shared database apart by one role and schema per component, and confirm PostGIS for Scorpio outside `bundled` | Proposed | |
| [0028](0028-config-tool-cluster-scan.md) | Scan the cluster read-only, map findings to modes as bundle data, and mark detected pre-selections | Accepted | |
| [0029](0029-config-tool-prerequisite-recommendations.md) | Recommend the install command of a missing prerequisite from a structured bundle spec, checked against the doc, and never run it | Accepted | |
| [0030](0030-config-tool-external-dependencies.md) | Point Vault, the OTLP collector and Keycloak at external services by endpoint and Secret name only, and report what still names the in-cluster component | Accepted | |
| [0031](0031-config-tool-cluster-wide-ownership.md) | Refuse bundling a cluster-wide operator beside another participant, block only a verified refusal, and suggest a namespace and release name that are free cluster-wide | Accepted | |
| [0032](0032-config-tool-feature-catalogue.md) | Features write declared leaves, share Stage 5's state, defer to mode targets, and name only keys their chart declares | Accepted | |
| [0033](0033-config-tool-feature-resolution.md) | Resolve feature toggles over requires and conflicts in a pure core, ask before turning off or overriding the file, and send unmet needs to Stage 4 | Accepted | |
| [0034](0034-config-tool-feature-configuration.md) | Configure each enabled feature on its own Stage 6 page, render only what is on, and write no key for an unanswered question | Accepted | |
| [0035](0035-config-tool-inherited-fields.md) | Compile an inherited field into a derived default, pin it with a given answer, and report every pin in one list | Accepted | |

ADRs 0002 and 0003 constrain the consent-facade's own API, so they are **mirrored** in
[consent-facade](https://github.com/SEAMWARE/consent-facade) under `doc/adr/` with the same numbers. This repository holds the
canonical copy; change it here first.

Design document ADRs 0001-0005 belong to:
[`../CONSENT_MANAGEMENT.md`](../CONSENT_MANAGEMENT.md). ADR 0006 belongs to
[`../deployment-integration/eidas/README.md`](../deployment-integration/eidas/README.md). ADR 0007 belongs to
[`../deployment-integration/local-deployment/LOCAL.MD`](../deployment-integration/local-deployment/LOCAL.MD). ADRs 0009 to
0035 belong to [`../config-tool/`](../config-tool/README.md).
