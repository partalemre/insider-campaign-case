import { expect, test, type Page } from '@playwright/test'

// A second text for an A/B test, from the messages step to the provider's
// ledger. The server, the worker, the provider and the mock LLM are real.

test.use({ viewport: { width: 1440, height: 900 } })

// Its own promise: no other test sends this text.
const BRIEF = "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %35 indirim hatırlatması gönder."

const sms = (page: Page) => page.locator('[data-test="sms"]')
const foot = (page: Page) => page.locator('[data-test="stops"]')
const numbers = async (page: Page, name: string) =>
  ((await page.locator(`[data-test="${name}"]`).innerText()).match(/[\d.]+(?= (?:SMS|e-posta|kişisi))/g) ?? []).map((n) => Number(n.replace('.', '')))
const fits = async (page: Page) => expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)

test('half of the list gets a second text, the two are read before they are approved, and the ledger has what was read', async ({ page, request }) => {
  test.setTimeout(120_000)
  await page.goto('/')
  await page.getByLabel('İsteğin').fill(BRIEF)
  await page.getByRole('button', { name: 'Hazırla' }).click()
  await expect(page.locator('[data-step]')).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })
  const first = await sms(page).innerText()

  // Nothing about a second text but the button that asks for one.
  await expect(page.locator('[data-test="second"]')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Son kontrole geç' })).toBeEnabled()
  await page.locator('[data-test="try-second"]').click()
  // It is on the screen as soon as it is written, with its half of the people.
  const choice = page.locator('[data-test="second"]')
  await expect(choice.getByLabel('B metni')).toBeChecked()
  const second = await sms(page).innerText()
  expect(second).not.toBe(first)
  expect(second).toContain('%35 indirim')
  await expect(sms(page).locator('.claim')).toHaveText('%35 indirim')
  await expect(page.locator('[data-test="no-winner"]')).toContainText('ölçmüyoruz')
  const [smsA, emailA] = await numbers(page, 'share-first')
  const [smsB, emailB] = await numbers(page, 'share-second')
  expect(Math.abs(smsA! - smsB!)).toBeLessThanOrEqual(2)
  expect(Math.abs(emailA! - emailB!)).toBeLessThanOrEqual(2)
  await page.setViewportSize({ width: 390, height: 844 })
  await fits(page)
  await page.setViewportSize({ width: 1440, height: 900 })

  // After a reload it has to be read again before the way on.
  const messages = page.url()
  await page.goto(messages.replace('/mesajlar', '/onay'))
  await page.reload()
  await expect(page.locator('[data-test="nobody"]')).toContainText('B metnini henüz okumadın')
  await expect(page.locator('.actions .main')).toBeDisabled()
  await page.goto(messages)
  await expect(sms(page)).toHaveText(first)
  await page.locator('[data-test="to-second"]').click()
  await expect(sms(page)).toHaveText(second)
  await expect(page.getByRole('button', { name: 'Son kontrole geç' })).toBeEnabled()

  // Another first text leaves the second behind, and the way on closes.
  await choice.getByLabel('A metni').check()
  await expect(sms(page)).toHaveText(first)
  const card = page.locator('[data-test="checked-sms"]')
  await card.getByRole('button', { name: 'Metni düzenle' }).click()
  const mine = 'Merhaba {{first_name}}, sepetin için %35 indirim.'
  await page.getByLabel('SMS metni').fill(mine)
  await card.getByRole('button', { name: 'Kaydet' }).click()
  await expect(page.locator('[data-test="second-problem"]')).toContainText('A metni değişti')
  await expect(foot(page)).toContainText('birbirine uymuyor')
  await expect(page.getByRole('button', { name: 'Son kontrole geç' })).toBeDisabled()
  // The approval, reached by its address, is closed as well.
  await page.goto(messages.replace('/mesajlar', '/onay'))
  await expect(page.locator('[data-test="nobody"]')).toContainText('A metni değişti')
  await expect(page.locator('.actions .main')).toBeDisabled()
  await page.goto(messages)
  await choice.getByRole('button', { name: 'B böyle kalsın' }).click()
  await expect(page.locator('[data-test="second-problem"]')).toHaveCount(0)

  // A wish about the second changes the second only.
  await choice.getByLabel('B metni').check()
  await card.getByRole('button', { name: 'Ne değişsin?' }).click()
  await page.getByLabel('Ne değişsin?').fill('daha samimi')
  await page.getByLabel('Ne değişsin?').press('Enter')
  await expect(card.getByRole('button', { name: 'Eskiye dön' })).toBeVisible()
  await expect(sms(page)).not.toHaveText(second)
  const warmer = await sms(page).innerText()
  await choice.getByLabel('A metni').check()
  await expect(sms(page)).toHaveText('Merhaba Ece, sepetin için %35 indirim.')
  await expect(card.getByRole('button', { name: 'Eskiye dön' })).toHaveCount(0)

  // The approval shows both and how many people get each.
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  expect(await numbers(page, 'halves-sms')).toEqual([smsA, smsB])
  expect(await numbers(page, 'halves-email')).toEqual([emailA, emailB])
  await expect(page.locator('[data-test="second-sms"]')).toContainText(warmer)
  await page.setViewportSize({ width: 390, height: 844 })
  await fits(page)
  await page.setViewportSize({ width: 1440, height: 900 })
  // On a database where this test ran before, they had the same messages.
  const again = page.getByLabel('Yine de gönder')
  if (await again.isVisible()) await again.check()
  await page.locator('.actions .main').click()
  await expect(page.locator('[data-step]')).toHaveAttribute('data-status', 'done', { timeout: 40_000 })

  // The provider got each text as often as the approval said, and nothing else.
  const id = page.url().match(/kampanya\/(\d+)/)![1]!
  const entries: { channel: string; to: string; body: string }[] = await (await request.get(`/ledger/entries.json?tag=${id}`)).json()
  const bodies = entries.filter((one) => one.channel === 'sms').map((one) => one.body)
  const isFirst = (body: string) => /^Merhaba( [^,\n]+)?, sepetin için %35 indirim\.\n/.test(body)
  const isSecond = (body: string) => body.includes(warmer.replace(/^[^,]*,/, ''))
  expect(bodies.filter(isFirst).length).toBe(smsA)
  expect(bodies.filter(isSecond).length).toBe(smsB)
  expect(bodies.length).toBe(smsA! + smsB!)
  const ledger = await (await request.get(`/ledger.json?tag=${id}`)).json()
  expect(ledger).toEqual({ accepted: entries.length, sms: smsA! + smsB!, email: emailA! + emailB!, keys: entries.length, repeated_keys: 0 })

  // The person behind a dot is shown the text they got.
  await page.goto(messages)
  await page.locator('[data-dots]').focus()
  await page.keyboard.press('Home')
  const got = entries.find((one) => one.to === '+905550000001')!.body
  await expect(choice.getByLabel(isFirst(got) ? 'A metni' : 'B metni')).toBeChecked()
  await expect(sms(page)).toHaveText(got.split('\n')[0]!)
})
