// Review's Overrides panel, the schema finding's link to Expert, and the question before a load drops hand overrides.
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { App } from '../App'
import type { Override, OverrideList } from '../api/overrides'
import type { Finding } from '../api/render'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { initialState, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { FOUNDATIONS, mockApi, REPORT, renderWithFindings } from '../test/api'
import { FINDINGS_HEADING } from './findingsText'
import { SCHEMA_FIELD_PREFIX } from './expertMarks'
import { OPEN_INPUT_LABEL } from './Start'
import { CONFLICT_BADGE, DROP_CONFIRM, DROP_TITLE, HAND_ORIGIN, KEPT_ORIGIN, REMOVE_CONFIRM, REMOVE_LABEL, REMOVE_TITLE } from './overridesText'

const HAND: Override = { path: 'identityhub.logLevel', origin: 'hand', line: 4, value: 'debug', conflict: false }
const LOADED: Override = { path: 'keycloak.realm.name', origin: 'loaded', line: 12, value: 'test', conflict: true }
const KEPT: Override = { path: 'tracing.sampler', origin: 'kept', line: 40, value: 'always_on', conflict: false }
const BOTH: OverrideList = { overrides: [HAND, LOADED, KEPT], count: 3 }
const ONLY_LOADED: OverrideList = { overrides: [LOADED], count: 1 }
const SCHEMA_PATH = 'identityhub.port'
const SCHEMA_ERROR: Finding = {
  rule: 'schema',
  severity: 'error',
  layer: 'schema',
  stage: 'review',
  field: `${SCHEMA_FIELD_PREFIX}${SCHEMA_PATH}`,
  message: 'expected integer, but got string',
  consequence: '',
  doc: '',
}

/** Overrides fakes: GET answers list until a DELETE, which records the path, and after from then on. */
function overridesApi(list: OverrideList, after: OverrideList = list, findings: Finding[] = []) {
  const removed: string[] = []
  let current = list
  const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, {
    listOverrides: () => current,
    removeOverride: (path) => {
      removed.push(path)
      current = after
      return after
    },
    render: renderWithFindings(findings),
  })
  return { fetchMock, removed }
}

function renderReview(more: Partial<AppState> = {}) {
  return render(
    <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, visited: [StageId.Review], loaded: REPORT, ...more }}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
}

const panel = async () =>
  within((await screen.findByRole('heading', { level: 3, name: /^Overrides \(/ })).closest('.panel') as HTMLElement)

describe('Review overrides', () => {
  it('lists every origin with its line', async () => {
    overridesApi(BOTH)
    renderReview()
    const rows = (await panel()).getAllByRole('listitem')
    expect(rows.map((row) => row.textContent)).toEqual([
      `${HAND.path}${HAND_ORIGIN}line ${HAND.line}${REMOVE_LABEL}`,
      `${LOADED.path}loaded from ${REPORT.source}line ${LOADED.line}${CONFLICT_BADGE}${REMOVE_LABEL}`,
      `${KEPT.path}${KEPT_ORIGIN}line ${KEPT.line}${REMOVE_LABEL}`,
    ])
  })

  it.each<[string, Override, boolean]>([
    ['an owned key', LOADED, true],
    ['a key the tool does not write', HAND, false],
  ])('flags %s as a conflict or not', async (_name, override, shown) => {
    overridesApi({ overrides: [override], count: 1 })
    renderReview()
    const row = (await panel()).getByRole('listitem')
    expect(within(row).queryByText(CONFLICT_BADGE) !== null).toBe(shown)
  })

  it('lists again once the render lands, so a conflict the server judges against it shows', async () => {
    let rendered = false
    const render = renderWithFindings([])
    mockApi(undefined, undefined, undefined, {}, {}, {}, {
      listOverrides: () => ({ overrides: [{ ...HAND, conflict: rendered }], count: 1 }),
      render: (body) => {
        rendered = true
        return render(body)
      },
    })
    renderReview({ answers: { ...initialState.answers, values: { 'domain.base': 'example.org' } }, foundations: FOUNDATIONS.foundations })
    await waitFor(async () => expect(within((await panel()).getByRole('listitem')).getByText(CONFLICT_BADGE)).toBeInTheDocument())
  })

  it('removes an override only after the confirmation', async () => {
    const { removed } = overridesApi(BOTH, ONLY_LOADED)
    renderReview()
    await userEvent.click((await panel()).getByRole('button', { name: `${REMOVE_LABEL} ${HAND.path}` }))
    const dialog = screen.getByRole('dialog', { name: REMOVE_TITLE })
    expect(removed).toEqual([])
    await userEvent.click(within(dialog).getByRole('button', { name: REMOVE_CONFIRM }))
    await waitFor(() => expect(removed).toEqual([HAND.path]))
    await waitFor(async () => expect((await panel()).getAllByRole('listitem')).toHaveLength(1))
  })

  it('sends nothing when the removal is cancelled', async () => {
    const { removed } = overridesApi(BOTH)
    renderReview()
    await userEvent.click((await panel()).getByRole('button', { name: `${REMOVE_LABEL} ${LOADED.path}` }))
    await userEvent.click(within(screen.getByRole('dialog', { name: REMOVE_TITLE })).getByRole('button', { name: 'Keep it' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(removed).toEqual([])
  })

  it('links a schema finding to the Expert editor', async () => {
    overridesApi(BOTH, BOTH, [SCHEMA_ERROR])
    renderReview({ answers: { ...initialState.answers, values: { 'domain.base': 'example.org' } }, foundations: FOUNDATIONS.foundations })
    const findings = within((await screen.findByRole('heading', { level: 3, name: FINDINGS_HEADING })).closest('.panel') as HTMLElement)
    expect(findings.getByRole('listitem')).toHaveTextContent(`${SCHEMA_PATH}${SCHEMA_ERROR.message}`)
    await userEvent.click(findings.getByRole('button', { name: `Open ${SCHEMA_PATH} in Expert` }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Expert' })).toBeInTheDocument()
  })
})

describe('Loading over hand overrides', () => {
  const pick = () => userEvent.upload(screen.getByLabelText(OPEN_INPUT_LABEL), new File(['a: 1\n'], 'other.yaml', { type: 'application/yaml' }))
  const loads = (fetchMock: ReturnType<typeof mockApi>) =>
    fetchMock.mock.calls.filter(([input]) => new URL(String(input), 'http://x').pathname === '/api/load')

  it('loads at once without hand overrides', async () => {
    const { fetchMock } = overridesApi(ONLY_LOADED)
    render(<App />)
    await pick()
    await waitFor(() => expect(loads(fetchMock)).toHaveLength(1))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('ignores a second pick while the first one is still checking for hand overrides', async () => {
    const answers: ((list: OverrideList) => void)[] = []
    const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, {
      listOverrides: () => new Promise<OverrideList>((resolve) => answers.push(resolve)),
    })
    render(<App />)
    await pick()
    await pick()
    expect(answers).toHaveLength(1)
    answers.forEach((answer) => answer(ONLY_LOADED))
    await waitFor(() => expect(loads(fetchMock)).toHaveLength(1))
  })

  it('asks before a load drops hand overrides and loads after the confirmation', async () => {
    const { fetchMock } = overridesApi(BOTH)
    render(<App />)
    await pick()
    const dialog = await screen.findByRole('dialog', { name: DROP_TITLE })
    expect(dialog).toHaveTextContent('1 hand-made override lives only in this session')
    expect(loads(fetchMock)).toHaveLength(0)
    await userEvent.click(within(dialog).getByRole('button', { name: DROP_CONFIRM }))
    await waitFor(() => expect(loads(fetchMock)).toHaveLength(1))
  })
})
