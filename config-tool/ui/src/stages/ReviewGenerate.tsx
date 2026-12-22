/** S7 Review's Generate action (ADR 0051): saves an unsaved profile, asks before overwriting the loaded file, writes. */
import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { ApiError } from '../api/client'
import { defaultOutput, generateValues, type GenerateResult } from '../api/generate'
import { loadValues } from '../api/load'
import { HTTP_CONFLICT, openProfile, toProfile } from '../api/profile'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { useSave } from '../chrome/saveContext'
import { useStore } from '../state/context'
import { renderCluster } from '../state/scan'
import { ReviewValidation } from './ReviewValidation'
import { useHandGuard } from './useHandGuard'
import {
  GENERATE_CONFLICT,
  GENERATE_FAILED,
  OPEN_OTHER,
  OPEN_OTHER_INPUT,
  OUTPUT_HINT,
  OUTPUT_LABEL,
  OVERWRITE_CANCEL,
  OVERWRITE_CONFIRM,
  OVERWRITE_TITLE,
  overwriteText,
  PROFILE_REPOINTED,
  RETIRED_HEADING,
  writtenText,
} from './validationText'

/** What the last write did: its result, or why it failed and whether another existing file was in the way. */
type Outcome = { result: GenerateResult } | { error: string; conflict: boolean }

/** A write waiting for the overwrite question. */
interface Pending {
  profilePath: string
  output: string
}

/** The write itself. With `profileUpdated` the session follows the repointed profile; the load report of the written
 *  file is re-read by opening the profile, and without it the held report is pointed at the file (ADR 0051 § 6). */
function useWrite(): { write: (pending: Pending) => Promise<void>; busy: boolean; outcome?: Outcome } {
  const { state, dispatch } = useStore()
  const latest = useRef(state)
  const [busy, setBusy] = useState(false)
  const [outcome, setOutcome] = useState<Outcome>()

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
        const report = await openProfile(profilePath).then(
          (opened) => opened.report,
          () => undefined,
        )
        dispatch({ type: 'valuesGenerated', profile: result.profile, sourceSha256: result.sourceSha256, report })
      }
      setOutcome({ result })
    } catch (failure) {
      const conflict = failure instanceof ApiError && failure.status === HTTP_CONFLICT
      setOutcome({ error: failure instanceof Error ? failure.message : String(failure), conflict })
    } finally {
      setBusy(false)
    }
  }

  return { write, busy, outcome }
}

/** Opens another existing values file in place of the session, as Start's *Open values.yaml* does. */
function OpenOther() {
  const { dispatch } = useStore()
  const { guard, dialog, checking } = useHandGuard()
  const input = useRef<HTMLInputElement>(null)
  const [error, setError] = useState<string>()

  function pick(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) return
    void guard(() => {
      setError(undefined)
      loadValues(file).then(
        (report) => dispatch({ type: 'fileLoaded', report, file }),
        (failure: Error) => setError(failure.message),
      )
    })
  }

  return (
    <>
      <button type="button" className="sec" disabled={checking} onClick={() => input.current?.click()}>
        {OPEN_OTHER}
      </button>
      <input ref={input} type="file" accept=".yaml,.yml" aria-label={OPEN_OTHER_INPUT} hidden onChange={pick} />
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {dialog}
    </>
  )
}

/** What the last write did: the written path and the server's note, or the refusal. */
function OutcomeView({ outcome }: { outcome: Outcome }) {
  if ('error' in outcome) {
    return (
      <div role="alert">
        <p className="field-error">
          {GENERATE_FAILED}: {outcome.error}
        </p>
        {outcome.conflict && (
          <>
            <p>{GENERATE_CONFLICT}</p>
            <OpenOther />
          </>
        )}
      </div>
    )
  }
  const { result } = outcome
  return (
    <div role="status">
      <p className="gate ready">
        {writtenText(result.path)} {result.profileUpdated && PROFILE_REPOINTED}
      </p>
      {result.note && <p className="info">{result.note}</p>}
      {result.retired.length > 0 && (
        <>
          <h4>{RETIRED_HEADING}</h4>
          <ul className="notes">
            {result.retired.map((path) => (
              <li key={path}>
                <code>{path}</code>
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  )
}

/** The validation pane with Generate wired: the output path, the overwrite question and what the write did. */
export function ReviewGenerate() {
  const { state } = useStore()
  const { saveThen, saved } = useSave()
  const { write, busy, outcome } = useWrite()
  const [typed, setTyped] = useState<string>()
  const [confirm, setConfirm] = useState<Pending>()
  const loadedSource = state.loaded?.source

  function proceed(profilePath: string) {
    const output = typed ?? defaultOutput(profilePath, loadedSource)
    if (loadedSource && output === defaultOutput(profilePath, loadedSource)) setConfirm({ profilePath, output })
    else void write({ profilePath, output })
  }

  function generate() {
    if (state.profilePath && saved) proceed(state.profilePath)
    else saveThen(proceed)
  }

  return (
    <>
      <ReviewValidation onGenerate={generate} generating={busy} />
      <div className="panel">
        <label>
          {OUTPUT_LABEL}{' '}
          <input type="text" className="path" value={typed ?? defaultOutput(state.profilePath, loadedSource)} onChange={(event) => setTyped(event.target.value)} />
        </label>
        <p className="hint">{OUTPUT_HINT}</p>
        {outcome && <OutcomeView outcome={outcome} />}
      </div>
      {confirm && (
        <ConfirmDialog
          title={OVERWRITE_TITLE}
          cancelLabel={OVERWRITE_CANCEL}
          confirmLabel={OVERWRITE_CONFIRM}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined)
            void write(confirm)
          }}
        >
          <p>{overwriteText(confirm.output)}</p>
        </ConfirmDialog>
      )}
    </>
  )
}
