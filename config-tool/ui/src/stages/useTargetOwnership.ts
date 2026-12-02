/** Stage 1's ownership answer: other releases, collisions and free names for the current target (ADR 0031). */
import { useEffect, useRef, useState } from 'react'
import { fetchOwnership, type Ownership } from '../api/ownership'
import { toProfile } from '../api/profile'
import type { ScanResult } from '../api/scan'
import { useStore } from '../state/context'
import { participantsScan, ScanStatus } from '../state/scan'
import type { Target } from '../state/answers'
import { MSG_REQUIRED, TargetField, validateTarget } from '../state/target'
import { RENDER_DEBOUNCE_MS } from './debounce'

/** Whether a typed namespace or release name is not yet a valid label; the server would refuse the profile. An empty
 *  one is fine: the names-free lookup asks with both empty. */
function namesInvalid(target: Target): boolean {
  return validateTarget(target).some(
    (e) => (e.field === TargetField.Namespace || e.field === TargetField.ReleaseName) && e.message !== MSG_REQUIRED,
  )
}

/** o without the collisions and free names judged for other names. */
function stale(o: Ownership): Ownership {
  return { ...o, collisions: [], freeTarget: null }
}

/** What Stage 1 shows of the ownership judgement; both empty without a finished scan or before the first answer. */
export interface TargetOwnership {
  ownership?: Ownership
  /** Message of the last failed request for the current scan. */
  error?: string
}

/** The ownership answer for the scan Stage 1 lists from. While a request for edited names is pending, skipped because
 *  a name is half-typed, or failed, the last answer for that scan keeps its release list, so it does not flicker, but
 *  drops the collisions and free names judged for the old names. */
export function useTargetOwnership(): TargetOwnership {
  const { state } = useStore()
  const latest = useRef(state)
  const started = useRef(false)
  const scan = participantsScan(state.answers, state.session)
  const result = scan?.status === ScanStatus.Done ? scan.result : undefined
  const { target, role } = state.answers
  // `sharedCluster` only feeds refusals, which Stage 4 shows, so ticking the box asks nothing new here.
  const asked = JSON.stringify([target.namespace, target.releaseName, target.chart, role ?? ''])
  const invalid = namesInvalid(target)
  const [answer, setAnswer] = useState<{ result: ScanResult; asked: string } & TargetOwnership>()

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (!result || invalid) return
    const controller = new AbortController()
    const timer = setTimeout(
      () =>
        fetchOwnership(toProfile(latest.current), latest.current.loaded?.sha256, result, controller.signal).then(
          (ownership) => {
            started.current = true
            setAnswer({ result, asked, ownership })
          },
          (e: unknown) =>
            controller.signal.aborted ||
            setAnswer((prev) => ({
              result,
              asked,
              ownership: prev?.result === result && prev.ownership ? stale(prev.ownership) : undefined,
              error: e instanceof Error ? e.message : String(e),
            })),
        ),
      started.current ? RENDER_DEBOUNCE_MS : 0,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [result, asked, invalid])
  if (!answer || answer.result !== result) return {}
  const { ownership, error } = answer
  if (answer.asked === asked || !ownership) return { ownership, error }
  return { ownership: stale(ownership), error }
}
