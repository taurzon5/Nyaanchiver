import { get, writable } from 'svelte/store'
import { getStatus } from '../api/client.js'

/**
 * The running version and the newest release, from GET /status: the version line and update badge
 * of NavRail, and of MoreMenu on mobile. Read once on mount (loadAppVersion), then kept current by
 * every later read that carries them (noteAppVersion): the shell's status poll (SystemBanner) and
 * the update panel's GET /update. So an update made elsewhere (auto-update, the CLI) or a channel
 * changed in the update dialog shows within a poll, without a reload. '' until read.
 */
export const appVersion = writable({ version: '', latest: '' })

/**
 * Keeps the version line and badge on what a read of /status or /update just said. A read without
 * a version (a test's, an old daemon's) changes nothing.
 */
export function noteAppVersion(version: string | undefined, latest: string | undefined): void {
  if (!version) return
  const next = { version, latest: latest ?? '' }
  const now = get(appVersion)
  if (now.version !== next.version || now.latest !== next.latest) appVersion.set(next)
}

let reading: Promise<void> | null = null

/**
 * Reads the version unless it is known or already being read. Silent, and a failure is dropped:
 * with the daemon down the banner already says so (decisions/066), and a toast would repeat it.
 * The next call tries again.
 */
export function loadAppVersion(): Promise<void> {
  if (get(appVersion).version) return Promise.resolve()
  reading ??= getStatus({ silent: true })
    .then((status) => appVersion.set({ version: status.version, latest: status.latest_version ?? '' }))
    .catch(() => {})
    .finally(() => {
      reading = null
    })
  return reading
}
