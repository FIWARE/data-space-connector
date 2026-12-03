/** The session's cluster scan and the one merge of ownership's suggestions into Stage 4's choices (ADR 0028, 0031). */
import type { Dependency } from '../api/infrastructure'
import type { RenderCluster } from '../api/render'
import type { ReleaseRef } from './reducer'
import { DetectAction, type ProbeStatus, type ScanResult, type Suggestion } from '../api/scan'
import { INFRA_SOURCE_DETECTED, INFRA_SOURCE_REFUSED, TargetType, type Answers, type InfraChoice, type Session } from './answers'
import { dependencyHidden } from './infrastructure'
import type { FeatureAnswers } from './foundations'

/** What a scan was taken for; any change makes it stale. `kubeconfig` empty means the default rules. */
export interface ScanKey {
  kubeconfig: string
  context: string
  release: string
  namespace: string
  chart: string
  chartVersion: string
}

/** Where a scan stands; an absent `Session.scan` is idle. */
export const ScanStatus = { Scanning: 'scanning', Done: 'done', Unreachable: 'unreachable', Failed: 'failed' } as const
export type ScanStatus = (typeof ScanStatus)[keyof typeof ScanStatus]

/** The session's last scan. `result` is set once done or unreachable, `error` once the request itself failed. */
export interface ScanState {
  key: ScanKey
  /** The nonce its progress events echo. */
  id: string
  status: ScanStatus
  /** The probes finished so far, in completion order. */
  progress: readonly { probe: string; status: ProbeStatus }[]
  result?: ScanResult
  error?: string
}

/** Why Stage 4 does not scan: no target type yet, a file target, no context, or no release name or namespace to judge
 *  ownership by. */
export const ScanBlocker = { NoTarget: 'noTarget', File: 'file', NoContext: 'noContext', NoRelease: 'noRelease' } as const
export type ScanBlocker = (typeof ScanBlocker)[keyof typeof ScanBlocker]

/** The key a scan of the current Target would have, or why there is none. */
export function scanKeyOf(answers: Answers, session: Session): { key: ScanKey } | { blocker: ScanBlocker } {
  const t = answers.target
  if (t.type === TargetType.File) return { blocker: ScanBlocker.File }
  if (t.type !== TargetType.Cluster) return { blocker: ScanBlocker.NoTarget }
  if (!t.context) return { blocker: ScanBlocker.NoContext }
  if (t.releaseName === '' || t.namespace === '') return { blocker: ScanBlocker.NoRelease }
  return {
    key: {
      kubeconfig: session.kubeconfig ?? '',
      context: t.context,
      release: t.releaseName,
      namespace: t.namespace,
      chart: t.chart,
      chartVersion: t.chartVersion,
    },
  }
}

/** Whether `scan` was taken for `key`. */
export function scannedFor(scan: ScanState | undefined, key: ScanKey): boolean {
  return scan !== undefined && (Object.keys(key) as (keyof ScanKey)[]).every((k) => scan.key[k] === key[k])
}

/** The session slot a scan fills: Stage 4's scan of the target, or Stage 1's names-free lookup of other releases. */
export const ScanSlot = { Scan: 'scan', Lookup: 'lookup' } as const
export type ScanSlot = (typeof ScanSlot)[keyof typeof ScanSlot]

/** The request of a names-free lookup of the Target's cluster, or undefined without a cluster context. The chart only
 *  picks the bundle; a lookup answers for the kubeconfig and context alone (`slotFresh`). */
export function lookupKeyOf(answers: Answers, session: Session): ScanKey | undefined {
  const t = answers.target
  if (t.type !== TargetType.Cluster || !t.context) return undefined
  return { kubeconfig: session.kubeconfig ?? '', context: t.context, release: '', namespace: '', chart: t.chart, chartVersion: t.chartVersion }
}

/** Whether `scan`, held in `slot`, still answers for `key`. */
export function slotFresh(slot: ScanSlot, scan: ScanState | undefined, key: ScanKey): boolean {
  if (slot === ScanSlot.Scan) return scannedFor(scan, key)
  return scan !== undefined && scan.key.kubeconfig === key.kubeconfig && scan.key.context === key.context
}

/** The finished scan of the current Target, or undefined when there is none for its key. */
export function currentScanResult(answers: Answers, session: Session): ScanResult | undefined {
  const key = scanKeyOf(answers, session)
  return 'key' in key && scannedFor(session.scan, key.key) ? session.scan?.result : undefined
}

/** Whether the user confirmed that the scanned release of the current namespace and name is the one being reopened. */
export function reconfiguring(answers: Answers, reconfigure: ReleaseRef | undefined): boolean {
  const { namespace, releaseName } = answers.target
  return reconfigure !== undefined && reconfigure.namespace === namespace && reconfigure.releaseName === releaseName
}

/** What a render checks the cluster rules against: the current Target's scan, else Stage 1's lookup, and the
 *  reconfigure confirmation. The lookup is safe here: refusals and collisions are judged against the Target itself. */
export function renderCluster(answers: Answers, session: Session, reconfigure: ReleaseRef | undefined): RenderCluster {
  const scan = currentScanResult(answers, session) ?? participantsScan(answers, session)?.result
  return { scan, reconfigure: reconfiguring(answers, reconfigure) }
}

/** Whether Stage 4 may apply ownership suggestions: nothing is left to wait for, because the target is File only or
 *  cannot be scanned, or the current key's scan has finished (done, unreachable or failed). */
export function scanSettled(answers: Answers, session: Session): boolean {
  const key = scanKeyOf(answers, session)
  if ('blocker' in key) return true
  return scannedFor(session.scan, key.key) && session.scan?.status !== ScanStatus.Scanning
}

/** The scan Stage 1 lists other releases from: the current Target's finished scan, else the cluster's lookup. */
export function participantsScan(answers: Answers, session: Session): ScanState | undefined {
  const key = scanKeyOf(answers, session)
  if ('key' in key && session.scan?.status === ScanStatus.Done && scannedFor(session.scan, key.key)) return session.scan
  const lookup = lookupKeyOf(answers, session)
  return lookup && slotFresh(ScanSlot.Lookup, session.lookup, lookup) ? session.lookup : undefined
}

/** The ids of the dependencies Stage 4 hides under `answers`' features and exclusions (`dependencyHidden`). */
export function hiddenDependencies(dependencies: readonly Dependency[] = [], answers: FeatureAnswers & Pick<Answers, 'infrastructure'>): string[] {
  return dependencies.filter((d) => dependencyHidden(d, dependencies, answers)).map((d) => d.id)
}

// A detected or a refused choice is the tool's, never the user's: it is reset, replaced and dropped alike.
function isToolChoice(choice: InfraChoice | undefined): choice is InfraChoice {
  return choice?.source === INFRA_SOURCE_DETECTED || choice?.source === INFRA_SOURCE_REFUSED
}

// Without the dependency's list the detect answers are unknown, so only the mode and the source go.
function withoutDetectAnswers(choice: InfraChoice, dep: Dependency | undefined): Record<string, InfraChoice['answers'][string]> {
  const filled = new Set(dep?.detectAnswers ?? [])
  return Object.fromEntries(Object.entries(choice.answers).filter(([q]) => !filled.has(q)))
}

// A reset choice has no mode, no source and no detect answers; undefined when no answer is left.
function resetChoice(choice: InfraChoice, dep: Dependency | undefined): InfraChoice | undefined {
  const answers = withoutDetectAnswers(choice, dep)
  return Object.keys(answers).length === 0 ? undefined : { mode: '', answers }
}

function withChoice(infrastructure: Record<string, InfraChoice>, id: string, choice: InfraChoice | undefined): Record<string, InfraChoice> {
  if (choice) return { ...infrastructure, [id]: choice }
  return Object.fromEntries(Object.entries(infrastructure).filter(([dep]) => dep !== id))
}

/** `infrastructure` with every detected or refused choice `which` selects reset; unchanged when there is none. */
export function resetDetected(
  infrastructure: Record<string, InfraChoice>,
  dependencies: readonly Dependency[] | undefined,
  which: (id: string) => boolean = () => true,
): Record<string, InfraChoice> {
  let out = infrastructure
  for (const [id, choice] of Object.entries(infrastructure)) {
    if (isToolChoice(choice) && which(id)) out = withChoice(out, id, resetChoice(choice, dependencies?.find((d) => d.id === id)))
  }
  return out
}

function sameChoice(a: InfraChoice | undefined, b: InfraChoice | undefined): boolean {
  if (a === undefined || b === undefined) return a === b
  const keys = Object.keys(a.answers)
  return a.mode === b.mode && a.source === b.source && keys.length === Object.keys(b.answers).length && keys.every((k) => a.answers[k] === b.answers[k])
}

function suggested(choice: InfraChoice | undefined, dep: Dependency, s: Suggestion): InfraChoice | undefined {
  // A user's or a loaded choice is never touched; only an unchosen or a tool's one is the suggestion's.
  if (choice && choice.mode !== '' && !isToolChoice(choice)) return choice
  switch (s.action) {
    case DetectAction.Set: {
      if (!s.mode) return choice
      const kept = choice ? withoutDetectAnswers(choice, dep) : {}
      const source = s.refused?.length ? INFRA_SOURCE_REFUSED : INFRA_SOURCE_DETECTED
      return { mode: s.mode, source, answers: { ...kept, ...s.answers } }
    }
    case DetectAction.Clear:
      return isToolChoice(choice) ? resetChoice(choice, dep) : choice
    default:
      return choice
  }
}

/**
 * Merges ownership's suggestions into `infrastructure`: only declared dependencies, never a user's or a loaded choice,
 * and a dependency Stage 4 hides gets no `set` and loses a tool's choice. Unchanged when nothing changes.
 */
export function applyDetection(
  infrastructure: Record<string, InfraChoice>,
  dependencies: readonly Dependency[] | undefined,
  suggestions: Record<string, Suggestion>,
  hidden: readonly string[],
): Record<string, InfraChoice> {
  let out = infrastructure
  for (const dep of dependencies ?? []) {
    const choice = out[dep.id]
    if (hidden.includes(dep.id)) {
      if (isToolChoice(choice)) out = withChoice(out, dep.id, resetChoice(choice, dep))
      continue
    }
    const s = suggestions[dep.id]
    if (!s) continue
    const next = suggested(choice, dep, s)
    if (!sameChoice(choice, next)) out = withChoice(out, dep.id, next)
  }
  return out
}
