/** Copy of a Stage 6 page's Advanced section, one sentence per refusal code (ADR 0047, MOCKUPS.md S6). */
import { RefusalReason } from '../api/overrides'

export const ADVANCED_FOOTER = 'Anything you set here is kept exactly as typed and never re-rendered.'
export const SEARCH_LABEL = 'Search chart keys'
export const SEARCH_PLACEHOLDER = 'search…'
export const ONLY_CHANGED_LABEL = 'only changed'
export const SET_LABEL = 'Set'
export const REMOVE_LABEL = 'Remove'
export const NOT_SET_TEXT = 'not set'
export const LOADING_TEXT = 'Loading the chart keys…'
export const NO_MATCH_TEXT = 'No chart key matches.'
export const ADD_HEADING = 'Add a key'
export const ADD_PATH_LABEL = 'Key path'
export const ADD_VALUE_LABEL = 'Value (YAML)'
export const ADD_LABEL = 'Add key'
export const REPLACE_TITLE = 'Replace the loaded file’s overrides?'
export const REPLACE_TEXT =
  'This edit names no loaded values file, so the overrides the session holds from one are dropped and only this edit is kept.'
export const REPLACE_CONFIRM = 'Replace'
export const REPLACE_CANCEL = 'Keep them'

const REFUSAL_TEXT: Record<RefusalReason, string> = {
  [RefusalReason.AliasPath]: 'This key sits below a YAML alias; edit the anchor it points to in the Expert editor.',
  [RefusalReason.MergeKey]: 'This key is inherited through a << merge key; edit the mapping it comes from in the Expert editor.',
  [RefusalReason.DuplicateKey]: 'The YAML names the same key twice; keep one of them.',
  [RefusalReason.UnsupportedScalar]: 'The loaded file writes this value in a form the tool cannot patch; edit it in the Expert editor.',
  [RefusalReason.AnchorInUse]: 'Other keys refer to this value through its anchor; edit it in the Expert editor.',
  [RefusalReason.NotMapping]: 'A key on this path holds a value, not a mapping, so nothing can be set below it.',
  [RefusalReason.InvalidYaml]: 'This is not valid YAML.',
  [RefusalReason.MultiDocument]: 'Enter one YAML value, not several documents.',
  [RefusalReason.SecretKey]: 'This key holds a secret; set it through a Secret reference instead.',
  [RefusalReason.OutsideFeature]: 'This key is not one of this feature’s chart keys.',
  [RefusalReason.OwnedKey]: 'The tool writes this key from your answers; change it through the fields above or in the Expert editor.',
  [RefusalReason.FlowContext]: 'The key sits inside a { … } mapping, which takes no multi-line value; edit it in the Expert editor.',
  [RefusalReason.Schema]: 'The chart’s schema refuses this value.',
}

/** The summary of a page's Advanced section; the count shows once the rows are loaded. */
export function summaryText(count?: number): string {
  return count === undefined ? 'Advanced' : `Advanced (${count} chart ${count === 1 ? 'key' : 'keys'})`
}

/** A row's chart default as the mockup words it. */
export function defaultText(value: unknown): string {
  return value === null || value === undefined ? NOT_SET_TEXT : `default ${JSON.stringify(value)}`
}

/** The sentence for a refusal code; the server's message for a code this UI does not know. */
export function refusalText(reason: string, message: string): string {
  return REFUSAL_TEXT[reason as RefusalReason] ?? message
}

/** Why the rows could not be listed. */
export function fieldsErrorText(message: string): string {
  return `The chart keys could not be listed: ${message}`
}
