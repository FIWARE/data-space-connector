import { describe, expect, it } from 'vitest'
import { DEPLOYMENTS_RESOURCE, ProbeStatus } from '../api/scan'
import { foundText } from './infrastructureText'

describe('foundText', () => {
  it.each<[string, string[] | undefined, string]>([
    ['nothing denied', undefined, 'none is running'],
    ['the Deployment list denied', [DEPLOYMENTS_RESOURCE], 'its Deployments could not be read'],
    ['only the issuers denied', ['issuers.cert-manager.io', 'clusterissuers.cert-manager.io'], 'none is running'],
  ])('a served API without a controller, %s, names the right reason', (_name, denied, why) => {
    expect(foundText({ id: 'certManager', status: ProbeStatus.Found, denied })).toContain(`(${why})`)
  })
})
