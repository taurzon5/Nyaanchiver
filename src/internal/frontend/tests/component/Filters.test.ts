import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import Filters from '../../src/routes/Filters.svelte'
import AnimeFiltersPanel from '../../src/components/AnimeFiltersPanel.svelte'
import * as client from '../../src/lib/api/client.js'
import type { Filter } from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', async () => {
  const actual = await vi.importActual<typeof client>('../../src/lib/api/client.js')
  return {
    NOT_STATED_MODES: actual.NOT_STATED_MODES,
    getFilters: vi.fn(),
    getLists: vi.fn(),
    createFilter: vi.fn(),
    saveFilter: vi.fn(),
    deleteFilter: vi.fn(),
    getAnimeFilters: vi.fn(),
  }
})

const dual = (over: Partial<Filter> = {}): Filter => ({ id: 'dual', name: 'Dual audio', enabled: true, priority: 20, lists: [], ...over })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(client.getLists).mockResolvedValue([
    { id: 'kids', name: 'Kids', members: [] },
    { id: 'bd', name: 'BD', members: [] },
  ])
  vi.mocked(client.saveFilter).mockImplementation(async (f) => f)
})

// The filters (decisions/200): each card is a draft saved whole, with only the fields set.
describe('Filters page', () => {
  it('puts a filter on a list, sets a field and saves only what is set', async () => {
    vi.mocked(client.getFilters).mockResolvedValue([dual()])
    render(Filters)
    const card = await screen.findByRole('region', { name: 'Dual audio' })
    expect(within(card).getByText('On no list: this filter applies to nothing.')).toBeTruthy()
    expect((within(card).getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true)

    await fireEvent.click(within(card).getByRole('checkbox', { name: 'Kids' }))
    const match = card.querySelector('#f-dual-audio_languages-match') as HTMLInputElement
    await fireEvent.input(match, { target: { value: 'ja, en' } })
    await fireEvent.keyDown(match, { key: 'Enter' })
    await fireEvent.click(within(card).getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(client.saveFilter).toHaveBeenCalled())
    const body = vi.mocked(client.saveFilter).mock.calls[0][0]
    expect(body.lists).toEqual(['kids'])
    expect(body.audio_languages).toEqual({ match: ['ja', 'en'], except: [] })
    expect(body.resolutions).toBeUndefined()
    expect(body.seeders).toBeUndefined()
  })

  it('makes a filter and deletes one after asking', async () => {
    vi.mocked(client.getFilters).mockResolvedValue([dual()])
    vi.mocked(client.createFilter).mockResolvedValue(dual({ id: 'any', name: 'Anything', priority: 0 }))
    vi.mocked(client.deleteFilter).mockResolvedValue(undefined)
    render(Filters)
    await screen.findByRole('region', { name: 'Dual audio' })
    await fireEvent.input(screen.getByLabelText('New filter name'), { target: { value: 'Anything' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Add filter' }))
    await screen.findByRole('region', { name: 'Anything' })

    await fireEvent.click(within(screen.getByRole('region', { name: 'Dual audio' })).getByRole('button', { name: 'Delete' }))
    const dialog = await screen.findByRole('dialog')
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(client.deleteFilter).toHaveBeenCalledWith('dual'))
  })
})

describe('Anime page: lists and filters', () => {
  it('names the lists and the filters, best first', async () => {
    vi.mocked(client.getAnimeFilters).mockResolvedValue({ lists: ['kids'], filters: [{ id: 'dual', name: 'Dual audio', priority: 20 }] })
    render(AnimeFiltersPanel, { animeId: 21 })
    expect(await screen.findByText('In: Kids')).toBeTruthy()
    expect(screen.getByText('Filters, best first: Dual audio (20)')).toBeTruthy()
  })

  it('shows nothing for an anime in no list', async () => {
    vi.mocked(client.getAnimeFilters).mockResolvedValue({ lists: [], filters: [] })
    render(AnimeFiltersPanel, { animeId: 21 })
    await waitFor(() => expect(client.getAnimeFilters).toHaveBeenCalled())
    expect(screen.queryByTestId('anime-filters')).toBeNull()
  })
})
