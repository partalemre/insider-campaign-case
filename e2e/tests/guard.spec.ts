import { connect } from 'node:net'
import { expect, test } from '@playwright/test'

// What the server says to the browser about the page (backend/internal/web/guard.go),
// and a tab that notices the app was updated.

test('the running server refuses a request under another name', async ({ request }) => {
  expect((await request.get('/readyz')).status()).toBe(200)
  for (const path of ['/', '/readyz', '/api/campaigns', '/ledger'])
    expect((await request.get(path, { headers: { Host: 'evil.example' } })).status(), path).toBe(403)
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
