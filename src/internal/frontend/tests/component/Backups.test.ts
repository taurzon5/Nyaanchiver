import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import Backups from '../../src/routes/Backups.svelte'
import * as backups from '../../src/lib/api/backups.js'

vi.mock('../../src/lib/api/backups.js', () => ({
  listBackups: vi.fn(),
  createBackup: vi.fn(),
  restoreBackupSettings: vi.fn(),
  backupDownloadUrl: (name: string) => `/api/v1/backups/${name}/download`,
}))

const b = {
  name: 'nyaanchiver-20261207-120000-manual.zip',
  folder: '/data/backups',
  size: 2048,
  format: 1,
  version: 'v1.0.0',
  created_at: '2026-12-07T12:00:00Z',
  reason: 'manual',
  files: ['config.json', 'auth.json', 'state.db'],
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(backups.listBackups).mockResolvedValue({ enabled: true, interval_hours: 24, keep: 10, folder: '/data/backups', backups: [b] })
})

// The Backups page (decisions/261).
describe('backups page', () => {
  it('lists the backups with their schedule, and backs up now', async () => {
    vi.mocked(backups.createBackup).mockResolvedValue(b)
    render(Backups)
    expect((await screen.findByTestId('backup-schedule')).textContent).toMatch(/every 24 hours.*10 newest kept/i)
    expect(screen.getByText(/settings, login, records/)).toBeTruthy()
    const download = screen.getByRole('link', { name: /download/i })
    expect(download.getAttribute('href')).toBe(`/api/v1/backups/${b.name}/download`)
    await fireEvent.click(screen.getByRole('button', { name: /back up now/i }))
    await waitFor(() => expect(backups.createBackup).toHaveBeenCalled())
    await waitFor(() => expect(backups.listBackups).toHaveBeenCalledTimes(2))
  })

  it('restores the settings after asking', async () => {
    vi.mocked(backups.restoreBackupSettings).mockResolvedValue({ restored: b.name, safety_backup: 'nyaanchiver-20261207-130000-before-restore.zip' })
    render(Backups)
    await fireEvent.click(await screen.findByRole('button', { name: /restore settings/i }))
    const dialog = await screen.findByRole('dialog')
    await fireEvent.click(Array.from(dialog.querySelectorAll('button')).find((x) => /restore settings/i.test(x.textContent ?? ''))!)
    await waitFor(() => expect(backups.restoreBackupSettings).toHaveBeenCalledWith(b.name))
  })
})
