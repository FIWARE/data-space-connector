/** UI copy of Review's Overrides panel and of the question before a load drops hand overrides (ADR 0047, Decision 10). */
import type { Override } from '../api/overrides'

/** Heading of Review's panel, with the layer's count. */
export function overridesHeading(count: number): string {
  return `Overrides (${count})`
}
/** What the panel lists. */
export const OVERRIDES_HINT = 'Keys kept exactly as written, over whatever the answers render. Removing one lets the answers or the chart default apply again.'
/** The panel without an override. */
export const NO_OVERRIDES = 'None: every key comes from your answers or the chart defaults.'
/** Origin of a key set in the Advanced section or the Expert editor. */
export const HAND_ORIGIN = 'hand-edited here'
/** Origin of a generated key no answer writes any more, kept because its block cannot be retired safely. */
export const KEPT_ORIGIN = 'generated earlier, no longer written by any answer'
/** Badge of an override on a key the tool writes. */
export const CONFLICT_BADGE = 'conflict'
/** Why a conflict is only flagged for now. */
export const CONFLICT_HINT = 'The tool also writes this key from your answers; the override wins. Resolved in a later version (US-9.4).'
/** The row's remove button. */
export const REMOVE_LABEL = 'Remove'
/** The confirm dialog's title. */
export const REMOVE_TITLE = 'Remove this override?'
/** The confirm dialog's buttons. */
export const REMOVE_CANCEL = 'Keep it'
export const REMOVE_CONFIRM = 'Remove'
/** The link of a schema finding. */
export const OPEN_EXPERT = 'open in Expert ↗'

/** Where an override comes from; `source` is the loaded file's name. */
export function originText(override: Pick<Override, 'origin'>, source?: string): string {
  switch (override.origin) {
    case 'hand':
      return HAND_ORIGIN
    case 'kept':
      return KEPT_ORIGIN
    default:
      return `loaded from ${source ?? 'the opened file'}`
  }
}

/** The line column of a row; line 0 means the key has no line of its own. */
export function lineText(line: number): string {
  return line > 0 ? `line ${line}` : ''
}

/** What removing path does. */
export function removeText(path: string): string {
  return `${path} leaves the overrides; the answers or the chart default apply to it again.`
}

/** The dialog's title before a load or open drops hand overrides. */
export const DROP_TITLE = 'Drop the hand-made overrides?'
/** The dialog's buttons. */
export const DROP_CANCEL = 'Keep them'
export const DROP_CONFIRM = 'Open and drop them'

/** What opening another file or profile does to count hand overrides. */
export function dropText(count: number): string {
  const keys = count === 1 ? '1 hand-made override lives' : `${count} hand-made overrides live`
  return `${keys} only in this session until the values file is written. Opening another file or profile replaces them.`
}
