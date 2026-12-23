import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import BooksPastScan from '../../src/routes/BooksPastScan.svelte'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getPastScan: vi.fn(),
  startPastScan: vi.fn(),
  stopPastScan: vi.fn(),
  followBook: vi.fn(),
  followBookByName: vi.fn(),
}))

const idle: client.PastScanStatus = { running: false, pages_read: 0, judged: 0, taken: 0, taken_bytes: 0, releases: [], skipped: {} }

beforeEach(() => {
  vi.clearAllMocks()
})

describe('Past scan page (decisions/292)', () => {
  it('starts a scan with what the form says, empty numbers left to the daemon', async () => {
    vi.mocked(client.getPastScan).mockResolvedValue(idle)
    vi.mocked(client.startPastScan).mockResolvedValue({ pages: 20, min_seeders: 3, max_gb: 50 })
    render(BooksPastScan)
    await screen.findByTestId('past-scan-none')
    const form = screen.getByTestId('past-scan-form')
    await fireEvent.input(within(form).getByRole('searchbox'), { target: { value: 'Yen Press' } })
    await fireEvent.input(within(form).getByLabelText(/Pages to read/), { target: { value: '20' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Start past scan' }))
    await waitFor(() =>
      expect(client.startPastScan).toHaveBeenCalledWith({ query: 'Yen Press', pages: 20, min_seeders: undefined, max_gb: undefined }),
    )
  })

  it('shows a running scan with Stop, what it took and the skips by reason', async () => {
    vi.mocked(client.getPastScan).mockResolvedValue({
      running: true,
      request: { pages: 10, min_seeders: 3, max_gb: 50 },
      started_at: '2026-12-19T06:00:00Z',
      pages_read: 2,
      judged: 150,
      taken: 1,
      taken_bytes: 300 << 20,
      releases: [
        { nyaa_id: 1, name: 'Old Title v01-03 (Digital)', size_bytes: 300 << 20, verdict: 'taken', kind: 'manga', title: 'Old Title' },
        { nyaa_id: 2, name: 'Another v01 (Digital)', size_bytes: 1, verdict: 'skipped', reason: 'already downloaded' },
      ],
      skipped: { 'already downloaded': 120, 'a bundle of several titles': 29 },
    })
    vi.mocked(client.stopPastScan).mockResolvedValue({ stopped: true })
    render(BooksPastScan)
    const status = await screen.findByTestId('past-scan-status')
    expect(status.textContent).toMatch(/Pages 2 of 10/)
    const list = screen.getByTestId('past-scan-list')
    expect(within(list).getByText(/Filed as Old Title/)).toBeTruthy()
    expect(within(list).queryByText('Another v01 (Digital)')).toBeNull()
    const skipped = screen.getByTestId('past-scan-skipped')
    expect(skipped.textContent).toMatch(/120\s*already downloaded/)
    await fireEvent.click(screen.getByRole('button', { name: 'Stop' }))
    await waitFor(() => expect(client.stopPastScan).toHaveBeenCalled())
  })

  it('says how a finished scan ended', async () => {
    vi.mocked(client.getPastScan).mockResolvedValue({
      ...idle,
      request: { pages: 10, min_seeders: 3, max_gb: 50 },
      started_at: '2026-12-19T06:00:00Z',
      finished_at: '2026-12-19T06:30:00Z',
      end: 'budget',
      pages_read: 4,
    })
    render(BooksPastScan)
    expect((await screen.findByTestId('past-scan-status')).textContent).toMatch(/size budget is spent/)
    expect(screen.getByRole('button', { name: 'Start past scan' })).toBeTruthy()
  })
})
