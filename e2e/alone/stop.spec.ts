import { expect, test, type Page } from '@playwright/test'
import { approveOn, fitsThePhone, keepsItsPromises, numberOn, open, preparedCampaign, proofIsTheRecord, recordOf, violations } from '../screen/walk'

// A large sending is stopped in the middle, with the keyboard, through the
// button and its question. In this folder because it takes both channels for
// many seconds: a campaign beside it would share their pace.

const stage = (page: Page) => page.locator('[data-step]')
const hook = (page: Page, name: string) => page.locator(`[data-test="${name}"]`)
const opener = (page: Page) => page.getByRole('button', { name: 'Gönderimi durdur' })
const sentOn = async (page: Page) => (await numberOn(page, 'count-sent-sms')) + (await numberOn(page, 'count-sent-email'))

test('a sending stopped in the middle sends nothing more, and the record of the sending service agrees', async ({ page, request }) => {
  test.setTimeout(150_000)
  await page.setViewportSize({ width: 1440, height: 790 })
  const id = await preparedCampaign(request, 'Bugün kadınlar günü. Kadın müşterilere %10 indirim.')
  // The record cannot be read the first time: the real request is cut.
  await page.route('**/proof', (route) => route.abort(), { times: 1 })
  await open(page, id, 'onay')
  await approveOn(page)
  await expect.poll(() => sentOn(page), { timeout: 30_000 }).toBeGreaterThan(50)

  // The first press stops nothing: it says what will happen, and asks.
  await opener(page).press('Enter')
  const question = page.getByRole('heading', { name: 'Gönderim durdurulsun mu?' })
  await expect(question).toBeFocused()
  await expect(hook(page, 'stop-question')).toContainText(/Şu an [\d.]+ mesaj gitmedi/)
  await expect(hook(page, 'stop-question')).toContainText('yeniden başlatılamaz')
  expect(await violations(page)).toEqual([])
  await keepsItsPromises(page, 'the question')
  await page.keyboard.press('Escape')
  await expect(opener(page)).toBeFocused()
  const before = await sentOn(page)
  await expect.poll(() => sentOn(page)).toBeGreaterThan(before)

  await page.keyboard.press('Enter')
  await expect(question).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('button', { name: 'Evet, durdur' })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/^Gönderim durdur(uluyor|uldu)$/)
  await expect(page.getByRole('heading', { level: 1 })).toBeFocused()
  await expect(hook(page, 'stop-question')).toHaveCount(0)

  await expect(stage(page)).toHaveAttribute('data-status', 'done', { timeout: 30_000 })
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Gönderim durduruldu')
  await expect(hook(page, 'announcement')).toHaveText('Gönderim durduruldu.')
  // It really was in the middle, and every message of a lane is in one state.
  let stopped = 0
  for (const channel of ['sms', 'email']) {
    const note = await hook(page, `lane-note-${channel}`).innerText()
    expect(note).toMatch(/^Durduruldu, gönderilmedi: [\d.]+$/)
    const held = Number(note.split(': ')[1]!.replace(/\./g, ''))
    expect((await numberOn(page, `count-sent-${channel}`)) + held).toBe(await numberOn(page, `count-total-${channel}`))
    for (const gone of ['waiting', 'time-left', 'speed']) await expect(hook(page, `${gone}-${channel}`)).toHaveCount(0)
    stopped += held
  }
  expect(stopped).toBeGreaterThan(0)

  // A record that could not be read is said, with no number in its place.
  await expect(hook(page, 'proof-problem')).toHaveText('Sunucudan cevap alınamadı.')
  await expect(hook(page, 'proof').locator('table')).toHaveCount(0)
  expect(await violations(page)).toEqual([])
  await page.getByRole('button', { name: 'Yeniden dene' }).press('Enter')
  await proofIsTheRecord(page, request, id)
  await expect(page.getByRole('heading', { name: 'Kaç kişi kaç mesaj aldı?' })).toBeFocused()

  // Nothing is sent later, and nothing on the step would start it again.
  const taken = (await recordOf(request, id)).length
  expect(taken).toBe(await sentOn(page))
  await page.waitForTimeout(4000)
  expect(await recordOf(request, id)).toHaveLength(taken)
  await expect(page.locator('.work').getByRole('button')).toHaveText(['Yeni kampanya'])
  await page.reload()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Gönderim durduruldu')
  await expect(page.locator('.work').getByRole('button')).toHaveText(['Yeni kampanya'])
  await proofIsTheRecord(page, request, id)

  expect(await violations(page)).toEqual([])
  await keepsItsPromises(page, 'the stopped sending')
  await page.setViewportSize({ width: 375, height: 812 })
  expect(await violations(page)).toEqual([])
  await fitsThePhone(page, 'the stopped sending')
})
