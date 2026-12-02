/**
 * Moves the app to `hash` the way a navigation does, before the next line runs.
 *
 * svelte-spa-router 5 keeps the route in rune state that only a `hashchange` event updates, and
 * jsdom fires that event later, in a task of its own: a test that set `window.location.hash` and
 * rendered at once would hand the screen the previous route. jsdom's own event still comes later
 * and finds the route already there.
 */
export function setHash(hash: string) {
  window.location.hash = hash
  window.dispatchEvent(new HashChangeEvent('hashchange'))
}
