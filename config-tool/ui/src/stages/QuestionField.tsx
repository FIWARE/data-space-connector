/** One Stage 6 question's field: an input per question type, its notes and "ask later" (ADR 0044). */
import { useState, type ReactNode } from 'react'
import type { Page, PodSelector, Question } from '../api/configuration'
import type { LoadReport } from '../api/load'
import type { KnownAnswerLabel } from '../api/render'
import { AskLater } from '../chrome/AskLater'
import { PinnableField, type PinCopy } from '../chrome/PinnableField'
import { repositoryDocUrl } from '../links'
import type { AnswerValue } from '../state/answers'
import { checkPodSelectors, questionErrors } from '../state/configuration'
import { useStore } from '../state/context'
import { featureAnswers, reservedRefs, textAnswer } from '../state/foundations'
import { infraContext, sourceValue } from '../state/infrastructure'
import { answerFieldId, fieldElementId, sourceFieldId } from '../state/openQuestions'
import { stageNumber } from '../state/stageIds'
import { PINNED_BADGE } from './Foundations'
import { ServicesTable } from './ServicesTable'
import {
  aboutText,
  ADD_ENTRY,
  CLEAR_LABEL,
  defaultText,
  entryLabel,
  INHERITED_BADGE,
  INHERITED_PENDING,
  inheritedFromText,
  KEPT_NOTE,
  newEntryLabel,
  OFF_LABEL,
  ON_LABEL,
  OVERRIDE_LABEL,
  removeEntryLabel,
  RESET_INHERITED_LABEL,
  SECRET_HINT,
  SELECTOR_LABELS,
  SELECTOR_LABELS_HINT,
  SELECTOR_NAMESPACE,
  selectorText,
  UNDERIVED_NOTE,
  wouldInherit,
} from './configurationText'

type Set = (value: AnswerValue) => void

// Clearing stores the empty string, which the reducer turns into no answer.
const CLEAR = ''

/** The loaded file's values at or below the question's render paths, as the load report previews them. */
function loadedValues(q: Question, report: LoadReport | undefined): string[] {
  if (!report) return []
  const under = (path: string) => q.renders.some((r) => path === r.path || path.startsWith(`${r.path}[`) || path.startsWith(`${r.path}.`))
  return [...report.unknown, ...report.skipped].filter((e) => under(e.path)).map((e) => e.value)
}

function TextInput({ id, q, value, set, describedBy }: { id: string; q: Question; value: AnswerValue | undefined; set: Set; describedBy: string }) {
  return (
    <input
      id={id}
      value={typeof value === 'string' ? value : ''}
      placeholder={defaultText(q.default)}
      aria-describedby={describedBy}
      onChange={(e) => set(e.target.value)}
    />
  )
}

function NumberInput({ id, q, value, set, describedBy }: { id: string; q: Question; value: AnswerValue | undefined; set: Set; describedBy: string }) {
  return (
    <input
      id={id}
      type="number"
      step={q.type === 'integer' ? 1 : 'any'}
      min={q.minimum ?? undefined}
      value={typeof value === 'number' ? value : ''}
      placeholder={defaultText(q.default)}
      aria-describedby={describedBy}
      onChange={(e) => (e.target.value === '' ? set(CLEAR) : Number.isFinite(e.target.valueAsNumber) && set(e.target.valueAsNumber))}
    />
  )
}

function ListInput({ id, q, value, set }: { id: string; q: Question; value: AnswerValue | undefined; set: Set }) {
  const [draft, setDraft] = useState('')
  const entries = Array.isArray(value) ? value.filter((e): e is string => typeof e === 'string') : []
  const add = () => {
    if (draft.trim() === '') return
    set([...entries, draft.trim()])
    setDraft('')
  }
  return (
    <div id={id} tabIndex={-1}>
      <ol className="entries">
        {entries.map((entry, i) => (
          <li key={i}>
            <input aria-label={entryLabel(q.label, i)} value={entry} onChange={(e) => set(entries.map((old, j) => (j === i ? e.target.value : old)))} />
            <button type="button" className="link" aria-label={removeEntryLabel(q.label, i)} onClick={() => set(entries.filter((_, j) => j !== i))}>
              ✕
            </button>
          </li>
        ))}
      </ol>
      <input
        aria-label={newEntryLabel(q.label)}
        value={draft}
        placeholder={entries.length === 0 ? defaultText(q.default) : undefined}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Enter') return
          e.preventDefault()
          add()
        }}
      />
      <button type="button" className="sec" disabled={draft.trim() === ''} onClick={add}>
        {ADD_ENTRY}
      </button>
    </div>
  )
}

// A label pair is key=value; pairs are separated by commas.
const LABEL_PAIRS = ','
const LABEL_ASSIGN = '='

/** The labels a `key=value, key=value` draft names; undefined when a pair lacks its key or '='. */
function parseLabels(text: string): Record<string, string> | undefined {
  const labels: Record<string, string> = {}
  for (const pair of text.split(LABEL_PAIRS).map((p) => p.trim()).filter((p) => p !== '')) {
    const at = pair.indexOf(LABEL_ASSIGN)
    if (at <= 0) return undefined
    labels[pair.slice(0, at).trim()] = pair.slice(at + 1).trim()
  }
  return labels
}

function PodSelectorsInput({ id, q, value, set }: { id: string; q: Question; value: AnswerValue | undefined; set: Set }) {
  const [namespace, setNamespace] = useState('')
  const [labels, setLabels] = useState('')
  const rows = Array.isArray(value) ? (value as PodSelector[]) : []
  const podLabels = parseLabels(labels)
  const draft = podLabels && { namespace: namespace.trim(), podLabels }
  const valid = draft !== undefined && checkPodSelectors([draft]) === undefined
  const add = () => {
    if (!valid) return
    set([...rows, draft])
    setNamespace('')
    setLabels('')
  }
  return (
    <div id={id} tabIndex={-1}>
      <ol className="entries">
        {rows.map((row, i) => (
          <li key={i}>
            <span>{selectorText(row.namespace, row.podLabels)}</span>
            <button type="button" className="link" aria-label={removeEntryLabel(q.label, i)} onClick={() => set(rows.filter((_, j) => j !== i))}>
              ✕
            </button>
          </li>
        ))}
      </ol>
      <input aria-label={`${newEntryLabel(q.label)}: ${SELECTOR_NAMESPACE}`} value={namespace} onChange={(e) => setNamespace(e.target.value)} />
      <input
        aria-label={`${newEntryLabel(q.label)}: ${SELECTOR_LABELS}`}
        value={labels}
        placeholder={SELECTOR_LABELS_HINT}
        onChange={(e) => setLabels(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Enter') return
          e.preventDefault()
          add()
        }}
      />
      <button type="button" className="sec" disabled={!valid} onClick={add}>
        {ADD_ENTRY}
      </button>
    </div>
  )
}

function EnumInput({ id, q, value, set }: { id: string; q: Question; value: AnswerValue | undefined; set: Set }) {
  return (
    // tabIndex lets a Review link focus the group.
    <div id={id} tabIndex={-1} role="radiogroup" aria-label={q.label}>
      {q.options.map((o, i) => (
        <div key={o.value} className="choice">
          <input type="radio" id={`${id}-option-${i}`} name={id} value={o.value} checked={value === o.value} onChange={() => set(o.value)} />
          <label htmlFor={`${id}-option-${i}`}>{o.label}</label>
          {o.note && <span className="hint">{o.note}</span>}
        </div>
      ))}
    </div>
  )
}

// Radios rather than a checkbox: unanswered selects neither, so answering with the chart default is one click.
const BOOL_OPTIONS = [
  { value: true, label: ON_LABEL, suffix: 'on' },
  { value: false, label: OFF_LABEL, suffix: 'off' },
] as const

function BoolInput({ id, q, value, set }: { id: string; q: Question; value: AnswerValue | undefined; set: Set }) {
  return (
    <div id={id} tabIndex={-1} role="radiogroup" aria-label={q.label}>
      {BOOL_OPTIONS.map((o) => (
        <div key={o.suffix} className="choice">
          <input type="radio" id={`${id}-${o.suffix}`} name={id} checked={value === o.value} onChange={() => set(o.value)} />
          <label htmlFor={`${id}-${o.suffix}`}>{o.label}</label>
        </div>
      ))}
    </div>
  )
}

/** The input of q's type, showing value. */
function inputFor(q: Question, id: string, value: AnswerValue | undefined, set: Set, describedBy: string): ReactNode {
  if (q.type === 'bool') return <BoolInput id={id} q={q} value={value} set={set} />
  if (q.type === 'number' || q.type === 'integer') return <NumberInput id={id} q={q} value={value} set={set} describedBy={describedBy} />
  if (q.type === 'enum') return <EnumInput id={id} q={q} value={value} set={set} />
  if (q.type === 'stringList') return <ListInput id={id} q={q} value={value} set={set} />
  if (q.type === 'podSelectors') return <PodSelectorsInput id={id} q={q} value={value} set={set} />
  return <TextInput id={id} q={q} value={value} set={set} describedBy={describedBy} />
}

// Stage 6's words for a pinnable field.
const INHERITED_COPY: PinCopy = { badge: INHERITED_BADGE, edit: OVERRIDE_LABEL, reset: RESET_INHERITED_LABEL, pinned: PINNED_BADGE, returnsTo: wouldInherit }

/** An inherited question (ADR 0045): its source's value with *Override* until answered, then the input with *Reset to
 *  inherited*. The source link focuses the field the source is asked in. */
function InheritedField({ q, source, id, describedBy, notes }: { q: Question; source: KnownAnswerLabel; id: string; describedBy: string; notes: ReactNode }) {
  const { state, dispatch } = useStore()
  const ctx = infraContext(featureAnswers(state), state.foundations, reservedRefs(state.answers.target), state.dependencies)
  const set: Set = (v) => dispatch({ type: 'setAnswer', id: q.answerId, value: v })
  const link = (
    <span className="hint">
      {inheritedFromText(stageNumber(source.stage))}{' '}
      <button type="button" className="link" onClick={() => dispatch({ type: 'focusField', field: sourceFieldId(source.id) })}>
        {source.label || source.id}
      </button>
    </span>
  )
  return (
    <PinnableField
      id={id}
      label={q.label}
      derived={sourceValue(source.id, ctx)}
      given={textAnswer(state.answers.values[q.answerId])}
      set={set}
      copy={INHERITED_COPY}
      pending={INHERITED_PENDING}
      source={link}
      describedBy={describedBy}
      notes={notes}
      editor={({ value, change, controls }) => (
        <div className="row">
          {q.type === 'enum' ? <span className="label">{q.label}</span> : <label htmlFor={id}>{q.label}</label>}
          {inputFor(q, id, value, (v) => change(typeof v === 'string' ? v : ''), describedBy)}
          {controls}
          {notes}
        </div>
      )}
    />
  )
}

/** One question's field: shows the chart default as a hint, never as an answer, and clearing gives back unanswered.
 *  `page` says whether the loaded file keeps the value or lost it. */
export function QuestionField({ question: q, page }: { question: Question; page?: Page }) {
  const { state, dispatch } = useStore()
  const field = answerFieldId(q.answerId)
  const id = fieldElementId(field)
  const value = state.answers.values[q.answerId]
  const error = questionErrors(state.answers.values, state.questions)[q.answerId]
  const set: Set = (v) => dispatch({ type: 'setAnswer', id: q.answerId, value: v })
  const kept = page?.kept.includes(q.answerId) ?? false
  const underived = page?.underived.includes(q.answerId) ?? false
  const describedBy = [error && `${id}-error`, `${id}-help`].filter(Boolean).join(' ')
  const hint = defaultText(q.default)

  if (q.type === 'serviceTable' && q.services) return <ServicesTable question={q} offer={q.services} page={page} error={error} />

  const labelled = q.type === 'bool' || q.type === 'enum' || q.type === 'stringList' || q.type === 'podSelectors'
  const notes = (
    <>
      <AskLater field={field} />
      {error && (
        <p className="field-error" id={`${id}-error`}>
          {error}
        </p>
      )}
      {kept && (
        <p className="note">
          {KEPT_NOTE} <code>{loadedValues(q, state.loaded).join(', ')}</code>
        </p>
      )}
      {underived && <p className="note">{UNDERIVED_NOTE}</p>}
      <p className="hint" id={`${id}-help`}>
        {q.help} {labelled && hint}
        {q.type === 'secretRef' && ` ${SECRET_HINT}`}{' '}
        {q.docs && (
          <a href={repositoryDocUrl(q.docs)} target="_blank" rel="noreferrer">
            {aboutText(q.label)}
          </a>
        )}
      </p>
    </>
  )
  // A kept question renders the loaded file's value, not its source's, so it shows as a plain field with KEPT_NOTE.
  if (q.inheritsFrom && !kept) return <InheritedField q={q} source={q.inheritsFrom} id={id} describedBy={describedBy} notes={notes} />
  return (
    <div className="row">
      {labelled ? <span className="label">{q.label}</span> : <label htmlFor={id}>{q.label}</label>}
      {inputFor(q, id, value, set, describedBy)}
      {value !== undefined && (
        <button type="button" className="link" aria-label={`${CLEAR_LABEL}: ${q.label}`} onClick={() => set(CLEAR)}>
          {CLEAR_LABEL}
        </button>
      )}
      {notes}
    </div>
  )
}
