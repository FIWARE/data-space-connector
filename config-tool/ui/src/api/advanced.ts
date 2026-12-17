/** POST /api/advanced: a Stage 6 page's remaining chart keys as typed rows (ADR 0047, Decisions 5 and 6). */
import { api } from './client'
import type { OverrideOrigin } from './overrides'
import type { Profile } from './profile'

/** The editor a row gets, mirroring `advanced.Type`; object, array and any rows take YAML text. */
export type FieldType = 'string' | 'integer' | 'number' | 'boolean' | 'object' | 'array' | 'any'

/** One Advanced row. `path` is chart-relative; `value` is the final value, null when the chart default applies. */
export interface AdvancedField {
  path: string
  type: FieldType
  enum?: unknown[]
  default: unknown
  description?: string
  /** What described the row: the chart schema, or values.yaml below an open subchart key. */
  source: 'schema' | 'values'
  value: unknown
  /** `default` unless the row is exactly one listed override, which is all Remove can take out. */
  origin: OverrideOrigin | 'default'
}

/** A page's Advanced section; `count` is the summary's "N chart keys". */
export interface AdvancedResult {
  fields: AdvancedField[]
  count: number
}

/** Lists the Advanced rows of feature's page; 404 for a feature the target chart does not declare. */
export function fetchAdvanced(profile: Profile, feature: string, sourceSha256?: string, signal?: AbortSignal): Promise<AdvancedResult> {
  return api<AdvancedResult>('/advanced', { method: 'POST', body: JSON.stringify({ profile, sourceSha256, feature }), signal })
}
