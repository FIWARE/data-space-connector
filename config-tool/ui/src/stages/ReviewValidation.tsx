/** S7 Review's validation pane: the gate over L1 schema, L2 rules and L3 render, grouped by severity, then by layer (ADR 0049). */
import { useEffect, useRef, useState } from 'react'
import { toProfile } from '../api/profile'
import type { Finding } from '../api/render'
import { fetchValidation, type ValidationResult } from '../api/validate'
import { useStore } from '../state/context'
import { answerErrors, reservedRefs } from '../state/foundations'
import { renderCluster } from '../state/scan'
import { FindingRow } from './Findings'
import { findingKey } from './findingsText'
import {
  GENERATE_BLOCKED,
  GENERATE_COMING_IN,
  GENERATE_LABEL,
  GENERATE_UNVALIDATED,
  gateLine,
  LAYER_LABELS,
  LAYER_ORDER,
  layerNote,
  NO_FINDINGS,
  SEVERITY_HEADINGS,
  SEVERITY_ORDER,
  VALIDATE_AGAIN,
  VALIDATING,
  VALIDATION_FAILED,
  VALIDATION_HEADING,
  VALIDATION_HINT,
  VALIDATION_WAITING,
} from './validationText'

/** The gate's last result. It runs on mount, on `again`, and after a load or an override edit, never per keystroke,
 *  because L3 takes seconds. Nothing runs while the answers are empty or invalid. */
function useValidation(): { result?: ValidationResult; error?: string; running: boolean; waiting: boolean; again: () => void } {
  const { state } = useStore()
  const latest = useRef(state)
  const [run, setRun] = useState(0)
  const [outcome, setOutcome] = useState<{ result?: ValidationResult; error?: string; running: boolean }>({ running: false })
  const sha = state.loaded?.sha256
  const revision = state.overridesRevision
  const values = state.answers.values
  const waiting = Object.keys(values).length === 0 || Object.keys(answerErrors(values, state.foundations, reservedRefs(state.answers.target))).length > 0

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (waiting) return
    const controller = new AbortController()
    const current = latest.current
    setOutcome((before) => ({ ...before, running: true }))
    fetchValidation(toProfile(current), current.loaded?.sha256, controller.signal, renderCluster(current.answers, current.session, current.reconfigure)).then(
      (result) => setOutcome({ result, running: false }),
      (err: Error) => controller.signal.aborted || setOutcome({ error: err.message, running: false }),
    )
    return () => controller.abort()
  }, [run, sha, revision, waiting])

  return { ...outcome, waiting, again: () => setRun((n) => n + 1) }
}

/** One severity's findings, grouped by layer in L1, L2, L3 order. */
function SeverityGroup({ heading, findings }: { heading: string; findings: readonly Finding[] }) {
  return (
    <div className="validation-group">
      <h4>{heading}</h4>
      {LAYER_ORDER.map((layer) => {
        const ofLayer = findings.filter((f) => f.layer === layer)
        if (ofLayer.length === 0) return null
        return (
          <div key={layer} className="validation-layer">
            <h5>{LAYER_LABELS[layer]}</h5>
            <ul className="open-questions">
              {ofLayer.map((f) => (
                <FindingRow key={findingKey(f)} finding={f} />
              ))}
            </ul>
          </div>
        )
      })}
    </div>
  )
}

/** Why Generate is disabled, or undefined when it may run. */
function generateBlockedBy(result: ValidationResult | undefined, running: boolean, onGenerate?: () => void): string | undefined {
  if (running || !result) return GENERATE_UNVALIDATED
  if (result.blocking) return GENERATE_BLOCKED
  if (!onGenerate) return GENERATE_COMING_IN
  return undefined
}

/** The pane and the Generate action; Generate is disabled while an error blocks or no `onGenerate` is wired (US-7.1). */
export function ReviewValidation({ onGenerate }: { onGenerate?: () => void }) {
  const { result, error, running, waiting, again } = useValidation()
  const notes = (result?.layers ?? []).map(layerNote).filter((note): note is string => note !== undefined)
  const blockedBy = generateBlockedBy(waiting ? undefined : result, running, onGenerate)
  return (
    <div className="panel" aria-busy={running}>
      <h3>{VALIDATION_HEADING}</h3>
      <p className="hint">{VALIDATION_HINT}</p>
      {waiting && <p className="hint">{VALIDATION_WAITING}</p>}
      {running && <p role="status">{VALIDATING}</p>}
      {error && (
        <p className="field-error" role="alert">
          {VALIDATION_FAILED}: {error}
        </p>
      )}
      {result && !waiting && (
        <>
          <p className={`gate ${result.blocking ? 'error' : 'ready'}`}>{gateLine(result)}</p>
          {notes.length > 0 && (
            <ul className="notes">
              {notes.map((note) => (
                <li key={note}>{note}</li>
              ))}
            </ul>
          )}
          {result.findings.length === 0 && <p className="hint">{NO_FINDINGS}</p>}
          {SEVERITY_ORDER.map((severity) => {
            const ofSeverity = result.findings.filter((f) => f.severity === severity)
            return ofSeverity.length === 0 ? null : <SeverityGroup key={severity} heading={SEVERITY_HEADINGS[severity]} findings={ofSeverity} />
          })}
        </>
      )}
      <div className="actions">
        <button type="button" className="sec" disabled={waiting || running} onClick={again}>
          {VALIDATE_AGAIN}
        </button>
        <button type="button" disabled={blockedBy !== undefined} title={blockedBy} onClick={onGenerate}>
          {GENERATE_LABEL}
        </button>
      </div>
    </div>
  )
}
