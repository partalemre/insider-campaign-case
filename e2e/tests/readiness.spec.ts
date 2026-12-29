import { expect, test } from '@playwright/test'

// The texts a person reads on the page (frontend/src/readiness.ts).
const CHECKING = 'Sunucu kontrol ediliyor…'
const READY = 'Sunucu ve database hazır.'
const DATABASE_UNREACHABLE = 'Sunucu çalışıyor ama database’e ulaşamıyor.'
const NO_ANSWER = 'Sunucudan cevap alınamıyor.'

test('says "ready" only after the server and the database really answered', async ({ page }) => {
  // Hold the answer back for a moment. It is still the server's own answer.
  await page.route('**/readyz', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 1500))
    await route.continue()
  })
  await page.goto('/')

  const status = page.getByRole('status')
  await expect(status).toHaveText(CHECKING)
  await expect(status).toHaveText(READY)
})

test('says so when the database is really unreachable', async ({ page }) => {
  // This server's database address has nothing behind it, so the 503 is its
  // own answer, not a faked one.
  const answer = page.waitForResponse('**/readyz')
  await page.goto(process.env.APP_DB_DOWN_URL!)

  expect((await answer).status()).toBe(503)
  await expect(page.getByRole('status')).toHaveText(DATABASE_UNREACHABLE)
})

test('keeps asking, and stops saying "ready" when answers stop coming', async ({ page }) => {
  await page.goto('/')
  const status = page.getByRole('status')
  await expect(status).toHaveText(READY)

  // From now on the requests fail, as if the server were gone. No reload.
  await page.route('**/readyz', (route) => route.abort())
  await expect(status).toHaveText(NO_ANSWER, { timeout: 10_000 })
})
