/** A value that follows the answers it derives from until given its own: Stage 3 hosts and Stage 6 inherited fields. */
import { useEffect, useState, type ReactNode } from 'react'

/** The words a pinnable field uses: the badge of a followed value, the edit and reset buttons, the pinned badge and
 *  the note naming the value a reset returns to. */
export interface PinCopy {
  badge: string
  edit: string
  reset: string
  pinned: string
  returnsTo: (value: string) => string
}

/** What the editor of a pinnable field gets: the shown text, its change handler and the pin controls to place. */
export interface PinEdit {
  value: string
  change: (value: string) => void
  controls: ReactNode
}

/**
 * The derived value with its badge and an edit button while no answer is given, else `editor` with the pinned badge,
 * the value a reset returns to and the reset button (ADR 0023, 0035). `set('')` drops the answer.
 * Only a value that differs from the derived one becomes an answer, so the field keeps following its source.
 * `id` is the element of both the editor's input and the shown value; `source` sits next to the value in both views.
 */
export function PinnableField({
  id,
  label,
  derived,
  given,
  set,
  copy,
  pending,
  source,
  describedBy,
  notes,
  editor,
}: {
  id: string
  label: string
  derived: string | undefined
  given: string | undefined
  set: (value: string) => void
  copy: PinCopy
  pending: string
  source?: ReactNode
  describedBy?: string
  notes?: ReactNode
  editor: (edit: PinEdit) => ReactNode
}) {
  const [editing, setEditing] = useState(false)
  // Text typed while editing that is not an answer (yet): empty. Undefined shows the derived value.
  const [draft, setDraft] = useState<string | undefined>(undefined)

  useEffect(() => {
    if (editing) document.getElementById(id)?.focus()
  }, [editing, id])

  if (given !== undefined || editing) {
    const reset = () => {
      setEditing(false)
      setDraft(undefined)
      set('')
    }
    const change = (value: string) => {
      const same = value === derived
      setEditing(true)
      setDraft(same ? undefined : value)
      set(same ? '' : value)
    }
    const controls = (
      <>
        {given !== undefined && <span className="deliberate">{copy.pinned}</span>}
        {given !== undefined && derived !== undefined && derived !== given && <span className="hint">{copy.returnsTo(derived)}</span>}
        {source}
        <button type="button" className="link" onClick={reset}>
          {copy.reset}
        </button>
      </>
    )
    return editor({ value: given ?? draft ?? derived ?? '', change, controls })
  }
  return (
    <div className="row">
      <label htmlFor={id}>{label}</label>
      {/* tabIndex lets a Review link focus the value while it is derived. */}
      <output id={id} tabIndex={-1} aria-describedby={describedBy}>
        {derived ?? <span className="hint">{pending}</span>}
      </output>
      {derived !== undefined && <span className="deliberate">{copy.badge}</span>}
      {source}
      <button type="button" className="link" aria-label={`${copy.edit} ${label}`} onClick={() => setEditing(true)}>
        {copy.edit}
      </button>
      {notes}
    </div>
  )
}
