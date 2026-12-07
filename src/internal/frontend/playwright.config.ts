import { defineConfig, devices } from '@playwright/test'

export default defineConfig({
  testDir: './tests/smoke',
  timeout: 30_000,
  use: {
    baseURL: 'http://localhost:5174',
  },
  projects: [
    // Firefox only: never Chrome or its engine on the user's machine (decisions/157).
    { name: 'firefox', use: { ...devices['Desktop Firefox'] } },
  ],
  // Its own port and a dead API target: the dev server proxies /api to a daemon (decisions/234),
  // and a request a spec doesn't mock must never reach a real one on 8091. A `bun run dev` already
  // running on 5173 is never reused for that reason.
  webServer: {
    command: 'bun run dev',
    port: 5174,
    env: { VITE_PORT: '5174', VITE_DAEMON_URL: 'http://127.0.0.1:9' },
    reuseExistingServer: !process.env.CI,
  },
})
