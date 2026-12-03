/** UI copy of Stage 5: group titles, badges, the counter and the exclusion note (ADR 0018, 0030, 0032); the core
 *  returns ids and offers only. */
import type { FeatureGroup, Offer } from '../api/roles'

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

// How a preset offers a feature, before the role title (ADR 0032 Decision 4).
const OFFER_WORDS: Record<Offer, string> = {
  required: 'required',
  recommended: 'recommended',
  available: 'optional',
  'not-offered': 'not offered',
}

/** The badge of a feature the role offers as `offer`; without a role title it is plain *optional*. */
export function badgeText(offer: Offer, roleTitle?: string): string {
  return roleTitle ? `${OFFER_WORDS[offer]} for ${roleTitle}` : OFFER_WORDS.available
}

/** The hint naming the Stage 4 dependencies a feature uses, by their titles. */
export function needsText(dependencies: readonly string[]): string {
  return `needs ${dependencies.join(' and ')}`
}

/** The footer counter over the target chart's features. */
export function counterText(on: number, total: number): string {
  return `${on} of ${total} features on`
}

/** The marker of a feature with open questions on step 6. */
export function questionsMarker(open: number): string {
  return `⚙ ${open}`
}

/** The footer legend of the ⚙ marker, shown only while a feature has open questions. */
export const QUESTIONS_LEGEND = '⚙ n = n questions still open on step 6'
