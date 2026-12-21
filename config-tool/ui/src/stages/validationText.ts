/** UI copy of Review's validation pane (ADR 0049), apart from the component so fast refresh keeps working. */
import type { Layer, Severity } from '../api/render'
import type { LayerStatus, ValidationResult } from '../api/validate'

/** Heading of the pane. */
export const VALIDATION_HEADING = 'Validation'
/** What the pane checks and why it does not run on every edit. */
export const VALIDATION_HINT =
  'Checks the values against the chart’s schema, the bundle’s rules and a helm template of the chart. The render takes seconds, so it runs when Review opens and when asked.'
/** The button that runs the gate again. */
export const VALIDATE_AGAIN = 'Validate again'
/** Shown while the gate runs. */
export const VALIDATING = 'Validating…'
/** Shown while an answer is missing or invalid, so the gate cannot run. */
export const VALIDATION_WAITING = 'Answer the questions first: validation needs a valid set of answers.'
/** Shown once the answers changed after the shown result was computed. */
export const VALIDATION_STALE = 'Answers changed since this result. Validate again before generating.'
/** Prefix of a failed request. */
export const VALIDATION_FAILED = 'Validation failed'
/** Shown when every layer that ran found nothing. */
export const NO_FINDINGS = 'No findings.'
/** The Generate action, which US-7.1 wires. */
export const GENERATE_LABEL = 'Generate values.yaml'
/** Why Generate is disabled while an error blocks it. */
export const GENERATE_BLOCKED = 'Fix the errors first.'
/** Why Generate is disabled before a validation result. */
export const GENERATE_UNVALIDATED = 'Validate first.'
/** Why Generate is disabled while the result is older than the answers. */
export const GENERATE_STALE = 'Answers changed: validate again.'
/** Why Generate is disabled while nothing writes the file. */
export const GENERATE_COMING_IN = 'Writing values.yaml comes with Epic 7.'

/** How the pane names a layer. */
export const LAYER_LABELS: Record<Layer, string> = { schema: 'L1 schema', rules: 'L2 rules', render: 'L3 render', cluster: 'L4 cluster' }
/** The order layers are grouped in. */
export const LAYER_ORDER: readonly Layer[] = ['schema', 'rules', 'render', 'cluster']
/** How the pane heads a severity group. */
export const SEVERITY_HEADINGS: Record<Severity, string> = { error: 'Errors', warning: 'Warnings', info: 'Notes' }
/** The order severity groups are shown in: errors first. */
export const SEVERITY_ORDER: readonly Severity[] = ['error', 'warning', 'info']

const SINGLE = 1

function count(n: number, noun: string): string {
  return `${n} ${noun}${n === SINGLE ? '' : 's'}`
}

/** The gate line: "Generation blocked: 2 errors" or "Ready to generate (1 warning)". */
export function gateLine(result: ValidationResult): string {
  const of = (severity: Severity) => result.findings.filter((f) => f.severity === severity).length
  return result.blocking ? `Generation blocked: ${count(of('error'), 'error')}` : `Ready to generate (${count(of('warning'), 'warning')})`
}

/** What a layer status says: why the layer did not run, or which part of it was skipped; undefined for a full run. */
export function layerNote(status: LayerStatus): string | undefined {
  if (status.ran && !status.reason) return undefined
  const label = LAYER_LABELS[status.layer]
  if (!status.ran) return `${label} not run${status.reason ? `: ${status.reason}` : ''}`
  return `${label} partly skipped: ${status.reason}`
}
