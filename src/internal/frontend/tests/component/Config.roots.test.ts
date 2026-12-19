import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/svelte'
import { tick } from 'svelte'
import Config from '../../src/routes/Config.svelte'
import { section } from '../../src/lib/stores/section.js'
import { get } from 'svelte/store'
import { hasUnsavedChanges } from '../../src/lib/stores/unsavedChanges.js'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  triggerCheck: vi.fn(),
}))

const flush = async () => {
  for (let i = 0; i < 5; i++) {
    await tick()
    await Promise.resolve()
  }
}

const saved = {
  anilist_usernames: [],
  completed_anime_path: '/mnt/anime',
  check_interval: 10,
  max_episodes_per_anime: 12,
  max_batch_torrent_size_gb: 100,
  max_episode_torrent_size_gb: 5,
  min_seeders: 3,
  max_search_pages: 5,
  nyaa_request_delay_seconds: 0,
  episode_retry_limit: 5,
  max_concurrent_downloads: 3,
  watched_episodes_to_keep: 2,
  min_free_disk_gb: 10,
  incomplete_min_free_disk_gb: 10,
 
  incomplete_files: 'part',
  incomplete_path: '',
  download_roots: [],
  notifications: { webhooks: [], batch_window_seconds: 60 },
}

afterEach(() => section.set('anime'))

describe('Config — download folders (decisions/154)', () => {
  beforeEach(() => {
    vi.mocked(client.getConfig).mockResolvedValue(structuredClone(saved) as never)
    vi.mocked(client.updateConfig).mockReset().mockResolvedValue({ message: 'ok' } as never)
  })

  it('lists the library with the first folder added, and saves the folders in order', async () => {
    render(Config)
    await flush()
    expect(screen.getByTestId('download-roots')).not.toBeNull()
    await fireEvent.click(screen.getByRole('button', { name: 'Add Folder' }))
    await flush()
    expect(screen.getAllByTestId('download-root')).toHaveLength(2)
    expect((document.getElementById('download_root_path_0') as HTMLInputElement).value).toBe('/mnt/anime')
    await fireEvent.input(document.getElementById('download_root_name_1') as HTMLInputElement, { target: { value: 'hdd' } })
    await fireEvent.input(document.getElementById('download_root_path_1') as HTMLInputElement, { target: { value: '/mnt/hdd/anime' } })
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    expect(client.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      download_roots: [{ name: 'library', path: '/mnt/anime' }, { name: 'hdd', path: '/mnt/hdd/anime' }],
    }))
  })

  it('refuses a folder with no name, or two with the same name', async () => {
    for (const roots of [[{ name: '', path: '/mnt/a' }], [{ name: 'x', path: '/mnt/a' }, { name: 'x', path: '/mnt/b' }]]) {
      vi.mocked(client.updateConfig).mockClear()
      vi.mocked(client.getConfig).mockResolvedValue({ ...structuredClone(saved), download_roots: roots } as never)
      const { unmount } = render(Config)
      await flush()
      await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
      await flush()
      expect(client.updateConfig).not.toHaveBeenCalled()
      unmount()
    }
  })

  it("moves a folder up to the highest priority, and saves each folder's keep-free limit", async () => {
    vi.mocked(client.getConfig).mockResolvedValue({ ...structuredClone(saved), download_roots: [{ name: 'ssd', path: '/mnt/ssd' }, { name: 'hdd', path: '/mnt/hdd' }] } as never)
    render(Config)
    await flush()
    await fireEvent.click(screen.getAllByRole('button', { name: 'Move up' })[1])
    await flush()
    expect((document.getElementById('download_root_name_0') as HTMLInputElement).value).toBe('hdd')
    expect(screen.getAllByRole('button', { name: 'Move up' })[0].hasAttribute('disabled')).toBe(true)
    const keep = document.getElementById('download_root_min_free_0') as HTMLInputElement
    // Empty shows the global Min Free Disk Space it falls back to.
    expect(keep.placeholder).toBe('10')
    await fireEvent.input(keep, { target: { value: '200' } })
    await flush()
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    expect(client.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      download_roots: [{ name: 'hdd', path: '/mnt/hdd', min_free_gb: 200 }, { name: 'ssd', path: '/mnt/ssd' }],
    }))
  })
})

describe('Config — the library among the download folders', () => {
  beforeEach(() => {
    vi.mocked(client.updateConfig).mockReset().mockResolvedValue({ message: 'ok' } as never)
  })

  it('carries the library path on its row: no second field, and editing the row moves the library', async () => {
    vi.mocked(client.getConfig).mockResolvedValue({ ...structuredClone(saved), download_roots: [
      { name: 'ssd', path: '/mnt/ssd/anime' }, { name: 'library', path: '/mnt/anime/' },
    ] } as never)
    render(Config)
    await flush()
    // The row's trailing slash is taken before the snapshot: nothing reads as edited (decisions/129).
    expect(get(hasUnsavedChanges)).toBe(false)
    expect(document.getElementById('completed_anime_path')).toBeNull()
    expect(screen.getByTestId('library-is-folder').textContent).toContain('library (/mnt/anime/)')
    expect(screen.getAllByTestId('download-root-library')).toHaveLength(1)

    await fireEvent.input(document.getElementById('download_root_path_1') as HTMLInputElement, { target: { value: '/mnt/big/anime' } })
    await flush()
    expect(document.getElementById('completed_anime_path')).toBeNull()
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    expect(client.updateConfig).toHaveBeenCalledWith(expect.objectContaining({ completed_anime_path: '/mnt/big/anime' }))
  })

  it('follows the library row when the folders are reordered', async () => {
    vi.mocked(client.getConfig).mockResolvedValue({ ...structuredClone(saved), download_roots: [
      { name: 'ssd', path: '/mnt/ssd/anime' }, { name: 'library', path: '/mnt/anime' },
    ] } as never)
    render(Config)
    await flush()
    await fireEvent.click(screen.getAllByRole('button', { name: /move up|subir/i })[1])
    await flush()
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    expect(client.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      completed_anime_path: '/mnt/anime',
      download_roots: [{ name: 'library', path: '/mnt/anime' }, { name: 'ssd', path: '/mnt/ssd/anime' }],
    }))
  })

  it('shows the field again, said truthfully, when the library is not one of the folders', async () => {
    vi.mocked(client.getConfig).mockResolvedValue({ ...structuredClone(saved), download_roots: [{ name: 'ssd', path: '/mnt/ssd/anime' }] } as never)
    render(Config)
    await flush()
    expect(document.getElementById('completed_anime_path')).not.toBeNull()
    expect(document.body.textContent).toMatch(/Not one of your download folders/)
  })
  it('adds a books folder in Books, apart from the anime folders, with its kinds and layout (decisions/228, decisions/295)', async () => {
    vi.mocked(client.getConfig).mockResolvedValue(structuredClone({
      ...saved,
      download_roots: [{ name: 'ssd', path: '/mnt/ssd' }, { name: 'old', path: '/mnt/old' }],
    }) as never)
    render(Config)
    await flush()
    expect(screen.queryByTestId('download_root_kind_1')).toBeNull()
    section.set('books')
    await flush()
    await fireEvent.click(screen.getByRole('button', { name: 'Add books folder' }))
    await flush()
    await fireEvent.input(document.getElementById('book_root_name_2') as HTMLInputElement, { target: { value: 'novels' } })
    await fireEvent.input(document.getElementById('book_root_path_2') as HTMLInputElement, { target: { value: '/mnt/novels' } })
    await fireEvent.change(document.getElementById('book_root_kinds_2') as HTMLSelectElement, { target: { value: 'light_novel' } })
    await fireEvent.change(document.getElementById('book_root_layout_2') as HTMLSelectElement, { target: { value: 'flat' } })
    await flush()
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    expect(client.updateConfig).toHaveBeenCalledWith(expect.objectContaining({
      download_roots: [
        { name: 'ssd', path: '/mnt/ssd' },
        { name: 'old', path: '/mnt/old' },
        { name: 'novels', path: '/mnt/novels', kind: 'books', book_kinds: ['light_novel'], layout: 'flat' },
      ],
    }))
    // Flat is for one kind: back to both kinds, the folder goes back to the kind subfolders, and
    // flat can't be picked.
    await fireEvent.change(document.getElementById('book_root_kinds_2') as HTMLSelectElement, { target: { value: 'both' } })
    await flush()
    const layout = document.getElementById('book_root_layout_2') as HTMLSelectElement
    expect(layout.value).toBe('')
    expect((layout.querySelector('option[value="flat"]') as HTMLOptionElement).disabled).toBe(true)
  })
  it('refuses a books folder with no folder in Books, not in Library (decisions/295)', async () => {
    vi.mocked(client.getConfig).mockResolvedValue(structuredClone({
      ...saved,
      download_roots: [{ name: 'ssd', path: '/mnt/ssd' }],
    }) as never)
    section.set('books')
    render(Config)
    await flush()
    await fireEvent.click(screen.getByRole('button', { name: 'Add books folder' }))
    await flush()
    await fireEvent.input(document.getElementById('book_root_name_1') as HTMLInputElement, { target: { value: 'novels' } })
    await flush()
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    expect(client.updateConfig).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: /^Books/ }).getAttribute('aria-current')).toBe('true')
    expect(screen.getByRole('button', { name: /^Books/ }).textContent).toMatch(/required setting still missing/)
    expect(screen.queryByRole('button', { name: /^Library/ })).toBeNull()
  })
  it('keeps the library as anime\'s folder while only books folders are listed, and lists the books folder in Books only (decisions/228)', async () => {
    vi.mocked(client.getConfig).mockResolvedValue(structuredClone({
      ...saved,
      download_roots: [{ name: 'manga', path: '/mnt/books', kind: 'books' }],
    }) as never)
    render(Config)
    await flush()
    expect(document.body.textContent).not.toMatch(/Not one of your download folders/)
    expect(screen.queryAllByTestId('download-root')).toHaveLength(0)
    await fireEvent.click(screen.getByRole('button', { name: 'Add Folder' }))
    await flush()
    // The first anime folder brings the library row with it, as on an empty list.
    expect(screen.getAllByTestId('download-root')).toHaveLength(2)
    expect((document.getElementById('download_root_path_1') as HTMLInputElement).value).toBe('/mnt/anime')
  })
  it('marks the library row added after a books folder, never the books folder (decisions/228)', async () => {
    vi.mocked(client.getConfig).mockResolvedValue(structuredClone({
      ...saved,
      download_roots: [{ name: 'manga', path: '/mnt/books', kind: 'books' }],
    }) as never)
    render(Config)
    await flush()
    await fireEvent.click(screen.getByRole('button', { name: 'Add Folder' }))
    await flush()
    const rows = screen.getAllByTestId('download-root')
    expect(rows[0].querySelector('[data-testid="download-root-library"]')).not.toBeNull()
    expect(rows[1].querySelector('[data-testid="download-root-library"]')).toBeNull()
    await fireEvent.input(document.getElementById('download_root_name_2') as HTMLInputElement, { target: { value: 'hdd' } })
    await fireEvent.input(document.getElementById('download_root_path_2') as HTMLInputElement, { target: { value: '/mnt/hdd/anime' } })
    await fireEvent.submit(document.querySelector('form') as HTMLFormElement)
    await flush()
    expect(client.updateConfig).toHaveBeenCalledWith(expect.objectContaining({ completed_anime_path: '/mnt/anime' }))
  })
})
