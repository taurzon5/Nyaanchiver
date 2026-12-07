// How a backup reads on the Backups and recovery pages (decisions/261).
import { formatBytes } from './format.js'
import * as m from '../i18n/messages.js'

export function backupReasonLabel(reason: string): string {
  switch (reason) {
    case 'scheduled':
      return m.backup_reason_scheduled()
    case 'manual':
      return m.backup_reason_manual()
    case 'upgrade':
      return m.backup_reason_upgrade()
    case 'before-restore':
      return m.backup_reason_before_restore()
  }
  return reason
}

export function formatBackupTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('en', { dateStyle: 'medium', timeStyle: 'short' })
}

export function formatBackupSize(bytes: number): string {
  return formatBytes(bytes, 'en')
}

/** "settings, login, records", from a backup's file list. */
export function backupPartsLabel(files: string[]): string {
  const names: Record<string, string> = { 'config.json': 'settings', 'auth.json': 'login', 'state.db': 'records' }
  return files.map((f) => names[f] ?? f).join(', ')
}
