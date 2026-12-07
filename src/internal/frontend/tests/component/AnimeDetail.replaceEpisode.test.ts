import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, fireEvent, screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import AnimeDetail from '../../src/routes/AnimeDetail.svelte'
import * as client from '../../src/lib/api/client.js'
import type { AnimeDetailResponse, AnimeInfo } from '../../src/lib/api/client.js'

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
    anime_id: 42, total_episodes: 12, progress: 0, status: 'CURRENT',
    episodes: [{ episode_number: 3, airing_at: 0, time_until_airing: 0, is_aired: true, is_watched: false, is_downloaded: false }],
  }
  vi.mocked(client.getAnimeDetail).mockResolvedValue(detail)
  vi.mocked(client.getAnimes).mockResolvedValue([info])
  vi.mocked(client.getTorrents).mockResolvedValue([])
})

describe('AnimeDetail — replace an episode with a magnet', () => {
  it('sends the magnet once when Enter is pressed again while the first one is on its way', async () => {
    vi.mocked(client.replaceEpisodeWithMagnet).mockReturnValue(new Promise(() => {}))
    render(AnimeDetail, { props: { params: { id: '42' } } })
    for (let i = 0; i < 4; i++) await tick()

    await fireEvent.click(screen.getAllByRole('button', { name: 'More actions for episode 3' })[0])
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Replace' }))
    await tick()

    const field = screen.getByPlaceholderText('magnet:?xt=urn:btih:...') as HTMLInputElement
    field.value = 'magnet:?xt=urn:btih:aaaa'
    await fireEvent.input(field)
    await fireEvent.keyDown(field, { key: 'Enter' })
    await fireEvent.keyDown(field, { key: 'Enter' })
    await tick()

    expect(client.replaceEpisodeWithMagnet).toHaveBeenCalledTimes(1)
  })
})
