import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import { get } from 'svelte/store'
import UpdatePanel from '../../src/components/UpdatePanel.svelte'
import * as client from '../../src/lib/api/client.js'
import { ApiError, type UpdateStatus } from '../../src/lib/api/client.js'
import { savedUpdateSettings } from '../../src/lib/stores/updates.js'
import { setUnsaved } from '../../src/lib/stores/unsavedChanges.js'

vi.mock('../../src/lib/api/client.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../src/lib/api/client.js')>()),
  getUpdate: vi.fn(),
  requestUpdate: vi.fn(),
  updateUpdateSettings: vi.fn(),
}))

function status(over: Partial<UpdateStatus> = {}): UpdateStatus {
  return {
    current: '0.2.2',
    latest: '0.3.0',
    latest_url: 'https://github.com/taurzon5/Nyaanchiver/releases/tag/v0.3.0',
    channel: 'stable',
    channel_setting: '',
    auto_update: false,
    check_for_updates: true,
    can_update: true,
    mode: 'system',
    state: 'idle',
    last_result: null,
    ...over,
  }
}

beforeEach(() => {
  // reset, not clear: a test's unused mockResolvedValueOnce would answer the next test's first call.
  vi.resetAllMocks()
  setUnsaved('test-page', false)
  savedUpdateSettings.set(null)
})

// The built-in updater's panel (decisions/280).
describe('update panel', () => {
  it('asks first, with the version, the release notes and the backup, then follows the update through the restart', async () => {
    const getUpdate = vi.mocked(client.getUpdate)
    getUpdate.mockResolvedValueOnce(status())
    vi.mocked(client.requestUpdate).mockResolvedValue({ state: 'requested', tag: 'v0.3.0', release_url: '' })
    const reload = vi.fn()
    render(UpdatePanel, { pollMs: 5, reload })

    expect((await screen.findByTestId('update-installed')).textContent).toMatch(/installed: v0\.2\.2/i)
    expect(screen.getByTestId('update-newest').textContent).toMatch(/newest on the stable channel: v0\.3\.0/i)

    // Requested, then the daemon is down while it restarts, then back on the new version.
    getUpdate.mockResolvedValueOnce(status({ state: 'requested', requested: 'v0.3.0' }))
    getUpdate.mockRejectedValueOnce(new TypeError('NetworkError'))
    getUpdate.mockResolvedValue(status({ current: '0.3.0', latest: '', state: 'running' }))

    await fireEvent.click(screen.getByRole('button', { name: /update now/i }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog.textContent).toMatch(/update to v0\.3\.0\?/i)
    expect(dialog.textContent).toMatch(/backs up your settings/i)
    expect(within(dialog).getByRole('link', { name: /release notes/i }).getAttribute('href')).toBe(
      'https://github.com/taurzon5/Nyaanchiver/releases/tag/v0.3.0',
    )
    expect(client.requestUpdate).not.toHaveBeenCalled()
    await fireEvent.click(within(dialog).getByRole('button', { name: /update now/i }))

    await waitFor(() => expect(client.requestUpdate).toHaveBeenCalledWith('0.3.0'))
    await waitFor(() => expect(screen.getByTestId('update-progress').textContent).toMatch(/updated to v0\.3\.0/i))
    await waitFor(() => expect(reload).toHaveBeenCalled())
  })

  it('says why it cannot update and offers no button', async () => {
    vi.mocked(client.getUpdate).mockResolvedValue(
      status({ can_update: false, why_not: 'This runs in a container: docker compose pull, then docker compose up -d.', why_not_code: 'docker' }),
    )
    render(UpdatePanel)
    expect((await screen.findByTestId('update-why-not')).textContent).toMatch(/docker compose pull/)
    expect(screen.queryByRole('button', { name: /update now/i })).toBeNull()
  })

  it('waits for the page to be saved', async () => {
    vi.mocked(client.getUpdate).mockResolvedValue(status())
    render(UpdatePanel, { blockedReason: 'Save or discard your changes first' })
    const button = await screen.findByRole('button', { name: /update now/i })
    expect(button).toBeDisabled()
    expect(screen.getByText(/save or discard your changes first/i)).toBeTruthy()
  })

  it('shows a failed update with its output, and a refusal', async () => {
    const getUpdate = vi.mocked(client.getUpdate)
    getUpdate.mockResolvedValueOnce(status())
    vi.mocked(client.requestUpdate).mockResolvedValueOnce({ state: 'requested', tag: 'v0.3.0', release_url: '' })
    getUpdate.mockResolvedValue(
      status({
        state: 'failed',
        last_result: { tag: 'v0.3.0', status: 'failed', message: 'install.sh of v0.3.0 failed (exit 1)', output: 'error: no zip for this machine', exit_code: 1 },
      }),
    )
    render(UpdatePanel, { pollMs: 5, reload: vi.fn() })
    await fireEvent.click(await screen.findByRole('button', { name: /update now/i }))
    await fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /update now/i }))
    await waitFor(() => expect(screen.getByTestId('update-progress').textContent).toMatch(/the update to v0\.3\.0 failed: install\.sh/i))
    expect(screen.getByText(/error: no zip for this machine/)).toBeTruthy()

    vi.mocked(client.requestUpdate).mockRejectedValueOnce(new ApiError('v0.3.0 is not newer than the installed 0.3.0', 'NOT_NEWER', 409))
    await fireEvent.click(screen.getByRole('button', { name: /update now/i }))
    await fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /update now/i }))
    expect((await screen.findByRole('alert')).textContent).toMatch(/not newer/)
  })

  it('picks up an update already running when the page loads, without reloading again', async () => {
    const reload = vi.fn()
    vi.mocked(client.getUpdate).mockResolvedValue(
      status({ current: '0.3.0', latest: '', state: 'running', last_result: { tag: 'v0.3.0', status: 'running', message: 'installing', output: '' } }),
    )
    render(UpdatePanel, { pollMs: 5, reload })
    await waitFor(() => expect(screen.getByTestId('update-progress').textContent).toMatch(/installing v0\.3\.0/i))
    await new Promise((r) => setTimeout(r, 40))
    expect(reload).not.toHaveBeenCalled()
  })

  it('does not reload over unsaved changes elsewhere: it offers the reload', async () => {
    setUnsaved('test-page', true)
    const getUpdate = vi.mocked(client.getUpdate)
    getUpdate.mockResolvedValueOnce(status())
    vi.mocked(client.requestUpdate).mockResolvedValueOnce({ state: 'requested', tag: 'v0.3.0', release_url: '' })
    getUpdate.mockResolvedValue(status({ current: '0.3.0', latest: '' }))
    const reload = vi.fn()
    render(UpdatePanel, { pollMs: 5, reload })
    await fireEvent.click(await screen.findByRole('button', { name: /update now/i }))
    await fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: /update now/i }))
    const reloadButton = await screen.findByRole('button', { name: /reload now/i })
    expect(reload).not.toHaveBeenCalled()
    await fireEvent.click(reloadButton)
    expect(reload).toHaveBeenCalledOnce()
  })

  it('saves the channel and auto-update at once in the dialog, and tells Configuration', async () => {
    vi.mocked(client.getUpdate).mockResolvedValue(status())
    vi.mocked(client.updateUpdateSettings).mockResolvedValue()
    render(UpdatePanel, { showSettings: true })
    const select = (await screen.findByLabelText(/update channel/i)) as HTMLSelectElement
    expect(select.value).toBe('')
    await fireEvent.change(select, { target: { value: 'pre-release' } })
    await waitFor(() => expect(client.updateUpdateSettings).toHaveBeenCalledWith({ update_channel: 'pre-release' }))
    expect(get(savedUpdateSettings)).toEqual({ update_channel: 'pre-release', auto_update: false })

    await fireEvent.click(screen.getByLabelText(/update automatically/i))
    await waitFor(() => expect(client.updateUpdateSettings).toHaveBeenCalledWith({ auto_update: true }))
  })
})
