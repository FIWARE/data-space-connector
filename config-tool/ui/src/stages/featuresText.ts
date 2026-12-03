/** UI copy of Stage 5: group titles and the exclusion note (ADR 0018, 0030); the core returns ids only. */
import type { FeatureGroup } from '../api/roles'

// Titles of the feature groups GET /api/roles lists, worded as in MOCKUPS.md S5.
const GROUP_TITLES: Record<FeatureGroup, string> = {
  identity: 'Identity',
  access: 'Access',
  data: 'Data',
  contracts: 'Contracts',
  marketplace: 'Marketplace',
  interop: 'Interoperability',
  consent: 'Consent',
  operator: 'Trust anchor',
  observability: 'Observability',
}

/** The heading of a feature group; an id this UI does not know shows as itself. */
export function groupTitle(group: string): string {
  return GROUP_TITLES[group as FeatureGroup] ?? group
}

// Why a Stage 4 dependency's chosen mode turned a feature off, keyed by dependency id (ADR 0030).
const EXCLUDED_BY: Record<string, string> = { keycloak: 'Provided by the existing Keycloak' }

/** The note under a feature that `dependency`'s Stage 4 mode excludes; the link to Stage 4 follows it. */
export function excludedText(dependency: string): string {
  return EXCLUDED_BY[dependency] ?? 'Turned off by a choice'
}
