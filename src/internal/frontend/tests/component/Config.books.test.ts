// The Books group (the books spec, section 10): books on, the reading lists, and the daily scan's
// filters (decisions/291), saved with the rest of the page.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, within } from '@testing-library/svelte'
import { tick } from 'svelte'
import Config from '../../src/routes/Config.svelte'
import { section } from '../../src/lib/stores/section.js'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  triggerCheck: vi.fn(),
  testTorrentClient: vi.fn(),
  shokoLogin: vi.fn(),
  getShokoStatus: vi.fn(),
  shokoSync: vi.fn(),
  SECRET_PLACEHOLDER: '__saved__',
}))

const flush = async () => {
  for (let i = 0; i < 5; i++) {
    await tick()
    await Promise.resolve()
  }
}

// A config as GET /config sends it. A field it leaves out would not read as unsaved either: Config
// fills it with its default before the snapshot (Config.missingKeys.test.ts).
const saved = {
  anilist_usernames: [], mal_usernames: [], completed_anime_path: '/mnt/anime', check_interval: 10,
  max_episodes_per_anime: 0, max_batch_torrent_size_gb: 100, max_episode_torrent_size_gb: 5, min_seeders: 3,
  max_search_pages: 5, nyaa_request_delay_seconds: 0, episode_retry_limit: 5, max_concurrent_downloads: 3,
  watched_episodes_to_keep: 2, min_free_disk_gb: 10, incomplete_min_free_disk_gb: 10,
  incomplete_files: 'part', incomplete_path: '', download_roots: [], rename_files_for_jellyfin: false,
  episode_numbering: 'season', auto_delete_downloads: true, check_for_updates: false, keep_found_files: true, recent_shelf_days: 3,
  keep_removed_release_cards: true, shoko_enabled: false, shoko_url: '',
  shoko_api_key: '', shoko_refresh_hours: 24, shoko_watch: true, shoko_full_resync_days: 30, shoko_full_packs: true,
  delete_watched_episodes: true, notifications: { webhooks: [], batch_window_seconds: 60 },
}

afterEach(() => section.set('anime'))

beforeEach(() => {
  vi.mocked(client.getConfig).mockResolvedValue(structuredClone(saved) as never)
  vi.mocked(client.updateConfig).mockReset().mockResolvedValue({ message: 'ok' } as never)
  vi.mocked(client.getShokoStatus).mockReset().mockResolvedValue({ enabled: false, signed_in: false, series: 0, owned_episodes: 0 } as never)
})

// The Books group is the Books section's (decisions/295): the section opens on it.
async function openBooks(overrides: Record<string, unknown> = {}) {
  section.set('books')
  vi.mocked(client.getConfig).mockResolvedValue({ ...structuredClone(saved), ...overrides } as never)
  render(Config)
  await flush()
  expect(screen.getByRole('button', { name: /^Books/ }).getAttribute('aria-current')).toBe('true')
}

const submit = async () => {
  await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
  await flush()
}

describe('Config — Books group', () => {
  it('saves books on, a reading-list status and the daily scan filters', async () => {
    await openBooks()
    await fireEvent.click(document.getElementById('books_enabled') as HTMLInputElement)
    await fireEvent.click(screen.getByRole('button', { name: /Completed/ }))
    await fireEvent.click(document.getElementById('book_daily_scan') as HTMLInputElement)
    const kinds = screen.getByTestId('book-scan-kinds')
    await fireEvent.click(within(kinds).getByRole('button', { name: /Light novel/ }))
    await fireEvent.change(document.getElementById('book_scan_exclude') as HTMLInputElement, { target: { value: 'AVIF, raw ,' } })
    await fireEvent.change(document.getElementById('book_scan_formats') as HTMLInputElement, { target: { value: 'cbz' } })
    await flush()
    await submit()
    expect(client.updateConfig).toHaveBeenCalledWith(
      expect.objectContaining({
        books_enabled: true,
        book_statuses: ['CURRENT', 'PLANNING', 'COMPLETED'],
        book_daily_scan: true,
        book_scan_kinds: ['manga'],
        book_scan_exclude: ['AVIF', 'raw'],
        book_scan_formats: ['cbz'],
        book_scan_unmatched: true,
      }),
    )
  })

  it('a pack ceiling left empty takes the default', async () => {
    await openBooks({ book_max_pack_gb: { manga: 30 } })
    const ceilings = screen.getByTestId('book-pack-ceilings')
    const [manga] = within(ceilings).getAllByRole('spinbutton') as HTMLInputElement[]
    expect(manga.value).toBe('30')
    await fireEvent.change(manga, { target: { value: '' } })
    await flush()
    await submit()
    expect(client.updateConfig).toHaveBeenCalledWith(expect.objectContaining({ book_max_pack_gb: {} }))
  })
})

// Each section shows its own groups, and the shared ones in both (decisions/295).
describe('Config — anime and books settings apart', () => {
  it('lists anime groups in Anime and book groups in Books', async () => {
    section.set('anime')
    vi.mocked(client.getConfig).mockResolvedValue(structuredClone(saved) as never)
    const { unmount } = render(Config)
    await flush()
    expect(screen.getByRole('button', { name: /^Library/ })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /^Books/ })).toBeNull()
    expect(screen.getByRole('button', { name: /^Torrent Client/ })).toBeTruthy()
    unmount()
    section.set('books')
    render(Config)
    await flush()
    expect(screen.getByRole('button', { name: /^Books/ })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /^Library/ })).toBeNull()
    expect(screen.queryByRole('button', { name: /^Shoko/ })).toBeNull()
    expect(screen.getByRole('button', { name: /^Torrent Client/ })).toBeTruthy()
    expect(screen.queryByRole('link', { name: /Priorities/ })).toBeNull()
  })
  it('Open Lists in Books moves to the Anime section\'s Lists', async () => {
    await openBooks()
    await fireEvent.click(screen.getByRole('button', { name: 'Open Lists' }))
    await flush()
    expect(screen.getByRole('button', { name: /^Lists/ }).getAttribute('aria-current')).toBe('true')
  })
})
