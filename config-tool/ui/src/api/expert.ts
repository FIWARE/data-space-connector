/** POST and PUT /api/expert, POST /api/validate: the Expert YAML editor over the composed file (ADR 0047, Decision 4). */
import { ApiError, api } from './client'
import { REASON_REPLACES_LAYER } from './overrides'
import type { Profile } from './profile'
import type { Finding } from './render'

const HTTP_CONFLICT = 409

/** A unit the render wrote; `line` is its key line in the composed text. */
export interface OwnedLine {
  path: string
  line: number
}

/** The composed file as the editor opens it; `sha256` is the base a save names. */
export interface ExpertText {
  text: string
  sha256: string
  owned: OwnedLine[]
  /** The schema findings of the composed file; `line` places them. */
  findings: Finding[]
}

/** What a save changed (`overrides.ReplaceReport`) and the file composed from the new layer. */
export interface ExpertSave extends ExpertText {
  /** Hand paths the save added. */
  hand: string[]
  /** Layer entries the text no longer holds; the render or the chart default applies there. */
  removed: string[]
  /** Rendered keys the text deleted; the render writes them again. */
  rerendered: string[]
}

/** One save of the editor's text over the composition it opened. */
export interface ExpertEdit {
  profile: Profile
  sourceSha256?: string
  text: string
  baseSha256: string
  /** Confirms a save that names no loaded file and so replaces the session's layer. */
  replaceLoaded?: boolean
}

/** One schema violation as POST /api/validate reports it. */
export interface ValidateError {
  path: string
  line: number
  message: string
}

/** The chart version validated against; `errors` is empty for a valid file. */
export interface ValidateResult {
  schemaVersion: string
  errors: ValidateError[]
}

/** Composes the file the editor shows from the profile over the session layer; no side effects. */
export function fetchExpert(profile: Profile, sourceSha256?: string, signal?: AbortSignal): Promise<ExpertText> {
  return api<ExpertText>('/expert', { method: 'POST', body: JSON.stringify({ profile, sourceSha256 }), signal })
}

/** Makes the editor's text the new layer; a stale base is a 409 (`isStale`), a refusal a 422 (`refusalOf`). */
export function saveExpert(edit: ExpertEdit): Promise<ExpertSave> {
  return api<ExpertSave>('/expert', { method: 'PUT', body: JSON.stringify(edit) })
}

/** Validates text against the embedded chart copy of chart@version; root names where the values sit ('' for none). */
export function validateText(text: string, chart: string, version: string, root: string): Promise<ValidateResult> {
  const query = new URLSearchParams({ chart, version })
  if (root !== '') query.set('root', root)
  return api<ValidateResult>(`/validate?${query}`, { method: 'POST', body: text, headers: { 'Content-Type': 'application/yaml' } })
}

/** Whether err is the 409 of a save based on another composition than the current one. */
export function isStale(err: unknown): boolean {
  return err instanceof ApiError && err.status === HTTP_CONFLICT && err.detail.reason !== REASON_REPLACES_LAYER
}
