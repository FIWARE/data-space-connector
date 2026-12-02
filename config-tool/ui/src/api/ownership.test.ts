import { describe, expect, it } from 'vitest'
import { initialState } from '../state/reducer'
import { emptyOwnership, emptyScan, mockApi, type OwnershipBody } from '../test/api'
import { toProfile } from './profile'
import { Collision, fetchOwnership, RefusalReason, type Ownership } from './ownership'
import { FindingKind, ProbeId, ProbeStatus, type ScanResult } from './scan'

const HTTP_UNPROCESSABLE = 422
const SOURCE = 'a'.repeat(64)
const PROFILE = toProfile(initialState)
const OTHER = { name: 'provider', namespace: 'provider', chart: 'data-space-connector', version: '10.16.0', state: 'deployed' }
const SCAN: ScanResult = {
  ...emptyScan('kind-dsc'),
  probes: [{ id: ProbeId.Releases, status: ProbeStatus.Found, items: [{ kind: FindingKind.Release, name: OTHER.name, namespace: OTHER.namespace, detail: OTHER.chart, postgresCluster: true }] }],
}
const REFUSED: Ownership = {
  ...emptyOwnership(),
  otherReleases: [OTHER],
  refusals: { certManager: { dependency: 'certManager', reasons: [RefusalReason.OtherRelease], releases: [OTHER], verified: false } },
  suggestions: { certManager: { action: 'set', mode: 'cluster', probe: ProbeId.CertManager, refused: [RefusalReason.OtherRelease] } },
  collisions: [{ kind: Collision.SameRelease, release: OTHER }],
  freeTarget: { namespace: 'provider-2', releaseName: 'provider-2' },
}

describe('api/ownership', () => {
  it.each<[string, string | undefined, ScanResult | undefined, OwnershipBody]>([
    ['without a source or scan', undefined, undefined, { profile: PROFILE }],
    ['with the source and only the cluster.Result part of a scan', SOURCE, SCAN, { profile: PROFILE, sourceSha256: SOURCE, scan: { reachable: true, probes: SCAN.probes } }],
  ])('posts the profile %s and passes the abort signal on', async (_, source, scan, want) => {
    const fetchMock = mockApi()
    const controller = new AbortController()
    await expect(fetchOwnership(PROFILE, source, scan, controller.signal)).resolves.toEqual(emptyOwnership())
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/ownership')
    expect(init.method).toBe('POST')
    expect(init.signal).toBe(controller.signal)
    expect(JSON.parse(String(init.body))).toEqual(want)
  })

  it('returns refusals, collisions and the free target', async () => {
    mockApi(undefined, undefined, undefined, {}, {}, {}, {}, {}, undefined, undefined, undefined, () => REFUSED)
    await expect(fetchOwnership(PROFILE, undefined, SCAN)).resolves.toEqual(REFUSED)
  })

  it('rejects an invalid profile with the status', async () => {
    mockApi(undefined, undefined, undefined, {}, {}, {}, {}, {}, undefined, undefined, undefined, () => HTTP_UNPROCESSABLE)
    await expect(fetchOwnership(PROFILE)).rejects.toMatchObject({ status: HTTP_UNPROCESSABLE })
  })
})
