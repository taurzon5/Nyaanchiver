import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/svelte'
import NavRail from '../../src/components/shell/NavRail.svelte'
import MoreMenu from '../../src/components/shell/MoreMenu.svelte'
import { appVersion } from '../../src/lib/stores/appVersion.js'
import { toast } from '../../src/lib/stores/toast.js'

const statusCalls = (fetchMock: ReturnType<typeof vi.fn>) =>
  fetchMock.mock.calls.filter(([url]) => String(url).includes('/status')).length

const statusAnswer = () => ({
  ok: true,
  status: 200,
  headers: new Headers(),
  json: async () => ({ success: true, data: { version: '1.2.3', latest_version: '1.3.0' } }),
})

beforeEach(() => {
  // The version is shared for the tab's life: each test starts before the first read.
  appVersion.set({ version: '', latest: '' })
})

// The shell reads the version from /status. With the daemon down the banner already says so, and
// the rail's own fetch added an error toast on top of it.
describe('shell version fetch with the daemon down', () => {
  const fetchDown = vi.fn()
  let errorToast: ReturnType<typeof vi.spyOn>

  beforeEach(() => {
    fetchDown.mockReset()
    fetchDown.mockRejectedValue(new TypeError('NetworkError when attempting to fetch resource.'))
    vi.stubGlobal('fetch', fetchDown)
    vi.spyOn(console, 'error').mockImplementation(() => {})
    errorToast = vi.spyOn(toast, 'error')
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('the rail shows no toast', async () => {
    render(NavRail, { props: { currentPath: '/' } })
    await waitFor(() => expect(fetchDown).toHaveBeenCalledWith(expect.stringContaining('/status'), expect.anything()))
    await Promise.resolve()
    expect(errorToast).not.toHaveBeenCalled()
  })

  it('the mobile More menu shows no toast', async () => {
    render(MoreMenu, { props: { open: true, showFooterControls: true, currentPath: '' } })
    await waitFor(() => expect(fetchDown).toHaveBeenCalledWith(expect.stringContaining('/status'), expect.anything()))
    await Promise.resolve()
    expect(errorToast).not.toHaveBeenCalled()
  })
})

// NavRail and the mobile More menu show the same version and badge: one read of /status for both.
describe('shell version shared by the rail and the More menu', () => {
  const fetchMock = vi.fn()

  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
    vi.spyOn(console, 'error').mockImplementation(() => {})
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  // /status answers with the version, after failing the first `failures` reads; the rail's other
  // reads (torrents, reviews) get an empty answer.
  function daemon(failures = 0) {
    fetchMock.mockImplementation(async (url: string) => {
      if (!url.includes('/status')) return { ok: true, status: 200, headers: new Headers(), json: async () => ({ success: true, data: [] }) }
      if (failures-- > 0) throw new TypeError('NetworkError when attempting to fetch resource.')
      return statusAnswer()
    })
  }

  it('reads /status once for both', async () => {
    daemon()
    render(NavRail, { props: { currentPath: '/' } })
    render(MoreMenu, { props: { open: true, showFooterControls: true, currentPath: '' } })
    await waitFor(() => expect(screen.getAllByText('v1.2.3')).toHaveLength(2))
    expect(screen.getAllByRole('button', { name: /v1\.3\.0 available/ })).toHaveLength(2)
    expect(statusCalls(fetchMock)).toBe(1)
  })

  it('reads again after a failed read', async () => {
    daemon(1)
    render(NavRail, { props: { currentPath: '/' } })
    await waitFor(() => expect(statusCalls(fetchMock)).toBe(1))
    await Promise.resolve()
    expect(screen.queryByText('v1.2.3')).toBeNull()

    render(MoreMenu, { props: { open: true, showFooterControls: true, currentPath: '' } })
    await waitFor(() => expect(screen.getAllByText('v1.2.3')).toHaveLength(2))
    expect(statusCalls(fetchMock)).toBe(2)
  })
})
