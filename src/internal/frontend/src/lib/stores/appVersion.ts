import { get, writable } from 'svelte/store'
import { getStatus } from '../api/client.js'

/**
 * The running version and the newest release, from GET /status: the version line and update badge
 * of NavRail, and of MoreMenu on mobile. One read for both, kept once it succeeds, as the rail's
 * read on mount was: an update from this tab reloads the page, but one made elsewhere (auto-update,
 * the CLI) shows only after a reload. '' until read.
 */
export const appVersion = writable({ version: '', latest: '' })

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
