import { describe, expect, it } from 'vitest'
import { DEPLOYMENTS_RESOURCE, FindingKind, ProbeId, ProbeStatus } from '../api/scan'
import { excludesText, foundText, pendingKeyText, secretKeysText } from './infrastructureText'

describe('foundText', () => {
  it.each<[string, string[] | undefined, string]>([
    ['nothing denied', undefined, 'none is running'],
    ['the Deployment list denied', [DEPLOYMENTS_RESOURCE], 'its Deployments could not be read'],
    ['only the issuers denied', ['issuers.cert-manager.io', 'clusterissuers.cert-manager.io'], 'none is running'],
  ])('a served API without a controller, %s, names the right reason', (_name, denied, why) => {
    expect(foundText({ id: 'certManager', status: ProbeStatus.Found, denied })).toContain(`(${why})`)
  })

  const crd = { kind: FindingKind.Resource, name: 'instrumentations', version: 'v1alpha1' }
  const controller = { kind: FindingKind.Controller, name: 'opentelemetry-operator', namespace: 'otel', version: '0.128.0' }
  it.each<[string, Parameters<typeof foundText>[0], string]>([
    [
      'an own controller',
      { id: ProbeId.OTel, status: ProbeStatus.Found, items: [crd, { ...controller, ownRelease: true }] },
      'OpenTelemetry CRDs: instrumentations (v1alpha1); OpenTelemetry operator 0.128.0 found in otel (installed by this release)',
    ],
    [
      'a foreign controller',
      { id: ProbeId.OTel, status: ProbeStatus.Found, items: [crd, controller] },
      'OpenTelemetry CRDs: instrumentations (v1alpha1); OpenTelemetry operator 0.128.0 found in otel',
    ],
    [
      'CRDs only',
      { id: ProbeId.OTel, status: ProbeStatus.Found, items: [crd] },
      'OpenTelemetry CRDs: instrumentations (v1alpha1); OpenTelemetry operator: its API is served, but no controller was seen (none is running), so nothing is pre-selected',
    ],
  ])('the otel probe lists CRDs and the controller apart, %s', (_name, probe, want) => {
    expect(foundText(probe)).toBe(want)
  })
})

describe('secretKeysText', () => {
  it.each<[string, string[], string, string]>([
    ['one key, no purpose', ['ca.crt'], '', 'This Secret must hold the key ca.crt.'],
    ['two keys and a purpose', ['username', 'password'], 'Read by Scorpio.', 'This Secret must hold the keys username, password. Read by Scorpio.'],
    ['a key not named yet', [pendingKeyText('Token key')], '', 'This Secret must hold the key named in "Token key".'],
  ])('%s', (_name, keys, purpose, want) => {
    expect(secretKeysText(keys, purpose)).toBe(want)
  })
})

describe('excludesText', () => {
  it('names every excluded feature by its title', () => {
    expect(excludesText(['Credential issuer', 'Wallet clients'])).toMatch(/^This turns off Credential issuer, Wallet clients: /)
  })
})
