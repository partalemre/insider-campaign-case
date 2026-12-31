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
export const ROW_OF_STEPS = '.steps'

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

// Starts the sending. When people of the list already had the same message
// (a second run on a database that was kept) it is sent to them again.
export async function approveOn(page: Page) {
  const again = page.getByLabel('Yine de gönder')
  if (await again.isVisible()) await again.check()
  await page.getByRole('button', { name: /mesajı gönder$/ }).click()
  await expect(page.locator('[data-step]')).toHaveAttribute('data-step', 'gonderim')
}

export const numberOn = async (page: Page, name: string) =>
  Number((await page.locator(`[data-test="${name}"]`).innerText()).replace(/\./g, ''))

interface Entry {
  key: string
  channel: string
  to: string
  accepted_at: string
}
export const recordOf = async (request: APIRequestContext, id: number): Promise<Entry[]> =>
  (await request.get(`/ledger/entries.json?tag=${id}`)).json()

// The most entries within any one second, to the nanosecond the record has.
function busiest(entries: Entry[]): number {
  const first = Math.min(...entries.map((one) => Math.floor(Date.parse(one.accepted_at) / 1000)))
  const times = entries
    .map((one) => {
      const part = /\.(\d+)/.exec(one.accepted_at)?.[1] ?? ''
      return (Math.floor(Date.parse(one.accepted_at) / 1000) - first) * 1e9 + Number(part.padEnd(9, '0'))
    })
    .sort((a, b) => a - b)
  let from = 0
  return times.reduce((most, time, to) => {
    while (time - times[from]! >= 1e9) from++
    return Math.max(most, to - from + 1)
  }, 0)
}

// The numbers of the proof card are worked out here once more, from the
// lines of the sending service's record itself, and nobody has two messages.
export async function proofIsTheRecord(page: Page, request: APIRequestContext, id: number) {
  await expect(page.locator('[data-test="proof-agrees"]')).toHaveAttribute('data-agrees', 'true', { timeout: 15_000 })
  const entries = await recordOf(request, id)
  expect(new Set(entries.map((one) => one.key)).size, 'a key came into the record twice').toBe(entries.length)
  for (const channel of ['sms', 'email']) {
    const mine = entries.filter((one) => one.channel === channel)
    const people = new Set(mine.map((one) => one.to)).size
    const total = await numberOn(page, `count-total-${channel}`)
    expect(people, `${channel}: somebody has two messages`).toBe(mine.length)
    expect(await numberOn(page, `count-sent-${channel}`)).toBe(mine.length)
    expect(await numberOn(page, `proof-one-${channel}`)).toBe(people)
    expect(await numberOn(page, `proof-none-${channel}`)).toBe(total - people)
    expect(await numberOn(page, `proof-more-${channel}`)).toBe(0)
    expect(busiest(mine)).toBeLessThanOrEqual(100)
    await expect(page.locator(`[data-test="proof-busiest-${channel}"]`)).toHaveText(`${busiest(mine)} (sınır 100)`)
  }
  await expect(page.locator('[data-test="proof-twice"]')).toHaveText('Kimse aynı kanaldan iki mesaj almadı.')
}
