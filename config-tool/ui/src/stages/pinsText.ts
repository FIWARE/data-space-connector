/** UI copy of S7 Review's "Set by hand" section, apart from the component so fast refresh keeps working. */
import type { AnswerLabel } from '../api/render'
import { isStageId, stageNumber, StageId } from '../state/stageIds'

/** Heading of the section. */
export const PINS_HEADING = 'Set by hand'
/** What a pin means for the user. */
export const PINS_HINT = 'These values keep what they were set to when the answers they would follow change, such as the base domain.'

/** A given answer kept while the answers it would derive from change, on Foundations and Review. */
export const PINNED_LABEL = 'pinned, not updated'
/** The button that drops an answer pin, so the value follows its sources again. */
export const RESET_PIN_LABEL = 'Reset'
/** Why a leaf pin has no reset: the loaded file keeps it, and the profile never copies the file's overrides (ADR 0025). */
export const LEAF_PIN_HINT = 'kept from the loaded file — change or remove the key there and load it again'
/** The prefix of the sources a pin would follow. */
export const SOURCES_LABEL = 'from'

/** The note after a pinned value whose derived value differs. */
export function wouldDerive(derived: string): string {
  return `would be ${derived} if derived`
}

/** A label asked on another stage than the one naming it: *Stage 6 · Status list server domain*. */
export function stageLabelText(stage: number, label: string): string {
  return `Stage ${stage} · ${label}`
}

/** An answer id by its server-sent label, prefixed with its stage unless Stage 3 asks it or the bundle does not know
 *  it; the id when the bundle has no label. */
export function answerLabelText(entry: AnswerLabel): string {
  const label = entry.label || entry.id
  return !isStageId(entry.stage) || entry.stage === StageId.Foundations ? label : stageLabelText(stageNumber(entry.stage), label)
}

/** Heading of the list of tool-written table elements the output drops (ADR 0046). */
export const RETIRED_HEADING = 'Removed from the loaded file'
/** What a retired element means for the user. */
export const RETIRED_HINT =
  'The services table wrote these routes and registrations into the loaded file and no longer produces them, so the generated file leaves them out.'

/** One retired element: its list and key, and the service it belonged to when known. */
export function retiredText(list: string, key: string, service: string): string {
  return service ? `${service}: ${list} ${key}` : `${list} ${key}`
}
