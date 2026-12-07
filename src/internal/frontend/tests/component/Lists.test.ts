import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import Lists from '../../src/routes/Lists.svelte'
import * as client from '../../src/lib/api/client.js'
import type { AnimeList, Config } from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', async () => {
  const actual = await vi.importActual<typeof client>('../../src/lib/api/client.js')
  return {
    LIST_STATUSES: actual.LIST_STATUSES,
    getLists: vi.fn(),
    getConfig: vi.fn(),
    getAnimes: vi.fn(),
    createList: vi.fn(),
    saveList: vi.fn(),
    deleteList: vi.fn(),
  }
})

const kids = (over: Partial<AnimeList> = {}): AnimeList => ({
  id: 'kids',
  name: 'Kids',
  sources: [{ account: 'anilist:me', status: 'CURRENT' }],
  anime: [21],
  except: [],
  members: [21, 154587],
  ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(client.getConfig).mockResolvedValue({ anilist_usernames: ['me'], mal_usernames: ['other'], download_statuses: ['CURRENT', 'REPEATING'] } as Config)
  vi.mocked(client.getAnimes).mockResolvedValue([
    { anime_id: 21, name: 'One Piece' },
    { anime_id: 154587, name: 'Frieren' },
  ] as never)
  vi.mocked(client.saveList).mockImplementation(async (l) => ({ ...l, members: l.members }))
})

// The lists made in the app (decisions/199): sources, anime picked one by one and exceptions, each
// change saved whole.
describe('Lists page', () => {
  it('shows a list with its sources, picked anime and what it holds', async () => {
    vi.mocked(client.getLists).mockResolvedValue([kids()])
    render(Lists)
    const card = await screen.findByRole('region', { name: 'Kids' })
    expect(within(card).getByText('2 anime now')).toBeTruthy()
    expect(within(card).getByText('anilist:me: Watching')).toBeTruthy()
    expect(within(card).getAllByText('One Piece').length).toBeGreaterThan(0)
  })

  it('adds a source, picks an anime by name and adds an exception', async () => {
    vi.mocked(client.getLists).mockResolvedValue([kids()])
    render(Lists)
    const card = await screen.findByRole('region', { name: 'Kids' })

    await fireEvent.change(within(card).getByLabelText('Status'), { target: { value: 'PLANNING' } })
    await fireEvent.click(within(card).getByRole('button', { name: 'Add source' }))
    await waitFor(() => expect(client.saveList).toHaveBeenCalledTimes(1))
    expect(vi.mocked(client.saveList).mock.calls[0][0].sources).toEqual([
      { account: 'anilist:me', status: 'CURRENT' },
      { account: 'anilist:me', status: 'PLANNING' },
    ])
    expect(await within(card).findByText('Not in Download Statuses: holds nothing')).toBeTruthy()

    await fireEvent.input(within(card).getByLabelText('Exceptions: Anime name or AniList id'), { target: { value: 'frieren' } })
    await fireEvent.submit(within(card).getByLabelText('Exceptions: Anime name or AniList id').closest('form')!)
    await waitFor(() => expect(client.saveList).toHaveBeenCalledTimes(2))
    expect(vi.mocked(client.saveList).mock.calls[1][0].except).toEqual([154587])
  })

  it('makes a list and deletes one after asking', async () => {
    vi.mocked(client.getLists).mockResolvedValue([kids()])
    vi.mocked(client.createList).mockResolvedValue({ id: 'bd', name: 'BD', members: [] })
    vi.mocked(client.deleteList).mockResolvedValue(undefined)
    render(Lists)
    await screen.findByRole('region', { name: 'Kids' })
    await fireEvent.input(screen.getByLabelText('New list name'), { target: { value: 'BD' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Add list' }))
    await screen.findByRole('region', { name: 'BD' })
    expect(client.createList).toHaveBeenCalledWith('BD')

    await fireEvent.click(within(screen.getByRole('region', { name: 'Kids' })).getByRole('button', { name: 'Delete' }))
    const dialog = await screen.findByRole('dialog')
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(client.deleteList).toHaveBeenCalledWith('kids'))
  })
})

// A list set from the CLI can hold an anime twice: the page still renders (a keyed each threw on
// the duplicate key and the page stayed blank).
describe('Lists page with repeated members', () => {
  it('renders a list that holds an anime twice', async () => {
    vi.mocked(client.getLists).mockResolvedValue([kids({ members: [21, 21, 154587] })])
    render(Lists)
    await screen.findByText('Kids')
    expect(screen.getAllByText('One Piece').length).toBeGreaterThanOrEqual(2)
  })
})
