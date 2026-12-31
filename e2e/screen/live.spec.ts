import { expect, test, type Locator, type Page } from '@playwright/test'
import { fitsThePhone, keepsItsPromises, open, preparedCampaign, violations } from './walk'

// The sending step while messages go out. The server, the worker and the
// provider are real, and so is the fault: a button of the provider's own
// panel, pressed through the app's address. A fault meets every campaign
// that is being sent at that moment, so it is on as shortly as possible.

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

test('the finished sending: axe finds nothing on a laptop and on a phone', async ({ page, request }) => {
  test.setTimeout(120_000)
  await page.setViewportSize({ width: 1440, height: 790 })
  await open(page, await preparedCampaign(request, "Ankara'daki kadınlara %23 indirimi duyur."), 'onay')
  await approve(page).click()
  await expect(stage(page)).toHaveAttribute('data-status', 'done', { timeout: 60_000 })
  expect(await violations(page)).toEqual([])
  await page.setViewportSize({ width: 375, height: 812 })
  expect(await violations(page)).toEqual([])
})

test('when no news comes the old numbers stay, are said to be old, and are right again when it does', async ({ page, request }) => {
  test.setTimeout(120_000)
  const id = await preparedCampaign(request, "İzmir'deki kadınlara %24 indirimi duyur.")
  // The live view of this page is cut; everything else reaches the server.
  await page.route('**/events', (route) => route.abort())
  await open(page, id, 'onay')
  await approve(page).click()
  await expect(stage(page)).toHaveAttribute('data-status', 'sending')
  const sent = await hook(page, 'count-sent-sms').innerText()
  await expect(hook(page, 'stale')).toHaveCount(0)
  await expect(hook(page, 'stale')).toContainText('eski olabilir', { timeout: 15_000 })
  await expect(page.locator('.lanes')).toHaveClass(/stale/)
  await expect(hook(page, 'count-sent-sms')).toHaveText(sent)
  await expect(hook(page, 'time-left-sms')).toHaveCount(0)
  await expect(hook(page, 'time-left-email')).toHaveCount(0)
  expect(await violations(page)).toEqual([])

  // The browser connects again by itself.
  await page.unroute('**/events')
  await expect(hook(page, 'stale')).toHaveCount(0, { timeout: 30_000 })
  await expect(stage(page)).toHaveAttribute('data-status', 'done', { timeout: 60_000 })
  await expect(page.locator('.lanes')).not.toHaveClass(/stale/)
})

test('the whole flow, from the brief to the finished sending, with the keyboard only', async ({ page }) => {
  test.setTimeout(150_000)
  // Walks with Tab, as a person does, until the focus is there.
  const tabTo = async (to: Locator, name: string) => {
    await expect(to, name).toBeEnabled({ timeout: 30_000 })
    for (let presses = 0; presses < 80; presses++) {
      if (await to.evaluate((element) => element === document.activeElement)) return
      await page.keyboard.press('Tab')
    }
    throw new Error(`Tab does not reach ${name}`)
  }
  const button = (name: string | RegExp) => page.getByRole('button', { name })

  await page.goto('/')
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  await tabTo(page.getByLabel('İsteğin'), 'the brief')
  await page.keyboard.type("Bursa'daki kadınlara %25 indirimi duyur.")
  await tabTo(button('Hazırla'), 'Hazırla')
  await page.keyboard.press('Enter')
  await expect(stage(page)).toHaveAttribute('data-status', 'chosen', { timeout: 30_000 })
  await tabTo(button('Mesajlara geç'), 'Mesajlara geç')
  await page.keyboard.press('Enter')
  await expect(stage(page)).toHaveAttribute('data-step', 'mesajlar')
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })
  await tabTo(button('Son kontrole geç'), 'Son kontrole geç')
  await page.keyboard.press('Enter')
  await expect(stage(page)).toHaveAttribute('data-step', 'onay')
  await tabTo(approve(page), 'the approval')
  await page.keyboard.press('Space')
  await expect(stage(page)).toHaveAttribute('data-step', 'gonderim')
  // A new step begins at its heading.
  await expect(page.getByRole('heading', { level: 1 })).toBeFocused()
  await expect(stage(page)).toHaveAttribute('data-status', 'done', { timeout: 60_000 })
  await tabTo(button('Yeni kampanya').last(), 'the next campaign')
  await page.keyboard.press('Enter')
  await expect(stage(page)).toHaveAttribute('data-step', 'istek')
})

// Composer.vue gives the focus to the heading as soon as the step changes.
// After "Hazırla" the new campaign has not been read yet, so there is no
// heading to take it, and the focus falls back to the top of the page.
test.fixme('after "Hazırla" the heading of the audience has the focus', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('İsteğin').fill("Bursa'daki kadınlara %26 indirimi duyur.")
  await page.getByRole('button', { name: 'Hazırla' }).press('Enter')
  await expect(stage(page)).toHaveAttribute('data-status', 'chosen', { timeout: 30_000 })
  await expect(page.getByRole('heading', { level: 1 })).toBeFocused()
})
