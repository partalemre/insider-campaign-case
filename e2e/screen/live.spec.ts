import { expect, test, type Locator, type Page } from '@playwright/test'
import { fitsThePhone, keepsItsPromises, open, preparedCampaign, violations } from './walk'

// The sending step, and the way to it with the keyboard. The server, the
// worker and the provider are real. What it shows while the provider has a
// fault is in e2e/alone: a fault meets the campaigns of every other test.

const stage = (page: Page) => page.locator('[data-step]')
const hook = (page: Page, name: string) => page.locator(`[data-test="${name}"]`)
const approve = (page: Page) => page.getByRole('button', { name: /mesajı gönder$/ })

test('the finished sending: axe finds nothing, it fits a phone, and it keeps its promises', async ({ page, request }) => {
  test.setTimeout(120_000)
  await page.setViewportSize({ width: 1440, height: 790 })
  await open(page, await preparedCampaign(request, "Ankara'daki kadınlara %23 indirimi duyur."), 'onay')
  await approve(page).click()
  await expect(stage(page)).toHaveAttribute('data-status', 'done', { timeout: 60_000 })
  expect(await violations(page)).toEqual([])
  await page.setViewportSize({ width: 375, height: 812 })
  expect(await violations(page)).toEqual([])
  await fitsThePhone(page, 'the finished sending')
  await keepsItsPromises(page, 'the finished sending')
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
