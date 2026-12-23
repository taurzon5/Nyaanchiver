// The Books section's view of a title (the books spec, sections 3, 5 and 10): what the pages show,
// built from the API's records, never from the release names (the daemon reads those).
import * as m from '../i18n/messages.js'
import type { BookKind, BookMedia, BookNumberRange, BookTitle } from '../api/client.js'

/** The title's name: AniList's English, then romaji, then the name saved when it was followed. */
export function bookName(t: Pick<BookTitle, 'name' | 'media'>): string {
  return t.media?.title?.english || t.media?.title?.romaji || t.name
}

/** A search result's or a media's name, English first. */
export function mediaName(m: Pick<BookMedia, 'title' | 'id'>): string {
  return m.title?.english || m.title?.romaji || m.title?.native || `#${m.id}`
}

/** Whether a title is followed without AniList: its id is then the app's own (files.KitsuBookIDBase). */
export function isOwnBookId(id: number): boolean {
  return id >= 1_000_000_000
}

export function bookKindLabel(kind: BookKind | string): string {
  return kind === 'light_novel' ? m.books_kind_light_novel() : m.books_kind_manga()
}

export function bookCover(t: Pick<BookTitle, 'media'>): string | undefined {
  return t.media?.coverImage?.large || t.media?.coverImage?.medium || undefined
}

/** "1-3, 76-82", the API's ranges joined; "" for none. */
export function rangesText(ranges: BookNumberRange[] | undefined): string {
  return (ranges ?? []).join(', ')
}

/** How many whole volumes the ranges cover ("1-3" and "5" are 4; a side volume "99.5" counts 1). */
export function volumeCount(ranges: BookNumberRange[] | undefined): number {
  let n = 0
  for (const r of ranges ?? []) {
    const [from, to] = r.split('-').map(Number)
    if (Number.isNaN(from)) continue
    n += to === undefined || Number.isNaN(to) ? 1 : Math.max(0, Math.floor(to) - Math.ceil(from) + 1)
  }
  return n
}

/**
 * The line under a title on the list: AniList's volume count when known, what the last search left
 * missing, and whether a search is queued.
 */
export function bookSummary(t: BookTitle): string {
  const parts: string[] = []
  if (t.media?.volumes) parts.push(m.books_volumes_total({ count: t.media.volumes }))
  if (t.missing !== undefined) {
    parts.push(t.missing.length === 0 ? m.books_nothing_missing() : m.books_missing_count({ count: t.missing.length }))
  }
  if (t.search_error) parts.push(m.books_search_failed())
  return parts.join(' · ')
}

/** The kinds a list filter offers. */
export const BOOK_KIND_FILTERS = ['all', 'manga', 'light_novel'] as const
export type BookKindFilter = (typeof BOOK_KIND_FILTERS)[number]

/** Titles matching a search term (any of their names) and a kind, sorted by name. */
export function filterBooks(titles: BookTitle[], term: string, kind: BookKindFilter): BookTitle[] {
  const q = term.trim().toLowerCase()
  return titles
    .filter((t) => kind === 'all' || t.kind === kind)
    .filter((t) => {
      if (!q) return true
      const names = [t.name, t.media?.title?.english, t.media?.title?.romaji, t.media?.title?.native, ...(t.media?.synonyms ?? [])]
      return names.some((n) => n?.toLowerCase().includes(q))
    })
    .sort((a, b) => bookName(a).localeCompare(bookName(b)))
}

/** A download's size in GiB or MiB. */
export function sizeText(bytes: number | undefined): string {
  if (!bytes) return ''
  const gib = bytes / (1 << 30)
  return gib >= 1 ? `${gib.toFixed(1)} GiB` : `${Math.max(1, Math.round(bytes / (1 << 20)))} MiB`
}
