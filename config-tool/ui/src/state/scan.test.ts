import { describe, expect, it } from 'vitest'
import { emptyAnswers, TargetType, type Answers, type Session } from './answers'
import type { ScanResult } from '../api/scan'
import { participantsScan, renderCluster, ScanStatus, type ScanKey, type ScanState } from './scan'

const KUBECONFIG = '/home/me/.kube/config'
const CONTEXT = 'k3s'
const CHART = 'data-space-connector'
const VERSION = '10.16.0'

const TARGET_KEY: ScanKey = { kubeconfig: KUBECONFIG, context: CONTEXT, release: 'provider', namespace: 'provider', chart: CHART, chartVersion: VERSION }
const LOOKUP_KEY: ScanKey = { ...TARGET_KEY, release: '', namespace: '' }

function scanState(key: ScanKey, status: ScanStatus = ScanStatus.Done): ScanState {
  return { key, id: `${key.context}/${key.namespace}/${key.release}/${status}`, status, progress: [] }
}

function answers(target: Partial<Answers['target']> = {}): Answers {
  const a = emptyAnswers()
  return {
    ...a,
    target: { ...a.target, type: TargetType.Cluster, context: CONTEXT, releaseName: 'provider', namespace: 'provider', chart: CHART, chartVersion: VERSION, ...target },
  }
}

const SCAN = scanState(TARGET_KEY)
const LOOKUP = scanState(LOOKUP_KEY)

describe('participantsScan', () => {
  it.each<[string, Answers, Session, ScanState | undefined]>([
    ['a done current-key scan wins over the lookup', answers(), { kubeconfig: KUBECONFIG, scan: SCAN, lookup: LOOKUP }, SCAN],
    ['a scanning scan falls back to the lookup', answers(), { kubeconfig: KUBECONFIG, scan: scanState(TARGET_KEY, ScanStatus.Scanning), lookup: LOOKUP }, LOOKUP],
    ['an unreachable scan falls back to the lookup', answers(), { kubeconfig: KUBECONFIG, scan: scanState(TARGET_KEY, ScanStatus.Unreachable), lookup: LOOKUP }, LOOKUP],
    ['a scan taken for other names falls back to the lookup', answers(), { kubeconfig: KUBECONFIG, scan: scanState({ ...TARGET_KEY, release: 'consumer' }), lookup: LOOKUP }, LOOKUP],
    ['the lookup alone while the names are empty', answers({ releaseName: '', namespace: '' }), { kubeconfig: KUBECONFIG, scan: SCAN, lookup: LOOKUP }, LOOKUP],
    ['a lookup of another context is ignored', answers(), { kubeconfig: KUBECONFIG, lookup: scanState({ ...LOOKUP_KEY, context: 'prod' }) }, undefined],
    ['a lookup of another kubeconfig is ignored', answers(), { kubeconfig: KUBECONFIG, lookup: scanState({ ...LOOKUP_KEY, kubeconfig: '/other' }) }, undefined],
    ['a lookup for another chart still counts', answers(), { kubeconfig: KUBECONFIG, lookup: scanState({ ...LOOKUP_KEY, chart: 'trust-anchor', chartVersion: '1.3.6' }) }, scanState({ ...LOOKUP_KEY, chart: 'trust-anchor', chartVersion: '1.3.6' })],
    ['a File target gives none', answers({ type: TargetType.File }), { kubeconfig: KUBECONFIG, scan: SCAN, lookup: LOOKUP }, undefined],
    ['a cluster target without a context gives none', answers({ context: '' }), { kubeconfig: KUBECONFIG, scan: SCAN, lookup: LOOKUP }, undefined],
  ])('%s', (_name, a, session, want) => {
    expect(participantsScan(a, session)).toEqual(want)
  })
})

function withResult(state: ScanState): ScanState {
  const result: ScanResult = { reachable: true, context: state.key.context, probes: [], suggestions: {} }
  return { ...state, result }
}

describe('renderCluster', () => {
  const scan = withResult(SCAN)
  const lookup = withResult(LOOKUP)
  it.each<[string, Session, ScanState | undefined]>([
    ['the current-key scan wins over the lookup', { kubeconfig: KUBECONFIG, scan, lookup }, scan],
    ['the lookup stands in without a current-key scan', { kubeconfig: KUBECONFIG, lookup }, lookup],
    ['a scan taken for other names falls back to the lookup', { kubeconfig: KUBECONFIG, scan: withResult(scanState({ ...TARGET_KEY, release: 'consumer' })), lookup }, lookup],
    ['nothing without either', { kubeconfig: KUBECONFIG }, undefined],
  ])('%s', (_name, session, want) => {
    expect(renderCluster(answers(), session, undefined).scan).toBe(want?.result)
  })

  it('confirms reconfiguring only the current namespace and name', () => {
    const session = { kubeconfig: KUBECONFIG }
    expect(renderCluster(answers(), session, { namespace: 'provider', releaseName: 'provider' }).reconfigure).toBe(true)
    expect(renderCluster(answers(), session, { namespace: 'provider', releaseName: 'consumer' }).reconfigure).toBe(false)
  })
})
