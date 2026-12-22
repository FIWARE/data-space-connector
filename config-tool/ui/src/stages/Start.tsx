/** S0 Start: the entry point shown before the chrome. */
import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { ApiError } from '../api/client'
import { loadValues } from '../api/load'
import { fetchRecent, joinPath, openProfile, PATH_HINT, sinceSaved, type RecentEntry } from '../api/profile'
import { DOCUMENTATION_URL, RELEASE_NOTES_URL } from '../links'
import { useStore } from '../state/context'
import { TrialPrerequisites } from './TrialPrerequisites'
import { useHandGuard } from './useHandGuard'

const HTTP_PAYLOAD_TOO_LARGE = 413
/** The server's upload cap (`maxBodyBytes`), in MiB. */
const MAX_UPLOAD_MIB = 8
/** Accessible name of the hidden file input the Open card triggers. */
export const OPEN_INPUT_LABEL = 'values.yaml to open'
/** Accessible name of the Open profile path field. */
export const PROFILE_PATH_LABEL = 'Profile to open'

function loadFailure(name: string, error: unknown): string {
  if (error instanceof ApiError && error.status === HTTP_PAYLOAD_TOO_LARGE) {
    return `Cannot open ${name}: it is larger than ${MAX_UPLOAD_MIB} MiB.`
  }
  return `Cannot open ${name}: ${error instanceof Error ? error.message : String(error)}`
}

/** The Open values.yaml card: uploads the picked file and enters Review with its report; a failure stays on S0.
 *  Unmounting aborts the upload, so a late report never replaces a session started meanwhile. */
function OpenValuesCard({
  busy,
  setBusy,
  setError,
  guard,
}: {
  busy: boolean
  setBusy: (busy: boolean) => void
  setError: (error?: string) => void
  guard: (action: () => void) => Promise<void>
}) {
  const { dispatch } = useStore()
  const input = useRef<HTMLInputElement>(null)
  const upload = useRef<AbortController>()

  useEffect(() => () => upload.current?.abort(), [])

  function pick(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    // Cleared so picking the same file again after a failure fires change again.
    event.target.value = ''
    if (file) void guard(() => void open(file))
  }

  async function open(file: File) {
    const controller = new AbortController()
    upload.current = controller
    setBusy(true)
    setError(undefined)
    try {
      const report = await loadValues(file, { signal: controller.signal })
      if (!controller.signal.aborted) dispatch({ type: 'fileLoaded', report, file })
    } catch (failure) {
      if (controller.signal.aborted) return
      setError(loadFailure(file.name, failure))
      setBusy(false)
    }
  }

  return (
    <>
      <button type="button" className="card" aria-busy={busy} aria-disabled={busy} onClick={() => !busy && input.current?.click()}>
        <h3>📂 Open values.yaml</h3>
        <p>Read an existing file, change it, keep everything it already contains.</p>
        {busy && <p className="hint">Reading…</p>}
      </button>
      <input ref={input} type="file" accept=".yaml,.yml" aria-label={OPEN_INPUT_LABEL} hidden onChange={pick} />
    </>
  )
}

/** Opens a profile by path and enters Review; a failure stays on S0.
 *  Unmounting aborts the request, so a late answer never replaces a session started meanwhile. */
function useOpenProfile(setBusy: (busy: boolean) => void, setError: (error?: string) => void) {
  const { dispatch } = useStore()
  const request = useRef<AbortController>()
  useEffect(() => () => request.current?.abort(), [])
  return async (path: string) => {
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    setBusy(true)
    setError(undefined)
    try {
      const response = await openProfile(path, controller.signal)
      if (!controller.signal.aborted) dispatch({ type: 'profileOpened', path: response.path, profile: response.profile, report: response.report, notes: response.notes, heldAnswers: response.heldAnswers })
    } catch (failure) {
      if (controller.signal.aborted) return
      setError(`Cannot open ${path}: ${failure instanceof Error ? failure.message : String(failure)}`)
      setBusy(false)
    }
  }
}

/** The Open profile card; a click shows the path field below the cards. */
function OpenProfileCard({ busy, onClick }: { busy: boolean; onClick: () => void }) {
  return (
    <button type="button" className="card" aria-busy={busy} aria-disabled={busy} onClick={() => !busy && onClick()}>
      <h3>⟲ Open profile</h3>
      <p>Continue a configuration saved earlier.</p>
    </button>
  )
}

/** The path field the Open profile card shows, prefilled with the default directory.
 *  The prefill follows `initial` until the user types, so a directory that arrives late still lands. */
function OpenProfilePath({ initial, busy, onOpen }: { initial: string; busy: boolean; onOpen: (path: string) => void }) {
  const [typed, setPath] = useState<string>()
  const path = typed ?? initial
  return (
    <form
      className="panel open-path"
      onSubmit={(event) => {
        event.preventDefault()
        if (!busy) onOpen(path.trim())
      }}
    >
      <div className="row">
        <label htmlFor="open-profile-path">{PROFILE_PATH_LABEL}</label>
        <input id="open-profile-path" type="text" value={path} autoFocus spellCheck={false} onChange={(event) => setPath(event.target.value)} />
      </div>
      <p className="hint">{PATH_HINT}</p>
      <div className="actions">
        <button type="submit" className="primary" disabled={busy} aria-busy={busy}>
          Open
        </button>
      </div>
    </form>
  )
}

/** The recent profiles, newest first; a click opens one. */
function Recent({ entries, busy, onOpen }: { entries: readonly RecentEntry[]; busy: boolean; onOpen: (path: string) => void }) {
  if (entries.length === 0) return null
  return (
    <section className="recent" aria-labelledby="recent-title">
      <h2 id="recent-title">Recent</h2>
      <ul>
        {entries.map((entry) => (
          <li key={entry.path}>
            <button type="button" className="link" title={entry.path} disabled={busy} onClick={() => onOpen(entry.path)}>
              {[entry.name, entry.role, entry.chartVersion && `chart ${entry.chartVersion}`, sinceSaved(entry.savedAt)].filter(Boolean).join(' · ')}
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** The Try it locally card; a click shows the prerequisite screen, nothing is fetched yet. */
function TrialCard({ busy, onClick }: { busy: boolean; onClick: () => void }) {
  return (
    <button type="button" className="card" aria-disabled={busy} onClick={() => !busy && onClick()}>
      <h3>⚡ Try it locally</h3>
      <p>A whole data space on this machine: trust anchor, provider and consumer.</p>
    </button>
  )
}

/** S0 Start screen. */
export function Start() {
  const { dispatch } = useStore()
  const [loadError, setLoadError] = useState<string>()
  // A running upload or open would override a new configuration when it lands, so New waits for it.
  const [loading, setLoading] = useState(false)
  const [recent, setRecent] = useState<RecentEntry[]>([])
  const [defaultDir, setDefaultDir] = useState('')
  const [recentNotes, setRecentNotes] = useState<readonly string[]>([])
  const [pathOpen, setPathOpen] = useState(false)
  const [trialOpen, setTrialOpen] = useState(false)
  const openPath = useOpenProfile(setLoading, setLoadError)
  // The server may still hold hand overrides of an earlier page load; opening anything replaces its layer.
  const { guard, dialog, checking } = useHandGuard()
  const open = (path: string) => guard(() => void openPath(path))
  const busy = loading || checking

  useEffect(() => {
    const controller = new AbortController()
    fetchRecent(controller.signal)
      .then((list) => {
        setRecent(list.entries)
        setDefaultDir(list.defaultDir)
        setRecentNotes(list.notes)
      })
      // The list is a shortcut; without it the Open profile path field still works.
      .catch(() => undefined)
    return () => controller.abort()
  }, [])
  if (trialOpen) {
    return (
      <main className="start">
        <TrialPrerequisites onBack={() => setTrialOpen(false)} />
      </main>
    )
  }
  return (
    <main className="start">
      <h1>FIWARE Data Space Connector — Configurator</h1>
      <p className="lede">Configure and install a connector for your organization.</p>
      <div className="cards">
        <button type="button" className="card" aria-disabled={busy} onClick={() => !busy && dispatch({ type: 'newConfiguration' })}>
          <h3>＋ New configuration</h3>
          <p>Start from a role and go through the wizard.</p>
        </button>
        <OpenValuesCard busy={busy} setBusy={setLoading} setError={setLoadError} guard={guard} />
        <OpenProfileCard busy={busy} onClick={() => setPathOpen(true)} />
        <TrialCard busy={busy} onClick={() => setTrialOpen(true)} />
      </div>
      {pathOpen && <OpenProfilePath initial={joinPath(defaultDir, '')} busy={busy} onOpen={(path) => void open(path)} />}
      {loadError && (
        <p className="field-error" role="alert">
          {loadError}
        </p>
      )}
      <Recent entries={recent} busy={busy} onOpen={(path) => void open(path)} />
      {recentNotes.map((note) => (
        <p key={note} className="hint">
          {note}
        </p>
      ))}
      {dialog}
      <p className="links">
        <a href={DOCUMENTATION_URL} target="_blank" rel="noreferrer">
          Documentation ↗
        </a>
        <a href={RELEASE_NOTES_URL} target="_blank" rel="noreferrer">
          Release notes ↗
        </a>
      </p>
    </main>
  )
}
