import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, fireEvent, screen } from '@testing-library/svelte'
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
  getEpisodeNow: vi.fn(),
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
  anime_id: 42, name: 'Test Anime', episodes_downloaded: 0, episodes_released: 1, episodes_watched: 0,
  episodes_pending: 1, total_episodes: 12, latest_episode_number: 0, last_download_date: '',
}

beforeEach(() => {
  vi.mocked(client.getLastCheck).mockResolvedValue({ finished_at: '0001-01-01T00:00:00Z', pass_error: '', problems: [], limits: [] })
  const detail: AnimeDetailResponse = {
    anime_id: 42, total_episodes: 12, progress: 0, status: 'CURRENT', next_sweep_at: '2026-12-02T05:00:00Z',
    episodes: [{ episode_number: 9, airing_at: 0, time_until_airing: 0, is_aired: true, is_watched: false, is_downloaded: false, waiting: 'sweep' }],
  }
  vi.mocked(client.getAnimeDetail).mockResolvedValue(detail)
  vi.mocked(client.getAnimes).mockResolvedValue([info])
  vi.mocked(client.getTorrents).mockResolvedValue([])
})

// An episode waiting for the sweep says so and offers Get now, which downloads it at once with no
// confirm step: nothing is replaced (decisions/209).
describe('AnimeDetail — get now', () => {
  it('shows the sweep wait and downloads the episode now', async () => {
    vi.mocked(client.getEpisodeNow).mockResolvedValue({ episodes: [{ episode: 9, outcome: 'added', name: '[Trix] Test Anime - 09' }] })
    const success = vi.spyOn(toast, 'success')
    render(AnimeDetail, { props: { params: { id: '42' } } })
    for (let i = 0; i < 4; i++) await tick()

    expect(screen.getAllByText(/Waiting for the sweep at/).length).toBeGreaterThan(0)
    await fireEvent.click(screen.getAllByRole('button', { name: 'Get now' })[0])
    for (let i = 0; i < 4; i++) await tick()

    expect(client.getEpisodeNow).toHaveBeenCalledWith(42, 9)
    expect(client.downloadEpisode).not.toHaveBeenCalled()
    expect(success).toHaveBeenCalledWith('Episode 9 is downloading.')
  })

  // Over the ask-first size nothing downloads: the toast says it waits for an OK (decisions/196).
  it('says when the best release waits for an OK over the ask-first size', async () => {
    vi.mocked(client.getEpisodeNow).mockResolvedValue({ episodes: [{ episode: 9, outcome: 'ask', name: '[Big] Test Anime - 09 [remux]' }] })
    const info = vi.spyOn(toast, 'info')
    render(AnimeDetail, { props: { params: { id: '42' } } })
    for (let i = 0; i < 4; i++) await tick()

    await fireEvent.click(screen.getAllByRole('button', { name: 'Get now' })[0])
    for (let i = 0; i < 4; i++) await tick()

    expect(info).toHaveBeenCalledWith(expect.stringMatching(/^The best release of episode 9 is over the Ask First size/))
  })
})
