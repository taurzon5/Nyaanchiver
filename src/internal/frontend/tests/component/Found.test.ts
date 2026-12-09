import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import Found from '../../src/routes/Found.svelte'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getFoundFiles: vi.fn(),
  scanFoundFiles: vi.fn(),
  setFoundAnime: vi.fn(),
  setFoundTorrent: vi.fn(),
  retryFoundFile: vi.fn(),
  forgetFoundFile: vi.fn(),
}))

const file = (over: Partial<client.FoundFile>): client.FoundFile => ({
  id: 'f1',
  path: '/media/old/Frieren stuff/third.mkv',
  size: 367001600,
  folder: '/media/old',
  state: 'unmatched',
  anime_id: 154587,
  anime_name: 'Frieren',
  reason: "no torrent of this anime in the stored daily sweeps or Nyaa's english category holds a file of exactly this size and content",
  found_at: '2026-12-01T10:00:00Z',
  updated_at: '2026-12-01T10:00:00Z',
  ...over,
})

const idle = { running: false, added: 0 }

beforeEach(() => {
  vi.clearAllMocks()
})

describe('Found files page (decisions/215)', () => {
  it('scans a folder', async () => {
    vi.mocked(client.getFoundFiles).mockResolvedValue({ files: [], scan: idle })
    vi.mocked(client.scanFoundFiles).mockResolvedValue({ running: true, folder: '/media/old', added: 0 })
    render(Found)
    await screen.findByText(/No found files yet/)
    await fireEvent.input(screen.getByLabelText('Folder to scan'), { target: { value: '/media/old' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Scan' }))
    expect(client.scanFoundFiles).toHaveBeenCalledWith('/media/old')
  })

  it('shows an unmatched file with its reason, and names its torrent', async () => {
    vi.mocked(client.getFoundFiles).mockResolvedValue({ files: [file({})], scan: idle })
    vi.mocked(client.setFoundTorrent).mockResolvedValue(file({ state: 'waiting', nyaa_id: 123 }))
    render(Found)
    await screen.findByText('third.mkv')
    expect(screen.getByTestId('found-reason').textContent).toMatch(/exactly this size/)
    expect(screen.getAllByText('No torrent matched').length).toBeGreaterThan(0)
    await fireEvent.click(screen.getByRole('button', { name: 'Name torrent' }))
    await fireEvent.input(screen.getByLabelText('Nyaa id or address'), { target: { value: 'https://nyaa.si/view/123' } })
    const buttons = screen.getAllByRole('button', { name: 'Name torrent' })
    await fireEvent.click(buttons[buttons.length - 1])
    await waitFor(() => expect(client.setFoundTorrent).toHaveBeenCalledWith('f1', 'https://nyaa.si/view/123'))
  })

  it('gives a file with no anime its anime, for the whole folder', async () => {
    vi.mocked(client.getFoundFiles).mockResolvedValue({
      files: [file({ state: 'no_anime', anime_id: undefined, anime_name: undefined, reason: undefined })],
      scan: idle,
    })
    vi.mocked(client.setFoundAnime).mockResolvedValue(file({ state: 'waiting' }))
    render(Found)
    await screen.findByText('third.mkv')
    expect(screen.queryByRole('button', { name: 'Name torrent' })).toBeNull()
    await fireEvent.click(screen.getByRole('button', { name: 'Set anime' }))
    await fireEvent.input(screen.getByLabelText('AniList id'), { target: { value: '154587' } })
    const buttons = screen.getAllByRole('button', { name: 'Set anime' })
    await fireEvent.click(buttons[buttons.length - 1])
    await waitFor(() => expect(client.setFoundAnime).toHaveBeenCalledWith('f1', 154587, true))
  })

  it('shows an adopted file with its torrent and episodes, and only Forget', async () => {
    vi.mocked(client.getFoundFiles).mockResolvedValue({
      files: [file({ state: 'adopted', reason: undefined, torrent_name: '[Grp] Frieren (01-28)', torrent_nyaa_id: 77, episodes: [3] })],
      scan: { running: false, added: 1, folder: '/media/old', finished_at: '2026-12-01T10:00:00Z' },
    })
    render(Found)
    await screen.findByText('third.mkv')
    expect(screen.getByText(/Torrent: \[Grp\] Frieren \(01-28\)/)).toBeTruthy()
    expect(screen.getByText(/Episode 3/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Set anime' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Forget' })).toBeTruthy()
    expect(screen.getByTestId('found-scan-status').textContent).toMatch(/1 video files in \/media\/old/)
  })
})
