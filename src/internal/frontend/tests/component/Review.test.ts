import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import Review from '../../src/routes/Review.svelte'
import AnimeReviewPanel from '../../src/components/AnimeReviewPanel.svelte'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getReviews: vi.fn(),
  acceptReview: vi.fn(),
  rejectReview: vi.fn(),
  forgetRejection: vi.fn(),
  getAnimeAliases: vi.fn(),
  addAnimeAlias: vi.fn(),
  removeAnimeAlias: vi.fn(),
}))

const held = (id: string, name: string, title: string) => ({
  id,
  anime_id: 20605,
  anime_name: 'Tokyo Ghoul',
  name,
  title,
  magnet: 'magnet:?xt=urn:btih:' + id,
  episodes: [5],
  seeders: 40,
  held_at: '2026-11-27T20:00:00Z',
})

beforeEach(() => {
  vi.clearAllMocks()
})

describe('To review page (decisions/172)', () => {
  it('lists held releases with their anime and accepts one', async () => {
    vi.mocked(client.getReviews)
      .mockResolvedValueOnce({ held: [held('20605-1', '[HorribleSubs] Tokyo Ghoul re - 05 [1080p].mkv', 'Tokyo Ghoul re')], rejected: [] })
      .mockResolvedValue({ held: [], rejected: [] })
    vi.mocked(client.acceptReview).mockResolvedValue({ episodes: 1, alias: 'Tokyo Ghoul re' })
    render(Review)

    await screen.findByText('[HorribleSubs] Tokyo Ghoul re - 05 [1080p].mkv')
    expect(screen.getByText('Tokyo Ghoul')).toBeTruthy()
    await fireEvent.click(screen.getByRole('button', { name: 'Accept' }))
    expect(client.acceptReview).toHaveBeenCalledWith('20605-1')
    await screen.findByText(/Nothing is waiting for review/)
  })

  it('rejects with the two independent choices', async () => {
    vi.mocked(client.getReviews).mockResolvedValue({ held: [held('20605-1', '[X] Tokyo Ghoul re - 05', 'Tokyo Ghoul re')], rejected: [] })
    vi.mocked(client.rejectReview).mockResolvedValue({ removed: 1 })
    render(Review)

    await screen.findByText('[X] Tokyo Ghoul re - 05')
    await fireEvent.click(screen.getByRole('button', { name: 'Reject' }))
    // The release box starts ticked, the title box unticked: untick one, tick the other.
    await fireEvent.click(await screen.findByLabelText(/Never hold this release again/))
    await fireEvent.click(screen.getByLabelText(/Never hold a release titled "Tokyo Ghoul re"/))
    const buttons = screen.getAllByRole('button', { name: 'Reject' })
    await fireEvent.click(buttons[buttons.length - 1])
    await waitFor(() => expect(client.rejectReview).toHaveBeenCalledWith('20605-1', { release: false, title: true }))
  })

  it('says so when nothing is held', async () => {
    vi.mocked(client.getReviews).mockResolvedValue({ held: [], rejected: [] })
    render(Review)
    await screen.findByText(/Nothing is waiting for review/)
  })
})

describe("anime page's review panel (decisions/173)", () => {
  it('shows learned aliases, no field while typed aliases are off, and undoes a rejection', async () => {
    vi.mocked(client.getReviews).mockResolvedValue({ held: [], rejected: [{ anime_id: 20605, title: 'Tokyo Ghoul re', at: '2026-11-27T20:00:00Z' }] })
    vi.mocked(client.getAnimeAliases).mockResolvedValue({
      aliases: [{ name: 'Tokyo Kushu', at: '2026-11-27T20:00:00Z' }, { name: 'TG', typed: true, at: '2026-11-27T20:00:00Z' }],
      typed_aliases: false,
    })
    vi.mocked(client.forgetRejection).mockResolvedValue(undefined)
    render(AnimeReviewPanel, { animeId: 20605 })

    await screen.findByText('Tokyo Kushu')
    expect(screen.queryByText('TG')).toBeNull()
    expect(screen.queryByLabelText('Another name to match')).toBeNull()
    await fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(client.forgetRejection).toHaveBeenCalledWith(20605, { title: 'Tokyo Ghoul re' })
  })

  it('takes a typed alias while the option is on', async () => {
    vi.mocked(client.getReviews).mockResolvedValue({ held: [], rejected: [] })
    vi.mocked(client.getAnimeAliases).mockResolvedValue({ aliases: [], typed_aliases: true })
    vi.mocked(client.addAnimeAlias).mockResolvedValue({ aliases: [{ name: 'Dunmeshi', typed: true, at: '2026-11-27T20:00:00Z' }], typed_aliases: true })
    render(AnimeReviewPanel, { animeId: 153518 })

    const input = await screen.findByLabelText('Another name to match')
    await fireEvent.input(input, { target: { value: 'Dunmeshi' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect(client.addAnimeAlias).toHaveBeenCalledWith(153518, 'Dunmeshi')
    await screen.findByText('Dunmeshi')
  })
})

// A large download waits for an OK (decisions/196): Download accepts it, Skip remembers the release
// with no dialog, and no title line is shown since it already matched.
describe('To review: large downloads', () => {
  it('downloads one and skips another', async () => {
    const big = { ...held('20605-9', '[Big] Tokyo Ghoul BD pack', 'Tokyo Ghoul'), kind: 'large' as const, is_batch: true, episodes: [1, 2], size: 80 * 2 ** 30 }
    const huge = { ...big, id: '20605-10', name: '[Huge] Tokyo Ghoul remux' }
    vi.mocked(client.getReviews).mockResolvedValue({ held: [big, huge], rejected: [] })
    vi.mocked(client.acceptReview).mockResolvedValue({ episodes: 2, alias: '' })
    vi.mocked(client.rejectReview).mockResolvedValue({ removed: 1 })
    render(Review)

    await screen.findByText('[Big] Tokyo Ghoul BD pack')
    expect(screen.getAllByText('Large download, waits for your OK')).toHaveLength(2)
    expect(screen.queryByRole('button', { name: 'Accept' })).toBeNull()
    await fireEvent.click(screen.getAllByRole('button', { name: 'Download' })[0])
    expect(client.acceptReview).toHaveBeenCalledWith('20605-9')
    await fireEvent.click(screen.getAllByRole('button', { name: 'Skip' })[1])
    await waitFor(() => expect(client.rejectReview).toHaveBeenCalledWith('20605-10', { release: true, title: false }))
  })
})
