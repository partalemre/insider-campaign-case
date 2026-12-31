import { expect, test, type Page } from '@playwright/test'

// What the policy of the page (backend/internal/web/guard.go) does in a real
// browser, on every step of a whole campaign: too slow for `make test`.

// Everything the browser blocked because of the policy: it writes each to the console.
function blockedOn(page: Page): string[] {
  const blocked: string[] = []
  page.on('console', (message) => {
    if (message.text().includes('Content Security Policy')) blocked.push(message.text())
  })
  return blocked
}

test('the policy blocks nothing of the app on any step and nothing of the ledger, and does block an inline style', async ({ page }) => {
  test.setTimeout(150_000)
  const blocked = blockedOn(page)
  const answer = await page.goto('/')
  expect(answer!.headers()).toMatchObject({
    'x-content-type-options': 'nosniff',
    'cache-control': 'no-cache',
    'content-security-policy': expect.stringContaining("frame-ancestors 'none'"),
  })

  const stage = page.locator('[data-step]')
  await page.getByLabel('İsteğin').fill('Bugün kadınlar günü. Kadın müşterilere %10 indirim.')
  await page.getByRole('button', { name: 'Hazırla' }).click()
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  // Both fonts of the page came from the server and are in use.
  await expect.poll(() => page.evaluate(() => [...document.fonts].filter((font) => font.status === 'loaded').length)).toBeGreaterThanOrEqual(2)
  // The place of the name beside a chosen dot is set by script on the element.
  await page.locator('[data-test="dots"]').focus()
  await page.keyboard.press('ArrowRight')
  await expect(page.locator('[data-test="tag"]')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(stage).toHaveAttribute('data-step', 'mesajlar')
  await page.getByRole('button', { name: 'Son kontrole geç' }).click({ timeout: 20_000 })
  await expect(stage).toHaveAttribute('data-step', 'onay')
  await page.getByRole('button', { name: /mesajı gönder$/ }).click()
  await expect(stage).toHaveAttribute('data-step', 'gonderim')
  // Every woman of the store gets a message, and a channel sends 75 a second.
  await expect(stage).toHaveAttribute('data-status', 'done', { timeout: 75_000 })

  await page.goto('/ledger')
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  // The ledger's own style is there: without it the text is as wide as the window.
  await expect(page.locator('body')).toHaveCSS('padding-left', '16px')
  expect(blocked).toEqual([])

  // The same ears hear a real violation, so the silence above means something.
  await page.goto('/')
  await page.evaluate(() => {
    const style = document.createElement('style')
    style.textContent = 'body { opacity: 0.5 }'
    document.head.append(style)
  })
  await expect.poll(() => blocked.length).toBe(1)
  await expect(page.locator('body')).toHaveCSS('opacity', '1')
})
