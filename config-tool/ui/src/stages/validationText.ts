/** UI copy of Review's validation pane (ADR 0049), its Generate action and YAML pane (ADR 0051), apart from the component so fast refresh keeps working. */
import type { Layer, Severity } from '../api/render'
import type { LayerStatus, ValidationResult } from '../api/validate'

const SINGLE = 1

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
/** The Generate action, which writes the export bundle (ADR 0052). */
export const GENERATE_LABEL = 'Generate'
/** What Generate writes, in the mockup's words. */
export const GENERATE_HINT = 'Generate writes values.yaml + .dscprofile.yaml + NEXT_STEPS.md into one folder.'
/** Why Generate is disabled while an error blocks it. */
export const GENERATE_BLOCKED = 'Fix the errors first.'
/** Why Generate is disabled before a validation result. */
export const GENERATE_UNVALIDATED = 'Validate first.'
/** Why Generate is disabled while the result is older than the answers. */
export const GENERATE_STALE = 'Answers changed: validate again.'
/** Why Generate is disabled while a write runs. */
export const GENERATE_RUNNING = 'Writing the bundle…'
/** Why Generate is disabled until the render has named the bundle's files. */
export const GENERATE_UNNAMED = 'Waiting for the file names.'
/** Why Generate is disabled when the render that names the bundle's files failed. */
export const GENERATE_UNNAMED_FAILED = 'The file names could not be computed: the render failed.'
/** Why Generate is disabled while the folder field is empty. */
export const GENERATE_NO_DIR = 'Choose a folder.'

/** Label of the bundle directory field. */
export const OUTPUT_LABEL = 'Write the bundle into'
/** What the directory defaults to and what happens to an unsaved profile. */
export const OUTPUT_HINT = 'Defaults to the profile’s folder. An unsaved profile needs no Save first: the bundle writes it.'
/** Heading of the file names the bundle will use. */
export const BUNDLE_FILES_LABEL = 'Files'
/** Why a different folder moves the session to a new profile, keeping each profile next to its values file. */
export function otherDirText(profilePath: string): string {
  return (
    'The profile is written beside the values in this folder and becomes the one in use. ' +
    `${profilePath} and its values file stay as they are.`
  )
}
/** Why an unsaved session cannot replace the values file it loaded: the browser uploads bytes, never the file's folder. */
export function unsavedLoadedHint(valuesName: string): string {
  return `To replace the values file you loaded, save the profile beside it first; otherwise choose a folder without a ${valuesName}.`
}
/** Title of the question before replacing a foreign profile or NEXT_STEPS.md. */
export const BUNDLE_EXISTS_TITLE = 'Replace existing files?'
/** The button that retries with those files replaced. */
export const BUNDLE_EXISTS_CONFIRM = 'Replace'
/** What replacing those files means. */
export const BUNDLE_EXISTS_TEXT = 'These files exist and were not written by this profile. Replacing them loses their content:'
/** Title of the question before writing onto the loaded file. */
export const OVERWRITE_TITLE = 'Overwrite the loaded file?'
/** The button that writes onto the loaded file. */
export const OVERWRITE_CONFIRM = 'Overwrite'
/** The button that keeps the loaded file as it is. */
export const OVERWRITE_CANCEL = 'Cancel'
/** Prefix of a failed write. */
export const GENERATE_FAILED = 'Nothing was written'
/** Why a write onto another existing file is refused, and what Open does to the session saved at `profilePath`. */
export function conflictText(profilePath: string): string {
  return (
    'That file exists and is not the values file you loaded. dsc-config writes only onto the file it read, so no key of it is lost: choose another folder, or open the file. ' +
    `Opening it starts a new session from that file; this configuration stays saved in ${profilePath}.`
  )
}
/** The button that opens another existing values file. */
export const OPEN_OTHER = 'Open…'
/** Label of the file input behind OPEN_OTHER. */
export const OPEN_OTHER_INPUT = 'Values file to open'
/** Heading of the files a bundle write wrote. */
export const WRITTEN_HEADING = 'Wrote the bundle'
/** How a written file's action reads in the outcome list. */
export const FILE_ACTION: Record<'created' | 'replaced', string> = { created: 'Created', replaced: 'Replaced' }
/** Heading of the keys a write deleted. */
export const RETIRED_HEADING = 'Removed, because no answer writes them any more'

/** What writing onto the loaded file does to it. */
export function overwriteText(path: string): string {
  return `${path} is the file you loaded. Generating rewrites the keys dsc-config owns in it and keeps every other key and comment as it is.`
}

/** Heading of the cleared answers an open kept in the file. */
export const HELD_HEADING = 'Cleared answers kept in the file'
/** The notice of cleared answers an open did not seed back (ADR 0051 § 8). */
export function heldAnswersText(count: number): string {
  return `${count === SINGLE ? 'An answer you cleared is' : 'Answers you cleared are'} still in the file, under a dsc-config:owned marker someone edited. Their keys stay until you remove them under Overrides with Remove:`
}

/** Heading of the YAML pane. */
export const YAML_HEADING = 'values.yaml'
/** The pane's views: the file generate writes, its diff against the loaded file, and the loaded file. */
export const YAML_VIEWS = { generated: 'generated', diff: 'diff', loaded: 'as loaded' } as const
/** What the highlighted lines are. */
export const YAML_OWNED_HINT = 'Highlighted lines sit under a dsc-config:owned marker and are rewritten on every generate.'
/** Shown before a render produced a file. */
export const YAML_EMPTY = 'Nothing rendered yet: answer the questions first.'
/** Shown when the generated file equals the loaded one. */
export const YAML_UNCHANGED = 'Generating writes the loaded file back unchanged.'

/** How the pane names a layer. */
export const LAYER_LABELS: Record<Layer, string> = { schema: 'L1 schema', rules: 'L2 rules', render: 'L3 render', cluster: 'L4 cluster' }
/** The order layers are grouped in. */
export const LAYER_ORDER: readonly Layer[] = ['schema', 'rules', 'render', 'cluster']
/** How the pane heads a severity group. */
export const SEVERITY_HEADINGS: Record<Severity, string> = { error: 'Errors', warning: 'Warnings', info: 'Notes' }
/** The order severity groups are shown in: errors first. */
export const SEVERITY_ORDER: readonly Severity[] = ['error', 'warning', 'info']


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
