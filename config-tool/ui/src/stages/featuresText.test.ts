import { describe, expect, it } from 'vitest'
import { ROLES } from '../test/api'
import { groupTitle } from './featuresText'

describe('groupTitle', () => {
  // Every title differs from its id at least in case, so a missing entry shows as the bare id.
  it.each(ROLES.groups)('titles the group %s', (group) => {
    expect(groupTitle(group)).not.toBe(group)
  })

  it('shows an unknown group as its id', () => {
    expect(groupTitle('no.such')).toBe('no.such')
  })
})
