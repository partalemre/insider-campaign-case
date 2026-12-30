import { expect, test } from '@playwright/test'

// A text that the check refuses is not written from the start again. With
// real Claude the owner counted 8 of 26 SMS and 12 of 26 e-mails that were
// typed, wiped and typed once more. Here the mock's first SMS is one
// sentence too long ("[mock: sms-uzun]" at the end of the brief), the
// server sends it back, and the screen is watched at every change: the
// first text stays while it is checked, and then only the sentence that
// changed changes, where it stands. The server and the mock LLM are real.

test.use({ viewport: { width: 1440, height: 900 } })

type Seen = { sms: string; checking: boolean }

test('a refused text is corrected where it stands and never starts again', async ({ page }) => {
  test.setTimeout(60_000)
  await page.goto('/')
  await page.getByLabel('İsteğin').fill('Herkese %20 indirimi duyur. [mock: sms-uzun]')
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const stage = page.locator('[data-step]')
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await expect(stage).not.toHaveAttribute('data-reading')

  // Every state of the SMS on the screen, from before the first letter.
  await page.evaluate(() => {
    const seen = ((window as unknown as { seen: Seen[] }).seen = [] as Seen[])
    const look = () => {
      const now = {
        sms: document.querySelector('[data-test="sms"]')?.textContent ?? '',
        checking: document.querySelector('[data-test="checking-sms"]') !== null,
      }
      const last = seen.at(-1)
      if (!last || last.sms !== now.sms || last.checking !== now.checking) seen.push(now)
    }
    new MutationObserver(look).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true })
  })
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })

  const first = 'Merhaba Ece, sana özel %20 indirim seni bekliyor. İyi alışverişler! '
  const corrected = first + 'Seni bekliyoruz.'
  await expect(page.locator('[data-test="sms"]')).toHaveText(corrected)
  const seen = await page.evaluate(() => (window as unknown as { seen: Seen[] }).seen)

  // The first text stood there whole, with the sentence that is too long,
  // and the screen said that it was being checked.
  const checked = seen.filter((one) => one.checking)
  expect(checked.length).toBeGreaterThan(0)
  for (const one of checked) expect(one.sms).toMatch(/^Merhaba Ece, sana özel %20 indirim seni bekliyor\. İyi alışverişler! Mağazamızdaki .* bekliyoruz\.$/)

  // Never from the start again: once the sentences that both texts share
  // were on the screen, every later state begins with them.
  const from = seen.findIndex((one) => one.sms.startsWith(first))
  expect(from).toBeGreaterThan(0)
  for (const one of seen.slice(from)) expect(one.sms.startsWith(first), `the screen went back to “${one.sms}”`).toBe(true)
  // Until the correction every state continues the one before it; the
  // correction is the one change that does not, and it is the last change.
  const breaks = seen.flatMap((one, i) => (i > 0 && !one.sms.startsWith(seen[i - 1]!.sms) ? [i] : []))
  expect(breaks).toHaveLength(1)
  expect(seen[breaks[0]!]!.sms).toBe(corrected)
  expect(seen.at(-1)!.sms).toBe(corrected)

  // Only the sentence that changed is marked, and a line says what was
  // corrected and why. Nothing stands in the way of the approval.
  await expect(page.locator('[data-test="sms"] .swapped')).toHaveText(['Seni bekliyoruz.'])
  await expect(page.locator('[data-test="corrected-sms"]')).toHaveText(/^İlk yazılan metin kontrolde düzeltildi\. SMS, ad ve ret satırıyla \d+ karakter; sınır 160\.$/)
  await expect(page.locator('[data-test="corrected-email"]')).toHaveCount(0)
  await expect(page.locator('.findings li')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Son kontrole geç' })).toBeEnabled()

  // The line comes from the database: it is there when the page is opened again.
  await page.reload()
  await expect(page.locator('[data-test="sms"]')).toHaveText(corrected)
  await expect(page.locator('[data-test="corrected-sms"]')).toContainText('sınır 160')
  await expect(page.locator('[data-test="sms"] .swapped')).toHaveCount(0)
})

// Real Claude corrected an SMS in two seconds, before the screen had typed
// the first one to its end: the text jumped by a block and "the sentence
// that changed" was most of the text. A correction that comes early waits:
// the first text is typed to its end, and then only the sentence changes.
// "[mock: sms-uzun-hemen]" is the same fault with a mock that does not wait.
test('a correction that comes before the first text is typed waits for it', async ({ page }) => {
  test.setTimeout(60_000)
  await page.goto('/')
  await page.getByLabel('İsteğin').fill('Herkese %20 indirimi duyur. [mock: sms-uzun-hemen]')
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const stage = page.locator('[data-step]')
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await expect(stage).not.toHaveAttribute('data-reading')
  await page.evaluate(() => {
    const seen = ((window as unknown as { seen: string[] }).seen = [] as string[])
    const look = () => {
      const sms = document.querySelector('[data-test="sms"]')?.textContent ?? ''
      if (seen.at(-1) !== sms) seen.push(sms)
    }
    new MutationObserver(look).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true })
  })
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })

  const first = 'Merhaba Ece, sana özel %20 indirim seni bekliyor. İyi alışverişler! '
  const corrected = first + 'Seni bekliyoruz.'
  await expect(page.locator('[data-test="sms"]')).toHaveText(corrected)
  const seen = await page.evaluate(() => (window as unknown as { seen: string[] }).seen)
  // One change does not continue the text before it: the correction. What
  // stood there right before it was the first text, typed to its last letter.
  const breaks = seen.flatMap((sms, i) => (i > 0 && !sms.startsWith(seen[i - 1]!) ? [i] : []))
  expect(breaks).toHaveLength(1)
  expect(seen[breaks[0]! - 1]).toMatch(/^Merhaba Ece, sana özel %20 indirim seni bekliyor\. İyi alışverişler! Mağazamızdaki .* bekliyoruz\.$/)
  expect(seen[breaks[0]!]).toBe(corrected)
  // It was typed, not put there: the first text grew in many steps.
  expect(breaks[0]!).toBeGreaterThan(20)
  await expect(page.locator('[data-test="sms"] .swapped')).toHaveText(['Seni bekliyoruz.'])
  await expect(page.locator('[data-test="corrected-sms"]')).toContainText('sınır 160')
})
