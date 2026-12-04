import { describe, expect, it } from 'vitest'
import { initialState } from '../state/reducer'
import { mockApi, REPORT, type FoundationFakes, type PagesBody } from '../test/api'
import { ApiError } from './client'
import { fetchPages, fetchQuestions, PageStatus, type QuestionList } from './configuration'
import { toProfile } from './profile'

const HTTP_NOT_FOUND = 404
const HTTP_UNPROCESSABLE = 422
const PROFILE = { ...toProfile(initialState), role: 'provider', features: { 'obs.tracing': { enabled: true, source: 'user' as const } } }
const QUESTIONS: QuestionList = {
  features: [{ feature: 'obs.tracing', title: 'Tracing', summary: 'Traces.', docs: '', keys: ['tracing'], questions: [] }],
}

function fakes(overrides: FoundationFakes): ReturnType<typeof mockApi> {
  return mockApi(undefined, undefined, undefined, {}, {}, {}, overrides)
}

describe('api/configuration', () => {
  it('asks GET /api/configuration for the chart and version', async () => {
    const fetchMock = fakes({ questions: () => QUESTIONS })
    await expect(fetchQuestions('data-space-connector', '10.16.0')).resolves.toEqual(QUESTIONS)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/configuration?chart=data-space-connector&version=10.16.0')
    expect(init.method).toBeUndefined()
  })

  it.each<[string, string | undefined]>([
    ['without a load', undefined],
    ['naming the held load', REPORT.sha256],
  ])('posts the profile %s', async (_, sha) => {
    const fetchMock = fakes({ questions: () => QUESTIONS })
    await fetchPages(PROFILE, sha)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/configuration')
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual<PagesBody>({ profile: PROFILE, sourceSha256: sha })
  })

  it('returns the pages the server lists', async () => {
    const page = { feature: 'obs.tracing', questions: [], answered: [], kept: [], underived: [], inherited: [], overridden: [], missing: [], status: PageStatus.Defaults }
    fakes({ pages: () => ({ pages: [page], needConfiguration: 0 }) })
    await expect(fetchPages(PROFILE)).resolves.toEqual({ pages: [page], needConfiguration: 0 })
  })

  it.each<[string, () => Promise<unknown>, number]>([
    ['an unknown chart version', () => fetchQuestions('data-space-connector', '0.0.1'), HTTP_NOT_FOUND],
    ['an invalid profile', () => fetchPages(PROFILE), HTTP_UNPROCESSABLE],
  ])('rejects %s with the status', async (_, call, status) => {
    fakes({ questions: () => status, pages: () => status })
    const error = await call().catch((e: unknown) => e)
    expect(error).toBeInstanceOf(ApiError)
    expect((error as ApiError).status).toBe(status)
  })
})
