import { expect, test, type Page } from '@playwright/test'

// The sample brief of the case.
const BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

// The screen writes numbers the Turkish way: 4.212.
async function numberIn(page: Page, hook: string): Promise<number> {
  return Number((await page.locator(`[data-test="${hook}"]`).innerText()).replace(/\./g, ''))
}

// Nothing here is faked: the page talks to the real server, which asks the
// mock LLM, and the messages go through the real worker to the mock provider.
test('a brief goes all the way to "done", and the provider got exactly what the screen says', async ({ page, request }) => {
  // Two waits of up to 20 seconds each: preparing, then sending.
  test.setTimeout(60_000)
  await page.goto('/')
  // Who writes the texts is said before anything is written.
  await expect(page.getByText('Claude bağlı değil.')).toBeVisible()
  await page.getByLabel('İsteğin').fill(BRIEF)
  await page.getByRole('button', { name: 'Kitleyi ve mesajları hazırla' }).click()

  // Prepared on the server: who it goes to, and the two texts.
  const campaign = page.locator('[data-status]')
  await expect(campaign).toHaveAttribute('data-status', 'ready', { timeout: 20_000 })
  const sms = await numberIn(page, 'recipients-sms')
  const email = await numberIn(page, 'recipients-email')
  expect(await numberIn(page, 'matching')).toBeGreaterThanOrEqual(Math.max(sms, email))
  expect(sms).toBeGreaterThan(0)
  expect(email).toBeGreaterThan(0)
  await expect(page.getByText('Alışverişini tamamlarsan %30 indirim senin.')).toBeVisible()
  await expect(page.getByText('Sepetindeki ürünler için %30 indirim')).toBeVisible()
  // Each rule shows the words of the brief it came from.
  await expect(page.getByText('Son 30 günde hiç sipariş vermedi')).toBeVisible()

  // The campaign lives on the server: a reload shows it where it is.
  const id = page.url().match(/kampanya\/(\d+)/)![1]
  await page.reload()
  await expect(campaign).toHaveAttribute('data-status', 'ready')
  expect(await numberIn(page, 'recipients-sms')).toBe(sms)

  await page.getByRole('button', { name: 'Onayla ve gönder' }).click()
  await expect(campaign).toHaveAttribute('data-status', 'done', { timeout: 20_000 })
  await expect(page.getByText('Gönderim tamamlandı.')).toBeVisible()
  expect(await numberIn(page, 'count-sent-sms')).toBe(sms)
  expect(await numberIn(page, 'count-total-sms')).toBe(sms)
  expect(await numberIn(page, 'count-sent-email')).toBe(email)
  expect(await numberIn(page, 'count-total-email')).toBe(email)

  // The provider's own ledger, read through the server's port, agrees.
  const ledger = await (await request.get(`/ledger.json?tag=${id}`)).json()
  expect(ledger).toEqual({ accepted: sms + email, sms, email, keys: sms + email, repeated_keys: 0 })

  // Nobody without consent got a message. The first people of the seed are
  // written by hand for this: all four match the brief.
  const entries: { channel: string; to: string; body: string }[] = await (
    await request.get(`/ledger/entries.json?tag=${id}`)
  ).json()
  const got = (channel: string, to: string) => entries.find((e) => e.channel === channel && e.to === to)
  expect(got('sms', '+905550000001')!.body).toContain('Merhaba Ece,') // consented to both
  expect(got('email', 'musteri1@example.com')).toBeTruthy()
  expect(got('sms', '+905550000002')).toBeUndefined() // refused SMS
  expect(got('email', 'musteri2@example.com')).toBeTruthy() // but said yes to e-mail
  expect(got('sms', '+905550000003')).toBeUndefined() // no consent record at all
  expect(got('email', 'musteri3@example.com')).toBeUndefined()
  expect(got('sms', '+905550000004')!.body).toMatch(/^Merhaba,/) // no name on record

  // It is in the list of earlier campaigns, and opens from there.
  await page.getByRole('button', { name: 'Yeni kampanya' }).click()
  await page.getByRole('link', { name: /Son 30 günde sepetine/ }).first().click()
  await expect(campaign).toHaveAttribute('data-status', 'done')
})

test('words that are not understood are shown and asked about, and nothing can be approved', async ({ page }) => {
  await page.goto('/')
  await page
    .getByLabel('İsteğin')
    .fill("Son 30 günde sepetine ürün ekleyip alışveriş yapmayan sadık kullanıcılara %30 indirim hatırlatması gönder.")
  await page.getByRole('button', { name: 'Kitleyi ve mesajları hazırla' }).click()

  await expect(page.locator('[data-status]')).toHaveAttribute('data-status', 'asking', { timeout: 20_000 })
  await expect(page.getByText(/sözünü anlamadım/).first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'Onayla ve gönder' })).toHaveCount(0)
  await expect(page.locator('[data-test="recipients-sms"]')).toHaveCount(0)
})

// In the seed nobody in Eskişehir did this in the last day, on any day.
test('a campaign that would reach nobody cannot be approved, on the screen or past it', async ({ page, request }) => {
  await page.goto('/')
  await page
    .getByLabel('İsteğin')
    .fill("Son 1 günde sepetine ürün ekleyip alışveriş yapmayan Eskişehir'deki kullanıcılara %30 indirim hatırlatması gönder.")
  await page.getByRole('button', { name: 'Kitleyi ve mesajları hazırla' }).click()

  const campaign = page.locator('[data-status]')
  await expect(campaign).toHaveAttribute('data-status', 'ready', { timeout: 20_000 })
  expect(await numberIn(page, 'recipients-sms')).toBe(0)
  expect(await numberIn(page, 'recipients-email')).toBe(0)
  await expect(page.locator('[data-test="nobody"]')).toContainText('onaylanamaz')
  await expect(page.getByRole('button', { name: 'Onayla ve gönder' })).toBeDisabled()

  // The same approval sent without the button: the server refuses it, and
  // the campaign is not "done" with nothing sent.
  const id = Number(page.url().split('/').pop())
  const refused = await request.post(`/api/campaigns/${id}/approve`, { data: { version: 1, sms: 0, email: 0 } })
  expect(refused.status()).toBe(422)
  await page.reload()
  await expect(campaign).toHaveAttribute('data-status', 'ready')
})

test('the built page has its icon, and its folders are not listed', async ({ request }) => {
  expect((await request.get('/favicon.ico')).status()).toBe(200)
  expect((await request.get('/assets/')).status()).toBe(404)
})
