/** POST /api/features: the user's toggles over the role preset and how each feature stands (ADR 0028). */
import { api } from './client'
import type { FeatureSource, Profile } from './profile'
import type { FeatureChange, Offer } from './roles'

export type { FeatureSource } from './profile'
export type { FeatureChange, Relation } from './roles'

/** Why a feature's infrastructure need is unmet, mirroring `model.NeedReason`; empty while met. */
export type NeedReason = '' | 'off' | 'excluded'

/** One Stage 4 dependency a feature needs; `mode` ignores a loaded owner switch, so empty on an on feature means `reason: off`. */
export interface FeatureNeed {
  dependency: string
  mode: string
  met: boolean
  reason: NeedReason
}

/** One feature of the target chart next to its preset value, mirroring `profile.FeatureChoice`; the UI words it. */
export interface FeatureChoice {
  id: string
  offer: Offer
  preset: boolean
  enabled: boolean
  /** The state differs from the preset and the preset did not decide it. */
  deliberate: boolean
  source: FeatureSource
  /** The Stage 4 dependency whose chosen mode forces the feature off; absent otherwise. */
  excludedBy?: string
  /** The on features that directly require this one; absent when none does. */
  requiredBy?: string[]
  /**
   * How the feature's infrastructure needs stand. An off feature's needs are met, except for a deliberately-on
   * feature a chosen mode excludes, which reports reason `excluded`.
   */
  needs: FeatureNeed[]
}

/** A feature the user switches on or off. */
export interface FeatureToggle {
  feature: string
  enabled: boolean
  /** Consents to the changes a previous preview listed under `consent`. */
  confirm?: boolean
}

/** What a toggle changes beyond the toggled feature; while `needsConsent` the profile is the request's unchanged. */
export interface Resolution {
  changes: FeatureChange[]
  consent: FeatureChange[]
  needsConsent: boolean
}

/** Answer of POST /api/features; `choices` are in bundle order and cover the target chart only. */
export interface FeaturesResult {
  profile: Profile
  choices: FeatureChoice[]
  /** Null without a toggle. */
  resolution: Resolution | null
}

/** POST /api/features, recording `toggle` as source user when given. Only call it once a role is picked: 422 (no role,
 *  unknown feature, a feature of another chart, invalid profile, stale load) and 409 (a feature a Stage 4 mode excludes)
 *  arrive as ApiError. */
export function fetchFeatures(profile: Profile, sourceSha256?: string, toggle?: FeatureToggle): Promise<FeaturesResult> {
  return api<FeaturesResult>('/features', { method: 'POST', body: JSON.stringify({ profile, sourceSha256, toggle: toggle ?? null }) })
}
