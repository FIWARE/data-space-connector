import { describe, expect, it } from 'vitest'
import { CERT_MANAGER, mockApi, MONGO, POSTGRES, refusedInfrastructure } from '../test/api'
import { fetchInfrastructure, type InfrastructureList } from './infrastructure'

const HTTP_NOT_FOUND = 404
const DSC_CHART = 'data-space-connector'

describe('api/infrastructure', () => {
  it.each([
    ['10.16.0', '/api/infrastructure?chart=data-space-connector&version=10.16.0'],
    ['', '/api/infrastructure?chart=data-space-connector&version='],
  ])('fetches the dependencies of version %j with GET and passes the abort signal on', async (version, path) => {
    const fetchMock = mockApi()
    const controller = new AbortController()
    await fetchInfrastructure(DSC_CHART, version, controller.signal)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe(path)
    expect(init.method).toBeUndefined()
    expect(init.signal).toBe(controller.signal)
  })

  it('passes features, gated defaults and component rows through unchanged', async () => {
    const list: InfrastructureList = { dependencies: [CERT_MANAGER, POSTGRES, MONGO] }
    mockApi(undefined, undefined, undefined, {}, {}, {}, {}, {}, () => list)
    const got = await fetchInfrastructure(DSC_CHART, '')
    expect(got).toEqual(list)
    const external = got.dependencies[1]?.modes.find((m) => m.id === 'external')
    const database = external?.questions.find((q) => q.id === 'database.keycloak')
    expect(database?.component).toMatchObject({ id: 'keycloak', features: ['identity.issuer'] })
    expect(database?.defaults.map((d) => d.when?.id ?? null)).toEqual(['infra.postgres.layout', null])
    expect(got.dependencies[2]?.features).toEqual(['market.local'])
  })

  it('rejects a chart without a bundle with 404', async () => {
    mockApi(undefined, undefined, undefined, {}, {}, {}, {}, {}, () => HTTP_NOT_FOUND)
    await expect(fetchInfrastructure('other', '')).rejects.toMatchObject({ status: HTTP_NOT_FOUND, message: refusedInfrastructure(HTTP_NOT_FOUND) })
  })
})
