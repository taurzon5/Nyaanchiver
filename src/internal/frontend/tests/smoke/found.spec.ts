import { test, expect } from './fixtures'
import { baseConfig, makeStatusResponse, makeTorrentsResponse } from './helpers'

// Found files (decisions/215): files already on disk matched to their Nyaa torrents.

const adopted = {
  id: 'a1',
  path: '/media/old/Frieren stuff/third.mkv',
  size: 367001600,
  folder: '/media/old',
  anime_id: 154587,
  anime_name: 'Frieren',
  state: 'adopted',
  torrent_name: '[Grp] Sousou no Frieren (01-28)',
  torrent_nyaa_id: 77,
  episodes: [3],
  found_at: '2026-12-01T10:00:00Z',
  updated_at: '2026-12-01T10:00:00Z',
}
const unmatched = {
  ...adopted,
  id: 'u1',
  path: '/media/old/misc/clip of something with a very long renamed file name.mkv',
  state: 'unmatched',
  torrent_name: undefined,
  torrent_nyaa_id: undefined,
  episodes: undefined,
  reason: "no torrent of this anime in the stored daily sweeps or Nyaa's english category holds a file of exactly this size and content",
}

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/status', route => route.fulfill({ json: makeStatusResponse('running') }))
  await page.route('**/api/v1/torrents', route => route.fulfill({ json: makeTorrentsResponse([]) }))
  await page.route('**/api/v1/config', route => route.fulfill({ json: baseConfig }))
  await page.route('**/api/v1/reviews', route => route.fulfill({ json: { success: true, data: { held: [] } } }))
  await page.route('**/api/v1/ws', route => route.abort())
})

test('Found files scans a folder, lists what matched and names a torrent', async ({ page }) => {
  let scanBody: unknown = null
  let torrentBody: unknown = null
  await page.route('**/api/v1/found-files', route => route.fulfill({
    json: { success: true, data: { files: [adopted, unmatched], scan: { running: false, added: 2, folder: '/media/old', finished_at: '2026-12-01T10:00:00Z' } } },
  }))
  await page.route('**/api/v1/found-files/scan', async route => {
    scanBody = route.request().postDataJSON()
    await route.fulfill({ status: 202, json: { success: true, data: { running: true, folder: '/media/other', added: 0 } } })
  })
  await page.route('**/api/v1/found-files/u1/torrent', async route => {
    torrentBody = route.request().postDataJSON()
    await route.fulfill({ json: { success: true, data: { ...unmatched, state: 'waiting', nyaa_id: 123 } } })
  })
  await page.goto('/#/found')

  await expect(page.getByRole('heading', { name: 'Found files' })).toBeVisible()
  await expect(page.getByText('third.mkv')).toBeVisible()
  await expect(page.getByText('Torrent: [Grp] Sousou no Frieren (01-28)')).toBeVisible()
  await expect(page.getByTestId('found-reason')).toContainText('exactly this size')
  await page.screenshot({ path: 'test-results/found-page.png', fullPage: true })

  await page.getByLabel('Folder to scan').fill('/media/other')
  await page.getByRole('button', { name: 'Scan', exact: true }).click()
  await expect.poll(() => scanBody).toEqual({ folder: '/media/other' })

  await page.getByRole('button', { name: 'Name torrent' }).click()
  await page.getByLabel('Nyaa id or address').fill('https://nyaa.si/view/123')
  await page.getByTestId('found-torrent-form').getByRole('button', { name: 'Name torrent' }).click()
  await expect.poll(() => torrentBody).toEqual({ nyaa: 'https://nyaa.si/view/123' })
})

test('Found files fits a phone screen', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 720 })
  await page.route('**/api/v1/found-files', route => route.fulfill({
    json: { success: true, data: { files: [adopted, unmatched], scan: { running: false, added: 2 } } },
  }))
  await page.goto('/#/found')
  await expect(page.getByText('third.mkv')).toBeVisible()
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
  await page.screenshot({ path: 'test-results/found-page-phone.png', fullPage: true })
})
