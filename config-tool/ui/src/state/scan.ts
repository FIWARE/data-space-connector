/** The session's cluster scan and the one merge of its suggestions into Stage 4's choices (ADR 0028 decision 7). */
import type { Dependency } from '../api/infrastructure'
import { DetectAction, type ProbeStatus, type ScanResult, type Suggestion } from '../api/scan'
import { INFRA_SOURCE_DETECTED, TargetType, type Answers, type InfraChoice, type Session } from './answers'
import { dependencyHidden } from './infrastructure'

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

/** The finished scan of the current Target, or undefined when there is none for its key. */
export function currentScanResult(answers: Answers, session: Session): ScanResult | undefined {
  const key = scanKeyOf(answers, session)
  return 'key' in key && scannedFor(session.scan, key.key) ? session.scan?.result : undefined
}

/** The ids of the dependencies Stage 4 hides under `answers`' features and exclusions (`dependencyHidden`). */
export function hiddenDependencies(dependencies: readonly Dependency[] = [], answers: Pick<Answers, 'role' | 'features' | 'infrastructure'>): string[] {
  return dependencies.filter((d) => dependencyHidden(d, dependencies, answers)).map((d) => d.id)
}

function isDetected(choice: InfraChoice | undefined): choice is InfraChoice {
  return choice?.source === INFRA_SOURCE_DETECTED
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

/** `infrastructure` with every detected choice `which` selects reset; unchanged when there is none. */
export function resetDetected(
  infrastructure: Record<string, InfraChoice>,
  dependencies: readonly Dependency[] | undefined,
  which: (id: string) => boolean = () => true,
): Record<string, InfraChoice> {
  let out = infrastructure
  for (const [id, choice] of Object.entries(infrastructure)) {
    if (isDetected(choice) && which(id)) out = withChoice(out, id, resetChoice(choice, dependencies?.find((d) => d.id === id)))
  }
  return out
}

function sameChoice(a: InfraChoice | undefined, b: InfraChoice | undefined): boolean {
  if (a === undefined || b === undefined) return a === b
  const keys = Object.keys(a.answers)
  return a.mode === b.mode && a.source === b.source && keys.length === Object.keys(b.answers).length && keys.every((k) => a.answers[k] === b.answers[k])
}

function suggested(choice: InfraChoice | undefined, dep: Dependency, s: Suggestion): InfraChoice | undefined {
  // A user's or a loaded choice is never touched; only an unchosen or a detected one is detection's.
  if (choice && choice.mode !== '' && !isDetected(choice)) return choice
  switch (s.action) {
    case DetectAction.Set: {
      if (!s.mode) return choice
      const kept = choice ? withoutDetectAnswers(choice, dep) : {}
      return { mode: s.mode, source: INFRA_SOURCE_DETECTED, answers: { ...kept, ...s.answers } }
    }
    case DetectAction.Clear:
      return isDetected(choice) ? resetChoice(choice, dep) : choice
    default:
      return choice
  }
}

/**
 * Merges a scan's suggestions into `infrastructure`: only declared dependencies, never a user's or a loaded choice, and
 * a dependency Stage 4 hides gets no `set` and loses a detected choice. Unchanged when nothing changes.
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
      if (isDetected(choice)) out = withChoice(out, dep.id, resetChoice(choice, dep))
      continue
    }
    const s = suggestions[dep.id]
    if (!s) continue
    const next = suggested(choice, dep, s)
    if (!sameChoice(choice, next)) out = withChoice(out, dep.id, next)
  }
  return out
}
