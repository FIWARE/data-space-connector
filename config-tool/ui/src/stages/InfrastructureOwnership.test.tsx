import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useEffect } from 'react'
import { describe, expect, it } from 'vitest'
import type { Dependency } from '../api/infrastructure'
import { RefusalReason, ReleaseSource, type Ownership, type Refusal, type Release } from '../api/ownership'
import { toProfile } from '../api/profile'
import type { RenderResult } from '../api/render'
import { DetectAction, ProbeStatus, type ScanFinding, type ScanResult, type Suggestion } from '../api/scan'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { INFRA_SOURCE_DETECTED, INFRA_SOURCE_REFUSED, TargetType, type InfraChoice, type Target } from '../state/answers'
import { initialState, type Action, type AppState, type ReleaseRef } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { useStore } from '../state/context'
import { StoreProvider } from '../state/store'
import { CERT_MANAGER, emptyOwnership, FOUNDATIONS, mockApi, NO_VALUES, POSTGRES, type OwnershipBody, type RenderBody } from '../test/api'
import {
  DECLARED_TEXT,
  foreignControllerText,
  KEEP_BUNDLED,
  LOADED_BUNDLED_BADGE,
  OTHER_RELEASE_HELM_UNREAD_NOTE,
  OTHER_RELEASE_LABELS_NOTE,
  otherReleaseText,
  REFUSAL_LINK,
  REFUSED_BADGE,
  SWITCH_TO_CLUSTER,
  switchConfirmTitle,
  switchText,
  unverifiedText,
  USE_CLUSTER,
} from './infrastructureText'

const CONTEXT = 'kind-a'
const NAMESPACE = 'provider'
const RELEASE = 'provider'
const BUNDLED = 'Install cert-manager with the connector'
const PG_BUNDLED = 'Install the PostgreSQL operator with the connector'
const OPERATORS: Release = { name: 'operators', namespace: 'operators', chart: 'data-space-connector' }
const CM_CONTROLLER: ScanFinding = { kind: 'controller', name: 'cert-manager', namespace: 'operators', version: 'v1.21.3', releaseName: 'operators', releaseNamespace: 'operators' }
const PG_CONTROLLER: ScanFinding = { kind: 'controller', name: 'postgres-operator', namespace: 'operators' }
const REFUSE: Suggestion = { action: DetectAction.Set, mode: 'cluster', refused: [RefusalReason.Declared], probe: '' }
const CM_WARNING = 'A cluster can only have one cert-manager.'
const USER_BUNDLED: InfraChoice = { mode: 'bundled', answers: {} }

/** A scan of the k3s layout: cert-manager annotated by release `operators`, the Postgres operator unannotated. */
function layoutScan(context: string): ScanResult {
  return {
    reachable: true,
    context,
    probes: [
      { id: 'certManager', status: ProbeStatus.Found, items: [CM_CONTROLLER] },
      { id: 'postgresOperator', status: ProbeStatus.Found, items: [PG_CONTROLLER] },
    ],
    suggestions: {},
  }
}

function refusal(dependency: string, reasons: RefusalReason[], verified: boolean, extra: Partial<Refusal> = {}): Refusal {
  return { dependency, reasons, verified, ...extra }
}

/** What the server answers for the k3s layout seen from `provider`: cert-manager verified, Postgres not. */
function layoutOwnership(): Ownership {
  return {
    ...emptyOwnership(),
    otherReleases: [OPERATORS],
    refusals: {
      certManager: refusal('certManager', [RefusalReason.OtherRelease, RefusalReason.ForeignController], true, { releases: [OPERATORS], controllers: [CM_CONTROLLER] }),
      postgres: refusal('postgres', [RefusalReason.OtherRelease, RefusalReason.ForeignController], false, { releases: [OPERATORS], controllers: [PG_CONTROLLER] }),
    },
    suggestions: { certManager: REFUSE, postgres: REFUSE },
  }
}

/** What the server answers for a ticked checkbox without a scan: both refused as declared, unverified. */
function declaredOwnership(body: OwnershipBody): Ownership {
  if (!body.profile.target.sharedCluster) {
    const clear: Suggestion = { action: DetectAction.Clear, probe: '' }
    return { ...emptyOwnership(), suggestions: { certManager: clear, postgres: clear } }
  }
  return {
    ...emptyOwnership(),
    refusals: {
      certManager: refusal('certManager', [RefusalReason.Declared], false),
      postgres: refusal('postgres', [RefusalReason.Declared], false),
    },
    suggestions: { certManager: REFUSE, postgres: REFUSE },
  }
}

const probe: { state: AppState; dispatch: (action: Action) => void } = { state: initialState, dispatch: () => undefined }

function Probe() {
  const { state, dispatch } = useStore()
  useEffect(() => {
    probe.state = state
    probe.dispatch = dispatch
  }, [state, dispatch])
  return null
}

type OwnershipFake = (body: OwnershipBody) => Ownership | number | Promise<Ownership | number>

/** Stage 4 of `provider/provider`; returns the ownership and render request bodies seen so far. */
function renderStage({
  ownership,
  scan = (params) => layoutScan(params.get('context') ?? ''),
  target = {},
  infrastructure = {},
  dependencies = [CERT_MANAGER, POSTGRES],
  reconfigure,
}: {
  ownership: OwnershipFake
  scan?: (params: URLSearchParams) => ScanResult | Promise<ScanResult>
  target?: Partial<Target>
  infrastructure?: Record<string, InfraChoice>
  dependencies?: Dependency[]
  reconfigure?: ReleaseRef
}): { ownership: OwnershipBody[]; renders: RenderBody[] } {
  const seen = { ownership: [] as OwnershipBody[], renders: [] as RenderBody[] }
  const render_ = (body: RenderBody): RenderResult => {
    seen.renders.push(body)
    return { tree: { leaves: [], withheld: [] }, diff: { groups: [] }, derived: { rederived: [], pinned: [] }, pins: [], findings: [], secrets: [], ...NO_VALUES }
  }
  const record: OwnershipFake = (body) => {
    seen.ownership.push(body)
    return ownership(body)
  }
  const byChart = (chart: string) => ({ dependencies: chart === 'trust-anchor' ? [] : dependencies })
  mockApi(undefined, undefined, undefined, {}, {}, {}, { foundations: () => FOUNDATIONS, render: render_ }, {}, byChart, scan, undefined, record)
  const initial: AppState = {
    ...initialState,
    entered: true,
    stage: StageId.Infrastructure,
    visited: [StageId.Target, StageId.Role, StageId.Foundations, StageId.Infrastructure],
    reconfigure,
    answers: {
      ...initialState.answers,
      role: 'provider',
      values: { 'domain.base': 'provider.org' },
      infrastructure,
      target: { ...initialState.answers.target, type: TargetType.Cluster, context: CONTEXT, releaseName: RELEASE, namespace: NAMESPACE, chartVersion: '10.16.0', ...target },
    },
  }
  render(
    <StoreProvider initial={initial}>
      <Chrome stages={STAGES} />
      <Probe />
    </StoreProvider>,
  )
  return seen
}

const FILE_ONLY: Partial<Target> = { type: TargetType.File, context: undefined, sharedCluster: true }
const card = (title: string) => screen.findByRole('region', { name: title })
const radio = async (title: string, label: string) => within(await card(title)).getByRole('radio', { name: label })
const choiceOf = (dep: string) => probe.state.answers.infrastructure[dep]
const send = (action: Action) => act(() => probe.dispatch(action))
const scanDone = () => waitFor(() => expect(probe.state.session.scan?.status).toBe('done'))

describe('Infrastructure: cluster-wide ownership (ADR 0041)', () => {
  it('disables a verified bundled with the other-release and controller lines and pre-selects cluster as refused', async () => {
    renderStage({ ownership: () => layoutOwnership() })
    await waitFor(() => expect(choiceOf('certManager')).toEqual({ mode: 'cluster', source: INFRA_SOURCE_REFUSED, answers: {} }))
    const cm = await card(CERT_MANAGER.title)
    expect(within(cm).getByRole('radio', { name: BUNDLED })).toBeDisabled()
    expect(within(cm).getByText(otherReleaseText(OPERATORS))).toBeInTheDocument()
    expect(within(cm).getByText(foreignControllerText(CERT_MANAGER.title, CM_CONTROLLER))).toBeInTheDocument()
    expect(foreignControllerText(CERT_MANAGER.title, CM_CONTROLLER)).toContain('v1.21.3')
    expect(within(cm).getByRole('link', { name: REFUSAL_LINK })).toBeInTheDocument()
    expect(within(cm).getByText(REFUSED_BADGE)).toBeInTheDocument()
    expect(within(cm).queryByText(unverifiedText(CERT_MANAGER.title))).toBeNull()
  })

  it.each([
    ['release Secrets read', false, OTHER_RELEASE_LABELS_NOTE, OTHER_RELEASE_HELM_UNREAD_NOTE],
    ['release Secrets unread', true, OTHER_RELEASE_HELM_UNREAD_NOTE, OTHER_RELEASE_LABELS_NOTE],
  ])('says how a refusing release found by its labels only was found, %s', async (_name, helmUnread, note, notNote) => {
    const argo: Release = { ...OPERATORS, sources: [ReleaseSource.Labels], helmUnread }
    const ownership = layoutOwnership()
    ownership.otherReleases = [argo]
    ownership.refusals.certManager = refusal('certManager', [RefusalReason.OtherRelease], true, { releases: [argo] })
    renderStage({ ownership: () => ownership })
    const cm = await card(CERT_MANAGER.title)
    const line = await within(cm).findByText(otherReleaseText(argo))
    expect(line).toHaveTextContent(note)
    expect(line).not.toHaveTextContent(notNote)
    expect(otherReleaseText(OPERATORS)).not.toContain(OTHER_RELEASE_LABELS_NOTE)
  })

  it('leaves an unverified bundled selectable, with the caveat and the unannotated-controller line', async () => {
    renderStage({ ownership: () => layoutOwnership() })
    await waitFor(() => expect(choiceOf('postgres')?.source).toBe(INFRA_SOURCE_REFUSED))
    const pg = await card(POSTGRES.title)
    expect(within(pg).getByRole('radio', { name: PG_BUNDLED })).toBeEnabled()
    expect(within(pg).getByText(unverifiedText(POSTGRES.title))).toBeInTheDocument()
    const line = foreignControllerText(POSTGRES.title, PG_CONTROLLER)
    expect(line).toContain('without Helm release annotations')
    expect(within(pg).getByText(line)).toBeInTheDocument()
  })

  it('shows the declared line for a ticked checkbox', async () => {
    renderStage({ ownership: declaredOwnership, target: FILE_ONLY })
    expect(await within(await card(CERT_MANAGER.title)).findByText(DECLARED_TEXT)).toBeInTheDocument()
  })

  it('keeps an unverified user bundled selected and confirms the switch with the uninstall text', async () => {
    renderStage({ ownership: declaredOwnership, target: FILE_ONLY, infrastructure: { certManager: USER_BUNDLED } })
    const cm = await card(CERT_MANAGER.title)
    const use = await within(cm).findByRole('button', { name: USE_CLUSTER })
    expect(await radio(CERT_MANAGER.title, BUNDLED)).toBeChecked()
    expect(choiceOf('certManager')).toEqual(USER_BUNDLED)
    expect(within(cm).getByText(switchText(CERT_MANAGER.title, CERT_MANAGER.switchNote))).toBeInTheDocument()
    await userEvent.click(use)
    const dialog = screen.getByRole('dialog', { name: switchConfirmTitle(CERT_MANAGER.title) })
    await userEvent.click(within(dialog).getByRole('button', { name: KEEP_BUNDLED }))
    expect(choiceOf('certManager')).toEqual(USER_BUNDLED)
    await userEvent.click(use)
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: SWITCH_TO_CLUSTER }))
    expect(choiceOf('certManager')).toEqual({ mode: 'cluster', answers: {} })
  })

  it('switches a verified user bundled without a confirmation; the ClusterIssuers only for cert-manager', async () => {
    const verified = (): Ownership => ({
      ...emptyOwnership(),
      refusals: {
        certManager: refusal('certManager', [RefusalReason.OtherRelease], true, { releases: [OPERATORS] }),
        postgres: refusal('postgres', [RefusalReason.OtherRelease], true, { releases: [OPERATORS] }),
      },
    })
    renderStage({ ownership: verified, infrastructure: { certManager: USER_BUNDLED, postgres: USER_BUNDLED } })
    const pg = await card(POSTGRES.title)
    expect(await within(pg).findByText(switchText(POSTGRES.title, POSTGRES.switchNote))).toBeInTheDocument()
    await userEvent.click(within(await card(CERT_MANAGER.title)).getByRole('button', { name: USE_CLUSTER }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(choiceOf('certManager')).toEqual({ mode: 'cluster', answers: {} })
  })

  it('shows a loaded bundled without storing a mode when the checkbox is ticked without a scan, and offers the switch', async () => {
    const loaded = (): Ownership => ({
      ...emptyOwnership(),
      refusals: { certManager: refusal('certManager', [RefusalReason.Declared], false) },
      suggestions: { certManager: { action: DetectAction.Keep, probe: '' } },
      loadedBundled: ['certManager'],
    })
    const seen = renderStage({ ownership: loaded, target: FILE_ONLY, dependencies: [CERT_MANAGER] })
    const cm = await card(CERT_MANAGER.title)
    expect(await within(cm).findByText(LOADED_BUNDLED_BADGE)).toBeInTheDocument()
    expect(await radio(CERT_MANAGER.title, BUNDLED)).toBeChecked()
    expect(within(cm).getByRole('button', { name: USE_CLUSTER })).toBeInTheDocument()
    // The loaded bundled's warning and keys are shown; its questions are not, since nothing is stored.
    expect(within(cm).getByText(CM_WARNING, { exact: false })).toBeInTheDocument()
    expect(within(cm).getByText('cert-manager.enabled')).toBeInTheDocument()
    expect(within(cm).queryByText('Issuer')).toBeNull()
    await waitFor(() => expect(seen.ownership.length).toBeGreaterThan(0))
    expect(choiceOf('certManager')).toBeUndefined()
    expect(within(cm).queryByText(REFUSED_BADGE)).toBeNull()
  })

  it('clears a stored detected cluster of a loaded bundled on the response’s clear', async () => {
    const loaded = (): Ownership => ({
      ...emptyOwnership(),
      refusals: { certManager: refusal('certManager', [RefusalReason.Declared], false) },
      suggestions: { certManager: { action: DetectAction.Clear, probe: '' } },
      loadedBundled: ['certManager'],
    })
    renderStage({
      ownership: loaded,
      target: FILE_ONLY,
      dependencies: [CERT_MANAGER],
      infrastructure: { certManager: { mode: 'cluster', source: INFRA_SOURCE_DETECTED, answers: {} } },
    })
    await waitFor(() => expect(choiceOf('certManager')?.mode ?? '').toBe(''))
    expect(await within(await card(CERT_MANAGER.title)).findByText(LOADED_BUNDLED_BADGE)).toBeInTheDocument()
    expect(await radio(CERT_MANAGER.title, BUNDLED)).toBeChecked()
  })

  it('keeps bundled enabled for an own controller', async () => {
    const own = (): Ownership => ({ ...emptyOwnership(), otherReleases: [OPERATORS], suggestions: { certManager: { action: DetectAction.Set, mode: 'bundled', probe: 'certManager' } } })
    renderStage({ ownership: own, dependencies: [CERT_MANAGER] })
    await waitFor(() => expect(choiceOf('certManager')).toEqual({ mode: 'bundled', source: INFRA_SOURCE_DETECTED, answers: {} }))
    expect(await radio(CERT_MANAGER.title, BUNDLED)).toBeEnabled()
    expect(screen.queryByRole('link', { name: REFUSAL_LINK })).toBeNull()
    expect(screen.queryByRole('button', { name: USE_CLUSTER })).toBeNull()
  })

  it('does not clear refused choices while the re-scan of a target change is running', async () => {
    let scans = 0
    const hanging = (params: URLSearchParams) => (++scans === 1 ? layoutScan(params.get('context') ?? '') : new Promise<ScanResult>(() => undefined))
    // Without a scan the server sees no refusal and clears; that answer must wait for the scan.
    const seen = renderStage({ ownership: (body) => (body.scan ? layoutOwnership() : { ...emptyOwnership(), suggestions: { certManager: { action: DetectAction.Clear, probe: '' } } }), scan: hanging })
    await waitFor(() => expect(choiceOf('certManager')?.source).toBe(INFRA_SOURCE_REFUSED))
    const before = seen.ownership.length
    send({ type: 'setTarget', target: { releaseName: 'provider-2' } })
    await waitFor(() => expect(seen.ownership.slice(before).some((b) => b.scan === undefined)).toBe(true))
    await waitFor(() => expect(probe.state.session.scan?.status).toBe('scanning'))
    expect(choiceOf('certManager')?.source).toBe(INFRA_SOURCE_REFUSED)
  })

  it('drops an ownership response older than the latest request', async () => {
    let release: (o: Ownership) => void = () => undefined
    let calls = 0
    const slowFirst: OwnershipFake = (body) => {
      calls += 1
      if (calls === 1) return new Promise<Ownership>((resolve) => (release = resolve))
      return declaredOwnership(body)
    }
    renderStage({ ownership: slowFirst, target: { ...FILE_ONLY, sharedCluster: false } })
    await waitFor(() => expect(calls).toBe(1))
    send({ type: 'setTarget', target: { sharedCluster: true } })
    await waitFor(() => expect(choiceOf('certManager')?.source).toBe(INFRA_SOURCE_REFUSED))
    // The first request answers last, with the refusal gone; it must not undo the newer answer.
    await act(async () => release({ ...emptyOwnership(), suggestions: { certManager: { action: DetectAction.Clear, probe: '' } } }))
    expect(choiceOf('certManager')?.source).toBe(INFRA_SOURCE_REFUSED)
  })

  it('gives the same infrastructure for a ticked checkbox without a scan as for a scan with another release', async () => {
    renderStage({ ownership: () => layoutOwnership() })
    await scanDone()
    await waitFor(() => expect(choiceOf('postgres')?.source).toBe(INFRA_SOURCE_REFUSED))
    const scanned = toProfile(probe.state).infrastructure
    document.body.innerHTML = ''
    renderStage({ ownership: declaredOwnership, target: FILE_ONLY })
    await waitFor(() => expect(choiceOf('postgres')?.source).toBe(INFRA_SOURCE_REFUSED))
    expect(toProfile(probe.state).infrastructure).toEqual(scanned)
  })

  it('unticking the checkbox clears the refused choices only', async () => {
    renderStage({ ownership: declaredOwnership, target: FILE_ONLY, infrastructure: { postgres: { mode: 'external', answers: {} } } })
    await waitFor(() => expect(choiceOf('certManager')?.source).toBe(INFRA_SOURCE_REFUSED))
    expect(choiceOf('postgres')).toEqual({ mode: 'external', answers: {} })
    send({ type: 'setTarget', target: { sharedCluster: false } })
    await waitFor(() => expect(choiceOf('certManager')?.mode ?? '').toBe(''))
    expect(choiceOf('postgres')).toEqual({ mode: 'external', answers: {} })
  })

  it('sends the session scan and the reconfigure confirmation with the render request', async () => {
    const seen = renderStage({ ownership: () => emptyOwnership(), reconfigure: { namespace: NAMESPACE, releaseName: RELEASE } })
    await scanDone()
    await waitFor(() => expect(seen.renders.some((b) => b.scan !== undefined)).toBe(true))
    const last = seen.renders.filter((b) => b.scan !== undefined).at(-1)
    expect(last?.reconfigure).toBe(true)
    expect(last?.scan).toEqual({ reachable: true, probes: layoutScan(CONTEXT).probes })
  })
})
