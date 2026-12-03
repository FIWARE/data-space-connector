import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useEffect, useState } from 'react'
import { describe, expect, it } from 'vitest'
import type { FeatureChoice, FeaturesResult } from '../api/features'
import type { Feature } from '../api/roles'
import type { FeatureState } from '../api/profile'
import { repositoryDocUrl } from '../links'
import { Environment, TargetType, type Target } from '../state/answers'
import { useStore } from '../state/context'
import { initialState, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { toProfile } from '../api/profile'
import type { FeatureGroup } from '../api/roles'
import { catalogueFeature, FEATURE_DEFAULTS, MODEL, mockApi, POSTGRES, recordToggle, refusedRole, REPORT, ROLES, type FeaturesBody, type RoleFakes } from '../test/api'
import { READ_ONLY_HINT } from './DerivedAnswers'
import { EXCLUDED_LINK, Features, KEEP_ON, KEYS_TOGGLE, NO_ROLE_ANSWERS_HINT, NO_ROLE_LINK, TURN_OFF, WRITES_OFF_HEADING } from './Features'
import { counterText, excludedText, groupTitle, QUESTIONS_LEGEND, questionsMarker } from './featuresText'

const HTTP_UNPROCESSABLE = 422
const DSC_MODEL = { chart: 'data-space-connector', version: '10.16.0', revision: 3 }
const ISSUER = catalogueFeature('identity.issuer')
const BROKER = catalogueFeature('data.scorpio')
const TRACING = catalogueFeature('obs.tracing')
const REGISTRY = catalogueFeature('ta.registry')
const WALLETS: Feature = { ...FEATURE_DEFAULTS, id: 'identity.wallets', title: 'Wallet clients', summary: 'Lissi and EUDI.', group: 'identity' }
const KEYCLOAK = 'keycloak'
const PRESET_ON: FeatureState = { enabled: true, source: 'preset' }
const PINNED: Target = {
  ...initialState.answers.target,
  type: TargetType.File,
  namespace: 'provider',
  releaseName: 'provider',
  environment: Environment.Production,
  chartVersion: '10.16.0',
}
// Names of components the chart deploys; a summary says what a feature does, not which component does it.
const COMPONENTS = ['Keycloak', 'Scorpio', 'APISIX', 'OPA', 'TMForum', 'Vault', 'EDC', 'Rainbow', 'IdentityHub', 'MongoDB', 'PostgreSQL']
const PRESETS: Record<string, Record<string, FeatureState>> = {
  consumer: { [ISSUER.id]: PRESET_ON },
  provider: { [ISSUER.id]: PRESET_ON, [BROKER.id]: PRESET_ON },
  'consumer-provider': { [ISSUER.id]: PRESET_ON, [BROKER.id]: PRESET_ON },
}

/** The store on S5 after `role` was picked, with `features` laid over its preset. */
function onFeatures(role?: string, features: Record<string, FeatureState> = {}): AppState {
  return {
    ...initialState,
    entered: true,
    stage: StageId.Features,
    visited: [StageId.Target, StageId.Role, StageId.Features],
    answers: { infrastructure: {}, values: {}, target: PINNED, role, features: { ...(role ? PRESETS[role] : {}), ...features } },
    profileModel: DSC_MODEL,
  }
}

const probe: { state: AppState } = { state: initialState }

function Probe() {
  const { state } = useStore()
  useEffect(() => {
    probe.state = state
  }, [state])
  return null
}

/** S5 plus buttons that leave it while the store lives on and that apply the Provider preset. */
function Harness() {
  const { state, dispatch } = useStore()
  const [shown, setShown] = useState(true)
  const pickProvider = () =>
    dispatch({ type: 'roleApplied', profile: { ...toProfile(state), role: 'provider', features: PRESETS.provider }, chartSwitch: null, change: null })
  return (
    <>
      {shown && <Features />}
      <button type="button" onClick={() => setShown(false)}>
        leave
      </button>
      <button type="button" onClick={pickProvider}>
        pick provider
      </button>
      <Probe />
    </>
  )
}

/** POST /api/features recording every body; toggles answer only once released, in order, when `deferred`. */
function serverFeatures({ deferred = false, refuse = false } = {}) {
  const bodies: FeaturesBody[] = []
  const held: (() => void)[] = []
  const features = (body: FeaturesBody): FeaturesResult | number | Promise<FeaturesResult> => {
    bodies.push(body)
    if (!body.toggle) return recordToggle(body)
    if (refuse) return HTTP_UNPROCESSABLE
    if (!deferred) return recordToggle(body)
    return new Promise((resolve) => held.push(() => resolve(recordToggle(body))))
  }
  const toggles = () => bodies.filter((body) => body.toggle)
  const release = () => held.shift()?.()
  return { features, toggles, release }
}

/** POST /api/features under an external Keycloak: the issuer and the wallets it requires excluded, as the server
 *  closes the mode's `excludes` over `requires` (ADR 0030). */
function excludingIssuer(body: FeaturesBody): FeaturesResult {
  const result = recordToggle(body)
  const wallets: FeatureChoice = { id: WALLETS.id, offer: 'available', preset: false, enabled: true, source: 'user', deliberate: true, needs: [] }
  const excluded = new Set([ISSUER.id, WALLETS.id])
  const choices = [...result.choices, wallets].map((c) =>
    excluded.has(c.id) ? { ...c, offer: 'not-offered' as const, enabled: false, deliberate: false, excludedBy: KEYCLOAK } : c,
  )
  return { ...result, choices }
}

function renderFeatures(state: AppState, roles: RoleFakes = {}) {
  mockApi(undefined, MODEL, undefined, {}, {}, roles)
  return render(
    <StoreProvider initial={state}>
      <Harness />
    </StoreProvider>,
  )
}

const box = (title: string) => screen.getByRole('checkbox', { name: title })
const findBox = (title: string) => screen.findByRole('checkbox', { name: title })
const rowOf = (title: string) => box(title).closest('div') as HTMLElement
const titlesIn = (section: string) => Array.from(screen.getByRole('group', { name: section }).querySelectorAll('strong'), (el) => el.textContent)
const headings = () => screen.getAllByRole('heading', { level: 3 }).map((h) => h.textContent)
const withIssuer = (patch: Partial<Feature>) => () => ({ ...ROLES, features: ROLES.features.map((f) => (f.id === ISSUER.id ? { ...f, ...patch } : f)) })

describe('Features', () => {
  it.each<[string, readonly FeatureGroup[], string[]]>([
    ['in bundle order', ROLES.groups, ['identity', 'data', 'observability']],
    ['in the order the catalogue lists', [...ROLES.groups].reverse(), ['observability', 'data', 'identity']],
  ])('groups the role chart features by capability %s, none disabled, the other chart left out', async (_name, groups, shown) => {
    renderFeatures(onFeatures('consumer'), { roles: () => ({ ...ROLES, groups: [...groups] }) })
    await findBox(ISSUER.title)
    expect(headings()).toEqual(shown.map(groupTitle))
    expect(titlesIn(groupTitle('identity'))).toEqual([ISSUER.title])
    expect(titlesIn(groupTitle('data'))).toEqual([BROKER.title])
    expect(titlesIn(groupTitle('observability'))).toEqual([TRACING.title])
    expect(screen.getAllByRole('checkbox').every((el) => !(el as HTMLInputElement).disabled)).toBe(true)
    expect(screen.queryByRole('checkbox', { name: REGISTRY.title })).not.toBeInTheDocument()
    expect(box(ISSUER.title)).toBeChecked()
    expect(box(TRACING.title)).not.toBeChecked()
  })

  it.each([
    ['required', 'consumer-provider', ISSUER.title, 'required for Consumer + Provider'],
    ['recommended', 'provider', ISSUER.title, 'recommended for Provider'],
    ['available', 'consumer', TRACING.title, 'optional for Consumer'],
    ['not-offered', 'consumer', BROKER.title, 'not offered for Consumer'],
  ])('badges a %s feature', async (_offer, role, title, badge) => {
    renderFeatures(onFeatures(role))
    expect(await findBox(title)).toHaveAccessibleDescription(expect.stringContaining(badge))
  })

  it('badges the features for the new role after a role change', async () => {
    renderFeatures(onFeatures('consumer'))
    expect(await findBox(BROKER.title)).toHaveAccessibleDescription(expect.stringContaining('not offered for Consumer'))
    await userEvent.click(screen.getByRole('button', { name: 'pick provider' }))
    await waitFor(() => expect(box(BROKER.title)).toHaveAccessibleDescription(expect.stringContaining('recommended for Provider')))
    expect(box(TRACING.title)).toHaveAccessibleDescription(expect.stringContaining('optional for Provider'))
  })

  it.each([
    ['by its title once Stage 4 is loaded', [POSTGRES], 'not offered for Consumer · needs PostgreSQL'],
    ['by its id before', undefined, 'not offered for Consumer · needs postgres'],
  ])('names the dependency a feature needs %s', async (_name, dependencies, badge) => {
    renderFeatures({ ...onFeatures('consumer'), dependencies })
    await findBox(BROKER.title)
    expect(rowOf(BROKER.title)).toHaveTextContent(badge)
    expect(rowOf(TRACING.title)).not.toHaveTextContent('needs')
  })

  it.each([
    ['hides', 0, false],
    ['shows', 4, true],
  ])('%s the open-questions marker and its legend for %i questions', async (_name, questions, shown) => {
    renderFeatures(onFeatures('consumer'), { roles: withIssuer({ questions }) })
    await findBox(ISSUER.title)
    expect(within(rowOf(ISSUER.title)).queryByText(questionsMarker(questions)) !== null).toBe(shown)
    expect(screen.queryByText(QUESTIONS_LEGEND) !== null).toBe(shown)
  })

  it.each([
    { id: ISSUER.id, feature: ISSUER, items: ['keycloak', 'keycloak.enabled: true', 'keycloak.enabled: false'], writesOff: true },
    { id: BROKER.id, feature: BROKER, items: ['scorpio', 'scorpio.enabled: true', 'scorpio.enabled: false'], writesOff: true },
    { id: TRACING.id, feature: TRACING, items: ['tracing', 'tracing.enabled: true'], writesOff: false },
  ])('keeps the values keys of $id closed until asked', async ({ feature, items, writesOff }) => {
    renderFeatures(onFeatures('consumer'))
    await findBox(feature.title)
    const button = within(rowOf(feature.title)).getByRole('button', { name: `${KEYS_TOGGLE} of ${feature.title}` })
    expect(button).toHaveAttribute('aria-expanded', 'false')
    expect(within(rowOf(feature.title)).queryByRole('list')).not.toBeInTheDocument()
    await userEvent.click(button)
    expect(button).toHaveAttribute('aria-expanded', 'true')
    const listed = within(rowOf(feature.title)).getAllByRole('listitem').map((li) => li.textContent)
    expect(listed).toEqual(items)
    expect(within(rowOf(feature.title)).queryByText(WRITES_OFF_HEADING) !== null).toBe(writesOff)
  })

  it('shows no values keys for a feature that owns and writes none', async () => {
    renderFeatures(onFeatures('consumer'), { roles: withIssuer({ keys: [], renders: [] }) })
    await findBox(ISSUER.title)
    expect(within(rowOf(ISSUER.title)).queryByRole('button')).not.toBeInTheDocument()
  })

  it.each([
    ['an available feature on', 'consumer', TRACING.title, 1, 2],
    ['a not-offered feature on', 'consumer', BROKER.title, 1, 2],
    ['an available feature on next to two recommended', 'provider', TRACING.title, 2, 3],
  ])('counts the features on after turning %s', async (_name, role, title, before, after) => {
    renderFeatures(onFeatures(role), { features: serverFeatures().features })
    await findBox(title)
    const total = 3
    expect(screen.getByRole('status')).toHaveTextContent(counterText(before, total))
    await userEvent.click(box(title))
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent(counterText(after, total)))
  })

  it.each(['consumer', 'provider', 'custom'])('shows %s summaries that name no component', async (role) => {
    const { container } = renderFeatures(onFeatures(role))
    await findBox(ISSUER.title)
    const summaries = Array.from(container.querySelectorAll('[id$="-summary"]'), (el) => el.textContent ?? '')
    expect(summaries).toHaveLength(3)
    for (const name of COMPONENTS) expect(summaries.filter((text) => text.includes(name))).toEqual([])
  })

  it('points to step 2 while no role is picked', async () => {
    const fetchMock = mockApi()
    render(
      <StoreProvider initial={onFeatures()}>
        <Features />
        <Probe />
      </StoreProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: NO_ROLE_LINK }))
    expect(probe.state.stage).toBe(StageId.Role)
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it.each([
    ['without a role, read-only', undefined, true],
    ['with a role, as toggles instead', 'consumer', false],
  ])('shows the loaded file answers %s', async (_name, role, listed) => {
    renderFeatures({ ...onFeatures(role), loaded: REPORT })
    if (role) await findBox(ISSUER.title)
    expect(screen.queryByText(NO_ROLE_ANSWERS_HINT) !== null).toBe(listed)
    expect(screen.queryByText(/identity\.did\.enabled/) !== null).toBe(listed)
    expect(screen.queryByText(READ_ONLY_HINT)).not.toBeInTheDocument()
  })

  it.each<[string, string, Record<string, FeatureState>, string, string | undefined]>([
    ['a user turned off recommended', 'provider', { [ISSUER.id]: { enabled: false, source: 'user' } }, ISSUER.title, 'recommended on for Provider — you turned it off'],
    ['a file turned on available', 'provider', { [TRACING.id]: { enabled: true, source: 'loaded' } }, TRACING.title, 'off by default for Provider — your values file turns it on'],
    ['a file turned off recommended', 'provider', { [BROKER.id]: { enabled: false, source: 'loaded' } }, BROKER.title, 'recommended on for Provider — your values file turns it off'],
    ['a user turned on not-offered', 'consumer', { [BROKER.id]: { enabled: true, source: 'user' } }, BROKER.title, 'not recommended for Consumer — you turned it on'],
    ['a user choice equal to the preset', 'provider', { [ISSUER.id]: { enabled: true, source: 'user' } }, ISSUER.title, undefined],
  ])('marks %s', async (_name, role, features, title, marker) => {
    renderFeatures(onFeatures(role, features))
    await findBox(title)
    if (marker) {
      expect(box(title)).toHaveAccessibleDescription(expect.stringContaining(marker))
    } else {
      expect(rowOf(title).querySelector('.deliberate')).toBeNull()
    }
  })

  it('switches a not-offered feature on without asking and marks it', async () => {
    const server = serverFeatures()
    renderFeatures(onFeatures('consumer'), { features: server.features })
    await userEvent.click(await findBox(BROKER.title))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await waitFor(() => expect(box(BROKER.title)).toBeChecked())
    expect(server.toggles().map((body) => body.toggle)).toEqual([{ feature: BROKER.id, enabled: true }])
    expect(rowOf(BROKER.title)).toHaveTextContent('not recommended for Consumer — you turned it on')
    expect(probe.state.answers.features[BROKER.id]).toEqual({ enabled: true, source: 'user' })
  })

  it('sends a second toggle only after the first answered, built on its result', async () => {
    const server = serverFeatures({ deferred: true })
    renderFeatures(onFeatures('consumer'), { features: server.features })
    await userEvent.click(await findBox(TRACING.title))
    await userEvent.click(box(BROKER.title))
    expect(screen.getByRole('group', { name: 'Features' })).toHaveAttribute('aria-busy', 'true')
    expect(server.toggles()).toHaveLength(1)
    server.release()
    await waitFor(() => expect(server.toggles()).toHaveLength(2))
    expect(server.toggles()[1]?.profile.features?.[TRACING.id]).toEqual({ enabled: true, source: 'user' })
    server.release()
    await waitFor(() => expect(box(BROKER.title)).toBeChecked())
    expect(box(TRACING.title)).toBeChecked()
    expect(screen.getByRole('group', { name: 'Features' })).toHaveAttribute('aria-busy', 'false')
    expect(probe.state.answers.features).toMatchObject({ [TRACING.id]: { enabled: true }, [BROKER.id]: { enabled: true } })
  })

  it('drops a response that arrives after the stage was left', async () => {
    const server = serverFeatures({ deferred: true })
    renderFeatures(onFeatures('consumer'), { features: server.features })
    await userEvent.click(await findBox(TRACING.title))
    await userEvent.click(box(BROKER.title))
    const before = probe.state.answers.features
    await userEvent.click(screen.getByRole('button', { name: 'leave' }))
    server.release()
    await new Promise((done) => setTimeout(done))
    expect(probe.state.answers.features).toBe(before)
    expect(server.toggles()).toHaveLength(1)
  })

  it('shows a refused toggle next to its row and keeps the state', async () => {
    renderFeatures(onFeatures('consumer'), { features: serverFeatures({ refuse: true }).features })
    await userEvent.click(await findBox(TRACING.title))
    expect(await within(rowOf(TRACING.title)).findByRole('alert')).toHaveTextContent(refusedRole(HTTP_UNPROCESSABLE))
    expect(box(TRACING.title)).not.toBeChecked()
    expect(probe.state.answers.features[TRACING.id]).toBeUndefined()
  })

  it.each([
    ['its consequence', ISSUER.title, ISSUER.consequence],
    ['its summary when it names no consequence', BROKER.title, BROKER.summary],
  ])('asks before turning off a recommended feature, with %s and the role guide', async (_name, title, text) => {
    renderFeatures(onFeatures('provider'))
    await userEvent.click(await findBox(title))
    const dialog = screen.getByRole('dialog', { name: `Turn off ${title}?` })
    expect(dialog).toHaveAccessibleDescription(expect.stringContaining(text))
    expect(within(dialog).getByRole('link', { name: 'What the Provider role needs ↗' })).toHaveAttribute('href', repositoryDocUrl('roles#provider'))
    expect(within(dialog).getByRole('button', { name: KEEP_ON })).toHaveFocus()
  })

  it.each([
    ['the cancel button', () => userEvent.click(screen.getByRole('button', { name: KEEP_ON }))],
    ['Escape', () => userEvent.keyboard('{Escape}')],
  ])('keeps the feature on after %s', async (_name, cancel) => {
    const server = serverFeatures()
    renderFeatures(onFeatures('provider'), { features: server.features })
    await userEvent.click(await findBox(ISSUER.title))
    await cancel()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(box(ISSUER.title)).toBeChecked()
    expect(server.toggles()).toHaveLength(0)
  })

  it('asks before turning off a required feature and marks the choice', async () => {
    const server = serverFeatures()
    renderFeatures(onFeatures('consumer-provider'), { features: server.features })
    await userEvent.click(await findBox(ISSUER.title))
    expect(screen.getByRole('dialog', { name: `Turn off ${ISSUER.title}?` })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: TURN_OFF }))
    await waitFor(() => expect(box(ISSUER.title)).not.toBeChecked())
    expect(rowOf(ISSUER.title)).toHaveTextContent('required for Consumer + Provider — you turned it off')
  })

  it('turns the feature off on confirm and marks the choice', async () => {
    const server = serverFeatures()
    renderFeatures(onFeatures('provider'), { features: server.features })
    await userEvent.click(await findBox(ISSUER.title))
    await userEvent.click(screen.getByRole('button', { name: TURN_OFF }))
    await waitFor(() => expect(box(ISSUER.title)).not.toBeChecked())
    expect(server.toggles().map((body) => body.toggle)).toEqual([{ feature: ISSUER.id, enabled: false }])
    expect(rowOf(ISSUER.title)).toHaveTextContent('recommended on for Provider — you turned it off')
    expect(probe.state.answers.features[ISSUER.id]).toEqual({ enabled: false, source: 'user' })
  })

  it.each([ISSUER, WALLETS])('shows $id as not offered with its toggle disabled while the existing Keycloak excludes it', async (feature) => {
    renderFeatures(onFeatures('consumer'), { roles: () => ({ ...ROLES, features: [...ROLES.features, WALLETS] }), features: excludingIssuer })
    const toggle = await findBox(feature.title)
    expect(titlesIn(groupTitle(feature.group))).toContain(feature.title)
    expect(toggle).toHaveAccessibleDescription(expect.stringContaining('not offered for Consumer'))
    expect(toggle).toBeDisabled()
    expect(toggle).not.toBeChecked()
    expect(within(rowOf(feature.title)).getByText(excludedText(KEYCLOAK), { exact: false })).toBeInTheDocument()
    expect(box(TRACING.title)).toBeEnabled()
    await userEvent.click(within(rowOf(feature.title)).getByRole('button', { name: EXCLUDED_LINK }))
    expect(probe.state.stage).toBe(StageId.Infrastructure)
  })

})
