import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useEffect, useState } from 'react'
import { describe, expect, it } from 'vitest'
import type { FeatureChoice, FeatureNeed, FeaturesResult } from '../api/features'
import type { Feature, FeatureChange } from '../api/roles'
import type { FeatureState, Profile } from '../api/profile'
import { repositoryDocUrl } from '../links'
import { Environment, TargetType, type Target } from '../state/answers'
import { useStore } from '../state/context'
import { initialState, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { toProfile } from '../api/profile'
import type { FeatureGroup } from '../api/roles'
import { catalogueFeature, FEATURE_DEFAULTS, featureChoices, MODEL, mockApi, POSTGRES, recordToggle, refusedRole, REPORT, ROLES, type FeaturesBody, type RoleFakes } from '../test/api'
import { READ_ONLY_HINT } from './DerivedAnswers'
import { CANCEL, COUNTER_ID, EXCLUDED_LINK, Features, KEEP_ON, KEYS_TOGGLE, NO_ROLE_ANSWERS_HINT, NO_ROLE_LINK, TURN_OFF, WRITES_OFF_HEADING } from './Features'
import {
  conflictText,
  counterText,
  dependantsText,
  excludedText,
  groupTitle,
  keptText,
  onBecauseText,
  overrideText,
  QUESTIONS_LEGEND,
  questionsMarker,
  turnOffAllLabel,
  turnOffTitle,
  turnOnLabel,
  turnOnTitle,
  unmetNeedText,
} from './featuresText'

const HTTP_UNPROCESSABLE = 422
const DSC_MODEL = { chart: 'data-space-connector', version: '10.16.0', revision: 3 }
const ISSUER = catalogueFeature('identity.issuer')
const BROKER = catalogueFeature('data.scorpio')
const TRACING = catalogueFeature('obs.tracing')
const REGISTRY = catalogueFeature('ta.registry')
const WALLETS: Feature = { ...FEATURE_DEFAULTS, id: 'identity.wallets', title: 'Wallet clients', summary: 'Lissi and EUDI.', group: 'identity' }
const KEYCLOAK = 'keycloak'
// Features of the real catalogue's requires chains, and a conflicting pair no 10.16.0 feature declares.
const contracts = (id: string, title: string, group: FeatureGroup = 'contracts'): Feature => ({ ...FEATURE_DEFAULTS, id, title, summary: `${title}.`, group })
const TMFORUM = contracts('contract.tmforum', 'TMForum contract APIs')
const MANAGEMENT = contracts('contract.management', 'Contract management')
const CENTRAL = contracts('market.central', 'Publish to the central marketplace', 'marketplace')
const LOCAL = contracts('market.local', 'Local marketplace', 'marketplace')
const RAINBOW = contracts('interop.rainbow', 'Rainbow DSP', 'interop')
const EDC = contracts('interop.edc', 'EDC DSP', 'interop')
const RESOLVED = [TMFORUM, MANAGEMENT, CENTRAL, LOCAL, RAINBOW, EDC]
const REQUIRES: Record<string, string[]> = { [MANAGEMENT.id]: [TMFORUM.id], [CENTRAL.id]: [TMFORUM.id], [LOCAL.id]: [TMFORUM.id] }
const USER_ON: FeatureState = { enabled: true, source: 'user' }
const MONGO = 'mongo'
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
  // check.Unmet reports the same cause as an `excluded` need, which the row must not repeat.
  const need: FeatureNeed = { dependency: KEYCLOAK, mode: 'external', met: false, reason: 'excluded' }
  const choices = [...result.choices, wallets].map((c) =>
    excluded.has(c.id) ? { ...c, offer: 'not-offered' as const, enabled: false, deliberate: false, excludedBy: KEYCLOAK, needs: [need] } : c,
  )
  return { ...result, choices }
}

/** The choices of ROLES plus RESOLVED, with `requiredBy` from REQUIRES and `needs` laid over by feature id. */
function resolvedChoices(profile: Profile, needs: Record<string, FeatureNeed[]> = {}): FeatureChoice[] {
  const features = profile.features ?? {}
  const extra = RESOLVED.map((f): FeatureChoice => {
    const state = features[f.id] ?? { enabled: false, source: 'preset' as const }
    const requiredBy = Object.keys(REQUIRES).filter((id) => features[id]?.enabled && REQUIRES[id]?.includes(f.id))
    return { id: f.id, offer: 'not-offered', preset: false, ...state, deliberate: state.enabled && state.source !== 'preset', needs: [], ...(requiredBy.length > 0 && { requiredBy }) }
  })
  return [...featureChoices(profile), ...extra].map((c) => (needs[c.id] ? { ...c, needs: needs[c.id] ?? [] } : c))
}

/** POST /api/features resolving a toggle of `feature` into `changes`: while `consent` is unconfirmed the request profile
 *  comes back unchanged, otherwise the changes are recorded as source dependency. */
function resolving(feature: string, changes: FeatureChange[], consent: FeatureChange[] = [], needs: Record<string, FeatureNeed[]> = {}) {
  const bodies: FeaturesBody[] = []
  const features = (body: FeaturesBody): FeaturesResult => {
    bodies.push(body)
    const toggle = body.toggle
    if (toggle?.feature !== feature) {
      const result = recordToggle(body)
      return { ...result, choices: resolvedChoices(result.profile, needs) }
    }
    if (consent.length > 0 && !toggle.confirm) {
      return { profile: body.profile, choices: resolvedChoices(body.profile, needs), resolution: { changes, consent, needsConsent: true } }
    }
    const dependency = Object.fromEntries(changes.map((c) => [c.feature, { enabled: c.on, source: 'dependency' as const }]))
    const profile = { ...body.profile, features: { ...body.profile.features, [toggle.feature]: { enabled: toggle.enabled, source: 'user' as const }, ...dependency } }
    return { profile, choices: resolvedChoices(profile, needs), resolution: { changes, consent, needsConsent: false } }
  }
  const toggles = () => bodies.filter((body) => body.toggle).map((body) => body.toggle)
  return { features, toggles }
}

const withResolved = () => ({ ...ROLES, features: [...ROLES.features, ...RESOLVED] })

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
const counter = () => document.getElementById(COUNTER_ID)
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
    expect(counter()).toHaveTextContent(counterText(before, total))
    await userEvent.click(box(title))
    await waitFor(() => expect(counter()).toHaveTextContent(counterText(after, total)))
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
    const dialog = await screen.findByRole('dialog', { name: `Turn off ${title}?` })
    expect(dialog).toHaveAccessibleDescription(expect.stringContaining(text))
    expect(within(dialog).getByRole('link', { name: 'What the Provider role needs ↗' })).toHaveAttribute('href', repositoryDocUrl('roles#provider'))
    expect(within(dialog).getByRole('button', { name: KEEP_ON })).toHaveFocus()
  })

  it.each([
    ['the cancel button', () => userEvent.click(screen.getByRole('button', { name: KEEP_ON }))],
    ['Escape', () => userEvent.keyboard('{Escape}')],
  ])('keeps the feature on after %s, sending only the preview', async (_name, cancel) => {
    const server = serverFeatures()
    renderFeatures(onFeatures('provider'), { features: server.features })
    await userEvent.click(await findBox(ISSUER.title))
    await screen.findByRole('dialog')
    const before = probe.state.answers.features
    await cancel()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(box(ISSUER.title)).toBeChecked()
    expect(server.toggles().map((body) => body.toggle)).toEqual([{ feature: ISSUER.id, enabled: false }])
    expect(probe.state.answers.features).toBe(before)
  })

  it('asks before turning off a required feature and marks the choice', async () => {
    const server = serverFeatures()
    renderFeatures(onFeatures('consumer-provider'), { features: server.features })
    await userEvent.click(await findBox(ISSUER.title))
    expect(await screen.findByRole('dialog', { name: `Turn off ${ISSUER.title}?` })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: TURN_OFF }))
    await waitFor(() => expect(box(ISSUER.title)).not.toBeChecked())
    expect(rowOf(ISSUER.title)).toHaveTextContent('required for Consumer + Provider — you turned it off')
  })

  it('turns the feature off on confirm and marks the choice', async () => {
    const server = serverFeatures()
    renderFeatures(onFeatures('provider'), { features: server.features })
    await userEvent.click(await findBox(ISSUER.title))
    await userEvent.click(await screen.findByRole('button', { name: TURN_OFF }))
    await waitFor(() => expect(box(ISSUER.title)).not.toBeChecked())
    expect(server.toggles().map((body) => body.toggle)).toEqual([
      { feature: ISSUER.id, enabled: false },
      { feature: ISSUER.id, enabled: false, confirm: true },
    ])
    expect(rowOf(ISSUER.title)).toHaveTextContent('recommended on for Provider — you turned it off')
    expect(probe.state.answers.features[ISSUER.id]).toEqual({ enabled: false, source: 'user' })
  })

  it('drops a toggle queued behind a preview that opens a dialog', async () => {
    const dependant: FeatureChange = { feature: MANAGEMENT.id, on: false, because: TMFORUM.id, relation: 'requiredBy' }
    const inner = resolving(TMFORUM.id, [dependant], [dependant])
    const held: (() => void)[] = []
    const features = (body: FeaturesBody) =>
      body.toggle ? new Promise<FeaturesResult>((resolve) => held.push(() => resolve(inner.features(body)))) : inner.features(body)
    renderFeatures(onFeatures('provider', { [TMFORUM.id]: USER_ON, [MANAGEMENT.id]: USER_ON }), { roles: withResolved, features })
    await userEvent.click(await findBox(TMFORUM.title))
    await userEvent.click(box(CENTRAL.title))
    const before = probe.state.answers.features
    held.shift()?.()
    await screen.findByRole('dialog', { name: turnOffTitle(TMFORUM.title) })
    await new Promise((done) => setTimeout(done))
    expect(inner.toggles()).toEqual([{ feature: TMFORUM.id, enabled: false }])
    expect(held).toHaveLength(0)
    expect(probe.state.answers.features).toBe(before)
    expect(box(CENTRAL.title)).not.toBeChecked()

    await userEvent.click(screen.getByRole('button', { name: turnOffAllLabel(2) }))
    await waitFor(() => expect(held).toHaveLength(1))
    held.shift()?.()
    await waitFor(() => expect(box(TMFORUM.title)).not.toBeChecked())
    expect(inner.toggles()).toEqual([
      { feature: TMFORUM.id, enabled: false },
      { feature: TMFORUM.id, enabled: false, confirm: true },
    ])
    expect(probe.state.answers.features[CENTRAL.id]).toBeUndefined()
  })

  it.each([ISSUER, WALLETS])('shows $id as not offered with its toggle disabled while the existing Keycloak excludes it', async (feature) => {
    renderFeatures(onFeatures('consumer'), { roles: () => ({ ...ROLES, features: [...ROLES.features, WALLETS] }), features: excludingIssuer })
    const toggle = await findBox(feature.title)
    expect(titlesIn(groupTitle(feature.group))).toContain(feature.title)
    expect(toggle).toHaveAccessibleDescription(expect.stringContaining('not offered for Consumer'))
    expect(toggle).toBeDisabled()
    expect(toggle).not.toBeChecked()
    expect(within(rowOf(feature.title)).getByText(excludedText(KEYCLOAK), { exact: false })).toBeInTheDocument()
    expect(document.getElementById(`feature-${feature.id}-needs-${KEYCLOAK}`)).toBeNull()
    expect(box(TRACING.title)).toBeEnabled()
    await userEvent.click(within(rowOf(feature.title)).getByRole('button', { name: EXCLUDED_LINK }))
    expect(probe.state.stage).toBe(StageId.Infrastructure)
  })


  it('explains the features a toggle turned on and why each stays on', async () => {
    const server = resolving(LOCAL.id, [{ feature: TMFORUM.id, on: true, because: LOCAL.id, relation: 'requires' }])
    renderFeatures(onFeatures('consumer'), { roles: withResolved, features: server.features })
    await findBox(LOCAL.title)
    const region = within(rowOf(LOCAL.title)).getByRole('status')
    expect(region).toBeEmptyDOMElement()
    await userEvent.click(box(LOCAL.title))
    await waitFor(() => expect(region).toHaveTextContent(`${LOCAL.title} needs ${TMFORUM.title} — turned on.`))
    expect(within(rowOf(LOCAL.title)).getByRole('status')).toBe(region)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(box(TMFORUM.title)).toBeChecked()
    expect(box(TMFORUM.title)).toHaveAccessibleDescription(expect.stringContaining(onBecauseText([LOCAL.title])))
    expect(probe.state.answers.features[TMFORUM.id]).toEqual({ enabled: true, source: 'dependency' })
  })

  const DEPENDANTS: FeatureChange[] = [
    { feature: MANAGEMENT.id, on: false, because: TMFORUM.id, relation: 'requiredBy' },
    { feature: CENTRAL.id, on: false, because: TMFORUM.id, relation: 'requiredBy' },
  ]
  const ALL_CONTRACTS = { [TMFORUM.id]: USER_ON, [MANAGEMENT.id]: USER_ON, [CENTRAL.id]: USER_ON }

  it('lists the dependants before turning a feature off and traps focus in the dialog', async () => {
    renderFeatures(onFeatures('consumer', ALL_CONTRACTS), { roles: withResolved, features: resolving(TMFORUM.id, DEPENDANTS, DEPENDANTS).features })
    await userEvent.click(await findBox(TMFORUM.title))
    const dialog = await screen.findByRole('dialog', { name: turnOffTitle(TMFORUM.title) })
    expect(dialog).toHaveAccessibleDescription(expect.stringContaining(dependantsText([MANAGEMENT.title, CENTRAL.title])))
    expect(dialog).toHaveAccessibleDescription(expect.stringContaining(keptText(DEPENDANTS.length)))
    const cancel = within(dialog).getByRole('button', { name: CANCEL })
    expect(cancel).toHaveFocus()
    await userEvent.tab()
    expect(within(dialog).getByRole('button', { name: turnOffAllLabel(DEPENDANTS.length + 1) })).toHaveFocus()
    await userEvent.tab()
    expect(cancel).toHaveFocus()
  })

  it.each([
    ['cancel keeps everything and sends only the preview', CANCEL, false],
    ['confirm re-sends the toggle with consent', turnOffAllLabel(DEPENDANTS.length + 1), true],
  ])('turning off a required feature: %s', async (_name, answer, confirmed) => {
    const server = resolving(TMFORUM.id, DEPENDANTS, DEPENDANTS)
    renderFeatures(onFeatures('consumer', ALL_CONTRACTS), { roles: withResolved, features: server.features })
    await userEvent.click(await findBox(TMFORUM.title))
    await screen.findByRole('dialog')
    const before = probe.state.answers.features
    await userEvent.click(screen.getByRole('button', { name: answer }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    const preview = { feature: TMFORUM.id, enabled: false }
    if (!confirmed) {
      await new Promise((done) => setTimeout(done))
      expect(server.toggles()).toEqual([preview])
      expect(probe.state.answers.features).toBe(before)
      for (const f of [TMFORUM, MANAGEMENT, CENTRAL]) expect(box(f.title)).toBeChecked()
      return
    }
    await waitFor(() => expect(box(TMFORUM.title)).not.toBeChecked())
    expect(server.toggles()).toEqual([preview, { ...preview, confirm: true }])
    expect(box(MANAGEMENT.title)).not.toBeChecked()
    expect(box(CENTRAL.title)).not.toBeChecked()
    expect(within(rowOf(TMFORUM.title)).getByRole('status')).toHaveTextContent(`${MANAGEMENT.title} and ${CENTRAL.title} need ${TMFORUM.title} — both turned off.`)
  })

  it('merges the cost of turning off a recommended feature with its dependants into one dialog', async () => {
    const dependant: FeatureChange = { feature: TMFORUM.id, on: false, because: ISSUER.id, relation: 'requiredBy' }
    renderFeatures(onFeatures('provider', { [TMFORUM.id]: USER_ON }), { roles: withResolved, features: resolving(ISSUER.id, [dependant], [dependant]).features })
    await userEvent.click(await findBox(ISSUER.title))
    const dialog = await screen.findByRole('dialog', { name: turnOffTitle(ISSUER.title) })
    expect(screen.getAllByRole('dialog')).toHaveLength(1)
    expect(dialog).toHaveAccessibleDescription(expect.stringMatching(new RegExp(`^${ISSUER.consequence}.*${dependantsText([TMFORUM.title])}`)))
    expect(within(dialog).getByRole('button', { name: KEEP_ON })).toHaveFocus()
    expect(within(dialog).getByRole('button', { name: turnOffAllLabel(2) })).toBeInTheDocument()
  })

  it.each<[string, Record<string, FeatureState>, Feature, FeatureChange[], string]>([
    [
      'a conflict',
      { [EDC.id]: USER_ON },
      RAINBOW,
      [{ feature: EDC.id, on: false, because: RAINBOW.id, relation: 'conflicts' }],
      conflictText(RAINBOW.title, [EDC.title]),
    ],
    [
      'an override of the values file',
      { [TMFORUM.id]: { enabled: false, source: 'loaded' } },
      MANAGEMENT,
      [{ feature: TMFORUM.id, on: true, because: MANAGEMENT.id, relation: 'requires' }],
      overrideText(TMFORUM.title, MANAGEMENT.title, MANAGEMENT.title),
    ],
  ])('asks before turning on a feature with %s; cancel keeps, confirm re-sends', async (_name, features, toggled, consent, text) => {
    const server = resolving(toggled.id, consent, consent)
    renderFeatures(onFeatures('consumer', features), { roles: withResolved, features: server.features })
    const preview = { feature: toggled.id, enabled: true }
    await userEvent.click(await findBox(toggled.title))
    const dialog = await screen.findByRole('dialog', { name: turnOnTitle(toggled.title) })
    expect(dialog).toHaveAccessibleDescription(text)
    const before = probe.state.answers.features
    await userEvent.click(within(dialog).getByRole('button', { name: CANCEL }))
    await new Promise((done) => setTimeout(done))
    expect(server.toggles()).toEqual([preview])
    expect(probe.state.answers.features).toBe(before)
    expect(box(toggled.title)).not.toBeChecked()

    await userEvent.click(box(toggled.title))
    await userEvent.click(await screen.findByRole('button', { name: turnOnLabel(toggled.title) }))
    await waitFor(() => expect(box(toggled.title)).toBeChecked())
    expect(server.toggles()).toEqual([preview, preview, { ...preview, confirm: true }])
    const changed = consent[0]
    if (changed) expect(probe.state.answers.features[changed.feature]).toEqual({ enabled: changed.on, source: 'dependency' })
  })

  it('shows an unmet infrastructure need with a link to Stage 4', async () => {
    const needs = { [LOCAL.id]: [{ dependency: MONGO, mode: '', met: false, reason: 'off' as const }] }
    renderFeatures(onFeatures('consumer', { [LOCAL.id]: USER_ON }), { roles: withResolved, features: resolving(LOCAL.id, [], [], needs).features })
    const toggle = await findBox(LOCAL.title)
    const text = unmetNeedText(MONGO, 'off')
    expect(toggle).toHaveAccessibleDescription(expect.stringContaining(text))
    expect(rowOf(TMFORUM.title)).not.toHaveTextContent(text)
    await userEvent.click(within(rowOf(LOCAL.title)).getByRole('button', { name: EXCLUDED_LINK }))
    expect(probe.state.stage).toBe(StageId.Infrastructure)
  })

})
