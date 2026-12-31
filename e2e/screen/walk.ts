import { AxeBuilder } from '@axe-core/playwright'
import { expect, type APIRequestContext, type Page } from '@playwright/test'

// What the tests of a step share: a campaign that waits for approval, and
// the checks that hold for every step.

// A new campaign with its texts written, made through the app's own API.
export async function preparedCampaign(request: APIRequestContext, brief: string): Promise<number> {
  const { id } = await (await request.post('/api/campaigns', { data: { brief } })).json()
  const view = async () => (await request.get(`/api/campaigns/${id}`)).json()
  await expect.poll(async () => (await view()).status, { timeout: 30_000 }).toBe('chosen')
  const { version } = await view()
  expect((await request.post(`/api/campaigns/${id}/write`, { data: { version } })).ok()).toBe(true)
  await expect.poll(async () => (await view()).status, { timeout: 30_000 }).toBe('ready')
  return id
}

export async function open(page: Page, id: number, step: string) {
  await page.goto(`/#/kampanya/${id}/${step}`)
  await expect(page.locator('[data-step]')).toHaveAttribute('data-step', step)
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
}

// The row of steps stands above every step and is looked at by a test of its
// own (accessible.spec.ts): what is wrong with it would fail every step.
export const ROW_OF_STEPS = 'header.top'

// Everything axe finds, with all its rules, in the page without the row of
// steps, or only in the part that is named: one line for each rule and place.
export async function violations(page: Page, part?: string): Promise<string[]> {
  const axe = new AxeBuilder({ page })
  const { violations } = await (part ? axe.include(part) : axe.exclude(ROW_OF_STEPS)).analyze()
  return violations.flatMap((one) =>
    one.nodes.map((node) => `${one.id} (${one.impact}): ${node.target.join(' ')}: ${node.failureSummary?.replace(/\s+/g, ' ')}`),
  )
}

// Decisions 13 and 17: one main button, and three words that are ours and
// not the marketer's.
export async function keepsItsPromises(page: Page, where: string) {
  await expect(page.locator('.main'), `${where}: the main button`).toHaveCount(1)
  expect(await page.locator('body').innerText(), `${where}: the words on the screen`).not.toMatch(/provider|email|şablon/i)
}

export async function fitsThePhone(page: Page, where: string) {
  const [wide, room] = await page.evaluate(() => [document.documentElement.scrollWidth, document.documentElement.clientWidth])
  expect(wide, `${where}: the page is wider than the phone`).toBeLessThanOrEqual(room!)
}
