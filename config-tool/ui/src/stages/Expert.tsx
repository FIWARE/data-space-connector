/** The Expert view: outside the journey, it covers the current stage until the next stage jump. */
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fetchExpert, isStale, saveExpert, validateText, type ExpertSave, type ExpertText } from '../api/expert'
import { refusalOf, replacesLayer } from '../api/overrides'
import { toProfile } from '../api/profile'
import type { Finding } from '../api/render'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { useStore } from '../state/context'
import { carriedOverCount } from '../state/report'
import { refusalText, REPLACE_CANCEL, REPLACE_CONFIRM, REPLACE_TEXT, REPLACE_TITLE } from './advancedText'
import { findingMessage, focusedLine, keyedMessage, lineMarks, ownedLines, type LineMark } from './expertMarks'
import {
  EDITOR_HEADING,
  EDITOR_HINT,
  EDITOR_LABEL,
  HAND_HEADING,
  lineSeparator,
  loadErrorText,
  LOADING_TEXT,
  NOTHING_CHANGED,
  nothingChanged,
  refusalLine,
  RELOAD_LABEL,
  REMOVED_HEADING,
  RERENDERED_HEADING,
  SAVE_LABEL,
  STALE_TEXT,
  UNPLACED_HEADING,
  VALIDATE_LABEL,
  validateSummary,
} from './expertText'
import { Overrides } from './Overrides'

const SCHEMA_SEVERITY = 'error'
/** A line no text has, so the editor clears a focus whose key it cannot place. */
const NO_LINE = 0

// CodeMirror is most of the bundle and only this view needs it, so it loads in its own chunk on first open.
const YamlEditor = lazy(() => import('./YamlEditor').then((m) => ({ default: m.YamlEditor })))

/** The editor's opened file; `revision` remounts the editor whenever another text is opened. */
interface Opened {
  file: ExpertText
  revision: number
}

/** The Expert YAML editor over the composed file, then the overrides carried over from the loaded file. */
export function Expert() {
  const { state } = useStore()
  const report = state.loaded
  return (
    <section>
      <h1>Expert</h1>
      <p className="lede">Keys the tool does not own, and the raw YAML.</p>
      <ExpertEditor />
      {report && (
        <div className="panel">
          <h3>Overrides ({carriedOverCount(report)})</h3>
          <p className="hint">
            From {report.source}. They are kept verbatim and written back in place; no answer you give changes them.
          </p>
          <Overrides report={report} />
        </div>
      )}
    </section>
  )
}

/** Loads the composed file once per open, and saves the edited text as the new overrides layer (ADR 0047, Decision 4). */
function ExpertEditor() {
  const { state, dispatch } = useStore()
  const latest = useRef(state)
  const sha = state.loaded?.sha256
  const root = state.loaded?.root ?? ''
  const [opened, setOpened] = useState<Opened>()
  const [loadError, setLoadError] = useState<string>()
  const draft = useRef('')
  const [saved, setSaved] = useState<ExpertSave>()
  const [stale, setStale] = useState(false)
  const [refusal, setRefusal] = useState<string>()
  const [confirm, setConfirm] = useState(false)
  const [validated, setValidated] = useState<{ summary: string; marks: LineMark[]; unplaced: LineMark[] }>()
  const [busy, setBusy] = useState(false)
  const [reloads, setReloads] = useState(0)

  useEffect(() => {
    latest.current = state
  }, [state])

  function open(file: ExpertText) {
    draft.current = file.text
    setOpened((o) => ({ file, revision: (o?.revision ?? 0) + 1 }))
    setValidated(undefined)
  }

  // The editor holds the user's draft, so the file is composed once per open (and per loaded file); a save over a
  // file that changed since is a 409.
  useEffect(() => {
    const controller = new AbortController()
    fetchExpert(toProfile(latest.current), sha, controller.signal).then(
      (file) => {
        if (controller.signal.aborted) return
        draft.current = file.text
        setOpened((o) => ({ file, revision: (o?.revision ?? 0) + 1 }))
      },
      (err: Error) => controller.signal.aborted || setLoadError(err.message),
    )
    return () => controller.abort()
  }, [sha, reloads])

  async function save(replaceLoaded = false) {
    if (!opened) return
    setBusy(true)
    setRefusal(undefined)
    setStale(false)
    setSaved(undefined)
    try {
      const result = await saveExpert({
        profile: toProfile(latest.current),
        sourceSha256: sha,
        text: draft.current,
        baseSha256: opened.file.sha256,
        replaceLoaded: replaceLoaded || undefined,
      })
      setSaved(result)
      open(result)
      dispatch({ type: 'overridesChanged' })
    } catch (err) {
      if (replacesLayer(err)) setConfirm(true)
      else if (isStale(err)) setStale(true)
      else {
        const r = refusalOf(err)
        setRefusal(r ? refusalLine(r.path, refusalText(r.reason, r.message)) : (err as Error).message)
      }
    } finally {
      setBusy(false)
    }
  }

  async function validate() {
    const { chart, chartVersion } = latest.current.answers.target
    setBusy(true)
    try {
      const text = draft.current
      const result = await validateText(text, chart, chartVersion, root)
      // An error on a key the text does not hold (a chart default) has line 0, so it is listed instead of marked.
      const { marks, unplaced } = lineMarks(
        result.errors.map((e) => ({ line: e.line, severity: SCHEMA_SEVERITY, message: keyedMessage(e.path, e.message) })),
        text.split(lineSeparator(text)).length,
      )
      setValidated({ summary: validateSummary(result.schemaVersion, result.errors.length, unplaced.length), marks, unplaced })
    } catch (err) {
      setValidated({ summary: (err as Error).message, marks: [], unplaced: [] })
    } finally {
      setBusy(false)
    }
  }

  const focusDone = useCallback(() => dispatch({ type: 'expertFocusDone' }), [dispatch])

  function reload() {
    setStale(false)
    setLoadError(undefined)
    setValidated(undefined)
    setReloads((n) => n + 1)
  }

  const file = opened?.file
  // The marks' lines belong to the opened text; CodeMirror maps them through edits, so they must change only when
  // another file opens, or a re-render (busy, refusal) would put them back on their opened lines.
  const { owned, placed } = useMemo(() => {
    if (!file) return { owned: [], placed: { marks: [], unplaced: [] } }
    const lineCount = file.text.split(lineSeparator(file.text)).length
    return { owned: ownedLines(file.owned, lineCount), placed: lineMarks(file.findings, lineCount) }
  }, [file])
  const focus = state.expertFocus
  const focusLine = file && focus ? (focusedLine(focus, file.owned, file.findings) ?? NO_LINE) : undefined
  return (
    <div className="panel">
      <h3>{EDITOR_HEADING}</h3>
      <p className="hint">{EDITOR_HINT}</p>
      {loadError && (
        <p className="field-error" role="alert">
          {loadErrorText(loadError)}{' '}
          <button type="button" className="link" onClick={reload}>
            {RELOAD_LABEL}
          </button>
        </p>
      )}
      {!file && !loadError && <p className="hint">{LOADING_TEXT}</p>}
      {file && opened && (
        <>
          <Suspense fallback={<p className="hint">{LOADING_TEXT}</p>}>
            <YamlEditor
              key={opened.revision}
              initial={file.text}
              owned={owned}
              marks={validated?.marks ?? placed.marks}
              label={EDITOR_LABEL}
              onChange={(text) => (draft.current = text)}
              focusLine={focusLine}
              onFocused={focusDone}
            />
          </Suspense>
          <div className="editor-actions">
            <button type="button" disabled={busy} onClick={() => void save()}>
              {SAVE_LABEL}
            </button>
            <button type="button" className="sec" disabled={busy} onClick={() => void validate()}>
              {VALIDATE_LABEL}
            </button>
          </div>
          {validated && (
            <p className="hint" role="status">
              {validated.summary}
            </p>
          )}
          {validated
            ? validated.unplaced.length > 0 && <FindingList heading={UNPLACED_HEADING} findings={validated.unplaced} />
            : placed.unplaced.length > 0 && (
                <FindingList
                  heading={UNPLACED_HEADING}
                  findings={placed.unplaced.map((f) => ({ message: findingMessage(f) }))}
                />
              )}
        </>
      )}
      {stale && (
        <p className="field-error" role="alert">
          {STALE_TEXT}{' '}
          <button
            type="button"
            className="link"
            onClick={reload}
          >
            {RELOAD_LABEL}
          </button>
        </p>
      )}
      {refusal && (
        <p className="field-error" role="alert">
          {refusal}
        </p>
      )}
      {saved && <SaveReport report={saved} />}
      {confirm && (
        <ConfirmDialog
          title={REPLACE_TITLE}
          cancelLabel={REPLACE_CANCEL}
          confirmLabel={REPLACE_CONFIRM}
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false)
            void save(true)
          }}
        >
          <p>{REPLACE_TEXT}</p>
        </ConfirmDialog>
      )}
    </div>
  )
}

/** What a save changed in the layer, one list per kind; a single line when nothing changed. */
function SaveReport({ report }: { report: ExpertSave }) {
  if (nothingChanged(report)) {
    return (
      <p className="hint" role="status">
        {NOTHING_CHANGED}
      </p>
    )
  }
  return (
    <div role="status">
      <PathList heading={HAND_HEADING} paths={report.hand} />
      <PathList heading={REMOVED_HEADING} paths={report.removed} />
      <PathList heading={RERENDERED_HEADING} paths={report.rerendered} />
    </div>
  )
}

function PathList({ heading, paths }: { heading: string; paths: readonly string[] }) {
  if (paths.length === 0) return null
  return (
    <>
      <h4>{heading}</h4>
      <ul>
        {paths.map((p) => (
          <li key={p}>
            <code>{p}</code>
          </li>
        ))}
      </ul>
    </>
  )
}

function FindingList({ heading, findings }: { heading: string; findings: readonly Pick<Finding, 'message'>[] }) {
  return (
    <>
      <h4>{heading}</h4>
      <ul>
        {findings.map((f, i) => (
          <li key={`${i}\u0000${f.message}`}>{f.message}</li>
        ))}
      </ul>
    </>
  )
}
