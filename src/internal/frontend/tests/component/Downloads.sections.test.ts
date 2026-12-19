import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import Downloads from '../../src/routes/Downloads.svelte'
import * as client from '../../src/lib/api/client.js'
import type { TorrentInfo } from '../../src/lib/api/client.js'
import { section } from '../../src/lib/stores/section.js'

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

const base = {
  status: 'downloading', queue_position: 0, completed: false, episode_number: null, is_batch: true, bytes_completed: 50,
  bytes_total: 100, bytes_uploaded: 0, progress: 0.5, download_speed: 0, upload_speed: 0, peers_total: 0, eta_seconds: 0,
  seeded_for_seconds: 0,
}
const anime = { ...base, hash: 'a'.repeat(40), name: '[Grp] Frieren - 01-12', anime_name: 'Frieren', anime_id: 154587, kind: 'anime' } as TorrentInfo
const book = { ...base, hash: 'b'.repeat(40), name: 'Witch Hat Atelier v01-13 (Digital)', kind: 'book', book_title: 'Witch Hat Atelier', book_id: 98263 } as TorrentInfo

async function renderIn(s: 'anime' | 'books') {
  section.set(s)
  vi.mocked(client.getTorrents).mockResolvedValue([anime, book])
  vi.mocked(client.getAnimes).mockResolvedValue([])
  render(Downloads)
  for (let i = 0; i < 6; i++) await tick()
}

beforeEach(() => vi.clearAllMocks())

// Book and anime downloads are listed apart: each section shows its own torrents (decisions/295).
describe('Downloads — one section at a time', () => {
  it('lists the anime torrents in the Anime section', async () => {
    await renderIn('anime')
    expect(screen.getAllByText('Frieren').length).toBeGreaterThan(0)
    expect(screen.queryByText('Witch Hat Atelier')).toBeNull()
  })
  it('lists the book torrents, by their title, in the Books section', async () => {
    await renderIn('books')
    expect(screen.getAllByText('Witch Hat Atelier').length).toBeGreaterThan(0)
    expect(screen.queryByText('Frieren')).toBeNull()
    expect(screen.getByText('Book downloads')).toBeTruthy()
  })
})
