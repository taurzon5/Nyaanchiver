import { test, expect, type Page } from '@playwright/test'
import { setupStatusPageMocks } from './helpers'

// The Filters page (decisions/200): a filter on a list, a field set, saved whole.

async function setup(page: Page): Promise<{ url: string; body: any }[]> {
  await setupStatusPageMocks(page)
  const puts: { url: string; body: any }[] = []
  await page.route('**/api/v1/lists', route =>
    route.fulfill({ json: { success: true, data: [{ id: 'kids', name: 'Kids — dubbed', members: [21] }] } }),
  )
  await page.route('**/api/v1/filters', route =>
    route.fulfill({ json: { success: true, data: [{ id: 'dual', name: 'Dual audio BD', enabled: true, priority: 20, lists: ['kids'] }] } }),
  )
  await page.route('**/api/v1/filters/*', route => {
    const body = route.request().postDataJSON()
    puts.push({ url: route.request().url(), body })
    return route.fulfill({ json: { success: true, data: body } })
  })
  return puts
}

test('sets a field on a filter and saves the whole filter', async ({ page }) => {
  const puts = await setup(page)
  await page.goto('/#/filters')
  const card = page.getByRole('region', { name: 'Dual audio BD' })
  await expect(card.getByRole('checkbox', { name: 'Kids — dubbed' })).toBeChecked()

  await card.getByText('Audio and subtitles').click()
  const match = card.locator('#f-dual-audio_languages-match')
  await match.fill('en')
  await match.press('Enter')
  await card.getByRole('button', { name: 'Save' }).click()
  await expect.poll(() => puts.length).toBe(1)
  expect(puts[0].url).toContain('/api/v1/filters/dual')
  expect(puts[0].body.lists).toEqual(['kids'])
  expect(puts[0].body.audio_languages).toEqual({ match: ['en'], except: [] })
})

test('the filters page does not overflow at phone width', async ({ page }) => {
  await setup(page)
  await page.setViewportSize({ width: 375, height: 800 })
  await page.goto('/#/filters')
  await expect(page.getByRole('region', { name: 'Dual audio BD' })).toBeVisible()
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
})
