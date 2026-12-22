/** GET, POST and DELETE /api/overrides: the session's overrides layer (ADR 0047). */
import { ApiError, api } from './client'
import type { Profile } from './profile'

/** Where an override comes from: the loaded file, set by hand in this session, or a generated key no answer writes any more that its block keeps (ADR 0051 § 2). */
export type OverrideOrigin = 'loaded' | 'hand' | 'kept'

/** Stable codes of a refused override edit, mirroring `overrides.Reason`. */
export const RefusalReason = {
  AliasPath: 'alias-path',
  MergeKey: 'merge-key',
  DuplicateKey: 'duplicate-key',
  UnsupportedScalar: 'unsupported-scalar',
  AnchorInUse: 'anchor-in-use',
  NotMapping: 'not-mapping',
  InvalidYaml: 'invalid-yaml',
  MultiDocument: 'multi-document',
  SecretKey: 'secret-key',
  OutsideFeature: 'outside-feature',
  OwnedKey: 'owned-key',
  FlowContext: 'flow-context',
  Schema: 'schema',
} as const
export type RefusalReason = (typeof RefusalReason)[keyof typeof RefusalReason]

/** The 409 reason of an edit that would drop the session's loaded file until `replaceLoaded` confirms it. */
export const REASON_REPLACES_LAYER = 'replaces-layer'

const HTTP_CONFLICT = 409
const HTTP_UNPROCESSABLE = 422
const QUERY_PATH = 'path'

/** One override as the layer lists it; `path` is a file path, `value` a display preview. */
export interface Override {
  path: string
  origin: OverrideOrigin
  line: number
  value: string
  /** The override sets a key the tool writes from the answers (resolved by US-9.4). */
  conflict: boolean
}

/** The layer's overrides after a read or an edit. */
export interface OverrideList {
  overrides: Override[]
  count: number
}

/** A typed row's scalar, or YAML text kept exactly as typed. */
export type OverrideValue = { value: string | number | boolean | null } | { yaml: string }

/** One hand edit from feature's Advanced section; `path` is chart-relative. */
export interface OverrideEdit {
  profile: Profile
  feature: string
  path: string
  sourceSha256?: string
  /** Confirms an edit that names no loaded file and so replaces the session's layer. */
  replaceLoaded?: boolean
}

/** A refused edit: `reason` is a stable code, `message` the server's text. */
export interface Refusal {
  path: string
  reason: string
  message: string
}

/** Lists the session layer's overrides. */
export function fetchOverrides(signal?: AbortSignal): Promise<OverrideList> {
  return api<OverrideList>('/overrides', { signal })
}

/** Sets one hand override; a refusal arrives as an ApiError that `refusalOf` reads. */
export function setOverride(edit: OverrideEdit, value: OverrideValue): Promise<OverrideList> {
  return api<OverrideList>('/overrides', { method: 'POST', body: JSON.stringify({ ...edit, ...value }) })
}

/** Removes the listed override at file path `path`; the render or the chart default applies again. */
export function removeOverride(path: string): Promise<OverrideList> {
  return api<OverrideList>(`/overrides?${QUERY_PATH}=${encodeURIComponent(path)}`, { method: 'DELETE' })
}

/** The refusal err carries, if it is one (422 with a reason code). */
export function refusalOf(err: unknown): Refusal | undefined {
  if (!(err instanceof ApiError) || err.status !== HTTP_UNPROCESSABLE || !err.detail.reason) return undefined
  return { path: err.detail.path ?? '', reason: err.detail.reason, message: err.message }
}

/** Whether err is the 409 of an edit that would drop the session's loaded file. */
export function replacesLayer(err: unknown): boolean {
  return err instanceof ApiError && err.status === HTTP_CONFLICT && err.detail.reason === REASON_REPLACES_LAYER
}

/** The file path of chart-relative path under the loaded file's root ('' for none). */
export function filePath(root: string, path: string): string {
  return root === '' ? path : `${root}.${path}`
}

/** Whether file paths a and b name the same key or one lies below the other. */
export function overlaps(a: string, b: string): boolean {
  return a === b || below(a, b) || below(b, a)
}

function below(child: string, parent: string): boolean {
  return child.startsWith(parent) && (child[parent.length] === '.' || child[parent.length] === '[')
}
