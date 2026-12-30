import { connect } from 'node:net'
import { expect, test, type Page } from '@playwright/test'

// What the server says to the browser about the page (backend/internal/web/guard.go),
// and a tab that notices the app was updated.

// Everything the browser blocked because of the policy: it writes each to the console.
function blockedOn(page: Page): string[] {
  const blocked: string[] = []
  page.on('console', (message) => {
    if (message.text().includes('Content Security Policy')) blocked.push(message.text())
  })
  return blocked
}

test('the running server refuses a request under another name', async ({ request }) => {
  expect((await request.get('/readyz')).status()).toBe(200)
  for (const path of ['/', '/readyz', '/api/campaigns', '/ledger'])
    expect((await request.get(path, { headers: { Host: 'evil.example' } })).status(), path).toBe(403)
})

test('the policy blocks nothing of the app on any step and nothing of the ledger, and does block an inline style', async ({ page }) => {
  test.setTimeout(90_000)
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
  await expect(stage).toHaveAttribute('data-status', 'done', { timeout: 20_000 })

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

test('a tab opened before an update reloads itself, but not while a text is being typed', async ({ page, request }) => {
  test.setTimeout(60_000)
  const server = process.env.APP_UPDATED_URL!
  const build = page.locator('meta[name="build"]')
  const field = page.getByLabel('İsteğin')
  const place = `${server}/#yer`

  await page.goto(place)
  await field.fill('Yarım kalan bir')
  const old = (await build.getAttribute('content'))!
  expect(old).toMatch(/^older-/)

  // The update: the server really stops and starts again with another build
  // of the page (server-updated in compose.test.yaml).
  connect(9000, new URL(server).hostname).end()
  const served = async () => (await request.get(`${server}/readyz`).catch(() => null))?.headers()['x-page-build']
  await expect.poll(served, { timeout: 20_000 }).toBe(old.replace('older-', ''))

  // The tab hears it, twice, and leaves the marketer's words alone.
  for (let i = 0; i < 2; i++)
    await page.waitForResponse(async (answer) => answer.url().endsWith('/readyz') && answer.ok() && answer.headers()['x-page-build'] !== old)
  await expect(field).toHaveValue('Yarım kalan bir')
  await expect(build).toHaveAttribute('content', old)

  // The text is gone and nobody is in the field: now it reloads, in its place.
  await field.fill('')
  await field.blur()
  await expect(build).toHaveAttribute('content', old.replace('older-', ''), { timeout: 10_000 })
  expect(page.url()).toBe(place)

  // Once: the new page is the one the server has.
  let loads = 0
  page.on('load', () => loads++)
  await page.waitForResponse('**/readyz')
  await page.waitForResponse('**/readyz')
  expect(loads).toBe(0)
})
