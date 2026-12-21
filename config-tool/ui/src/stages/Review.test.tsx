import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { EditorView } from '@codemirror/view'
import { describe, expect, it } from 'vitest'
import { QUERY_REREAD, RootSource, VersionSource, type LoadReport } from '../api/load'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { Environment, TargetType, type Target } from '../state/answers'
import type { FeatureState } from '../api/profile'
import { NO_STAGE, PinKind, SECRET_CREATOR_JOB, type Pin, type RenderResult, type RequiredSecret } from '../api/render'
import { featureFieldId, fieldElementId, type FieldId } from '../state/openQuestions'
import { initialState, type AppliedRoleChange, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { catalogueFeature, CERT_MANAGER, DOMAIN_WARNING, FOUNDATIONS, labelOf, lateLoad, mockApi, recordToggle, refusedRole, REPORT, refusedUpload, renderWithFindings } from '../test/api'
import { repositoryDocUrl } from '../links'
import { FINDINGS_HEADING, FINDINGS_HINT, READ_MORE, stageName } from './findingsText'
import { DELIBERATE_HEADING } from './DeliberateChoices'
import { EDITOR_LABEL } from './expertText'
import { FEATURES_HEADING } from './Features'
import { FOUNDATIONS_HEADING } from './Foundations'
import { LEAF_PIN_HINT, PINNED_LABEL, PINS_HEADING, PINS_HINT, RESET_PIN_LABEL, SOURCES_LABEL, stageLabelText, wouldDerive } from './pinsText'
import { ROOT_LABEL, WHOLE_FILE } from './Review'
import { CHART_CREATES, CHART_CREATES_HINT, SECRETS_SECTION, USER_CREATES } from './secretsText'
import { ROLE_CHANGES_HEADING, roleChanged, summaryToggleLabel, TURNS_OFF } from './roleChangeText'

const HTTP_UNPROCESSABLE = 422
const TARGET_HEADING = 'Where is this going?'
/** A picked role, so only the Target questions are open. */
const PICKED = 'provider'
const FILE = new File(['dsc:\n  did:\n    enabled: true\n'], 'wrapped.yaml')
/** A report of values another chart wraps under `dsc:`. */
const WRAPPED: LoadReport = { ...REPORT, source: FILE.name, root: 'dsc', rootCandidates: ['dsc', ''] }

/** A Target with every question answered. */
const ANSWERED: Target = {
  ...initialState.answers.target,
  type: TargetType.File,
  namespace: 'provider',
  releaseName: 'provider',
  chartVersion: '10.16.0',
  environment: Environment.Production,
}

/** Stage 4 answered: cert-manager from the cluster, its one question given. */
const CHOSEN = { certManager: { mode: 'cluster', answers: { issuer: 'letsencrypt' } } }

function renderReview(loaded?: LoadReport, loadedFile?: File, more: Partial<AppState> = {}) {
  return render(
    <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, visited: [StageId.Review], loaded, loadedFile, ...more }}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
}

const ISSUER = catalogueFeature('identity.issuer')
const BROKER = catalogueFeature('data.scorpio')
const TRACING = catalogueFeature('obs.tracing')
/** Consumer with its recommended issuer turned off and the not-offered broker turned on. */
const OVERRULED: Record<string, FeatureState> = {
  [ISSUER.id]: { enabled: false, source: 'user' },
  [BROKER.id]: { enabled: true, source: 'loaded' },
  [TRACING.id]: { enabled: false, source: 'user' },
}
const deliberateList = () => within(screen.getByRole('heading', { level: 3, name: /^Deliberate choices/ }).closest('.panel') as HTMLElement)
const deliberatePanelAlert = async () => {
  await screen.findByRole('heading', { level: 3, name: DELIBERATE_HEADING })
  return deliberateList().getByRole('alert')
}
const featureRequests = (fetchMock: ReturnType<typeof mockApi>) =>
  fetchMock.mock.calls.filter(([input]) => new URL(String(input), 'http://x').pathname === '/api/features')

const openList = () => within(screen.getByRole('heading', { level: 3, name: /^Open questions/ }).closest('.panel') as HTMLElement)

describe('Review', () => {
  it.each<[string, LoadReport | undefined]>([
    ['the placeholder', undefined],
    ['the load report', REPORT],
  ])('lists the open questions above %s, marking the marked ones', (_name, loaded) => {
    renderReview(loaded, undefined, { answers: { infrastructure: {}, values: {}, role: PICKED, features: {}, target: { ...ANSWERED, namespace: '' } }, open: ['target.environment', 'target.namespace'] })
    expect(screen.getByRole('heading', { level: 3, name: 'Open questions (2)' })).toBeInTheDocument()
    expect(openList().getAllByRole('listitem').map((li) => li.textContent)).toEqual(['NamespaceTargetmarkedgo ↗', 'EnvironmentTargetmarkedgo ↗'])
  })

  it('says when no question is open', () => {
    renderReview(undefined, undefined, { answers: { infrastructure: CHOSEN, values: {}, role: PICKED, features: {}, target: ANSWERED } })
    expect(screen.getByRole('heading', { level: 3, name: 'Open questions (0)' })).toBeInTheDocument()
    expect(openList().getByText('None: every question is answered.')).toBeInTheDocument()
    expect(screen.getByLabelText('Validation')).toHaveTextContent('○ 0 open questions')
  })

  it('counts an unchosen Stage 4 mode without Stage 4 ever being visited', async () => {
    renderReview(undefined, undefined, { answers: { infrastructure: {}, values: {}, role: PICKED, features: {}, target: ANSWERED } })
    expect(await screen.findByRole('heading', { level: 3, name: 'Open questions (1)' })).toBeInTheDocument()
    expect(openList().getAllByRole('listitem').map((li) => li.textContent)).toEqual([`${CERT_MANAGER.title}Infrastructurego ↗`])
    expect(screen.getByLabelText('Validation')).toHaveTextContent('○ 1 open questions')
  })

  it('lists an unpicked role with the count the footer shows', () => {
    renderReview(undefined, undefined, { answers: { infrastructure: {}, values: {}, features: {}, target: ANSWERED } })
    expect(screen.getByRole('heading', { level: 3, name: 'Open questions (1)' })).toBeInTheDocument()
    expect(openList().getAllByRole('listitem').map((li) => li.textContent)).toEqual(['RoleRolego ↗'])
    expect(screen.getByLabelText('Validation')).toHaveTextContent('○ 1 open questions')
  })

  it('lands on Role with the role group focused', async () => {
    mockApi()
    renderReview(undefined, undefined, { answers: { infrastructure: {}, values: {}, features: {}, target: ANSWERED } })
    await userEvent.click(screen.getByRole('button', { name: 'Go to Role' }))
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('What does this organization do in the data space?')
    await waitFor(() => expect(screen.getAllByRole('radio')[0]).toHaveFocus())
  })

  it.each<[string, Partial<Target>, FieldId[], string, string]>([
    ['an unanswered text field', { namespace: '' }, [], 'Namespace', 'Namespace'],
    ['a marked select', {}, ['target.chartVersion'], 'Chart version', 'Version'],
    ['an unanswered radio group', { environment: '' }, [], 'Environment', 'Development'],
  ])('lands on Target with %s focused', async (_name, change, open, label, input) => {
    renderReview(undefined, undefined, { answers: { infrastructure: {}, values: {}, role: PICKED, features: {}, target: { ...ANSWERED, ...change } }, open })
    await userEvent.click(screen.getByRole('button', { name: `Go to ${label}` }))
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Where is this going?')
    expect(screen.getByLabelText(new RegExp(`^${input}`))).toHaveFocus()
  })

  it('names only Epic 7 as still to come without a loaded file', () => {
    renderReview()
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(/^Review$/)
    expect(screen.getByText(/Epic 7/)).toBeInTheDocument()
    expect(screen.queryByText(/Epic 6/)).not.toBeInTheDocument()
  })

  it('heads the report with what was understood and carried over', () => {
    renderReview(REPORT)
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Opened provider.yaml: understood 2, carried over untouched 3')
    expect(screen.getByText(/Chart data-space-connector 10.16.0/)).toHaveTextContent('from the file’s dsc-config header')
  })

  it('says why the latest bundle was used', () => {
    renderReview({ ...REPORT, chartVersionFrom: VersionSource.Latest, chartVersionNote: 'the file has no dsc-config header' })
    expect(screen.getByText(/Chart data-space-connector/)).toHaveTextContent('latest bundle, because the file has no dsc-config header')
  })

  it('shows the counts per class', () => {
    renderReview(REPORT)
    const counts = within(screen.getByLabelText('Counts'))
    expect(counts.getAllByRole('definition').map((dd) => dd.textContent)).toEqual(['1', '1', '2', '1'])
  })

  it('groups unknown entries by top-level key and lists skipped pairs with their reason', () => {
    renderReview(REPORT)
    expect(screen.getByText('keycloak').closest('summary')).toHaveTextContent('keycloak (1)')
    expect(screen.getByText('marketplace').closest('summary')).toHaveTextContent('marketplace (1)')
    const skipped = screen.getByText(/Keys Helm ignores or cannot address/).closest('details')
    expect(skipped).not.toHaveAttribute('open')
    expect(skipped).toHaveTextContent('shadowed by line 31')
    expect(skipped).toHaveTextContent('30')
  })

  it('lists derived answers by stage and the marker answers not derived', () => {
    renderReview(REPORT)
    expect(screen.getByRole('heading', { level: 4, name: /Features/ })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 4, name: /Foundations/ })).toBeInTheDocument()
    expect(screen.getByText(/the profile has to supply them: did.value/)).toBeInTheDocument()
  })

  it('jumps to the stage of a derived answer', async () => {
    renderReview(REPORT)
    await userEvent.click(within(screen.getByRole('heading', { level: 4, name: /Foundations/ })).getByRole('button', { name: /go/ }))
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Foundations — asked once, used everywhere')
    expect(screen.getByText('domain.base')).toBeInTheDocument()
  })

  it('says the values were read from the whole file, with nothing to pick', () => {
    renderReview(REPORT, FILE)
    expect(screen.getByText(/Read from/)).toHaveTextContent(`Read from ${WHOLE_FILE} (detected)`)
    expect(screen.queryByLabelText(ROOT_LABEL)).not.toBeInTheDocument()
  })

  it('re-reads the same file under another root', async () => {
    const fetchMock = mockApi(undefined, undefined, (name, root) => ({ ...WRAPPED, source: name, root: root ?? 'dsc', rootFrom: RootSource.Requested }))
    renderReview(WRAPPED, FILE)
    const picker = screen.getByLabelText(ROOT_LABEL)
    expect(picker).toHaveValue('dsc')
    expect(screen.getByText(/Read from/)).toHaveTextContent('Read from dsc (detected)')
    await userEvent.selectOptions(picker, WHOLE_FILE)
    expect(await screen.findByText(/Read from/)).toHaveTextContent(`Read from ${WHOLE_FILE} (as chosen)`)
    // The re-read seeds the derived answers, so a render may follow the load.
    const [input, init] = fetchMock.mock.calls.filter(([input]) => String(input).includes('/api/load')).at(-1) ?? []
    expect(init?.body).toBe(FILE)
    // Not a new configuration: the server keeps the file's evidence of tool-written elements.
    expect(new URL(String(input), 'http://localhost').searchParams.has(QUERY_REREAD)).toBe(true)
  })

  it('applies a re-read that answers after the user left Review, without pulling them back', async () => {
    const late = lateLoad()
    const fetchMock = mockApi(undefined, undefined, late.load)
    renderReview(WRAPPED, FILE)
    await userEvent.selectOptions(screen.getByLabelText(ROOT_LABEL), WHOLE_FILE)
    const nav = within(screen.getByRole('navigation', { name: 'Stages' }))
    await userEvent.click(nav.getByRole('button', { name: /Foundations/ }))
    const init = fetchMock.mock.calls.find(([input]) => String(input).includes('/api/load'))?.[1]
    expect(init?.signal?.aborted).toBeFalsy()
    late.resolve({ ...WRAPPED, root: '', rootFrom: RootSource.Requested })
    await act(() => Promise.resolve())
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Foundations — asked once, used everywhere')
    await userEvent.click(nav.getByRole('button', { name: /Review/ }))
    expect(screen.getByText(/Read from/)).toHaveTextContent(`Read from ${WHOLE_FILE} (as chosen)`)
  })

  it('keeps the picker disabled while a re-read started before leaving Review is in flight', async () => {
    const late = lateLoad()
    mockApi(undefined, undefined, late.load)
    renderReview(WRAPPED, FILE)
    await userEvent.selectOptions(screen.getByLabelText(ROOT_LABEL), WHOLE_FILE)
    const nav = within(screen.getByRole('navigation', { name: 'Stages' }))
    await userEvent.click(nav.getByRole('button', { name: /Foundations/ }))
    await userEvent.click(nav.getByRole('button', { name: /Review/ }))
    expect(screen.getByLabelText(ROOT_LABEL)).toBeDisabled()
    late.resolve({ ...WRAPPED, root: '', rootFrom: RootSource.Requested })
    await act(() => Promise.resolve())
    expect(screen.getByLabelText(ROOT_LABEL)).toBeEnabled()
  })

  it('keeps the report and shows why a re-read was refused', async () => {
    mockApi(undefined, undefined, () => HTTP_UNPROCESSABLE)
    renderReview(WRAPPED, FILE)
    await userEvent.selectOptions(screen.getByLabelText(ROOT_LABEL), WHOLE_FILE)
    expect(await screen.findByRole('alert')).toHaveTextContent(refusedUpload(FILE.name, HTTP_UNPROCESSABLE))
    expect(screen.getByLabelText(ROOT_LABEL)).toHaveValue('dsc')
  })

  it.each<[string, LoadReport | undefined]>([
    ['the placeholder', undefined],
    ['the load report', REPORT],
  ])('lists the deliberate choices with the Stage 5 marker above %s', async (_name, loaded) => {
    renderReview(loaded, undefined, { answers: { infrastructure: {}, values: {}, role: 'consumer', features: OVERRULED, target: ANSWERED } })
    expect(await screen.findByRole('heading', { level: 3, name: `${DELIBERATE_HEADING} (2)` })).toBeInTheDocument()
    expect(deliberateList().getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      `${ISSUER.title}recommended on for Consumer — you turned it offgo ↗`,
      `${BROKER.title}not recommended for Consumer — your values file turns it ongo ↗`,
    ])
  })

  it.each<[string, LoadReport | undefined]>([
    ['the placeholder', undefined],
    ['the load report', REPORT],
  ])('lists the role changes of this session on %s', async (_name, loaded) => {
    const roleChanges: AppliedRoleChange[] = [
      { change: { fromRole: 'consumer', toRole: 'provider', enabled: [BROKER.id], disabled: [], kept: [], resolved: [] }, chartSwitch: null },
      { change: { fromRole: 'provider', toRole: 'gone-role', enabled: [], disabled: [BROKER.id], kept: [], resolved: [] }, chartSwitch: null },
    ]
    renderReview(loaded, undefined, { answers: { infrastructure: {}, values: {}, role: 'gone-role', features: {}, target: ANSWERED }, roleChanges })
    const panel = within((await screen.findByRole('heading', { level: 3, name: ROLE_CHANGES_HEADING })).closest('.panel') as HTMLElement)
    expect(await panel.findByText(roleChanged('Consumer', 'Provider'))).toBeInTheDocument()
    expect(panel.getByText(roleChanged('Provider', 'gone-role'))).toBeInTheDocument()
    await userEvent.click(panel.getByRole('button', { name: summaryToggleLabel('Provider', 'gone-role') }))
    expect(within(panel.getByRole('list', { name: TURNS_OFF })).getByRole('listitem')).toHaveTextContent(BROKER.title)
    expect(panel.getAllByRole('button', { expanded: true })).toHaveLength(1)
  })

  it('leaves the role changes out while there is none', async () => {
    renderReview(undefined, undefined, { answers: { infrastructure: {}, values: {}, role: PICKED, features: {}, target: ANSWERED } })
    await act(async () => {})
    expect(screen.queryByRole('heading', { level: 3, name: ROLE_CHANGES_HEADING })).toBeNull()
  })

  it('jumps to Features from a deliberate choice', async () => {
    renderReview(undefined, undefined, { answers: { infrastructure: {}, values: {}, role: 'consumer', features: OVERRULED, target: ANSWERED } })
    await userEvent.click(await screen.findByRole('button', { name: `Go to ${ISSUER.title}` }))
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(FEATURES_HEADING)
  })

  it.each<[string, Record<string, FeatureState>]>([
    ['the preset', {}],
    ['a user choice equal to the preset', { [ISSUER.id]: { enabled: true, source: 'user' } }],
  ])('leaves the section out with %s only', async (_name, features) => {
    const fetchMock = mockApi()
    renderReview(undefined, undefined, { answers: { infrastructure: {}, values: {}, role: 'consumer', features, target: ANSWERED } })
    await waitFor(() => expect(featureRequests(fetchMock)).toHaveLength(1))
    await act(async () => {})
    expect(screen.queryByRole('heading', { name: new RegExp(DELIBERATE_HEADING) })).not.toBeInTheDocument()
  })

  it('shows a refused features request and lists the choices once a re-read answers', async () => {
    let refuse = true
    const reread: LoadReport = { ...WRAPPED, root: '', rootFrom: RootSource.Requested, sha256: 'b'.repeat(64) }
    mockApi(undefined, undefined, () => reread, undefined, undefined, {
      features: (body) => (refuse ? HTTP_UNPROCESSABLE : recordToggle(body)),
    })
    renderReview(WRAPPED, FILE, { answers: { infrastructure: {}, values: {}, role: 'consumer', features: OVERRULED, target: ANSWERED } })
    expect(await deliberatePanelAlert()).toHaveTextContent(refusedRole(HTTP_UNPROCESSABLE))
    refuse = false
    await userEvent.selectOptions(screen.getByLabelText(ROOT_LABEL), WHOLE_FILE)
    expect(await screen.findByRole('heading', { level: 3, name: `${DELIBERATE_HEADING} (2)` })).toBeInTheDocument()
    expect(deliberateList().queryByRole('alert')).not.toBeInTheDocument()
  })

  it('asks nothing about features while no role is picked', async () => {
    const fetchMock = mockApi()
    renderReview(undefined, undefined, { answers: { infrastructure: {}, values: {}, features: OVERRULED, target: ANSWERED } })
    await act(async () => {})
    expect(featureRequests(fetchMock)).toHaveLength(0)
    expect(screen.queryByRole('heading', { name: new RegExp(DELIBERATE_HEADING) })).not.toBeInTheDocument()
  })

  describe('set by hand', () => {
    const BASE = 'acme.org'
    const HAND_HOST = 'sso.acme.com'
    const FROM_DOMAIN = `${SOURCES_LABEL} Base domain`
    const pinsList = () => within(screen.getByRole('heading', { level: 3, name: PINS_HEADING }).closest('.panel') as HTMLElement)
    const withValues = (values: Record<string, string>): Partial<AppState> => ({
      answers: { infrastructure: {}, values, role: PICKED, features: {}, target: ANSWERED },
      foundations: FOUNDATIONS.foundations,
    })

    it.each<[string, Record<string, string>, string]>([
      ['names the value it would derive to', { 'domain.base': BASE, 'host.keycloak': HAND_HOST }, `Keycloak host${HAND_HOST}${PINNED_LABEL}${wouldDerive(`keycloak.${BASE}`)}${FROM_DOMAIN}go ↗${RESET_PIN_LABEL}`],
      ['leaves the note out when nothing would derive', { 'host.keycloak': HAND_HOST }, `Keycloak host${HAND_HOST}${PINNED_LABEL}${FROM_DOMAIN}go ↗${RESET_PIN_LABEL}`],
      ['leaves the note out when the derived value is the same', { 'domain.base': BASE, 'host.keycloak': `keycloak.${BASE}` }, `Keycloak hostkeycloak.${BASE}${PINNED_LABEL}${FROM_DOMAIN}go ↗${RESET_PIN_LABEL}`],
    ])('lists a hand-set answer and %s', async (_name, values, row) => {
      mockApi()
      renderReview(undefined, undefined, withValues(values))
      expect(await screen.findByRole('heading', { level: 3, name: PINS_HEADING })).toBeInTheDocument()
      expect(pinsList().getByText(PINS_HINT)).toBeInTheDocument()
      expect(pinsList().getAllByRole('listitem').map((li) => li.textContent)).toEqual([row])
    })

    const SERVER_DOMAIN = 'identity.statuslist.serverDomain'
    const STATUS_HOST = 'status.acme.org'
    const STATUS_SOURCE = { id: 'host.statusList', label: 'Status list host', stage: StageId.Foundations }
    const OVERRIDDEN: Pin = {
      kind: PinKind.Answer,
      id: SERVER_DOMAIN,
      value: 'status.other.org',
      inherited: STATUS_HOST,
      sources: [STATUS_SOURCE],
      foundation: SERVER_DOMAIN,
      label: 'Status list server domain',
      stage: StageId.Configuration,
    }
    const TWO_SOURCES: Pin = { ...OVERRIDDEN, sources: [labelOf('domain.base'), STATUS_SOURCE] }
    const LEAF: Pin = { kind: PinKind.Leaf, path: 'did.port', value: '3001', inherited: '3000', sources: [], foundation: '', label: '', stage: NO_STAGE }
    // A hand-edited feature switch: neither its foundation nor its source is an id the bundle labels.
    const FEATURE_LEAF: Pin = {
      kind: PinKind.Leaf,
      path: 'keycloak.enabled',
      value: false,
      inherited: true,
      sources: [{ id: 'identity.issuer', label: '', stage: NO_STAGE }],
      foundation: 'feature.identity.issuer',
      label: '',
      stage: NO_STAGE,
    }
    const PROFILE_PIN: Pin = {
      kind: PinKind.Answer,
      id: 'resources.profile',
      value: 'small',
      inherited: 'production',
      sources: [{ id: 'target.environment', label: 'Environment', stage: StageId.Target }],
      foundation: 'resources.profile',
      label: 'Resource profile',
      stage: StageId.Foundations,
    }
    const pinsRender = (pins: Pin[]) => (): RenderResult => ({ tree: { leaves: [] }, diff: { groups: [] }, derived: { rederived: [], pinned: [] }, pins, findings: [], secrets: [] })
    const renderPins = (pins: Pin[]) => {
      mockApi(undefined, undefined, undefined, {}, {}, {}, { render: pinsRender(pins) })
      renderReview(undefined, undefined, withValues({ 'domain.base': BASE }))
    }
    const sourceLinks = (row: HTMLElement) => within(row).queryAllByRole('button').filter((b) => !b.hasAttribute('aria-label'))

    it('lists an overridden inherited field with its stage, pinned value and source', async () => {
      renderPins([OVERRIDDEN])
      const row = (await screen.findByText(stageLabelText(6, OVERRIDDEN.label))).closest('li') as HTMLElement
      expect(row).toHaveTextContent('status.other.org')
      expect(row).toHaveTextContent(wouldDerive(STATUS_HOST))
      expect(sourceLinks(row).map((b) => b.textContent)).toEqual([STATUS_SOURCE.label])
    })

    it.each<[string, Pin, number]>([
      ['a link per source', TWO_SOURCES, 2],
      ['no source link for a leaf without sources', LEAF, 0],
    ])('shows %s', async (_name, pin, links) => {
      renderPins([pin])
      await screen.findByRole('heading', { level: 3, name: PINS_HEADING })
      expect(sourceLinks(pinsList().getByRole('listitem'))).toHaveLength(links)
    })

    it.each<[string, Pin, boolean]>([
      ['an answer pin offers a reset', OVERRIDDEN, true],
      ['a leaf pin shows the reload hint instead', LEAF, false],
    ])('%s', async (_name, pin, resettable) => {
      renderPins([pin])
      await screen.findByRole('heading', { level: 3, name: PINS_HEADING })
      const row = pinsList().getByRole('listitem')
      expect(within(row).queryByRole('button', { name: new RegExp(`^${RESET_PIN_LABEL}`) }) !== null).toBe(resettable)
      expect(within(row).queryByText(LEAF_PIN_HINT) !== null).toBe(!resettable)
      if (pin.kind === PinKind.Leaf) expect(row).toHaveTextContent(pin.path as string)
    })

    it('names an unlabelled leaf pin by its id, without a stage or a link', async () => {
      renderPins([FEATURE_LEAF])
      await screen.findByRole('heading', { level: 3, name: PINS_HEADING })
      const row = pinsList().getByRole('listitem')
      expect(row).toHaveTextContent(FEATURE_LEAF.foundation)
      expect(row).toHaveTextContent(`${SOURCES_LABEL} identity.issuer`)
      expect(row).not.toHaveTextContent('Stage')
      expect(within(row).queryAllByRole('button')).toHaveLength(0)
    })

    it('links an answered resource profile to the Stage 1 environment field', async () => {
      renderPins([PROFILE_PIN])
      await screen.findByRole('heading', { level: 3, name: PINS_HEADING })
      await userEvent.click(within(pinsList().getByRole('listitem')).getByRole('button', { name: stageLabelText(1, 'Environment') }))
      expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(TARGET_HEADING)
    })

    it("removes the answer with an answer pin's reset", async () => {
      mockApi()
      renderReview(undefined, undefined, withValues({ 'domain.base': BASE, 'host.keycloak': HAND_HOST }))
      await screen.findByRole('heading', { level: 3, name: PINS_HEADING })
      await userEvent.click(pinsList().getByRole('button', { name: `${RESET_PIN_LABEL} Keycloak host` }))
      await waitFor(() => expect(screen.queryByRole('heading', { name: PINS_HEADING })).not.toBeInTheDocument())
    })

    it('links a row to its field on Foundations', async () => {
      mockApi()
      renderReview(REPORT, undefined, withValues({ 'domain.base': BASE, 'host.keycloak': HAND_HOST }))
      await screen.findByRole('heading', { level: 3, name: PINS_HEADING })
      await userEvent.click(pinsList().getByRole('button', { name: 'Go to Keycloak host' }))
      expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(FOUNDATIONS_HEADING)
    })

    it('leaves the section out when every answer is derived or has no default', async () => {
      const fetchMock = mockApi()
      renderReview(undefined, undefined, withValues({ 'domain.base': BASE, 'org.displayName': 'ACME' }))
      await waitFor(() => expect(fetchMock.mock.calls.some(([input]) => String(input).endsWith('/api/render'))).toBe(true))
      await act(async () => {})
      expect(screen.queryByRole('heading', { name: PINS_HEADING })).not.toBeInTheDocument()
    })

    it('shows a refused render', async () => {
      mockApi(undefined, undefined, undefined, {}, {}, {}, { render: () => HTTP_UNPROCESSABLE })
      renderReview(undefined, undefined, withValues({ 'host.keycloak': HAND_HOST }))
      expect(await screen.findByRole('alert')).toHaveTextContent(String(HTTP_UNPROCESSABLE))
    })
  })

  describe('findings', () => {
    const findingsPanel = () => within(screen.getByRole('heading', { level: 3, name: FINDINGS_HEADING }).closest('.panel') as HTMLElement)
    const withDomain: Partial<AppState> = {
      answers: { infrastructure: {}, values: { 'domain.base': 'acme.org' }, role: PICKED, features: {}, target: ANSWERED },
      foundations: FOUNDATIONS.foundations,
    }

    it.each<[string, Partial<AppState> | undefined]>([
      ['without a loaded file', undefined],
      ['with a loaded file', { loaded: REPORT }],
    ])('lists a finding with its stage, field and doc %s', async (_name, more) => {
      mockApi(undefined, undefined, undefined, {}, {}, {}, { render: renderWithFindings([DOMAIN_WARNING]) })
      renderReview(more?.loaded, undefined, withDomain)
      await screen.findByRole('heading', { level: 3, name: FINDINGS_HEADING })
      expect(findingsPanel().getByText(FINDINGS_HINT)).toBeInTheDocument()
      expect(findingsPanel().getByRole('listitem')).toHaveTextContent(
        `Warning${stageName(StageId.Foundations)}Base domain${DOMAIN_WARNING.message}${READ_MORE}go ↗`,
      )
      expect(findingsPanel().getByRole('link', { name: READ_MORE })).toHaveAttribute('href', repositoryDocUrl(DOMAIN_WARNING.doc))
      expect(stageName(StageId.Foundations)).toBe('Stage 3 · Foundations')
    })

    it('links a finding to its field on Foundations', async () => {
      mockApi(undefined, undefined, undefined, {}, {}, {}, { render: renderWithFindings([DOMAIN_WARNING]) })
      renderReview(undefined, undefined, withDomain)
      await screen.findByRole('heading', { level: 3, name: FINDINGS_HEADING })
      await userEvent.click(findingsPanel().getByRole('button', { name: 'Go to Base domain' }))
      expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(FOUNDATIONS_HEADING)
    })

    it('links a finding with a related field to both fields', async () => {
      const collision = { ...DOMAIN_WARNING, rule: 'host-collision', severity: 'error' as const, field: 'answers.host.keycloak', related: 'answers.domain.base' }
      mockApi(undefined, undefined, undefined, {}, {}, {}, { render: renderWithFindings([collision]) })
      renderReview(undefined, undefined, withDomain)
      await screen.findByRole('heading', { level: 3, name: FINDINGS_HEADING })
      const links = findingsPanel().getAllByRole('button', { name: /^Go to / })
      expect(links.map((b) => b.getAttribute('aria-label'))).toEqual(['Go to Keycloak host', 'Go to Base domain'])
      await userEvent.click(links[0] as HTMLElement)
      expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(FOUNDATIONS_HEADING)
      await waitFor(() => expect(screen.getByLabelText('Keycloak host')).toHaveFocus())
    })

    const STORE_PATH = 'keycloak.signingKey.storePath'
    const STORE_PATH_LINE = 3
    const KEYSTORE_TEXT = 'keycloak:\n  signingKey:\n    storePath: /tmp/ks\n'
    const keystore = {
      ...DOMAIN_WARNING, rule: 'keycloak-keystore-path', severity: 'error' as const, stage: StageId.Review, field: `overrides.${STORE_PATH}`,
      consequence: 'Keycloak cannot read the signing key.', path: STORE_PATH, pathLine: STORE_PATH_LINE,
    }
    const needs = { ...DOMAIN_WARNING, rule: 'needs', stage: StageId.Features, field: featureFieldId(TRACING.id), consequence: 'No traces leave the cluster.' }

    it.each<[string, typeof keystore | typeof needs, string, () => void]>([
      [
        'a chart-key rule to its line in Expert',
        keystore,
        `Open ${STORE_PATH} in Expert`,
        () => {
          const view = EditorView.findFromDOM(screen.getByRole('textbox', { name: EDITOR_LABEL }))
          expect(view?.hasFocus).toBe(true)
          expect(view && view.state.doc.lineAt(view.state.selection.main.head).number).toBe(STORE_PATH_LINE)
        },
      ],
      ['a feature finding to its toggle on Features, named by its title', needs, `Go to ${TRACING.title}`, () => {
        expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(FEATURES_HEADING)
        expect(document.getElementById(fieldElementId(needs.field))).toHaveFocus()
      }],
    ])('takes %s, leading with its consequence', async (_name, finding, link, landed) => {
      mockApi(undefined, undefined, undefined, {}, {}, {}, {
        render: renderWithFindings([finding]),
        expert: () => ({ text: KEYSTORE_TEXT, sha256: 'd'.repeat(64), owned: [], findings: [] }),
      })
      renderReview(undefined, undefined, withDomain)
      await screen.findByRole('heading', { level: 3, name: FINDINGS_HEADING })
      const item = findingsPanel().getByRole('listitem')
      expect(item.querySelector('strong')?.textContent).toBe(finding.consequence)
      expect(within(item).getByRole('link', { name: READ_MORE })).toHaveAttribute('href', repositoryDocUrl(finding.doc))
      await userEvent.click(within(item).getByRole('button', { name: link }))
      await waitFor(landed)
    })

    it('leaves the section out without a finding', async () => {
      const fetchMock = mockApi()
      renderReview(undefined, undefined, withDomain)
      await waitFor(() => expect(fetchMock.mock.calls.some(([input]) => String(input).endsWith('/api/render'))).toBe(true))
      await act(async () => {})
      expect(screen.queryByRole('heading', { name: FINDINGS_HEADING })).not.toBeInTheDocument()
    })
  })

  describe('secrets', () => {
    const secretsPanel = () => within(screen.getByRole('heading', { level: 3, name: SECRETS_SECTION }).closest('.panel') as HTMLElement)
    const env: RequiredSecret = { namespace: 'trust-anchor', name: 'consent-manager-env', keys: ['DB_USER'], purpose: 'Database credentials', createdBy: SECRET_CREATOR_JOB, rotation: 'never' }
    const signing: RequiredSecret = { namespace: 'trust-anchor', name: 'consent-manager-signing-keys', keys: ['signing-key.jwk'], purpose: 'Signing key' }
    const withDomain: Partial<AppState> = {
      answers: { infrastructure: {}, values: { 'domain.base': 'acme.org' }, role: PICKED, features: {}, target: ANSWERED },
      foundations: FOUNDATIONS.foundations,
    }
    const withSecrets = (secrets: RequiredSecret[]) => (): RenderResult => ({ tree: { leaves: [] }, diff: { groups: [] }, derived: { rederived: [], pinned: [] }, pins: [], findings: [], secrets })

    it('badges a chart-created Secret apart from one the user creates', async () => {
      mockApi(undefined, undefined, undefined, {}, {}, {}, { render: withSecrets([env, signing]) })
      renderReview(undefined, undefined, withDomain)
      await screen.findByRole('heading', { level: 3, name: SECRETS_SECTION })
      const [chart, user] = secretsPanel().getAllByRole('listitem') as [HTMLElement, HTMLElement]
      expect(chart).toHaveTextContent('Secret trust-anchor/consent-manager-env, key DB_USER: Database credentials ' + CHART_CREATES)
      expect(within(chart).getByText(CHART_CREATES)).toHaveAttribute('title', CHART_CREATES_HINT)
      expect(user).toHaveTextContent(USER_CREATES)
      expect(within(user).queryByText(CHART_CREATES)).not.toBeInTheDocument()
    })

    it('leaves the section out without a Secret', async () => {
      const fetchMock = mockApi()
      renderReview(undefined, undefined, withDomain)
      await waitFor(() => expect(fetchMock.mock.calls.some(([input]) => String(input).endsWith('/api/render'))).toBe(true))
      await act(async () => {})
      expect(screen.queryByRole('heading', { name: SECRETS_SECTION })).not.toBeInTheDocument()
    })
  })
})
