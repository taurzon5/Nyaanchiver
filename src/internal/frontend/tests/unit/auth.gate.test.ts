import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { get } from 'svelte/store'
import { getStatus, AUTH_REQUIRED_EVENT } from '../../src/lib/api/client.js'
import { toasts } from '../../src/lib/stores/toast.js'
import { authGate, screenFor } from '../../src/lib/stores/auth.js'
import type { AuthStatus } from '../../src/lib/api/auth.js'

// A lapsed sign-in (decisions/234) is not a failure: no toast, and the app goes back to the
// sign-in page by asking the daemon again.
describe('sign-in required answers', () => {
  const mockFetch = vi.fn()

  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('fetch', mockFetch)
    mockFetch.mockReset()
  })

  afterEach(() => {
    vi.runAllTimers()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('fires the event and shows no toast', async () => {
    const seen = vi.fn()
    window.addEventListener(AUTH_REQUIRED_EVENT, seen)
    mockFetch.mockResolvedValue({
      ok: false,
      status: 401,
      headers: new Headers(),
      json: async () => ({ success: false, error: { code: 'AUTH_REQUIRED', message: 'Sign in first.' } }),
    })
    const before = get(toasts).length
    await expect(getStatus()).rejects.toThrow('Sign in first.')
    expect(seen).toHaveBeenCalledTimes(1)
    expect(get(toasts).length).toBe(before)
    window.removeEventListener(AUTH_REQUIRED_EVENT, seen)
  })

  it('makes the gate ask the daemon again', async () => {
    mockFetch.mockResolvedValue({
      ok: true,
      status: 200,
      headers: new Headers(),
      json: async () => ({
        success: true,
        data: { enabled: true, account: true, authorized: false, via: '', local: false, setup_code_required: false },
      }),
    })
    window.dispatchEvent(new Event(AUTH_REQUIRED_EVENT))
    await vi.waitFor(() => expect(get(authGate).state).toBe('ready'))
    const gate = get(authGate)
    expect(gate.state === 'ready' && gate.status.authorized).toBe(false)
    expect(mockFetch).toHaveBeenCalledWith(expect.stringContaining('/auth/status'), expect.anything())
  })
})

describe('which screen the gate shows', () => {
  const status = (over: Partial<AuthStatus>): AuthStatus => ({
    enabled: true, account: true, authorized: false, via: '', local: false, setup_code_required: false, ...over,
  })
  it('asks to make the account, also on the daemon\'s machine, which the daemon lets in', () => {
    expect(screenFor({ state: 'ready', status: status({ account: false, setup_code_required: true }) })).toBe('setup')
    expect(screenFor({ state: 'ready', status: status({ account: false, authorized: true, via: 'local', mode: 'enabled', local: true }) })).toBe('setup')
  })
  it('opens the app without an account only when this machine skips the login', () => {
    expect(screenFor({ state: 'ready', status: status({ account: false, authorized: true, via: 'local', mode: 'disabled_for_local', local: true }) })).toBe('app')
  })
  it('signs in, then opens the app', () => {
    expect(screenFor({ state: 'ready', status: status({}) })).toBe('signin')
    expect(screenFor({ state: 'ready', status: status({ authorized: true, via: 'session', mode: 'enabled' }) })).toBe('app')
    expect(screenFor({ state: 'checking' })).toBe('checking')
    expect(screenFor({ state: 'unreachable' })).toBe('unreachable')
  })
})
