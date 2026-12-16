// Stage 6's protected services table (ADR 0046): seeds, edits, own services, and what the render reports per row.
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import type { FeatureQuestions, PagesResult, Question, ServiceRowAnswer, ServiceRowState, ServicesOffer } from '../api/configuration'
import type { FeatureState } from '../api/profile'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import type { AnswerValue } from '../state/answers'
import { initialState, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { DATASPACE_FOUNDATIONS, mockApi, pagesOf, type PagesBody } from '../test/api'
import { RENDER_DEBOUNCE_MS } from './debounce'
import * as text from './servicesText'

const pastDebounce = () => new Promise((resolve) => setTimeout(resolve, RENDER_DEBOUNCE_MS * 2))

const ON: FeatureState = { enabled: true, source: 'preset' }
const OFF: FeatureState = { enabled: false, source: 'user' }

const POLICIES = 'access.policies'
const SCORPIO = 'data.scorpio'
const TMFORUM = 'contract.tmforum'
const EXTERNAL = 'data.external'
const TABLE_ID = `${POLICIES}.services`
const TYPES_ID = 'dataspace.credentialTypes'
const TYPES = [{ type: 'UserCredential' }, { type: 'OperatorCredential' }]

const seed = (id: string, feature: string, publicHost: string, host: string, port: number, type: string): ServiceRowAnswer => ({
  id,
  feature,
  address: { host, port },
  publicHost,
  scopes: [{ name: 'default', credentials: [{ type }] }],
})
const DATA_SERVICE = seed('data-service', SCORPIO, 'host.dataService', 'data-service-scorpio', 9090, 'UserCredential')
const TMF_API = seed('tmf-api', TMFORUM, 'host.tmfApi', 'tm-forum-api-svc', 8080, 'OperatorCredential')

const OFFER: ServicesOffer = {
  ownFeature: EXTERNAL,
  credentialTypes: { id: TYPES_ID, label: 'Credential types', stage: StageId.Foundations },
  hosts: [
    { id: 'host.dataService', label: 'Data service', stage: StageId.Foundations, seed: DATA_SERVICE.id },
    { id: 'host.tmfApi', label: 'TMForum API', stage: StageId.Foundations, seed: TMF_API.id },
    { id: 'host.contractManagement', label: 'Contract management', stage: StageId.Foundations, seed: '' },
  ],
  seeds: [
    { feature: SCORPIO, row: DATA_SERVICE },
    { feature: TMFORUM, row: TMF_API },
  ],
  formats: ['jwt_vc_json', 'dc+sd-jwt'],
  issuers: ['local', 'any'],
}

const TABLE: Question = {
  answerId: TABLE_ID,
  id: 'services',
  label: 'Protected services',
  help: '',
  type: 'serviceTable',
  options: [],
  default: null,
  minimum: null,
  required: false,
  docs: '',
  renders: [],
  inheritsFrom: null,
  services: OFFER,
}

const feature = (id: string, title: string, questions: Question[]): FeatureQuestions => ({ feature: id, title, summary: '', docs: '', keys: [], questions })
const QUESTIONS = [feature(POLICIES, 'Policy enforcement', [TABLE]), feature(SCORPIO, 'Context broker', []), feature(EXTERNAL, 'Own data services', [])]

function onTable(features: Record<string, FeatureState>, values: Record<string, AnswerValue> = {}): AppState {
  return {
    ...initialState,
    entered: true,
    stage: StageId.Configuration,
    visited: [StageId.Target, StageId.Role, StageId.Features, StageId.Configuration],
    answers: { ...initialState.answers, role: 'provider', features: { [POLICIES]: ON, ...features }, values: { [TYPES_ID]: TYPES, ...values } },
  }
}

/** Renders Stage 6 on the policies page; `services` is the render's report per row. */
function renderTable(state: AppState, services: ServiceRowState[] = []) {
  const pages = (body: PagesBody): PagesResult => {
    const result = pagesOf(body.profile, QUESTIONS)
    return { ...result, pages: result.pages.map((p) => (p.feature === POLICIES ? { ...p, services } : p)) }
  }
  const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, { foundations: () => DATASPACE_FOUNDATIONS, questions: () => ({ features: QUESTIONS }), pages })
  render(
    <StoreProvider initial={state}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
  return fetchMock
}

/** The table answer of the last POST /api/configuration. */
function lastTable(fetchMock: ReturnType<typeof mockApi>): unknown {
  const posts = fetchMock.mock.calls.filter(([url, init]) => url === '/api/configuration' && (init as RequestInit | undefined)?.method === 'POST')
  const [, init] = posts.at(-1) as [string, RequestInit]
  return ((JSON.parse(String(init.body)) as PagesBody).profile.answers ?? {})[TABLE_ID]
}

const cell = (part: string, row: number) => screen.findByLabelText(text.cellLabel(part, row))
const status = (id: string, s: ServiceRowState['status'], off?: string[]): ServiceRowState => ({ id, feature: SCORPIO, kind: 'edited', status: s, off })

describe('ServicesTable', () => {
  it('shows the seeds of the offer as rows and stores nothing until one is edited', async () => {
    const fetchMock = renderTable(onTable({ [SCORPIO]: ON, [TMFORUM]: ON }))
    expect(await cell(text.ID_COLUMN, 1)).toHaveValue(DATA_SERVICE.id)
    expect(await cell(text.ID_COLUMN, 2)).toHaveValue(TMF_API.id)
    expect(screen.getAllByText(text.SEEDED_BADGE)).toHaveLength(2)
    // A seed's id is its identity, so it is not editable.
    expect(await cell(text.ID_COLUMN, 1)).toBeDisabled()
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(lastTable(fetchMock)).toBeUndefined()
  })

  it('asks for one render after typing in a cell, not one per keystroke', async () => {
    const fetchMock = renderTable(onTable({ [SCORPIO]: ON }))
    const renders = () => fetchMock.mock.calls.filter(([url]) => url === '/api/render').length
    const port = await cell(text.ADDRESS_PORT_LABEL, 1)
    await pastDebounce()
    const before = renders()
    await userEvent.clear(port)
    await userEvent.type(port, '9091')
    await pastDebounce()
    expect(renders() - before).toBe(1)
  })

  it('stores an edited seed, marks it edited, and Reset drops the stored row', async () => {
    const fetchMock = renderTable(onTable({ [SCORPIO]: ON }))
    const port = await cell(text.ADDRESS_PORT_LABEL, 1)
    await userEvent.clear(port)
    await userEvent.type(port, '9091')
    await waitFor(() => expect(lastTable(fetchMock)).toEqual([{ ...DATA_SERVICE, address: { host: DATA_SERVICE.address?.host, port: 9091 } }]))
    expect(screen.getByText(text.EDITED_BADGE)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: text.RESET_ROW }))
    // An empty list is no answer, so the table is unanswered again.
    await waitFor(() => expect(lastTable(fetchMock)).toBeUndefined())
    expect(await cell(text.ADDRESS_PORT_LABEL, 1)).toHaveValue(9090)
    expect(screen.queryByText(text.EDITED_BADGE)).not.toBeInTheDocument()
  })

  it('adds an own service on the free host and edits its address', async () => {
    const fetchMock = renderTable(onTable({ [SCORPIO]: ON, [EXTERNAL]: ON }))
    await userEvent.click(await screen.findByRole('button', { name: text.ADD_OWN_SERVICE }))
    await userEvent.type(await cell(text.ID_COLUMN, 3), 'shop')
    await userEvent.type(await cell(text.ADDRESS_HOST_LABEL, 3), 'shop-svc')
    await userEvent.type(await cell(text.ADDRESS_PORT_LABEL, 3), '8080')
    await userEvent.type(await cell(text.ADDRESS_PATH_LABEL, 3), '/api')
    await userEvent.click(screen.getByLabelText(text.typeLabel('UserCredential', 1, 3)))
    await waitFor(() =>
      expect(lastTable(fetchMock)).toEqual([
        {
          id: 'shop',
          feature: EXTERNAL,
          address: { host: 'shop-svc', port: 8080, path: '/api' },
          publicHost: 'host.contractManagement',
          scopes: [{ name: 'default', credentials: [{ type: 'UserCredential' }] }],
        },
      ]),
    )
    expect(await cell(text.PUBLIC_HOST_LABEL, 3)).toHaveValue('host.contractManagement')
  })

  it('offers only the data space’s credential types, never free text', async () => {
    renderTable(onTable({ [SCORPIO]: ON }))
    const row = (await cell(text.ID_COLUMN, 1)).closest('tr') as HTMLElement
    const boxes = within(row).getAllByRole('checkbox')
    expect(boxes.map((b) => b.getAttribute('aria-label'))).toEqual(TYPES.map((t) => text.typeLabel(t.type, 1, 1)))
    // The only text inputs are the id, the address, the public path and the scope name.
    expect(within(row).getAllByRole('textbox')).toHaveLength(5)
  })

  it('links to Stage 3 while the data space defines no credential types', async () => {
    renderTable(onTable({ [SCORPIO]: ON }, { [TYPES_ID]: [] }))
    expect(await screen.findByText(text.NO_TYPES_TEXT, { exact: false })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: text.DEFINE_TYPES_LINK })).toBeInTheDocument()
    const row = (await cell(text.ID_COLUMN, 1)).closest('tr') as HTMLElement
    // The seed's own type stays visible, marked as undefined, so it can be unticked.
    expect(within(row).getByText(text.UNDEFINED_TYPE)).toBeInTheDocument()
  })

  it('keeps an edited row in the answer while its feature is off and says what to enable', async () => {
    const edited = { ...DATA_SERVICE, path: '/ngsi-ld/*' }
    const fetchMock = renderTable(onTable({ [SCORPIO]: OFF }, { [TABLE_ID]: [edited] }), [status(DATA_SERVICE.id, 'gatedOff', [SCORPIO])])
    expect(await screen.findByRole('button', { name: text.offBadge('Context broker') })).toBeInTheDocument()
    expect(await cell(text.PUBLIC_PATH_LABEL, 1)).toHaveValue('/ngsi-ld/*')
    await waitFor(() => expect(lastTable(fetchMock)).toEqual([edited]))
  })

  it('deletes a seed after confirming, stores removed, and does not bring it back', async () => {
    const fetchMock = renderTable(onTable({ [SCORPIO]: ON, [TMFORUM]: ON }))
    await userEvent.click(await screen.findByRole('button', { name: `${text.DELETE_ROW} ${DATA_SERVICE.id}` }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: text.DELETE_ROW }))
    await waitFor(() => expect(lastTable(fetchMock)).toEqual([{ id: DATA_SERVICE.id, removed: true }]))
    expect(await cell(text.ID_COLUMN, 1)).toHaveValue(TMF_API.id)
    expect(screen.queryByText(text.cellLabel(text.ID_COLUMN, 2))).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: `${text.RESTORE_ROW} ${DATA_SERVICE.id}` })).toBeInTheDocument()
  })

  it('restores the removed seed and leaves an own row with the same id alone', async () => {
    const own = { ...DATA_SERVICE, feature: EXTERNAL, publicHost: 'host.contractManagement' }
    const fetchMock = renderTable(onTable({ [SCORPIO]: ON, [EXTERNAL]: ON }, { [TABLE_ID]: [own, { id: DATA_SERVICE.id, removed: true }] }))
    await userEvent.click(await screen.findByRole('button', { name: `${text.RESTORE_ROW} ${DATA_SERVICE.id}` }))
    expect(await screen.findAllByDisplayValue(DATA_SERVICE.id)).toHaveLength(2)
    expect(screen.queryByRole('button', { name: `${text.RESTORE_ROW} ${DATA_SERVICE.id}` })).not.toBeInTheDocument()
    await waitFor(() => expect(lastTable(fetchMock) ?? []).not.toContainEqual({ id: DATA_SERVICE.id, removed: true }))
  })

  it('keeps a seed when the delete is cancelled', async () => {
    renderTable(onTable({ [SCORPIO]: ON }))
    await userEvent.click(await screen.findByRole('button', { name: `${text.DELETE_ROW} ${DATA_SERVICE.id}` }))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: text.KEEP_ROW }))
    expect(await cell(text.ID_COLUMN, 1)).toHaveValue(DATA_SERVICE.id)
  })

  it('shows a row kept from the loaded file read-only with the reason', async () => {
    renderTable(onTable({ [SCORPIO]: ON }), [status(DATA_SERVICE.id, 'kept')])
    expect(await screen.findByText(text.KEPT_REASON)).toBeInTheDocument()
    expect(await cell(text.ADDRESS_HOST_LABEL, 1)).toBeDisabled()
    expect(await cell(text.PUBLIC_HOST_LABEL, 1)).toBeDisabled()
    expect(screen.queryByRole('button', { name: `${text.DELETE_ROW} ${DATA_SERVICE.id}` })).not.toBeInTheDocument()
  })

  it('disables Add own service once the free host is taken, and hides it while own services are off', async () => {
    renderTable(onTable({ [SCORPIO]: ON, [EXTERNAL]: ON }))
    const add = await screen.findByRole('button', { name: text.ADD_OWN_SERVICE })
    expect(add).toBeEnabled()
    await userEvent.click(add)
    expect(screen.getByRole('button', { name: text.ADD_OWN_SERVICE })).toBeDisabled()
    // A seed keeps its host while toggled off, so the own row cannot take it.
    const hosts = within(await cell(text.PUBLIC_HOST_LABEL, 3)).getAllByRole('option')
    expect(hosts.map((o) => o.getAttribute('value'))).toEqual(['host.contractManagement'])
  })

  it('offers no own service while its feature is off', async () => {
    renderTable(onTable({ [SCORPIO]: ON }))
    expect(await screen.findByText(text.OWN_OFF_HINT, { exact: false })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: text.ADD_OWN_SERVICE })).not.toBeInTheDocument()
  })
})
