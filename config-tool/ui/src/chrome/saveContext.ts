/** The save action the rail, Review and ⌘S share, apart from SaveProvider so fast refresh keeps working. */
import { createContext, useContext } from 'react'
import type { AppState } from '../state/reducer'

/** What useSave hands out; `saved` names the profile last written, until answers, markers or the load change. */
export interface SaveValue {
  save: () => void
  /** Saves like `save`, then calls `then` with the written path; a dialog closed without saving drops it. */
  saveThen: (then: (path: string) => void) => void
  /** Marks the profile at `path` written by someone else (Generate) from `from`; it counts as saved once the store
   *  holds those answers and markers, whatever the load became. */
  recordSaved: (path: string, from: Pick<AppState, 'answers' | 'open'>) => void
  busy: boolean
  saved?: string
  /** Why saving is off, e.g. in the local trial; `save` is then a no-op. */
  disabledReason?: string
}

/** Context SaveProvider fills; null outside the chrome. */
export const SaveContext = createContext<SaveValue | null>(null)

/** The shared save action; throws outside a SaveProvider. */
export function useSave(): SaveValue {
  const value = useContext(SaveContext)
  if (!value) {
    throw new Error('useSave must be used inside a SaveProvider')
  }
  return value
}
