/** GET /api/roles and POST /api/preset: the role presets of the model bundle (ADR 0017). */
import { api } from './client'
import type { FeatureSource, Profile } from './profile'

/** How a role preset offers a feature. */
export type Offer = 'required' | 'recommended' | 'available' | 'not-offered'

/** Whether the preset turns a feature on, mirroring `model.Offer.Recommends`. */
export function recommends(offer: Offer): boolean {
  return offer === 'required' || offer === 'recommended'
}

/** A role's minimum footprint as Kubernetes quantities, measured with chart version `measuredWith`. */
export interface Floor {
  memory: string
  cpu: string
  measuredWith: string
}

/** One role preset; `floor` is null when the footprint depends on the selection (custom). */
export interface Role {
  id: string
  title: string
  summary: string
  chart: string
  floor: Floor | null
  docs: string
  features: Record<string, Offer>
}

/** A feature group id, mirroring `model.Group`; its title is UI copy. */
export type FeatureGroup =
  | 'identity'
  | 'access'
  | 'data'
  | 'contracts'
  | 'marketplace'
  | 'interop'
  | 'consent'
  | 'operator'
  | 'observability'

/** One leaf a feature writes: `value` while it is on; `render` paths write the bundle's off value while it is off. */
export interface FeatureRender {
  path: string
  value: unknown
  whenDisabled: 'omit' | 'render'
  /** Written while the feature is off; null unless `whenDisabled` is `render`. */
  off: unknown
}

/** One entry of the feature catalogue. */
export interface Feature {
  id: string
  title: string
  summary: string
  group: FeatureGroup
  /** What turning the feature off costs; empty when the bundle names none. */
  consequence: string
  chart: string
  /** The values subtrees the feature owns (ADR 0032). */
  keys: string[]
  renders: FeatureRender[]
  /** Ids of the Stage 4 dependencies the feature uses. */
  needs: string[]
  /** Repo path into the role guides, optionally with an #anchor; empty when none. */
  docs: string
  /** How many questions the feature asks; 0 until US-5.3. */
  questions: number
}

/** Body of GET /api/roles, mirroring `server.rolesResponse`; both lists are in bundle order, `groups` in display order. */
export interface RoleCatalogue {
  roles: Role[]
  features: Feature[]
  groups: FeatureGroup[]
}

/** The target chart and version a preset replaced. */
export interface ChartSwitch {
  fromChart: string
  fromVersion: string
  toChart: string
  /** User toggles of the old chart that the new chart cannot carry. */
  droppedChoices: string[]
  /** Answer ids of the target and foundations stages, which survive the switch; sorted. */
  carriedAnswers: string[]
  /** Every other answer id; sorted. */
  droppedAnswers: string[]
  /** The `infrastructure.<dependency>` fields dropped with their open questions, since modes are per chart; sorted. */
  droppedInfrastructure?: string[]
}

/** A user or values-file toggle a role change keeps in its state. */
export interface KeptFeature {
  id: string
  enabled: boolean
  source: FeatureSource
}

/** Why a feature changed along with another one, mirroring `resolve.Relation` (ADR 0033). */
export type Relation = 'requires' | 'requiredBy' | 'conflicts'

/** One consequence of a toggle or preset, mirroring `resolve.Change`; `because` is the direct parent in the chain. */
export interface FeatureChange {
  feature: string
  on: boolean
  because: string
  relation: Relation
}

/** The summary of a role change, mirroring `profile.RoleChange` (ADR 0019): ids only, in catalogue order. */
export interface RoleChange {
  fromRole: string
  toRole: string
  /** Features whose effective state goes off -> on, and on -> off. */
  enabled: string[]
  disabled: string[]
  kept: KeptFeature[]
  /** Why entries of `enabled`/`disabled` follow from requires and conflicts (ADR 0033). */
  resolved: FeatureChange[]
}

/** Answer of POST /api/preset; `chartSwitch` is null when the role deploys the profile's chart; `change` is null
 *  on the first pick (the profile had no role). */
export interface PresetResult {
  profile: Profile
  chartSwitch: ChartSwitch | null
  change: RoleChange | null
}

/** GET /api/roles; an empty `version` means the chart's latest. 404 for a chart or version without a bundle. */
export function fetchRoles(chart: string, version: string, signal?: AbortSignal): Promise<RoleCatalogue> {
  return api<RoleCatalogue>(`/roles?${new URLSearchParams({ chart, version })}`, { signal })
}

/** POST /api/preset. `sourceSha256` names the held load, as on save; 422 (unknown role, invalid profile, a chart
 *  switch while a file is loaded, stale load) arrives as ApiError. */
export function applyPreset(profile: Profile, role: string, sourceSha256?: string): Promise<PresetResult> {
  return api<PresetResult>('/preset', { method: 'POST', body: JSON.stringify({ profile, role, sourceSha256 }) })
}
