import { test, expect, type Page } from './fixtures'
import { baseConfig } from './helpers.js'

/**
 * The built-in updater (decisions/280): the badge next to the version opens the update dialog, and
 * Configuration → General has the same panel. "Update now" asks first, with the version and its
 * release notes, then posts the request. The daemon side is mocked: GET /update answers what the
 * test sets, POST /update is recorded.
 */

const updateStatus = {
  current: '1.0.0',
  latest: '1.1.0',
  latest_url: 'https://github.com/taurzon5/Nyaanchiver/releases/tag/v1.1.0',
  channel: 'stable',
  channel_setting: '',
  auto_update: false,
  check_for_updates: true,
  can_update: true,
  mode: 'system',
  state: 'idle',
  last_result: null,
}

async function mockDaemon(page: Page, status: Record<string, unknown> = updateStatus) {
  await page.route('**/api/v1/config', (route) => route.fulfill({ json: baseConfig }))
  await page.route('**/api/v1/status', (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          status: 'running',
          last_check: '2026-01-01T00:00:00Z',
          has_error: false,
          version: '1.0.0',
          latest_version: status.latest,
          latest_version_url: status.latest_url,
        },
      },
    }),
  )
  await page.route('**/api/v1/ws', (route) => route.abort())
  await page.route('**/api/v1/logs**', (route) => route.fulfill({ json: { success: true, data: { lines: [] } } }))
  const posted: Array<unknown> = []
  await page.route('**/api/v1/update', async (route) => {
    if (route.request().method() === 'POST') {
      posted.push(route.request().postDataJSON())
      await route.fulfill({
        status: 202,
        json: { success: true, data: { state: 'requested', tag: 'v1.1.0', release_url: 'https://github.com/taurzon5/Nyaanchiver/releases/tag/v1.1.0' } },
      })
      return
    }
    await route.fulfill({ json: { success: true, data: status } })
  })
  return posted
}

test('the badge opens the update dialog, which asks first and then requests the update', async ({ page }) => {
  const posted = await mockDaemon(page)
  await page.goto('/#/config')
  await page.getByRole('button', { name: /v1\.1\.0 available/i }).click()

  const dialog = page.getByRole('dialog', { name: /update nyaanchiver/i })
  await expect(dialog.getByText(/installed: v1\.0\.0/i)).toBeVisible()
  await expect(dialog.getByText(/newest on the stable channel: v1\.1\.0/i)).toBeVisible()
  await expect(dialog.getByLabel(/update channel/i)).toHaveValue('')

  await dialog.getByRole('button', { name: /update now/i }).click()
  const confirm = page.getByRole('dialog', { name: /update to v1\.1\.0\?/i })
  await expect(confirm).toContainText(/backs up your settings/i)
  await expect(confirm.getByRole('link', { name: /release notes/i })).toHaveAttribute(
    'href',
    'https://github.com/taurzon5/Nyaanchiver/releases/tag/v1.1.0',
  )
  expect(posted).toHaveLength(0)
  await confirm.getByRole('button', { name: /update now/i }).click()

  await expect(dialog.getByText(/asked for v1\.1\.0/i)).toBeVisible()
  expect(posted).toEqual([{ version: '1.1.0' }])
})

test('Configuration → General holds the update settings and the panel, which explains when it cannot update', async ({ page }) => {
  await mockDaemon(page, {
    ...updateStatus,
    can_update: false,
    mode: undefined,
    why_not: 'This runs in a container: update its image instead. In the folder of your docker-compose.yml: docker compose pull, then docker compose up -d.',
    why_not_code: 'docker',
  })
  await page.goto('/#/config?group=general')
  await expect(page.getByLabel(/update channel/i)).toBeVisible()
  await expect(page.getByLabel(/update automatically/i)).toBeVisible()
  const panel = page.getByTestId('config-update')
  await expect(panel.getByText(/docker compose pull/)).toBeVisible()
  await expect(panel.getByRole('button', { name: /update now/i })).toHaveCount(0)
})
