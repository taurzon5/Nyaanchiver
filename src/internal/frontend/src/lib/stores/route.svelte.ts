import { readable, type Readable } from 'svelte/store'
import { router } from 'svelte-spa-router'

/**
 * The current route as Svelte stores, over svelte-spa-router 5's rune state (decisions/220).
 *
 * Version 5 dropped the `location`/`querystring` stores for a `router` object whose fields are
 * runes. The screens are legacy-mode components (`export let`, `$:`), and a `$:` statement only
 * re-runs for the variables it names: `$: path = router.location` would read the route once and
 * never again. A `$location` store subscription re-runs as before.
 *
 * Not Svelte's `toStore`: when its last subscriber leaves and a new one comes, it only re-reads the
 * value if it differs from the one at module load, so a store stopped at `type=finished` that
 * restarts on a route with no querystring (the load value) keeps `type=finished`. Each start here
 * reads the route afresh.
 *
 * Only these two live here; `push`, `pop` and `replace` are imported from svelte-spa-router
 * directly (the component tests mock them there).
 */
function fromRouter<T>(read: () => T): Readable<T> {
  return readable(read(), (set) => {
    set(read())
    return $effect.root(() => {
      $effect.pre(() => set(read()))
    })
  })
}

/** The route path, without the querystring: `/status/21`. */
export const location = fromRouter(() => router.location)

/** The querystring of the route, without the `?` (empty when there is none). */
export const querystring = fromRouter(() => router.querystring)
