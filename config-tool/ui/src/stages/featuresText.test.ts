import { describe, expect, it } from 'vitest'
import type { Offer } from '../api/roles'
import { badgeText, groupTitle, needsText } from './featuresText'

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
