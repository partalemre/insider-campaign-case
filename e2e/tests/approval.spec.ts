import { expect, test, type Page } from '@playwright/test'

// The approval: what is read is what goes out, and an approval passes once.
// The server, the worker, the provider and the mock LLM are real.

test.use({ viewport: { width: 1440, height: 790 } })

// A picture for the owner to look at, when a folder for them is given
// (SHOTS; never in `make test`).
const shot = async (page: Page, name: string) => {
  if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/${name}-${page.viewportSize()!.width}.png`, fullPage: true })
}

// Nothing of the page is wider than the window, so nothing scrolls sideways.
async function fitsTheWindow(page: Page, where: string) {
  const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  expect(over, `${where}: the page is ${over}px wider than the window`).toBeLessThanOrEqual(0)
}

// From the empty screen to the messages step of a new campaign, texts written.
async function toTheMessages(page: Page, brief: string): Promise<number> {
  await page.goto('/')
  await page.getByLabel('İsteğin').fill(brief)
  await page.getByRole('button', { name: 'Hazırla' }).click()
  await expect(page.locator('[data-step]')).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await page.locator('h1').click()
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })
  return Number(/kampanya\/(\d+)/.exec(page.url())![1])
}

test('a tab with an older text stores nothing over a newer one, what was typed is not lost, and nothing unsaved is approved', async ({
  page: a,
  context,
  request,
}) => {
  test.setTimeout(120_000)
  const id = await toTheMessages(a, "Ankara'daki kadınlara yeni sezonu duyur.")
  const before = (await (await request.get(`/api/campaigns/${id}`)).json()).version
  const b = await context.newPage()
  await b.goto(`/#/kampanya/${id}/mesajlar`)
  await expect(b.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible()

  // Tab B starts to change the SMS and does not store it.
  const mineB = 'Merhaba {{first_name}}, B sekmesinde yazdığım metin.'
  await b.locator('[data-test="checked-sms"] .pen').click()
  await b.getByLabel('SMS metni').fill(mineB)

  // Tab A writes another SMS, looks at it as two customers get it, and stores it.
  await a.locator('[data-test="checked-sms"] .pen').click()
  await a.getByLabel('SMS metni').fill('Merhaba {{first_name}}, A sekmesinde yazdığım metin.')
  await a.getByRole('button', { name: 'Önizle' }).click()
  const preview = a.locator('[data-test="preview"]')
  await expect(preview).toContainText('Merhaba Ece, A sekmesinde yazdığım metin.')
  await expect(preview).toContainText('Merhaba, A sekmesinde yazdığım metin.')
  await expect(preview).toContainText('Ret için RET yaz')
  // The draft, its preview and the closed way on fit a laptop and a phone.
  await fitsTheWindow(a, 'a draft with its preview')
  await shot(a, 'mesajlar-taslak-onizleme')
  await a.setViewportSize({ width: 390, height: 844 })
  await expect(preview).toBeVisible()
  await fitsTheWindow(a, 'a draft with its preview on a phone')
  await shot(a, 'mesajlar-taslak-onizleme')
  await a.setViewportSize({ width: 1440, height: 790 })
  // Nothing is stored by looking.
  expect((await (await request.get(`/api/campaigns/${id}`)).json()).version).toBe(before)
  // With a text that is not stored the campaign does not go on to the approval.
  await expect(a.getByRole('button', { name: 'Son kontrole geç' })).toBeDisabled()
  await expect(a.locator('[data-test="stops"]')).toHaveText('Kaydetmediğin bir metin var: önce kaydet ya da vazgeç.')
  await a.getByRole('button', { name: 'Kaydet' }).click()
  await expect(a.locator('[data-test="sms"]')).toHaveText('Merhaba Ece, A sekmesinde yazdığım metin.')
  await expect(a.locator('[data-test="draft-sms"]')).toHaveCount(0)
  await expect(a.getByRole('button', { name: 'Son kontrole geç' })).toBeEnabled()

  // Tab B sees the new text above its own draft, and cannot store over it:
  // not by the button, and not past the screen with the version it read.
  await expect(b.locator('[data-test="sms"]')).toHaveText('Merhaba Ece, A sekmesinde yazdığım metin.')
  await expect(b.locator('[data-test="overtaken"]')).toBeVisible()
  await fitsTheWindow(b, 'a draft that was overtaken')
  await shot(b, 'mesajlar-baska-sekmede-degisti')
  await expect(b.getByRole('button', { name: 'Kaydet' })).toBeDisabled()
  await expect(b.getByLabel('SMS metni')).toHaveValue(mineB)
  const stale = await request.post(`/api/campaigns/${id}/texts/sms`, { data: { version: before, subject: '', body: mineB, accept: null } })
  expect(stale.status()).toBe(409)
  expect((await stale.json()).error).toContain('silinmedi')
  // An older tab can start no writing and approve nothing either.
  expect((await request.post(`/api/campaigns/${id}/write`, { data: { version: before } })).status()).toBe(409)
  const view = await (await request.get(`/api/campaigns/${id}`)).json()
  const old = await request.post(`/api/campaigns/${id}/approve`, { data: { version: before, sms: view.list.sms, email: view.list.email, repeat: '' } })
  expect(old.status()).toBe(409)
  expect((await (await request.get(`/api/campaigns/${id}`)).json()).status).toBe('ready')

  // What B typed outlives a reload and a walk to another step, and the
  // approval stays closed while it is not stored.
  await b.reload()
  await expect(b.getByLabel('SMS metni')).toHaveValue(mineB)
  await b.goto(`/#/kampanya/${id}/onay`)
  await expect(b.locator('[data-step]')).toHaveAttribute('data-step', 'onay')
  await expect(b.locator('[data-test="nobody"]')).toContainText('kaydetmediğin bir metin var')
  await expect(b.getByRole('button', { name: /mesajı gönder$/ })).toBeDisabled()
  await b.getByRole('button', { name: 'Mesajlara dön' }).click()
  await expect(b.getByLabel('SMS metni')).toHaveValue(mineB)

  // Having seen A's text, B stores its own over it on purpose.
  await b.getByRole('button', { name: 'Yeni hâlini gördüm, benimkini kaydedeceğim' }).click()
  await b.getByRole('button', { name: 'Kaydet' }).click()
  await expect(b.locator('[data-test="sms"]')).toHaveText('Merhaba Ece, B sekmesinde yazdığım metin.')
  await expect(b.locator('[data-test="draft-sms"]')).toHaveCount(0)
  await expect(b.getByRole('button', { name: 'Son kontrole geç' })).toBeEnabled()
  // And tab A, which still shows its own text for a moment, follows.
  await expect(a.locator('[data-test="sms"]')).toHaveText('Merhaba Ece, B sekmesinde yazdığım metin.')
})

test('back on the audience after the texts a choice can still be changed: the texts go with the old plan and are written again', async ({
  page,
  request,
}) => {
  test.setTimeout(120_000)
  const stage = page.locator('[data-step]')
  const reading = page.locator('.funnel b').last()
  const id = await toTheMessages(page, 'En çok alışveriş yapan ilk 100 müşterimize %15 indirimi duyur.')
  // The marketer writes the SMS by hand and stores it.
  await page.locator('[data-test="checked-sms"] .pen').click()
  await page.getByLabel('SMS metni').fill('Merhaba {{first_name}}, sana özel %15 indirim hazır.')
  await page.getByRole('button', { name: 'Kaydet' }).click()
  await expect(page.locator('[data-test="sms"]')).toHaveText('Merhaba Ece, sana özel %15 indirim hazır.')
  const before = await (await request.get(`/api/campaigns/${id}`)).json()
  expect(before.list).not.toBeNull()

  // Back to the audience: the period the model chose can still be changed,
  // and the screen says what that does to the messages.
  await page.getByRole('button', { name: 'Kitleye dön' }).click()
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(reading).toHaveText('Son 1 yılda en çok sipariş veren 100 kişi')
  await expect(page.locator('[data-test="note"]')).toContainText('mesajlar silinir ve yeni kitle için yeniden yazılır')
  await page.locator('[data-test="assumed"]').getByRole('button', { name: 'Son 30 gün' }).click()
  await expect(reading).toHaveText('Son 30 günde en çok sipariş veren 100 kişi', { timeout: 20_000 })
  await expect(stage).toHaveAttribute('data-status', 'chosen')
  // The same campaign, a newer version, and nothing left of the old plan.
  expect(page.url()).toContain(`/kampanya/${id}/kitle`)
  const after = await (await request.get(`/api/campaigns/${id}`)).json()
  expect(after.version).toBeGreaterThan(before.version)
  expect(after.texts).toEqual([])
  expect(after.list).toBeNull()

  // The texts are written again, by the model, when the marketer goes on.
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })
  await expect(page.locator('[data-test="sms"]')).not.toContainText('hazır.')
  await expect(page.locator('[data-test="checked-sms"] .channel small')).toHaveCount(0)
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  await expect(stage).toHaveAttribute('data-step', 'onay')
  const again = await (await request.get(`/api/campaigns/${id}`)).json()
  expect(again.status).toBe('ready')
  expect(again.list.sms + again.list.email).toBeGreaterThan(0)

  // The brief itself can be written anew too, on the same campaign: it is
  // read from the start, and what was answered and written goes with it.
  await page.getByRole('list', { name: 'Adımlar' }).getByRole('button', { name: 'İstek' }).click()
  await expect(stage).toHaveAttribute('data-step', 'istek')
  await page.getByLabel('İsteğin').fill("Ankara'daki kadınlara yeni sezonu duyur.")
  await expect(page.locator('[data-test="rewrites"]')).toContainText('cevapların ve yazılmış mesajlar silinir')
  await page.getByRole('button', { name: 'Yeniden hazırla' }).click()
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  expect(page.url()).toContain(`/kampanya/${id}/kitle`)
  await expect(page.locator('.funnel b')).toContainText(['Şehri Ankara'])
  const anew = await (await request.get(`/api/campaigns/${id}`)).json()
  expect(anew.brief).toBe("Ankara'daki kadınlara yeni sezonu duyur.")
  expect([anew.answers, anew.texts, anew.list]).toEqual([[], [], null])
  expect(anew.version).toBeGreaterThan(again.version)
  // An older tab cannot put its brief over this one.
  const stale = await request.post(`/api/campaigns/${id}/brief`, { data: { version: again.version, brief: 'Herkese haber ver.' } })
  expect(stale.status()).toBe(409)
})
