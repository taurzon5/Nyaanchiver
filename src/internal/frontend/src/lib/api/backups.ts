// Backups and the recovery page (decisions/261).
import { API_BASE_URL, ApiError } from './client.js'

export { createBackup, listBackups, restoreBackupSettings } from './client.js'

export interface BackupInfo {
  name: string
  folder: string
  size: number
  format: number
  version: string
  created_at: string
  reason: 'scheduled' | 'manual' | 'upgrade' | 'before-restore' | string
  files: string[]
}

export interface BackupsResponse {
  enabled: boolean
  interval_hours: number
  keep: number
  folder: string
  backups: BackupInfo[]
}

export interface RecoveryStatus {
  active: boolean
  path?: string
  problem?: string
  empty?: boolean
  /** config.json is gone but the records are there: deleted while the daemon was stopped. */
  missing?: boolean
  line?: number
  column?: number
  backups?: BackupInfo[]
}

/** The zip's address, for a plain link: the session cookie goes with it. */
export const backupDownloadUrl = (name: string) => `${API_BASE_URL}/backups/${encodeURIComponent(name)}/download`

/**
 * The recovery calls don't go through apiRequest: while config.json can't be read every other route
 * answers 503, and the page must not toast or mark the backend as down (decisions/261).
 */
async function recoveryFetch<T>(method: string, body?: unknown): Promise<T> {
  const response = await fetch(`${API_BASE_URL}/recovery`, {
    method,
    credentials: 'same-origin',
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const data = await response.json().catch(() => ({}))
  if (!response.ok) {
    throw new ApiError(data?.error?.message || `HTTP ${response.status}`, data?.error?.code ?? 'UNKNOWN', response.status)
  }
  return data.data as T
}

export const getRecovery = () => recoveryFetch<RecoveryStatus>('GET')

export const chooseRecovery = (action: 'restore' | 'fresh', backup?: string) =>
  recoveryFetch<{ action: string }>('POST', { action, backup })

/** Waits for the daemon to come back after recovery, up to timeoutMs. */
export async function waitForDaemon(timeoutMs = 60000): Promise<boolean> {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    await new Promise((r) => setTimeout(r, 1000))
    try {
      const st = await getRecovery()
      if (!st.active) return true
    } catch {
      // the port is between the recovery page and the app
    }
  }
  return false
}
