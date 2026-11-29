import { test, expect, type Page } from '@playwright/test'
import { baseConfig, setupStatusPageMocks } from './helpers'

// The Lists page (decisions/199): a list's sources, picked anime and exceptions, saved whole.

const kids = {
  id: 'kids',
  name: 'Kids — dubbed',
  sources: [{ account: 'anilist:me', status: 'CURRENT' }, { added_by_hand: true }],
  anime: [21],
  members: [21],
}

async function setup(page: Page): Promise<{ url: string; body: any }[]> {
  await setupStatusPageMocks(page)
  const puts: { url: string; body: any }[] = []
  await page.route('**/api/v1/config', route =>
    route.fulfill({ json: { success: true, data: { ...baseConfig.data, anilist_usernames: ['me'], download_statuses: ['CURRENT'] } } }),
  )
  await page.route('**/api/v1/lists', route => route.fulfill({ json: { success: true, data: [kids] } }))
  await page.route('**/api/v1/lists/*', route => {
    const body = route.request().postDataJSON()
    puts.push({ url: route.request().url(), body })
    return route.fulfill({ json: { success: true, data: { ...body, members: [21] } } })
  })
  return puts
}

test('adds a source to a list and saves the whole list', async ({ page }) => {
  const puts = await setup(page)
  await page.goto('/#/lists')
  const card = page.getByRole('region', { name: 'Kids — dubbed' })
  await expect(card.getByText('anilist:me: Watching')).toBeVisible()
  await expect(card.getByRole('listitem').filter({ hasText: 'Anime added by hand' })).toBeVisible()

  await card.getByLabel('Status').selectOption('REPEATING')
  await card.getByRole('button', { name: 'Add source' }).click()
  await expect.poll(() => puts.length).toBe(1)
  expect(puts[0].url).toContain('/api/v1/lists/kids')
  expect(puts[0].body.sources).toEqual([{ account: 'anilist:me', status: 'CURRENT' }, { added_by_hand: true }, { account: 'anilist:me', status: 'REPEATING' }])
  expect(puts[0].body.anime).toEqual([21])
})

test('the lists page does not overflow at phone width', async ({ page }) => {
  await setup(page)
  await page.setViewportSize({ width: 375, height: 800 })
  await page.goto('/#/lists')
  await expect(page.getByRole('region', { name: 'Kids — dubbed' })).toBeVisible()
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
})
