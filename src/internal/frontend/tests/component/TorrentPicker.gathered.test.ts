import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import TorrentPicker from '../../src/routes/TorrentPicker.svelte'
import * as client from '../../src/lib/api/client.js'
import { pickerCache } from '../../src/lib/stores/pickerCache.js'
import { locale } from '../../src/lib/stores/locale.js'
import * as router from 'svelte-spa-router'

vi.mock('../../src/lib/api/client.js', async () => {
  const actual = await vi.importActual<typeof client>('../../src/lib/api/client.js')
  return {
    ApiError: actual.ApiError,
    getTorrentCandidates: vi.fn(),
    getTorrentCandidateDetail: vi.fn(),
    addStandaloneAnime: vi.fn(),
    replaceAnimeWithMagnet: vi.fn(),
    getEpisodeTorrentCandidates: vi.fn(),
    replaceEpisodeWithMagnet: vi.fn(),
    getGatheredRelease: vi.fn(),
    updateGatheredRelease: vi.fn(),
  }
})
vi.mock('svelte-spa-router', async () => {
  const actual = await vi.importActual<typeof router>('svelte-spa-router')
  return { ...actual, pop: vi.fn().mockResolvedValue(undefined), push: vi.fn().mockResolvedValue(undefined) }
})

const searched = {
  name: '[SubsPlease] Frieren (01-28) [1080p]', magnet: 'magnet:?xt=urn:btih:aaa', size_bytes: 12e9, seeders: 42, leechers: 3,
  fansub: 'subsplease', resolution: '1080p', is_batch: true, range_start: 1, range_end: 28, nyaa_id: 12345,
}

beforeEach(() => {
  vi.clearAllMocks()
  locale.set('en')
  pickerCache.clear()
  vi.mocked(client.getTorrentCandidates).mockResolvedValue({
    query: 'Frieren', media: { title: 'Frieren', format: 'TV', episodes: 28 }, items: [searched],
  })
  vi.mocked(client.getTorrentCandidateDetail).mockResolvedValue({ description_html: '<p>pack</p>', files: [], nyaa_url: 'https://nyaa.si/view/12345' })
  vi.mocked(client.addStandaloneAnime).mockResolvedValue({ added: 2 })
  vi.mocked(client.updateGatheredRelease).mockResolvedValue({} as client.GatheredRelease)
})

describe('TorrentPicker with a gathered release (the in-app browser spec, step 4)', () => {
  it('puts the release first, downloads it and marks it sent', async () => {
    vi.mocked(client.getGatheredRelease).mockResolvedValue({
      id: 'nyaa-777', name: 'Frieren BD Remux', magnet: 'magnet:?xt=urn:btih:ccc', nyaa_id: 777, size_bytes: 74e9, seeders: 39,
      page_url: 'https://nyaa.si/', first_seen: '', last_seen: '', starred: false,
    })
    window.location.hash = '#/add/154587/torrents?gathered=nyaa-777'
    render(TorrentPicker)
    const options = await screen.findAllByRole('option')
    expect(options).toHaveLength(2)
    expect(within(options[0]).getByText('Frieren BD Remux')).toBeTruthy()
    expect(within(options[0]).getByText('From the browser')).toBeTruthy()
    expect(within(options[1]).getByText('Recommended')).toBeTruthy()
    await waitFor(() => expect(client.getTorrentCandidateDetail).toHaveBeenCalledWith(154587, 777, expect.anything()))

    await fireEvent.click(screen.getByRole('button', { name: 'Download this' }))
    await waitFor(() => expect(client.addStandaloneAnime).toHaveBeenCalledWith(154587, expect.objectContaining({ magnet: 'magnet:?xt=urn:btih:ccc', nyaa_id: 777 })))
    await waitFor(() => expect(client.updateGatheredRelease).toHaveBeenCalledWith('nyaa-777', { sent_to: 154587 }))
  })

  it('takes a release from another site, with no Nyaa page to describe', async () => {
    vi.mocked(client.getGatheredRelease).mockResolvedValue({
      id: 'btih-ddd', name: 'Elsewhere', magnet: 'magnet:?xt=urn:btih:ddd', page_url: 'https://example.org/',
      first_seen: '', last_seen: '', starred: false,
    })
    window.location.hash = '#/add/154587/torrents?gathered=btih-ddd'
    render(TorrentPicker)
    await screen.findByText('Elsewhere')
    await screen.findByTestId('picker-gathered-no-nyaa')
    expect(client.getTorrentCandidateDetail).not.toHaveBeenCalledWith(154587, 0, expect.anything())
  })
})

describe('TorrentPicker with a gathered release, edge cases', () => {
  it('keeps the gathered release under the error when the Nyaa search fails', async () => {
    vi.mocked(client.getTorrentCandidates).mockRejectedValue(new client.ApiError('down', 'NYAA_UNAVAILABLE', 502))
    vi.mocked(client.getGatheredRelease).mockResolvedValue({
      id: 'nyaa-777', name: 'Frieren BD Remux', magnet: 'magnet:?xt=urn:btih:ccc', nyaa_id: 777,
      page_url: 'https://nyaa.si/', first_seen: '', last_seen: '', starred: false,
    })
    window.location.hash = '#/add/154587/torrents?gathered=nyaa-777'
    render(TorrentPicker)
    await screen.findByText('Frieren BD Remux')
    expect(screen.getAllByRole('alert').length).toBeGreaterThan(0)
  })

  it('adds with unblacklist when the send was confirmed for a blacklisted anime', async () => {
    vi.mocked(client.getGatheredRelease).mockResolvedValue({
      id: 'nyaa-777', name: 'Frieren BD Remux', magnet: 'magnet:?xt=urn:btih:ccc', nyaa_id: 777,
      page_url: 'https://nyaa.si/', first_seen: '', last_seen: '', starred: false,
    })
    window.location.hash = '#/add/154587/torrents?gathered=nyaa-777&unblacklist=1'
    render(TorrentPicker)
    await screen.findByText('Frieren BD Remux')
    await fireEvent.click(screen.getByRole('button', { name: 'Download this' }))
    await waitFor(() => expect(client.addStandaloneAnime).toHaveBeenCalledWith(154587, expect.objectContaining({ unblacklist: true })))
  })

  it('keeps the send dialog\'s unblacklist over a cache left by Add anime (decisions/155)', async () => {
    pickerCache.set({ mediaId: 154587, query: 'Frieren', items: [searched], error: null, media: { title: 'Frieren', format: 'TV', episodes: 28 } })
    vi.mocked(client.getGatheredRelease).mockResolvedValue({
      id: 'nyaa-777', name: 'Frieren Raw', magnet: 'magnet:?xt=urn:btih:ccc', nyaa_id: 777, category: 'Anime - Raw',
      page_url: 'https://nyaa.si/', first_seen: '', last_seen: '', starred: false,
    })
    window.location.hash = '#/add/154587/torrents?gathered=nyaa-777&unblacklist=1'
    render(TorrentPicker)
    await screen.findByText('Frieren Raw')
    await fireEvent.click(screen.getByRole('button', { name: 'Download this' }))
    await waitFor(() => expect(client.addStandaloneAnime).toHaveBeenCalledWith(154587, expect.objectContaining({ unblacklist: true, category: 'raw' })))
  })
})
