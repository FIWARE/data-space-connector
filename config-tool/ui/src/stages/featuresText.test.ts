import { describe, expect, it } from 'vitest'
import type { NeedReason } from '../api/features'
import type { FeatureChange, Offer } from '../api/roles'
import {
  badgeText,
  conflictText,
  dependantsText,
  explanationText,
  groupTitle,
  joinTitles,
  keptText,
  knockOnText,
  needConfigurationText,
  needsText,
  onBecauseText,
  overrideText,
  questionsMarker,
  turnOffAllLabel,
  unmetNeedText,
} from './featuresText'

// That every group of the API has a title is checked in Go (internal/model TestGroupsHaveUITitles).
describe('groupTitle', () => {
  it('shows an unknown group as its id', () => {
    expect(groupTitle('no.such')).toBe('no.such')
  })
})

describe('badgeText', () => {
  it.each<[Offer, string | undefined, string]>([
    ['required', 'Provider', 'required for Provider'],
    ['recommended', 'Provider', 'recommended for Provider'],
    ['available', 'Provider', 'optional for Provider'],
    ['not-offered', 'Provider', 'not offered for Provider'],
    ['available', undefined, 'optional'],
    ['not-offered', undefined, 'optional'],
  ])('words %s for role %s as %s', (offer, role, text) => {
    expect(badgeText(offer, role)).toBe(text)
  })
})

describe('needsText', () => {
  it.each([
    [['PostgreSQL'], 'needs PostgreSQL'],
    [['PostgreSQL', 'MongoDB'], 'needs PostgreSQL and MongoDB'],
  ])('names %j', (deps, text) => {
    expect(needsText(deps)).toBe(text)
  })
})

const TITLES: Record<string, string> = {
  'contract.management': 'Contract management',
  'contract.tmforum': 'TMForum contract APIs',
  'access.policies': 'Policy enforcement',
  'market.central': 'Publish to the central marketplace',
}
const title = (id: string) => TITLES[id] ?? id

describe('joinTitles', () => {
  it.each([
    [[], ''],
    [['A'], 'A'],
    [['A', 'B'], 'A and B'],
    [['A', 'B', 'C'], 'A, B and C'],
  ])('joins %j', (titles, text) => {
    expect(joinTitles(titles)).toBe(text)
  })
})

describe('dialog copy', () => {
  it.each([
    ['one dependant', dependantsText(['A']), 'A needs it. Turning it off turns that off too.'],
    ['two dependants', dependantsText(['A', 'B']), 'A and B need it. Turning it off turns those off too.'],
    ['kept for one', keptText(1), 'Its configuration is kept, in case you turn it back on.'],
    ['kept for two', keptText(2), 'Their configuration is kept, in case you turn them back on.'],
    ['two in total', turnOffAllLabel(2), 'Turn off both'],
    ['three in total', turnOffAllLabel(3), 'Turn off all three'],
    ['beyond the spelled-out counts', turnOffAllLabel(12), 'Turn off all 12'],
    ['a conflict', conflictText('X', ['Y']), 'X cannot run together with Y. Turning X on turns Y off.'],
    ['an override', overrideText('Y', 'X', 'X'), 'Your values file turns Y off. X needs it, so turning X on turns Y on and changes that setting.'],
    ['a knock-on', knockOnText(['Z'], 'Y', 'X'), 'Z needs Y, so turning X on turns it off too.'],
  ])('words %s', (_name, text, want) => {
    expect(text).toBe(want)
  })
})

describe('explanationText', () => {
  const on = (feature: string, because: string): FeatureChange => ({ feature, on: true, because, relation: 'requires' })
  const off = (feature: string, because: string, relation: FeatureChange['relation'] = 'requiredBy'): FeatureChange => ({ feature, on: false, because, relation })
  it.each<[string, FeatureChange[], string]>([
    ['one requirement', [on('contract.tmforum', 'market.local')], 'market.local needs TMForum contract APIs — turned on.'],
    [
      'two requirements of one feature',
      [on('contract.tmforum', 'contract.management'), on('access.policies', 'contract.management')],
      'Contract management needs TMForum contract APIs and Policy enforcement — both turned on.',
    ],
    [
      'two dependants',
      [off('contract.management', 'contract.tmforum'), off('market.central', 'contract.tmforum')],
      'Contract management and Publish to the central marketplace need TMForum contract APIs — both turned off.',
    ],
    ['a conflict', [off('Y', 'X', 'conflicts')], 'Y cannot run together with X — turned off.'],
    [
      'a chain, one sentence per cause',
      [on('contract.tmforum', 'market.central'), off('Y', 'contract.tmforum', 'conflicts')],
      'Publish to the central marketplace needs TMForum contract APIs — turned on. Y cannot run together with TMForum contract APIs — turned off.',
    ],
  ])('explains %s', (_name, changes, text) => {
    expect(explanationText(changes, title)).toBe(text)
  })
})

describe('onBecauseText', () => {
  it.each([
    [['A'], 'On because A needs it'],
    [['A', 'B'], 'On because A and B need it'],
    [[], 'On because a feature that needs it was turned on'],
  ])('words %j', (requiredBy, text) => {
    expect(onBecauseText(requiredBy)).toBe(text)
  })
})

describe('unmetNeedText', () => {
  it.each<[NeedReason, string]>([
    ['off', 'needs MongoDB — no mode chosen yet'],
    ['excluded', 'needs MongoDB — its chosen mode cannot run this feature'],
  ])('words reason %s', (reason, text) => {
    expect(unmetNeedText('MongoDB', reason)).toBe(text)
  })
})

describe('needConfigurationText', () => {
  it.each<[number, string]>([
    [1, '1 feature needs configuration'],
    [3, '3 features need configuration'],
  ])('counts %i', (n, want) => {
    expect(needConfigurationText(n)).toBe(want)
  })
})

describe('questionsMarker', () => {
  it.each<[number, string]>([
    [0, '⚙'],
    [2, '⚙ 2'],
  ])('marks %i open questions', (n, want) => {
    expect(questionsMarker(n)).toBe(want)
  })
})
