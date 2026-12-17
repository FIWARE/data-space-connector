/** Copy of the Expert YAML editor, and the line separator a text uses (ADR 0047, Decision 4). */
import type { ExpertSave } from '../api/expert'

export const EDITOR_HEADING = 'YAML editor'
export const EDITOR_LABEL = 'Generated values file'
export const EDITOR_HINT =
  'The file the tool would write: your answers rendered over the overrides. Lines marked in the gutter are written by the tool.'
export const OWNED_TOOLTIP = 'Written by the tool from your answers; editing it creates a conflict (resolved on Review)'
export const SAVE_LABEL = 'Save'
export const VALIDATE_LABEL = 'Validate'
export const RELOAD_LABEL = 'Reload the file'
export const LOADING_TEXT = 'Composing the values file…'
export const STALE_TEXT = 'The generated file changed since the editor opened it, so the save was not applied. Reload to edit the current file.'
export const NOTHING_CHANGED = 'Nothing changed.'
export const HAND_HEADING = 'New overrides'
export const REMOVED_HEADING = 'Removed overrides (the render or the chart default applies again)'
export const RERENDERED_HEADING = 'Re-rendered: deleting a rendered key is not an override'
export const UNPLACED_HEADING = 'Schema findings'

const CRLF = '\r\n'
const LF = '\n'
const CR = '\r'

/** The line separator text uses, by its first line break; LF for a text without one. CodeMirror otherwise joins with LF. */
export function lineSeparator(text: string): string {
  const i = text.search(/[\r\n]/)
  if (i < 0 || text[i] === LF) return LF
  return text.startsWith(CRLF, i) ? CRLF : CR
}

/** Whether a save changed nothing in the layer. */
export function nothingChanged(report: Pick<ExpertSave, 'hand' | 'removed' | 'rerendered'>): boolean {
  return report.hand.length === 0 && report.removed.length === 0 && report.rerendered.length === 0
}

/** Why the file could not be composed. */
export function loadErrorText(message: string): string {
  return `The values file could not be composed: ${message}`
}

/** The line a validation run reports: valid, or how many errors and where they show (marked lines, the list, or both). */
export function validateSummary(schemaVersion: string, errors: number, unplaced = 0): string {
  if (errors === 0) return `Valid against chart ${schemaVersion}.`
  const where = unplaced === 0 ? 'the marked lines' : unplaced === errors ? 'the list below' : 'the marked lines and the list below'
  return `${errors} schema ${errors === 1 ? 'error' : 'errors'} against chart ${schemaVersion}; see ${where}.`
}

/** A refusal's sentence, prefixed with the path it concerns. */
export function refusalLine(path: string, sentence: string): string {
  return path === '' ? sentence : `${path}: ${sentence}`
}
