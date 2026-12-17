import { afterEach, describe, expect, it, vi } from 'vitest'
import { initialState } from '../state/reducer'
import { mockApi, REPORT, type AdvancedBody } from '../test/api'
import { fetchAdvanced, type AdvancedResult } from './advanced'
import { ApiError } from './client'
import { toProfile } from './profile'

const HTTP_NOT_FOUND = 404
const PROFILE = toProfile(initialState)
const RESULT: AdvancedResult = {
  fields: [{ path: 'tracing.samplingRatio', type: 'number', default: 1, source: 'schema', value: null, origin: 'default' }],
  count: 1,
}

afterEach(() => vi.unstubAllGlobals())

describe('api/advanced', () => {
  it.each<[string, string | undefined]>([
    ['without a load', undefined],
    ['naming the held load', REPORT.sha256],
  ])('posts the profile and feature %s', async (_, sha) => {
    const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, { advanced: () => RESULT })
    await expect(fetchAdvanced(PROFILE, 'obs.tracing', sha)).resolves.toEqual(RESULT)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/advanced')
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual<AdvancedBody>({ profile: PROFILE, sourceSha256: sha, feature: 'obs.tracing' })
  })

  it('rejects an unknown feature with the status', async () => {
    mockApi(undefined, undefined, undefined, {}, {}, {}, { advanced: () => HTTP_NOT_FOUND })
    const error = await fetchAdvanced(PROFILE, 'nope').catch((e: unknown) => e)
    expect(error).toBeInstanceOf(ApiError)
    expect((error as ApiError).status).toBe(HTTP_NOT_FOUND)
  })
})
