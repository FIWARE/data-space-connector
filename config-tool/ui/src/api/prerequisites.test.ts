import { describe, expect, it } from 'vitest'
import { initialState } from '../state/reducer'
import { emptyScan, mockApi, type PrerequisitesBody } from '../test/api'
import { toProfile } from './profile'
import { fetchPrerequisites, Reason, type Prerequisite } from './prerequisites'
import { FindingKind, ProbeId, ProbeStatus, type ScanResult } from './scan'

const HTTP_UNPROCESSABLE = 422
const PROFILE = toProfile(initialState)
const SCAN: ScanResult = {
  ...emptyScan('kind-dsc'),
  probes: [{ id: ProbeId.CertManager, status: ProbeStatus.Found, items: [{ kind: FindingKind.Resource, name: 'certificates.cert-manager.io' }] }],
  suggestions: { certManager: { action: 'keep', probe: ProbeId.CertManager } },
}
const CERT_MANAGER_MISSING: Prerequisite = {
  dependency: 'certManager',
  title: 'cert-manager',
  reason: Reason.NoController,
  probe: ProbeId.CertManager,
  install: {
    repo: 'jetstack',
    repoURL: 'https://charts.jetstack.io',
    chart: 'cert-manager',
    version: 'v1.21.3',
    release: 'cert-manager',
    namespace: 'cert-manager',
    set: ['crds.enabled=true'],
    why: 'cert-manager is cluster-wide.',
    doc: 'doc/deployment-integration/roles/PREREQUISITES.md',
  },
  commands: [
    'helm repo add jetstack https://charts.jetstack.io',
    'helm install cert-manager jetstack/cert-manager --version v1.21.3 --namespace cert-manager --create-namespace --set crds.enabled=true',
  ],
}

describe('api/prerequisites', () => {
  it.each<[string, ScanResult | undefined, PrerequisitesBody]>([
    ['without a scan', undefined, { profile: PROFILE }],
    ['with only the cluster.Result part of a scan', SCAN, { profile: PROFILE, scan: { reachable: true, probes: SCAN.probes } }],
  ])('posts the profile %s and passes the abort signal on', async (_, scan, want) => {
    const fetchMock = mockApi()
    const controller = new AbortController()
    await expect(fetchPrerequisites(PROFILE, scan, controller.signal)).resolves.toEqual([])
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/prerequisites')
    expect(init.method).toBe('POST')
    expect(init.signal).toBe(controller.signal)
    expect(JSON.parse(String(init.body))).toEqual(want)
  })

  it('returns the missing prerequisites with their commands', async () => {
    mockApi(undefined, undefined, undefined, {}, {}, {}, {}, {}, undefined, undefined, () => [CERT_MANAGER_MISSING])
    await expect(fetchPrerequisites(PROFILE, SCAN)).resolves.toEqual([CERT_MANAGER_MISSING])
  })

  it('rejects an invalid profile with the status', async () => {
    mockApi(undefined, undefined, undefined, {}, {}, {}, {}, {}, undefined, undefined, () => HTTP_UNPROCESSABLE)
    await expect(fetchPrerequisites(PROFILE)).rejects.toMatchObject({ status: HTTP_UNPROCESSABLE })
  })
})
