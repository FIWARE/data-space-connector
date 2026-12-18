// The Advanced section of a Stage 6 page: typed rows over the overrides layer (ADR 0047).
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AdvancedField, AdvancedResult } from '../api/advanced'
import { RefusalReason, type OverrideValue } from '../api/overrides'
import { useStore } from '../state/context'
import { initialState, type AppState } from '../state/reducer'
import { StoreProvider } from '../state/store'
import { mockApi, REPORT, type FoundationFakes, type OverrideBody } from '../test/api'
import { Advanced } from './Advanced'
import {
  ADD_LABEL,
  ADD_PATH_LABEL,
  ADD_VALUE_LABEL,
  ADVANCED_FOOTER,
  NOT_SET_TEXT,
  ONLY_CHANGED_LABEL,
  refusalText,
  REMOVE_LABEL,
  SEARCH_LABEL,
  SET_LABEL,
  summaryText,
} from './advancedText'

const FEATURE = 'obs.tracing'
const HTTP_UNPROCESSABLE = 422

function field(path: string, type: AdvancedField['type'], extra: Partial<AdvancedField> = {}): AdvancedField {
  return { path, type, default: null, source: 'schema', value: null, origin: 'default', ...extra }
}

const RATIO = field('tracing.samplingRatio', 'number', { default: 1, description: 'Share of traces kept.' })
const NAME = field('tracing.serviceName', 'string', { default: 'dsc', value: 'mine', origin: 'hand' })
const ENABLED = field('tracing.enabled', 'boolean', { default: false })
const PROTOCOL = field('tracing.protocol', 'string', { enum: ['grpc', 'http'], default: 'grpc' })
const RESOURCES = field('tracing.resources', 'object', { default: {}, value: { a: 1 }, origin: 'loaded', source: 'values' })
// A value the loaded file holds that is no listed override (a recognized leaf): it is neither changed nor removable.
const ENDPOINT = field('tracing.endpoint', 'string', { value: 'http://collector:4317' })
const FIELDS = [RATIO, NAME, ENABLED, PROTOCOL, RESOURCES, ENDPOINT]
const RESULT: AdvancedResult = { fields: FIELDS, count: FIELDS.length }

const ANSWER_LABEL = 'answer a question'

/** Answers a question on the page, as a Stage 6 field does. */
function AnswerButton() {
  const { dispatch } = useStore()
  return (
    <button type="button" onClick={() => dispatch({ type: 'setAnswer', id: 'tracing.question', value: 'yes' })}>
      {ANSWER_LABEL}
    </button>
  )
}

function renderAdvanced(fakes: FoundationFakes = {}, state: AppState = initialState) {
  const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, { advanced: () => RESULT, ...fakes })
  render(
    <StoreProvider initial={state}>
      <Advanced feature={FEATURE} />
      <AnswerButton />
    </StoreProvider>,
  )
  return fetchMock
}

/** The bodies of every POST /api/overrides. */
function posted(fetchMock: ReturnType<typeof mockApi>): OverrideBody[] {
  return fetchMock.mock.calls
    .filter(([url, init]) => String(url) === '/api/overrides' && (init as RequestInit | undefined)?.method === 'POST')
    .map(([, init]) => JSON.parse(String((init as RequestInit).body)) as OverrideBody)
}

function advancedCalls(fetchMock: ReturnType<typeof mockApi>): number {
  return fetchMock.mock.calls.filter(([url]) => String(url) === '/api/advanced').length
}

async function expand() {
  const user = userEvent.setup()
  await user.click(await screen.findByText(summaryText(FIELDS.length)))
  return user
}

function row(path: string): HTMLElement {
  return screen.getByText(path, { selector: 'code' }).closest('form') as HTMLElement
}

afterEach(() => vi.unstubAllGlobals())

describe('Advanced', () => {
  it('is collapsed by default and counts the chart keys in its summary', async () => {
    renderAdvanced()
    const summary = await screen.findByText(summaryText(FIELDS.length))
    expect(summary.closest('details')).not.toHaveAttribute('open')
    expect(screen.getByText(ADVANCED_FOOTER)).toBeInTheDocument()
  })

  it('asks for the feature of the page over the held load', async () => {
    const fetchMock = renderAdvanced({}, { ...initialState, loaded: REPORT })
    await screen.findByText(summaryText(FIELDS.length))
    const [, init] = fetchMock.mock.calls.find(([url]) => String(url) === '/api/advanced') as [string, RequestInit]
    expect(JSON.parse(String(init.body))).toMatchObject({ feature: FEATURE, sourceSha256: REPORT.sha256 })
  })

  it.each<[string, string, string[]]>([
    ['the path', 'protocol', [PROTOCOL.path]],
    ['the description', 'traces kept', [RATIO.path]],
  ])('searches %s', async (_, query, shown) => {
    renderAdvanced()
    const user = await expand()
    await user.type(screen.getByRole('searchbox', { name: SEARCH_LABEL }), query)
    expect(screen.getAllByText(/^tracing\./, { selector: 'code' }).map((c) => c.textContent)).toEqual(shown)
  })

  it('shows only the overridden rows when asked, each with its origin and Remove', async () => {
    renderAdvanced()
    const user = await expand()
    await user.click(screen.getByLabelText(ONLY_CHANGED_LABEL))
    expect(screen.getAllByText(/^tracing\./, { selector: 'code' }).map((c) => c.textContent)).toEqual([NAME.path, RESOURCES.path])
    expect(within(row(NAME.path)).getByText('hand')).toBeInTheDocument()
    expect(within(row(RESOURCES.path)).getByText('loaded')).toBeInTheDocument()
    expect(within(row(NAME.path)).getByRole('button', { name: REMOVE_LABEL })).toBeInTheDocument()
  })

  it('offers no Remove for a value that is not exactly a listed override', async () => {
    renderAdvanced()
    await expand()
    expect(within(row(ENDPOINT.path)).queryByRole('button', { name: REMOVE_LABEL })).not.toBeInTheDocument()
    expect(within(row(ENDPOINT.path)).queryByText('loaded')).not.toBeInTheDocument()
  })

  it('selects no enum option when the value is outside the enum, and posts nothing from it', async () => {
    const unset = field('tracing.mode', 'string', { enum: ['a', 'b'] })
    const fetchMock = renderAdvanced({ advanced: () => ({ fields: [unset], count: FIELDS.length }) })
    const user = await expand()
    expect(screen.getByLabelText(unset.path)).toHaveDisplayValue(NOT_SET_TEXT)
    const set = within(row(unset.path)).getByRole('button', { name: SET_LABEL })
    expect(set).toBeDisabled()
    await user.selectOptions(screen.getByLabelText(unset.path), 'b')
    await user.click(set)
    await waitFor(() => expect(posted(fetchMock)).toHaveLength(1))
    expect(posted(fetchMock)[0]).toMatchObject({ path: unset.path, value: 'b' })
  })

  it('lists the rows again when an answer changes', async () => {
    const fetchMock = renderAdvanced()
    const user = await expand()
    await user.click(screen.getByRole('button', { name: ANSWER_LABEL }))
    await waitFor(() => expect(advancedCalls(fetchMock)).toBe(2))
  })

  it('words the default or its absence', async () => {
    renderAdvanced()
    await expand()
    expect(within(row(RATIO.path)).getByText('default 1')).toBeInTheDocument()
    expect(within(row(NAME.path)).getByText('default "dsc"')).toBeInTheDocument()
    expect(within(row(RATIO.path)).queryByRole('button', { name: REMOVE_LABEL })).not.toBeInTheDocument()
  })

  it.each<[string, AdvancedField, (user: ReturnType<typeof userEvent.setup>, input: HTMLElement) => Promise<void>, OverrideValue]>([
    ['a number', RATIO, async (user, input) => { await user.clear(input); await user.type(input, '0.25') }, { value: 0.25 }],
    ['a string', NAME, async (user, input) => { await user.clear(input); await user.type(input, 'other') }, { value: 'other' }],
    ['a boolean', ENABLED, (user, input) => user.click(input), { value: true }],
    ['an enum', PROTOCOL, (user, input) => user.selectOptions(input, 'http'), { value: 'http' }],
    ['an object as YAML', RESOURCES, async (user, input) => { await user.clear(input); await user.type(input, 'a: 2 # kept') }, { yaml: 'a: 2 # kept' }],
  ])('sets %s', async (_, f, edit, value) => {
    const fetchMock = renderAdvanced()
    const user = await expand()
    await edit(user, screen.getByLabelText(f.path))
    await user.click(within(row(f.path)).getByRole('button', { name: SET_LABEL }))
    await waitFor(() => expect(posted(fetchMock)).toHaveLength(1))
    expect(posted(fetchMock)[0]).toMatchObject({ feature: FEATURE, path: f.path, ...value })
  })

  it('lists the rows again after an edit', async () => {
    const fetchMock = renderAdvanced()
    const user = await expand()
    await user.click(screen.getByLabelText(ENABLED.path))
    await user.click(within(row(ENABLED.path)).getByRole('button', { name: SET_LABEL }))
    await waitFor(() => expect(advancedCalls(fetchMock)).toBe(2))
  })

  it('removes an override by its file path under the loaded root', async () => {
    const fetchMock = renderAdvanced({}, { ...initialState, loaded: { ...REPORT, root: 'dsc' } })
    const user = await expand()
    await user.click(within(row(NAME.path)).getByRole('button', { name: REMOVE_LABEL }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith(`/api/overrides?path=dsc.${NAME.path}`, expect.objectContaining({ method: 'DELETE' })))
  })

  it('shows a refusal as its sentence next to the row', async () => {
    const message = 'set it through a Secret reference'
    renderAdvanced({ setOverride: (body) => ({ status: HTTP_UNPROCESSABLE, body: { path: body.path, reason: RefusalReason.SecretKey, message } }) })
    const user = await expand()
    await user.click(within(row(NAME.path)).getByRole('button', { name: SET_LABEL }))
    expect(await within(row(NAME.path)).findByRole('alert')).toHaveTextContent(refusalText(RefusalReason.SecretKey, message))
  })

  it('adds a free key as YAML text', async () => {
    const fetchMock = renderAdvanced()
    const user = await expand()
    await user.type(screen.getByLabelText(ADD_PATH_LABEL), 'tracing.extra.key')
    await user.type(screen.getByLabelText(ADD_VALUE_LABEL), '[[1, 2]')
    await user.click(screen.getByRole('button', { name: ADD_LABEL }))
    await waitFor(() => expect(posted(fetchMock)).toHaveLength(1))
    expect(posted(fetchMock)[0]).toMatchObject({ path: 'tracing.extra.key', yaml: '[1, 2]' })
    expect(posted(fetchMock)[0]).not.toHaveProperty('value')
  })
})
