import { writable } from 'svelte/store'
import { readStored, writeStored } from '../utils/browserStorage.js'

/**
 * The web UI's section: Anime or Books (the books spec, section 1). The switcher at the top right
 * swaps the navigation's own pages for the section's: Status, Add anime and the anime-only pages
 * for Anime; Books and Add book for Books. Downloads, Settings and the More menu are shared.
 *
 * Per browser, as the theme and the first-steps card (decisions/063): a UI preference, not a field
 * of config.json. A route of one section selects it (a link to /books/12 opens the Books section),
 * so the navigation never shows the other section's items next to the page it is on.
 */
export type Section = 'anime' | 'books'

const KEY = 'section'

function initial(): Section {
  return readStored(KEY) === 'books' ? 'books' : 'anime'
}

function createSection() {
  const { subscribe, set } = writable<Section>(initial())
  return {
    subscribe,
    set: (value: Section) => {
      writeStored(KEY, value)
      set(value)
    },
  }
}

export const section = createSection()

/** The section a route belongs to, or null for a page both sections share (Downloads, Settings…). */
export function sectionOfPath(path: string): Section | null {
  if (path === '/books' || path.startsWith('/books/')) return 'books'
  if (path === '/' || path === '/status' || path.startsWith('/status/') || path === '/add' || path.startsWith('/add/')) return 'anime'
  for (const p of ['/review', '/found', '/browser', '/gathered', '/blacklist']) {
    if (path === p) return 'anime'
  }
  return null
}

/** Where the switcher goes for a section: its home page. */
export function sectionHome(s: Section): string {
  return s === 'books' ? '/books' : '/status'
}
