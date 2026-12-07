import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte'
import Priorities from '../../src/routes/Priorities.svelte'
import * as client from '../../src/lib/api/client.js'
import type { Config, FamilyRanking, Priorities as P } from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getConfig: vi.fn(),
  getPriorityDefaults: vi.fn(),
  updatePriorities: vi.fn(),
  getQueues: vi.fn(),
  createQueue: vi.fn(),
  renameQueue: vi.fn(),
  orderQueues: vi.fn(),
  deleteQueue: vi.fn(),
  updateQueuePriorities: vi.fn(),
  setQueueNyaaSections: vi.fn(),
  clearQueueNyaaSections: vi.fn(),
  setQueueLimits: vi.fn(),
}))

const getConfig = vi.mocked(client.getConfig)
const getPriorityDefaults = vi.mocked(client.getPriorityDefaults)
const updatePriorities = vi.mocked(client.updatePriorities)

/** Lists with an add field: resolutions and the block list, and the family's groups, codecs and
 * audio. The criteria order, the families, a family's sources and its audio languages are closed
 * sets. */
const LISTS_WITH_ADD = 5

const CRITERIA = ['language', 'health', 'source', 'codec', 'fansub', 'audio', 'size']

function family(over: Partial<FamilyRanking> = {}): FamilyRanking {
  return {
    criteria_order: CRITERIA,
    sources: ['bd', 'bdrip', 'bdremux'],
    fansubs: ['subsplease', 'erai-raws'],
    codecs: ['h.264', 'hevc', 'av1', 'xvid'],
    audio: ['flac'],
    languages: ['dual', 'en', 'ja'],
    ...over,
  }
}

/** A ranking; bd overrides the BD family, the tab that shows first. */
function priorities(over: Partial<P> = {}, bd: Partial<FamilyRanking> = {}): P {
  return {
    resolutions: ['1080p', '720p'],
    families: ['bd', 'web', 'dvd_tv'],
    bd: family(bd),
    web: family({ sources: ['web-dl', 'webrip'], criteria_order: ['language', 'health', 'source', 'codec', 'fansub', 'size'] }),
    dvd_tv: family({ sources: ['tv', 'dvd', 'hdtv'] }),
    ignore_list: ['[dub]'],
    ...over,
  }
}

/** Renders with the user's config diverging (or not) from the backend defaults. jsdom's locale is en. */
async function setup(userPriorities: P = priorities(), ready = 'Codec') {
  getConfig.mockResolvedValue({ priorities: userPriorities } as Config)
  getPriorityDefaults.mockResolvedValue(priorities())
  render(Priorities)
  await waitFor(() => expect(getConfig).toHaveBeenCalled())
  await screen.findByText(ready)
}

beforeEach(() => vi.clearAllMocks())

describe('Priorities', () => {
  // Unchecking doesn't remove it from the screen: a token outside the list already ranks as the
  // worst in the backend, so it stays visible, unchecked, and comes back with one click.
  it("shows the canonical token missing from the user's list, unchecked", async () => {
    await setup(priorities({}, { codecs: ['h.264', 'hevc'] }))

    // The Checkbox's "✓" glyph is part of the <label>'s textContent, hence the regex matcher.
    expect((screen.getByLabelText(/Use av1$/) as HTMLInputElement).checked).toBe(false)
    expect((screen.getByLabelText(/Use h\.264$/) as HTMLInputElement).checked).toBe(true)
  })

  // `config set` can save a list with a token twice; keyed by token, the page failed to render.
  it('renders a list that repeats a token', async () => {
    await setup(priorities({}, { codecs: ['h.264', 'hevc', 'h.264'] }))

    expect(screen.getAllByLabelText(/Use h\.264$/)).toHaveLength(2)
  })

  it('checking/unchecking adds to and removes from the saved list', async () => {
    await setup(priorities({}, { codecs: ['h.264', 'hevc', 'av1', 'xvid'] }))

    await fireEvent.click(screen.getByLabelText(/Use av1$/))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(updatePriorities).toHaveBeenCalled())
    expect(updatePriorities.mock.calls[0][0].bd.codecs).toEqual(['h.264', 'hevc', 'xvid'])
  })

  // ✕ only on what the user created (including the inert leftovers of an old config.json, like "x265").
  it('only offers to remove an item that is not in the default', async () => {
    await setup(priorities({}, { codecs: ['h.264', 'x265'] }))

    expect(screen.getByLabelText('Remove x265')).toBeTruthy()
    expect(screen.queryByLabelText('Remove h.264')).toBeNull()
  })

  // A family's criteria order is a closed set (the backend silently skips a criterion it doesn't
  // know) and all six always show, checked or not: there's no add field there.
  it('criteria order has no add field, and shows the missing criterion unchecked', async () => {
    await setup(priorities({}, { criteria_order: ['health', 'fansub'] }))

    expect(screen.getAllByPlaceholderText('Add item')).toHaveLength(LISTS_WITH_ADD)
    expect((screen.getByLabelText(/Use codec$/) as HTMLInputElement).checked).toBe(false)
    expect((screen.getByLabelText(/Use health$/) as HTMLInputElement).checked).toBe(true)
    expect(screen.queryByLabelText(/Use resolution$/)).toBeNull()
  })

  // The audio language list is a closed set: the three tokens a release name reads as, in order,
  // with no add field, and a token unticked leaves the saved list (decisions/233).
  it('orders the audio languages as a closed list', async () => {
    await setup()
    expect(screen.getByText('Audio language')).toBeTruthy()
    expect(screen.getAllByPlaceholderText('Add item')).toHaveLength(LISTS_WITH_ADD)
    expect((screen.getByLabelText(/Use language$/) as HTMLInputElement).checked).toBe(true)
    await fireEvent.click(screen.getByLabelText(/Use en$/))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(updatePriorities).toHaveBeenCalled())
    expect(updatePriorities.mock.calls[0][0].bd.languages).toEqual(['dual', 'ja'])
  })

  // The shared lists come first; the family tabs pick whose own lists show, and a change there
  // reaches that family alone (decisions/195).
  it("edits one family's lists at a time", async () => {
    await setup()
    expect(screen.getByRole('heading', { name: 'Every release' })).toBeTruthy()
    expect(screen.getByRole('radio', { name: 'BD' }).getAttribute('aria-checked')).toBe('true')
    expect(screen.getByLabelText(/Use bdremux$/)).toBeTruthy()

    await fireEvent.click(screen.getByRole('radio', { name: 'WEB' }))
    expect(screen.queryByLabelText(/Use bdremux$/)).toBeNull()
    expect((screen.getByLabelText(/Use audio$/) as HTMLInputElement).checked).toBe(false)
    await fireEvent.click(screen.getByLabelText(/Use audio$/))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(updatePriorities).toHaveBeenCalled())
    const saved = updatePriorities.mock.calls[0][0]
    expect(saved.web.criteria_order).toEqual(['language', 'health', 'source', 'codec', 'fansub', 'size', 'audio'])
    expect(saved.bd.criteria_order).toEqual(CRITERIA)
  })

  it('shows the families by name and saves their order', async () => {
    await setup()
    await fireEvent.click(screen.getByLabelText('Move WEB up'))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(updatePriorities).toHaveBeenCalled())
    expect(updatePriorities.mock.calls[0][0].families).toEqual(['web', 'bd', 'dvd_tv'])
  })

  it('the codec preset only promotes what is already in the list', async () => {
    await setup(priorities({}, { codecs: ['hevc', 'av1', 'h.264', 'xvid'] }))

    await fireEvent.click(screen.getByRole('button', { name: 'I prefer compatibility' }))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(updatePriorities).toHaveBeenCalled())
    expect(updatePriorities.mock.calls[0][0].bd.codecs).toEqual(['h.264', 'hevc', 'av1', 'xvid'])
  })
})

describe('Priorities — unsaved changes', () => {
  // Dirty is "differs from what was loaded", not "was touched".
  it('a change makes it dirty, undoing it clears it, saving clears it', async () => {
    const { get } = await import('svelte/store')
    const { hasUnsavedChanges } = await import('../../src/lib/stores/unsavedChanges.js')
    await setup()
    expect(get(hasUnsavedChanges)).toBe(false)

    await fireEvent.click(screen.getByLabelText(/Use xvid$/))
    expect(get(hasUnsavedChanges)).toBe(true)
    await fireEvent.click(screen.getByLabelText(/Use xvid$/))
    expect(get(hasUnsavedChanges)).toBe(false)

    await fireEvent.click(screen.getByLabelText(/Use xvid$/))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(get(hasUnsavedChanges)).toBe(false))
  })
})

describe('Priorities — download queues (decisions/164)', () => {
  const getQueues = vi.mocked(client.getQueues)
  const createQueue = vi.mocked(client.createQueue)
  const orderQueues = vi.mocked(client.orderQueues)
  const updateQueuePriorities = vi.mocked(client.updateQueuePriorities)

  function queue(over: Partial<client.Queue> = {}): client.Queue {
    return { id: 'default', name: 'Default', default: true, animes: [], priorities: priorities(), ...over }
  }

  const twoQueues = () => [
    queue(),
    queue({ id: 'judas', name: 'Judas first', default: false, animes: [21, 22], priorities: priorities({ ignore_list: [] }, { codecs: ['hevc', 'h.264'] }) }),
  ]

  // A queue follows the global Nyaa categories until it gets its own; the default queue only says
  // where the global ones are set (decisions/180).
  it("gives a queue its own Nyaa categories and saves them with the queue", async () => {
    const setQueueNyaaSections = vi.mocked(client.setQueueNyaaSections)
    getQueues.mockResolvedValue(twoQueues())
    await setup(priorities(), 'Judas first')
    await fireEvent.click(screen.getByRole('button', { name: 'Change the criteria of Judas first' }))
    const block = screen.getByTestId('queue-nyaa-sections')
    expect(block.textContent).toContain('Global setting: English-translated')

    await fireEvent.click(screen.getByRole('switch', { name: 'Its own Nyaa categories' }))
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Raw' }))
    expect(screen.getAllByText('Unsaved')).toHaveLength(2)
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(setQueueNyaaSections).toHaveBeenCalledWith('judas', { categories: ['english', 'raw'], trusted_only: false }))
    expect(updateQueuePriorities).not.toHaveBeenCalled()

    await fireEvent.click(screen.getByRole('button', { name: 'Change the criteria of Default' }))
    expect(screen.getByTestId('queue-nyaa-sections').textContent).toContain('Default searches the global Nyaa categories')
    expect(screen.queryByRole('switch', { name: 'Its own Nyaa categories' })).toBeNull()
  })

  // Ticked together, a change gives only the part changed to each queue (decisions/164): turning
  // "own" on keeps a queue's own set, and a category tick leaves each queue's trusted-only alone.
  it('edits the categories of the queues ticked together part by part', async () => {
    const setQueueNyaaSections = vi.mocked(client.setQueueNyaaSections)
    const queues = [
      queue(),
      queue({ id: 'a', name: 'Alpha', default: false, animes: [], priorities: priorities() }),
      queue({ id: 'b', name: 'Beta', default: false, animes: [], priorities: priorities(), nyaa_sections: { categories: ['raw'], trusted_only: true } }),
    ]
    getQueues.mockResolvedValue(queues)
    await setup(priorities(), 'Alpha')
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Edit Alpha together with the other queues ticked' }))
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Edit Beta together with the other queues ticked' }))
    expect(screen.getByText(/don't search the same categories/)).toBeTruthy()

    await fireEvent.click(screen.getByRole('switch', { name: 'Its own Nyaa categories' }))
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Non-English-translated' }))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(setQueueNyaaSections).toHaveBeenCalledTimes(2))
    expect(setQueueNyaaSections).toHaveBeenCalledWith('a', { categories: ['english', 'non-english'], trusted_only: false })
    expect(setQueueNyaaSections).toHaveBeenCalledWith('b', { categories: ['english', 'non-english'], trusted_only: true })
  })

  // A queue's own limits (decisions/197): an empty field follows the global value, shown as the
  // placeholder; a typed one is saved with the queue, and clearing it follows the global one again.
  it("gives a queue its own pack ceiling and saves it with the queue", async () => {
    const setQueueLimits = vi.mocked(client.setQueueLimits)
    getQueues.mockResolvedValue(twoQueues())
    getConfig.mockResolvedValue({ priorities: priorities(), max_batch_torrent_size_gb: 100, min_seeders: 3 } as Config)
    getPriorityDefaults.mockResolvedValue(priorities())
    render(Priorities)
    await screen.findByText('Judas first')
    await fireEvent.click(screen.getByRole('button', { name: 'Change the criteria of Judas first' }))
    const pack = screen.getByLabelText(/^Pack torrent ceiling/) as HTMLInputElement
    expect(pack.placeholder).toBe('Global: 100')
    await fireEvent.change(pack, { target: { value: '300' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(setQueueLimits).toHaveBeenCalledWith('judas', { max_batch_torrent_size_gb: 300 }))

    await fireEvent.change(pack, { target: { value: '' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(setQueueLimits).toHaveBeenLastCalledWith('judas', null))
  })

  it('makes a queue with its own categories follow the global ones again', async () => {
    const clearQueueNyaaSections = vi.mocked(client.clearQueueNyaaSections)
    const queues = twoQueues()
    queues[1].nyaa_sections = { categories: ['raw'], trusted_only: true }
    getQueues.mockResolvedValue(queues)
    await setup(priorities(), 'Judas first')
    await fireEvent.click(screen.getByRole('button', { name: 'Change the criteria of Judas first' }))
    expect(screen.getByTestId('queue-nyaa-sections').textContent).toContain('Raw · Trusted uploaders only')

    await fireEvent.click(screen.getByRole('switch', { name: 'Its own Nyaa categories' }))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(clearQueueNyaaSections).toHaveBeenCalledWith('judas'))
  })

  // The queues come first; a queue's criteria open on a click on it, and a second click closes them.
  it('lists the queues first and opens the criteria of the one clicked', async () => {
    getQueues.mockResolvedValue(twoQueues())
    await setup(priorities(), 'Judas first')
    // Twice: beside the name on a wide screen, under it on a phone (CSS picks one).
    expect(screen.getAllByText('2 anime')).toHaveLength(2)
    expect(screen.queryByText('Codec')).toBeNull()
    expect(screen.getByText(/Click a queue above to change its criteria/)).toBeTruthy()

    const open = screen.getByRole('button', { name: 'Change the criteria of Judas first' })
    await fireEvent.click(open)
    expect(open.getAttribute('aria-expanded')).toBe('true')
    expect(screen.getByRole('heading', { name: 'Criteria of Judas first' })).toBeTruthy()
    expect(screen.getByText('Codec')).toBeTruthy()

    await fireEvent.click(open)
    expect(screen.queryByText('Codec')).toBeNull()
  })

  it("edits and saves the clicked queue's ranking, with the ignore list shared", async () => {
    getQueues.mockResolvedValue(twoQueues())
    await setup(priorities(), 'Judas first')

    await fireEvent.click(screen.getByRole('button', { name: 'Change the criteria of Judas first' }))
    expect(screen.getByText(/The block list is shared by every queue/)).toBeTruthy()
    expect(screen.queryByText('[dub]')).toBeNull()

    await fireEvent.click(screen.getByLabelText(/Use av1$/))
    expect(screen.getAllByText('Unsaved')).toHaveLength(2) // beside the name, or under it on a phone
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(updateQueuePriorities).toHaveBeenCalled())
    expect(updateQueuePriorities.mock.calls[0][0]).toBe('judas')
    expect(updateQueuePriorities.mock.calls[0][1].bd.codecs).toEqual(['hevc', 'h.264', 'av1'])
    expect(updatePriorities).not.toHaveBeenCalled()
    await waitFor(() => expect(screen.queryAllByText('Unsaved')).toHaveLength(0))
  })

  // Ticking queues edits them together: a change gives that list to each queue ticked, the lists
  // left alone stay each queue's own, and a highlighted line says how many queues a change reaches.
  it('edits the queues ticked together, keeping the lists left alone', async () => {
    getQueues.mockResolvedValue([
      queue(),
      queue({ id: 'judas', name: 'Judas first', default: false, animes: [21], priorities: priorities({ resolutions: ['720p', '1080p'], ignore_list: [] }, { codecs: ['hevc', 'h.264'] }) }),
    ])
    await setup(priorities(), 'Judas first')

    await fireEvent.click(screen.getByRole('checkbox', { name: /Select all queues$/ }))
    expect(screen.getByTestId('several-queues-note').textContent).toContain('2 queues at once: Default, Judas first')
    // Default comes first, so its lists show; the codec list differs between the two.
    expect(screen.getAllByText(/Not the same in the queues ticked: Default's is shown/).length).toBeGreaterThan(0)

    await fireEvent.click(screen.getByLabelText(/Use av1$/))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(updateQueuePriorities).toHaveBeenCalledTimes(1))
    expect(updatePriorities).toHaveBeenCalledTimes(1)
    expect(updatePriorities.mock.calls[0][0].bd.codecs).toEqual(['h.264', 'hevc', 'xvid'])
    expect(updatePriorities.mock.calls[0][0].resolutions).toEqual(['1080p', '720p'])
    expect(updateQueuePriorities.mock.calls[0][0]).toBe('judas')
    expect(updateQueuePriorities.mock.calls[0][1].bd.codecs).toEqual(['h.264', 'hevc', 'xvid'])
    expect(updateQueuePriorities.mock.calls[0][1].resolutions).toEqual(['720p', '1080p'])
    expect(updateQueuePriorities.mock.calls[0][1].ignore_list).toEqual([])
  })

  // The block list is the default queue's alone: with Default ordered below another queue and both
  // ticked, it is still Default's list that shows and changes, never the other queue's unused copy.
  it("edits the default queue's block list even when another queue comes first", async () => {
    getQueues.mockResolvedValue([
      queue({ id: 'judas', name: 'Judas first', default: false, animes: [21], priorities: priorities({ ignore_list: ['judas-only'] }) }),
      queue(),
    ])
    await setup(priorities(), 'Judas first')

    await fireEvent.click(screen.getByRole('checkbox', { name: /Select all queues$/ }))
    expect(screen.queryByText('judas-only')).toBeNull()
    expect(screen.getByText('[dub]')).toBeTruthy()
    expect(screen.getByText(/The block list is one list every queue shares/)).toBeTruthy()

    await fireEvent.click(screen.getByLabelText(/Use \[dub\]$/))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(updatePriorities).toHaveBeenCalled())
    expect(updatePriorities.mock.calls[0][0].ignore_list).toEqual([])
    expect(updateQueuePriorities).not.toHaveBeenCalled()
  })

  // A preset promotes tokens in each queue's own list: a codec one queue added by hand stays.
  it("applies a preset to each ticked queue's own list", async () => {
    getQueues.mockResolvedValue([
      queue(),
      queue({ id: 'judas', name: 'Judas first', default: false, animes: [21], priorities: priorities({ ignore_list: [] }, { codecs: ['x265', 'hevc', 'h.264'] }) }),
    ])
    await setup(priorities({}, { codecs: ['hevc', 'av1', 'h.264', 'xvid'] }), 'Judas first')

    await fireEvent.click(screen.getByRole('checkbox', { name: /Select all queues$/ }))
    await fireEvent.click(screen.getByRole('button', { name: 'I prefer compatibility' }))
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(updateQueuePriorities).toHaveBeenCalled())
    expect(updatePriorities.mock.calls[0][0].bd.codecs).toEqual(['h.264', 'hevc', 'av1', 'xvid'])
    expect(updateQueuePriorities.mock.calls[0][1].bd.codecs).toEqual(['h.264', 'x265', 'hevc'])
  })

  it('ticks one queue more, and Select all clears the selection again', async () => {
    getQueues.mockResolvedValue(twoQueues())
    await setup(priorities(), 'Judas first')
    expect(screen.queryByTestId('several-queues-note')).toBeNull()

    await fireEvent.click(screen.getByRole('button', { name: 'Change the criteria of Judas first' }))
    expect(screen.queryByTestId('several-queues-note')).toBeNull()
    await fireEvent.click(screen.getByRole('checkbox', { name: /Edit Default together/ }))
    expect(screen.getByTestId('several-queues-note')).toBeTruthy()
    expect(screen.getByRole('heading', { name: 'Criteria of 2 queues' })).toBeTruthy()

    await fireEvent.click(screen.getByRole('checkbox', { name: /Select all queues$/ }))
    expect(screen.queryByText('Codec')).toBeNull()
    expect(screen.getByText(/tick several to change them together/)).toBeTruthy()
  })

  it('opens the only queue at once', async () => {
    getQueues.mockResolvedValue([queue()])
    await setup()
    expect(screen.getByText('Codec')).toBeTruthy()
    expect(screen.queryByRole('checkbox', { name: /Select all queues$/ })).toBeNull()
  })

  it('makes a queue and reorders the queues', async () => {
    getQueues.mockResolvedValue([queue()])
    createQueue.mockResolvedValue(queue({ id: 'later', name: 'Later', default: false }))
    orderQueues.mockResolvedValue(undefined)
    await setup()

    await fireEvent.input(screen.getByLabelText('New queue name'), { target: { value: 'Later' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Add queue' }))
    await waitFor(() => expect(createQueue).toHaveBeenCalledWith('Later'))

    await fireEvent.click(await screen.findByLabelText('Move Later up'))
    await waitFor(() => expect(orderQueues).toHaveBeenCalledWith(['later', 'default']))
  })

  it('shows no queue section when the queues cannot be read', async () => {
    getQueues.mockRejectedValue(new Error('down'))
    await setup()
    expect(screen.queryByTestId('queues')).toBeNull()
  })
})
