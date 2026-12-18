/** Stage 6: the feature questions, their format checks and each page's status over the current answers (ADR 0044). */
import { PageStatus, type FeatureQuestions, type Page, type PodSelector, type Question, type QuestionType } from '../api/configuration'
import type { AnswerValue } from './answers'
import type { FoundationType } from '../api/foundations'
import { checkAnswer, MSG_PLAIN_LINE, MSG_STRING, PLAIN_LINE } from './foundations'
import { checkServiceTable, validServiceRows } from './services'

/** Most entries a stringList answer takes, `maxStringListItems` in Go. */
export const MAX_STRING_LIST_ITEMS = 256
/** Largest magnitude an integer answer takes, `maxExactInteger` in Go. */
export const MAX_EXACT_INTEGER = 2 ** 53

export const MSG_NUMBER = 'must be a finite number'
export const MSG_INTEGER = `must be a whole number between -${MAX_EXACT_INTEGER} and ${MAX_EXACT_INTEGER}`
export const MSG_STRING_LIST = 'must be a list of strings'
export const MSG_STRING_LIST_LENGTH = `must list at most ${MAX_STRING_LIST_ITEMS} entries`
export const MSG_POD_SELECTORS = 'must be a list of {namespace, podLabels} mappings'

/** Longest Kubernetes label value, `maxLabelValueLength` in Go. */
export const MAX_LABEL_VALUE_LENGTH = 63
// Kubernetes name rules, as `namespaceName`, `labelKey` and `labelValue` in Go spell them.
const NAMESPACE_NAME = /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/
const LABEL_KEY = /^([a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?\/)?[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$/
const LABEL_VALUE = /^([A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?)?$/

/** `msgSelectorShape(i)` names the podSelectors row that is not exactly a namespace and its labels. */
export function msgSelectorShape(index: number): string {
  return `[${index}] must be a mapping with exactly namespace and podLabels`
}

/** `msgSelectorNamespace(i)` names the podSelectors row whose namespace is not a namespace name. */
export function msgSelectorNamespace(index: number): string {
  return `[${index}].namespace must be a namespace name: lower-case letters, digits and '-'`
}

/** `msgSelectorLabels(i)` names the podSelectors row whose labels are empty or not valid Kubernetes labels. */
export function msgSelectorLabels(index: number): string {
  return `[${index}].podLabels must hold at least one valid Kubernetes label key and value`
}

/** `msgEntry(i)` names the stringList entry that is not a plain line, as a string answer must be. */
export function msgEntry(index: number): string {
  return `[${index}] ${MSG_PLAIN_LINE}`
}

/** `msgMinimum(m)` names a number or integer answer below its bound. */
export function msgMinimum(minimum: number): string {
  return `must be at least ${minimum}`
}

// The pattern types the question types share with the foundations, as `model.QuestionType.FoundationType` maps them.
const PATTERN_TYPES: Partial<Record<QuestionType, FoundationType>> = { string: 'string', url: 'url', bool: 'bool', enum: 'choice', secretRef: 'secretName', did: 'did' }

/** Why `value` is not a valid answer of `q`; undefined when it is. */
export function checkQuestion(q: Question, value: AnswerValue): string | undefined {
  const pattern = PATTERN_TYPES[q.type]
  if (pattern) return checkAnswer(pattern, value, q.options)
  if (q.type === 'stringList') return checkStringList(value)
  if (q.type === 'serviceTable') return checkServiceTable(q.services, value)
  if (q.type === 'podSelectors') return checkPodSelectors(value)
  if (typeof value !== 'number' || !Number.isFinite(value)) return MSG_NUMBER
  if (q.type === 'integer' && (!Number.isInteger(value) || Math.abs(value) > MAX_EXACT_INTEGER)) return MSG_INTEGER
  return q.minimum !== null && value < q.minimum ? msgMinimum(q.minimum) : undefined
}

/** Why `value` is not a podSelectors answer, mirroring `checkPodSelectors` in Go; undefined when it is. */
export function checkPodSelectors(value: AnswerValue): string | undefined {
  if (!Array.isArray(value)) return MSG_POD_SELECTORS
  if (value.length > MAX_STRING_LIST_ITEMS) return MSG_STRING_LIST_LENGTH
  for (const [i, row] of (value as unknown[]).entries()) {
    if (!isSelectorShape(row)) return msgSelectorShape(i)
    if (!NAMESPACE_NAME.test(row.namespace)) return msgSelectorNamespace(i)
    const labels = Object.entries(row.podLabels)
    const bad = (k: string, v: unknown) => !LABEL_KEY.test(k) || typeof v !== 'string' || v.length > MAX_LABEL_VALUE_LENGTH || !LABEL_VALUE.test(v)
    if (labels.length === 0 || labels.some(([k, v]) => bad(k, v))) return msgSelectorLabels(i)
  }
  return undefined
}

function isSelectorShape(row: unknown): row is PodSelector {
  if (typeof row !== 'object' || row === null || Array.isArray(row) || Object.keys(row).length !== 2) return false
  const { namespace, podLabels } = row as Record<string, unknown>
  return typeof namespace === 'string' && typeof podLabels === 'object' && podLabels !== null && !Array.isArray(podLabels)
}

function checkStringList(value: AnswerValue): string | undefined {
  if (!Array.isArray(value)) return MSG_STRING_LIST
  if (value.length > MAX_STRING_LIST_ITEMS) return MSG_STRING_LIST_LENGTH
  const bad = value.findIndex((e) => typeof e !== 'string' || !PLAIN_LINE.test(e))
  if (bad >= 0) return typeof value[bad] === 'string' ? msgEntry(bad) : MSG_STRING
  return undefined
}

/** Every question of `features`, in declared order. */
export function allQuestions(features: readonly FeatureQuestions[] | undefined): Question[] {
  return (features ?? []).flatMap((f) => f.questions)
}

/** The feature declaring the question whose answer id is `id`; undefined for any other answer. */
export function questionFeature(features: readonly FeatureQuestions[] | undefined, id: string): FeatureQuestions | undefined {
  return features?.find((f) => f.questions.some((q) => q.answerId === id))
}

/** The format error of every given question answer, by answer id. */
export function questionErrors(values: Record<string, AnswerValue>, features: readonly FeatureQuestions[] | undefined): Record<string, string> {
  const errors: Record<string, string> = {}
  for (const q of allQuestions(features)) {
    const value = values[q.answerId]
    const error = value === undefined ? undefined : checkQuestion(q, value)
    if (error !== undefined) errors[q.answerId] = error
  }
  return errors
}

/** `values` without the question answers that have a format error, which the server would refuse. A services table
 *  keeps its valid rows instead, so a draft row never drops the edits and removed seeds next to it. */
export function withoutInvalidQuestions(values: Record<string, AnswerValue>, features: readonly FeatureQuestions[] | undefined): Record<string, AnswerValue> {
  const errors = questionErrors(values, features)
  if (Object.keys(errors).length === 0) return values
  const tables = new Map(allQuestions(features).filter((q) => q.type === 'serviceTable').map((q) => [q.answerId, q]))
  const out: Record<string, AnswerValue> = {}
  for (const [id, value] of Object.entries(values)) {
    const table = tables.get(id)
    if (errors[id] === undefined) out[id] = value
    else if (table && Array.isArray(value)) {
      const rows = validServiceRows(table.services, value)
      if (rows.length > 0) out[id] = rows
    }
  }
  return out
}

/** `page` reclassified over the current answers, as `configuration.page` in Go: the server's last answer may lag an
 *  edit, while kept and underived come from the loaded file and stay. An answer with a format error is no answer. */
export function currentPage(page: Page, features: readonly FeatureQuestions[] | undefined, values: Record<string, AnswerValue>): Page {
  const declared = features?.find((f) => f.feature === page.feature)?.questions ?? []
  const errors = questionErrors(values, features)
  const given = (id: string) => values[id] !== undefined && errors[id] === undefined
  const kept = page.kept.filter((id) => page.questions.includes(id))
  const answered = page.questions.filter((id) => !kept.includes(id) && given(id))
  const underived = page.underived.filter((id) => !given(id))
  const inheriting = new Set(declared.filter((q) => q.inheritsFrom).map((q) => q.answerId))
  const overridden = answered.filter((id) => inheriting.has(id))
  // Whether a source resolves is the server's call; a reset override counts as inherited until it answers again.
  const inherited = page.questions.filter((id) => !kept.includes(id) && !given(id) && (page.inherited.includes(id) || page.overridden.includes(id)))
  const required = new Set(declared.filter((q) => q.required).map((q) => q.answerId))
  // Whether a services table is complete depends on its rows, which only the server judges.
  const tables = new Set(declared.filter((q) => q.type === 'serviceTable').map((q) => q.answerId))
  const missing = page.questions.filter(
    (id) => (tables.has(id) ? page.missing.includes(id) : required.has(id) && !given(id)) && !kept.includes(id) && !inherited.includes(id),
  )
  const status = missing.length > 0 ? PageStatus.Incomplete : answered.length + kept.length === 0 ? PageStatus.Defaults : PageStatus.Configured
  return { ...page, answered, kept, underived, inherited, overridden, missing, status }
}

/** Every listed page reclassified over the current answers by `currentPage`; empty before the server listed them. */
export function currentPages(pages: readonly Page[] | undefined, features: readonly FeatureQuestions[] | undefined, values: Record<string, AnswerValue>): Page[] {
  return (pages ?? []).map((p) => currentPage(p, features, values))
}

/** Whether a page counts as needing configuration: it has questions and is not configured. */
export function needsConfiguration(page: Page): boolean {
  return page.questions.length > 0 && page.status !== PageStatus.Configured
}

/** The page Stage 6 shows: the chosen one while it exists, else the first; undefined without pages. */
export function shownPage(pages: readonly Page[] | undefined, chosen: string | undefined): Page | undefined {
  return pages?.find((p) => p.feature === chosen) ?? pages?.[0]
}

/** The page `offset` steps from the shown one, or undefined past either end. */
export function neighbourPage(pages: readonly Page[] | undefined, chosen: string | undefined, offset: number): Page | undefined {
  const shown = shownPage(pages, chosen)
  return shown && pages?.[pages.indexOf(shown) + offset]
}

/** The title of the feature a page configures; its id until the questions are loaded. */
export function pageTitle(features: readonly FeatureQuestions[] | undefined, feature: string): string {
  return features?.find((f) => f.feature === feature)?.title ?? feature
}
