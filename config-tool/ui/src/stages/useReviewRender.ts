/** The render Review's sections read: hand-set answers and findings of the current answers. */
import { useEffect, useRef, useState } from 'react'
import { toProfile } from '../api/profile'
import { fetchRender, type RenderResult } from '../api/render'
import { useStore } from '../state/context'
import { answerErrors, reservedRefs } from '../state/foundations'
import { renderCluster } from '../state/scan'

/** A Review render: its result, or why it failed. */
export interface ReviewRender {
  result?: RenderResult
  error?: string
}

/** The render of the current answers; none while there is no answer, one is invalid or `enabled` is false.
 *  delayMs waits that long after the last edit, so a field typed into does not send a render per keystroke. */
export function useReviewRender(delayMs = 0, enabled = true): ReviewRender {
  const { state } = useStore()
  const values = state.answers.values
  const sha = state.loaded?.sha256
  // An override edit changes the render server-side, so it refetches too.
  const revision = state.overridesRevision
  // The header of `values` names the saved profile, so a save under a new path refetches the preview.
  const profilePath = state.profilePath
  // Reserved refs and the bundle names (release name) come from the target.
  const target = state.answers.target
  const { scan, reconfigure } = renderCluster(state.answers, state.session, state.reconfigure)
  const latest = useRef(state)
  const [result, setResult] = useState<ReviewRender>({})
  const skip = !enabled || Object.keys(values).length === 0 || Object.keys(answerErrors(values, state.foundations, reservedRefs(state.answers.target))).length > 0

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (skip) return
    const controller = new AbortController()
    const timer = setTimeout(
      () =>
        fetchRender(toProfile(latest.current), sha, controller.signal, { scan, reconfigure, profilePath }).then(
          (r) => setResult({ result: r }),
          (err: Error) => controller.signal.aborted || setResult({ error: err.message }),
        ),
      delayMs,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [values, target, sha, revision, scan, reconfigure, profilePath, skip, delayMs])
  return skip ? {} : result
}
