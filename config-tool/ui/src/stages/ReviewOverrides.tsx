/** S7 Review's Overrides panel: every key of the session's overrides layer with its origin, removable (ADR 0047). */
import { useEffect, useState } from 'react'
import { fetchOverrides, removeOverride, type Override } from '../api/overrides'
import type { RenderResult } from '../api/render'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { useStore } from '../state/context'
import {
  CONFLICT_BADGE,
  CONFLICT_HINT,
  lineText,
  NO_OVERRIDES,
  originText,
  OVERRIDES_HINT,
  overridesHeading,
  REMOVE_CANCEL,
  REMOVE_CONFIRM,
  REMOVE_LABEL,
  REMOVE_TITLE,
  removeText,
} from './overridesText'

/** Lists the layer, fetched again after every edit of it and every render; Remove asks first, then refetches render and pages too.
 *  `rendered` is Review's latest render: the server judges `conflict` against it, so the list is stale until it lands. */
export function ReviewOverrides({ rendered }: { rendered?: RenderResult }) {
  const { state, dispatch } = useStore()
  const revision = state.overridesRevision
  const source = state.loaded?.source
  const [overrides, setOverrides] = useState<Override[]>()
  const [error, setError] = useState<string>()
  const [removing, setRemoving] = useState<string>()
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    fetchOverrides(controller.signal).then(
      (list) => {
        setOverrides(list.overrides)
        setError(undefined)
      },
      (err: Error) => controller.signal.aborted || setError(err.message),
    )
    return () => controller.abort()
  }, [revision, rendered])

  async function remove(path: string) {
    setRemoving(undefined)
    setBusy(true)
    try {
      setOverrides((await removeOverride(path)).overrides)
      setError(undefined)
      dispatch({ type: 'overridesChanged' })
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  if (!overrides && !error) return null
  const list = overrides ?? []
  return (
    <div className="panel">
      <h3>{overridesHeading(list.length)}</h3>
      <p className="hint">{OVERRIDES_HINT}</p>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {overrides && list.length === 0 && <p className="hint">{NO_OVERRIDES}</p>}
      {list.length > 0 && (
        <ul className="open-questions" aria-label="Overrides">
          {list.map((o) => (
            <li key={o.path}>
              <code>{o.path}</code>
              <span className="stage">{originText(o, source)}</span>
              <span className="hint">{lineText(o.line)}</span>
              {o.conflict && (
                <span className="badge" title={CONFLICT_HINT}>
                  {CONFLICT_BADGE}
                </span>
              )}
              <button type="button" className="link" disabled={busy} aria-label={`${REMOVE_LABEL} ${o.path}`} onClick={() => setRemoving(o.path)}>
                {REMOVE_LABEL}
              </button>
            </li>
          ))}
        </ul>
      )}
      {list.some((o) => o.conflict) && <p className="hint">{CONFLICT_HINT}</p>}
      {removing !== undefined && (
        <ConfirmDialog
          title={REMOVE_TITLE}
          cancelLabel={REMOVE_CANCEL}
          confirmLabel={REMOVE_CONFIRM}
          onCancel={() => setRemoving(undefined)}
          onConfirm={() => void remove(removing)}
        >
          <p>{removeText(removing)}</p>
        </ConfirmDialog>
      )}
    </div>
  )
}
