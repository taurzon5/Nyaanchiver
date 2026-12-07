import { describe, expect, it } from 'vitest'
import { familyOf, getList, leaf, LIST_KEYS, withList } from '../../src/lib/domain/priorityLists'
import type { FamilyRanking, Priorities } from '../../src/lib/api/client'

const family = (fansubs: string[]): FamilyRanking => ({ criteria_order: [], sources: [], fansubs, codecs: [], audio: [], languages: [] })
const ranking = (): Priorities => ({
  resolutions: ['1080p'],
  families: ['bd', 'web', 'dvd_tv'],
  bd: family(['kametsu']),
  web: family(['subsplease']),
  dvd_tv: family([]),
  ignore_list: ['[dub]'],
})

describe('priorityLists', () => {
  it('reads shared and family lists by key', () => {
    expect(getList(ranking(), 'resolutions')).toEqual(['1080p'])
    expect(getList(ranking(), 'bd.fansubs')).toEqual(['kametsu'])
    expect(getList(null, 'web.fansubs')).toEqual([])
  })

  it("replaces one family's list and leaves the others alone", () => {
    const before = ranking()
    const after = withList(before, 'web.fansubs', ['erai-raws'])
    expect(after.web.fansubs).toEqual(['erai-raws'])
    expect(after.bd.fansubs).toEqual(['kametsu'])
    expect(before.web.fansubs).toEqual(['subsplease'])
  })

  it('names every list once, the shared ones first', () => {
    expect(LIST_KEYS.slice(0, 3)).toEqual(['resolutions', 'families', 'ignore_list'])
    expect(LIST_KEYS).toHaveLength(3 + 3 * 6)
    expect(new Set(LIST_KEYS).size).toBe(LIST_KEYS.length)
    expect(leaf('dvd_tv.codecs')).toBe('codecs')
    expect(familyOf('dvd_tv.codecs')).toBe('dvd_tv')
    expect(familyOf('families')).toBeNull()
  })
})
