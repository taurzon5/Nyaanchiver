import { get, writable, type Writable } from 'svelte/store'
import { readStored, writeStored } from '../utils/browserStorage.js'

// Check if we're in browser environment
const isBrowser = typeof window !== 'undefined'

const THEME_KEY = 'theme-preference'

export const THEMES = {
  LIGHT: 'light',
  DARK: 'dark',
  SYSTEM: 'system'
} as const

export type Theme = typeof THEMES.LIGHT | typeof THEMES.DARK | typeof THEMES.SYSTEM

function getSystemTheme(): 'light' | 'dark' {
  if (!isBrowser) return 'light'
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

function getStoredTheme(): Theme {
  if (!isBrowser) return THEMES.SYSTEM
  return (readStored(THEME_KEY) as Theme) || THEMES.SYSTEM
}

function applyTheme(themeValue: Theme): void {
  if (!isBrowser) return

  const root = document.documentElement
  const effectiveTheme = themeValue === THEMES.SYSTEM ? getSystemTheme() : themeValue

  if (effectiveTheme === 'dark') {
    root.classList.add('dark')
    root.setAttribute('data-theme', 'aad-dark')
  } else {
    root.classList.remove('dark')
    root.setAttribute('data-theme', 'aad-light')
  }
}

interface ThemeStore extends Writable<Theme> {
  set: (value: Theme) => void
}

function createThemeStore(): ThemeStore {
  const storedTheme = getStoredTheme()
  const store = writable<Theme>(storedTheme)
  const { subscribe, set, update } = store

  // Apply initial theme
  if (isBrowser) {
    applyTheme(storedTheme)
  }

  // Listen for system theme changes
  if (isBrowser) {
    const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)')
    const handleSystemThemeChange = () => {
      // The store, not storage: with site storage blocked the choice lives only here.
      if (get(store) === THEMES.SYSTEM) {
        applyTheme(THEMES.SYSTEM)
      }
    }
    mediaQuery.addEventListener('change', handleSystemThemeChange)
  }

  return {
    subscribe,
    set: (newTheme: Theme) => {
      if (isBrowser) {
        writeStored(THEME_KEY, newTheme)
        applyTheme(newTheme)
      }
      set(newTheme)
    },
    update
  }
}

export const theme = createThemeStore()

