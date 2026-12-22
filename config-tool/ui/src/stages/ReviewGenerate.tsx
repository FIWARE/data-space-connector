/** S7 Review's Generate action (ADR 0051): saves an unsaved profile, asks before overwriting the loaded file, writes. */
import { useRef, useState, type ChangeEvent } from 'react'
import { defaultOutput, isLoadedSource } from '../api/generate'
import { loadValues } from '../api/load'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { useSave } from '../chrome/saveContext'
import { useStore } from '../state/context'
import { ReviewValidation } from './ReviewValidation'
import type { GenerateControl, Outcome, Pending } from './useGenerate'
import { useHandGuard } from './useHandGuard'
import {
  conflictText,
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
            <p>{conflictText(outcome.conflict)}</p>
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
export function ReviewGenerate({ control }: { control: GenerateControl }) {
  const { state } = useStore()
  const { saveThen, saved } = useSave()
  const { write, busy, outcome, typed, setTyped } = control
  const [confirm, setConfirm] = useState<Pending>()
  const loadedSource = state.loaded?.source

  function proceed(profilePath: string) {
    const output = typed ?? defaultOutput(profilePath, loadedSource)
    if (isLoadedSource(output, profilePath, loadedSource)) setConfirm({ profilePath, output })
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
