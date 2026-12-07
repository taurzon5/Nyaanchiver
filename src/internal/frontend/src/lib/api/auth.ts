// The app's login (decisions/234). These calls don't go through apiRequest: a wrong password is an
// answer for the form to show, not a failure to toast or to count against the backend's health.
import { API_BASE_URL, ApiError, AUTH_REQUIRED_EVENT } from './client.js'

export { AUTH_REQUIRED_EVENT }

export type AuthMode = 'enabled' | 'disabled_for_local'

export interface AuthStatus {
  /** false only on a daemon without the login (tests) */
  enabled: boolean
  /** the account has been made */
  account: boolean
  /** this browser may use the app: signed in, or this machine in the mode that skips the login */
  authorized: boolean
  via: '' | 'session' | 'api_key' | 'local' | 'internal'
  username?: string
  mode?: AuthMode
  /** the page was opened from the daemon's own machine */
  local: boolean
  /** making the account from here needs the code from the daemon's log */
  setup_code_required: boolean
}

export interface AuthSettings {
  mode: AuthMode
  username?: string
}

async function authFetch<T>(method: string, path: string, body?: unknown): Promise<T> {
  const response = await fetch(`${API_BASE_URL}${path}`, {
    method,
    credentials: 'same-origin',
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  let data: { data?: T; error?: { code?: string; message?: string } } = {}
  try {
    data = await response.json()
  } catch {
    // an empty or non-JSON body: the status says enough
  }
  if (!response.ok) {
    const err = new ApiError(data.error?.message || `HTTP ${response.status}`, data.error?.code ?? 'UNKNOWN', response.status)
    ;(err as ApiError & { retryAfter?: number }).retryAfter = Number(response.headers.get('Retry-After')) || undefined
    throw err
  }
  return data.data as T
}

export const getAuthStatus = () => authFetch<AuthStatus>('GET', '/auth/status')

export const signIn = (username: string, password: string) =>
  authFetch<AuthStatus>('POST', '/auth/login', { username, password })

export const signOut = () => authFetch<{ signed_out: boolean }>('POST', '/auth/logout')

export const setupAccount = (username: string, password: string, setupCode?: string) =>
  authFetch<AuthStatus>('POST', '/auth/setup', { username, password, setup_code: setupCode || undefined })

export const changePassword = (currentPassword: string, newPassword: string) =>
  authFetch<{ changed: boolean }>('PUT', '/auth/password', { current_password: currentPassword, new_password: newPassword })

export const getAuthSettings = () => authFetch<AuthSettings>('GET', '/auth/settings')

export const setAuthMode = (mode: AuthMode) => authFetch<AuthSettings>('PUT', '/auth/settings', { mode })

export const getApiKey = () => authFetch<{ api_key: string }>('GET', '/auth/api-key')

export const regenerateApiKey = () => authFetch<{ api_key: string }>('POST', '/auth/api-key')
