/** S7 Review's "Set by hand" section: every value that no longer follows what it derives from (ADR 0045). */
import { PinKind, type Pin, type Retired } from '../api/render'
import { useStore } from '../state/context'
import { answerFieldId, sourceFieldId } from '../state/openQuestions'
import { isStageId } from '../state/stageIds'
import {
  answerLabelText,
  LEAF_PIN_HINT,
  PINNED_LABEL,
  PINS_HEADING,
  PINS_HINT,
  RESET_PIN_LABEL,
  RETIRED_HEADING,
  RETIRED_HINT,
  retiredText,
  SOURCES_LABEL,
  wouldDerive,
} from './pinsText'

const NOT_SET = '—'

function shown(value: unknown): string {
  if (value === undefined || value === null || value === '') return NOT_SET
  return typeof value === 'string' ? value : JSON.stringify(value)
}

/** One pin: its label (and path for a leaf), the kept value, what it would inherit, its sources and how to reset it. */
function PinItem({ pin }: { pin: Pin }) {
  const { dispatch } = useStore()
  const label = answerLabelText({ id: pin.id ?? (pin.foundation || pin.path) ?? '', label: pin.label, stage: pin.stage })
  const answer = pin.kind === PinKind.Answer && pin.id !== undefined
  // An id the bundle does not know (stage '') has no field to focus, e.g. a feature switch's `feature.<id>`.
  const field = answer ? answerFieldId(pin.id as string) : pin.foundation !== '' && isStageId(pin.stage) ? sourceFieldId(pin.foundation) : undefined
  const inherited = shown(pin.inherited)
  return (
    <li>
      <span>{label}</span>
      {pin.path !== undefined && <code>{pin.path}</code>}
      <code>{shown(pin.value)}</code>
      <span className="deliberate">{PINNED_LABEL}</span>
      {pin.reason && <span className="stage">{pin.reason}</span>}
      {inherited !== NOT_SET && inherited !== shown(pin.value) && <span className="stage">{wouldDerive(inherited)}</span>}
      {pin.sources.length > 0 && (
        <span className="hint">
          {SOURCES_LABEL}{' '}
          {pin.sources.map((s) =>
            isStageId(s.stage) ? (
              <button key={s.id} type="button" className="link" onClick={() => dispatch({ type: 'focusField', field: sourceFieldId(s.id) })}>
                {answerLabelText(s)}
              </button>
            ) : (
              <span key={s.id}>{answerLabelText(s)}</span>
            ),
          )}
        </span>
      )}
      {field !== undefined && (
        <button type="button" className="link" aria-label={`Go to ${label}`} onClick={() => dispatch({ type: 'focusField', field })}>
          go ↗
        </button>
      )}
      {answer ? (
        <button type="button" className="link" aria-label={`${RESET_PIN_LABEL} ${label}`} onClick={() => dispatch({ type: 'setAnswer', id: pin.id as string, value: '' })}>
          {RESET_PIN_LABEL}
        </button>
      ) : (
        <span className="hint">{LEAF_PIN_HINT}</span>
      )}
    </li>
  )
}

/** The section, rendered only when a value is pinned or the render failed. */
export function Pins({ pins, error }: { pins: readonly Pin[]; error?: string }) {
  if (pins.length === 0 && !error) return null
  return (
    <div className="panel">
      <h3>{PINS_HEADING}</h3>
      {error ? (
        <p className="field-error" role="alert">
          {error}
        </p>
      ) : (
        <>
          <p className="hint">{PINS_HINT}</p>
          <ul className="open-questions">
            {pins.map((pin) => (
              <PinItem key={pin.id ?? pin.path} pin={pin} />
            ))}
          </ul>
        </>
      )}
    </div>
  )
}

/** The tool-written table elements of the loaded file the output drops; rendered only when there are any. */
export function RetiredElements({ retired }: { retired: readonly Retired[] }) {
  if (retired.length === 0) return null
  return (
    <div className="panel">
      <h3>{RETIRED_HEADING}</h3>
      <p className="hint">{RETIRED_HINT}</p>
      <ul className="open-questions">
        {retired.map((r) => (
          <li key={`${r.list} ${r.key}`}>
            <code>{retiredText(r.list, r.key, r.service)}</code>
          </li>
        ))}
      </ul>
    </div>
  )
}
