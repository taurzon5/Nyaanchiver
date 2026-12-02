import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import Config from '../../src/routes/Config.svelte'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', async () => {
  const actual = await vi.importActual<typeof client>('../../src/lib/api/client.js')
  return { ...actual, getConfig: vi.fn(), updateConfig: vi.fn(), getStatus: vi.fn().mockResolvedValue({}) }
})

// The filters' default and the known groups live in Configuration (decisions/201).
describe('Config — known groups', () => {
  beforeEach(() => vi.clearAllMocks())

  it('edits a known group and saves it with the config', async () => {
    vi.mocked(client.getConfig).mockResolvedValue({
      completed_anime_path: '/anime', check_interval: 10, episode_retry_limit: 3, max_concurrent_downloads: 3,
      max_batch_torrent_size_gb: 100, max_episode_torrent_size_gb: 5, min_seeders: 3, max_search_pages: 5,
      nyaa_request_delay_seconds: 0, min_free_disk_gb: 10, max_episodes_per_anime: 0, delete_watched_episodes: true,
      watched_episodes_to_keep: 2, anilist_usernames: [], mal_usernames: [], download_statuses: ['CURRENT'],
      filters_when_not_stated: 'smart_and_groups',
      known_groups: [{ group: 'SubsPlease', service: 'cr', audio_languages: ['ja'] }],
    } as never)
    vi.mocked(client.updateConfig).mockResolvedValue(undefined as never)
    render(Config)
    await waitFor(() => expect(client.getConfig).toHaveBeenCalled())
    await fireEvent.click(await screen.findByRole('button', { name: /^Torrent Search/ }))
    const block = await screen.findByTestId('known-groups')
    await fireEvent.input(within(block).getByLabelText('SubsPlease: Service'), { target: { value: 'nf' } })
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await waitFor(() => expect(client.updateConfig).toHaveBeenCalled())
    expect(vi.mocked(client.updateConfig).mock.calls[0][0].known_groups).toEqual([{ group: 'SubsPlease', service: 'nf', audio_languages: ['ja'] }])
  })
})
