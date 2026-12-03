import { describe, expect, it } from 'vitest'
import { groupTitle } from './featuresText'

// That every group of the API has a title is checked in Go (internal/model TestGroupsHaveUITitles).
describe('groupTitle', () => {
  it('shows an unknown group as its id', () => {
    expect(groupTitle('no.such')).toBe('no.such')
  })
})
