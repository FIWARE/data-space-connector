import { describe, expect, it } from 'vitest'
import { DEPLOYMENTS_RESOURCE, ProbeStatus } from '../api/scan'
import { excludesText, foundText, pendingKeyText, secretKeysText } from './infrastructureText'

describe('foundText', () => {
  it.each<[string, string[] | undefined, string]>([
    ['nothing denied', undefined, 'none is running'],
    ['the Deployment list denied', [DEPLOYMENTS_RESOURCE], 'its Deployments could not be read'],
    ['only the issuers denied', ['issuers.cert-manager.io', 'clusterissuers.cert-manager.io'], 'none is running'],
  ])('a served API without a controller, %s, names the right reason', (_name, denied, why) => {
    expect(foundText({ id: 'certManager', status: ProbeStatus.Found, denied })).toContain(`(${why})`)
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
