# 0048 - The Operator role renders the trust-anchor chart through the connector's paths, with per-chart feature bodies

**Status:** Accepted
**Date:** 2026-12-18
**Applies to:** the configuration tool (`dsc-config`), `FIWARE/data-space-connector`
**Context doc:** [`../config-tool/FEATURE_MODEL.md`](../config-tool/FEATURE_MODEL.md#operator-role-trust-anchor-chart)
**Amends:** [ADR 0026](0026-config-tool-local-trial.md) §6 (every trial output reopens),
[ADR 0027](0027-config-tool-role-presets.md) (a role offers a feature of another chart when its chart declares a body),
[ADR 0044](0044-config-tool-feature-configuration.md) (feature questions gain `targets:`)

## Context

US-5.8 (#144) of [`USER_STORIES.md`](../config-tool/USER_STORIES.md): the Operator role must produce a complete
trust-anchor `values.yaml` through the same load, render, validation, round-trip and export paths as the connector.

What the tool had before this story:

- The trust-anchor bundle (`model/1.3.6/`) held `topLevelKeys` and two foundations without targets.
- Load picked a `data-space-connector` bundle for every file. The trial wrote no chart version into the trust-anchor
  header, because loading read it as a connector version (ADR 0026 §6).
- The bodies of `ta.registry`, `ta.onboarding` and `consent.authority` sat in the connector bundle, and every consumer
  (render, rules, requirements, Advanced, Stage 6, server, CLI) read that catalogue whatever the target chart.
- Roles must equal `KnownRoles`, so the trust-anchor bundle cannot declare roles of its own.
- `Feature.Secrets` was a `[]string` placeholder, and the trust-anchor chart had no `values.schema.json`, so L1
  validation was a silent no-op for the Operator.

## Decision

### 1. One catalogue, per-chart feature bodies

The catalogue stays in the connector bundle and keeps each feature's id, title, summary, group, chart, docs,
consequence and offers. A feature's *body* (`keys`, `renders`, `questions`, `secrets`, `requires`, `conflicts`,
`needs`, `suggests`) lives in the bundle of the chart it configures. A bundle without `roles:` may declare only bodies,
each naming a catalogue id. `model.RoleCatalogue(bundles, chart, version)` returns the catalogue with the target
bundle's bodies merged in, and every consumer reads that view, so no path reads the connector's catalogue for a
trust-anchor target. Bodies are checked against their own chart's keys.

A role of chart C may offer a catalogue feature of another chart only when C's Latest bundle declares a body for it.

### 2. No layout change; the chart is detected

Bundle versions are the chart versions a bundle serves, not the chart at HEAD (`10.16.0` serves chart 10.24.6, `1.3.6`
serves 1.5.6), so a change bumps `revision`. The two numbers differ, so the one-directory-per-version layout stays.
`model.Versions` refuses two charts sharing a bundle version, because load relies on it:

1. the header's chart version, resolved across the bundles of all charts;
2. otherwise `load.DetectChart`: the chart whose `topLevelKeys`, counting only keys no other chart declares, the file
   holds most of, by a lead of at least `minChartLead`;
3. otherwise `DefaultChart`, with a report note.

The header format is unchanged. `POST /api/load` returns the detected chart and the UI makes it the target, so loading a
trust-anchor file offers only Operator. This amends ADR 0026 §6: the trial writes every target's chart version into
its header, and all three outputs reopen against their own chart.

### 3. What the Operator is not offered

The trust-anchor chart has no `dataSpaceConfig`, tracing or OTEL keys; the separate `consent-authority` connector
release serves them. `dsp.config`, `obs.tracing` and `obs.traceStore` therefore stay `not-offered`, and no OTLP
dependency is declared. `obs.metrics` gets a trust-anchor body (`consent-manager.serviceMonitor`, the
`metricsScrapers` network-policy list, `requires: [consent.authority]`) and is `available`.

### 4. The facade's holder DID is a question

The facade presents the DID and OperatorCredential of the `consent-authority` release. The trust-anchor chart has no
identity of its own, so a `did.*` foundation would assert one it does not have. The DID is the required question
`consent.authority.holderDid`, and the two Secrets it uses are `secretRef` questions.

### 5. Feature questions take `targets:`

A question's `renders` are copy-only, index-free leaves, because load reads them back. The facade's OID4VP leaves need
more: `const` switches that follow an answer, and an owned list written whole. A question therefore gains `targets:`,
compiled by the same `compileTarget` as foundation targets (`fn` `copy`/`const`/`tpl`, `requires`, indices into a list
written whole from index 0, `element` with a `lists:` row). Each path sits under one of the feature's `keys` and gets
the feature gate. Load never reads targets back, so a value worth reopening needs a `recognize:` rule
(`consent-facade.oid4vp.credentials[0].secretName`). Gated `consent.*` foundations were rejected: they would put
these answers on Stage 3 for every Operator instead of on the feature's page.

### 6. URL keys derive from hosts by `tpl`

`host.consentManager` and `host.consentFacade` are hostname foundations; `consentManagerUrl` and `selfUrl` are `tpl`
targets `https://{{ .host.* }}`. `inheritsFrom` copies the bare host and cannot add the scheme.

### 7. Class-A secrets are typed feature entries

`Feature.Secrets` becomes `[]FeatureSecret`: `name` and `nameFrom` (the leaf the chart reads the name from), `keys`,
`purpose`, `class: bootstrap`, `neededWhen` (the consumer's switch), `createdBy: {kind: job, switches}` (all must be
true), `rotation: never` and optional `otherwise: user`. Every leaf is read from the composed values, so a hand
override wins over a feature render. The entries join `requirements.Secrets` with `CreatedBy`; there is no parallel
mechanism, and no secret value is read or written. `consent.authority` declares `consent-manager-env` and
`consent-manager-signing-keys`, matching the setup Job.

### 8. The trust-anchor chart has a values schema

`.github/scripts/values-schema.sh` takes the chart directory, and `charts/trust-anchor/values.schema.json` is generated
like the connector's: subchart keys and open maps are `additionalProperties: true`. CI checks it is current and
lints every values file the repo installs the chart with. `make chart-sync` copies it into `model/1.3.6/chart/`, so
`internal/validate` and Advanced work for the Operator.

## Consequences

- `internal/render/trustanchor_test.go` reproduces `k3s/trust-anchor.yaml` and
  `k3s/consent-trust-anchor-components.yaml`, with an exclusion table for the k3s-only leaves; a broken target path
  fails it.
- A third chart needs a bundle version no other chart uses; `model.Versions` fails otherwise.
- The trust-anchor chart now refuses unknown own keys that Helm used to ignore.
- Proxy, replica and security-context leaves of the consent components stay outside the model.

## Alternatives

- **A directory per chart** (`model/<chart>/<version>/`). Not needed while versions differ, and it would move every
  embed path and profile reference.
- **Roles in the trust-anchor bundle.** Roles must be the same five everywhere; a second catalogue would drift.
- **A chart name in the header.** Changes the header format of every generated file for information the version
  already carries.
- **Offering `obs.tracing` and `dsp.config` with an empty body.** The toggle would write nothing.
