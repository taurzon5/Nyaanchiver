import { describe, it, expect } from 'vitest'
import { asCandidate, canSend, guessTitle, nyaaCategoryOf, pageHost, sendRoute, shorterSearches, withGathered } from '../../src/lib/domain/gathered.js'
import { browserFrameURL, frameNeedsResize, isRequiredPart, viewerScale } from '../../src/lib/domain/browserFrame.js'
import type { GatheredRelease, TorrentCandidate } from '../../src/lib/api/client.js'

function release(over: Partial<GatheredRelease> = {}): GatheredRelease {
  return {
    id: 'nyaa-1960000',
    name: '[Erai-raws] Frieren - 02 [1080p]',
    magnet: 'magnet:?xt=urn:btih:987d4cb4a6e247fd8b44fa619ad8f2274f43f0d7',
    nyaa_id: 1960000,
    size_bytes: 1_500_000_000,
    seeders: 8,
    page_url: 'https://nyaa.si/?q=frieren',
    first_seen: '2026-11-27T12:00:00Z',
    last_seen: '2026-11-27T12:00:00Z',
    starred: false,
    ...over,
  }
}

describe('gathered domain (the in-app browser spec, step 4)', () => {
  it('sends only a release with a magnet', () => {
    expect(canSend(release())).toBe(true)
    expect(canSend(release({ magnet: undefined, torrent_url: 'https://x/a.torrent' }))).toBe(false)
  })

  it('sends to the replace picker for an anime the app has, the add picker otherwise', () => {
    expect(sendRoute({ id: 154587, block_reason: '' }, 'nyaa-1')).toBe('/add/154587/torrents?gathered=nyaa-1')
    expect(sendRoute({ id: 154587, block_reason: 'tracked' }, 'nyaa-1')).toBe('/status/154587/torrents?gathered=nyaa-1')
    expect(sendRoute({ id: 21, block_reason: 'standalone' }, 'btih-ab')).toBe('/status/21/torrents?gathered=btih-ab')
    expect(sendRoute({ id: 21, block_reason: '' }, 'btih-ab', true)).toBe('/add/21/torrents?gathered=btih-ab&unblacklist=1')
  })

  it('puts the gathered release first and drops its Nyaa twin from the search', () => {
    const g = asCandidate(release())
    const twin = { ...g, name: 'twin' } as TorrentCandidate
    const other = { ...g, name: 'other', nyaa_id: 5 } as TorrentCandidate
    expect(withGathered([twin, other], g)).toEqual([g, other])
    expect(withGathered([twin], null)).toEqual([twin])
    const notNyaa = asCandidate(release({ nyaa_id: undefined }))
    expect(notNyaa.nyaa_id).toBe(0)
    expect(withGathered([other], notNyaa)).toEqual([notNyaa, other])
  })

  it('guesses an AniList search from a release name', () => {
    expect(guessTitle('[Erai-raws] Frieren - 02 [1080p][Multiple Subtitle]')).toBe('Frieren')
    expect(guessTitle('Frieren Beyond Journeys End S02 1080p CR WEB-DL DUAL')).toBe('Frieren Beyond Journeys End')
    expect(guessTitle('[Judas] Sousou no Frieren (Season 1) [BD 1080p][HEVC x265]')).toBe('Sousou no Frieren')
  })

  it('names a page by its host', () => {
    expect(pageHost('https://nyaa.si/?q=x')).toBe('nyaa.si')
    expect(pageHost('not a url')).toBe('not a url')
  })

  it('frames KasmVNC under the app with its WebSocket path (decisions/187)', () => {
    const url = new URL(browserFrameURL(), 'http://app')
    expect(url.pathname).toBe('/browser/vnc/index.html')
    expect(url.searchParams.get('path')).toBe('browser/vnc/websockify')
    expect(url.searchParams.get('resize')).toBe('remote')
    // High by default, never KasmVNC's own blurry medium; HiDPI only on a scaled screen.
    expect(url.searchParams.get('video_quality')).toBe('3')
    expect(url.searchParams.get('enable_hidpi')).toBeNull()
    const lossless = new URL(browserFrameURL('lossless', 2), 'http://app')
    expect(lossless.searchParams.get('video_quality')).toBe('5')
    expect(lossless.searchParams.get('enable_hidpi')).toBe('1')
    expect(new URL(browserFrameURL('medium', 1.25), 'http://app').searchParams.get('video_quality')).toBe('2')
    // The measured bad case: 735x426 in an 882x678 frame at 2x.
    expect(frameNeedsResize({ width: 735, height: 426 }, { width: 882, height: 678 }, 2)).toBe(true)
    expect(frameNeedsResize({ width: 1764, height: 1356 }, { width: 882, height: 678 }, 2)).toBe(false)
    expect(frameNeedsResize({ width: 883, height: 678 }, { width: 882, height: 678 }, 1)).toBe(false)
    expect(frameNeedsResize({ width: 0, height: 0 }, { width: 882, height: 678 }, 1)).toBe(false)
    expect(viewerScale(1)).toBe(1)
    expect(viewerScale(1.3333)).toBe(1.33)
    expect(viewerScale(9)).toBe(4)
    expect(isRequiredPart('kasmvnc')).toBe(true)
    expect(isRequiredPart('window_manager')).toBe(false)
  })
})

describe('shorterSearches', () => {
  it('tries the whole guess, then three, two and one words', () => {
    expect(shorterSearches('Frieren Beyond Journeys End')).toEqual([
      'Frieren Beyond Journeys End', 'Frieren Beyond Journeys', 'Frieren Beyond', 'Frieren',
    ])
    expect(shorterSearches('Frieren')).toEqual(['Frieren'])
    expect(shorterSearches('')).toEqual([])
  })
})

describe('the gathered release keeps its Nyaa category (decisions/181)', () => {
  it('maps the page\'s category title to the app\'s name', () => {
    expect(nyaaCategoryOf('Anime - Raw')).toBe('raw')
    expect(nyaaCategoryOf('Anime - Non-English-translated')).toBe('non-english')
    expect(nyaaCategoryOf('Anime - English-translated')).toBe('english')
    expect(nyaaCategoryOf('Literature - Raw')).toBeUndefined()
    expect(nyaaCategoryOf(undefined)).toBeUndefined()
  })

  it('sends a raw as a raw, and takes the search twin\'s category when the page had none', () => {
    const raw = asCandidate(release({ category: 'Anime - Raw' }))
    expect(raw.category).toBe('raw')
    const bare = asCandidate(release({ category: undefined }))
    const twin = { ...bare, name: 'twin', category: 'non-english' } as TorrentCandidate
    const [first] = withGathered([twin], bare)
    expect(first.category).toBe('non-english')
    expect(first.magnet).toBe(bare.magnet)
  })
})
