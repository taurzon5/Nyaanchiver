import { describe, it, expect } from 'vitest'
import { bookName, filterBooks, rangesText, sizeText, volumeCount } from '../../src/lib/domain/books.js'
import type { BookTitle } from '../../src/lib/api/client.js'

function title(over: Partial<BookTitle>): BookTitle {
  return { media_id: 1, name: 'Saved', kind: 'manga', added_at: '', auto_downloads: true, queued: false, ...over }
}

describe('books domain', () => {
  it('names a title English first, then romaji, then the saved name', () => {
    expect(bookName(title({ media: { id: 1, status: '', format: '', title: { english: 'E', romaji: 'R' }, volumes: null, chapters: null } }))).toBe('E')
    expect(bookName(title({ media: { id: 1, status: '', format: '', title: { romaji: 'R' }, volumes: null, chapters: null } }))).toBe('R')
    expect(bookName(title({}))).toBe('Saved')
  })

  it('counts whole volumes in ranges, a side volume as one', () => {
    expect(volumeCount(['1-3', '76-82'])).toBe(10)
    expect(volumeCount(['5', '99.5'])).toBe(2)
    expect(volumeCount(undefined)).toBe(0)
    expect(rangesText(['1-3', '76-82'])).toBe('1-3, 76-82')
  })

  it('filters by kind and by any name, sorted by name', () => {
    const titles = [
      title({ media_id: 2, name: 'Zeta', kind: 'light_novel' }),
      title({ media_id: 3, name: 'Alpha', media: { id: 3, status: '', format: '', title: { romaji: 'Alpha' }, synonyms: ['Beta Hidden'], volumes: null, chapters: null } }),
    ]
    expect(filterBooks(titles, '', 'all').map((t) => t.media_id)).toEqual([3, 2])
    expect(filterBooks(titles, '', 'light_novel').map((t) => t.media_id)).toEqual([2])
    expect(filterBooks(titles, 'hidden', 'all').map((t) => t.media_id)).toEqual([3])
  })

  it('writes a size in GiB or MiB', () => {
    expect(sizeText(3 * (1 << 30))).toBe('3.0 GiB')
    expect(sizeText(5 * (1 << 20))).toBe('5 MiB')
    expect(sizeText(0)).toBe('')
  })
})
