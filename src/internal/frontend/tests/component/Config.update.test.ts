// Configuration → General: the update channel and auto-update (config fields, saved with Save) and
// the update panel, whose Update now waits for the page to be saved (decisions/280, decisions/129).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/svelte'
import { tick } from 'svelte'
import { get } from 'svelte/store'
import Config from '../../src/routes/Config.svelte'
import * as client from '../../src/lib/api/client.js'
import { savedUpdateSettings } from '../../src/lib/stores/updates.js'
import { hasUnsavedChanges, setUnsaved } from '../../src/lib/stores/unsavedChanges.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  triggerCheck: vi.fn(),
  testTorrentClient: vi.fn(),
  shokoLogin: vi.fn(),
  getShokoStatus: vi.fn(),
  shokoSync: vi.fn(),
  logsExportUrl: () => '/api/v1/logs/export',
  getUpdate: vi.fn(),
  requestUpdate: vi.fn(),
  updateUpdateSettings: vi.fn(),
  SECRET_PLACEHOLDER: '__saved__',
}))

const flush = async () => {
  for (let i = 0; i < 5; i++) {
    await tick()
    await Promise.resolve()
  }
}

const saved = {
  anilist_usernames: [], mal_usernames: [], completed_anime_path: '/mnt/anime', check_interval: 10,
  max_episodes_per_anime: 12, max_batch_torrent_size_gb: 100, max_episode_torrent_size_gb: 5, min_seeders: 3,
  max_search_pages: 5, nyaa_request_delay_seconds: 0, episode_retry_limit: 5, max_concurrent_downloads: 3,
  watched_episodes_to_keep: 2, min_free_disk_gb: 10, incomplete_min_free_disk_gb: 10,
  incomplete_files: 'part', incomplete_path: '', download_roots: [], rename_files_for_jellyfin: false,
  episode_numbering: 'season', auto_delete_downloads: false, check_for_updates: true, recent_shelf_days: 3,
  keep_removed_release_cards: true, shoko_enabled: false, shoko_url: '',
  shoko_api_key: '', shoko_refresh_hours: 24, shoko_watch: true, shoko_full_resync_days: 30, shoko_full_packs: true,
  delete_watched_episodes: true, keep_found_files: true, notifications: { webhooks: [], batch_window_seconds: 60 },
  // The General group's other fields, so opening it reads as no edit.
  backup_enabled: true, backup_interval_hours: 24, backup_keep: 10, backup_folder: '',
  update_channel: '', auto_update: false,
}

beforeEach(() => {
  savedUpdateSettings.set(null)
  vi.mocked(client.getConfig).mockResolvedValue(structuredClone(saved) as never)
  vi.mocked(client.updateConfig).mockReset().mockResolvedValue({ message: 'ok' } as never)
  vi.mocked(client.getShokoStatus).mockReset().mockResolvedValue({ enabled: false, signed_in: false, series: 0, owned_episodes: 0 } as never)
  vi.mocked(client.getUpdate).mockReset().mockResolvedValue({
    current: '0.2.2', latest: '0.3.0', latest_url: '', channel: 'stable', channel_setting: '', auto_update: false,
    check_for_updates: true, can_update: true, mode: 'system', state: 'idle', last_result: null,
  } as never)
})
afterEach(() => {
  window.location.hash = ''
  setUnsaved('config', false)
})

async function openGeneral() {
  render(Config)
  await flush()
  await fireEvent.click(screen.getByRole('button', { name: /^general$/i }))
  await flush()
}

describe('Config — updates', () => {
  it('saves the channel and auto-update with Save, and holds Update now while they are unsaved', async () => {
    await openGeneral()
    const panel = screen.getByTestId('config-update')
    const updateNow = await screen.findByRole('button', { name: /update now/i })
    expect(panel.contains(updateNow)).toBe(true)
    expect(updateNow).not.toBeDisabled()

    await fireEvent.change(screen.getByLabelText(/update channel/i), { target: { value: 'pre-release' } })
    await fireEvent.click(screen.getByLabelText(/update automatically/i))
    await flush()
    expect(get(hasUnsavedChanges)).toBe(true)
    expect(screen.getByRole('button', { name: /update now/i })).toBeDisabled()
    expect(screen.getByText(/save or discard your changes first/i)).toBeTruthy()

    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    const body = vi.mocked(client.updateConfig).mock.calls[0][0]
    expect(body.update_channel).toBe('pre-release')
    expect(body.auto_update).toBe(true)
    expect(screen.getByRole('button', { name: /update now/i })).not.toBeDisabled()
  })

  it('takes what the update dialog saved without reading it as an edit, and keeps an edit made here', async () => {
    await openGeneral()
    const channel = screen.getByLabelText(/update channel/i) as HTMLSelectElement
    savedUpdateSettings.set({ update_channel: 'stable', auto_update: true })
    await flush()
    expect(channel.value).toBe('stable')
    expect((screen.getByLabelText(/update automatically/i) as HTMLInputElement).checked).toBe(true)
    expect(get(hasUnsavedChanges)).toBe(false)

    // An edit made here stays the user's: the dialog's later save doesn't overwrite it.
    await fireEvent.change(channel, { target: { value: 'pre-release' } })
    savedUpdateSettings.set({ update_channel: '', auto_update: false })
    await flush()
    expect(channel.value).toBe('pre-release')
    expect((screen.getByLabelText(/update automatically/i) as HTMLInputElement).checked).toBe(false)
  })

  // The channel's select fills an absent value with its first option: that must not read as an
  // edit, or leaving the page would ask about changes nobody made.
  it('opens General without an edit when the config has no update settings', async () => {
    const { update_channel: _c, auto_update: _a, ...older } = saved
    vi.mocked(client.getConfig).mockResolvedValue(structuredClone(older) as never)
    await openGeneral()
    expect(screen.getByLabelText(/update channel/i)).toBeTruthy()
    expect(get(hasUnsavedChanges)).toBe(false)
  })
})
