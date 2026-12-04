# 220. The route reaches the screens as stores read afresh on every start, over svelte-spa-router 5's runes

**Location:** `src/internal/frontend/src/lib/stores/route.svelte.ts` — `location`, `querystring`
(`fromRouter`); read by `AppShell`, `Status`, `Downloads`, `TorrentPicker` and `Report`. Tests:
`tests/unit/routeStore.test.ts`; `tests/route.ts` (`setHash`) for the component tests that set a
route.

**What it looks like:** a wrapper that turns the router's rune state back into stores, written by
hand when Svelte ships `toStore` for exactly that — and in a `.svelte.ts` file only for two
`$effect` lines.

**Why it's right:** svelte-spa-router 5 (dependency-upgrades F4, 2026-12-02) dropped the
`location`, `querystring` and `params` stores for a `router` object whose fields are runes. The
screens are legacy-mode components (`export let`, `$:`), and a `$:` statement only re-runs for
the variables it names: `$: currentPath = router.location` reads the route once and never again.
A `$location` subscription keeps working the way it did with version 4, with no screen rewritten
to runes.

Svelte's `toStore(() => router.querystring)` was tried first and broke on the first move between
screens: when its last subscriber leaves and a new one comes, it re-reads the value only if it
differs from the one it had **at module load**. Status filtered to `type=finished`, then
Downloads opened with no querystring (the same as at load): the store restarted still saying
`type=finished`. Six Status component tests caught it, since each one mounts and unmounts the
screen. `fromRouter` sets the current value on every start, then follows the router with an
effect.

`push`, `pop` and `replace` are still imported from `svelte-spa-router` directly: they kept their
API, and the component tests mock them there.

Version 5 updates its route only on a `hashchange` event, and jsdom fires that event in a later
task: a test that sets `window.location.hash` and renders at once hands the screen the previous
route. `setHash` sets the hash and dispatches the event at once.

**Don't "fix" by:**
- Swapping `fromRouter` for `toStore`: the store goes stale after any screen that reads it
  unmounts (`tests/unit/routeStore.test.ts` checks it).
- Reading `router.location` in a `$:` of a legacy component: it never updates.
- Moving `push`/`pop`/`replace` into this module: the tests' `vi.mock('svelte-spa-router')` would
  no longer reach them.
- Going back to `window.location.hash = ...` before `render` in a component test of a screen that
  reads these stores: the screen gets the previous test's route. (A screen that reads
  `window.location.hash` itself, like `Config`, doesn't need `setHash`.)
