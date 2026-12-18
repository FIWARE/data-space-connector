import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { PageStatus, type FeatureQuestions, type Page, type PagesResult, type Question } from '../api/configuration'
import type { FeatureState } from '../api/profile'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { initialState, type AppState } from '../state/reducer'
import { MSG_DID } from '../state/foundations'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { catalogueFeature, FOUNDATIONS, mockApi, pagesOf, refusedFoundations, type FoundationAnswer, type PagesBody } from '../test/api'
import {
  ADD_ENTRY,
  chartKeysText,
  CLEAR_LABEL,
  CONFIGURATION_HEADING,
  INHERITED_BADGE,
  inheritedFromText,
  inheritedText,
  OVERRIDE_LABEL,
  overriddenText,
  RESET_INHERITED_LABEL,
  wouldInherit,
  defaultText,
  KEPT_NOTE,
  NEEDS_CONFIGURATION,
  newEntryLabel,
  NO_PAGES_LINK,
  NO_PAGES_TEXT,
  NO_QUESTIONS_TEXT,
  GUIDE_LINK,
  LOADING_TEXT,
  OFF_LABEL,
  ON_LABEL,
  PAGES_LABEL,
  pagesErrorText,
  removeEntryLabel,
  SECRET_HINT,
  SELECTOR_LABELS,
  SELECTOR_NAMESPACE,
  selectorText,
  UNDERIVED_NOTE,
  answeredText,
  configureLabel,
  keptFromFileText,
  missingText,
  REVIEW_HEADING,
  statusText,
  underivedText,
} from './configurationText'
import { NEED_CONFIGURATION_ID } from './Features'
import { FOUNDATIONS_HEADING, PINNED_BADGE } from './Foundations'
import { needConfigurationText, QUESTIONS_LEGEND, questionsMarker } from './featuresText'

const ON: FeatureState = { enabled: true, source: 'preset' }
const OFF: FeatureState = { enabled: false, source: 'user' }

function question(feature: string, id: string, label: string, extra: Partial<Question> = {}): Question {
  return { answerId: `${feature}.${id}`, id, label, help: '', type: 'string', options: [], default: null, minimum: null, required: false, docs: '', renders: [], inheritsFrom: null, ...extra }
}

const ENDPOINT = question('obs.tracing', 'endpoint', 'Collector endpoint', { required: true, default: 'otel:4317' })
const RATIO = question('obs.tracing', 'ratio', 'Sampling ratio', { type: 'number', default: 1 })
const CONSOLE = question('obs.tracing', 'console', 'Log spans', { type: 'bool', default: false })
const MODE = question('data.scorpio', 'mode', 'Broker mode', {
  type: 'enum',
  options: [
    { value: 'single', label: 'Single pod', note: '' },
    { value: 'split', label: 'Split services', note: '' },
  ],
})
const MODELS = question('data.scorpio', 'models', 'Data models', { type: 'stringList' })
const SECRET = question('dsp.rainbow', 'secret', 'Database Secret', { type: 'secretRef' })

const feature = (id: string, title: string, questions: Question[]): FeatureQuestions => ({ feature: id, title, summary: `${title}.`, docs: '', keys: [id], questions })
const TRACING = feature('obs.tracing', 'Tracing', [ENDPOINT, RATIO, CONSOLE])
const BROKER = feature('data.scorpio', 'Context broker', [MODE, MODELS])
const RAINBOW = feature('dsp.rainbow', 'Rainbow DSP', [SECRET])
const METRICS = feature('obs.metrics', 'Metrics', [])
const QUESTIONS = [TRACING, BROKER, RAINBOW, METRICS]

function onConfiguration(features: Record<string, FeatureState>): AppState {
  return {
    ...initialState,
    entered: true,
    stage: StageId.Configuration,
    visited: [StageId.Target, StageId.Role, StageId.Features, StageId.Configuration],
    answers: { ...initialState.answers, role: 'provider', features },
  }
}

const THREE_ON = onConfiguration({ [TRACING.feature]: ON, [BROKER.feature]: ON, [RAINBOW.feature]: ON, [METRICS.feature]: OFF })

function renderStage(state: AppState = THREE_ON, pages: (body: PagesBody) => FoundationAnswer<PagesResult> = (body) => pagesOf(body.profile, QUESTIONS)) {
  const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, { questions: () => ({ features: QUESTIONS }), pages })
  render(
    <StoreProvider initial={state}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
  return fetchMock
}

/** The answers of the last POST /api/configuration. */
function lastAnswers(fetchMock: ReturnType<typeof mockApi>): Record<string, unknown> {
  const posts = fetchMock.mock.calls.filter(([url, init]) => url === '/api/configuration' && (init as RequestInit | undefined)?.method === 'POST')
  const [, init] = posts.at(-1) as [string, RequestInit]
  return (JSON.parse(String(init.body)) as PagesBody).profile.answers ?? {}
}

const pageEntries = () => screen.findByRole('list', { name: PAGES_LABEL })
const boolOption = (q: Question, label: string) => within(screen.getByRole('radiogroup', { name: q.label })).getByRole<HTMLInputElement>('radio', { name: label })
const pageTitle = () => screen.getByRole('heading', { level: 2 })
const showPage = async (title: string) => userEvent.click(within(await pageEntries()).getByRole('button', { name: new RegExp(title) }))

const HTTP_UNPROCESSABLE = 422

const TRUST_ANCHOR = 'trust-anchor'
const OPERATOR_DOCS = 'doc/deployment-integration/roles/operator/README.md'
const operatorFeature = (id: string, title: string, questions: Question[]): FeatureQuestions => ({ ...feature(id, title, questions), docs: OPERATOR_DOCS })
const REGISTRY = operatorFeature('ta.registry', 'Trusted issuers registry', [question('ta.registry', 'fullnameOverride', 'Service name', { default: 'tir' })])
const ONBOARDING = operatorFeature('ta.onboarding', 'Participant onboarding', [])
const HOLDER_DID = 'Holder DID'
const HOLDER_DID_VALUE = 'did:web:dataspace-authority.org'
const HOLDER = question('consent.authority', 'holderDid', HOLDER_DID, { type: 'did', required: true })
const AUTHORITY = operatorFeature('consent.authority', 'Consent authority', [HOLDER])
const SCRAPERS = question('obs.metrics', 'scrapers', 'Metrics scrapers', { type: 'podSelectors' })
const TA_METRICS = operatorFeature('obs.metrics', 'Metrics', [SCRAPERS])
const OPERATOR_QUESTIONS = [REGISTRY, ONBOARDING, AUTHORITY, TA_METRICS]

/** An Operator profile on the trust-anchor chart with all four of its features on. */
function onOperator(): AppState {
  const state = onConfiguration(Object.fromEntries(OPERATOR_QUESTIONS.map((f) => [f.feature, ON])))
  return { ...state, answers: { ...state.answers, role: 'operator', target: { ...state.answers.target, chart: TRUST_ANCHOR, chartVersion: '1.3.6' } } }
}

/** Renders Stage 6 for the Operator; returns the fetch mock. */
function renderOperator(): ReturnType<typeof mockApi> {
  const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, {
    questions: () => ({ features: OPERATOR_QUESTIONS }),
    pages: (body) => pagesOf(body.profile, OPERATOR_QUESTIONS),
  })
  render(
    <StoreProvider initial={onOperator()}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
  return fetchMock
}

describe('Configuration', () => {
  it('shows why the pages could not be listed instead of loading forever', async () => {
    renderStage(THREE_ON, () => HTTP_UNPROCESSABLE)
    expect(await screen.findByRole('alert')).toHaveTextContent(pagesErrorText(refusedFoundations(HTTP_UNPROCESSABLE)))
    expect(screen.queryByText(LOADING_TEXT)).not.toBeInTheDocument()
  })

  it('shows a later refusal above the pages it keeps', async () => {
    let calls = 0
    renderStage(THREE_ON, (body) => (calls++ === 0 ? pagesOf(body.profile, QUESTIONS) : HTTP_UNPROCESSABLE))
    await userEvent.type(await screen.findByLabelText(ENDPOINT.label), 'x')
    expect(await screen.findByRole('alert')).toHaveTextContent(pagesErrorText(refusedFoundations(HTTP_UNPROCESSABLE)))
    expect(pageTitle()).toHaveTextContent(TRACING.title)
  })

  it('lists one rail entry and one page per enabled feature, in order, and none for a disabled one', async () => {
    renderStage()
    const entries = within(await pageEntries()).getAllByRole('button')
    expect(entries.map((e) => e.textContent)).toEqual([TRACING, BROKER, RAINBOW].map((f) => `●${f.title}`))
    expect(screen.queryByRole('button', { name: METRICS.title })).not.toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(CONFIGURATION_HEADING)
    expect(pageTitle()).toHaveTextContent(TRACING.title)
    expect(screen.getByText(chartKeysText(TRACING.keys))).toBeInTheDocument()
    for (const title of [BROKER.title, RAINBOW.title]) {
      await showPage(title)
      expect(pageTitle()).toHaveTextContent(title)
    }
  })

  it('marks only the pages that need configuration', async () => {
    renderStage()
    const entries = await pageEntries()
    expect(within(entries).getAllByLabelText(NEEDS_CONFIGURATION)).toHaveLength(3)
    await userEvent.type(screen.getByLabelText(ENDPOINT.label), 'collector:4317')
    await waitFor(() => expect(within(entries).getAllByLabelText(NEEDS_CONFIGURATION)).toHaveLength(2))
  })

  it('shows the chart default as a hint and never as the answer', async () => {
    const fetchMock = renderStage()
    const endpoint = await screen.findByLabelText(ENDPOINT.label)
    expect(endpoint).toHaveValue('')
    expect(endpoint).toHaveAttribute('placeholder', defaultText(ENDPOINT.default))
    await waitFor(() => expect(lastAnswers(fetchMock)).toEqual({}))
  })

  it.each<[string, boolean | undefined, boolean, boolean]>([
    ['unanswered', undefined, false, false],
    ['answered on', true, true, false],
    ['answered off', false, false, true],
  ])('shows a bool %s as its own state', async (_, value, on, off) => {
    const state = { ...THREE_ON, answers: { ...THREE_ON.answers, values: value === undefined ? {} : { [CONSOLE.answerId]: value } } }
    renderStage(state)
    await screen.findByRole('radiogroup', { name: CONSOLE.label })
    expect(boolOption(CONSOLE, ON_LABEL).checked).toBe(on)
    expect(boolOption(CONSOLE, OFF_LABEL).checked).toBe(off)
    expect(screen.getByText(defaultText(CONSOLE.default), { exact: false })).toBeInTheDocument()
  })

  it.each<[string, string, (user: ReturnType<typeof userEvent.setup>) => Promise<void>, string, unknown]>([
    ['a string', TRACING.title, (u) => u.type(screen.getByLabelText(ENDPOINT.label), 'collector:4317'), ENDPOINT.answerId, 'collector:4317'],
    ['a number', TRACING.title, (u) => u.type(screen.getByLabelText(RATIO.label), '0.5'), RATIO.answerId, 0.5],
    ['a bool', TRACING.title, (u) => u.click(boolOption(CONSOLE, ON_LABEL)), CONSOLE.answerId, true],
    ['a bool equal to the chart default', TRACING.title, (u) => u.click(boolOption(CONSOLE, OFF_LABEL)), CONSOLE.answerId, false],
    ['an enum', BROKER.title, (u) => u.click(screen.getByRole('radio', { name: 'Split services' })), MODE.answerId, 'split'],
    [
      'a string list',
      BROKER.title,
      async (u) => {
        await u.type(screen.getByLabelText(newEntryLabel(MODELS.label)), 'smart-data{Enter}')
        await u.type(screen.getByLabelText(newEntryLabel(MODELS.label)), 'fiware')
        await u.click(screen.getByRole('button', { name: ADD_ENTRY }))
      },
      MODELS.answerId,
      ['smart-data', 'fiware'],
    ],
    ['a Secret name', RAINBOW.title, (u) => u.type(screen.getByLabelText(SECRET.label), 'rainbow-db'), SECRET.answerId, 'rainbow-db'],
  ])('edits %s answer', async (_, title, edit, id, want) => {
    const user = userEvent.setup()
    const fetchMock = renderStage()
    await showPage(title)
    await edit(user)
    await waitFor(() => expect(lastAnswers(fetchMock)[id]).toEqual(want))
  })

  it('removes a list entry and keeps the rest in order', async () => {
    const state = { ...THREE_ON, configurationPage: BROKER.feature }
    const fetchMock = renderStage({ ...state, answers: { ...state.answers, values: { [MODELS.answerId]: ['a', 'b', 'c'] } } })
    await userEvent.click(await screen.findByRole('button', { name: removeEntryLabel(MODELS.label, 1) }))
    await waitFor(() => expect(lastAnswers(fetchMock)[MODELS.answerId]).toEqual(['a', 'c']))
  })

  it('says a Secret answer is a name only', async () => {
    renderStage({ ...THREE_ON, configurationPage: RAINBOW.feature })
    expect(await screen.findByText(new RegExp(SECRET_HINT))).toBeInTheDocument()
  })

  it('removes the answer when the field is cleared', async () => {
    const fetchMock = renderStage({ ...THREE_ON, answers: { ...THREE_ON.answers, values: { [ENDPOINT.answerId]: 'collector:4317' } } })
    expect(await screen.findByLabelText(ENDPOINT.label)).toHaveValue('collector:4317')
    await userEvent.click(screen.getByRole('button', { name: `${CLEAR_LABEL}: ${ENDPOINT.label}` }))
    expect(screen.getByLabelText(ENDPOINT.label)).toHaveValue('')
    await waitFor(() => expect(lastAnswers(fetchMock)).not.toHaveProperty(ENDPOINT.answerId))
  })

  it('marks a field to ask later and lists it by its label among the open questions', async () => {
    renderStage()
    const ask = await screen.findByRole('button', { name: `Ask ${TRACING.title}: ${RATIO.label} later` })
    await userEvent.click(ask)
    expect(ask).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(screen.getByRole('button', { name: /Review/ }))
    const open = await screen.findByRole('heading', { name: /Open questions/ })
    const list = within(open.parentElement as HTMLElement)
    expect(list.getByText(`${TRACING.title}: ${RATIO.label}`)).toBeInTheDocument()
    expect(list.getByText(`${TRACING.title}: ${ENDPOINT.label}`)).toBeInTheDocument()
  })

  it('walks the pages with Back and Next before leaving the stage', async () => {
    renderStage()
    await pageEntries()
    const next = () => screen.getByRole('button', { name: /^Next/ })
    expect(next()).toHaveTextContent(`Next: ${BROKER.title}`)
    await userEvent.click(next())
    expect(pageTitle()).toHaveTextContent(BROKER.title)
    await userEvent.click(next())
    expect(pageTitle()).toHaveTextContent(RAINBOW.title)
    expect(next()).toHaveTextContent('Next: Review')
    await userEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(pageTitle()).toHaveTextContent(BROKER.title)
  })

  it('enters the stage on its last page when walking back from Review', async () => {
    renderStage({ ...THREE_ON, stage: StageId.Review })
    await pageEntries()
    await userEvent.click(screen.getByRole('button', { name: 'Back' }))
    expect(pageTitle()).toHaveTextContent(RAINBOW.title)
  })

  it('says a feature without questions uses the chart defaults', async () => {
    renderStage(onConfiguration({ [METRICS.feature]: ON }))
    expect(await screen.findByText(NO_QUESTIONS_TEXT)).toBeInTheDocument()
    expect(within(await pageEntries()).queryByLabelText(NEEDS_CONFIGURATION)).not.toBeInTheDocument()
  })

  it('shows the trust-anchor pages by their catalogue titles, guides and statuses', async () => {
    const requested: string[] = []
    mockApi(undefined, undefined, undefined, {}, {}, {}, {
      questions: (chart) => {
        requested.push(chart)
        return { features: OPERATOR_QUESTIONS }
      },
      pages: (body) => pagesOf(body.profile, OPERATOR_QUESTIONS),
    })
    render(
      <StoreProvider initial={onOperator()}>
        <Chrome stages={STAGES} />
      </StoreProvider>,
    )
    const entries = await pageEntries()
    expect(within(entries).getAllByRole('button').map((e) => e.textContent?.replace('●', ''))).toEqual(OPERATOR_QUESTIONS.map((f) => f.title))
    expect(requested).toContain(TRUST_ANCHOR)
    expect(pageTitle()).toHaveTextContent(REGISTRY.title)
    expect(screen.getByRole('link', { name: GUIDE_LINK })).toHaveAttribute('href', expect.stringContaining(OPERATOR_DOCS))
    await showPage(ONBOARDING.title)
    expect(screen.getByText(NO_QUESTIONS_TEXT)).toBeInTheDocument()
    await showPage(AUTHORITY.title)
    expect(pageTitle()).toHaveTextContent(AUTHORITY.title)
    expect(screen.getByLabelText(HOLDER_DID)).toBeInTheDocument()
  })

  it('sends a DID typed into the Holder DID without a field error', async () => {
    const user = userEvent.setup()
    const fetchMock = renderOperator()
    await showPage(AUTHORITY.title)
    await user.type(screen.getByLabelText(HOLDER_DID), HOLDER_DID_VALUE)
    await waitFor(() => expect(lastAnswers(fetchMock)[HOLDER.answerId]).toBe(HOLDER_DID_VALUE))
    expect(screen.queryByText(MSG_DID)).not.toBeInTheDocument()
  })

  it('shows the DID error for a host typed into the Holder DID and does not send it', async () => {
    const user = userEvent.setup()
    const fetchMock = renderOperator()
    await showPage(AUTHORITY.title)
    await user.type(screen.getByLabelText(HOLDER_DID), 'dataspace-authority.org')
    expect(await screen.findByText(MSG_DID)).toBeInTheDocument()
    expect(lastAnswers(fetchMock)).not.toHaveProperty([HOLDER.answerId])
  })

  it('adds pod selector rows and refuses an invalid one', async () => {
    const user = userEvent.setup()
    const fetchMock = renderOperator()
    await showPage(TA_METRICS.title)
    const namespace = () => screen.getByLabelText(`${newEntryLabel(SCRAPERS.label)}: ${SELECTOR_NAMESPACE}`)
    const labels = () => screen.getByLabelText(`${newEntryLabel(SCRAPERS.label)}: ${SELECTOR_LABELS}`)
    await user.type(namespace(), 'Monitoring')
    await user.type(labels(), 'app=prometheus')
    expect(screen.getByRole('button', { name: ADD_ENTRY })).toBeDisabled()
    await user.clear(namespace())
    await user.type(namespace(), 'monitoring')
    await user.type(labels(), ', tier=scrape{Enter}')
    const podLabels = { app: 'prometheus', tier: 'scrape' }
    await waitFor(() => expect(lastAnswers(fetchMock)[SCRAPERS.answerId]).toEqual([{ namespace: 'monitoring', podLabels }]))
    expect(screen.getByText(selectorText('monitoring', podLabels))).toBeInTheDocument()
    expect(labels()).toHaveValue('')
  })

  it('says so without an enabled feature and links Stage 5', async () => {
    renderStage(onConfiguration({ [METRICS.feature]: OFF }))
    expect(await screen.findByText(NO_PAGES_TEXT)).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: PAGES_LABEL })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: NO_PAGES_LINK }))
    expect(screen.getByRole('heading', { level: 1 })).not.toHaveTextContent(CONFIGURATION_HEADING)
  })

  it.each<[string, Partial<Page>, string]>([
    ['kept from the loaded file', { kept: [MODELS.answerId] }, KEPT_NOTE],
    ['lost by the loaded file', { underived: [MODELS.answerId] }, UNDERIVED_NOTE],
  ])('notes a question %s', async (_, loaded, note) => {
    const pages = (body: PagesBody): PagesResult => {
      const result = pagesOf(body.profile, QUESTIONS)
      return { ...result, pages: result.pages.map((p) => (p.feature === BROKER.feature ? { ...p, ...loaded } : p)) }
    }
    renderStage({ ...THREE_ON, configurationPage: BROKER.feature }, pages)
    expect(await screen.findByText(new RegExp(note.slice(0, 20)))).toBeInTheDocument()
  })
})

describe('Stage 5 counter and Review', () => {
  // Rows on Stage 5 carry the catalogue's titles, not the question list's.
  const CATALOGUE_TRACING = catalogueFeature(TRACING.feature)
  const CATALOGUE_BROKER = catalogueFeature(BROKER.feature)
  const onStage = (stage: StageId, values: AppState['answers']['values'] = {}): AppState => ({ ...THREE_ON, stage, answers: { ...THREE_ON.answers, values } })
  const railStage = (label: RegExp) => within(screen.getByRole('navigation', { name: 'Stages' })).getByRole('button', { name: label })
  const needCounter = () => document.getElementById(NEED_CONFIGURATION_ID)
  const featureRow = (title: string) => screen.getByRole('checkbox', { name: title }).closest('.feature') as HTMLElement
  const reviewItem = async (title: string) => {
    const panel = (await screen.findByRole('heading', { level: 3, name: REVIEW_HEADING })).closest('.panel') as HTMLElement
    return within(panel).getByRole('button', { name: configureLabel(title) }).closest('li') as HTMLElement
  }

  it('counts and dots the enabled features whose page needs configuration', async () => {
    renderStage(onStage(StageId.Features))
    await waitFor(() => expect(needCounter()).toHaveTextContent(needConfigurationText(2)))
    expect(within(featureRow(CATALOGUE_TRACING.title)).getByLabelText(NEEDS_CONFIGURATION)).toBeInTheDocument()
    expect(within(featureRow(CATALOGUE_BROKER.title)).getByLabelText(NEEDS_CONFIGURATION)).toBeInTheDocument()
  })

  it('decrements the counter once the last open question of a page is answered', async () => {
    renderStage(onStage(StageId.Features))
    await waitFor(() => expect(needCounter()).toHaveTextContent(needConfigurationText(2)))
    await showPage(TRACING.title)
    await userEvent.type(screen.getByLabelText(ENDPOINT.label), 'collector:4317')
    await userEvent.click(railStage(/\d Features/))
    await waitFor(() => expect(needCounter()).toHaveTextContent(needConfigurationText(1)))
    expect(within(featureRow(CATALOGUE_TRACING.title)).queryByLabelText(NEEDS_CONFIGURATION)).not.toBeInTheDocument()
  })

  const markerOf = (title: string) => featureRow(title).querySelector('.questions')
  const BROKER_OFF: AppState = { ...onStage(StageId.Features), answers: { ...THREE_ON.answers, features: { ...THREE_ON.answers.features, [BROKER.feature]: OFF } } }

  it.each<[string, AppState, [string, string | null][], boolean]>([
    ['an unanswered required one', onStage(StageId.Features), [[CATALOGUE_TRACING.title, questionsMarker(1)], [CATALOGUE_BROKER.title, questionsMarker(0)]], true],
    ['a marked one', { ...onStage(StageId.Features), open: [`answers.${MODE.answerId}`] }, [[CATALOGUE_BROKER.title, questionsMarker(1)]], true],
    ['none once the required one is answered', onStage(StageId.Features, { [ENDPOINT.answerId]: 'collector:4317' }), [[CATALOGUE_TRACING.title, questionsMarker(0)]], false],
    ['no marker while the feature is off', BROKER_OFF, [[CATALOGUE_BROKER.title, null]], true],
  ])('marks each on feature with its open questions: %s', async (_, state, rows, legend) => {
    renderStage(state)
    await within(await pageEntries()).findAllByRole('button')
    await screen.findByRole('checkbox', { name: CATALOGUE_TRACING.title })
    for (const [title, marker] of rows) {
      if (marker === null) expect(markerOf(title)).toBeNull()
      else await waitFor(() => expect(markerOf(title)?.textContent).toBe(marker))
    }
    expect(screen.queryByText(QUESTIONS_LEGEND) !== null).toBe(legend)
  })

  it('drops the open count from the marker once the page is answered', async () => {
    renderStage(onStage(StageId.Features))
    await waitFor(() => expect(markerOf(CATALOGUE_TRACING.title)?.textContent).toBe(questionsMarker(1)))
    await showPage(TRACING.title)
    await userEvent.type(screen.getByLabelText(ENDPOINT.label), 'collector:4317')
    await userEvent.click(railStage(/\d Features/))
    await waitFor(() => expect(markerOf(CATALOGUE_TRACING.title)?.textContent).toBe(questionsMarker(0)))
    expect(screen.queryByText(QUESTIONS_LEGEND)).not.toBeInTheDocument()
  })

  it('hides the counter when no page needs configuration', async () => {
    const answered = { [ENDPOINT.answerId]: 'collector:4317', [MODE.answerId]: 'single', [SECRET.answerId]: 'rainbow-db' }
    renderStage(onStage(StageId.Features, answered))
    await within(await pageEntries()).findAllByRole('button')
    await screen.findByRole('checkbox', { name: CATALOGUE_TRACING.title })
    expect(needCounter()).toBeEmptyDOMElement()
    expect(screen.queryByLabelText(NEEDS_CONFIGURATION)).not.toBeInTheDocument()
  })

  it.each<[string, AppState['answers']['values'], string, string, string[]]>([
    ['an untouched page as using defaults', {}, BROKER.title, statusText(PageStatus.Defaults), []],
    ['an answered page as configured', { [MODE.answerId]: 'split' }, BROKER.title, statusText(PageStatus.Configured), [answeredText([MODE.label])]],
    ['a page missing a required answer as incomplete', {}, TRACING.title, statusText(PageStatus.Incomplete), [missingText([ENDPOINT.label])]],
  ])('lists %s on Review', async (_, values, title, status, lines) => {
    renderStage(onStage(StageId.Review, values))
    const item = await reviewItem(title)
    expect(within(item).getByText(status)).toBeInTheDocument()
    expect(Array.from(item.querySelectorAll('p'), (p) => p.textContent)).toEqual(lines)
  })

  it.each<[string, Partial<Page>, string]>([
    ['kept from the loaded file', { kept: [MODELS.answerId] }, keptFromFileText([MODELS.label])],
    ['in the loaded file but not read back', { underived: [MODELS.answerId] }, underivedText([MODELS.label])],
  ])('names a list question %s on Review and links its page', async (_, loaded, line) => {
    const pages = (body: PagesBody): PagesResult => {
      const result = pagesOf(body.profile, QUESTIONS)
      return { ...result, pages: result.pages.map((p) => (p.feature === BROKER.feature ? { ...p, ...loaded } : p)) }
    }
    renderStage(onStage(StageId.Review), pages)
    const item = await reviewItem(BROKER.title)
    expect(within(item).getByText(line)).toBeInTheDocument()
    await userEvent.click(within(item).getByRole('button', { name: configureLabel(BROKER.title) }))
    expect(pageTitle()).toHaveTextContent(BROKER.title)
  })
})

describe('an inherited question', () => {
  const SOURCE = { id: 'host.keycloak', label: 'Keycloak host', stage: StageId.Foundations }
  const DOMAIN = question('identity.statuslist', 'serverDomain', 'Status list server domain', { inheritsFrom: SOURCE })
  const STATUS_LIST = feature('identity.statuslist', 'Status list', [DOMAIN])
  const OWN = 'status.acme.org'
  const onPage = (values: AppState['answers']['values'], stage: StageId = StageId.Configuration): AppState => ({
    ...onConfiguration({ [STATUS_LIST.feature]: ON }),
    stage,
    foundations: FOUNDATIONS.foundations,
    answers: { ...initialState.answers, role: 'provider', features: { [STATUS_LIST.feature]: ON }, values },
  })
  const renderPage = (state: AppState, pages: (body: PagesBody) => FoundationAnswer<PagesResult> = (body) => pagesOf(body.profile, [STATUS_LIST])) => {
    const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, { questions: () => ({ features: [STATUS_LIST] }), pages })
    render(
      <StoreProvider initial={state}>
        <Chrome stages={STAGES} />
      </StoreProvider>,
    )
    return fetchMock
  }
  const shown = async () => screen.findByLabelText(DOMAIN.label)

  it.each([
    ['acme.org', 'keycloak.acme.org'],
    ['other.org', 'keycloak.other.org'],
  ])('follows its source while unanswered (domain %s)', async (base, want) => {
    renderPage(onPage({ 'domain.base': base }))
    expect(await shown()).toHaveTextContent(want)
    expect(screen.getByText(INHERITED_BADGE)).toBeInTheDocument()
    expect(screen.getByText(inheritedFromText(3))).toBeInTheDocument()
  })

  it('keeps an override when the source changes, and reset follows the source again', async () => {
    const fetchMock = renderPage(onPage({ 'domain.base': 'other.org', [DOMAIN.answerId]: OWN }))
    expect(await shown()).toHaveValue(OWN)
    expect(screen.getByText(PINNED_BADGE)).toBeInTheDocument()
    expect(screen.getByText(wouldInherit('keycloak.other.org'))).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: RESET_INHERITED_LABEL }))
    expect(await shown()).toHaveTextContent('keycloak.other.org')
    await waitFor(() => expect(lastAnswers(fetchMock)).not.toHaveProperty(DOMAIN.answerId))
  })

  it('turns only a value that differs from the inherited one into an answer', async () => {
    const fetchMock = renderPage(onPage({ 'domain.base': 'acme.org' }))
    await userEvent.click(await screen.findByRole('button', { name: `${OVERRIDE_LABEL} ${DOMAIN.label}` }))
    const input = screen.getByLabelText(DOMAIN.label)
    expect(input).toHaveValue('keycloak.acme.org')
    await userEvent.clear(input)
    await userEvent.type(input, OWN)
    await waitFor(() => expect(lastAnswers(fetchMock)).toHaveProperty(DOMAIN.answerId, OWN))
    expect(screen.getByText(PINNED_BADGE)).toBeInTheDocument()
  })

  it('links its source to the field it is asked in', async () => {
    renderPage(onPage({ 'domain.base': 'acme.org' }))
    await userEvent.click(await screen.findByRole('button', { name: SOURCE.label }))
    expect(await screen.findByRole('heading', { name: FOUNDATIONS_HEADING })).toBeInTheDocument()
  })

  it('shows a question the loaded file keeps as a plain field, not as inherited', async () => {
    const pages = (body: PagesBody): PagesResult => {
      const result = pagesOf(body.profile, [STATUS_LIST])
      return { ...result, pages: result.pages.map((p) => ({ ...p, kept: [DOMAIN.answerId] })) }
    }
    renderPage(onPage({ 'domain.base': 'acme.org' }), pages)
    expect(await screen.findByText(new RegExp(KEPT_NOTE.slice(0, 20)))).toBeInTheDocument()
    expect(await shown()).toHaveValue('')
    expect(screen.queryByText(INHERITED_BADGE)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: `${OVERRIDE_LABEL} ${DOMAIN.label}` })).not.toBeInTheDocument()
  })

  it.each<[string, AppState['answers']['values'], Partial<Page>, string]>([
    ['inherited',{ 'domain.base': 'acme.org' }, { inherited: [DOMAIN.answerId] }, inheritedText([DOMAIN.label])],
    ['overridden', { 'domain.base': 'acme.org', [DOMAIN.answerId]: OWN }, {}, overriddenText([DOMAIN.label])],
  ])('names an %s question on Review', async (_, values, listed, line) => {
    const pages = (body: PagesBody): PagesResult => {
      const result = pagesOf(body.profile, [STATUS_LIST])
      return { ...result, pages: result.pages.map((p) => ({ ...p, ...listed })) }
    }
    renderPage(onPage(values, StageId.Review), pages)
    const panel = (await screen.findByRole('heading', { level: 3, name: REVIEW_HEADING })).closest('.panel') as HTMLElement
    expect(await within(panel).findByText(line)).toBeInTheDocument()
  })
})
