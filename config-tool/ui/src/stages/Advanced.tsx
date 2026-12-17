/** A Stage 6 page's Advanced section: the feature's remaining chart keys as typed rows over the overrides layer (ADR 0047). */
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { fetchAdvanced, type AdvancedField, type AdvancedResult } from '../api/advanced'
import { filePath, refusalOf, removeOverride, replacesLayer, setOverride, type OverrideValue } from '../api/overrides'
import { toProfile } from '../api/profile'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { useStore } from '../state/context'
import { RENDER_DEBOUNCE_MS } from './debounce'
import {
  ADD_HEADING,
  ADD_LABEL,
  ADD_PATH_LABEL,
  ADD_VALUE_LABEL,
  ADVANCED_FOOTER,
  defaultText,
  fieldsErrorText,
  LOADING_TEXT,
  NO_MATCH_TEXT,
  NOT_SET_TEXT,
  ONLY_CHANGED_LABEL,
  refusalText,
  REMOVE_LABEL,
  REPLACE_CANCEL,
  REPLACE_CONFIRM,
  REPLACE_TEXT,
  REPLACE_TITLE,
  SEARCH_LABEL,
  SEARCH_PLACEHOLDER,
  SET_LABEL,
  summaryText,
} from './advancedText'

// The refusal slot of the Add a key form, which no chart path can equal.
const ADD_SLOT = ''
// The enum draft while no option of the enum is current; Set posts nothing from it.
const ENUM_UNSET = ''
const YAML_ROWS = 4
const JSON_INDENT = 2

type Edit = (replaceLoaded: boolean) => Promise<unknown>

/** The Advanced section of feature's page; mount it keyed by feature so its state resets per page. */
export function Advanced({ feature }: { feature: string }) {
  const { state, dispatch } = useStore()
  const latest = useRef(state)
  const sha = state.loaded?.sha256
  const root = state.loaded?.root ?? ''
  const revision = state.overridesRevision
  const answers = state.answers.values
  const started = useRef(false)
  const [listed, setListed] = useState<{ result?: AdvancedResult; error?: string }>({})
  const [query, setQuery] = useState('')
  const [onlyChanged, setOnlyChanged] = useState(false)
  const [refusals, setRefusals] = useState<Readonly<Record<string, string>>>({})
  const [confirm, setConfirm] = useState<{ slot: string; edit: Edit }>()

  useEffect(() => {
    latest.current = state
  }, [state])

  // The rows depend on the answers (a gated target may now be written by the tool), so an answer refetches them,
  // debounced like the render; the first fetch of the page goes out at once.
  useEffect(() => {
    const controller = new AbortController()
    const timer = setTimeout(
      () =>
        fetchAdvanced(toProfile(latest.current), feature, sha, controller.signal).then(
          (result) => {
            if (controller.signal.aborted) return
            started.current = true
            setListed({ result })
          },
          (err: Error) => controller.signal.aborted || setListed({ error: err.message }),
        ),
      started.current ? RENDER_DEBOUNCE_MS : 0,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [feature, sha, revision, answers])

  async function run(slot: string, edit: Edit, replaceLoaded = false): Promise<boolean> {
    try {
      await edit(replaceLoaded)
    } catch (err) {
      if (replacesLayer(err)) {
        setConfirm({ slot, edit })
        return false
      }
      const refusal = refusalOf(err)
      setRefusals((r) => ({ ...r, [slot]: refusal ? refusalText(refusal.reason, refusal.message) : (err as Error).message }))
      return false
    }
    setRefusals((r) => Object.fromEntries(Object.entries(r).filter(([key]) => key !== slot)))
    dispatch({ type: 'overridesChanged' })
    return true
  }

  function set(slot: string, path: string, value: OverrideValue): Promise<boolean> {
    return run(slot, (replaceLoaded) =>
      setOverride({ profile: toProfile(latest.current), feature, path, sourceSha256: sha, replaceLoaded: replaceLoaded || undefined }, value),
    )
  }

  const needle = query.trim().toLowerCase()
  const fields = (listed.result?.fields ?? []).filter(
    (f) => (!onlyChanged || f.origin !== 'default') && (needle === '' || `${f.path} ${f.description ?? ''}`.toLowerCase().includes(needle)),
  )
  return (
    <details className="advanced">
      <summary>{summaryText(listed.result?.count)}</summary>
      <div className="advanced-tools">
        <label>
          <input type="checkbox" checked={onlyChanged} onChange={(e) => setOnlyChanged(e.target.checked)} /> {ONLY_CHANGED_LABEL}
        </label>
        <input type="search" aria-label={SEARCH_LABEL} placeholder={SEARCH_PLACEHOLDER} value={query} onChange={(e) => setQuery(e.target.value)} />
      </div>
      {listed.error && (
        <p className="field-error" role="alert">
          {fieldsErrorText(listed.error)}
        </p>
      )}
      {!listed.result && !listed.error && <p className="hint">{LOADING_TEXT}</p>}
      {listed.result && fields.length === 0 && <p className="hint">{NO_MATCH_TEXT}</p>}
      {fields.map((f) => (
        <AdvancedRow
          // A changed value comes back as new props, so the row's draft starts again from it.
          key={`${f.path}\u0000${f.origin}\u0000${JSON.stringify(f.value)}`}
          field={f}
          refusal={refusals[f.path]}
          onSet={(value) => void set(f.path, f.path, value)}
          onRemove={() => void run(f.path, () => removeOverride(filePath(root, f.path)))}
        />
      ))}
      <AddKey refusal={refusals[ADD_SLOT]} onAdd={(path, yaml) => set(ADD_SLOT, path, { yaml })} />
      <p className="hint">{ADVANCED_FOOTER}</p>
      {confirm && (
        <ConfirmDialog
          title={REPLACE_TITLE}
          cancelLabel={REPLACE_CANCEL}
          confirmLabel={REPLACE_CONFIRM}
          onCancel={() => setConfirm(undefined)}
          onConfirm={() => {
            setConfirm(undefined)
            void run(confirm.slot, confirm.edit, true)
          }}
        >
          <p>{REPLACE_TEXT}</p>
        </ConfirmDialog>
      )}
    </details>
  )
}

interface AdvancedRowProps {
  field: AdvancedField
  refusal?: string
  onSet: (value: OverrideValue) => void
  onRemove: () => void
}

/** One typed row: the input its type calls for, its default and origin, and Remove when it is exactly a listed override. */
function AdvancedRow({ field, refusal, onSet, onRemove }: AdvancedRowProps) {
  const [draft, setDraft] = useState(() => initialDraft(field))
  const enumValues = field.enum ?? []

  function submit(event: FormEvent) {
    event.preventDefault()
    onSet(valueOf(field, draft))
  }

  return (
    <form className="advanced-row" onSubmit={submit}>
      <code title={field.description}>{field.path}</code>
      <span className="hint">{field.type}</span>
      <RowInput field={field} enumValues={enumValues} draft={draft} onDraft={setDraft} />
      <span className="hint">{defaultText(field.default)}</span>
      {field.origin !== 'default' && <span className="badge">{field.origin}</span>}
      <button type="submit" disabled={enumValues.length > 0 && draft === ENUM_UNSET}>
        {SET_LABEL}
      </button>
      {field.origin !== 'default' && (
        <button type="button" className="link" onClick={onRemove}>
          {REMOVE_LABEL}
        </button>
      )}
      {field.description && <p className="hint advanced-description">{field.description}</p>}
      {refusal && (
        <p className="field-error" role="alert">
          {refusal}
        </p>
      )}
    </form>
  )
}

interface RowInputProps {
  field: AdvancedField
  enumValues: readonly unknown[]
  draft: string
  onDraft: (draft: string) => void
}

/** The editor of one row; the draft is a string throughout ("true"/"false" for a checkbox, the index for an enum). */
function RowInput({ field, enumValues, draft, onDraft }: RowInputProps) {
  const label = field.path
  if (enumValues.length > 0) {
    return (
      <select aria-label={label} value={draft} onChange={(e) => onDraft(e.target.value)}>
        <option value={ENUM_UNSET}>{NOT_SET_TEXT}</option>
        {enumValues.map((v, i) => (
          <option key={i} value={String(i)}>
            {String(v)}
          </option>
        ))}
      </select>
    )
  }
  switch (field.type) {
    case 'boolean':
      return <input type="checkbox" aria-label={label} checked={draft === 'true'} onChange={(e) => onDraft(String(e.target.checked))} />
    case 'integer':
    case 'number':
      return <input type="number" aria-label={label} step={field.type === 'integer' ? 1 : 'any'} required value={draft} onChange={(e) => onDraft(e.target.value)} />
    case 'string':
      return <input type="text" aria-label={label} value={draft} onChange={(e) => onDraft(e.target.value)} />
    default:
      return <textarea aria-label={label} rows={YAML_ROWS} value={draft} onChange={(e) => onDraft(e.target.value)} />
  }
}

/** The draft a row starts from: its current value, else its default for a typed row. */
function initialDraft(field: AdvancedField): string {
  const enumValues = field.enum ?? []
  const shown = field.value ?? (isYaml(field) ? null : field.default)
  if (enumValues.length > 0) {
    const index = enumValues.findIndex((v) => v === shown)
    return index < 0 ? ENUM_UNSET : String(index)
  }
  if (shown === null || shown === undefined) return field.type === 'boolean' ? 'false' : ''
  // JSON is YAML, so a structured value is shown in flow style until the user retypes it.
  return isYaml(field) ? JSON.stringify(shown, null, JSON_INDENT) : String(shown)
}

/** What a row's Set posts: a typed scalar, or the YAML text exactly as typed. */
function valueOf(field: AdvancedField, draft: string): OverrideValue {
  const enumValues = field.enum ?? []
  if (enumValues.length > 0) {
    const chosen = enumValues[Number(draft)]
    return isScalar(chosen) ? { value: chosen } : { yaml: JSON.stringify(chosen) }
  }
  switch (field.type) {
    case 'boolean':
      return { value: draft === 'true' }
    case 'integer':
    case 'number':
      return { value: Number(draft) }
    case 'string':
      return { value: draft }
    default:
      return { yaml: draft }
  }
}

function isYaml(field: AdvancedField): boolean {
  return field.type === 'object' || field.type === 'array' || field.type === 'any'
}

function isScalar(v: unknown): v is string | number | boolean | null {
  return v === null || ['string', 'number', 'boolean'].includes(typeof v)
}

/** The free row: a path under the feature's keys plus a YAML value; it clears once the key is added. */
function AddKey({ refusal, onAdd }: { refusal?: string; onAdd: (path: string, yaml: string) => Promise<boolean> }) {
  const [path, setPath] = useState('')
  const [yaml, setYaml] = useState('')

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (await onAdd(path.trim(), yaml)) {
      setPath('')
      setYaml('')
    }
  }

  return (
    <form className="advanced-add" onSubmit={(e) => void submit(e)}>
      <h4>{ADD_HEADING}</h4>
      <input type="text" aria-label={ADD_PATH_LABEL} placeholder={ADD_PATH_LABEL} required value={path} onChange={(e) => setPath(e.target.value)} />
      <textarea aria-label={ADD_VALUE_LABEL} placeholder={ADD_VALUE_LABEL} rows={YAML_ROWS} value={yaml} onChange={(e) => setYaml(e.target.value)} />
      <button type="submit">{ADD_LABEL}</button>
      {refusal && (
        <p className="field-error" role="alert">
          {refusal}
        </p>
      )}
    </form>
  )
}
