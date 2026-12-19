import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import Status from '../../src/routes/Status.svelte'
import * as client from '../../src/lib/api/client.js'
import type { CheckReport, StatusResponse } from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getStatus: vi.fn(),
  getAnimes: vi.fn(),
  getConfig: vi.fn(),
  triggerCheck: vi.fn(),
  adoptLibrary: vi.fn(),
  startDaemon: vi.fn(),
  stopDaemon: vi.fn(),
  getTorrents: vi.fn(),
  getLastCheck: vi.fn(),
}))

vi.mock('../../src/lib/websocket/client.js', () => ({
  WebSocketClient: class {
    connect() {}
    disconnect() {}
  },
}))

function statusResponse(overrides: Partial<StatusResponse> = {}): StatusResponse {
  return {
    status: 'running',
    last_check: '2026-12-10T12:00:00Z',
    has_error: true,
    version: '1.0.0',
    disk_total: 100,
    disk_free: 90,
    disk_low: false,
    ...overrides,
  }
}

function report(code: string): CheckReport {
  return { finished_at: '2026-12-10T12:00:00Z', pass_error: 'marker gone', pass_error_code: code, problems: [], limits: [] } as CheckReport
}

async function renderWith(code: string) {
  vi.mocked(client.getStatus).mockResolvedValue(statusResponse())
  vi.mocked(client.getAnimes).mockResolvedValue([])
  vi.mocked(client.getConfig).mockResolvedValue({ check_interval: 60 } as never)
  vi.mocked(client.getTorrents).mockResolvedValue([])
  vi.mocked(client.getLastCheck).mockResolvedValue(report(code))
  render(Status)
  await tick()
  await tick()
}

// A library folder the check holds because its marker is gone offers "Use as new library", behind a
// confirmation, and only then calls POST /library/adopt (decisions/290). A plain missing library
// doesn't offer it: mounting the drive is the way back.
describe('Status — a library that is not the one on record', () => {
  it('offers the adoption, confirmed first', async () => {
    vi.mocked(client.adoptLibrary).mockResolvedValue({ path: '/mnt/anime' })
    await renderWith('library_not_on_record')

    const offer = await screen.findByRole('button', { name: 'Use as new library' })
    expect(client.adoptLibrary).not.toHaveBeenCalled()
    await fireEvent.click(offer)
    const dialog = await screen.findByRole('dialog')
    expect(dialog.textContent).toContain('Only if you replaced the library on purpose')
    const confirm = Array.from(dialog.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Use as new library')!
    await fireEvent.click(confirm)
    await tick()
    expect(client.adoptLibrary).toHaveBeenCalledTimes(1)
  })

  it('is not offered for a library that is just missing', async () => {
    await renderWith('library_unwritable')
    await screen.findByText(/library folder is missing or cannot be written to/)
    expect(screen.queryByRole('button', { name: 'Use as new library' })).toBeNull()
  })
})
