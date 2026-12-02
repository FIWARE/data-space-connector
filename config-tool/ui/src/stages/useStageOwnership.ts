/** Stage 4's ownership answer: refused cluster-wide dependencies and the suggestions that select `cluster` (ADR 0031). */
import { useEffect, useRef, useState } from 'react'
import { fetchOwnership, type Ownership } from '../api/ownership'
import { toProfile } from '../api/profile'
import { useStore } from '../state/context'
import { currentScanResult, hiddenDependencies, scanSettled } from '../state/scan'
import { RENDER_DEBOUNCE_MS } from './Foundations'

/** The ownership of the current profile and scan, re-fetched (debounced) whenever either changes. Its suggestions are
 *  applied only to a settled scan, and a response older than the latest request is dropped. A failed request shows
 *  nothing refused: the judgement never blocks the stage, the render's findings do. */
export function useStageOwnership(): Ownership | undefined {
  const { state, dispatch } = useStore()
  const latest = useRef(state)
  const started = useRef(false)
  const sequence = useRef(0)
  const [ownership, setOwnership] = useState<Ownership>()
  const { answers, dependencies } = state
  const scan = currentScanResult(answers, state.session)
  const settled = scanSettled(answers, state.session)
  const sha = state.loaded?.sha256

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (!dependencies) return
    const request = ++sequence.current
    const controller = new AbortController()
    const fresh = () => request === sequence.current && !controller.signal.aborted
    const timer = setTimeout(
      () =>
        fetchOwnership(toProfile(latest.current), sha, scan, controller.signal).then(
          (answer) => {
            if (!fresh()) return
            started.current = true
            setOwnership(answer)
            // A scan still running, or not yet started for this target, would clear every refused choice meanwhile.
            if (!settled) return
            dispatch({ type: 'applyDetection', suggestions: answer.suggestions, hidden: hiddenDependencies(dependencies, latest.current.answers) })
          },
          () => fresh() && setOwnership(undefined),
        ),
      started.current ? RENDER_DEBOUNCE_MS : 0,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [answers, sha, scan, settled, dependencies, dispatch])
  return ownership
}
