/** S7 Review's validation pane: the gate over L1 schema, L2 rules and L3 render, grouped by severity, then by layer (ADR 0049). */
import { useEffect, useRef, useState } from 'react'
import { toProfile } from '../api/profile'
import type { Finding } from '../api/render'
import type { Feature } from '../api/roles'
import { fetchValidation, type ValidationResult } from '../api/validate'
import { useStore } from '../state/context'
import type { AppState } from '../state/reducer'
import { answerErrors, reservedRefs } from '../state/foundations'
import { renderCluster } from '../state/scan'
import { FindingRow } from './Findings'
import { findingKey } from './findingsText'
import { useCatalogueFeatures } from './useRoles'
import {
  GENERATE_BLOCKED,
  GENERATE_RUNNING,
  GENERATE_LABEL,
  GENERATE_STALE,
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
  VALIDATION_STALE,
  VALIDATION_WAITING,
} from './validationText'

/** The inputs a result was computed from, compared by identity: the reducer replaces each one it edits, so any
 *  change after the request (an answer reset on Review, a new scan) marks the result stale. */
type Stamp = readonly unknown[]

function stampOf(state: AppState): Stamp {
  const { scan, reconfigure } = renderCluster(state.answers, state.session, state.reconfigure)
  return [state.answers, state.loaded?.sha256, state.overridesRevision, scan, reconfigure]
}

function sameStamp(a: Stamp, b: Stamp): boolean {
  return a.length === b.length && a.every((v, i) => Object.is(v, b[i]))
}

/** The gate's last result. It runs on mount, on `again`, and after a load or an override edit, never per keystroke,
 *  because L3 takes seconds. Nothing runs while the answers are empty or invalid; `stale` is set once the inputs
 *  differ from the ones the result was computed for. */
function useValidation(): { result?: ValidationResult; error?: string; running: boolean; waiting: boolean; stale: boolean; again: () => void } {
  const { state } = useStore()
  const latest = useRef(state)
  const [run, setRun] = useState(0)
  const [outcome, setOutcome] = useState<{ key?: string; result?: ValidationResult; stamp?: Stamp; error?: string }>({})
  const sha = state.loaded?.sha256
  const revision = state.overridesRevision
  const values = state.answers.values
  const waiting = Object.keys(values).length === 0 || Object.keys(answerErrors(values, state.foundations, reservedRefs(state.answers.target))).length > 0
  // Running is derived, not set in the effect: a request is in flight until an outcome answers its key.
  const key = JSON.stringify([run, sha, revision])

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (waiting) return
    const controller = new AbortController()
    const current = latest.current
    const stamp = stampOf(current)
    fetchValidation(toProfile(current), current.loaded?.sha256, controller.signal, renderCluster(current.answers, current.session, current.reconfigure)).then(
      (result) => setOutcome({ key, result, stamp }),
      (err: Error) => controller.signal.aborted || setOutcome({ key, error: err.message }),
    )
    return () => controller.abort()
  }, [key, waiting])

  const running = !waiting && outcome.key !== key
  const stale = outcome.stamp !== undefined && !sameStamp(outcome.stamp, stampOf(state))
  return { result: outcome.result, error: running ? undefined : outcome.error, running, waiting, stale, again: () => setRun((n) => n + 1) }
}

/** One severity's findings, grouped by layer in L1, L2, L3 order. */
function SeverityGroup({ heading, findings, features }: { heading: string; findings: readonly Finding[]; features: readonly Feature[] }) {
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
                <FindingRow key={findingKey(f)} finding={f} features={features} />
              ))}
            </ul>
          </div>
        )
      })}
    </div>
  )
}

/** Why Generate is disabled, or undefined when it may run. */
function generateBlockedBy(result: ValidationResult | undefined, running: boolean, stale: boolean, generating: boolean, notReady?: string): string | undefined {
  if (generating) return GENERATE_RUNNING
  if (notReady) return notReady
  if (running || !result) return GENERATE_UNVALIDATED
  if (stale) return GENERATE_STALE
  if (result.blocking) return GENERATE_BLOCKED
  return undefined
}

/** The pane and the Generate action; Generate is disabled while unvalidated, stale, blocked, `generating` or `notReady`
 *  (the caller's reason, US-7.1). */
export function ReviewValidation({ onGenerate, generating = false, notReady }: { onGenerate: () => void; generating?: boolean; notReady?: string }) {
  const { result, error, running, waiting, stale, again } = useValidation()
  const features = useCatalogueFeatures()
  const notes = (result?.layers ?? []).map(layerNote).filter((note): note is string => note !== undefined)
  const blockedBy = generateBlockedBy(waiting ? undefined : result, running, stale, generating, notReady)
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
          {stale && !running && <p className="info">{VALIDATION_STALE}</p>}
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
            return ofSeverity.length === 0 ? null : <SeverityGroup key={severity} heading={SEVERITY_HEADINGS[severity]} findings={ofSeverity} features={features} />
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
