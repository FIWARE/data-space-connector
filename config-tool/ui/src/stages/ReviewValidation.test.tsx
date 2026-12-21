/** Review's validation pane: grouping, links, L3 locations, the gate line, skipped layers and when the gate runs. */
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { Finding } from '../api/render'
import type { ValidationResult } from '../api/validate'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { Environment, TargetType } from '../state/answers'
import { useStore } from '../state/context'
import { initialState, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { DOMAIN_WARNING, FOUNDATIONS, mockApi, VALIDATION_PASSED } from '../test/api'
import { FOUNDATIONS_HEADING } from './Foundations'
import { ReviewValidation } from './ReviewValidation'
import {
  GENERATE_BLOCKED,
  GENERATE_LABEL,
  GENERATE_STALE,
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
