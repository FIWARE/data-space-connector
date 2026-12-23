/** S7 Review's Generate action (ADR 0052): writes the export bundle into one directory, asking before it overwrites
 *  the loaded file or replaces foreign files. */
import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { isLoadedSource, samePath } from '../api/generate'
import { loadValues } from '../api/load'
import { dirName, fetchRecent, joinPath } from '../api/profile'
import type { BundleNames } from '../api/render'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { useStore } from '../state/context'
import { ReviewValidation } from './ReviewValidation'
import type { GenerateControl, Outcome } from './useGenerate'
import { useHandGuard } from './useHandGuard'
import {
  BUNDLE_EXISTS_CONFIRM,
  BUNDLE_EXISTS_TEXT,
  BUNDLE_EXISTS_TITLE,
  BUNDLE_FILES_LABEL,
  conflictText,
  FILE_ACTION,
  GENERATE_FAILED,
  GENERATE_HINT,
  GENERATE_NO_DIR,
  GENERATE_UNNAMED,
  GENERATE_UNNAMED_FAILED,
  OPEN_OTHER,
  OPEN_OTHER_INPUT,
  otherDirText,
  OUTPUT_HINT,
  OUTPUT_LABEL,
  OVERWRITE_CANCEL,
  OVERWRITE_CONFIRM,
  OVERWRITE_TITLE,
  overwriteText,
  RETIRED_HEADING,
  unsavedLoadedHint,
  WRITTEN_HEADING,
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

/** What the last write did: each written file with its action, the server's note and the retired keys, or the refusal. */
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
      <p className="gate ready">{WRITTEN_HEADING}</p>
      <ul className="notes" aria-label={WRITTEN_HEADING}>
        {(result.files ?? []).map((file) => (
          <li key={file.path}>
            {FILE_ACTION[file.action]} <code>{file.path}</code>
          </li>
        ))}
      </ul>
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

/** The recent list's default directory, '' until it arrives or when it fails; fetched only when `wanted`. */
function useDefaultDir(wanted: boolean): string {
  const [dir, setDir] = useState('')
  useEffect(() => {
    if (!wanted) return
    const controller = new AbortController()
    fetchRecent(controller.signal).then(
      (recent) => setDir(recent.defaultDir),
      () => undefined,
    )
    return () => controller.abort()
  }, [wanted])
  return dir
}

/** The validation pane with Generate wired: the bundle directory, the names it writes, the questions and the outcome.
 *  `names` come from the Review render; Generate waits for them, so what is shown is what is written. `namesFailed` says that render failed. */
export function ReviewGenerate({ control, names, namesFailed }: { control: GenerateControl; names?: BundleNames; namesFailed?: boolean }) {
  const { state } = useStore()
  const { write, busy, outcome, existing, dismissExisting, typed, setTyped } = control
  const [confirm, setConfirm] = useState<string>()
  const { profilePath } = state
  const loadedSource = state.loaded?.source
  const recentDir = useDefaultDir(!profilePath)
  const dir = typed ?? (profilePath ? dirName(profilePath) : recentDir)
  const otherDir = !!profilePath && dir !== '' && !samePath(dir, dirName(profilePath))
  const notReady = dir.trim() === '' ? GENERATE_NO_DIR : names ? undefined : namesFailed ? GENERATE_UNNAMED_FAILED : GENERATE_UNNAMED

  function generate() {
    if (names && isLoadedSource(joinPath(dir, names.values), profilePath, loadedSource)) setConfirm(dir)
    else void write({ dir })
  }

  return (
    <>
      <ReviewValidation onGenerate={generate} generating={busy} notReady={notReady} />
      <div className="panel">
        <p className="hint">{GENERATE_HINT}</p>
        <label>
          {OUTPUT_LABEL} <input type="text" className="path" value={dir} onChange={(event) => setTyped(event.target.value)} />
        </label>
        <p className="hint">{OUTPUT_HINT}</p>
        {names && (
          <>
            <h4>{BUNDLE_FILES_LABEL}</h4>
            <ul className="notes" aria-label={BUNDLE_FILES_LABEL}>
              {[names.values, names.profile, names.nextSteps].map((name) => (
                <li key={name}>
                  <code>{name}</code>
                </li>
              ))}
            </ul>
          </>
        )}
        {otherDir && profilePath && <p className="info">{otherDirText(profilePath)}</p>}
        {!profilePath && loadedSource && names && <p className="hint">{unsavedLoadedHint(names.values)}</p>}
        {outcome && <OutcomeView outcome={outcome} />}
      </div>
      {confirm !== undefined && names && (
        <ConfirmDialog
          title={OVERWRITE_TITLE}
          cancelLabel={OVERWRITE_CANCEL}
          confirmLabel={OVERWRITE_CONFIRM}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined)
            void write({ dir: confirm })
          }}
        >
          <p>{overwriteText(joinPath(confirm, names.values))}</p>
        </ConfirmDialog>
      )}
      {existing && (
        <ConfirmDialog
          title={BUNDLE_EXISTS_TITLE}
          cancelLabel={OVERWRITE_CANCEL}
          confirmLabel={BUNDLE_EXISTS_CONFIRM}
          onCancel={dismissExisting}
          onConfirm={() => void write({ dir: existing.dir, overwrite: true })}
        >
          <p>{BUNDLE_EXISTS_TEXT}</p>
          <ul className="notes">
            {existing.paths.map((path) => (
              <li key={path}>
                <code>{path}</code>
              </li>
            ))}
          </ul>
        </ConfirmDialog>
      )}
    </>
  )
}
