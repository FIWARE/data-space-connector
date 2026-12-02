/** Stage 1's ownership answer: other releases, collisions and free names for the current target (ADR 0031). */
import { useEffect, useRef, useState } from 'react'
import { fetchOwnership, type Ownership } from '../api/ownership'
import { toProfile } from '../api/profile'
import type { ScanResult } from '../api/scan'
import { useStore } from '../state/context'
import { participantsScan, ScanStatus } from '../state/scan'

/** Pause after the last target edit before ownership is asked again. */
const OWNERSHIP_DEBOUNCE_MS = 300

/** The ownership answer for the current target and the scan Stage 1 lists from; undefined without a finished scan,
 *  while the first answer is pending, or when the request failed. */
export function useTargetOwnership(): Ownership | undefined {
  const { state } = useStore()
  const latest = useRef(state)
  const started = useRef(false)
  const scan = participantsScan(state.answers, state.session)
  const result = scan?.status === ScanStatus.Done ? scan.result : undefined
  const { target, role } = state.answers
  const asked = JSON.stringify([target.namespace, target.releaseName, target.chart, target.sharedCluster ?? false, role ?? ''])
  const [answer, setAnswer] = useState<{ result: ScanResult; asked: string; ownership: Ownership }>()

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
            setAnswer({ result, asked, ownership })
          },
          () => controller.signal.aborted || setAnswer(undefined),
        ),
      started.current ? OWNERSHIP_DEBOUNCE_MS : 0,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [result, asked])
  return answer && answer.result === result && answer.asked === asked ? answer.ownership : undefined
}
