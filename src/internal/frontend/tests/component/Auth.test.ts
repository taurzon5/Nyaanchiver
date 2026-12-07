import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import { get } from 'svelte/store'
import SignIn from '../../src/components/auth/SignIn.svelte'
import Setup from '../../src/components/auth/Setup.svelte'
import * as auth from '../../src/lib/api/auth.js'
import { ApiError } from '../../src/lib/api/client.js'
import { authGate } from '../../src/lib/stores/auth.js'

vi.mock('../../src/lib/api/auth.js', () => ({
  signIn: vi.fn(),
  setupAccount: vi.fn(),
  getAuthStatus: vi.fn(),
  AUTH_REQUIRED_EVENT: 'nyaanchiver:auth-required',
}))

const signedIn: auth.AuthStatus = {
  enabled: true,
  account: true,
  authorized: true,
  via: 'session',
  username: 'owner',
  mode: 'enabled',
  local: false,
  setup_code_required: false,
}

beforeEach(() => {
  vi.clearAllMocks()
  authGate.set({ state: 'checking' })
})

async function fill(label: RegExp, value: string) {
  await fireEvent.input(screen.getByLabelText(label), { target: { value } })
}

describe('sign-in page (decisions/234)', () => {
  it('signs in and opens the app', async () => {
    vi.mocked(auth.signIn).mockResolvedValue(signedIn)
    render(SignIn)
    await fill(/^username$/i, 'owner')
    await fill(/^password$/i, 'correct horse')
    await fireEvent.submit(screen.getByTestId('signin-form'))
    await waitFor(() => expect(get(authGate)).toEqual({ state: 'ready', status: signedIn }))
    expect(auth.signIn).toHaveBeenCalledWith('owner', 'correct horse')
  })

  it('says the password is wrong, and empties it', async () => {
    vi.mocked(auth.signIn).mockRejectedValue(new ApiError('Wrong username or password.', 'INVALID_CREDENTIALS', 401))
    render(SignIn)
    await fill(/^username$/i, 'owner')
    await fill(/^password$/i, 'wrong')
    await fireEvent.submit(screen.getByTestId('signin-form'))
    await screen.findByRole('alert')
    expect(screen.getByRole('alert').textContent).toMatch(/wrong username or password/i)
    expect((screen.getByLabelText(/^password$/i) as HTMLInputElement).value).toBe('')
    expect(get(authGate).state).toBe('checking')
  })

  it('says how long to wait when throttled', async () => {
    const err = new ApiError('Too many', 'TOO_MANY_ATTEMPTS', 429) as ApiError & { retryAfter?: number }
    err.retryAfter = 60
    vi.mocked(auth.signIn).mockRejectedValue(err)
    render(SignIn)
    await fill(/^username$/i, 'owner')
    await fill(/^password$/i, 'guess')
    await fireEvent.submit(screen.getByTestId('signin-form'))
    expect((await screen.findByRole('alert')).textContent).toMatch(/60 seconds/)
  })
})

describe('account setup page (decisions/234)', () => {
  it('asks for the setup code only away from the daemon\'s machine', async () => {
    const { unmount } = render(Setup, { codeRequired: false })
    expect(screen.queryByLabelText(/setup code/i)).toBeNull()
    unmount()
    render(Setup, { codeRequired: true })
    expect(screen.getByLabelText(/setup code/i)).toBeTruthy()
  })

  it('refuses passwords that differ, then makes the account', async () => {
    vi.mocked(auth.setupAccount).mockResolvedValue(signedIn)
    render(Setup, { codeRequired: true })
    await fill(/setup code/i, 'ABCD-EFGH')
    await fill(/^username$/i, 'owner')
    await fill(/^password$/i, 'correct horse')
    await fill(/confirm password/i, 'correct hors')
    expect(screen.getByText(/don't match/i)).toBeTruthy()
    expect((screen.getByRole('button', { name: /create account/i }) as HTMLButtonElement).disabled).toBe(true)
    await fill(/confirm password/i, 'correct horse')
    await fireEvent.submit(screen.getByTestId('setup-form'))
    await waitFor(() => expect(get(authGate)).toEqual({ state: 'ready', status: signedIn }))
    expect(auth.setupAccount).toHaveBeenCalledWith('owner', 'correct horse', 'ABCD-EFGH')
  })

  it('says the setup code is wrong', async () => {
    vi.mocked(auth.setupAccount).mockRejectedValue(new ApiError('Wrong setup code.', 'INVALID_SETUP_CODE', 403))
    render(Setup, { codeRequired: true })
    await fill(/setup code/i, 'NOPE-NOPE')
    await fill(/^username$/i, 'owner')
    await fill(/^password$/i, 'correct horse')
    await fill(/confirm password/i, 'correct horse')
    await fireEvent.submit(screen.getByTestId('setup-form'))
    expect((await screen.findByRole('alert')).textContent).toMatch(/wrong setup code/i)
  })
})
