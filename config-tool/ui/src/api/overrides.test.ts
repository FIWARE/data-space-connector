import { afterEach, describe, expect, it, vi } from 'vitest'
import { initialState } from '../state/reducer'
import { mockApi } from '../test/api'
import { ApiError } from './client'
import {
  fetchOverrides,
  filePath,
  overlaps,
  refusalOf,
  REASON_REPLACES_LAYER,
  RefusalReason,
  removeOverride,
  replacesLayer,
  setOverride,
  type OverrideList,
  type OverrideValue,
} from './overrides'
import { toProfile } from './profile'

const HTTP_CONFLICT = 409
const HTTP_UNPROCESSABLE = 422
const PROFILE = toProfile(initialState)
const LIST: OverrideList = { overrides: [{ path: 'tracing.samplingRatio', origin: 'hand', line: 3, value: '0.5', conflict: false }], count: 1 }

function respond(status: number, body: unknown) {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status })))
}

afterEach(() => vi.unstubAllGlobals())

describe('api/overrides', () => {
  it('lists the layer with GET /api/overrides', async () => {
    respond(200, LIST)
    await expect(fetchOverrides()).resolves.toEqual(LIST)
    expect(fetch).toHaveBeenCalledWith('/api/overrides', expect.not.objectContaining({ method: expect.anything() }))
  })

  it.each<[string, OverrideValue]>([
    ['a typed value', { value: 0.5 }],
    ['YAML text', { yaml: 'a: 1 # kept\n' }],
  ])('posts %s beside the edit', async (_, value) => {
    const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, { setOverride: () => LIST })
    await expect(setOverride({ profile: PROFILE, feature: 'obs.tracing', path: 'tracing.samplingRatio' }, value)).resolves.toEqual(LIST)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/overrides')
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual({ profile: PROFILE, feature: 'obs.tracing', path: 'tracing.samplingRatio', ...value })
  })

  it('removes by file path, escaped', async () => {
    const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, { removeOverride: () => LIST })
    await removeOverride('a.b[0]')
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/overrides?path=a.b%5B0%5D')
    expect(init.method).toBe('DELETE')
  })

  it('reads a refusal from a 422 with a reason', async () => {
    respond(HTTP_UNPROCESSABLE, { path: 'a.password', reason: RefusalReason.SecretKey, message: 'set it through a Secret reference' })
    const err = await setOverride({ profile: PROFILE, feature: 'f', path: 'a.password' }, { value: 'x' }).catch((e: unknown) => e)
    expect(refusalOf(err)).toEqual({ path: 'a.password', reason: RefusalReason.SecretKey, message: 'set it through a Secret reference' })
    expect(replacesLayer(err)).toBe(false)
  })

  it.each<[string, unknown]>([
    ['a 422 without a reason', new ApiError(HTTP_UNPROCESSABLE, 'invalid profile')],
    ['another status', new ApiError(HTTP_CONFLICT, 'x', { reason: RefusalReason.SecretKey })],
    ['a plain error', new Error('x')],
  ])('reads no refusal from %s', (_, err) => {
    expect(refusalOf(err)).toBeUndefined()
  })

  it('recognises the 409 that would drop the loaded file', () => {
    expect(replacesLayer(new ApiError(HTTP_CONFLICT, 'drops', { reason: REASON_REPLACES_LAYER }))).toBe(true)
    expect(replacesLayer(new ApiError(HTTP_CONFLICT, 'stale'))).toBe(false)
  })

  it.each([
    ['', 'tracing.enabled', 'tracing.enabled'],
    ['dsc', 'tracing.enabled', 'dsc.tracing.enabled'],
  ])('prefixes root %j', (root, path, want) => {
    expect(filePath(root, path)).toBe(want)
  })

  it.each<[string, string, boolean]>([
    ['a.b', 'a.b', true],
    ['a.b', 'a.b.c', true],
    ['a.b[0]', 'a.b', true],
    ['a.b', 'a.bc', false],
    ['a.b', 'a.c', false],
  ])('overlaps(%j, %j) is %s', (a, b, want) => {
    expect(overlaps(a, b)).toBe(want)
    expect(overlaps(b, a)).toBe(want)
  })
})
