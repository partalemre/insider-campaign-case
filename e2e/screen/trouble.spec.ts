import { expect, test } from '@playwright/test'

// When the model cannot be reached the marketer reads a plain sentence, and
// no campaign stays "being written". The mock LLM makes the two faults when
// a brief ends in "[mock: yogun]" (it answers as an overloaded API) or in
// "[mock: kopma]" (the connection drops in the middle of a text). The
// server, its retries and the mock are real.

test.use({ viewport: { width: 1440, height: 900 } })

test('an overloaded model is said in a sentence', async ({ page }) => {
  test.setTimeout(60_000)
  await page.goto('/')
  await page.getByLabel('İsteğin').fill('Kadın müşterilere yeni sezonu duyur. [mock: yogun]')
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const stage = page.locator('[data-step]')
  await expect(stage).toHaveAttribute('data-status', 'failed', { timeout: 30_000 })
  await expect(page.getByText('İstek okunamadı. Yazan model şu an çok yoğun; birkaç dakika sonra yeniden dene.')).toBeVisible()
  // And there is a way out: back to the brief, which is still there.
  await page.getByRole('button', { name: 'İsteği düzelt' }).click()
  await expect(page.getByLabel('İsteğin')).toHaveValue(/^Kadın müşterilere yeni sezonu duyur\./)
})

test('a connection that drops in the middle of a text takes the campaign back to its audience', async ({ page, request }) => {
  test.setTimeout(60_000)
  await page.goto('/')
  await page.getByLabel('İsteğin').fill('Kadın müşterilere yeni sezonu duyur. [mock: kopma]')
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const stage = page.locator('[data-step]')
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await expect(stage).not.toHaveAttribute('data-reading')
  await expect(page.locator('[data-test="trouble"]')).toHaveCount(0)
  const id = page.url().match(/kampanya\/(\d+)/)![1]

  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  // Not "Mesajlar yazılıyor" for ever: the audience again, with the reason,
  // and nothing half written is kept.
  const trouble = page.locator('[data-test="trouble"]')
  await expect(trouble).toHaveText('Mesajlar yazılamadı. Yazan modelle bağlantı koptu. “Mesajlara geç” ile yeniden deneyebilirsin.', { timeout: 30_000 })
  await expect(stage).toHaveAttribute('data-status', 'chosen')
  await expect(page.getByRole('heading', { name: 'Bu kişileri mi kastettin?' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Mesajlara geç' })).toBeEnabled()
  const view = await (await request.get(`/api/campaigns/${id}`)).json()
  expect(view.texts).toEqual([])
  expect(view.audience.matching).toBeGreaterThan(0)
})
