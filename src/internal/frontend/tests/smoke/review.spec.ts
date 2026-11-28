import { test, expect } from '@playwright/test'
import { baseConfig, makeStatusResponse, makeTorrentsResponse } from './helpers'

// Releases held for review (decisions/172) and an anime's names to match (decisions/173).

const held = {
  id: '20605-1234567',
  anime_id: 20605,
  anime_name: 'Tokyo Ghoul',
  name: '[HorribleSubs] Tokyo Ghoul re - 05 [1080p].mkv',
  title: 'Tokyo Ghoul re',
  magnet: 'magnet:?xt=urn:btih:1234',
  detail_url: 'https://nyaa.si/view/1234567',
  size: 524288000,
  seeders: 42,
  episodes: [5],
  held_at: '2026-11-27T20:00:00Z',
}

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/status', route => route.fulfill({ json: makeStatusResponse('running') }))
  await page.route('**/api/v1/torrents', route => route.fulfill({ json: makeTorrentsResponse([]) }))
  await page.route('**/api/v1/config', route => route.fulfill({ json: baseConfig }))
  await page.route('**/api/v1/ws', route => route.abort())
})

test('To review lists a held release, badges the rail, and rejects by title', async ({ page }) => {
  let rejectBody: unknown = null
  await page.route('**/api/v1/reviews', route => route.fulfill({ json: { success: true, data: { held: [held] } } }))
  await page.route('**/api/v1/reviews/*/reject', async route => {
    rejectBody = route.request().postDataJSON()
    await route.fulfill({ json: { success: true, data: { removed: 1 } } })
  })
  await page.goto('/#/review')

  await expect(page.getByRole('heading', { name: 'To review' })).toBeVisible()
  await expect(page.getByText(held.name)).toBeVisible()
  await expect(page.getByTestId('review-badge')).toHaveText('1')
  await page.screenshot({ path: 'test-results/review-page.png', fullPage: true })

  await page.getByRole('button', { name: 'Reject' }).click()
  await page.getByText('Never hold a release titled "Tokyo Ghoul re" again for this anime').click()
  await page.screenshot({ path: 'test-results/review-reject-dialog.png' })
  await page.getByRole('dialog').getByRole('button', { name: 'Reject' }).click()
  await expect.poll(() => rejectBody).toEqual({ remember_release: true, remember_title: true })
})

test('the anime page shows its held release, names to match and rejections', async ({ page }) => {
  await page.route('**/api/v1/animes', route => route.fulfill({ json: { success: true, data: [] } }))
  await page.route('**/api/v1/last-check', route => route.fulfill({
    json: { success: true, data: { finished_at: '0001-01-01T00:00:00Z', pass_error: '', problems: [], limits: [] }, error: null },
  }))
  await page.route('**/api/v1/animes/20605/episodes', route => route.fulfill({
    json: { success: true, data: { anime_id: 20605, total_episodes: 12, progress: 0, status: 'CURRENT', cover_image: null, episodes: [] } },
  }))
  await page.route('**/api/v1/reviews?anime=20605', route => route.fulfill({
    json: { success: true, data: { held: [held], rejected: [{ anime_id: 20605, title: 'Tokyo Ghoul Jack', at: '2026-11-27T19:00:00Z' }] } },
  }))
  await page.route('**/api/v1/reviews', route => route.fulfill({ json: { success: true, data: { held: [held] } } }))
  await page.route('**/api/v1/animes/20605/aliases', route => route.fulfill({
    json: { success: true, data: { aliases: [{ name: 'Tokyo Kushu', at: '2026-11-27T19:00:00Z' }], typed_aliases: true } },
  }))
  await page.goto('/#/status/20605')

  const panel = page.getByTestId('anime-review-panel')
  await expect(panel.getByText('1 release to review')).toBeVisible()
  await expect(panel.getByText('Tokyo Kushu')).toBeVisible()
  await expect(panel.getByLabel('Another name to match')).toBeVisible()
  await expect(panel.getByText('Every release titled "Tokyo Ghoul Jack"')).toBeVisible()
  await panel.screenshot({ path: 'test-results/anime-review-panel.png' })
})
