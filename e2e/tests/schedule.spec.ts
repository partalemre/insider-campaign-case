import { expect, test } from '@playwright/test'

// The sending for a later hour, as far as it is quick: what the approval asks
// when the brief names a moment. The whole way (put off, reload, taken back,
// sent) sends a campaign and is in e2e/screen/schedule.spec.ts.

test.use({ viewport: { width: 1440, height: 790 } })

// A brief that names the moment of its sending. The audience step does not
// hold the campaign for those words ("I did not use this" and, a step later,
// a proposal of that very hour, was what it did); the approval asks when
// first, proposes the moment, and chooses nothing for the marketer.
test('with a moment in the brief the approval asks when first, and nothing goes until the marketer chooses', async ({ page }) => {
  test.setTimeout(90_000)
  const stage = page.locator('[data-step]')
  const main = page.locator('.main')

  await page.goto('/')
  await page.getByLabel('İsteğin').fill("İzmir'deki kadınlara %26 indirimi duyur. Yarın sabah 10'da gönder.")
  await page.getByRole('button', { name: 'Hazırla' }).click()
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await page.locator('h1').click()
  await expect(page.getByText('ne zaman gideceğini Onay adımında sen seçeceksin')).toBeVisible()
  const goOn = page.getByRole('button', { name: 'Mesajlara geç' })
  await expect(goOn).toBeEnabled()
  await goOn.click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  await expect(stage).toHaveAttribute('data-step', 'onay')

  // Tomorrow on Istanbul's clock, three hours ahead of UTC.
  const tomorrow = new Date(Date.now() + (24 + 3) * 3_600_000).toISOString().slice(0, 10)
  const day = new Intl.DateTimeFormat('tr-TR', { timeZone: 'UTC', day: 'numeric', month: 'long' }).format(new Date(`${tomorrow}T00:00Z`))
  const proposal = page.locator('[data-test="suggested"]')
  await expect(proposal).toContainText(`İstekte “Yarın sabah 10'da” yazıyor: ${day} 10:00'u önerebilirim.`)
  // Nothing is chosen for them, and nothing goes until they choose: whoever
  // wrote "yarın sabah" must not send at once by pressing the one button.
  // The question stands above the summary, in sight without scrolling.
  const when = page.locator('[data-test="when"]')
  await expect(when).toBeInViewport()
  expect((await when.boundingBox())!.y).toBeLessThan((await page.locator('.summary').boundingBox())!.y)
  await expect(page.getByLabel('Şimdi gönder')).not.toBeChecked()
  await expect(page.getByLabel('İleri bir saatte gönder')).not.toBeChecked()
  await expect(main).toBeDisabled()
  await expect(page.locator('[data-test="goes"]')).toHaveText('Ne zaman gideceğini seç.')
  // "Now" is theirs to choose.
  await page.getByLabel('Şimdi gönder').check()
  await expect(main).toBeEnabled()
  await expect(main).toHaveText(/ mesajı gönder$/)

  await proposal.getByRole('button', { name: 'Bu saati seç' }).click()
  await expect(page.getByLabel('İleri bir saatte gönder')).toBeChecked()
  await expect(page.getByLabel('Gönderim zamanı (İstanbul saatiyle)')).toHaveValue(`${tomorrow}T10:00`)
  await expect(main).toHaveText(new RegExp(` mesajı ${day} 10:00'da gönder$`))
  await expect(proposal).toHaveCount(0)
})

// The moment the brief names is too far away to be proposed (and the same
// holds for one that has passed). Its words no longer hold the campaign on
// the audience step, so the approval must still ask: nothing is proposed,
// nothing is chosen, and nothing goes until the marketer chooses.
test('a moment in the brief that cannot be proposed still makes the approval ask when', async ({ page }) => {
  test.setTimeout(90_000)
  const stage = page.locator('[data-step]')
  const main = page.locator('.main')
  // Ninety days on, with the hour: "14 Mart saat 9'da".
  const far = new Date(Date.now() + 90 * 24 * 3_600_000)
  const day = new Intl.DateTimeFormat('tr-TR', { timeZone: 'Europe/Istanbul', day: 'numeric', month: 'long' }).format(far)

  await page.goto('/')
  await page.getByLabel('İsteğin').fill(`Bursa'daki kadınlara %24 indirimi duyur. ${day} saat 9'da gönder.`)
  await page.getByRole('button', { name: 'Hazırla' }).click()
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await page.locator('h1').click()
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  await expect(stage).toHaveAttribute('data-step', 'onay')

  const when = page.locator('[data-test="when"]')
  await expect(when).toBeInViewport()
  expect((await when.boundingBox())!.y).toBeLessThan((await page.locator('.summary').boundingBox())!.y)
  await expect(page.locator('[data-test="suggested"]')).toHaveCount(0)
  await expect(page.getByLabel('Şimdi gönder')).not.toBeChecked()
  await expect(page.getByLabel('İleri bir saatte gönder')).not.toBeChecked()
  await expect(main).toBeDisabled()
  await expect(page.locator('[data-test="goes"]')).toHaveText('Ne zaman gideceğini seç.')
  await page.getByLabel('Şimdi gönder').check()
  await expect(main).toBeEnabled()
})

