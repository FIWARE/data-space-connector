/** Keeps the Stage 6 pages of the current profile in the store: the rail lists them whether or not Stage 6 is shown. */
import { useEffect, useRef } from 'react'
import { fetchPages } from '../api/configuration'
import { toProfile } from '../api/profile'
import { useStore } from '../state/context'
import { RENDER_DEBOUNCE_MS } from '../stages/debounce'

/** Re-fetches the pages (debounced) whenever the answers or the overrides change once the questions are loaded. A response older than
 *  the latest request is dropped; a failed one records its error and keeps the last pages, which `currentPage` re-judges
 *  against each edit. */
export function useConfigurationPages(): void {
  const { state, dispatch } = useStore()
  const latest = useRef(state)
  const started = useRef(false)
  const sequence = useRef(0)
  const { answers, questions } = state
  const sha = state.loaded?.sha256
  const revision = state.overridesRevision

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (!questions) return
    const request = ++sequence.current
    const controller = new AbortController()
    const timer = setTimeout(
      () =>
        fetchPages(toProfile(latest.current), sha, controller.signal).then(
          (result) => {
            if (request !== sequence.current || controller.signal.aborted) return
            started.current = true
            dispatch({ type: 'pagesLoaded', pages: result.pages, serviceHosts: result.serviceHosts })
          },
          (err: Error) => {
            if (request !== sequence.current || controller.signal.aborted) return
            dispatch({ type: 'pagesFailed', message: err.message })
          },
        ),
      started.current ? RENDER_DEBOUNCE_MS : 0,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [answers, questions, sha, revision, dispatch])
}
