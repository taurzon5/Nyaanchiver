import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import Recovery from '../../src/components/Recovery.svelte'
import * as backups from '../../src/lib/api/backups.js'

vi.mock('../../src/lib/api/backups.js', () => ({
  chooseRecovery: vi.fn(),
  waitForDaemon: vi.fn(),
}))

const backup = {
  name: 'nyaanchiver-20261207-120000-scheduled.zip',
  folder: '/data/backups',
  size: 4096,
  format: 1,
  version: 'v1.0.0',
  created_at: '2026-12-07T12:00:00Z',
  reason: 'scheduled',
  files: ['config.json', 'auth.json', 'state.db'],
}

const reload = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  Object.defineProperty(window, 'location', { value: { ...window.location, reload }, writable: true })
})

// config.json can't be read: the page says where and offers its backups or a fresh start
// (decisions/261).
describe('recovery page', () => {
  it('says what is wrong and restores the chosen backup', async () => {
    vi.mocked(backups.chooseRecovery).mockResolvedValue({ action: 'restore' })
    vi.mocked(backups.waitForDaemon).mockResolvedValue(true)
    render(Recovery, {
      status: { active: true, path: '/data/config.json', problem: 'bad comma', line: 3, column: 18, backups: [backup] },
    })
    expect(screen.getByText(/line 3, column 18/i)).toBeTruthy()
    expect(screen.getByText(/\/data\/config\.json/)).toBeTruthy()
    await fireEvent.click(screen.getByRole('button', { name: /restore this one/i }))
    const dialog = await screen.findByRole('dialog')
    await fireEvent.click(Array.from(dialog.querySelectorAll('button')).find((b) => /restore this one/i.test(b.textContent ?? ''))!)
    await waitFor(() => expect(backups.chooseRecovery).toHaveBeenCalledWith('restore', backup.name))
    await waitFor(() => expect(reload).toHaveBeenCalled())
  })

  it('starts fresh after asking', async () => {
    vi.mocked(backups.chooseRecovery).mockResolvedValue({ action: 'fresh' })
    vi.mocked(backups.waitForDaemon).mockResolvedValue(true)
    render(Recovery, { status: { active: true, path: '/data/config.json', empty: true, backups: [] } })
    expect(screen.getByText(/no backup holds the settings/i)).toBeTruthy()
    expect(screen.getByText(/the file is empty/i)).toBeTruthy()
    await fireEvent.click(screen.getByRole('button', { name: /^start fresh$/i }))
    const dialog = await screen.findByRole('dialog')
    await fireEvent.click(Array.from(dialog.querySelectorAll('button')).find((b) => /^start fresh$/i.test(b.textContent?.trim() ?? ''))!)
    await waitFor(() => expect(backups.chooseRecovery).toHaveBeenCalledWith('fresh', undefined))
  })

  it('says when the settings file is missing rather than broken', () => {
    render(Recovery, { status: { active: true, path: '/data/config.json', missing: true, backups: [backup] } })
    expect(screen.getByText(/settings file is missing/i)).toBeTruthy()
    expect(screen.getByText(/deleted while the app was stopped/i)).toBeTruthy()
  })
})
