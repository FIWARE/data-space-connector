import { describe, expect, it } from 'vitest'
import { emptyScan, mockApi } from '../test/api'
import { fetchScan, scanNonce, scanProgressOf, type ScanParams } from './scan'

const HTTP_BAD_REQUEST = 400
const SCAN_ID = 'scan-1'
const PARAMS: ScanParams = {
  kubeconfig: '/home/me/.kube/config',
  context: 'kind-dsc',
  release: 'provider',
  namespace: 'provider',
  chart: 'data-space-connector',
  version: '10.16.0',
  id: SCAN_ID,
}

describe('api/scan', () => {
  it('scans with GET, every parameter in the query, and passes the abort signal on', async () => {
    const fetchMock = mockApi()
    const controller = new AbortController()
    await expect(fetchScan(PARAMS, controller.signal)).resolves.toEqual(emptyScan('kind-dsc'))
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    const parsed = new URL(url, 'http://localhost')
    expect(parsed.pathname).toBe('/api/cluster/scan')
    expect(Object.fromEntries(parsed.searchParams)).toEqual(PARAMS)
    expect(init.method).toBeUndefined()
    expect(init.signal).toBe(controller.signal)
  })

  it('rejects bad parameters with the status', async () => {
    mockApi(undefined, undefined, undefined, {}, {}, {}, {}, {}, undefined, () => HTTP_BAD_REQUEST)
    await expect(fetchScan(PARAMS)).rejects.toMatchObject({ status: HTTP_BAD_REQUEST })
  })

  it.each([
    ['its own probe', { type: 'scanProbe', payload: { id: SCAN_ID, probe: 'certManager', status: 'found' } }, { probe: 'certManager', status: 'found' }],
    ['a foreign id', { type: 'scanProbe', payload: { id: 'scan-2', probe: 'certManager', status: 'found' } }, undefined],
    ['the done event', { type: 'scanDone', payload: { id: SCAN_ID } }, undefined],
    ['another event type', { type: 'trial', payload: { id: SCAN_ID, probe: 'otel', status: 'found' } }, undefined],
    ['no payload', { type: 'scanProbe' }, undefined],
    ['a malformed probe', { type: 'scanProbe', payload: { id: SCAN_ID, probe: 1, status: 'found' } }, undefined],
  ])('reads %s from a progress event', (_name, event, want) => {
    expect(scanProgressOf(event, SCAN_ID)).toEqual(want)
  })

  it('makes a fresh nonce of letters, digits and dashes each time', () => {
    const a = scanNonce()
    const b = scanNonce()
    expect(a).not.toBe(b)
    expect(a).toMatch(/^[A-Za-z0-9-]+$/)
  })
})
