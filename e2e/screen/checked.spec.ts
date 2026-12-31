import { expect, test } from '@playwright/test'

// What stands between a text and a customer: the check of the server, the
// marketer's own hand, and one channel only when the brief says so. The
// server, the mock LLM, the worker and the provider are real.

test.use({ viewport: { width: 1440, height: 790 } })

const SMS_FOOTER = "Ret için RET yaz 0000'a gönder."

test('one channel only, a finding that must be accepted before the approval, and a text the marketer writes', async ({ page, request }) => {
  test.setTimeout(120_000)
  await page.goto('/')
  // Formal, and SMS only. "[mock: acele]" makes the mock end its SMS in
  // "Son gün yarın!", also when it is asked again, so the check has
  // something to find that only the marketer can settle.
  await page.getByLabel('İsteğin').fill('Kadın müşterilere yeni sezonu duyur. Sadece SMS olsun. Resmi bir dil kullan. [mock: acele]')
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const stage = page.locator('[data-step]')
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await expect(stage).not.toHaveAttribute('data-reading')
  // The channel is a rule with its own row, not an unused word.
  await expect(page.locator('.funnel b')).toHaveText(['Kadın', 'Yalnız SMS gönderilecek, e-posta hazırlanmayacak'])
  await expect(page.locator('[data-test="unused"]')).toHaveCount(0)
  const id = page.url().match(/kampanya\/(\d+)/)![1]

  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 20_000 })
  // One text was written, and the other channel is not on the screen at all.
  await expect(page.locator('[data-test="sms"]')).toHaveText(/^Merhaba Ece, yeni sezon için/)
  await expect(page.locator('[data-test="email"]')).toHaveCount(0)
  await expect(page.getByText('Bu kampanya yalnız SMS ile gidiyor; öbür kanal hazırlanmadı.')).toBeVisible()
  // The way out stands under the text: code added it, nobody wrote it.
  await expect(page.locator('[data-test="sms-footer"]')).toHaveText(SMS_FOOTER)
  const texts = (await (await request.get(`/api/campaigns/${id}`)).json()).texts
  expect(texts).toHaveLength(1)
  expect(texts[0].body).not.toContain('RET')

  // What the check found, and what it does: the approval does not open.
  const found = page.locator('[data-test="checked-sms"] .findings li')
  // The mock was asked for "siz" and wrote it; the two words about time
  // came back three times and are left to the marketer.
  await expect(page.locator('[data-test="sms"]')).toHaveText('Merhaba Ece, yeni sezon için mağazamızda sizi bekleyen yenilikler var. İyi alışverişler! Son gün yarın!')
  await expect(found).toHaveCount(2)
  await expect(found.first()).toContainText('“son gün” istekte de cevaplarında da yok')
  await expect(found.last()).toContainText('“yarın” istekte de cevaplarında da yok')
  await expect(page.locator('[data-test="stops"]')).toHaveText('2 bulgu bekliyor: kabul et ya da düzelt.')
  // The findings stand above the text they are about, in view, and while
  // one stands in the way the button of the step leads to it, not on.
  await expect(found.first()).toBeInViewport()
  expect((await found.last().boundingBox())!.y).toBeLessThan((await page.locator('.phone').boundingBox())!.y)
  await expect(page.getByRole('button', { name: 'Son kontrole geç' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Bekleyen bulguyu göster' }).click()
  await expect(found.first().getByRole('button', { name: 'Kabul et' })).toBeFocused()
  // The last step can still be opened by its address; it does not send.
  await page.evaluate((id) => (location.hash = `#/kampanya/${id}/onay`), id)
  const send = page.getByRole('button', { name: /mesajı gönder$/ })
  await expect(send).toBeDisabled()
  await expect(page.locator('[data-test="nobody"]')).toHaveText('2 bulgu bekliyor: kabul et ya da düzelt.')
  await expect(page.locator('[data-test="no-email"]')).toHaveText('Bu kampanyada e-posta yok.')
  // The server refuses too, whatever the screen does.
  const view = await (await request.get(`/api/campaigns/${id}`)).json()
  const forced = await page.request.post(`/api/campaigns/${id}/approve`, { data: { version: view.version, sms: view.audience.sms, email: 0 } })
  expect(forced.status()).toBe(422)

  // One tap accepts it, for this text; then the campaign could be sent. The
  // acceptance lives on the server: after a reload it is still there.
  await page.getByRole('button', { name: 'Mesajlara dön' }).click()
  await found.first().getByRole('button', { name: 'Kabul et' }).click()
  await expect(page.locator('[data-test="stops"]')).toHaveText('1 bulgu bekliyor: kabul et ya da düzelt.')
  await found.last().getByRole('button', { name: 'Kabul et' }).click()
  await expect(found.locator('b')).toHaveText(['Kabul ettin', 'Kabul ettin'])
  await expect(page.locator('[data-test="stops"]')).toHaveText('')
  await page.reload()
  await expect(found.locator('b')).toHaveText(['Kabul ettin', 'Kabul ettin'])
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  await expect(send).toBeEnabled()
  await page.getByRole('button', { name: 'Mesajlara dön' }).click()

  // The marketer writes the text themself. A link is refused, with the
  // reason, and the text on the screen stays what it was.
  await page.getByRole('button', { name: 'Metni düzenle' }).click()
  const body = page.getByLabel('SMS metni')
  await expect(body).toHaveValue(/^Merhaba \{\{first_name\}\}, yeni sezon için/)
  await body.fill('Merhaba {{first_name}}, yeni sezon için magaza.com/yeni adresine bekleriz.')
  await page.getByRole('button', { name: 'Kaydet' }).click()
  await expect(page.locator('[data-test="refused"]')).toContainText('Bu metin kaydedilmedi. Metinde bir bağlantı var.')
  await expect(page.locator('[data-test="sms"]')).toHaveText(/^Merhaba Ece, yeni sezon için mağazamızda/)
  // A date only they can know is stored and shown as a reminder: it stops nothing.
  await body.fill('Merhaba {{first_name}}, yeni sezon mağazamızda. Yarına kadar sizi bekliyoruz.')
  await page.getByRole('button', { name: 'Kaydet' }).click()
  await expect(page.locator('[data-test="sms"]')).toHaveText('Merhaba Ece, yeni sezon mağazamızda. Yarına kadar sizi bekliyoruz.')
  await expect(found).toHaveCount(1)
  await expect(found).toContainText('“yarına kadar” istekte de cevaplarında da yok')
  await expect(found.locator('b')).toHaveText('Sen yazdın; yalnız hatırlatma')
  await expect(page.locator('[data-test="stops"]')).toHaveText('')
  await expect(page.locator('[data-test="checked-sms"] h2')).toContainText('sen yazdın')

  // Now it can be sent, and only SMS go out: with the name, and the way out.
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  await expect(send).toBeEnabled()
  await send.click()
  // Every woman of the store gets an SMS, and a channel sends 70 a second.
  await expect(stage).toHaveAttribute('data-status', 'done', { timeout: 75_000 })
  const entries: { channel: string; to: string; body: string }[] = await (await request.get(`/ledger/entries.json?tag=${id}`)).json()
  expect(entries.length).toBe(view.audience.sms)
  expect(entries.every((entry) => entry.channel === 'sms')).toBe(true)
  expect(entries.find((entry) => entry.to === '+905550000001')!.body).toBe(
    `Merhaba Ece, yeni sezon mağazamızda. Yarına kadar sizi bekliyoruz.\n${SMS_FOOTER}`,
  )
  // After the sending a text does not change any more.
  await page.getByRole('list', { name: 'Adımlar' }).getByRole('button', { name: 'Mesajlar' }).click()
  await expect(page.getByRole('button', { name: 'Metni düzenle' })).toHaveCount(0)
})
