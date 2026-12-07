import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte'
import ProcurementCard from '../../src/components/ProcurementCard.svelte'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', async () => {
  const actual = await vi.importActual<typeof client>('../../src/lib/api/client.js')
  return { ApiError: actual.ApiError, getSweep: vi.fn(), getSearchQueue: vi.fn(), runSweep: vi.fn() }
})

const hourAgo = new Date(Date.now() - 3600_000).toISOString()

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(client.getSweep).mockResolvedValue({
    running: false,
    next_at: new Date(Date.now() + 5 * 3600_000).toISOString(),
    last: { read_at: hourAgo, rows: 312, requests: 5 },
    categories: ['english'],
  })
  vi.mocked(client.getSearchQueue).mockResolvedValue({
    budget: 200, period: 'day', used: 12, budget_left: 188, spacing_seconds: 432,
    next_search_at: new Date(Date.now() + 300_000).toISOString(), open: true, running: false, last_search_at: null,
    entries: [{ media_id: 21, name: 'One Piece', joined_at: hourAgo, reason: 'missing', episodes: [1100, 1101] }],
  })
  vi.mocked(client.runSweep).mockResolvedValue(undefined)
})

// The Status page shows the last sweep, the next one, the budget left and the anime waiting
// (decisions/190, decisions/191).
describe('ProcurementCard', () => {
  it('shows the last sweep and the search queue', async () => {
    render(ProcurementCard)
    await waitFor(() => expect(screen.getByTestId('procurement-last-sweep').textContent).toMatch(/312 uploads in 5 requests/))
    expect(screen.getByTestId('procurement-queue').textContent).toMatch(/1 waiting · 188 of 200 searches left this day/)
    expect(screen.getByRole('link', { name: 'One Piece' })).toHaveAttribute('href', '#/status/21')
    expect(screen.getByText('2 episodes')).toBeTruthy()
  })

  it('lists the book and OP/ED entries, which carry no episodes, by what they search (decisions/232)', async () => {
    vi.mocked(client.getSearchQueue).mockResolvedValue({
      budget: 200, period: 'day', used: 0, budget_left: 200, spacing_seconds: 432,
      next_search_at: null, open: true, running: false, last_search_at: null,
      entries: [
        { media_id: 30013, name: 'One Piece (manga)', joined_at: hourAgo, reason: 'book', episodes: null },
        { media_id: 9, name: 'Some Show', joined_at: hourAgo, reason: 'op_ed', episodes: null },
      ],
    })
    render(ProcurementCard)
    await waitFor(() => expect(screen.getByText('One Piece (manga)')).toBeTruthy())
    expect(screen.queryByRole('link', { name: 'One Piece (manga)' })).toBeNull()
    expect(screen.getByText('book')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Some Show' })).toHaveAttribute('href', '#/status/9')
    expect(screen.getByText('openings and endings')).toBeTruthy()
  })

  it("lists an anime's episode search and its OP/ED search side by side (decisions/211)", async () => {
    vi.mocked(client.getSearchQueue).mockResolvedValue({
      budget: 200, period: 'day', used: 0, budget_left: 200, spacing_seconds: 432,
      next_search_at: null, open: true, running: false, last_search_at: null,
      entries: [
        { media_id: 9, name: 'Some Show', joined_at: hourAgo, reason: 'missing', episodes: [12] },
        { media_id: 9, name: 'Some Show', joined_at: hourAgo, reason: 'op_ed', episodes: null },
      ],
    })
    render(ProcurementCard)
    await waitFor(() => expect(screen.getAllByRole('link', { name: 'Some Show' })).toHaveLength(2))
    expect(screen.getByText('1 episode')).toBeTruthy()
    expect(screen.getByText('openings and endings')).toBeTruthy()
  })

  it('sweeps now on request', async () => {
    render(ProcurementCard)
    await fireEvent.click(await screen.findByRole('button', { name: /sweep now/i }))
    await waitFor(() => expect(client.runSweep).toHaveBeenCalled())
  })

  it('says none yet before the first sweep', async () => {
    vi.mocked(client.getSweep).mockResolvedValue({ running: false, next_at: null, last: null, categories: ['english'] })
    render(ProcurementCard)
    await waitFor(() => expect(screen.getByTestId('procurement-last-sweep').textContent).toMatch(/none yet/))
  })
})
