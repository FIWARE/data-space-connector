/** Asks before a load or profile open replaces a layer that holds hand overrides (ADR 0047, Decision 10). */
import { useRef, useState, type ReactNode } from 'react'
import { fetchOverrides } from '../api/overrides'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { DROP_CANCEL, DROP_CONFIRM, DROP_TITLE, dropText } from './overridesText'

/** `guard(action)` runs action at once without hand overrides, else after the user confirms in `dialog`.
 *  A failed listing runs action too: the load reaches the same server and reports its own failure.
 *  While a listing or a dialog is open, further calls are dropped; callers OR `checking` into their busy state. */
export function useHandGuard(): { guard: (action: () => void) => Promise<void>; dialog: ReactNode; checking: boolean } {
  const [pending, setPending] = useState<{ action: () => void; count: number }>()
  const [checking, setChecking] = useState(false)
  // A ref, not the state: two clicks in one render would both still read checking as false.
  const inFlight = useRef(false)

  async function guard(action: () => void) {
    if (inFlight.current || pending) return
    inFlight.current = true
    setChecking(true)
    try {
      const count = await fetchOverrides().then(
        (list) => list.overrides.filter((o) => o.origin === 'hand').length,
        () => 0,
      )
      if (count === 0) action()
      else setPending({ action, count })
    } finally {
      inFlight.current = false
      setChecking(false)
    }
  }

  const dialog = pending && (
    <ConfirmDialog
      title={DROP_TITLE}
      cancelLabel={DROP_CANCEL}
      confirmLabel={DROP_CONFIRM}
      onCancel={() => setPending(undefined)}
      onConfirm={() => {
        setPending(undefined)
        pending.action()
      }}
    >
      <p>{dropText(pending.count)}</p>
    </ConfirmDialog>
  )
  return { guard, dialog, checking }
}
