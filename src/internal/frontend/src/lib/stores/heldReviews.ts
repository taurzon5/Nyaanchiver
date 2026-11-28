import { writable } from 'svelte/store'
import { getReviews } from '../api/client.js'

/**
 * How many releases are held for review (decisions/172), for the rail's To review badge. Same
 * ambient pattern as activeTorrents.ts: polled (every minute; holds only change with a check
 * pass), paused while the tab is hidden, a failed poll clears the badge without a toast. A page
 * that accepts or rejects calls refreshHeldReviews() so the badge follows at once.
 */
const POLL_INTERVAL_MS = 60_000

let refresh: () => void = () => {}

export const heldReviewCount = writable<number>(0, (set) => {
  let intervalId: ReturnType<typeof setInterval> | null = null

  async function poll() {
    try {
      set((await getReviews(undefined, { silent: true })).held.length)
    } catch {
      set(0)
    }
  }
  refresh = () => void poll()

  function start() {
    if (intervalId !== null) return
    poll()
    intervalId = setInterval(poll, POLL_INTERVAL_MS)
  }

  function stop() {
    if (intervalId !== null) {
      clearInterval(intervalId)
      intervalId = null
    }
  }

  function handleVisibilityChange() {
    if (document.visibilityState === 'hidden') stop()
    else start()
  }

  const isBrowser = typeof document !== 'undefined'
  if (isBrowser) {
    if (document.visibilityState !== 'hidden') start()
    document.addEventListener('visibilitychange', handleVisibilityChange)
  } else {
    start()
  }

  return () => {
    stop()
    refresh = () => {}
    if (isBrowser) document.removeEventListener('visibilitychange', handleVisibilityChange)
  }
})

/** Polls again now, when something just changed the held list. */
export function refreshHeldReviews(): void {
  refresh()
}
