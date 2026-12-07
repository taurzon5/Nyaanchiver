import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { get } from 'svelte/store'

// Firefox with the site's storage blocked throws on the first touch of `localStorage`. The theme
// and first-steps stores read it while their modules load, so the throw left a blank page
// (decisions/260).
describe('stores with site storage blocked', () => {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')

  beforeEach(() => {
    vi.resetModules()
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      get() {
        throw new DOMException('The operation is insecure.', 'SecurityError')
      },
    })
  })

  afterEach(() => {
    if (original) Object.defineProperty(globalThis, 'localStorage', original)
  })

  it('the theme loads and keeps a choice in memory', async () => {
    const { theme, THEMES } = await import('../../src/lib/stores/theme.js')
    expect(get(theme)).toBe(THEMES.SYSTEM)
    theme.set(THEMES.DARK)
    expect(get(theme)).toBe(THEMES.DARK)
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    theme.set(THEMES.LIGHT)
  })

  it('the first-steps card loads and keeps its marks in memory', async () => {
    const { onboardingDismissed, onboardingDone } = await import('../../src/lib/stores/onboarding.js')
    expect(get(onboardingDismissed)).toBe(false)
    onboardingDismissed.set(true)
    onboardingDone.toggle('library')
    expect(get(onboardingDismissed)).toBe(true)
    expect(get(onboardingDone)).toEqual(['library'])
    onboardingDone.reset()
    expect(get(onboardingDone)).toEqual([])
  })
})
