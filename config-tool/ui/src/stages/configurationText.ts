/** Stage 6 copy: page headings, field hints, the notes on values a loaded file keeps or loses and Review's page summary (ADR 0044). */
import { PageStatus } from '../api/configuration'
import { joinTitles } from './featuresText'

export const CONFIGURATION_HEADING = 'Configuration'
export const NO_PAGES_TEXT = 'No feature is on, so there is nothing to configure.'
export const NO_PAGES_LINK = 'Choose features ↗'
export const NO_QUESTIONS_TEXT = 'This feature uses the chart defaults; there is nothing to configure yet.'
export const LOADING_TEXT = 'Loading the features to configure…'
export const GUIDE_LINK = 'Guide ↗'
export const CLEAR_LABEL = 'Use the chart default'
export const ADD_ENTRY = 'Add'
export const SELECTOR_NAMESPACE = 'Namespace'
export const SELECTOR_LABELS = 'Pod labels'
export const SELECTOR_LABELS_HINT = 'key=value, separated by commas'
export const ON_LABEL = 'On'
export const OFF_LABEL = 'Off'
export const SECRET_HINT = 'The name of an existing Secret only, never its value.'
export const KEPT_NOTE =
  'The loaded file sets this value, so it renders exactly as written and an answer here has no effect. To change it, edit or delete it in the values file and open the file again.'
export const UNDERIVED_NOTE =
  "The loaded file had a value the tool could not read back. Answer it here, or open the file's .dscprofile.yaml to restore your earlier answer; otherwise it is dropped from the generated file."
export const NEEDS_CONFIGURATION = 'needs configuration'
export const PAGES_LABEL = 'Features to configure'
export const REVIEW_HEADING = 'Feature configuration'
export const REVIEW_NO_PAGES = 'None: no feature is on.'

// How Review names a page's status (USER_JOURNEY.md Stage 6).
const STATUS_TEXT: Record<PageStatus, string> = {
  [PageStatus.Defaults]: 'using defaults',
  [PageStatus.Incomplete]: 'incomplete',
  [PageStatus.Configured]: 'configured',
}

/** How Review names a page's status. */
export function statusText(status: PageStatus): string {
  return STATUS_TEXT[status]
}

/** Review's line naming a page's required questions that are still unanswered. */
export function missingText(labels: readonly string[]): string {
  return `Missing: ${joinTitles(labels)}`
}

/** Review's line naming a page's answered questions. */
export function answeredText(labels: readonly string[]): string {
  return `Answered: ${joinTitles(labels)}`
}

/** Review's line naming a page's questions whose loaded values render as written. */
export function keptFromFileText(labels: readonly string[]): string {
  return `Kept from the loaded file: ${joinTitles(labels)}`
}

/** Review's line naming a page's unanswered questions that follow their source (ADR 0045). */
export function inheritedText(labels: readonly string[]): string {
  return `Inherited: ${joinTitles(labels)}`
}

/** Review's line naming a page's inherited questions given their own value. */
export function overriddenText(labels: readonly string[]): string {
  return `Overridden: ${joinTitles(labels)}`
}

/** Badge of an inherited question's value while it follows its source. */
export const INHERITED_BADGE = 'inherited'
/** The button that turns an inherited value into the question's own answer. */
export const OVERRIDE_LABEL = 'Override'
/** The button that drops the override so the question follows its source again. */
export const RESET_INHERITED_LABEL = 'Reset to inherited'
/** Shown instead of an inherited value while its source is unresolved. */
export const INHERITED_PENDING = 'Inherited once the answer it comes from is given.'

/** The note after an overridden value naming what *Reset to inherited* gives back. */
export function wouldInherit(value: string): string {
  return `would be ${value} if inherited`
}

/** The note before an inherited question's source link: *inherited from Stage 3 ·*. */
export function inheritedFromText(stage: number): string {
  return `inherited from Stage ${stage} ·`
}

/** Review's line naming a page's questions a loaded marker lists but the load could not read back (ADR 0044). */
export function underivedText(labels: readonly string[]): string {
  return `${joinTitles(labels)}: set in the loaded file but not read back. Answer ${labels.length === 1 ? 'it' : 'them'} on this page, or the value is dropped from the generated file.`
}

/** The accessible name of Review's link to a page. */
export function configureLabel(title: string): string {
  return `Configure ${title}`
}

/** Why Stage 6 has no pages to show: the server refused to list them. */
export function pagesErrorText(message: string): string {
  return `The features to configure could not be listed: ${message}. Fix the errors listed on Review, or open the values file again if the message names it.`
}

/** "Chart keys: a, b" naming the subtrees a feature owns. */
export function chartKeysText(keys: readonly string[]): string {
  return `Chart keys: ${keys.join(', ')}`
}

/** How a chart default reads in a hint; empty when the chart has none. */
export function defaultText(value: unknown): string {
  if (value === null || value === undefined || value === '') return ''
  if (typeof value === 'boolean') return `chart default: ${value ? 'on' : 'off'}`
  if (Array.isArray(value)) return value.length === 0 ? '' : `chart default: ${value.join(', ')}`
  return `chart default: ${String(value)}`
}

/** The label of the button removing entry `index` of a list question. */
export function removeEntryLabel(label: string, index: number): string {
  return `Remove entry ${index + 1} of ${label}`
}

/** The label of the input of entry `index` of a list question. */
export function entryLabel(label: string, index: number): string {
  return `${label} entry ${index + 1}`
}

/** One podSelectors row as the list shows it: `namespace: key=value, key=value`. */
export function selectorText(namespace: string, labels: Record<string, string>): string {
  const pairs = Object.entries(labels).map(([k, v]) => `${k}=${v}`)
  return `${namespace}: ${pairs.join(', ')}`
}

/** The label of the input that takes a new entry of a list question. */
export function newEntryLabel(label: string): string {
  return `New entry of ${label}`
}

/** The label of the doc link of a question. */
export function aboutText(label: string): string {
  return `About ${label} ↗`
}
