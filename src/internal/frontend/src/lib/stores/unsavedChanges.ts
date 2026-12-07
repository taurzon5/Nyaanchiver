import { derived, get, writable } from 'svelte/store'

/**
 * "Unsaved changes" is a comparison against what was loaded, never a "something was touched" flag:
 * changing a field and changing it back is NOT dirty. Pages snapshot what they loaded (and again
 * after a successful save) and compare the current state's snapshot with it.
 *
 * The snapshot ignores differences that don't change what would be saved:
 * - key order (a preset or a reset rebuilds objects in another order);
 * - `undefined` vs an absent key vs an empty array (opening a webhook in the form turns a missing
 *   `anime_sources` into `[]`; Go reads both as an empty list). (decisions/129)
 */
export function snapshot(value: unknown): string {
  return JSON.stringify(normalize(value)) ?? ''
}

function normalize(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(normalize)
  if (value && typeof value === 'object') {
    const out: Record<string, unknown> = {}
    for (const key of Object.keys(value).sort()) {
      const v = (value as Record<string, unknown>)[key]
      if (v === undefined || (Array.isArray(v) && v.length === 0)) continue
      out[key] = normalize(v)
    }
    return out
  }
  return value
}

/** Which pages hold unsaved changes. Keyed so one page unmounting can't clear another's flag. */
const dirty = writable<Set<string>>(new Set())

export const hasUnsavedChanges = derived(dirty, (s) => s.size > 0)

/** What each dirty page's Save does: the leave dialog's Save runs it (decisions/129). */
const savers = new Map<string, () => unknown>()

/**
 * Marks a page as holding unsaved changes or not. `save` is the page's own Save (it validates,
 * saves and takes the new baseline): the leave dialog runs it, and leaves only if the page is clean
 * afterwards.
 */
export function setUnsaved(page: string, isDirty: boolean, save?: () => unknown) {
  // Dirty without a Save forgets an older one: the page can't save what is dirty now.
  if (isDirty && save) savers.set(page, save)
  else savers.delete(page)
  dirty.update((s) => {
    if (s.has(page) === isDirty) return s
    const next = new Set(s)
    if (isDirty) next.add(page)
    else next.delete(page)
    return next
  })
}

/**
 * The URL a route change was going to while a page held unsaved changes; null when nothing waits.
 * UnsavedChangesDialog shows while it is set: Save, Exit anyway, or stay (Escape).
 */
export const pendingLeave = writable<string | null>(null)

/** Whether every dirty page has a Save the dialog can run. */
export const canSaveAll = derived(dirty, (s) => [...s].every((page) => savers.has(page)))

/** The next route change passes the guard: the user chose Exit anyway. */
let bypass = false

/** Stay on the page: the dialog closes, nothing changes. */
export function stayOnPage() {
  pendingLeave.set(null)
}

/** Exit anyway: the changes are dropped with the page, and the route change goes through. */
export function leaveAnyway() {
  const target = get(pendingLeave)
  pendingLeave.set(null)
  if (!target) return
  bypass = true
  window.location.href = target
}

/**
 * Save, then leave: runs every dirty page's Save, and goes on only if no page is dirty after. A
 * Save that fails validation or the request stays on the page, which shows why. Returns whether it
 * left.
 */
export async function saveAndLeave(): Promise<boolean> {
  const target = get(pendingLeave)
  for (const page of [...get(dirty)]) {
    const save = savers.get(page)
    if (!save) {
      pendingLeave.set(null)
      return false
    }
    try {
      await save()
    } catch {
      // the page's Save reports its own errors
    }
  }
  pendingLeave.set(null)
  if (current || !target) return false
  window.location.href = target
  return true
}

let current = false
hasUnsavedChanges.subscribe((v) => (current = v))

/** The path part of a hash route: a query-only change (`#/config?group=x`) is not leaving the page. */
const routePath = (hash: string) => hash.replace(/^#/, '').split('?')[0] || '/'

/**
 * Asks before leaving a page with unsaved changes, both ways out:
 * - reload / close tab: `beforeunload` (the browser shows its own text; a custom one is ignored);
 * - in-app route change: svelte-spa-router only listens to `hashchange` in the bubble phase (version
 *   5 from the moment its module loads, so before this guard), and a CAPTURE listener runs first
 *   anyway: at the target, `window`, capture listeners run before bubble ones whatever the order
 *   they were added in. It can stop the router with `stopImmediatePropagation`. The URL has already
 *   changed by then, so the guard puts the old one back with `replaceState` (which fires no event)
 *   and sets `pendingLeave` to where the user was going. The app's dialog then asks: Save (then
 *   go), Exit anyway (go), or stay. Going is a new `hashchange`, which `leaveAnyway` lets through
 *   once. `push`, `replace`, links and Back all reach the router as `hashchange`.
 *
 * Installed in App.svelte's script, before any page can hold changes. Returns the uninstaller.
 * (decisions/129)
 */
export function installUnsavedGuard(): () => void {
  let lastUrl = window.location.href

  const onHashChange = (e: Event) => {
    const prevUrl = lastUrl
    const prevPath = routePath(new URL(prevUrl).hash)
    const leaving = routePath(window.location.hash) !== prevPath
    if (leaving && bypass) {
      bypass = false
    } else if (current && leaving) {
      e.stopImmediatePropagation()
      const target = window.location.href
      history.replaceState(history.state, '', prevUrl)
      pendingLeave.set(target)
      return
    }
    lastUrl = window.location.href
  }

  const onBeforeUnload = (e: BeforeUnloadEvent) => {
    if (!current) return
    e.preventDefault()
    e.returnValue = ''
  }

  window.addEventListener('hashchange', onHashChange, true)
  window.addEventListener('beforeunload', onBeforeUnload)
  return () => {
    window.removeEventListener('hashchange', onHashChange, true)
    window.removeEventListener('beforeunload', onBeforeUnload)
  }
}
