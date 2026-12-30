import { expect, test } from '@playwright/test'

// Nothing here is faked. The mock LLM really cannot read "mavi gözlü müşterilere"
// and does not say so: that is code's finding, not a test hook.
test('words of the brief that nothing used are shown, and the messages wait until the marketer goes on without them', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('İsteğin').fill("Ankara'daki mavi gözlü müşterilere %10 indirim duyur.")
  await page.getByRole('button', { name: 'Hazırla' }).click()

  const goOn = page.getByRole('button', { name: 'Mesajlara geç' })
  const without = page.getByRole('button', { name: 'Böyle devam et' })
  const note = page.locator('[data-test="unused"] li')
  const said = page.locator('[data-test="said"] li')
  await expect(page.locator('[data-step]')).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await expect(page.locator('.brief mark.unused')).toHaveText('mavi gözlü müşterilere')
  await expect(note).toHaveCount(1)
  await expect(note).toContainText('Bunu kullanmadım: “mavi gözlü müşterilere”')
  await expect(note).toContainText('değiştiriyor olabilir')
  await expect(goOn).toBeDisabled()
  await expect(page.locator('[data-test="note"]')).toHaveText('Kullanmadığım bir söz var: böyle devam et ya da isteği düzelt.')
  // The server refuses too, whatever the screen does.
  const id = page.url().match(/kampanya\/(\d+)/)![1]
  const seen = (await (await page.request.get(`/api/campaigns/${id}`)).json()).version
  const refused = await page.request.post(`/api/campaigns/${id}/write`, { data: { version: seen } })
  expect(refused.status()).toBe(409)
  expect((await refused.json()).error).toContain('kullanmadığım bir söz')

  // One tap goes on without them: the words stay struck through.
  await without.click()
  await expect(goOn).toBeEnabled({ timeout: 20_000 })
  await expect(without).toHaveCount(0)
  await expect(page.locator('.brief mark.unused')).toHaveText('mavi gözlü müşterilere')
  await expect(note).toContainText('Kullanılmadı: “mavi gözlü müşterilere”')
  await expect(said).toContainText(/“mavi gözlü müşterilere”:\s*Bu söz olmadan devam et/)

  // Taken back, the way is closed again.
  await said.getByRole('button', { name: 'Geri al' }).click()
  await expect(without).toBeVisible({ timeout: 20_000 })
  await expect(goOn).toBeDisabled()
  await expect(said).toHaveCount(0)

  await without.click()
  await expect(goOn).toBeEnabled({ timeout: 20_000 })
  await goOn.click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 20_000 })
})
