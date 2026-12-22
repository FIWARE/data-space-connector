/** Review's Generate state, held by Review itself: a write that loads the written file switches Review's layout and
 *  remounts the pane, and the outcome and the typed path must survive that. */
import { useEffect, useRef, useState } from 'react'
import { ApiError } from '../api/client'
import { generateValues, REASON_OUTPUT_EXISTS, type GenerateResult } from '../api/generate'
import { HTTP_CONFLICT, openProfile, toProfile } from '../api/profile'
import { useSave } from '../chrome/saveContext'
import { useStore } from '../state/context'
import { renderCluster } from '../state/scan'

/** What the last write did: its result, or why it failed; `conflict` holds the saved profile's path when another
 *  existing file was in the way, so Open can say the configuration stays there. */
export type Outcome = { result: GenerateResult } | { error: string; conflict?: string }

/** A write waiting for the overwrite question. */
export interface Pending {
  profilePath: string
  output: string
}

/** What ReviewGenerate drives: the write, its outcome, and the output path the user typed (undefined: the default). */
export interface GenerateControl {
  write: (pending: Pending) => Promise<void>
  busy: boolean
  outcome?: Outcome
  typed?: string
  setTyped: (path: string) => void
}

/** The write itself. With `profileUpdated` the session follows the repointed profile; the load report of the written
 *  file is re-read by opening the profile, and without it the held report is pointed at the file (ADR 0051 § 6). */
export function useGenerate(): GenerateControl {
  const { state, dispatch } = useStore()
  const { recordSaved } = useSave()
  const latest = useRef(state)
  const [busy, setBusy] = useState(false)
  const [outcome, setOutcome] = useState<Outcome>()
  const [typed, setTyped] = useState<string>()

  useEffect(() => {
    latest.current = state
  }, [state])

  async function write({ profilePath, output }: Pending) {
    const current = latest.current
    setBusy(true)
    setOutcome(undefined)
    try {
      const result = await generateValues({
        profile: toProfile(current),
        sourceSha256: current.loaded?.sha256,
        profilePath,
        output,
        cluster: renderCluster(current.answers, current.session, current.reconfigure),
      })
      if (result.profileUpdated && result.profile && result.sourceSha256) {
        const opened = await openProfile(profilePath).catch(() => undefined)
        const { profile, sourceSha256 } = result
        dispatch({ type: 'valuesGenerated', profile, sourceSha256, report: opened?.report, heldAnswers: opened?.heldAnswers })
        // The server wrote the profile it was sent, so the chrome must not call it unsaved because the load moved.
        recordSaved(profilePath, current)
      }
      setOutcome({ result })
    } catch (failure) {
      // Only this refusal is resolved by opening the file; a changed or foreign source needs the same file reloaded.
      const conflict = failure instanceof ApiError && failure.status === HTTP_CONFLICT && failure.detail.reason === REASON_OUTPUT_EXISTS
      setOutcome({ error: failure instanceof Error ? failure.message : String(failure), conflict: conflict ? profilePath : undefined })
    } finally {
      setBusy(false)
    }
  }

  return { write, busy, outcome, typed, setTyped }
}
