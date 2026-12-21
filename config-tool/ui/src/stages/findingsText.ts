/** UI copy of the L2 findings on S3 Foundations and S7 Review, apart from the components so fast refresh keeps working. */
import type { Finding, Severity } from '../api/render'
import { STAGE_LABELS, StageId } from '../state/stageIds'

/** Heading of Review's section. */
export const FINDINGS_HEADING = 'Findings'
/** Why a warning does not stop the user. */
export const FINDINGS_HINT = 'Warnings never block generating values.yaml; only errors do.'
/** The link to a finding's doc. */
export const READ_MORE = 'Read more ↗'
/** How a finding names its severity. */
export const SEVERITY_LABELS: Record<Severity, string> = { error: 'Error', warning: 'Warning', info: 'Info' }

/** The number the rail shows for the first stage. */
const FIRST_STAGE_NUMBER = 1

/** "Stage 3 · Foundations" for the foundations stage, numbered in rail order. */
export function stageName(stage: StageId): string {
  return `Stage ${Object.values(StageId).indexOf(stage) + FIRST_STAGE_NUMBER} · ${STAGE_LABELS[stage]}`
}

/** Where an L3 finding points in the chart: `template:line`, or the template alone without a line. */
export function templateLocation(f: Pick<Finding, 'template' | 'line'>): string | undefined {
  if (!f.template) return undefined
  return f.line ? `${f.template}:${f.line}` : f.template
}

/** The link text that takes a finding to its field. */
export const GO_TO = 'go ↗'

/** The accessible name of the link to a field. */
export function goToLabel(label: string): string {
  return `Go to ${label}`
}

/** The accessible name of the link that opens a key in the Expert editor. */
export function openInExpertLabel(path: string): string {
  return `Open ${path} in Expert`
}

/** A finding's values path as its detail, with the composed file's line when known. */
export function pathDetail(f: Pick<Finding, 'path' | 'pathLine'>): string | undefined {
  if (!f.path) return undefined
  return f.pathLine ? `${f.path} (line ${f.pathLine})` : f.path
}

/** A stable list key of a finding. */
export function findingKey(f: Finding): string {
  return `${f.layer} ${f.rule} ${f.field} ${f.related ?? ''} ${f.template ?? ''} ${f.line ?? ''} ${f.path ?? ''} ${f.message}`
}
