/**
 * The gathered list's rules the screens share (the in-app browser spec, step 4): which releases
 * can be sent, where "Send to anime" goes, and how a gathered release joins the torrent picker.
 */
import type { AniListSearchResult, GatheredRelease, TorrentCandidate } from '../api/client.js'
import type { NyaaCategory } from './nyaaSections.js'

/**
 * The app's name for the Nyaa category the add-on read off the page ("Anime - Raw"), which the add
 * sends back so the release's subtitles are read right (decisions/181): without it a raw is
 * recorded as English-translated. Another category or none: undefined.
 */
export function nyaaCategoryOf(title: string | undefined): NyaaCategory | undefined {
  const t = (title ?? '').toLowerCase()
  if (!t.startsWith('anime')) return undefined
  if (t.includes('non-english')) return 'non-english'
  if (t.includes('english-translated')) return 'english'
  if (t.includes('raw')) return 'raw'
  return undefined
}

/** Sending needs a magnet: the add and replace endpoints take one, not a .torrent file. */
export function canSend(r: Pick<GatheredRelease, 'magnet'>): boolean {
  return Boolean(r.magnet && r.magnet.startsWith('magnet:'))
}

/**
 * The torrent picker's route for sending release `id` to an anime: the replace picker for an anime
 * the app already has (tracked by a list, added by hand, or with downloads), the add picker for any
 * other. The picker puts the release on top of its list (`?gathered=`).
 */
export function sendRoute(
  anime: Pick<AniListSearchResult, 'id' | 'block_reason'>,
  releaseId: string,
  unblacklist = false,
): string {
  const q = `?gathered=${encodeURIComponent(releaseId)}`
  if (anime.block_reason) return `/status/${anime.id}/torrents${q}`
  // Adding a blacklisted anime takes it off the blacklist once the user said yes (decisions/155).
  return `/add/${anime.id}/torrents${q}${unblacklist ? '&unblacklist=1' : ''}`
}

/** A gathered release as a picker candidate; nyaa_id 0 when it isn't from Nyaa. */
export function asCandidate(r: GatheredRelease): TorrentCandidate {
  return {
    name: r.name,
    magnet: r.magnet ?? '',
    size_bytes: r.size_bytes ?? 0,
    seeders: r.seeders ?? 0,
    leechers: r.leechers ?? 0,
    fansub: '',
    resolution: '',
    is_batch: false,
    range_start: 0,
    range_end: 0,
    nyaa_id: r.nyaa_id ?? 0,
    ...(nyaaCategoryOf(r.category) ? { category: nyaaCategoryOf(r.category) } : {}),
  }
}

/** The picker's list with the gathered release first, its Nyaa twin from the search dropped. */
export function withGathered(items: TorrentCandidate[], gathered: TorrentCandidate | null): TorrentCandidate[] {
  if (!gathered) return items
  if (gathered.nyaa_id <= 0) return [gathered, ...items]
  const twin = items.find((i) => i.nyaa_id === gathered.nyaa_id)
  // The search's row knows the category for sure; keep it when the page didn't say.
  const first = !gathered.category && twin?.category ? { ...gathered, category: twin.category } : gathered
  return [first, ...items.filter((i) => i.nyaa_id !== gathered.nyaa_id)]
}

/** The host of a page, for a short "from" line. */
export function pageHost(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

/**
 * A first AniList search for a release name: the group and tags in brackets, the episode part and
 * the technical tail dropped. "[Erai-raws] Frieren - 02 [1080p]" → "Frieren".
 */
export function guessTitle(name: string): string {
  return name
    .replace(/\[[^\]]*\]|\([^)]*\)/g, ' ')
    .replace(/\s-\s.*$/, '')
    .replace(/\b(S\d+(E\d+)?|\d{3,4}p|WEB-?DL|BD(Rip|Remux)?|HEVC|x26[45])\b.*$/i, '')
    .replace(/\s+/g, ' ')
    .trim()
}

/**
 * The searches to try for a guessed title, longest first: release names drop punctuation AniList
 * needs ("Journeys" for "Journey's"), so fewer words often find what the whole guess doesn't.
 */
export function shorterSearches(title: string): string[] {
  const words = title.split(/\s+/).filter(Boolean)
  const out: string[] = []
  for (const n of [words.length, 3, 2, 1]) {
    const q = words.slice(0, n).join(' ')
    if (q && n <= words.length && !out.includes(q)) out.push(q)
  }
  return out
}
