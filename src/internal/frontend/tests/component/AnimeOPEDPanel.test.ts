import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte'
import AnimeOPEDPanel from '../../src/components/AnimeOPEDPanel.svelte'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getAnimeOPED: vi.fn(),
  getOPEDNow: vi.fn(),
  updateAnimeOPED: vi.fn(),
}))

const getAnimeOPED = vi.mocked(client.getAnimeOPED)
const getOPEDNow = vi.mocked(client.getOPEDNow)
const updateAnimeOPED = vi.mocked(client.updateAnimeOPED)

const empty: client.OPEDStatus = {
  enabled: false,
  source: 'global',
  inherited: false,
  record: null,
  in_library: false,
  in_pack: false,
  queued: false,
  next_search_at: null,
  last_search_at: null,
}

beforeEach(() => vi.clearAllMocks())

describe('AnimeOPEDPanel (decisions/211)', () => {
  it('gets the creditless openings and endings now and shows what was taken', async () => {
    getAnimeOPED.mockResolvedValueOnce(empty).mockResolvedValueOnce({
      ...empty,
      in_library: true,
      record: { media_id: 21, name: 'Show', hash: 'aa', release: '[Grp] Show NCOP', files: ['NCOP.mkv', 'NCED.mkv'], added_at: '2026-12-01T00:00:00Z' },
    })
    getOPEDNow.mockResolvedValue({ found: true, release: '[Grp] Show NCOP', files: ['NCOP.mkv', 'NCED.mkv'], candidates: 1, checked: 1 })
    render(AnimeOPEDPanel, { animeId: 21 })

    const button = await screen.findByRole('button', { name: 'Get OP/ED' })
    await fireEvent.click(button)
    await waitFor(() => expect(getOPEDNow).toHaveBeenCalledWith(21))
    expect(await screen.findByTestId('anime-op-ed-record')).toHaveTextContent('Taken from [Grp] Show NCOP (2 files)')
    // Taken and in the library: nothing more to get.
    expect(screen.getByRole('button', { name: 'Get OP/ED' })).toBeDisabled()
  })

  it("sets the anime's own setting, and says what following the queue gives", async () => {
    getAnimeOPED.mockResolvedValue({ ...empty, enabled: true, source: 'queue', inherited: true })
    updateAnimeOPED.mockResolvedValue(undefined)
    render(AnimeOPEDPanel, { animeId: 21 })

    const select = (await screen.findByLabelText('Download them')) as HTMLSelectElement
    expect(select.value).toBe('default')
    expect(screen.getByRole('option', { name: 'Follow the queue (on)' })).toBeInTheDocument()
    await fireEvent.change(select, { target: { value: 'off' } })
    await waitFor(() => expect(updateAnimeOPED).toHaveBeenCalledWith(21, 'off'))
  })

  // The select's value only follows `chosen` when it changes: a failed save left it showing the
  // value that wasn't saved.
  it('puts the select back on the saved setting when a change fails to save', async () => {
    getAnimeOPED.mockResolvedValue({ ...empty, enabled: true, source: 'queue', inherited: true })
    updateAnimeOPED.mockRejectedValue(new Error('daemon unreachable'))
    render(AnimeOPEDPanel, { animeId: 21 })

    const select = (await screen.findByLabelText('Download them')) as HTMLSelectElement
    await fireEvent.change(select, { target: { value: 'off' } })
    await waitFor(() => expect(updateAnimeOPED).toHaveBeenCalledWith(21, 'off'))
    await waitFor(() => expect(select).not.toBeDisabled())
    expect(select.value).toBe('default')
  })

  it('says a downloaded pack already holds them', async () => {
    getAnimeOPED.mockResolvedValue({ ...empty, in_pack: true })
    render(AnimeOPEDPanel, { animeId: 21 })
    expect(await screen.findByText('A downloaded pack of this anime already holds them.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Get OP/ED' })).toBeDisabled()
  })
})
