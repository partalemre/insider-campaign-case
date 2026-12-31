import { expect, test } from '@playwright/test'

// The texts a person reads on the page (frontend/src/readiness.ts).
const CHECKING = 'Sunucu kontrol ediliyor…'
// What cannot be mended from the page also says what happens next.
const AGAIN = ' Birkaç saniyede bir yeniden deneniyor; cevap gelince sayfa kendiliğinden devam eder.'
const DATABASE_UNREACHABLE = 'Sunucu çalışıyor ama database’e ulaşamıyor.' + AGAIN
const NO_ANSWER = 'Sunucudan cevap alınamıyor.' + AGAIN

test('shows the app only after the server and the database really answered', async ({ page }) => {
  // Hold the answer back for a moment. It is still the server's own answer.
  await page.route('**/readyz', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 1500))
    await route.continue()
  })
  await page.goto('/')

  // Until the answer is there the page shows no screen, only that it is asking.
  const status = page.getByRole('status')
  await expect(status).toHaveText(CHECKING)
  await expect(page.getByLabel('İsteğin')).toHaveCount(0)

  await expect(page.getByLabel('İsteğin')).toBeVisible()
  await expect(status).toHaveCount(0)
})

test('says so when the database is really unreachable', async ({ page }) => {
  // This server's database address has nothing behind it, so the 503 is its
  // own answer, not a faked one.
  const answer = page.waitForResponse('**/readyz')
  await page.goto(process.env.APP_DB_DOWN_URL!)

  expect((await answer).status()).toBe(503)
  await expect(page.getByRole('status')).toHaveText(DATABASE_UNREACHABLE)
})

test('keeps asking, and says so above the app when answers stop coming', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByLabel('İsteğin')).toBeVisible()

  // From now on the requests fail, as if the server were gone. No reload.
  await page.route('**/readyz', (route) => route.abort())
  await expect(page.getByRole('status')).toHaveText(NO_ANSWER, { timeout: 10_000 })
  // What the marketer was looking at stays.
  await expect(page.getByLabel('İsteğin')).toBeVisible()
})
