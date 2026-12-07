import { test as base, expect } from '@playwright/test'

export type { Page } from '@playwright/test'

// The app shows its sign-in gate until /api/v1/auth/status says this browser may use it
// (decisions/234). The smoke tests mock the whole API, so every page starts signed in; a spec that
// tests the gate routes /auth/status again, and the later route wins.
export const test = base.extend<{ signedIn: void }>({
  signedIn: [
    async ({ page }, use) => {
      await page.route('**/api/v1/auth/status', (route) =>
        route.fulfill({
          json: {
            success: true,
            data: {
              enabled: true,
              account: true,
              authorized: true,
              via: 'session',
              username: 'owner',
              mode: 'enabled',
              local: false,
              setup_code_required: false,
            },
            error: null,
          },
        }),
      )
      // A normal run: config.json reads fine, no recovery page (decisions/261).
      await page.route('**/api/v1/recovery', (route) =>
        route.fulfill({ json: { success: true, data: { active: false }, error: null } }),
      )
      await use()
    },
    { auto: true },
  ],
})

export { expect }
