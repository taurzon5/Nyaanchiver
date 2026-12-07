import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import Gathered from '../../src/routes/Gathered.svelte'
import * as client from '../../src/lib/api/client.js'
import * as router from 'svelte-spa-router'
import { ensureWsConnected } from '../../src/lib/websocket/shared.js'
import type { GatheredRelease } from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getGathered: vi.fn(),
  getGatheredPage: vi.fn(),
  getConfig: vi.fn(),
  updateGatheredRelease: vi.fn(),
  removeGatheredRelease: vi.fn(),
  clearGathered: vi.fn(),
  searchAniList: vi.fn(),
}))
vi.mock('../../src/lib/websocket/shared.js', () => ({ onWsMessage: vi.fn(() => () => {}), ensureWsConnected: vi.fn() }))
vi.mock('svelte-spa-router', async () => {
  const actual = await vi.importActual<typeof router>('svelte-spa-router')
  return { ...actual, push: vi.fn().mockResolvedValue(undefined) }
})

function rel(over: Partial<GatheredRelease> = {}): GatheredRelease {
  return {
    id: 'nyaa-1', name: '[Erai-raws] Frieren - 02', magnet: 'magnet:?xt=urn:btih:aa', nyaa_id: 1, size_bytes: 1_500_000_000,
    seeders: 8, page_url: 'https://nyaa.si/?q=frieren', page_title: 'frieren :: Nyaa', first_seen: '', last_seen: '', starred: false,
    ...over,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(client.getConfig).mockResolvedValue({ browser_gathered_days: 30 } as Awaited<ReturnType<typeof client.getConfig>>)
  vi.mocked(client.getGathered).mockResolvedValue({
    releases: [rel(), rel({ id: 'url-ab', name: 'Some Show 01.torrent', magnet: undefined, nyaa_id: undefined, torrent_url: 'https://x/a.torrent' })],
    pages: [{ url: 'https://nyaa.si/?q=frieren', title: 'frieren :: Nyaa', seen: '2026-11-27T12:00:00Z', links: 277, releases: 75 }],
    total_releases: 2,
    total_pages: 1,
  })
})

describe('Gathered page (the in-app browser spec, step 4)', () => {
  // The list follows the pushes: opening the page retries a connection that kept failing
  // (decisions/258).
  it('revives the WebSocket when it opens', async () => {
    render(Gathered)
    await screen.findByText('[Erai-raws] Frieren - 02')
    expect(ensureWsConnected).toHaveBeenCalled()
  })

  it('lists the releases; one without a magnet can\'t be sent', async () => {
    render(Gathered)
    await screen.findByText('[Erai-raws] Frieren - 02')
    const sends = screen.getAllByRole('button', { name: /^Send…$|can't be sent/ })
    expect(sends[0]).not.toBeDisabled()
    expect(sends[1]).toBeDisabled()
    expect(screen.getByText(/kept 30 days/)).toBeTruthy()
  })

  it('stars a release', async () => {
    vi.mocked(client.updateGatheredRelease).mockResolvedValue(rel({ starred: true }))
    render(Gathered)
    await screen.findByText('[Erai-raws] Frieren - 02')
    await fireEvent.click(screen.getAllByRole('button', { name: 'Star' })[0])
    expect(client.updateGatheredRelease).toHaveBeenCalledWith('nyaa-1', { starred: true })
    await screen.findByRole('button', { name: 'Unstar' })
  })

  it('sends a release to a tracked anime through the replace picker', async () => {
    vi.mocked(client.searchAniList).mockResolvedValue([
      { id: 154587, title: 'Frieren', format: 'TV', status: 'FINISHED', year: 2023, episodes: 28, block_reason: 'tracked' },
    ])
    render(Gathered)
    await screen.findByText('[Erai-raws] Frieren - 02')
    await fireEvent.click(screen.getAllByRole('button', { name: 'Send…' })[0])
    await fireEvent.click(await screen.findByText('Frieren'))
    expect(router.push).toHaveBeenCalledWith('/status/154587/torrents?gathered=nyaa-1')
  })

  it('shows a page\'s links and clears the list after asking', async () => {
    vi.mocked(client.getGatheredPage).mockResolvedValue({
      url: 'https://nyaa.si/?q=frieren', title: 'frieren :: Nyaa', seen: '', releases: 75,
      links: [{ href: 'https://nyaa.si/user/Erai-raws', text: 'Erai-raws' }],
    })
    vi.mocked(client.clearGathered).mockResolvedValue(undefined)
    render(Gathered)
    await screen.findByText('[Erai-raws] Frieren - 02')
    await fireEvent.click(screen.getByRole('tab', { name: '1 page' }))
    await fireEvent.click(screen.getByRole('button', { name: 'Show links' }))
    await screen.findByText('Erai-raws')

    await fireEvent.click(screen.getByRole('button', { name: 'Clear' }))
    const dialog = await screen.findByRole('dialog')
    await fireEvent.click(Array.from(dialog.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Clear')!)
    await waitFor(() => expect(client.clearGathered).toHaveBeenCalled())
  })
})

describe('Sending to a blacklisted anime (decisions/155)', () => {
  it('asks first, then opens the add picker taking it off the blacklist', async () => {
    vi.mocked(client.searchAniList).mockResolvedValue([
      { id: 21, title: 'One Piece', format: 'TV', status: 'RELEASING', year: 1999, episodes: 0, block_reason: '', blacklisted: true },
    ])
    render(Gathered)
    await screen.findByText('[Erai-raws] Frieren - 02')
    await fireEvent.click(screen.getAllByRole('button', { name: 'Send…' })[0])
    await fireEvent.click(await screen.findByText('One Piece'))
    expect(router.push).not.toHaveBeenCalled()
    const dialogs = await screen.findAllByRole('dialog')
    const confirm = dialogs[dialogs.length - 1]
    const yes = Array.from(confirm.querySelectorAll('button')).find((b) => !/cancel/i.test(b.textContent ?? ''))!
    await fireEvent.click(yes)
    await waitFor(() => expect(router.push).toHaveBeenCalledWith('/add/21/torrents?gathered=nyaa-1&unblacklist=1'))
  })
})
