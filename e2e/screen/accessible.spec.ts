import { expect, test } from '@playwright/test'
import { fitsThePhone, keepsItsPromises, open, preparedCampaign, ROW_OF_STEPS, violations } from './walk'

// Every step before the sending, as a marketer has it who has not approved
// yet. The sending step is in live.spec.ts. One test for each step, so that
// what is wrong with one hides nothing of another.

const PHONE = { width: 375, height: 812 }
let id = 0
test.beforeAll(async ({ request }) => {
  test.setTimeout(90_000)
  id = await preparedCampaign(request, "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan Ankara'daki kullanıcılara %21 indirim hatırlatması gönder.")
})

const steps = {
  'the empty start': null,
  'the brief': 'istek',
  'the audience': 'kitle',
  'the messages': 'mesajlar',
  'the approval': 'onay',
}
for (const [name, step] of Object.entries(steps)) {
  const show = async (page: Parameters<typeof open>[0]) => {
    if (step) return open(page, id, step)
    await page.goto('/')
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  }

  test(`${name}: axe finds nothing on a laptop`, async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 1440, height: 790 })
    await show(page)
    expect(await violations(page)).toEqual([])
  })

  test(`${name}: axe finds nothing on a phone`, async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize(PHONE)
    await show(page)
    expect(await violations(page)).toEqual([])
  })

  test(`${name}: fits a phone, has one main button and speaks the marketer's language`, async ({ page }) => {
    await page.setViewportSize(PHONE)
    await show(page)
    await fitsThePhone(page, name)
    await keepsItsPromises(page, name)
  })
}

// A button of the row is called by all it can show, number first ("2 Kitle
// 426 kişi"), so its name holds what is seen on every width (the rule
// label-content-name-mismatch): somebody who speaks to the screen says what
// they see, and a phone shows only the number.
for (const [where, size] of [['a laptop', null], ['a phone', PHONE]] as const) {
  test(`the row of steps on ${where}: axe finds nothing, and every step is called by its word`, async ({ page }) => {
    if (size) await page.setViewportSize(size)
    await open(page, id, 'kitle')
    expect(await violations(page, ROW_OF_STEPS)).toEqual([])
    for (const name of ['İstek', 'Kitle', 'Mesajlar', 'Onay', 'Gönderim']) {
      await expect(page.getByRole('list', { name: 'Adımlar' }).getByRole('button', { name })).toHaveCount(1)
    }
  })
}
