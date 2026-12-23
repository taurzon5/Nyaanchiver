import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import { get } from 'svelte/store'
import * as router from 'svelte-spa-router'
import Books from '../../src/routes/Books.svelte'
import AddBook from '../../src/routes/AddBook.svelte'
import BookDetail from '../../src/routes/BookDetail.svelte'
import BookReleases from '../../src/routes/BookReleases.svelte'
import BooksDaily from '../../src/routes/BooksDaily.svelte'
import SectionSwitcher from '../../src/components/shell/SectionSwitcher.svelte'
import { section } from '../../src/lib/stores/section.js'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getBooks: vi.fn(),
  getBook: vi.fn(),
  getConfig: vi.fn(),
  searchBooks: vi.fn(),
  followBook: vi.fn(),
  followBookByName: vi.fn(),
  unfollowBook: vi.fn(),
  getBookNow: vi.fn(),
  setBookSettings: vi.fn(),
  getBookCandidates: vi.fn(),
  getBookCandidateFiles: vi.fn(),
  downloadBook: vi.fn(),
  getBookDaily: vi.fn(),
}))

vi.mock('svelte-spa-router', async () => {
  const actual = await vi.importActual<typeof router>('svelte-spa-router')
  return { ...actual, push: vi.fn().mockResolvedValue(undefined) }
})

const push = vi.mocked(router.push)

const title = (over: Partial<client.BookTitle> = {}): client.BookTitle => ({
  media_id: 30013,
  name: 'One Piece',
  kind: 'manga',
  added_at: '2026-12-01T10:00:00Z',
  auto_downloads: true,
  queued: false,
  media: { id: 30013, status: 'RELEASING', format: 'MANGA', title: { english: 'One Piece' }, synonyms: [] } as unknown as client.BookMedia,
  ...over,
})

const novel = title({
  media_id: 85470,
  name: 'Mushoku Tensei',
  kind: 'light_novel',
  media: { id: 85470, status: 'FINISHED', format: 'NOVEL', title: { romaji: 'Mushoku Tensei' }, synonyms: [] } as unknown as client.BookMedia,
})

beforeEach(() => {
  vi.clearAllMocks()
  section.set('anime')
})

describe('Books list (the books spec, section 10)', () => {
  it('lists the followed titles, filters them by kind, and links the daily scan', async () => {
    vi.mocked(client.getBooks).mockResolvedValue({ enabled: true, titles: [title(), novel] })
    render(Books)
    const list = await screen.findByTestId('books-list')
    expect(within(list).getByText('One Piece')).toBeTruthy()
    expect(within(list).getByText('Mushoku Tensei')).toBeTruthy()
    await fireEvent.click(screen.getByRole('button', { name: 'Light novel' }))
    expect(within(screen.getByTestId('books-list')).queryByText('One Piece')).toBeNull()
    expect(screen.getByRole('link', { name: 'Daily scan' }).getAttribute('href')).toBe('#/books/daily')
    expect(screen.queryByTestId('books-off')).toBeNull()
  })

  it('says books are off and links their settings', async () => {
    vi.mocked(client.getBooks).mockResolvedValue({ enabled: false, titles: [] })
    render(Books)
    const off = await screen.findByTestId('books-off')
    expect(within(off).getByRole('link').getAttribute('href')).toBe('#/config?group=books')
    expect(screen.getByTestId('books-empty')).toBeTruthy()
  })
})

describe('Add book', () => {
  it('searches and follows a title, then opens its page', async () => {
    const result = { ...novel.media!, kind: 'light_novel', followed: false } as unknown as client.BookSearchResult
    vi.mocked(client.searchBooks).mockResolvedValue([result])
    vi.mocked(client.followBook).mockResolvedValue(novel)
    render(AddBook)
    await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'mushoku' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Search' }))
    await screen.findByTestId('add-book-results')
    expect(client.searchBooks).toHaveBeenCalledWith('mushoku', expect.anything())
    await fireEvent.click(screen.getByRole('button', { name: 'Follow' }))
    await waitFor(() => expect(client.followBook).toHaveBeenCalledWith(85470))
    await waitFor(() => expect(push).toHaveBeenCalledWith('/books/85470'))
  })

  it('follows by the name searched, as the kind chosen, and opens a followed one by its own id', async () => {
    const followed = { ...novel.media!, id: 1000000062, kind: 'manga', source: 'kitsu', followed: true, followed_id: 2000000005 } as unknown as client.BookSearchResult
    vi.mocked(client.searchBooks).mockResolvedValue([followed])
    vi.mocked(client.followBookByName).mockResolvedValue(title({ media_id: 2000000009, name: 'My Series', kind: 'light_novel' }))
    render(AddBook)
    expect(screen.queryByTestId('add-book-by-name')).toBeNull()
    await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'My Series' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Search' }))
    const byName = await screen.findByTestId('add-book-by-name')
    expect(byName.textContent).toContain('My Series')
    const results = screen.getByTestId('add-book-results')
    expect(results.textContent).toContain('Kitsu')
    expect(within(results).getByRole('link', { name: /Open/ }).getAttribute('href')).toBe('#/books/2000000005')
    // Typed in since: the search's name is still the one followed.
    await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'Something else' } })
    await fireEvent.click(within(byName).getByRole('button', { name: 'Follow as light novel' }))
    await waitFor(() => expect(client.followBookByName).toHaveBeenCalledWith('My Series', 'light_novel'))
    await waitFor(() => expect(push).toHaveBeenCalledWith('/books/2000000009'))
  })
})

describe('Book title page', () => {
  it('shows owned volumes, runs Get now and saves auto-download', async () => {
    vi.mocked(client.getBook).mockResolvedValue(title({ owned_volumes: ['1-3'], missing: [4, 5] }))
    vi.mocked(client.getConfig).mockResolvedValue({ download_roots: [{ name: 'books', path: '/b', kind: 'books' }] } as client.Config)
    vi.mocked(client.getBookNow).mockResolvedValue({ added: ['One Piece v04-05'], missing: [] })
    vi.mocked(client.setBookSettings).mockResolvedValue(title({ auto_download: false, auto_downloads: false }))
    render(BookDetail, { props: { params: { id: '30013' } } })
    const volumes = await screen.findByTestId('book-volumes')
    expect(volumes.textContent).toContain('1-3')
    await fireEvent.click(screen.getByRole('button', { name: 'Get now' }))
    await waitFor(() => expect(client.getBookNow).toHaveBeenCalledWith(30013))
    const settings = screen.getByTestId('book-settings')
    await fireEvent.change(within(settings).getAllByRole('combobox')[0], { target: { value: 'off' } })
    await waitFor(() => expect(client.setBookSettings).toHaveBeenCalledWith(30013, { auto_download: 'off' }))
    expect(screen.getByRole('link', { name: 'Find releases' }).getAttribute('href')).toBe('#/books/30013/releases')
  })
  it('offers only the books folders that take the title\'s kind (decisions/295)', async () => {
    vi.mocked(client.getBook).mockResolvedValue(title({}))
    vi.mocked(client.getConfig).mockResolvedValue({
      download_roots: [
        { name: 'anime', path: '/a' },
        { name: 'all', path: '/b', kind: 'books' },
        { name: 'manga', path: '/m', kind: 'books', book_kinds: ['manga'] },
        { name: 'novels', path: '/n', kind: 'books', book_kinds: ['light_novel'] },
      ],
    } as client.Config)
    render(BookDetail, { props: { params: { id: '30013' } } })
    const settings = await screen.findByTestId('book-settings')
    await waitFor(() => expect(within(settings).getAllByRole('combobox')[1].querySelectorAll('option').length).toBe(3))
    const names = [...within(settings).getAllByRole('combobox')[1].querySelectorAll('option')].map((o) => o.getAttribute('value'))
    expect(names).toEqual(['', 'all', 'manga'])
  })
})

describe('Book releases page', () => {
  it('reads a release\'s files and downloads the ticked ones, skipping the unticked', async () => {
    vi.mocked(client.getBook).mockResolvedValue(title())
    vi.mocked(client.getBookCandidates).mockResolvedValue([
      { id: 1, nyaa_id: 777, name: 'One Piece v01-02 (Digital)', magnet: 'magnet:?xt=urn:btih:aa', size: 300 << 20, seeders: '12', date: '2026-12-01T10:00:00Z', release: { title: 'One Piece', volumes: ['1-2'], source: 'digital' } },
    ])
    vi.mocked(client.getBookCandidateFiles).mockResolvedValue({
      nyaa_id: 777,
      kind: 'manga',
      files: [
        { name: 'One Piece v01.cbz', size_bytes: 150 << 20, kind: 'manga', format: 'cbz', volumes: ['1'], ticked: true },
        { name: 'One Piece v02.cbz', size_bytes: 150 << 20, kind: 'manga', format: 'cbz', volumes: ['2'], ticked: true },
      ],
    })
    vi.mocked(client.downloadBook).mockResolvedValue({} as never)
    render(BookReleases, { props: { params: { id: '30013' } } })
    const list = await screen.findByTestId('book-releases')
    await fireEvent.click(within(list).getByRole('button', { name: /One Piece v01-02/ }))
    const files = await screen.findByTestId('book-release-files')
    await waitFor(() => expect(within(files).getAllByRole('checkbox').length).toBe(2))
    await fireEvent.click(within(files).getAllByRole('checkbox')[1])
    // The Download sits in the pinned header, not under the file list (decisions/235).
    expect(within(files).queryByRole('button', { name: /Download/ })).toBeNull()
    await fireEvent.click(screen.getByRole('button', { name: /Download 1 file/ }))
    await waitFor(() => expect(client.downloadBook).toHaveBeenCalled())
    const [id, body] = vi.mocked(client.downloadBook).mock.calls[0]
    expect(id).toBe(30013)
    expect(body).toMatchObject({ nyaa_id: 777, skip_files: ['One Piece v02.cbz'] })
  })
})

describe('Daily scan page (decisions/291)', () => {
  it('shows each release with its verdict, title and reason', async () => {
    vi.mocked(client.getBookDaily).mockResolvedValue({
      enabled: true,
      last: {
        at: '2026-12-19T06:00:00Z',
        sweep_read_at: '2026-12-19T05:59:00Z',
        releases: [
          { nyaa_id: 1, name: 'Harem Camp v01 (2026) (Digital) (Ushi)', size_bytes: 138 << 20, verdict: 'taken', kind: 'manga', media_id: 500, title: 'Harem Camp', followed_id: 500 },
          { nyaa_id: 2, name: 'Unknown Title v01-03 (Digital)', size_bytes: 450 << 20, verdict: 'taken', kind: 'manga', title: 'Unknown Title' },
          { nyaa_id: 3, name: '(Partial) Weekly K Manga Chapter Updates', size_bytes: 800 << 20, verdict: 'skipped', reason: 'a bundle of several titles' },
        ],
      },
    })
    render(BooksDaily)
    const list = await screen.findByTestId('books-daily-list')
    expect(within(list).getAllByText('Taken').length).toBe(2)
    expect(within(list).getByText('Skipped')).toBeTruthy()
    expect(within(list).getByRole('link', { name: 'Harem Camp' }).getAttribute('href')).toBe('#/books/500')
    expect(within(list).getByText(/Filed as Unknown Title/)).toBeTruthy()
    expect(within(list).getByText('a bundle of several titles')).toBeTruthy()
    expect(screen.queryByTestId('books-daily-off')).toBeNull()

    // The scan follows nothing: the one title not followed has the button, by its name.
    vi.mocked(client.followBookByName).mockResolvedValue(title({ media_id: 1000000062, name: 'Unknown Title' }))
    expect(within(list).getAllByRole('button').length).toBe(1)
    await fireEvent.click(within(list).getByRole('button', { name: 'Follow Unknown Title' }))
    await waitFor(() => expect(client.followBookByName).toHaveBeenCalledWith('Unknown Title', 'manga'))
    expect((await within(list).findByRole('link', { name: 'Unknown Title' })).getAttribute('href')).toBe('#/books/1000000062')
  })

  it('follows by name a title that had an id of the app’s own, unfollowed since', async () => {
    vi.mocked(client.getBookDaily).mockResolvedValue({
      enabled: true,
      last: {
        at: '2026-12-19T06:00:00Z',
        sweep_read_at: '2026-12-19T05:59:00Z',
        releases: [{ nyaa_id: 1, name: 'My Series v01', size_bytes: 1, verdict: 'skipped', kind: 'manga', media_id: 2000000005, title: 'My Series' }],
      },
    })
    vi.mocked(client.followBookByName).mockResolvedValue(title({ media_id: 2000000005, name: 'My Series' }))
    render(BooksDaily)
    const list = await screen.findByTestId('books-daily-list')
    expect(within(list).getByText(/Filed as My Series/)).toBeTruthy()
    await fireEvent.click(within(list).getByRole('button', { name: 'Follow My Series' }))
    await waitFor(() => expect(client.followBookByName).toHaveBeenCalledWith('My Series', 'manga'))
    expect(client.followBook).not.toHaveBeenCalled()
  })

  it('says the scan is off, and when none ran yet', async () => {
    vi.mocked(client.getBookDaily).mockResolvedValue({ enabled: false, last: null })
    render(BooksDaily)
    expect(await screen.findByTestId('books-daily-off')).toBeTruthy()
    expect(screen.getByTestId('books-daily-none')).toBeTruthy()
  })
})

describe('Section switcher (the books spec, section 1)', () => {
  it('opens the Books home from an anime page, and keeps a shared page', async () => {
    const { rerender } = render(SectionSwitcher, { props: { currentPath: '/status' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Books' }))
    expect(get(section)).toBe('books')
    expect(push).toHaveBeenCalledWith('/books')
    expect(screen.getByRole('button', { name: 'Books' }).getAttribute('aria-pressed')).toBe('true')

    push.mockClear()
    await rerender({ currentPath: '/downloads' })
    await fireEvent.click(screen.getByRole('button', { name: 'Anime' }))
    expect(get(section)).toBe('anime')
    expect(push).not.toHaveBeenCalled()
  })
})
