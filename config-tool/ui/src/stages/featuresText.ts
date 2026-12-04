/** UI copy of Stage 5: group titles, badges, the counter, the exclusion note and the resolver's explanations
 *  (ADR 0018, 0030, 0032, 0033); the core returns ids and offers only. */
import type { NeedReason } from '../api/features'
import type { FeatureChange, FeatureGroup, Offer } from '../api/roles'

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

/** The footer counter of the on features whose Stage 6 page still needs configuration. */
export function needConfigurationText(n: number): string {
  return n === 1 ? '1 feature needs configuration' : `${n} features need configuration`
}

/** The marker of an on feature whose step 6 page has questions; bare when none of them is open. */
export function questionsMarker(open: number): string {
  return open > 0 ? `⚙ ${open}` : '⚙'
}

/** The footer legend of the ⚙ marker, shown only while an on feature has open questions. */
export const QUESTIONS_LEGEND = '⚙ n = n questions still open on step 6'

/** Titles as prose: "A", "A and B", "A, B and C". */
export function joinTitles(titles: readonly string[]): string {
  if (titles.length <= 1) return titles.join('')
  return `${titles.slice(0, -1).join(', ')} and ${titles[titles.length - 1]}`
}

const needVerb = (n: number) => (n === 1 ? 'needs' : 'need')

// Spelled-out counts for the confirm label, as in MOCKUPS.md S5 ("Turn off all three").
const COUNT_WORDS: Record<number, string> = { 3: 'three', 4: 'four', 5: 'five', 6: 'six', 7: 'seven', 8: 'eight', 9: 'nine', 10: 'ten' }
const BOTH = 2

/** The dialog line naming the features that need the one being turned off. */
export function dependantsText(titles: readonly string[]): string {
  const those = titles.length === 1 ? 'that' : 'those'
  return `${joinTitles(titles)} ${needVerb(titles.length)} it. Turning it off turns ${those} off too.`
}

/** The dialog line promising that the dependants' configuration survives. */
export function keptText(dependants: number): string {
  return dependants === 1 ? 'Its configuration is kept, in case you turn it back on.' : 'Their configuration is kept, in case you turn them back on.'
}

/** The confirm label that turns off `total` features: the toggled one plus its dependants. */
export function turnOffAllLabel(total: number): string {
  return total === BOTH ? 'Turn off both' : `Turn off all ${COUNT_WORDS[total] ?? total}`
}

/** The dialog line of a feature that conflicts with the ones it turns off. */
export function conflictText(title: string, others: readonly string[]): string {
  return `${title} cannot run together with ${joinTitles(others)}. Turning ${title} on turns ${joinTitles(others)} off.`
}

/** The dialog line of a feature turned on against the values file, because `needer` (pulled in by `toggled`) needs it. */
export function overrideText(title: string, needer: string, toggled: string): string {
  return `Your values file turns ${title} off. ${needer} needs it, so turning ${toggled} on turns ${title} on and changes that setting.`
}

/** The dialog line of features that go off because a feature they need goes off, while another one is turned on. */
export function knockOnText(titles: readonly string[], needed: string, toggled: string): string {
  return `${joinTitles(titles)} ${needVerb(titles.length)} ${needed}, so turning ${toggled} on turns ${titles.length === 1 ? 'it' : 'them'} off too.`
}

/** The title of the dialog before turning a feature on. */
export const turnOnTitle = (title: string) => `Turn on ${title}?`
/** The title of the dialog before turning a feature off. */
export const turnOffTitle = (title: string) => `Turn off ${title}?`
/** The confirm label that turns a feature on despite the listed changes. */
export const turnOnLabel = (title: string) => `Turn on ${title}`

function turned(on: boolean, n: number): string {
  const which = n === 1 ? '' : n === BOTH ? 'both ' : 'all '
  return `${which}turned ${on ? 'on' : 'off'}`
}

/** What a toggle changed beyond the toggled feature and why, one sentence per direct cause, in the changes' order. */
export function explanationText(changes: readonly FeatureChange[], title: (id: string) => string): string {
  const groups: { because: string; relation: FeatureChange['relation']; on: boolean; features: string[] }[] = []
  for (const c of changes) {
    const group = groups.find((g) => g.because === c.because && g.relation === c.relation && g.on === c.on)
    if (group) group.features.push(c.feature)
    else groups.push({ because: c.because, relation: c.relation, on: c.on, features: [c.feature] })
  }
  return groups
    .map(({ because, relation, on, features }) => {
      const titles = joinTitles(features.map(title))
      const done = turned(on, features.length)
      if (relation === 'requires') return `${title(because)} needs ${titles} — ${done}.`
      if (relation === 'requiredBy') return `${titles} ${needVerb(features.length)} ${title(because)} — ${done}.`
      return `${titles} cannot run together with ${title(because)} — ${done}.`
    })
    .join(' ')
}

/** The hint of a feature on as a dependency; without requirers left on it says it followed another feature. */
export function onBecauseText(requiredBy: readonly string[]): string {
  if (requiredBy.length === 0) return 'On because a feature that needs it was turned on'
  return `On because ${joinTitles(requiredBy)} ${needVerb(requiredBy.length)} it`
}

// Why an infrastructure need is unmet, keyed by `NeedReason` (ADR 0033).
const NEED_REASONS: Record<Exclude<NeedReason, ''>, string> = {
  off: 'no mode chosen yet',
  excluded: 'its chosen mode cannot run this feature',
}

/** The line under a feature whose Stage 4 dependency is unmet; the link to Stage 4 follows it. */
export function unmetNeedText(dependency: string, reason: NeedReason): string {
  return `needs ${dependency} — ${reason ? NEED_REASONS[reason] : NEED_REASONS.off}`
}
