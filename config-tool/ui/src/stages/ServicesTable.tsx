/** Stage 6's protected services table (ADR 0046): one row per service, seeds overlaid by edits, plus own services. */
import { useState } from 'react'
import type { Question, ServiceCredential, ServiceRowAnswer, ServiceRowState, ServicesOffer, ServiceScope } from '../api/configuration'
import type { Page } from '../api/configuration'
import type { CredentialType } from '../api/foundations'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { pageTitle } from '../state/configuration'
import { useStore } from '../state/context'
import { answerFieldId, fieldElementId, sourceFieldId } from '../state/openQuestions'
import { StageId } from '../state/stageIds'
import { credentialOf, DEFAULT_SERVICE_PATH, effectiveRows, freeHosts, removedSeeds, storedRows, withRow, type EffectiveRow } from '../state/services'
import { FindingNote } from './Findings'
import * as text from './servicesText'
import { useReviewRender } from './useReviewRender'
import { RENDER_DEBOUNCE_MS } from './debounce'

/** The scope a new own service starts with. */
const DEFAULT_SCOPE = 'default'
/** The rule that shows on Review instead of under the table. */
const REVIEW_ONLY_RULE = 'route-service-unregistered'

type Change = (row: ServiceRowAnswer) => void

/** The credential types `dataspace.credentialTypes` defines, in its order. */
function dataSpaceTypes(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return value.filter((t): t is CredentialType => typeof t === 'object' && t !== null && 'type' in t).map((t) => t.type)
}

function Select({ label, value, options, disabled, onChange }: { label: string; value: string; options: readonly { value: string; label: string }[]; disabled: boolean; onChange: (v: string) => void }) {
  return (
    <select aria-label={label} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  )
}

/** One scope's name and credential types: a checkbox per data-space type, and a type it no longer defines stays visible. */
function ScopeEditor({ offer, scope, types, at, row, disabled, change, remove }: {
  offer: ServicesOffer
  scope: ServiceScope
  types: readonly string[]
  at: number
  row: number
  disabled: boolean
  change: (s: ServiceScope) => void
  remove?: () => void
}) {
  const chosen = new Map(scope.credentials.map((c) => [c.type, c]))
  const shown = [...types, ...scope.credentials.map((c) => c.type).filter((t) => !types.includes(t))]
  const setCredential = (type: string, c: ServiceCredential | undefined) => {
    const others = scope.credentials.filter((x) => x.type !== type)
    // Keep the data space's order so the rendered credentials do not reorder with each click.
    const next = c ? [...others, c].sort((a, b) => shown.indexOf(a.type) - shown.indexOf(b.type)) : others
    change({ ...scope, credentials: next })
  }
  const options = (values: readonly string[]) => values.map((v) => ({ value: v, label: v }))
  return (
    <div className="scope">
      <input aria-label={text.cellLabel(`${text.SCOPE_NAME_LABEL} ${at}`, row)} value={scope.name} disabled={disabled} onChange={(e) => change({ ...scope, name: e.target.value })} />
      {remove && (
        <button type="button" className="link" disabled={disabled} onClick={remove}>
          {text.REMOVE_SCOPE}
        </button>
      )}
      <ul className="entries">
        {shown.map((type) => {
          const c = chosen.get(type)
          return (
            <li key={type}>
              <label>
                <input type="checkbox" aria-label={text.typeLabel(type, at, row)} checked={c !== undefined} disabled={disabled} onChange={(e) => setCredential(type, e.target.checked ? credentialOf(type) : undefined)} />
                {type}
              </label>
              {!types.includes(type) && <span className="hint"> {text.UNDEFINED_TYPE}</span>}
              {c && (
                <>
                  <Select label={`${text.FORMAT_LABEL}: ${text.typeLabel(type, at, row)}`} value={c.format ?? offer.formats[0] ?? ''} options={options(offer.formats)} disabled={disabled} onChange={(v) => setCredential(type, { ...c, format: v })} />
                  <Select label={`${text.ISSUERS_LABEL}: ${text.typeLabel(type, at, row)}`} value={c.issuers ?? offer.issuers[0] ?? ''} options={options(offer.issuers)} disabled={disabled} onChange={(v) => setCredential(type, { ...c, issuers: v })} />
                </>
              )}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/** The badges and actions of one row: how it came to be and what the render did with it. */
function RowState({ entry, status, reset, remove }: { entry: EffectiveRow; status?: ServiceRowState; reset: () => void; remove: () => void }) {
  const { state, dispatch } = useStore()
  const kind = { seeded: text.SEEDED_BADGE, edited: text.EDITED_BADGE, own: text.OWN_BADGE }[entry.kind]
  return (
    <>
      <span className="badge">{kind}</span>
      {status?.status === 'kept' && (
        <>
          <span className="badge">{text.KEPT_BADGE}</span>
          <p className="note">{text.KEPT_REASON}</p>
        </>
      )}
      {status?.status === 'gatedOff' &&
        (status.off ?? []).map((f) => (
          <button key={f} type="button" className="link" onClick={() => dispatch({ type: 'goTo', stage: StageId.Features })}>
            {text.offBadge(pageTitle(state.questions, f))}
          </button>
        ))}
      {status?.status === 'incomplete' && <span className="badge">{text.INCOMPLETE_BADGE}</span>}
      {status?.status === 'unready' && <span className="hint">{text.UNREADY_BADGE}</span>}
      {entry.kind === 'edited' && status?.status !== 'kept' && (
        <button type="button" className="link" onClick={reset}>
          {text.RESET_ROW}
        </button>
      )}
      {status?.status !== 'kept' && (
        <button type="button" className="link" aria-label={`${text.DELETE_ROW} ${entry.row.id}`} onClick={remove}>
          {text.DELETE_ROW}
        </button>
      )}
    </>
  )
}

/** One effective row's cells; a kept row is read-only. */
function Row({ offer, entry, n, rows, status, types, change, reset, remove }: {
  offer: ServicesOffer
  entry: EffectiveRow
  n: number
  rows: readonly EffectiveRow[]
  status?: ServiceRowState
  types: readonly string[]
  change: Change
  reset: () => void
  remove: () => void
}) {
  const { state } = useStore()
  const { row } = entry
  const disabled = status?.status === 'kept'
  const address = row.address ?? { host: '' }
  const scopes = row.scopes ?? []
  const free = new Set(freeHosts(offer, rows, row.id))
  const hosts = offer.hosts
    .filter((h) => free.has(h.id) || h.id === row.publicHost)
    .map((h) => ({ value: h.id, label: `${h.label || h.id} (${state.serviceHosts?.[h.id] || text.NOT_RESOLVED})` }))
  const setScope = (i: number, s: ServiceScope | undefined) =>
    change({ ...row, scopes: s ? scopes.map((old, j) => (j === i ? s : old)) : scopes.filter((_, j) => j !== i) })
  return (
    <tr>
      <td>
        {/* A seed's id is its identity: a renamed seed would be an own service. */}
        <input aria-label={text.cellLabel(text.ID_COLUMN, n)} value={row.id} disabled={disabled || entry.kind !== 'own'} onChange={(e) => change({ ...row, id: e.target.value })} />
      </td>
      <td>
        <input aria-label={text.cellLabel(text.ADDRESS_HOST_LABEL, n)} value={address.host} disabled={disabled} onChange={(e) => change({ ...row, address: { ...address, host: e.target.value } })} />
        <input
          aria-label={text.cellLabel(text.ADDRESS_PORT_LABEL, n)}
          type="number"
          value={address.port ?? ''}
          disabled={disabled}
          onChange={(e) => change({ ...row, address: { ...address, port: e.target.value === '' ? undefined : e.target.valueAsNumber } })}
        />
        <input
          aria-label={text.cellLabel(text.ADDRESS_PATH_LABEL, n)}
          value={address.path ?? ''}
          disabled={disabled}
          onChange={(e) => change({ ...row, address: { ...address, path: e.target.value || undefined } })}
        />
      </td>
      <td>
        <Select label={text.cellLabel(text.PUBLIC_HOST_LABEL, n)} value={row.publicHost ?? ''} options={hosts} disabled={disabled} onChange={(v) => change({ ...row, publicHost: v })} />
        <input
          aria-label={text.cellLabel(text.PUBLIC_PATH_LABEL, n)}
          value={row.path ?? ''}
          placeholder={DEFAULT_SERVICE_PATH}
          disabled={disabled}
          onChange={(e) => change({ ...row, path: e.target.value || undefined })}
        />
      </td>
      <td>
        {scopes.map((s, i) => (
          <ScopeEditor key={i} offer={offer} scope={s} types={types} at={i + 1} row={n} disabled={disabled} change={(next) => setScope(i, next)} remove={scopes.length > 1 ? () => setScope(i, undefined) : undefined} />
        ))}
        <button type="button" className="link" disabled={disabled} onClick={() => change({ ...row, scopes: [...scopes, { name: '', credentials: [] }] })}>
          {text.ADD_SCOPE}
        </button>
      </td>
      <td>
        <RowState entry={entry} status={status} reset={reset} remove={remove} />
      </td>
    </tr>
  )
}

/** The `serviceTable` question's field. Credential types come only from the data space's list; deleting a seed asks
 *  first and stores `removed`, so the seed never comes back by itself. */
export function ServicesTable({ question: q, offer, page, error }: { question: Question; offer: ServicesOffer; page?: Page; error?: string }) {
  const { state, dispatch } = useStore()
  const { result } = useReviewRender(RENDER_DEBOUNCE_MS)
  const [confirm, setConfirm] = useState<EffectiveRow>()
  const field = answerFieldId(q.answerId)
  const id = fieldElementId(field)
  const stored = storedRows(state.answers.values[q.answerId])
  const rows = effectiveRows(offer, stored)
  const removed = removedSeeds(offer, stored)
  const types = dataSpaceTypes(state.answers.values[offer.credentialTypes.id])
  const ownOn = state.answers.features[offer.ownFeature]?.enabled ?? false
  const free = freeHosts(offer, rows)
  const findings = (result?.findings ?? []).filter((f) => f.field === field && f.rule !== REVIEW_ONLY_RULE)

  const set = (next: ServiceRowAnswer[]) => dispatch({ type: 'setAnswer', id: q.answerId, value: next })
  const drop = (index: number) => set(stored.filter((_, i) => i !== index))
  const remove = (entry: EffectiveRow) => (entry.kind === 'own' ? drop(entry.index) : setConfirm(entry))
  const addOwn = () =>
    set([...stored, { id: '', feature: offer.ownFeature, address: { host: '' }, publicHost: free[0], scopes: [{ name: DEFAULT_SCOPE, credentials: [] }] }])

  return (
    // tabIndex lets a Review link focus the table.
    <fieldset className="row" id={id} tabIndex={-1} aria-describedby={[error && `${id}-error`, `${id}-help`].filter(Boolean).join(' ')}>
      <legend>{q.label}</legend>
      <p className="hint" id={`${id}-help`}>
        {q.help} {text.TABLE_HINT}
      </p>
      {types.length === 0 && (
        <p className="note">
          {text.NO_TYPES_TEXT}{' '}
          <button type="button" className="link" onClick={() => dispatch({ type: 'focusField', field: sourceFieldId(offer.credentialTypes.id) })}>
            {text.DEFINE_TYPES_LINK}
          </button>
        </p>
      )}
      {rows.length > 0 && (
        <table className="entries services">
          <thead>
            <tr>
              <th scope="col">{text.ID_COLUMN}</th>
              <th scope="col">{text.ADDRESS_COLUMN}</th>
              <th scope="col">{text.PUBLIC_COLUMN}</th>
              <th scope="col">{text.SCOPES_COLUMN}</th>
              <th scope="col">{text.STATE_COLUMN}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((entry, i) => (
              // Own rows have no identity while their id is typed, so the position keys them.
              <Row
                key={entry.kind === 'own' ? `own-${entry.index}` : entry.row.id}
                offer={offer}
                entry={entry}
                n={i + 1}
                rows={rows}
                status={page?.services?.find((s) => s.id === entry.row.id)}
                types={types}
                change={(row) => set(withRow(stored, entry.index, row))}
                reset={() => drop(entry.index)}
                remove={() => remove(entry)}
              />
            ))}
          </tbody>
        </table>
      )}
      {error && (
        <p className="field-error" id={`${id}-error`}>
          {error}
        </p>
      )}
      {findings.map((f) => (
        <FindingNote key={`${f.rule} ${f.message}`} finding={f} />
      ))}
      {removed.length > 0 && (
        <p className="hint">
          {text.REMOVED_HEADING}:{' '}
          {removed.map((seed) => (
            <button key={seed} type="button" className="link" aria-label={`${text.RESTORE_ROW} ${seed}`} onClick={() => drop(stored.findIndex((r) => r.id === seed && r.removed))}>
              {text.RESTORE_ROW} {seed}
            </button>
          ))}
        </p>
      )}
      {ownOn ? (
        <p>
          <button type="button" className="sec" disabled={free.length === 0} aria-describedby={free.length === 0 ? `${id}-no-host` : undefined} onClick={addOwn}>
            {text.ADD_OWN_SERVICE}
          </button>{' '}
          <span className="hint" id={`${id}-no-host`}>
            {text.NO_FREE_HOST}
          </span>
        </p>
      ) : (
        <p className="hint">
          {text.OWN_OFF_HINT}{' '}
          <button type="button" className="link" onClick={() => dispatch({ type: 'goTo', stage: StageId.Features })}>
            {pageTitle(state.questions, offer.ownFeature)}
          </button>
        </p>
      )}
      {confirm && (
        <ConfirmDialog
          title={text.DELETE_TITLE}
          cancelLabel={text.KEEP_ROW}
          confirmLabel={text.DELETE_ROW}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            set(withRow(stored, confirm.index, { id: confirm.row.id, removed: true }))
            setConfirm(undefined)
          }}
        >
          <p>{text.DELETE_TEXT}</p>
        </ConfirmDialog>
      )}
    </fieldset>
  )
}
