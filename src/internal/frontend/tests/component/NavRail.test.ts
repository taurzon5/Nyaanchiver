import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, waitFor } from '@testing-library/svelte'
import NavRail from '../../src/components/shell/NavRail.svelte'
import MoreMenu from '../../src/components/shell/MoreMenu.svelte'
import { toast } from '../../src/lib/stores/toast.js'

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
