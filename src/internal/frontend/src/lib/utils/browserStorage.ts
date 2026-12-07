/**
 * `localStorage` that never throws. Firefox throws on the first touch of `localStorage` when the
 * site's storage is blocked, and a throw while a store module loads left the whole app a blank
 * page. Without storage a read finds nothing and a write is dropped: the store that called keeps
 * the value in memory, so the preference holds for the tab and is forgotten on reload
 * (decisions/260).
 */
export function readStored(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

export function writeStored(key: string, value: string): void {
  try {
    localStorage.setItem(key, value)
  } catch {
    // Storage blocked or full: the caller's store still holds the value.
  }
}

export function removeStored(key: string): void {
  try {
    localStorage.removeItem(key)
  } catch {
    // Storage blocked: there is nothing stored to remove.
  }
}
