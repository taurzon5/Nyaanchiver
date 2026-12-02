import { describe, expect, it } from 'vitest'
import { get } from 'svelte/store'
import { flushSync } from 'svelte'
import { location, querystring } from '../../src/lib/stores/route.svelte.js'
import { setHash } from '../route'

describe('route stores (decisions/220)', () => {
  it('follow the route while subscribed', () => {
    setHash('#/status?type=finished')
    const seen: string[] = []
    const stop = querystring.subscribe((q) => seen.push(q ?? ''))
    setHash('#/status?type=airing')
    flushSync()
    stop()
    expect(seen.at(0)).toBe('type=finished')
    expect(seen.at(-1)).toBe('type=airing')
  })

  // Svelte's toStore failed this: a restart on a route whose value equals the one at module load
  // kept the value the store stopped with.
  it('read the route afresh when a new subscriber comes after the last one left', () => {
    setHash('#/status?type=finished')
    const stop = querystring.subscribe(() => {})
    stop()
    setHash('#/downloads')
    expect(get(querystring)).toBe('')
    expect(get(location)).toBe('/downloads')
  })
})
