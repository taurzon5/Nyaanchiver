import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte'
import FolderPicker from '../../src/components/FolderPicker.svelte'
import * as client from '../../src/lib/api/client.js'
import type { FolderListing } from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  listFolders: vi.fn(),
  createFolder: vi.fn(),
}))

const listFolders = vi.mocked(client.listFolders)
const createFolder = vi.mocked(client.createFolder)

const tree: Record<string, FolderListing> = {
  '/': { path: '/', parent: '', writable: false, folders: [{ name: 'mnt', path: '/mnt' }] },
  '/mnt': { path: '/mnt', parent: '/', writable: true, folders: [{ name: 'anime', path: '/mnt/anime' }] },
  '/mnt/anime': { path: '/mnt/anime', parent: '/mnt', writable: true, folders: [] },
}

beforeEach(() => {
  vi.clearAllMocks()
  listFolders.mockImplementation(async (p: string) => {
    const l = tree[p || '/']
    if (!l) throw new Error(`no such folder: ${p}`)
    return l
  })
})

describe('FolderPicker', () => {
  // A field holding a folder that doesn't exist yet opens at its nearest existing parent; clicking
  // a folder goes in, and "Use this folder" hands its path back.
  it('opens at the nearest existing folder, navigates and selects', async () => {
    const picked = vi.fn()
    render(FolderPicker, {
      props: { open: true, start: '/mnt/anime/new-season' },
      events: { select: (e: CustomEvent<string>) => picked(e.detail) },
    })

    await waitFor(() => expect(screen.getByText('/mnt/anime')).toBeInTheDocument())
    await fireEvent.click(screen.getByRole('button', { name: /up one folder/i }))
    await waitFor(() => expect(screen.getByText('/mnt')).toBeInTheDocument())
    await fireEvent.click(screen.getByRole('button', { name: 'anime' }))
    await waitFor(() => expect(screen.getByText('/mnt/anime')).toBeInTheDocument())
    await fireEvent.click(screen.getByRole('button', { name: /use this folder/i }))
    expect(picked).toHaveBeenCalledWith('/mnt/anime')
  })

  // The incomplete and download folders must already exist (decisions/141, decisions/154).
  it('offers no New folder unless asked to', async () => {
    render(FolderPicker, { props: { open: true, start: '/mnt/anime' } })
    await waitFor(() => expect(screen.getByText('/mnt/anime')).toBeInTheDocument())
    expect(screen.queryByRole('textbox', { name: /new folder name/i })).toBeNull()
  })

  it("warns when the app can't write to the folder", async () => {
    render(FolderPicker, { props: { open: true, start: '/' } })
    await waitFor(() => expect(screen.getByText(/can't write to this folder/i)).toBeInTheDocument())
  })

  it('creates a folder in the current one and opens it', async () => {
    tree['/mnt/anime/winter'] = { path: '/mnt/anime/winter', parent: '/mnt/anime', writable: true, folders: [] }
    createFolder.mockResolvedValue({ name: 'winter', path: '/mnt/anime/winter' })
    render(FolderPicker, { props: { open: true, start: '/mnt/anime', allowCreate: true } })
    await waitFor(() => expect(screen.getByText('/mnt/anime')).toBeInTheDocument())
    await fireEvent.input(screen.getByRole('textbox', { name: /new folder name/i }), { target: { value: 'winter' } })
    await fireEvent.click(screen.getByRole('button', { name: /create/i }))
    await waitFor(() => expect(createFolder).toHaveBeenCalledWith('/mnt/anime/winter'))
    await waitFor(() => expect(screen.getByText('/mnt/anime/winter')).toBeInTheDocument())
  })
})
