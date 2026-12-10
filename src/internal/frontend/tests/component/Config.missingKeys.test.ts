// A config that lacks a field an input binds: the input fills it in once its group opens (a Toggle
// with false, an Input with "", a select with its first option). loadConfig gives such a field the
// form's default before the snapshot, so opening a group is not an edit (decisions/129).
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
  getStatus: vi.fn(),
  shokoSync: vi.fn(),
  getLogFiles: vi.fn(),
  getLogs: vi.fn(),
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

// Only the fields the Config type requires: every optional one is missing.
const required = {
  anilist_usernames: [], completed_anime_path: '/mnt/anime', check_interval: 10,
  max_episodes_per_anime: 0, max_batch_torrent_size_gb: 100, max_episode_torrent_size_gb: 5, min_seeders: 3,
  max_search_pages: 5, nyaa_request_delay_seconds: 0, min_free_disk_gb: 10, episode_retry_limit: 5,
  max_concurrent_downloads: 3, delete_watched_episodes: true, watched_episodes_to_keep: 2, excluded_lists: [],
  rename_files_for_jellyfin: false, auto_delete_downloads: false, incomplete_files: 'part', incomplete_path: '',
  download_roots: [], incomplete_min_free_disk_gb: 10, episode_numbering: 'season', disable_seeding: false,
  check_for_updates: true, download_statuses: ['CURRENT'], download_media_statuses: ['RELEASING'],
  delete_statuses: [], notifications: { webhooks: [], batch_window_seconds: 60 },
  priorities: { resolutions: [], families: [], ignore_list: [] },
}

beforeEach(() => {
  savedUpdateSettings.set(null)
  vi.mocked(client.updateConfig).mockReset().mockResolvedValue({ message: 'ok' } as never)
  vi.mocked(client.getShokoStatus).mockReset().mockResolvedValue({ enabled: false, signed_in: false, series: 0, owned_episodes: 0 } as never)
  vi.mocked(client.getStatus).mockReset().mockResolvedValue({} as never)
  vi.mocked(client.getLogFiles).mockReset().mockResolvedValue([] as never)
  vi.mocked(client.getLogs).mockReset().mockResolvedValue({ lines: [], total: 0 } as never)
  vi.mocked(client.getUpdate).mockReset().mockResolvedValue({
    current: '0.2.2', latest: '0.2.2', latest_url: '', channel: 'stable', channel_setting: '', auto_update: false,
    check_for_updates: true, can_update: true, mode: 'system', state: 'idle', last_result: null,
  } as never)
})
afterEach(() => {
  window.location.hash = ''
  setUnsaved('config', false)
})

async function openGroup(config: Record<string, unknown>, group: string) {
  vi.mocked(client.getConfig).mockResolvedValue(structuredClone(config) as never)
  window.location.hash = `#/config?group=${group}`
  render(Config)
  await flush()
}

describe('Config — a config that lacks fields', () => {
  it('opens General without an edit when the config has no backup settings', async () => {
    await openGroup(required, 'general')
    expect(screen.getByTestId('backup-settings')).toBeTruthy()
    expect((document.getElementById('backup_keep') as HTMLInputElement).value).toBe('10')
    expect(get(hasUnsavedChanges)).toBe(false)
  })

  it.each(['library', 'anilist', 'downloads', 'client', 'shoko', 'browser', 'general', 'logs', 'search'])(
    'opens %s without an edit when the config has none of the optional fields',
    async (group) => {
      await openGroup(required, group)
      expect(get(hasUnsavedChanges)).toBe(false)
    },
  )

  it('still saves an edit made to a field the config lacked', async () => {
    await openGroup(required, 'general')
    await fireEvent.input(document.getElementById('backup_keep') as HTMLInputElement, { target: { value: '3' } })
    await flush()
    expect(get(hasUnsavedChanges)).toBe(true)
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    expect(vi.mocked(client.updateConfig).mock.calls[0][0]).toMatchObject({ backup_keep: 3, backup_enabled: true })
  })
})
