/** Stage 1's ownership answer: other releases, collisions and free names for the current target (ADR 0031). */
import { useEffect, useRef, useState } from 'react'
import { fetchOwnership, type Ownership } from '../api/ownership'
import { toProfile } from '../api/profile'
import type { ScanResult } from '../api/scan'
import { useStore } from '../state/context'
import { participantsScan, ScanStatus } from '../state/scan'

/** Pause after the last target edit before ownership is asked again. */
const OWNERSHIP_DEBOUNCE_MS = 300

/** What Stage 1 shows of the ownership judgement; both empty without a finished scan or before the first answer. */
export interface TargetOwnership {
  ownership?: Ownership
  /** Message of the last failed request for the current scan. */
  error?: string
}

/** The ownership answer for the scan Stage 1 lists from. The last answer for that scan stays shown while a request
 *  for edited names is pending, so the list does not flicker on every keystroke. */
export function useTargetOwnership(): TargetOwnership {
  const { state } = useStore()
  const latest = useRef(state)
  const started = useRef(false)
  const scan = participantsScan(state.answers, state.session)
  const result = scan?.status === ScanStatus.Done ? scan.result : undefined
  const { target, role } = state.answers
  // `sharedCluster` only feeds refusals, which Stage 4 shows, so ticking the box asks nothing new here.
  const asked = JSON.stringify([target.namespace, target.releaseName, target.chart, role ?? ''])
  const [answer, setAnswer] = useState<{ result: ScanResult } & TargetOwnership>()

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (!result) return
    const controller = new AbortController()
    const timer = setTimeout(
      () =>
        fetchOwnership(toProfile(latest.current), latest.current.loaded?.sha256, result, controller.signal).then(
          (ownership) => {
            started.current = true
            setAnswer({ result, ownership })
          },
          (e: unknown) => controller.signal.aborted || setAnswer({ result, error: e instanceof Error ? e.message : String(e) }),
        ),
      started.current ? OWNERSHIP_DEBOUNCE_MS : 0,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [result, asked])
  return answer && answer.result === result ? { ownership: answer.ownership, error: answer.error } : {}
}
