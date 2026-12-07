import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import Browser from '../../src/routes/Browser.svelte'
import * as client from '../../src/lib/api/client.js'
import { ensureWsConnected } from '../../src/lib/websocket/shared.js'
import type { BrowserStatus, GatheredRelease } from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getBrowserStatus: vi.fn(),
  getGathered: vi.fn(),
  startBrowser: vi.fn(),
  stopBrowser: vi.fn(),
  updateGatheredRelease: vi.fn(),
  searchAniList: vi.fn(),
}))

// The page subscribes to the browser's pushes; the test fires them by hand.
const listeners = new Map<string, (data: unknown) => void>()
vi.mock('../../src/lib/websocket/shared.js', () => ({
  ensureWsConnected: vi.fn(),
  onWsMessage: vi.fn((type: string, l: (data: unknown) => void) => {
    listeners.set(type, l)
    return () => listeners.delete(type)
  }),
}))

function status(over: Partial<BrowserStatus> = {}): BrowserStatus {
  return {
    supported: true, installed: true, missing: [], firefox_esr: true, running: false, starting: false,
    viewers: 0, sandboxed: false, access: 'random', lan: false, idle_stop_minutes: 15, quality: 'high', ...over,
  }
}

const rel: GatheredRelease = {
  id: 'nyaa-1', name: '[Erai-raws] Frieren - 02', magnet: 'magnet:?xt=urn:btih:aa', nyaa_id: 1,
  page_url: 'https://nyaa.si/', first_seen: '', last_seen: '', starred: false,
}

beforeEach(() => {
  vi.clearAllMocks()
  listeners.clear()
  vi.mocked(client.getGathered).mockResolvedValue({ releases: [rel], pages: [], total_releases: 1, total_pages: 0 })
  vi.mocked(client.searchAniList).mockResolvedValue([])
})

describe('Browser page (the in-app browser spec)', () => {
  // The status follows the pushes: opening the page retries a connection that kept failing
  // (decisions/258).
  it('revives the WebSocket when it opens', async () => {
    vi.mocked(client.getBrowserStatus).mockResolvedValue(status())
    render(Browser)
    expect(ensureWsConnected).toHaveBeenCalled()
  })

  it('says what to install when KasmVNC is missing, and not the optional window manager', async () => {
    vi.mocked(client.getBrowserStatus).mockResolvedValue(status({ installed: false, missing: ['kasmvnc', 'window_manager'] }))
    render(Browser)
    const box = await screen.findByTestId('browser-not-installed')
    expect(box.textContent).toMatch(/KasmVNC/)
    expect(box.textContent).not.toMatch(/matchbox/)
    expect(box.textContent).toMatch(/--with-browser/)
  })

  it('starts the browser and frames it with the gathered panel beside it', async () => {
    vi.mocked(client.getBrowserStatus).mockResolvedValue(status())
    vi.mocked(client.startBrowser).mockResolvedValue(status({ running: true, gpu: '/dev/dri/renderD128', ublock: '1.77.4', sandbox_note: 'refused' }))
    render(Browser)
    await fireEvent.click(await screen.findByRole('button', { name: 'Start the browser' }))
    expect(client.startBrowser).toHaveBeenCalledWith(1)
    const frame = await screen.findByTestId('browser-frame')
    expect(frame.getAttribute('src')).toMatch(/^\/browser\/vnc\/index\.html\?path=browser%2Fvnc%2Fwebsockify/)
    expect(screen.getByText('uBlock Origin 1.77.4')).toBeTruthy()
    expect(screen.getByText('No sandbox')).toBeTruthy()
    await screen.findByText('[Erai-raws] Frieren - 02')
  })

  it('shows the last error and follows a stop pushed over the WebSocket', async () => {
    vi.mocked(client.getBrowserStatus).mockResolvedValue(status({ running: true }))
    render(Browser)
    await screen.findByTestId('browser-frame')
    listeners.get('browser_status')?.(status({ running: false, last_error: 'KasmVNC stopped on its own' }))
    await screen.findByText(/KasmVNC stopped on its own/)
    expect(screen.queryByTestId('browser-frame')).toBeNull()
  })

  it('offers to send a magnet clicked in the browser', async () => {
    vi.mocked(client.getBrowserStatus).mockResolvedValue(status({ running: true }))
    render(Browser)
    await screen.findByTestId('browser-frame')
    listeners.get('browser_gathered')?.({ page_url: 'https://nyaa.si/', page_title: 'Nyaa', new_releases: 1, releases: 1, clicked: rel })
    const banner = await screen.findByTestId('browser-clicked')
    expect(banner.textContent).toMatch(/Frieren - 02/)
    await fireEvent.click(screen.getByRole('button', { name: 'Send to anime…' }))
    await screen.findByRole('dialog')
    await waitFor(() => expect(client.searchAniList).toHaveBeenCalledWith('Frieren', false, expect.anything()))
  })

  it('asks a running browser at another scale to draw at this screen\'s', async () => {
    Object.defineProperty(window, 'devicePixelRatio', { value: 2, configurable: true })
    try {
      vi.mocked(client.getBrowserStatus).mockResolvedValue(status({ running: true, scale: 1 }))
      vi.mocked(client.startBrowser).mockResolvedValue(status({ running: true, scale: 2 }))
      render(Browser)
      await waitFor(() => expect(client.startBrowser).toHaveBeenCalledWith(2, { silent: true }))
      const frame = await screen.findByTestId('browser-frame')
      expect(frame.getAttribute('src')).toContain('enable_hidpi=1')
    } finally {
      Object.defineProperty(window, 'devicePixelRatio', { value: 1, configurable: true })
    }
  })
})
