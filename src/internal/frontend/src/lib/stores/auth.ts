// Whether this browser may use the app, and which screen to show when it may not (decisions/234).
// App.svelte reads it; apiRequest fires AUTH_REQUIRED_EVENT when the daemon answers "sign in
// first" (a session that expired, a password changed elsewhere), which checks again.
import { writable } from 'svelte/store'
import { AUTH_REQUIRED_EVENT, getAuthStatus, type AuthStatus } from '../api/auth.js'

export type AuthGate =
  | { state: 'checking' }
  | { state: 'unreachable' }
  | { state: 'ready'; status: AuthStatus }

export const authGate = writable<AuthGate>({ state: 'checking' })

/**
 * Which screen App.svelte shows. No account yet → the setup page, also on the daemon's machine,
 * which the daemon already lets in; only the mode that skips the login for this machine opens the
 * app without one (the sandbox). Not authorized → the sign-in page.
 */
export function screenFor(gate: AuthGate): 'checking' | 'unreachable' | 'setup' | 'signin' | 'app' {
  if (gate.state !== 'ready') return gate.state
  const st = gate.status
  if (!st.account && st.mode !== 'disabled_for_local') return 'setup'
  if (!st.authorized) return 'signin'
  return 'app'
}

let inFlight: Promise<void> | null = null

/** Asks the daemon again. Calls made while one is running share it. */
export function refreshAuth(): Promise<void> {
  if (!inFlight) {
    inFlight = getAuthStatus()
      .then((status) => authGate.set({ state: 'ready', status }))
      .catch(() => authGate.set({ state: 'unreachable' }))
      .finally(() => {
        inFlight = null
      })
  }
  return inFlight
}

/** Puts a status the daemon just sent (after a sign-in or a setup) without asking again. */
export function setAuthStatus(status: AuthStatus) {
  authGate.set({ state: 'ready', status })
}

if (typeof window !== 'undefined') {
  window.addEventListener(AUTH_REQUIRED_EVENT, () => {
    void refreshAuth()
  })
}
