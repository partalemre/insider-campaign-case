import { expect, test } from '@playwright/test'

// Not the sample brief: campaign.spec.ts sends that one beside this test, and
// the same text to the same people would make both ask about people who
// already had the message.
const BRIEF = "Ankara'daki kadınlara %27 indirimi duyur."

test.use({ viewport: { width: 1440, height: 790 } })

// Nothing here is faked, and no hour is waited for: the moment is two days
// ahead, and the approval is taken back before it comes.
test('a sending is put off to a later hour, waits there over a reload, is taken back, and then goes at once', async ({ page, request }) => {
  // Preparing, writing and sending take up to 20 seconds each.
  test.setTimeout(120_000)
  const stage = page.locator('[data-step]')
  const main = page.locator('.main')
  const step = (name: string) => page.getByRole('list', { name: 'Adımlar' }).getByRole('button', { name })

  await page.goto('/')
  await page.getByLabel('İsteğin').fill(BRIEF)
  await page.getByRole('button', { name: 'Hazırla' }).click()
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  // A click ends the reading of the rules.
  await page.locator('h1').click()
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  await expect(stage).toHaveAttribute('data-step', 'onay')
  const id = /kampanya\/(\d+)/.exec(page.url())![1]
  const view = async () => (await request.get(`/api/campaigns/${id}`)).json()
  const accepted = async () => (await (await request.get(`/ledger.json?tag=${id}`)).json()).accepted
  const { list } = await view()
  const n = (list.sms + list.email).toLocaleString('tr-TR')

  // The approval as it always was: "now" is chosen, and no field is shown.
  const now = page.getByLabel('Şimdi gönder')
  const field = page.getByLabel('Gönderim zamanı (İstanbul saatiyle)')
  await expect(now).toBeChecked()
  await expect(field).toHaveCount(0)
  await expect(page.getByText('Bastığın anda gönderim başlar ve geri alınamaz.')).toBeVisible()
  await expect(main).toHaveText(`${n} mesajı gönder`)
  await expect(main).toBeEnabled()

  // "Later" without a moment, or with one that has passed, is not approved.
  await page.getByLabel('İleri bir saatte gönder').check()
  await expect(field).toHaveValue('')
  await expect(main).toBeDisabled()
  await expect(page.locator('[data-test="goes"]')).toHaveText('Önce gönderim saatini seç.')
  await field.fill('2026-01-01T09:00')
  await expect(main).toBeDisabled()
  await expect(page.locator('[data-test="goes"]')).toHaveText('Bu saat ileride değil: ileri bir saat seç.')

  // Nine in the morning on Istanbul's clock (three hours ahead of UTC), the day after tomorrow.
  const date = new Date(Date.now() + (48 + 3) * 3_600_000).toISOString().slice(0, 10)
  const day = new Intl.DateTimeFormat('tr-TR', { timeZone: 'UTC', day: 'numeric', month: 'long' }).format(new Date(`${date}T00:00Z`))
  await field.fill(`${date}T09:00`)
  await expect(main).toHaveText(`${n} mesajı ${day} 09:00'da gönder`)
  await expect(page.getByText('Bastığın anda gönderim başlar')).toHaveCount(0)
  await main.click()

  // It waits on the same step. Nothing was sent, and the sending cannot be opened.
  const waiting = async () => {
    await expect(stage).toHaveAttribute('data-status', 'scheduled')
    await expect(stage).toHaveAttribute('data-step', 'onay')
    await expect(page.getByRole('heading', { name: `Gönderim ${day} 09:00'da başlayacak` })).toBeVisible()
    await expect(page.locator('[data-test="waits"]')).toContainText('O ana kadar vazgeçebilirsin.')
    await expect(page.locator('[data-test="when"]')).toHaveCount(0)
    await expect(step('Gönderim')).toBeDisabled()
    await expect(main).toHaveCount(1)
    await expect(main).toHaveText('Vazgeç')
  }
  await waiting()
  const put = await view()
  expect(put.sending).toBeNull()
  expect(new Date(put.send_at).getTime()).toBe(new Date(`${date}T09:00:00+03:00`).getTime())
  expect(await accepted()).toBe(0)
  await page.reload()
  await waiting()

  // The brief is only shown while it waits.
  await step('İstek').click()
  await expect(page.getByLabel('İsteğin')).toHaveAttribute('readonly')
  await page.getByRole('button', { name: 'Onaya geç' }).click()
  await waiting()

  // The list of campaigns says it, and leads back to the approval.
  await page.locator('.new').click()
  const inList = page.locator(`a[href="#/kampanya/${id}"]`)
  await expect(inList).toContainText('saatini bekliyor')
  await inList.click()
  await waiting()

  // Taken back: the ordinary approval again, with "now" chosen.
  await page.getByRole('button', { name: 'Vazgeç' }).click()
  await expect(stage).toHaveAttribute('data-status', 'ready')
  await expect(stage).toHaveAttribute('data-step', 'onay')
  await expect(page.getByRole('heading', { name: 'Son kontrol sende' })).toBeVisible()
  await expect(now).toBeChecked()
  await expect(field).toHaveCount(0)
  await expect(page.locator('[data-test="returned"]')).toHaveCount(0)
  await expect(main).toHaveText(`${n} mesajı gönder`)
  expect(await accepted()).toBe(0)

  // And at once: everybody gets their message, once.
  await main.click()
  await expect(stage).toHaveAttribute('data-step', 'gonderim')
  await expect(stage).toHaveAttribute('data-status', 'done', { timeout: 30_000 })
  expect(await accepted()).toBe(list.sms + list.email)
})

// A brief that names the moment of its sending. The audience step does not
// hold the campaign for those words ("I did not use this" and, a step later,
// a proposal of that very hour, was what it did); the approval proposes the
// moment, and "now" stays chosen until the marketer takes it.
test('with a moment in the brief the approval asks when first, and nothing goes until the marketer chooses', async ({ page }) => {
  test.setTimeout(90_000)
  const stage = page.locator('[data-step]')
  const main = page.locator('.main')

  await page.goto('/')
  await page.getByLabel('İsteğin').fill("İzmir'deki kadınlara %26 indirimi duyur. Yarın sabah 10'da gönder.")
  await page.getByRole('button', { name: 'Hazırla' }).click()
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await page.locator('h1').click()
  await expect(page.getByText('gönderim saatini Onay adımında önereceğim')).toBeVisible()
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
