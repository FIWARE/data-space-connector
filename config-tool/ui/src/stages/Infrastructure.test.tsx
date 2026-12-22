import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useEffect } from 'react'
import { describe, expect, it } from 'vitest'
import type { Dependency, Mode } from '../api/infrastructure'
import type { Prerequisite } from '../api/prerequisites'
import { toProfile } from '../api/profile'
import type { Finding, RenderResult, Withheld } from '../api/render'
import { DetectAction, ProbeStatus, type ProbeResult, type ScanResult, type Suggestion } from '../api/scan'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { INFRA_SOURCE_DETECTED, TargetType, type AnswerValue, type FeatureState, type InfraChoice } from '../state/answers'
import { featureOff, MSG_EMAIL_RESERVED } from '../state/foundations'
import { dependencyHidden, excludedFeatures, omittedFoundations } from '../state/infrastructure'
import { fieldElementId, infraModeFieldId, openQuestions, type QuestionId } from '../state/openQuestions'
import { initialState, type Action, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { useStore } from '../state/context'
import { StoreProvider } from '../state/store'
import {
  CERT_MANAGER,
  clusterPrerequisites,
  emptyScan,
  FakeProgressSocket,
  FOUNDATIONS,
  KEYCLOAK,
  mockApi,
  MONGO,
  OTLP,
  POSTGRES,
  pushProgress,
  ROLES,
  VAULT,
  type PrerequisitesBody,
  NO_VALUES,
} from '../test/api'
import {
  couldNotReadText,
  DERIVED_BADGE,
  detectedBadge,
  DEVELOPMENT_BADGE,
  excludesText,
  FILE_ONLY_TEXT,
  NO_CONTEXT_TEXT,
  NO_RELEASE_TEXT,
  pendingKeyText,
  pendingIngressesText,
  PREREQUISITE_RUN,
  prerequisiteHeading,
  prerequisiteReasonText,
  PRODUCTION_LINK,
  READ_ONLY_LINE,
  reasonText,
  SCAN_AGAIN,
  secretKeysText,
  unreachableText,
  WARNING_LINK,
  WITHHELD_HEADING,
  writesListLabel,
  writesText,
} from './infrastructureText'

const NAMESPACE = 'dsc'
const DOMAIN = 'provider.org'
const TITLE = CERT_MANAGER.title
const BUNDLED = 'Install cert-manager with the connector'
const CLUSTER = 'Use the cert-manager already in the cluster'
const EXTERNAL = 'I provide a TLS Secret per host'
const ACME_FIELD = 'infrastructure.certManager.acmeEmail'
const PRODUCTION_DOC = 'doc/deployment-integration/roles/PREREQUISITES.md#production'

function onInfrastructure(
  values: Record<string, AnswerValue>,
  namespace: string,
  features: Record<string, FeatureState> = {},
  infrastructure: Record<string, InfraChoice> = {},
): AppState {
  return {
    ...initialState,
    entered: true,
    stage: StageId.Infrastructure,
    visited: [StageId.Target, StageId.Role, StageId.Foundations, StageId.Infrastructure],
    answers: {
      ...initialState.answers,
      role: 'provider',
      features,
      target: { ...initialState.answers.target, releaseName: 'provider', namespace },
      values,
      infrastructure,
    },
  }
}

/** A render that only reports `findings`; Stage 4 shows nothing of the tree. */
function findingsRender(findings: Finding[], withheld: Withheld[] = []) {
  return (): RenderResult => ({ tree: { leaves: [], withheld }, diff: { groups: [] }, derived: { rederived: [], pinned: [] }, pins: [], findings, secrets: [], ...NO_VALUES })
}

type PrerequisitesFake = (body: PrerequisitesBody) => Prerequisite[] | number

const probe: { state: AppState; dispatch: (action: Action) => void } = { state: initialState, dispatch: () => undefined }

function Probe() {
  const { state, dispatch } = useStore()
  useEffect(() => {
    probe.state = state
    probe.dispatch = dispatch
  }, [state, dispatch])
  return null
}

/** The features `ids` switched on by the user; every other feature is off. */
// An applied preset records every catalogue feature, so the ones not listed are recorded off rather than left to it.
function enabled(...ids: string[]): Record<string, FeatureState> {
  const off = ROLES.features.map((f): [string, FeatureState] => [f.id, { enabled: false, source: 'preset' }])
  return Object.fromEntries([...off, ...ids.map((id): [string, FeatureState] => [id, { enabled: true, source: 'user' }])])
}

function renderStage({
  dependencies = [CERT_MANAGER],
  findings = [],
  values = { 'domain.base': DOMAIN },
  namespace = NAMESPACE,
  features = enabled(),
  infrastructure = {},
  withheld = [],
  prerequisites,
}: {
  dependencies?: Dependency[]
  findings?: Finding[]
  values?: Record<string, AnswerValue>
  namespace?: string
  features?: Record<string, FeatureState>
  infrastructure?: Record<string, InfraChoice>
  withheld?: Withheld[]
  prerequisites?: PrerequisitesFake
} = {}) {
  mockApi(undefined, undefined, undefined, {}, {}, {}, { foundations: () => FOUNDATIONS, render: findingsRender(findings, withheld) }, {}, () => ({ dependencies }), undefined, prerequisites)
  render(
    <StoreProvider initial={onInfrastructure(values, namespace, features, infrastructure)}>
      <Chrome stages={STAGES} />
      <Probe />
    </StoreProvider>,
  )
}

function modeOf(id: string): Mode {
  const mode = CERT_MANAGER.modes.find((m) => m.id === id)
  if (!mode) throw new Error(`no mode ${id}`)
  return mode
}

const card = () => screen.findByRole('region', { name: TITLE })
const choose = async (mode: string) => userEvent.click(within(await card()).getByRole('radio', { name: mode }))
const textboxes = async () => within(await card()).queryAllByRole('textbox').map((t) => t.id)
const openCount = () => Number(/○ (\d+) open questions/.exec(screen.getByText(/open questions/).textContent ?? '')?.[1])

describe('Infrastructure', () => {
  it('offers the three modes as a radio group with none chosen and an Ask later on the mode', async () => {
    renderStage()
    const group = await card()
    const radios = within(group).getAllByRole('radio', { name: /cert-manager|TLS Secret/ })
    expect(radios.map((r) => r.getAttribute('value'))).toEqual(['bundled', 'cluster', 'external'])
    expect(radios.every((r) => !(r as HTMLInputElement).checked)).toBe(true)
    expect(within(group).getByRole('button', { name: `Ask ${TITLE} later` })).toHaveAttribute('aria-pressed', 'false')
    expect(within(group).queryByRole('textbox')).toBeNull()
  })

  it.each([
    [BUNDLED, []],
    [CLUSTER, ['infrastructure.certManager.issuer']],
    [EXTERNAL, ['infrastructure.certManager.secret.apisix', 'infrastructure.certManager.secret.keycloak']],
  ])('choosing "%s" reveals exactly its text fields', async (mode, fields) => {
    renderStage()
    await choose(mode)
    expect(await textboxes()).toEqual(fields.map((f) => fieldElementId(f as QuestionId)))
  })

  it('bundled warns with the install-once link, derives the namespace and asks ACME only for Let’s Encrypt', async () => {
    renderStage()
    await choose(BUNDLED)
    const group = await card()
    expect(within(group).getByRole('note')).toHaveTextContent('A cluster can only have one cert-manager.')
    expect(within(group).getByRole('link', { name: WARNING_LINK })).toHaveAttribute('href', expect.stringContaining('PREREQUISITES.md#installing-the-operators-once'))
    expect(within(group).getByRole('radio', { name: 'Self-signed CA' })).toBeChecked()
    expect(within(group).getByLabelText('Namespace')).toHaveTextContent(NAMESPACE)
    expect(within(group).getAllByText(DERIVED_BADGE)).not.toHaveLength(0)
    expect(within(group).queryByLabelText('ACME contact')).toBeNull()
    expect(within(group).queryByLabelText('Ingress class')).toBeNull()

    await userEvent.click(within(group).getByRole('radio', { name: "Let's Encrypt" }))
    expect(within(group).getByLabelText('ACME contact')).toHaveValue('')
    expect(within(group).getByLabelText('Ingress class')).toHaveValue('')
    expect(within(group).queryByLabelText('Namespace')).toBeNull()
  })

  it('external lists one Secret per ingress, defaulted from its host', async () => {
    renderStage()
    await choose(EXTERNAL)
    const group = await card()
    expect(within(group).getByLabelText('APISIX')).toHaveValue('apisix-provider-tls')
    expect(within(group).getByLabelText('Keycloak')).toHaveValue(`keycloak.${DOMAIN}-tls`)
  })

  it('does not count the read-only Namespace while the target namespace is empty; Target counts that', async () => {
    renderStage({ namespace: '' })
    await card()
    const unchosen = openCount()
    await choose(BUNDLED)
    expect(within(await card()).getByLabelText('Namespace')).toBeInTheDocument()
    expect(openCount()).toBe(unchosen - 1)
  })

  it('holds back the Secret rows of ingresses whose host is unknown, without counting them', async () => {
    renderStage({ values: {} })
    await card()
    const unchosen = openCount()
    await choose(EXTERNAL)
    const group = await card()
    expect(await textboxes()).toEqual([])
    expect(within(group).getByText(pendingIngressesText(['APISIX', 'Keycloak']))).toBeInTheDocument()
    // Choosing the mode answers it, and the held-back rows add nothing.
    expect(openCount()).toBe(unchosen - 1)
  })

  it('lists the chosen mode’s keys in the writes disclosure', async () => {
    renderStage()
    await choose(CLUSTER)
    const group = await card()
    const cluster = modeOf('cluster')
    expect(within(group).getByText(writesText(cluster.keys.length))).toBeInTheDocument()
    const list = within(group).getByRole('list', { name: writesListLabel(CLUSTER), hidden: true })
    expect(within(list).getAllByRole('listitem', { hidden: true }).map((li) => li.textContent)).toEqual(cluster.keys.map((k) => k.path))
  })

  it('hides the previous mode’s fields on a switch but keeps their values', async () => {
    renderStage()
    await choose(CLUSTER)
    await userEvent.type(within(await card()).getByLabelText('ClusterIssuer'), 'letsencrypt')
    await choose(EXTERNAL)
    expect(within(await card()).queryByLabelText('ClusterIssuer')).toBeNull()
    await choose(CLUSTER)
    expect(within(await card()).getByLabelText('ClusterIssuer')).toHaveValue('letsencrypt')
  })

  it('counts the unchosen mode and the active mode’s open questions, and Ask later marks an answered one', async () => {
    renderStage()
    await card()
    const unchosen = openCount()
    await choose(CLUSTER)
    // The mode is answered, its one question is not.
    expect(openCount()).toBe(unchosen)
    const group = await card()
    await userEvent.type(within(group).getByLabelText('ClusterIssuer'), 'letsencrypt')
    expect(openCount()).toBe(unchosen - 1)
    const ask = within(group).getByRole('button', { name: `Ask ${TITLE}: ClusterIssuer later` })
    await userEvent.click(ask)
    expect(ask).toHaveAttribute('aria-pressed', 'true')
    expect(openCount()).toBe(unchosen)
    // Another mode's questions never count.
    await choose(EXTERNAL)
    expect(openCount()).toBe(unchosen - 1)
  })

  it('shows a refused value and a finding on the field its Ask later marks', async () => {
    const message = 'Let’s Encrypt needs a contact address.'
    const finding: Finding = { rule: 'acme-email-for-prod-issuer', severity: 'error', layer: 'rules', stage: 'infrastructure', field: ACME_FIELD, message, consequence: '', doc: '' }
    renderStage({ findings: [finding] })
    await choose(BUNDLED)
    await userEvent.click(within(await card()).getByRole('radio', { name: "Let's Encrypt" }))
    const input = within(await card()).getByLabelText('ACME contact')
    await userEvent.type(input, 'admins@example.com')
    expect(input).toHaveAttribute('id', fieldElementId(ACME_FIELD))
    expect(input).toHaveAttribute('aria-invalid', 'true')
    await waitFor(() => expect(input).toHaveAccessibleDescription(expect.stringContaining(message)))
    expect(input).toHaveAccessibleDescription(expect.stringContaining(MSG_EMAIL_RESERVED))
    const row = input.closest('.row') as HTMLElement
    expect(within(row).getByRole('button', { name: `Ask ${TITLE}: ACME contact later` })).toBeInTheDocument()
  })

  it.each([
    [false, 0],
    [true, 1],
  ])('marks a development mode (%s) with the badge and the production link', async (development, shown) => {
    const modes = CERT_MANAGER.modes.map((m) => (m.id === 'bundled' ? { ...m, development, productionDoc: development ? PRODUCTION_DOC : '' } : m))
    const dependency: Dependency = { ...CERT_MANAGER, modes }
    renderStage({ dependencies: [dependency] })
    const group = await card()
    expect(within(group).queryAllByText(DEVELOPMENT_BADGE)).toHaveLength(shown)
    const links = within(group).queryAllByRole('link', { name: PRODUCTION_LINK })
    expect(links).toHaveLength(shown)
    links.forEach((l) => expect(l).toHaveAttribute('href', expect.stringContaining(PRODUCTION_DOC)))
  })

  describe('PostgreSQL and MongoDB', () => {
    const PG_EXTERNAL = 'Use an existing PostgreSQL server'
    const PG_MODES: [string, number][] = [
      ['Install the PostgreSQL operator with the connector', 0],
      ['Use the PostgreSQL operator already in the cluster', 1],
      [PG_EXTERNAL, 1],
    ]
    const SCORPIO_NOTE = /PostGIS extension in its database/
    const pgCard = () => screen.findByRole('region', { name: POSTGRES.title })
    const pgChoose = async (mode: string) => userEvent.click(within(await pgCard()).getByRole('radio', { name: mode }))
    const row = async (label: string) => within(await pgCard()).getByRole('group', { name: label })
    const postgisRadios = async () => within(await pgCard()).queryAllByRole('radio', { name: 'No, or not known' })
    const renderPostgres = (features: Record<string, FeatureState>) => renderStage({ dependencies: [POSTGRES], features })

    it('the layout switch changes the derived database of a row, except one that keeps its own', async () => {
      renderPostgres(enabled('identity.issuer', 'data.scorpio'))
      await pgChoose(PG_EXTERNAL)
      expect(within(await row('Keycloak')).getByLabelText('Database')).toHaveValue('keycloakdb')
      expect(within(await row('Keycloak')).queryByLabelText('Schema')).toBeNull()

      await userEvent.click(within(await pgCard()).getByRole('radio', { name: /One shared database/ }))
      await userEvent.type(within(await pgCard()).getByLabelText('Shared database'), 'dsc')
      const keycloak = await row('Keycloak')
      expect(within(keycloak).getByLabelText('Database')).toHaveValue('dsc')
      expect(within(keycloak).getByLabelText('Schema')).toHaveValue('keycloak')
      expect(within(await row('Scorpio')).getByLabelText('Database')).toHaveValue('ngb')
      expect(within(await row('Scorpio')).queryByLabelText('Schema')).toBeNull()
    })

    it.each([
      [true, 1],
      [false, 0],
    ])('shows the Scorpio row, its note and the PostGIS question only while data.scorpio is on (%s)', async (on, shown) => {
      renderPostgres(enabled('identity.issuer', ...(on ? ['data.scorpio'] : [])))
      await pgChoose(PG_EXTERNAL)
      const card = await pgCard()
      expect(within(card).queryAllByRole('group', { name: 'Scorpio' })).toHaveLength(shown)
      expect(within(card).queryAllByText(SCORPIO_NOTE)).toHaveLength(shown)
      expect(await postgisRadios()).toHaveLength(shown)
      expect(within(card).getByRole('group', { name: 'Keycloak' })).toBeInTheDocument()
    })

    it('shows the Scorpio row while data.scorpio is unrecorded and the role recommends it', async () => {
      // A profile of an older bundle revision leaves the feature unrecorded; the server then counts it on (effectiveState).
      renderPostgres(Object.fromEntries(Object.entries(enabled('identity.issuer')).filter(([id]) => id !== 'data.scorpio')))
      await pgChoose(PG_EXTERNAL)
      expect(within(await pgCard()).getByRole('group', { name: 'Scorpio' })).toBeInTheDocument()
    })

    it.each(PG_MODES)('"%s" asks %i PostGIS question while data.scorpio is on', async (mode, shown) => {
      renderPostgres(enabled('data.scorpio'))
      await pgChoose(mode)
      expect(await postgisRadios()).toHaveLength(shown)
    })

    it('does not count the hidden PostGIS question as open', async () => {
      renderPostgres(enabled())
      await pgCard()
      const unchosen = openCount()
      await pgChoose('Use the PostgreSQL operator already in the cluster')
      expect(openCount()).toBe(unchosen - 1)
    })

    it.each([
      [[], 0],
      [['market.local'], 1],
    ])('shows MongoDB only with the local marketplace (%j)', async (features, shown) => {
      renderStage({ dependencies: [POSTGRES, MONGO], features: enabled(...features) })
      await pgCard()
      expect(screen.queryAllByRole('region', { name: MONGO.title })).toHaveLength(shown)
    })

    it('a per-component override reaches the profile under the expanded answer id', async () => {
      renderPostgres(enabled('identity.issuer'))
      await pgChoose(PG_EXTERNAL)
      await userEvent.type(within(await pgCard()).getByLabelText('Server'), 'pg.provider.org')
      const host = within(await row('Keycloak')).getByLabelText('Host')
      expect(host).toHaveValue('pg.provider.org')
      await userEvent.clear(host)
      await userEvent.type(host, 'keycloak-db.provider.org')
      await waitFor(() => expect(toProfile(probe.state).infrastructure?.postgres?.answers?.['host.keycloak']).toBe('keycloak-db.provider.org'))
      expect(toProfile(probe.state).infrastructure?.postgres?.answers?.['host.scorpio']).toBeUndefined()
    })
  })

  describe('missing prerequisites', () => {
    const PG_BUNDLED = 'Install the PostgreSQL operator with the connector'
    const PG_CLUSTER = 'Use the PostgreSQL operator already in the cluster'
    const MONGO_CLUSTER = 'Use the MongoDB operator already in the cluster'
    const pgCard = () => screen.findByRole('region', { name: POSTGRES.title })
    const pgChoose = async (mode: string) => userEvent.click(within(await pgCard()).getByRole('radio', { name: mode }))
    const panel = (dependency: string) => screen.findByRole('region', { name: prerequisiteHeading(dependency) })
    const commands = async (dependency: string) => (await panel(dependency)).querySelector('pre code')?.textContent ?? ''

    /** `clusterPrerequisites` that also records every request body. */
    function recording(): { bodies: PrerequisitesBody[]; fake: PrerequisitesFake } {
      const bodies: PrerequisitesBody[] = []
      return { bodies, fake: (body) => (bodies.push(body), clusterPrerequisites(body)) }
    }

    it('shows the pinned install command for PostgreSQL in cluster mode without a scan, and no run button', async () => {
      renderStage({ dependencies: [POSTGRES], prerequisites: clusterPrerequisites })
      await pgChoose(PG_CLUSTER)
      expect(await commands('postgres')).toContain('helm install postgres-operator postgres-operator-charts/postgres-operator --version 1.15.1')
      expect(await panel('postgres')).toHaveTextContent(prerequisiteReasonText('notScanned'))
      expect(screen.queryByRole('button', { name: PREREQUISITE_RUN })).toBeNull()
    })

    it('shows no panel in bundled mode, also after leaving cluster mode', async () => {
      const { bodies, fake } = recording()
      renderStage({ dependencies: [POSTGRES], prerequisites: fake })
      await pgChoose(PG_CLUSTER)
      await panel('postgres')
      await pgChoose(PG_BUNDLED)
      await waitFor(() => expect(bodies.at(-1)?.profile.infrastructure?.postgres?.mode).toBe('bundled'))
      await waitFor(() => expect(screen.queryByRole('region', { name: prerequisiteHeading('postgres') })).toBeNull())
    })

    it('puts the target namespace into the MongoDB command', async () => {
      renderStage({ dependencies: [MONGO], features: enabled('market.local'), namespace: 'market', prerequisites: clusterPrerequisites })
      await userEvent.click(within(await screen.findByRole('region', { name: MONGO.title })).getByRole('radio', { name: MONGO_CLUSTER }))
      expect(await commands('mongo')).toContain('--set database.namespace=market')
    })

    it('shows nothing and keeps the stage usable when the request fails', async () => {
      const HTTP_SERVER_ERROR = 500
      let asked = 0
      renderStage({ dependencies: [POSTGRES], prerequisites: () => (asked++, HTTP_SERVER_ERROR) })
      await pgChoose(PG_CLUSTER)
      await waitFor(() => expect(asked).toBeGreaterThan(1))
      expect(screen.queryByRole('region', { name: prerequisiteHeading('postgres') })).toBeNull()
      expect(within(await pgCard()).getByRole('radio', { name: PG_CLUSTER })).toBeChecked()
    })
  })
})

describe('Infrastructure: cluster detection', () => {
  const CONTEXT_A = 'kind-a'
  const CONTEXT_B = 'kind-b'
  const RELEASE = 'provider'
  const OWN_RELEASE = 'provider-2'
  const REASON = 'The cluster did not answer.'
  const DETECTED = INFRA_SOURCE_DETECTED
  const PG_BUNDLED: InfraChoice = { mode: 'bundled', answers: {} }

  /** A cert-manager scan as the server answers it: an own-release controller suggests `bundled`, one issuer fills it. */
  function certManagerScan(context: string, { issuers = ['a'], own = false }: { issuers?: string[]; own?: boolean } = {}): ScanResult {
    const items = [
      { kind: 'controller', name: 'cert-manager', namespace: 'cert-manager', version: 'v1.21.0', ownRelease: own },
      ...issuers.map((name) => ({ kind: 'clusterIssuer', name })),
    ]
    const suggestion: Suggestion = own
      ? { action: DetectAction.Set, mode: 'bundled', probe: 'certManager' }
      : { action: DetectAction.Set, mode: 'cluster', answers: issuers.length === 1 ? { issuer: issuers[0] ?? '' } : undefined, options: { issuer: issuers }, probe: 'certManager' }
    return { reachable: true, context, probes: [{ id: 'certManager', status: ProbeStatus.Found, items }], suggestions: { certManager: suggestion } }
  }

  function certManagerOnly(context: string, status: ProbeStatus, action: DetectAction): ScanResult {
    return { reachable: true, context, probes: [{ id: 'certManager', status }], suggestions: { certManager: { action, probe: 'certManager' } } }
  }

  function unreachable(context: string): ScanResult {
    return { reachable: false, reason: 'unreachable', reasonText: REASON, context, probes: [], suggestions: {} }
  }

  type ScanFake = (params: URLSearchParams) => ScanResult | Promise<ScanResult>

  /** Stage 4 on a cluster target; returns the scan requests made so far. */
  function renderScan({
    scan = (params) => certManagerScan(params.get('context') ?? ''),
    dependencies = [CERT_MANAGER, POSTGRES],
    infrastructure = {},
    features = {},
    type = TargetType.Cluster,
    context = CONTEXT_A,
    releaseName = RELEASE,
    namespace = NAMESPACE,
    prerequisites,
  }: {
    scan?: ScanFake
    dependencies?: Dependency[]
    infrastructure?: Record<string, InfraChoice>
    features?: Record<string, FeatureState>
    type?: TargetType
    context?: string
    releaseName?: string
    namespace?: string
    prerequisites?: PrerequisitesFake
  } = {}): URLSearchParams[] {
    const requests: URLSearchParams[] = []
    const byChart = (chart: string) => ({ dependencies: chart === 'trust-anchor' ? [] : dependencies })
    const record: ScanFake = (params) => {
      requests.push(params)
      return scan(params)
    }
    mockApi(undefined, undefined, undefined, {}, {}, {}, { foundations: () => FOUNDATIONS, render: findingsRender([]) }, {}, byChart, record, prerequisites)
    const base = onInfrastructure({ 'domain.base': DOMAIN }, namespace, features)
    const initial: AppState = {
      ...base,
      answers: { ...base.answers, infrastructure, target: { ...base.answers.target, type, context, releaseName, chartVersion: '10.16.0' } },
    }
    render(
      <StoreProvider initial={initial}>
        <Chrome stages={STAGES} />
        <Probe />
      </StoreProvider>,
    )
    return requests
  }

  const choiceOf = (dep: string) => probe.state.answers.infrastructure[dep]
  const badge = (context = CONTEXT_A) => screen.queryByText(detectedBadge(context))
  const scanAgain = () => screen.getByRole('button', { name: SCAN_AGAIN })
  const infraOpen = () => openQuestions(probe.state).filter((q) => q.stage === StageId.Infrastructure).map((q) => q.field)
  const send = (action: Action) => act(() => probe.dispatch(action))
  const revisit = async (change: () => void) => {
    send({ type: 'goTo', stage: StageId.Foundations })
    change()
    send({ type: 'goTo', stage: StageId.Infrastructure })
    await card()
  }

  it('pre-selects cluster with the single issuer and shows the badge, the found line and the read-only line', async () => {
    const requests = renderScan()
    await waitFor(() => expect(choiceOf('certManager')).toEqual({ mode: 'cluster', source: DETECTED, answers: { issuer: 'a' } }))
    expect(Object.fromEntries(requests[0] ?? [])).toMatchObject({ context: CONTEXT_A, release: RELEASE, namespace: NAMESPACE, chart: 'data-space-connector', version: '10.16.0' })
    expect(within(await card()).getByText(detectedBadge(CONTEXT_A))).toBeInTheDocument()
    expect(screen.getAllByText(/cert-manager v1\.21\.0 found in cert-manager, ClusterIssuers: a/).length).toBeGreaterThan(0)
    expect(screen.getByText(READ_ONLY_LINE)).toBeInTheDocument()
    expect(within(await card()).getByRole('radio', { name: CLUSTER })).toBeChecked()
    expect(toProfile(probe.state).infrastructure?.certManager).toMatchObject({ mode: 'cluster', source: DETECTED })
  })

  it('sends the probes of the current scan with the prerequisites request', async () => {
    const bodies: PrerequisitesBody[] = []
    renderScan({ prerequisites: (body) => (bodies.push(body), []) })
    await waitFor(() => expect(bodies.at(-1)?.scan?.probes.map((p) => p.id)).toEqual(['certManager']))
    expect(bodies.at(-1)?.scan).toEqual({ reachable: true, probes: certManagerScan(CONTEXT_A).probes })
  })

  it('offers two found issuers and fills none', async () => {
    renderScan({ scan: (p) => certManagerScan(p.get('context') ?? '', { issuers: ['b', 'c'] }) })
    await waitFor(() => expect(choiceOf('certManager')?.mode).toBe('cluster'))
    const issuer = within(await card()).getByLabelText('ClusterIssuer')
    expect(issuer).toHaveValue('')
    const list = document.getElementById(issuer.getAttribute('list') ?? '')
    expect([...(list?.querySelectorAll('option') ?? [])].map((o) => o.getAttribute('value'))).toEqual(['b', 'c'])
  })

  it('keeps a user mode change on a re-scan and drops the badge', async () => {
    const requests = renderScan()
    await waitFor(() => expect(badge()).not.toBeNull())
    await choose(BUNDLED)
    expect(badge()).toBeNull()
    await userEvent.click(scanAgain())
    await waitFor(() => expect(requests).toHaveLength(2))
    await waitFor(() => expect(scanAgain()).toBeEnabled())
    // The issuer stays for a switch back, as with any mode change; only the source goes.
    expect(choiceOf('certManager')).toEqual({ mode: 'bundled', answers: { issuer: 'a' } })
  })

  it.each<[ProbeStatus, DetectAction, InfraChoice | undefined]>([
    [ProbeStatus.NotFound, DetectAction.Clear, undefined],
    [ProbeStatus.Denied, DetectAction.Keep, { mode: 'cluster', source: DETECTED, answers: { issuer: 'a' } }],
    [ProbeStatus.Failed, DetectAction.Keep, { mode: 'cluster', source: DETECTED, answers: { issuer: 'a' } }],
  ])('a re-scan reporting the probe %s leaves %j', async (status, action, want) => {
    let scans = 0
    const requests = renderScan({
      scan: (p) => {
        scans += 1
        return scans > 1 ? certManagerOnly(p.get('context') ?? '', status, action) : certManagerScan(p.get('context') ?? '')
      },
    })
    await waitFor(() => expect(badge()).not.toBeNull())
    await userEvent.click(scanAgain())
    await waitFor(() => expect(requests).toHaveLength(2))
    await waitFor(() => expect(choiceOf('certManager')).toEqual(want))
  })

  it('pre-selects bundled for a cert-manager of the target release', async () => {
    renderScan({ scan: (p) => certManagerScan(p.get('context') ?? '', { own: true }) })
    await waitFor(() => expect(choiceOf('certManager')).toEqual({ mode: 'bundled', source: DETECTED, answers: {} }))
    expect(screen.getAllByText(/installed by this release/).length).toBeGreaterThan(0)
  })

  it('shows a denied probe as a could-not-read line', async () => {
    const denied: ProbeResult = { id: 'storageClasses', status: ProbeStatus.Denied, reason: 'forbidden' }
    renderScan({ scan: (p) => ({ ...emptyScan(p.get('context') ?? ''), probes: [denied] }) })
    expect(await screen.findByText(couldNotReadText('storageClasses', reasonText('forbidden')))).toBeInTheDocument()
  })

  it('shows only the progress of its own scan', async () => {
    let finish: (result: ScanResult) => void = () => undefined
    const requests = renderScan({ scan: () => new Promise((resolve) => (finish = resolve)) })
    await waitFor(() => expect(requests).toHaveLength(1))
    const id = requests[0]?.get('id') ?? ''
    act(() => {
      pushProgress({ type: 'scanProbe', payload: { id: 'someone-else', probe: 'otel', status: 'found' } })
      pushProgress({ type: 'scanProbe', payload: { id, probe: 'certManager', status: 'found' } })
    })
    expect(await screen.findByText('cert-manager: found')).toBeInTheDocument()
    expect(screen.queryByText('OpenTelemetry CRDs: found')).toBeNull()
    await act(async () => finish(certManagerScan(CONTEXT_A)))
    await waitFor(() => expect(badge()).not.toBeNull())
  })

  it('waits for the progress socket to open before it sends the scan request', async () => {
    FakeProgressSocket.nextOutcome = undefined
    const requests = renderScan()
    await waitFor(() => expect(FakeProgressSocket.open.size).toBe(1))
    expect(requests).toHaveLength(0)
    const [socket] = FakeProgressSocket.open
    act(() => {
      if (!socket) return
      socket.readyState = FakeProgressSocket.OPEN
      socket.dispatchEvent(new Event('open'))
    })
    await waitFor(() => expect(requests).toHaveLength(1))
    await waitFor(() => expect(badge()).not.toBeNull())
  })

  it('leaving Stage 4 before the progress socket opens forgets the scan, so the next visit scans again', async () => {
    FakeProgressSocket.nextOutcome = undefined
    const requests = renderScan()
    await waitFor(() => expect(FakeProgressSocket.open.size).toBe(1))
    FakeProgressSocket.nextOutcome = 'open'
    await revisit(() => undefined)
    await waitFor(() => expect(requests).toHaveLength(1))
    await waitFor(() => expect(badge()).not.toBeNull())
    expect(scanAgain()).toBeEnabled()
  })

  it('sends the scan request anyway when the progress socket fails', async () => {
    FakeProgressSocket.nextOutcome = 'error'
    const requests = renderScan()
    await waitFor(() => expect(requests).toHaveLength(1))
    await waitFor(() => expect(badge()).not.toBeNull())
  })

  it.each<[string, Parameters<typeof renderScan>[0], string]>([
    ['File only', { type: TargetType.File }, FILE_ONLY_TEXT],
    ['no context', { context: '' }, NO_CONTEXT_TEXT],
    ['no release name', { releaseName: '' }, NO_RELEASE_TEXT],
    ['no namespace', { namespace: '' }, NO_RELEASE_TEXT],
  ])('%s: no scan, the reason shows, nothing is pre-selected or open', async (_name, options, text) => {
    const requests = renderScan(options)
    expect(await screen.findByText(text)).toBeInTheDocument()
    expect(requests).toHaveLength(0)
    expect(choiceOf('certManager')).toBeUndefined()
    expect(infraOpen()).toEqual([infraModeFieldId('certManager'), infraModeFieldId('postgres')])
    const button = screen.queryByRole('button', { name: SCAN_AGAIN })
    if (button) expect(button).toBeDisabled()
  })

  it('an unreachable context: every mode offered, nothing pre-selected, nothing open beyond the modes', async () => {
    renderScan({ scan: (p) => unreachable(p.get('context') ?? '') })
    expect(await screen.findByText(unreachableText(CONTEXT_A, REASON, false))).toBeInTheDocument()
    expect(choiceOf('certManager')).toBeUndefined()
    expect(infraOpen()).toEqual([infraModeFieldId('certManager'), infraModeFieldId('postgres')])
    expect(screen.getByText(READ_ONLY_LINE)).toBeInTheDocument()
  })

  it('re-scans after a release change on Target and turns a detected cluster into bundled, keeping a user choice', async () => {
    const requests = renderScan({ scan: (p) => certManagerScan(p.get('context') ?? '', { own: p.get('release') === OWN_RELEASE }), infrastructure: { postgres: PG_BUNDLED } })
    await waitFor(() => expect(choiceOf('certManager')?.mode).toBe('cluster'))
    await revisit(() => {
      send({ type: 'setTarget', target: { releaseName: OWN_RELEASE } })
      expect(probe.state.session.scan).toBeUndefined()
    })
    await waitFor(() => expect(choiceOf('certManager')).toEqual({ mode: 'bundled', source: DETECTED, answers: {} }))
    expect(requests.map((r) => r.get('release'))).toEqual([RELEASE, OWN_RELEASE])
    expect(choiceOf('postgres')).toEqual(PG_BUNDLED)
  })

  it('drops detected choices of context A when Target switches to an unreachable context B', async () => {
    renderScan({ scan: (p) => (p.get('context') === CONTEXT_B ? unreachable(CONTEXT_B) : certManagerScan(CONTEXT_A)) })
    await waitFor(() => expect(badge()).not.toBeNull())
    send({ type: 'setTarget', target: { context: CONTEXT_B } })
    expect(await screen.findByText(unreachableText(CONTEXT_B, REASON, false))).toBeInTheDocument()
    expect(choiceOf('certManager')).toBeUndefined()
    expect(badge()).toBeNull()
    expect(badge(CONTEXT_B)).toBeNull()
  })

  it('drops detected choices but keeps a user one on a switch to File only', async () => {
    renderScan({ infrastructure: { postgres: PG_BUNDLED } })
    await waitFor(() => expect(badge()).not.toBeNull())
    send({ type: 'setTarget', target: { type: TargetType.File } })
    expect(await screen.findByText(FILE_ONLY_TEXT)).toBeInTheDocument()
    expect(choiceOf('certManager')).toBeUndefined()
    expect(badge()).toBeNull()
    expect(choiceOf('postgres')).toEqual(PG_BUNDLED)
  })

  it('writes no choice from the old suggestions after a preset switches the chart to trust-anchor', async () => {
    const requests = renderScan()
    await waitFor(() => expect(badge()).not.toBeNull())
    const ta = 'trust-anchor'
    const before = toProfile(probe.state)
    const profile = { ...before, model: { chart: ta, version: '1.3.6', revision: 1 }, target: { ...before.target, chart: ta, chartVersion: '' }, role: 'operator', features: {}, infrastructure: undefined }
    const chartSwitch = { fromChart: 'data-space-connector', fromVersion: '10.16.0', toChart: ta, droppedChoices: [], carriedAnswers: [], droppedAnswers: [] }
    send({ type: 'roleApplied', profile, chartSwitch, change: null })
    expect(probe.state.session.scan?.key.chart ?? ta).toBe(ta)
    await waitFor(() => expect(requests.at(-1)?.get('chart')).toBe(ta))
    await waitFor(() => expect(probe.state.dependencies).toEqual([]))
    expect(probe.state.answers.infrastructure).toEqual({})
    expect(toProfile(probe.state).infrastructure ?? {}).toEqual({})
  })

  it('keeps a reopened detected choice with its badge when its context is unreachable', async () => {
    renderScan({ scan: (p) => unreachable(p.get('context') ?? ''), infrastructure: { certManager: { mode: 'cluster', source: DETECTED, answers: { issuer: 'a' } } } })
    expect(await screen.findByText(unreachableText(CONTEXT_A, REASON, true))).toBeInTheDocument()
    expect(badge()).not.toBeNull()
    expect(choiceOf('certManager')).toEqual({ mode: 'cluster', source: DETECTED, answers: { issuer: 'a' } })
  })

  it('does not pre-select a hidden MongoDB, and does once market.local is on, without a new scan', async () => {
    const mongoScan = (context: string): ScanResult => ({
      reachable: true,
      context,
      probes: [{ id: 'mongoOperator', status: ProbeStatus.Found, items: [{ kind: 'controller', name: 'mongodb-operator', namespace: 'mongo' }] }],
      suggestions: { mongo: { action: DetectAction.Set, mode: 'cluster', probe: 'mongoOperator' } },
    })
    const requests = renderScan({ dependencies: [CERT_MANAGER, MONGO], scan: (p) => mongoScan(p.get('context') ?? '') })
    await waitFor(() => expect(probe.state.session.scan?.status).toBe('done'))
    expect(choiceOf('mongo')).toBeUndefined()
    expect(toProfile(probe.state).infrastructure?.mongo).toBeUndefined()
    await revisit(() => send({ type: 'featuresChanged', features: enabled('market.local') }))
    await waitFor(() => expect(choiceOf('mongo')).toEqual({ mode: 'cluster', source: DETECTED, answers: {} }))
    expect(requests).toHaveLength(1)
  })
})

describe('Infrastructure: external endpoints (ADR 0040)', () => {
  const ISSUER = 'identity.issuer'
  const EXTERNAL_KEYCLOAK = 'Use an existing Keycloak'
  const PG_EXTERNAL = 'Use an existing PostgreSQL server'
  const external = (dep: Dependency): Mode => dep.modes.find((m) => m.id === 'external') as Mode
  const cardOf = (dep: Dependency) => screen.findByRole('region', { name: dep.title })
  const chooseIn = async (dep: Dependency, mode: string) => userEvent.click(within(await cardOf(dep)).getByRole('radio', { name: mode }))
  // The cert-manager ingress of Keycloak carries its owner host.keycloak's feature, as the server sends it.
  const gatedCertManager: Dependency = {
    ...CERT_MANAGER,
    modes: CERT_MANAGER.modes.map((m) => ({ ...m, questions: m.questions.map((q) => (q.ingress?.id === 'keycloak' ? { ...q, features: [ISSUER] } : q)) })),
  }
  const choice = (mode: string): InfraChoice => ({ mode, answers: {} })

  it.each<[Dependency, string, string, Record<string, FeatureState>]>([
    [OTLP, 'Header Secret', secretKeysText(['OTEL_EXPORTER_OTLP_HEADERS', 'QUARKUS_OTEL_EXPORTER_OTLP_TRACES_HEADERS', 'KC_TRACING_HEADER_AUTHORIZATION'], ''), enabled('obs.tracing')],
    [VAULT, 'Token Secret', secretKeysText([pendingKeyText('Token key')], ''), enabled('dsp.edc')],
    [POSTGRES, 'Secret', secretKeysText(['username', 'password'], ''), enabled(ISSUER)],
  ])('names the keys the Secret of %# must hold below its field', async (dep, field, keys, features) => {
    renderStage({ dependencies: [dep], features })
    await chooseIn(dep, dep === POSTGRES ? PG_EXTERNAL : external(dep).label)
    const group = await cardOf(dep)
    expect(within(group).getByLabelText(field)).toBeInTheDocument()
    // The purpose follows the keys, so the note starts with them.
    expect(within(group).getByText((text) => text.startsWith(keys.slice(0, -1)))).toHaveAttribute('role', 'note')
  })

  it('shows the live Token key answer as the key the Vault Secret must hold', async () => {
    renderStage({ dependencies: [VAULT], features: enabled('dsp.edc') })
    await chooseIn(VAULT, external(VAULT).label)
    const group = await cardOf(VAULT)
    await userEvent.type(within(group).getByLabelText('Token key'), 'vault-token')
    expect(within(group).getByText(/^This Secret must hold the key vault-token\./)).toBeInTheDocument()
  })

  it('notes below the external Keycloak mode which features it turns off, by title', async () => {
    renderStage({ dependencies: [KEYCLOAK], features: enabled(ISSUER) })
    const title = ROLES.features.find((f) => f.id === ISSUER)?.title as string
    const radio = within(await cardOf(KEYCLOAK)).getByRole('radio', { name: EXTERNAL_KEYCLOAK })
    await waitFor(() => expect(radio).toHaveAccessibleDescription(excludesText([title, 'identity.wallets', 'identity.eidas'])))
  })

  it('hides what the issuer gates on an external Keycloak, and shows it again on bundled', async () => {
    renderStage({ dependencies: [gatedCertManager, POSTGRES, KEYCLOAK], features: enabled(ISSUER) })
    await chooseIn(gatedCertManager, EXTERNAL)
    await chooseIn(POSTGRES, PG_EXTERNAL)
    const keycloakRow = async () => within(await cardOf(POSTGRES)).queryByRole('group', { name: 'Keycloak' })
    const keycloakTls = async () => within(await cardOf(gatedCertManager)).queryByLabelText('Keycloak')
    expect(await keycloakRow()).toBeInTheDocument()
    expect(await keycloakTls()).toBeInTheDocument()

    await chooseIn(KEYCLOAK, EXTERNAL_KEYCLOAK)
    expect(await keycloakRow()).toBeNull()
    expect(await keycloakTls()).toBeNull()
    expect(within(await cardOf(KEYCLOAK)).getByLabelText('Base URL')).toBeInTheDocument()
    expect(within(await cardOf(KEYCLOAK)).getByLabelText('Realm')).toBeInTheDocument()

    await chooseIn(KEYCLOAK, 'Deploy Keycloak with the connector')
    expect(await keycloakRow()).toBeInTheDocument()
    expect(await keycloakTls()).toBeInTheDocument()
  })

  it.each<[string, string | undefined, boolean]>([
    ['mode unset', undefined, false],
    ['external', 'external', true],
    ['bundled', 'bundled', false],
  ])('with the issuer off, shows the Keycloak dependency for %s: %s', async (_name, mode, shown) => {
    renderStage({ dependencies: [CERT_MANAGER, KEYCLOAK], infrastructure: mode ? { keycloak: choice(mode) } : {} })
    await card()
    expect(screen.queryByRole('region', { name: KEYCLOAK.title }) !== null).toBe(shown)
    if (shown) expect(within(await cardOf(KEYCLOAK)).getByLabelText('Base URL')).toBeInTheDocument()
  })

  it.each([VAULT, OTLP, KEYCLOAK])('asks no credential in the external mode of $id', async (dep) => {
    renderStage({ dependencies: [dep], features: enabled(...dep.features) })
    await chooseIn(dep, external(dep).label)
    const inputs = Array.from((await cardOf(dep)).querySelectorAll('input'))
    expect(inputs.length).toBeGreaterThan(1)
    for (const input of inputs) {
      expect(input.type).not.toBe('password')
      const label = input.labels?.[0]?.textContent ?? ''
      expect(label).not.toMatch(/password|passphrase/i)
      // A label may name a token only as the Secret, key or endpoint that carries it.
      if (/token/i.test(label)) expect(label).toMatch(/secret|key|endpoint/i)
    }
  })

  it('lists only the withheld elements the OTLP external mode writes itself', async () => {
    const element = 'QUARKUS_OTEL_EXPORTER_OTLP_TRACES_ENDPOINT'
    const withheld: Withheld[] = [
      { reason: 'edited', mechanism: 'element', element, list: 'scorpio.additionalEnvVars' },
      { reason: 'edited', mechanism: 'element', element: 'HTTPS_PROXY', list: 'keycloak.extraEnv' },
      // Postgres external and the egress proxy write into the same list; their elements belong to their own cards.
      { reason: 'edited', mechanism: 'element', element: 'DBPORT', list: 'scorpio.additionalEnvVars' },
      { reason: 'edited', mechanism: 'proxy', element: 'HTTPS_PROXY', list: 'scorpio.additionalEnvVars' },
    ]
    renderStage({ dependencies: [OTLP], features: enabled('obs.tracing'), infrastructure: { otlp: choice('external') }, withheld })
    const group = await cardOf(OTLP)
    const note = await within(group).findByRole('note', { name: WITHHELD_HEADING })
    expect(within(note).getByText(element)).toBeInTheDocument()
    expect(within(note).queryByText('HTTPS_PROXY')).toBeNull()
    expect(within(note).queryByText('DBPORT')).toBeNull()
  })
})

describe('exclusions on the client', () => {
  // The rows of the Go TestBundleExcludedAndOmitted and TestDependencyGated, over the fixture dependencies.
  const DEPENDENCIES = [KEYCLOAK, VAULT]
  const modes = (m: Record<string, string>): Record<string, InfraChoice> =>
    Object.fromEntries(Object.entries(m).map(([id, mode]) => [id, { mode, answers: {} }]))

  it.each<[string, Record<string, string>, string[], string[]]>([
    ['nothing chosen', {}, [], []],
    ['bundled', { keycloak: 'bundled', vault: 'bundled' }, [], []],
    ['external keycloak', { keycloak: 'external' }, ['identity.issuer', 'identity.wallets', 'identity.eidas'], []],
    ['external vault', { vault: 'external' }, [], ['host.vault']],
    ['unknown mode', { keycloak: 'hosted' }, [], []],
  ])('%s', (_name, chosen, wantExcluded, wantOmitted) => {
    expect([...excludedFeatures(DEPENDENCIES, modes(chosen))]).toEqual(wantExcluded)
    expect([...omittedFoundations(DEPENDENCIES, modes(chosen))]).toEqual(wantOmitted)
  })

  it.each<[string, Record<string, FeatureState>, string[], boolean]>([
    ['no role yet, nothing excluded', {}, [], false],
    ['no role yet, excluded', {}, ['identity.issuer'], true],
    ['on, excluded', enabled('identity.issuer'), ['identity.issuer'], true],
    ['on, not excluded', enabled('identity.issuer'), [], false],
  ])('featureOff: %s', (name, features, excluded, off) => {
    const role = name.startsWith('no role') ? undefined : 'provider'
    expect(featureOff({ features: ['identity.issuer'] }, { role, features }, new Set(excluded))).toBe(off)
  })

  it.each<[string, Dependency, Record<string, string>, Record<string, FeatureState>, boolean]>([
    ['feature off, no mode', KEYCLOAK, {}, {}, true],
    ['feature off, excluding mode chosen', KEYCLOAK, { keycloak: 'external' }, {}, false],
    ['feature on, another mode', KEYCLOAK, { keycloak: 'bundled' }, enabled('identity.issuer'), false],
    ['excluded by another dependency', { ...VAULT, features: ['identity.wallets'] }, { keycloak: 'external' }, enabled('identity.wallets'), true],
    ['not excluded', { ...VAULT, features: ['identity.wallets'] }, { keycloak: 'bundled' }, enabled('identity.wallets'), false],
  ])('dependencyHidden: %s', (_name, dep, chosen, features, hidden) => {
    expect(dependencyHidden(dep, DEPENDENCIES, { role: 'provider', features, infrastructure: modes(chosen) })).toBe(hidden)
  })
})
