import { describe, expect, it } from 'vitest'
import { normalizeSections, summarizeSections } from '../../src/lib/domain/nyaaSections'

describe('normalizeSections', () => {
  it('keeps known categories in the fallback order, each once', () => {
    expect(normalizeSections({ categories: ['raw', 'english', 'raw'] as never, trusted_only: true })).toEqual({
      categories: ['english', 'raw'],
      trusted_only: true,
    })
  })

  it('reads none, or an unknown one, as English-translated', () => {
    expect(normalizeSections(undefined)).toEqual({ categories: ['english'], trusted_only: false })
    expect(normalizeSections({ categories: ['amv'] as never })).toEqual({ categories: ['english'], trusted_only: false })
  })
})

describe('summarizeSections', () => {
  it('lists the categories in their order and says trusted only', () => {
    const label = (c: string) => c.toUpperCase()
    expect(summarizeSections({ categories: ['raw', 'english'], trusted_only: false }, label, 'trusted')).toBe('ENGLISH → RAW')
    expect(summarizeSections({ categories: ['english'], trusted_only: true }, label, 'trusted')).toBe('ENGLISH · trusted')
  })
})
