import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { get } from 'svelte/store'
import {
  snapshot,
  setUnsaved,
  hasUnsavedChanges,
  installUnsavedGuard,
  pendingLeave,
  stayOnPage,
  leaveAnyway,
  saveAndLeave,
  canSaveAll,
} from '../../src/lib/stores/unsavedChanges.js'

describe('snapshot', () => {
  it('ignores key order', () => {
    expect(snapshot({ a: 1, b: { c: 2, d: 3 } })).toBe(snapshot({ b: { d: 3, c: 2 }, a: 1 }))
  })

  it('treats undefined, absent and empty-array keys as the same', () => {
    expect(snapshot({ a: 1, list: [], x: undefined })).toBe(snapshot({ a: 1 }))
  })

  it('keeps array order and real differences', () => {
    expect(snapshot({ l: ['a', 'b'] })).not.toBe(snapshot({ l: ['b', 'a'] }))
    expect(snapshot({ n: 5 })).not.toBe(snapshot({ n: 6 }))
    expect(snapshot({ l: ['a'] })).not.toBe(snapshot({ l: [] }))
  })
})

describe('setUnsaved', () => {
  afterEach(() => { setUnsaved('a', false); setUnsaved('b', false) })

  it('one page clearing its flag does not clear another page', () => {
    setUnsaved('a', true)
    setUnsaved('b', true)
    setUnsaved('a', false)
    expect(get(hasUnsavedChanges)).toBe(true)
    setUnsaved('b', false)
    expect(get(hasUnsavedChanges)).toBe(false)
  })
})

describe('installUnsavedGuard', () => {
  let uninstall: () => void
  // Stands in for svelte-spa-router: a bubble-phase hashchange listener registered BEFORE the guard,
  // as version 5 does when its module loads. The guard still runs first: at the target, capture
  // listeners run before bubble ones whatever the registration order.
  let routerSaw: string[]
  const router = () => routerSaw.push(window.location.hash)

  beforeEach(() => {
    history.replaceState(null, '', '#/config')
    routerSaw = []
    window.addEventListener('hashchange', router)
    uninstall = installUnsavedGuard()
  })

  afterEach(() => {
    uninstall()
    window.removeEventListener('hashchange', router)
    setUnsaved('config', false)
    stayOnPage()
  })

  const navigate = (hash: string) => {
    history.replaceState(null, '', hash)
    window.dispatchEvent(new HashChangeEvent('hashchange'))
  }

  // jsdom fires hashchange for a location.href assignment only in a later task (decisions/220): the
  // test replays it now, as the browser would.
  const followLocation = () => window.dispatchEvent(new HashChangeEvent('hashchange'))

  it('lets the route change through with nothing unsaved, without asking', () => {
    navigate('#/logs')
    expect(get(pendingLeave)).toBeNull()
    expect(routerSaw).toEqual(['#/logs'])
  })

  it('holds the change and asks: the router never sees it, the URL goes back, the dialog has the target', () => {
    setUnsaved('config', true, vi.fn())
    navigate('#/logs')
    expect(routerSaw).toEqual([])
    expect(window.location.hash).toBe('#/config')
    expect(get(pendingLeave)).toMatch(/#\/logs$/)
  })

  it('staying closes the dialog and keeps the page', () => {
    setUnsaved('config', true, vi.fn())
    navigate('#/logs')
    stayOnPage()
    expect(get(pendingLeave)).toBeNull()
    expect(window.location.hash).toBe('#/config')
    expect(routerSaw).toEqual([])
  })

  it('Exit anyway goes where the user was going, once', () => {
    setUnsaved('config', true, vi.fn())
    navigate('#/logs')
    leaveAnyway()
    expect(window.location.hash).toBe('#/logs')
    followLocation()
    expect(routerSaw).toEqual(['#/logs'])
    expect(get(pendingLeave)).toBeNull()
    // The pass was for that change only: still dirty, the next one asks again.
    navigate('#/status')
    expect(routerSaw).toEqual(['#/logs'])
    expect(get(pendingLeave)).toMatch(/#\/status$/)
  })

  it('Save runs the page\'s Save and leaves once the page is clean', async () => {
    const save = vi.fn(async () => setUnsaved('config', false))
    setUnsaved('config', true, save)
    navigate('#/logs')
    expect(await saveAndLeave()).toBe(true)
    expect(save).toHaveBeenCalledOnce()
    expect(window.location.hash).toBe('#/logs')
    followLocation()
    expect(routerSaw).toEqual(['#/logs'])
  })

  it('a Save that leaves the page dirty (invalid, failed) stays', async () => {
    const save = vi.fn(async () => { throw new Error('invalid') })
    setUnsaved('config', true, save)
    navigate('#/logs')
    expect(await saveAndLeave()).toBe(false)
    expect(get(pendingLeave)).toBeNull()
    expect(window.location.hash).toBe('#/config')
    expect(routerSaw).toEqual([])
  })

  it('offers Save only when every dirty page has one', () => {
    setUnsaved('config', true, vi.fn())
    expect(get(canSaveAll)).toBe(true)
    setUnsaved('other', true)
    expect(get(canSaveAll)).toBe(false)
    setUnsaved('other', false)
    expect(get(canSaveAll)).toBe(true)
    // Still dirty but no longer savable (Notifications with a webhook form open): no Save.
    setUnsaved('config', true)
    expect(get(canSaveAll)).toBe(false)
  })

  it('a query-only change on the same page is not leaving it', () => {
    setUnsaved('config', true, vi.fn())
    navigate('#/config?group=search')
    expect(get(pendingLeave)).toBeNull()
    expect(routerSaw).toEqual(['#/config?group=search'])
  })

  it('blocks unload only with unsaved changes', () => {
    const clean = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(clean)
    expect(clean.defaultPrevented).toBe(false)

    setUnsaved('config', true)
    const dirty = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(dirty)
    expect(dirty.defaultPrevented).toBe(true)
  })
})
