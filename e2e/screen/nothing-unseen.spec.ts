import { expect, test } from '@playwright/test'
import { fitsThePhone, open, preparedCampaign } from './walk'

// What Codex found before the delivery: something typed and not sent that
// did not hold the approval, a brief changed in another tab, and a focus
// behind the foot of a phone. The server and the mock LLM are real.

test.use({ viewport: { width: 1440, height: 790 } })

test('a wish that was typed and not sent holds the approval too, also when it is reached by the row of steps', async ({ page, request }) => {
  const id = await preparedCampaign(request, 'Kadın müşterilere %12 indirimi duyur.')
  await open(page, id, 'mesajlar')
  await page.locator('[data-test="checked-sms"]').getByRole('button', { name: 'Ne değişsin?' }).click()
  await page.getByLabel('Ne değişsin?').fill('daha samimi olsun')
  await page.locator('.steps').getByRole('button', { name: /Onay/ }).click()
  await expect(page.locator('[data-step]')).toHaveAttribute('data-step', 'onay')
  await expect(page.locator('[data-test="nobody"]')).toContainText('göndermediğin bir düzeltme var')
  await expect(page.locator('.actions .main')).toBeDisabled()

  // Given up, it holds nothing any more.
  await page.getByRole('button', { name: 'Mesajlara dön' }).click()
  await page.locator('[data-test="wish-sms"]').getByRole('button', { name: 'Vazgeç' }).click()
  await page.locator('.steps').getByRole('button', { name: /Onay/ }).click()
  await expect(page.locator('[data-test="nobody"]')).toHaveCount(0)
})

test('a brief that was changed in another tab comes into the field, and never over what was typed there', async ({ page, request }) => {
  const id = await preparedCampaign(request, 'Kadın müşterilere %13 indirimi duyur.')
  const view = async () => (await request.get(`/api/campaigns/${id}`)).json()
  const elsewhere = async (brief: string) => {
    const { version } = await view()
    expect((await request.post(`/api/campaigns/${id}/brief`, { data: { version, brief } })).ok()).toBe(true)
  }
  await open(page, id, 'istek')
  const field = page.getByLabel('İsteğin')
  await expect(field).toHaveValue('Kadın müşterilere %13 indirimi duyur.')

  // Nothing was typed here: the field shows the campaign's brief of now.
  await elsewhere('Erkek müşterilere %14 indirimi duyur.')
  await expect(field).toHaveValue('Erkek müşterilere %14 indirimi duyur.')
  await expect(page.getByRole('button', { name: 'Yeniden hazırla' })).toHaveCount(0)

  // Something was typed: it stays, and is refused for the brief it was typed over.
  await expect.poll(async () => (await view()).status, { timeout: 20_000 }).toBe('chosen')
  const mine = 'Erkek müşterilere %14 indirimi duyur. Kısa olsun.'
  await field.fill(mine)
  const theirs = 'Ankaralı müşterilere %15 indirimi duyur.'
  await elsewhere(theirs)
  await expect.poll(async () => (await view()).status, { timeout: 20_000 }).toBe('chosen')
  await expect(page.locator('[data-step]')).toHaveAttribute('data-status', 'chosen')
  await expect(field).toHaveValue(mine)
  await page.getByRole('button', { name: 'Yeniden hazırla' }).click()
  await expect(page.locator('.problem')).toBeVisible()
  await expect(field).toHaveValue(mine)
  expect((await view()).brief).toBe(theirs)
})

test('on a phone the keyboard never stands behind the foot of the step', async ({ page, request }) => {
  const id = await preparedCampaign(
    request,
    "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %16 indirim hatırlatması gönder. Samimi ama kısa olsun.",
  )
  await page.setViewportSize({ width: 390, height: 844 })
  for (const step of ['kitle', 'mesajlar', 'onay']) {
    await open(page, id, step)
    const hidden: string[] = []
    for (let i = 0; i < 45; i++) {
      await page.keyboard.press('Tab')
      const at = await page.evaluate(() => {
        const on = document.activeElement
        if (!on || !on.closest('.inner')) return null
        const foot = document.querySelector('.actions')!.getBoundingClientRect()
        const box = on.getBoundingClientRect()
        // Taller than the room there is: its beginning is what counts.
        const end = Math.min(box.bottom, box.top + 40)
        return { over: Math.round(end - foot.top), what: `${on.tagName} ${on.textContent?.trim().slice(0, 40)}` }
      })
      if (at && at.over > 0) hidden.push(`${at.what} (${at.over}px)`)
    }
    expect(hidden, `${step}: behind the foot`).toEqual([])
  }
})

test('a word of eighty letters makes no step wider than the phone', async ({ page, request }) => {
  const id = await preparedCampaign(request, 'Kadın müşterilere %17 indirimi duyur.')
  await page.setViewportSize({ width: 390, height: 844 })
  await open(page, id, 'mesajlar')
  const card = page.locator('[data-test="checked-sms"]')
  await card.getByRole('button', { name: 'Metni düzenle' }).click()
  await page.getByLabel('SMS metni').fill(`Merhaba {{first_name}}, ${'a'.repeat(80)} %17 indirim.`)
  await card.getByRole('button', { name: 'Önizle' }).click()
  await expect(page.locator('[data-test="preview"]')).toBeVisible()
  await fitsThePhone(page, 'the preview')
  await card.getByRole('button', { name: 'Kaydet' }).click()
  await expect(page.locator('[data-test="sms"]')).toContainText('aaaa')
  await fitsThePhone(page, 'the stored text')
  await open(page, id, 'onay')
  await expect(page.locator('.summary')).toContainText('aaaa')
  await fitsThePhone(page, 'the approval')
})
