import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, fireEvent, screen, within } from '@testing-library/svelte'
import { tick } from 'svelte'
import AnimeDetail from '../../src/routes/AnimeDetail.svelte'
import * as client from '../../src/lib/api/client.js'
import type { AnimeDetailResponse, AnimeInfo } from '../../src/lib/api/client.js'
import { toast } from '../../src/lib/stores/toast.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getAnimeDetail: vi.fn(),
  getAnimes: vi.fn(),
  getTorrents: vi.fn(),
  downloadEpisode: vi.fn(),
  deleteEpisode: vi.fn(),
  batchDeleteEpisodes: vi.fn(),
  batchRedownloadEpisodes: vi.fn(),
  releaseEpisode: vi.fn(),
  redownloadEpisode: vi.fn(),
  findAgainEpisode: vi.fn(),
  findAgainAnime: vi.fn(),
  replaceEpisodeWithMagnet: vi.fn(),
  replaceAnimeWithMagnet: vi.fn(),
  updateAnimeSettings: vi.fn(),
  removeStandaloneAnime: vi.fn(),
  deleteAnime: vi.fn(),
  unblacklistAnime: vi.fn(),
  deleteTorrent: vi.fn(),
  getLastCheck: vi.fn(),
}))

const info: AnimeInfo = {
  anime_id: 42, name: 'Test Anime', episodes_downloaded: 1, episodes_released: 1, episodes_watched: 0,
  episodes_pending: 0, total_episodes: 1, latest_episode_number: 1, last_download_date: '',
}

beforeEach(() => {
  vi.mocked(client.getLastCheck).mockResolvedValue({ finished_at: '0001-01-01T00:00:00Z', pass_error: '', problems: [], limits: [] })
  const detail: AnimeDetailResponse = {
    anime_id: 42, total_episodes: 1, progress: 0, status: 'CURRENT',
    episodes: [{ episode_number: 1, airing_at: 0, time_until_airing: 0, is_aired: true, is_watched: false, is_downloaded: true, episode_hash: 'abc' }],
  }
  vi.mocked(client.getAnimeDetail).mockResolvedValue(detail)
  vi.mocked(client.getAnimes).mockResolvedValue([info])
  vi.mocked(client.getTorrents).mockResolvedValue([])
})

// "Find again" on the whole anime searches Nyaa now (decisions/208), and when the best release is
// the one already downloaded it says so and points at the priorities.
describe('AnimeDetail — find again', () => {
  it('searches the whole anime and says when nothing better exists', async () => {
    vi.mocked(client.findAgainAnime).mockResolvedValue({ episodes: [{ episode: 1, outcome: 'same', name: '[Judas] Test Anime - 01' }] })
    const info = vi.spyOn(toast, 'info')
    render(AnimeDetail, { props: { params: { id: '42' } } })
    for (let i = 0; i < 4; i++) await tick()

    await fireEvent.click(screen.getByRole('button', { name: 'Find again' }))
    await tick()
    // A confirm first: the current release can be deleted once a better one is downloaded.
    expect(client.findAgainAnime).not.toHaveBeenCalled()
    const dialog = screen.getByRole('dialog')
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Find again' }))
    for (let i = 0; i < 4; i++) await tick()

    expect(client.findAgainAnime).toHaveBeenCalledWith(42)
    expect(info).toHaveBeenCalledWith(expect.stringMatching(/Check the priorities/))
  })
})
