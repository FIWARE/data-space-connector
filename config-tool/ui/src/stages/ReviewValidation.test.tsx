/** Review's validation pane: grouping, links, L3 locations, the gate line, skipped layers and when the gate runs. */
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { EditorView } from '@codemirror/view'
import { describe, expect, it, vi } from 'vitest'
import type { FeatureQuestions, Question } from '../api/configuration'
import type { Finding } from '../api/render'
import type { ValidationResult } from '../api/validate'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { Environment, TargetType } from '../state/answers'
import { useStore } from '../state/context'
import { fieldElementId } from '../state/openQuestions'
import { initialState, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { DOMAIN_WARNING, FOUNDATIONS, mockApi, pagesOf, VALIDATION_PASSED } from '../test/api'
import { EDITOR_LABEL } from './expertText'
import { READ_MORE } from './findingsText'
import { FOUNDATIONS_HEADING } from './Foundations'
import { ReviewValidation } from './ReviewValidation'
import {
  GENERATE_BLOCKED,
  GENERATE_LABEL,
  GENERATE_STALE,
  GENERATE_UNVALIDATED,
  LAYER_LABELS,
  NO_FINDINGS,
  SEVERITY_HEADINGS,
  VALIDATE_AGAIN,
  VALIDATION_HEADING,
  VALIDATION_STALE,
} from './validationText'

const RENDER_TEMPLATE = 'data-space-connector/templates/identityhub-deployment.yaml'
const RENDER_LINE = 42
const SCHEMA_LINE = 7
/** A caller's reason to hold Generate back, such as missing file names. */
const NOT_READY = 'Not ready yet.'
const CHART_DIR_REASON = 'no chart directory, start with --chart-dir'

/** A store whose answers are valid, so the gate runs. */
const ANSWERED: Partial<AppState> = {
  answers: {
    infrastructure: {},
    values: { 'domain.base': 'acme.org' },
    role: 'provider',
    features: {},
    target: { ...initialState.answers.target, type: TargetType.File, namespace: 'provider', releaseName: 'provider', chartVersion: '10.16.0', environment: Environment.Production },
  },
  foundations: FOUNDATIONS.foundations,
}

const RULE_ERROR: Finding = { ...DOMAIN_WARNING, rule: 'host-collision', severity: 'error', message: 'Two hosts collide.' }
const SCHEMA_ERROR: Finding = { ...DOMAIN_WARNING, rule: 'schema', severity: 'error', layer: 'schema', message: 'must be integer', line: SCHEMA_LINE }
const SCHEMA_WARNING: Finding = { ...SCHEMA_ERROR, severity: 'warning', message: 'unknown key' }
const RENDER_WARNING: Finding = { ...DOMAIN_WARNING, rule: 'render', layer: 'render', message: 'template failed', template: RENDER_TEMPLATE, line: RENDER_LINE }
const RENDER_INFO: Finding = { ...RENDER_WARNING, severity: 'info', message: 'chart version differs', template: undefined, line: undefined }

const CONSEQUENCE = 'Participants cannot reach the connector.'
const VALUES_PATH = 'keycloak.ingress.hostname'
const PATH_LINE = 12
const ATTRIBUTED_SCHEMA: Finding = { ...SCHEMA_ERROR, consequence: CONSEQUENCE, path: VALUES_PATH, pathLine: PATH_LINE }
const COMPOSED = 'tracing:\n  enabled: true\nkeycloak:\n  replicas: 2\n'
const REPLICAS_LINE = 4
const ENABLED_LINE = 2
const UNATTRIBUTED_SCHEMA: Finding = { ...SCHEMA_ERROR, stage: StageId.Review, field: 'overrides.keycloak.replicas', path: 'keycloak.replicas', pathLine: REPLICAS_LINE }
const ACME_FIELD = 'infrastructure.certManager.acmeEmail'
const WHEN_RULE: Finding = { ...DOMAIN_WARNING, rule: 'acme-email-for-prod-issuer', severity: 'error', stage: StageId.Infrastructure, field: ACME_FIELD }
const ENDPOINT: Question = {
  answerId: 'obs.tracing.endpoint', id: 'endpoint', label: 'Collector endpoint', help: '', type: 'string', options: [], default: null,
  minimum: null, required: true, docs: '', renders: [], inheritsFrom: null,
}
const TRACING: FeatureQuestions = { feature: 'obs.tracing', title: 'Tracing', summary: 'Tracing.', docs: '', keys: ['tracing'], questions: [ENDPOINT] }
const QUESTION_RULE: Finding = { ...DOMAIN_WARNING, rule: 'tracing-endpoint', stage: StageId.Configuration, field: `answers.${ENDPOINT.answerId}` }
const FEATURE_RULE: Finding = { ...DOMAIN_WARNING, rule: 'needs', stage: StageId.Features, field: `features.${TRACING.feature}` }
const RENDER_UNKEYED: Finding = { ...RENDER_WARNING, stage: StageId.Review, field: '' }
/** An L3 failure under a hand-written key: Helm names the whole chain, the gate attributes its longest present prefix. */
const RENDER_HAND: Finding = { ...RENDER_WARNING, stage: StageId.Review, field: 'overrides.tracing.enabled', path: 'tracing.enabled.name', pathLine: ENABLED_LINE }

/** The store of a click-to-field case: the answers that show the field its finding names. */
const NAVIGABLE: Partial<AppState> = {
  answers: {
    ...(ANSWERED.answers as AppState['answers']),
    features: { [TRACING.feature]: { enabled: true, source: 'preset' } },
    infrastructure: { certManager: { mode: 'bundled', answers: { type: 'prod' } } },
  },
}

function result(findings: Finding[], layers = VALIDATION_PASSED.layers): ValidationResult {
  return { findings, blocking: findings.some((f) => f.severity === 'error'), layers }
}

function fakeGate(answer: ValidationResult) {
  return mockApi(undefined, undefined, undefined, {}, {}, {}, { validateLayers: () => answer })
}

function renderReview() {
  return render(
    <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, visited: [StageId.Review], ...ANSWERED }}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
}

const EDIT_ANSWER = 'Edit an answer'

/** Stands in for an edit made while Review is open, such as a pin reset. */
function EditAnswer() {
  const { dispatch } = useStore()
  return (
    <button type="button" onClick={() => dispatch({ type: 'setAnswer', id: 'domain.base', value: 'other.org' })}>
      {EDIT_ANSWER}
    </button>
  )
}

/** Review over a gate answering `findings`, with the bundle data every stage a finding links to needs. */
function renderNavigable(findings: Finding[]) {
  mockApi(undefined, undefined, undefined, {}, {}, {}, {
    validateLayers: () => result(findings),
    questions: () => ({ features: [TRACING] }),
    pages: (body) => pagesOf(body.profile, [TRACING]),
    expert: () => ({ text: COMPOSED, sha256: 'c'.repeat(64), owned: [], findings: [UNATTRIBUTED_SCHEMA] }),
  })
  return render(
    <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, visited: [StageId.Review], ...ANSWERED, ...NAVIGABLE }}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
}

const focused = (field: string) => () => expect(document.getElementById(fieldElementId(field as Parameters<typeof fieldElementId>[0]))).toHaveFocus()
const expertAt = (line: number) => () => {
  const view = EditorView.findFromDOM(screen.getByRole('textbox', { name: EDITOR_LABEL }))
  expect(view?.hasFocus).toBe(true)
  expect(view && view.state.doc.lineAt(view.state.selection.main.head).number).toBe(line)
}

const pane = async () => within((await screen.findByRole('heading', { level: 3, name: VALIDATION_HEADING })).closest('.panel') as HTMLElement)
const layerRequests = (fetchMock: ReturnType<typeof mockApi>) =>
  fetchMock.mock.calls.filter(([input]) => new URL(String(input), 'http://x').pathname === '/api/validate/layers')

describe('ReviewValidation', () => {
  it('groups findings by severity, errors first, then by layer', async () => {
    fakeGate(result([RENDER_WARNING, RULE_ERROR, SCHEMA_WARNING, SCHEMA_ERROR, RENDER_INFO]))
    renderReview()
    const p = await pane()
    await p.findByRole('heading', { level: 4, name: SEVERITY_HEADINGS.error })
    expect(p.getAllByRole('heading', { level: 4 }).map((h) => h.textContent)).toEqual([SEVERITY_HEADINGS.error, SEVERITY_HEADINGS.warning, SEVERITY_HEADINGS.info])
    expect(p.getAllByRole('heading', { level: 5 }).map((h) => h.textContent)).toEqual([
      LAYER_LABELS.schema,
      LAYER_LABELS.rules,
      LAYER_LABELS.schema,
      LAYER_LABELS.render,
      LAYER_LABELS.render,
    ])
  })

  it.each<[string, Finding, string]>([
    ['a rule finding', RULE_ERROR, 'Go to Base domain'],
    ['a render finding', RENDER_WARNING, 'Go to Base domain'],
  ])('links %s to its stage and field', async (_name, finding, link) => {
    fakeGate(result([finding]))
    renderReview()
    const p = await pane()
    await userEvent.click(await p.findByRole('button', { name: link }))
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(FOUNDATIONS_HEADING)
  })

  it.each<[string, Finding, string, () => void]>([
    ['an attributed schema finding to its Foundations field', ATTRIBUTED_SCHEMA, 'Go to Base domain', focused('answers.domain.base')],
    ['a when rule to its Stage 4 field', WHEN_RULE, 'Go to TLS certificates (cert-manager): ACME contact', focused(ACME_FIELD)],
    ['a feature question to its Configuration page', QUESTION_RULE, 'Go to Tracing: Collector endpoint', focused(QUESTION_RULE.field)],
    ['a feature finding to its toggle', FEATURE_RULE, 'Go to Tracing', focused(FEATURE_RULE.field)],
    ['a keyed render finding to its field', RENDER_WARNING, 'Go to Base domain', focused('answers.domain.base')],
    ['an unattributed schema finding to its line in Expert', UNATTRIBUTED_SCHEMA, 'Open keycloak.replicas in Expert', expertAt(REPLICAS_LINE)],
    ['a render finding under a hand-written key to its line in Expert', RENDER_HAND, 'Open tracing.enabled in Expert', expertAt(ENABLED_LINE)],
  ])('takes %s', async (_name, finding, link, landed) => {
    renderNavigable([finding])
    const p = await pane()
    await userEvent.click(await p.findByRole('button', { name: link }))
    await waitFor(landed)
  })

  it('leads with the consequence, then the message, the values path with its line and the doc', async () => {
    fakeGate(result([ATTRIBUTED_SCHEMA]))
    renderReview()
    const item = await (await pane()).findByRole('listitem')
    expect(item).toHaveTextContent(`${CONSEQUENCE}${ATTRIBUTED_SCHEMA.message}${VALUES_PATH} (line ${PATH_LINE})${READ_MORE}`)
    expect(item.querySelector('strong')?.textContent).toBe(CONSEQUENCE)
    expect(item.querySelector('code')?.textContent).toBe(`${VALUES_PATH} (line ${PATH_LINE})`)
    expect(within(item).getByRole('link', { name: READ_MORE })).toBeInTheDocument()
  })

  it('lists an overwrite-edited warning with its path, and it does not block', async () => {
    const overwrite: Finding = { ...ATTRIBUTED_SCHEMA, rule: 'overwrite-edited', severity: 'warning', message: `${VALUES_PATH} sits in a generated block that was changed in the file since the last generate` }
    fakeGate(result([overwrite]))
    renderReview()
    const item = await (await pane()).findByRole('listitem')
    expect(item).toHaveTextContent(overwrite.message)
    expect(item.querySelector('code')?.textContent).toBe(`${VALUES_PATH} (line ${PATH_LINE})`)
    expect(result([overwrite]).blocking).toBe(false)
  })

  it('shows a render finding without a key at its template line, with no link to a field', async () => {
    fakeGate(result([RENDER_UNKEYED]))
    renderReview()
    const item = await (await pane()).findByRole('listitem')
    expect(item.querySelector('code')?.textContent).toBe(`${RENDER_TEMPLATE}:${RENDER_LINE}`)
    expect(within(item).queryByRole('button')).not.toBeInTheDocument()
  })

  it.each<[string, Finding, string | undefined]>([
    ['template and line', RENDER_WARNING, `${RENDER_TEMPLATE}:${RENDER_LINE}`],
    ['the template alone without a line', { ...RENDER_WARNING, line: undefined }, RENDER_TEMPLATE],
    ['no location for a schema finding', SCHEMA_ERROR, undefined],
  ])('shows %s', async (_name, finding, location) => {
    fakeGate(result([finding]))
    renderReview()
    const p = await pane()
    const item = await p.findByRole('listitem')
    expect(item.querySelector('code')?.textContent).toBe(location)
  })

  it.each<[string, ValidationResult, string]>([
    ['blocks on an error', result([RULE_ERROR, RENDER_WARNING]), 'Generation blocked: 1 error'],
    ['is ready with only warnings', result([RENDER_WARNING, SCHEMA_WARNING]), 'Ready to generate (2 warnings)'],
    ['is ready without findings', VALIDATION_PASSED, 'Ready to generate (0 warnings)'],
  ])('gate line %s', async (_name, answer, line) => {
    fakeGate(answer)
    renderReview()
    const p = await pane()
    expect(await p.findByText(line)).toBeInTheDocument()
  })

  it.each<[string, ValidationResult, boolean]>([
    ['disables Generate with an error', result([RULE_ERROR]), true],
    ['enables Generate with only warnings', result([RENDER_WARNING]), false],
  ])('%s', async (_name, answer, disabled) => {
    fakeGate(answer)
    const onGenerate = vi.fn()
    render(
      <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, ...ANSWERED }}>
        <ReviewValidation onGenerate={onGenerate} />
      </StoreProvider>,
    )
    const generate = screen.getByRole('button', { name: GENERATE_LABEL })
    await waitFor(() => expect(screen.queryByRole('status')).not.toBeInTheDocument())
    await screen.findByText(/^(Generation blocked|Ready to generate)/)
    if (disabled) {
      expect(generate).toBeDisabled()
      expect(generate).toHaveAttribute('title', GENERATE_BLOCKED)
    } else {
      expect(generate).toBeEnabled()
      await userEvent.click(generate)
      expect(onGenerate).toHaveBeenCalledOnce()
    }
  })

  it('names the reason of a skipped layer', async () => {
    fakeGate(result([], [...VALIDATION_PASSED.layers.filter((l) => l.layer !== 'render'), { layer: 'render', ran: false, reason: CHART_DIR_REASON }]))
    renderReview()
    const p = await pane()
    expect(await p.findByText(`${LAYER_LABELS.render} not run: ${CHART_DIR_REASON}`)).toBeInTheDocument()
    expect(p.getByText(NO_FINDINGS)).toBeInTheDocument()
  })

  it('runs once when Review opens and again only on request', async () => {
    const fetchMock = fakeGate(VALIDATION_PASSED)
    renderReview()
    const p = await pane()
    await p.findByText(NO_FINDINGS)
    expect(layerRequests(fetchMock)).toHaveLength(1)
    await userEvent.click(p.getByRole('button', { name: VALIDATE_AGAIN }))
    await waitFor(() => expect(layerRequests(fetchMock)).toHaveLength(2))
  })

  it.each<[string, ValidationResult, Partial<AppState>, string]>([
    ['the unvalidated reason while answers are incomplete', VALIDATION_PASSED, {}, GENERATE_UNVALIDATED],
    ['the blocking reason over the caller’s', result([RULE_ERROR]), ANSWERED, GENERATE_BLOCKED],
    ['the caller’s reason once the result passes', VALIDATION_PASSED, ANSWERED, NOT_READY],
  ])('gives %s', async (_name, answer, more, want) => {
    fakeGate(answer)
    render(
      <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, ...more }}>
        <ReviewValidation onGenerate={vi.fn()} notReady={NOT_READY} />
      </StoreProvider>,
    )
    const generate = screen.getByRole('button', { name: GENERATE_LABEL })
    await waitFor(() => expect(generate).toHaveAttribute('title', want))
    expect(generate).toBeDisabled()
  })

  it('disables Generate once an answer changes after a passing result, until validated again', async () => {
    fakeGate(VALIDATION_PASSED)
    render(
      <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, ...ANSWERED }}>
        <ReviewValidation onGenerate={vi.fn()} />
        <EditAnswer />
      </StoreProvider>,
    )
    const generate = screen.getByRole('button', { name: GENERATE_LABEL })
    await waitFor(() => expect(generate).toBeEnabled())
    await userEvent.click(screen.getByRole('button', { name: EDIT_ANSWER }))
    expect(generate).toBeDisabled()
    expect(generate).toHaveAttribute('title', GENERATE_STALE)
    expect(screen.getByText(VALIDATION_STALE)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: VALIDATE_AGAIN }))
    await waitFor(() => expect(generate).toBeEnabled())
    expect(screen.queryByText(VALIDATION_STALE)).not.toBeInTheDocument()
  })
})
