import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, within } from '@testing-library/svelte'
import { tick } from 'svelte'
import Downloads from '../../src/routes/Downloads.svelte'
import * as client from '../../src/lib/api/client.js'
import type { AnimeInfo, TorrentInfo } from '../../src/lib/api/client.js'
import { setHash } from '../route'

vi.mock('../../src/lib/api/client.js', () => ({
  getAnimes: vi.fn(),
  getTorrents: vi.fn(),
  pauseTorrent: vi.fn(),
  resumeTorrent: vi.fn(),
  prioritizeTorrent: vi.fn(),
  prioritizeTorrents: vi.fn(),
  announceTorrent: vi.fn(),
  redownloadMissingFiles: vi.fn(),
  deleteTorrent: vi.fn(),
  removeStandaloneAnime: vi.fn(),
  getTorrentFiles: vi.fn(),
  chooseTorrentFiles: vi.fn(),
}))

vi.mock('../../src/lib/websocket/shared.js', () => ({
  ensureWsConnected: vi.fn(),
  reconnectWs: vi.fn(),
}))

function torrent(hash: string, status: string, episode: number): TorrentInfo {
  return {
    hash,
    name: `[Grp] Standalone Show - 0${episode}`,
    anime_name: 'Standalone Show',
    anime_id: 7,
    status,
    queue_position: 0,
    completed: status === 'seeding',
    episode_number: episode,
    is_batch: false,
    bytes_completed: 50,
    bytes_total: 100,
    bytes_uploaded: 0,
    progress: status === 'seeding' ? 1 : 0.5,
    download_speed: 0,
    upload_speed: 0,
    peers_total: 0,
    eta_seconds: 0,
    seeded_for_seconds: 0,
  }
}

const standalone: AnimeInfo = {
  anime_id: 7, name: 'Standalone Show', episodes_downloaded: 1, episodes_released: 2, episodes_watched: 0,
  episodes_pending: 1, total_episodes: 12, latest_episode_number: 2, last_download_date: '', is_standalone: true,
}

async function renderDownloads(hash: string, torrents: TorrentInfo[]) {
  setHash(hash)
  vi.mocked(client.getTorrents).mockResolvedValue(torrents)
  vi.mocked(client.getAnimes).mockResolvedValue([standalone])
  render(Downloads)
  for (let i = 0; i < 6; i++) await tick()
}

beforeEach(() => vi.clearAllMocks())
afterEach(() => setHash(''))

describe('Downloads — what deleting a standalone anime\'s torrent offers', () => {
  // A filter showing one of its two torrents made the row look like the whole anime: the dialog
  // offered "Stop tracking this anime", ticked, and the hidden torrent stayed behind.
  it('offers only the episode when a filter hides the anime\'s other torrents', async () => {
    await renderDownloads('#/downloads?status=seeding', [torrent('aa', 'seeding', 1), torrent('bb', 'downloading', 2)])

    await fireEvent.click(screen.getByRole('button', { name: 'Delete — [Grp] Standalone Show - 01' }))
    await tick()

    const dialog = screen.getByRole('dialog')
    expect(within(dialog).queryByText('Stop tracking this anime')).toBeNull()
    expect(within(dialog).getByText("Don't download this episode again")).toBeInTheDocument()
  })

  it('offers to stop tracking when the row is the anime\'s only torrent', async () => {
    await renderDownloads('#/downloads', [torrent('aa', 'seeding', 1)])

    await fireEvent.click(screen.getByRole('button', { name: 'Delete — [Grp] Standalone Show - 01' }))
    await tick()

    expect(within(screen.getByRole('dialog')).getByText('Stop tracking this anime')).toBeInTheDocument()
  })
})
