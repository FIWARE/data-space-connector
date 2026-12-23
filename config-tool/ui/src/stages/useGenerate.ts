/** Review's Generate state, held by Review itself: a write that loads the written file switches Review's layout and
 *  remounts the pane, and the outcome and the typed directory must survive that. */
import { useEffect, useRef, useState } from 'react'
import { ApiError } from '../api/client'
import { generateBundle, REASON_BUNDLE_EXISTS, REASON_OUTPUT_EXISTS, type GenerateResult } from '../api/generate'
import { HTTP_CONFLICT, openProfile, toProfile } from '../api/profile'
import { useSave } from '../chrome/saveContext'
import { useStore } from '../state/context'
import { renderCluster } from '../state/scan'

/** What the last write did: its result, or why it failed; `conflict` holds the session's profile path when another
 *  existing values file was in the way, so Open can say the configuration stays there. */
export type Outcome = { result: GenerateResult } | { error: string; conflict?: string }

/** A bundle write: the directory, and whether foreign files there may be replaced. */
export interface Pending {
  dir: string
  overwrite?: boolean
}

/** A bundle-exists refusal waiting for Replace: the directory and every file a retry would replace. */
export interface Existing {
  dir: string
  paths: string[]
}

/** What ReviewGenerate drives: the write, its outcome, a refusal awaiting Replace, and the directory the user typed
 *  (undefined: the default). */
export interface GenerateControl {
  write: (pending: Pending) => Promise<void>
  busy: boolean
  outcome?: Outcome
  existing?: Existing
  dismissExisting: () => void
  typed?: string
  setTyped: (dir: string) => void
}

/** The write itself. The session follows the profile the bundle wrote, which a save-as moves to the new directory;
 *  the load report of the written values is re-read by opening that profile (ADR 0052). */
export function useGenerate(): GenerateControl {
  const { state, dispatch } = useStore()
  const { recordSaved } = useSave()
  const latest = useRef(state)
  const [busy, setBusy] = useState(false)
  const [outcome, setOutcome] = useState<Outcome>()
  const [existing, setExisting] = useState<Existing>()
  const [typed, setTyped] = useState<string>()

  useEffect(() => {
    latest.current = state
  }, [state])

  async function write({ dir, overwrite }: Pending) {
    const current = latest.current
    setBusy(true)
    setOutcome(undefined)
    setExisting(undefined)
    try {
      const result = await generateBundle({
        profile: toProfile(current),
        sourceSha256: current.loaded?.sha256,
        profilePath: current.profilePath,
        dir,
        overwrite,
        cluster: renderCluster(current.answers, current.session, current.reconfigure),
      })
      const path = result.profilePath
      if (path && result.profile && result.sourceSha256) {
        const opened = await openProfile(path).catch(() => undefined)
        const { profile, sourceSha256 } = result
        dispatch({ type: 'valuesGenerated', path, profile, sourceSha256, report: opened?.report, heldAnswers: opened?.heldAnswers })
        // The server wrote the profile it was sent, so the chrome must not call it unsaved because the load moved.
        recordSaved(path, current)
      }
      setOutcome({ result })
    } catch (failure) {
      const reason = failure instanceof ApiError && failure.status === HTTP_CONFLICT ? failure.detail.reason : undefined
      if (reason === REASON_BUNDLE_EXISTS && !overwrite && failure instanceof ApiError) {
        setExisting({ dir, paths: failure.detail.paths ?? [] })
        return
      }
      // Only this refusal is resolved by opening the file; a changed or foreign source needs the same file reloaded.
      const conflict = reason === REASON_OUTPUT_EXISTS ? current.profilePath : undefined
      setOutcome({ error: failure instanceof Error ? failure.message : String(failure), conflict })
    } finally {
      setBusy(false)
    }
  }

  return { write, busy, outcome, existing, dismissExisting: () => setExisting(undefined), typed, setTyped }
}
