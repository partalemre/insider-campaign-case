import { expect, test, type Page } from '@playwright/test'
import { fitsThePhone, keepsItsPromises, open, preparedCampaign, violations } from '../screen/walk'

// The sending step while the provider has a fault. The fault is real: a
// button of the provider's own panel, pressed through the app's address. It
// closes the channels for every campaign that is being sent at that moment,
// and tests that run beside it wait too long and fail. So this folder is run
// by itself (E2E_DIR=./alone), never together with e2e/screen.

const stage = (page: Page) => page.locator('[data-step]')
const hook = (page: Page, name: string) => page.locator(`[data-test="${name}"]`)
const approve = (page: Page) => page.getByRole('button', { name: /mesajı gönder$/ })

test('a channel that waits says why, and the campaign finishes when the fault is over', async ({ page, request }) => {
  test.setTimeout(150_000)
  await page.setViewportSize({ width: 1440, height: 790 })
  const id = await preparedCampaign(request, "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %22 indirim hatırlatması gönder.")
  await open(page, id, 'onay')

  // Every state of the two lanes that the screen shows is written down, to
  // look at the numbers afterwards; and the fastest second it named.
  await page.evaluate(() => {
    const seen = ((window as unknown as { seen: string[] }).seen = [] as string[])
    const text = (name: string) => document.querySelector(`[data-test="${name}"]`)?.textContent?.trim() ?? ''
    new MutationObserver(() => {
      for (const channel of ['sms', 'email']) {
        if (!text(`count-total-${channel}`)) continue
        const now = ['count-sent', 'count-total', 'lane-note', 'speed', 'time-left'].map((name) => text(`${name}-${channel}`)).join('|')
        if (!seen.includes(now)) seen.push(now)
      }
    }).observe(document.body, { subtree: true, childList: true, characterData: true })
  })

  const press = async (fault: string) => expect((await request.post('/ledger/faults', { form: { fault } })).ok()).toBe(true)
  await press('429')
  try {
    await approve(page).click()
    await expect(stage(page)).toHaveAttribute('data-step', 'gonderim')
    for (const channel of ['sms', 'email']) {
      await expect(hook(page, `waiting-${channel}`)).toHaveAttribute('data-why', 'asked', { timeout: 15_000 })
      await expect(hook(page, `waiting-${channel}`)).toContainText('Gönderim servisi biraz beklememizi istedi.')
      await expect(hook(page, `time-left-${channel}`)).toHaveText('Kalan süre şu an söylenemiyor.')
      await expect(hook(page, `reasons-${channel}`)).toContainText('gönderim servisi beklememizi istedi')
    }
    await expect(page.getByRole('heading', { name: 'Gönderim bekliyor' })).toBeVisible()
    await expect(hook(page, 'announcement')).toHaveText('SMS bekliyor: gönderim servisi istedi. E-posta bekliyor: gönderim servisi istedi.')
    expect(await violations(page)).toEqual([])
    await keepsItsPromises(page, 'the live sending')
    await page.setViewportSize({ width: 375, height: 812 })
    await fitsThePhone(page, 'the live sending')
  } finally {
    await press('normal')
  }

  await expect(stage(page)).toHaveAttribute('data-status', 'done', { timeout: 60_000 })
  await expect(page.getByRole('heading', { name: 'Gönderim bitti' })).toBeVisible()
  await expect(hook(page, 'announcement')).toHaveText('Gönderim bitti.')
  for (const channel of ['sms', 'email']) {
    await expect(hook(page, `waiting-${channel}`)).toHaveCount(0)
    await expect(hook(page, `lane-note-${channel}`)).toHaveText('Hepsi gönderildi.')
  }
  await fitsThePhone(page, 'the finished sending')
  await keepsItsPromises(page, 'the finished sending')

  // In every view the screen showed, the numbers of a lane add up to its total.
  const seen: string[] = await page.evaluate(() => (window as unknown as { seen: string[] }).seen)
  const number = (text: string) => Number(text.replace(/\./g, ''))
  const waited = seen.filter((one) => one.includes('Sırada'))
  expect(waited.length).toBeGreaterThan(0)
  for (const one of seen) {
    const [sent, total, note] = one.split('|')
    const rest = [...note!.matchAll(/: ([\d.]+)/g)].reduce((sum, found) => sum + number(found[1]!), 0)
    expect(number(sent!) + rest, one).toBe(number(total!))
  }
  // The speed was shown, and never above the limit.
  const speeds = seen.map((one) => number(/Son saniyede ([\d.]+)/.exec(one)?.[1] ?? '0'))
  expect(Math.max(...speeds)).toBeGreaterThan(0)
  expect(Math.max(...speeds)).toBeLessThanOrEqual(100)
  // Nobody got a message twice.
  const ledger = await (await request.get(`/ledger.json?tag=${id}`)).json()
  expect(ledger.repeated_keys).toBe(0)
})
