import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { get } from 'svelte/store'
import { getStatus, getAnimes, getTorrents, getAnimeDetail, addStandaloneAnime } from '../../src/lib/api/client.js'
import { toasts } from '../../src/lib/stores/toast.js'
import { locale } from '../../src/lib/stores/locale.js'
import { backendHealth } from '../../src/lib/stores/backendHealth.js'

describe('api client', () => {
  const mockFetch = vi.fn()

  beforeEach(() => {
    // Fake timers so afterEach can expire every toast: the store drops a toast identical to one
    // still on screen, and the tests reuse messages.
    vi.useFakeTimers()
    vi.stubGlobal('fetch', mockFetch)
    mockFetch.mockReset()
  })

  afterEach(() => {
    vi.runAllTimers()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('getStatus returns parsed data on success', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({
        success: true,
        data: { status: 'running', last_check: '2026-01-01T00:00:00Z', has_error: false, version: '1.0' },
      }),
    })
    const result = await getStatus()
    expect(result.status).toBe('running')
    expect(result.has_error).toBe(false)
    expect(mockFetch).toHaveBeenCalledWith(
      expect.stringContaining('/status'),
      expect.objectContaining({ method: 'GET' }),
    )
  })

  it('getStatus rejects with server error message on HTTP failure', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 500,
      json: async () => ({ success: false, error: { code: 'ERR', message: 'Internal error' } }),
    })
    await expect(getStatus()).rejects.toThrow('Internal error')
  })

  it('getAnimes returns empty array', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({ success: true, data: [] }),
    })
    const result = await getAnimes()
    expect(result).toEqual([])
  })

  it('getStatus failure still pushes an error toast (non-polling endpoints unaffected)', async () => {
    const before = get(toasts).length
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 500,
      json: async () => ({ success: false, error: { code: 'ERR', message: 'Internal error' } }),
    })
    await expect(getStatus()).rejects.toThrow('Internal error')
    expect(get(toasts).length).toBe(before + 1)
  })

  it('getTorrents failure does NOT push an error toast (silent poll, still rejects)', async () => {
    const before = get(toasts).length
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 500,
      json: async () => ({ success: false, error: { code: 'ERR', message: 'torrents down' } }),
    })
    await expect(getTorrents()).rejects.toThrow('torrents down')
    expect(get(toasts).length).toBe(before)
  })

  it('getAnimeDetail 500 toasts the AniList i18n message, not a hardcoded string', async () => {
    locale.set('en')
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 500,
      json: async () => ({ success: false, error: { code: 'ERR', message: 'Internal error' } }),
    })
    await expect(getAnimeDetail(1)).rejects.toThrow()
    const list = get(toasts)
    expect(list[list.length - 1].message).toBe('Failed to reach AniList')
  })

  it('non-Error rejection toasts the unknown-error i18n message', async () => {
    locale.set('en')
    mockFetch.mockRejectedValueOnce('boom')
    await expect(getStatus()).rejects.toBe('boom')
    const list = get(toasts)
    expect(list[list.length - 1].message).toBe('Unknown error')
  })

  it('a 5xx toast links to the report screen with the request as context', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 500,
      json: async () => ({ success: false, error: { code: 'ERR', message: 'Internal error' } }),
    })
    await expect(getAnimeDetail(42)).rejects.toThrow()
    const href = get(toasts).at(-1)!.link!.href
    const params = new URLSearchParams(href.split('?')[1])
    expect(href.startsWith('#/report?')).toBe(true)
    expect(params.get('error')).toBe('Internal error')
    expect(params.get('context')).toBe('GET /animes/42/episodes 500')
    expect(params.get('anime')).toBe('42')
  })

  it('a 4xx toast has no report link', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: false,
      status: 400,
      json: async () => ({ success: false, error: { code: 'ERR', message: 'Bad input' } }),
    })
    await expect(getAnimes()).rejects.toThrow('Bad input')
    const last = get(toasts).at(-1)!
    expect(last.message).toBe('Bad input')
    expect(last.link).toBeUndefined()
  })

  // The picker's Raw or Non-English pick is read with its category's defaults (decisions/181); a
  // body without it was recorded as English-translated for good.
  it('addStandaloneAnime sends the picked release\'s category', async () => {
    mockFetch.mockResolvedValueOnce({ ok: true, status: 200, json: async () => ({ success: true, data: { added: 1 } }) })
    await addStandaloneAnime(21, { magnet: 'magnet:?xt=urn:btih:aa', nyaa_id: 7, category: 'raw' })
    const body = JSON.parse(mockFetch.mock.calls[0][1].body)
    expect(body).toMatchObject({ media_id: 21, magnet: 'magnet:?xt=urn:btih:aa', nyaa_id: 7, category: 'raw' })
  })

  // The add screen aborts its previous search on every submit: two in a row lit "Backend
  // unreachable" with the daemon fine.
  it('an aborted request does not count against the backend\'s health', async () => {
    backendHealth.reset()
    const abort = new Error('aborted')
    abort.name = 'AbortError'
    mockFetch.mockRejectedValueOnce(abort).mockRejectedValueOnce(abort)
    await expect(getAnimes()).rejects.toThrow('aborted')
    await expect(getAnimes()).rejects.toThrow('aborted')
    expect(get(backendHealth)).toBe('ok')
  })

  it('an aborted request toasts without a report link', async () => {
    const abort = new Error('aborted')
    abort.name = 'AbortError'
    mockFetch.mockRejectedValueOnce(abort)
    await expect(getAnimes()).rejects.toThrow('aborted')
    expect(get(toasts).at(-1)!.link).toBeUndefined()
  })
})
