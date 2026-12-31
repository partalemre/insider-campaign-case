import { expect, test, type Page } from '@playwright/test'
import { approveOn, keepsItsPromises, numberOn, open, preparedCampaign, proofIsTheRecord, violations } from '../screen/walk'

// The two trials with a chosen person: a consent withdrawn, and a purchase.
// The provider is made to ask for a wait, so that there is time to press the
// buttons before the messages go out.

const stage = (page: Page) => page.locator('[data-step]')
const hook = (page: Page, name: string) => page.locator(`[data-test="${name}"]`)
const withdraw = (page: Page) => page.getByRole('button', { name: 'İznini geri çek' })
const bought = (page: Page) => page.getByRole('button', { name: 'Satın almış say' })

// Pins the nth dot by key. The first ones are people the seed has by hand,
// whom other tests count on.
async function pin(page: Page, nth: number) {
  await hook(page, 'dots').focus()
  await page.keyboard.press('Home')
  for (let press = 0; press < nth; press++) await page.keyboard.press('ArrowRight')
  await expect(hook(page, 'trial')).toBeVisible()
}

// The strip and the trial under it have the room they need, on each width.
async function hasRoom(page: Page, where: string) {
  for (const [width, height] of [[1440, 790], [1024, 768], [375, 812]] as const) {
    await page.setViewportSize({ width, height })
    const over = await page.evaluate(() => {
      const box = (name: string) => document.querySelector(name)!.getBoundingClientRect()
      const [foot, person, trial] = [box('.foot'), box('.person'), box('.trial')]
      const inside = document.querySelector('.person')!
      return [foot.top - person.top, person.bottom - trial.top, trial.bottom - foot.bottom, inside.scrollHeight - inside.clientHeight].map(Math.round)
    })
    for (const one of over) expect(one, `${where} at ${width}: ${over}`).toBeLessThanOrEqual(1)
    // The name beside the dot follows a moment after the window changed.
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), { message: `${where} at ${width}: too wide` })
      .toBeLessThanOrEqual(0)
  }
  await page.setViewportSize({ width: 1440, height: 790 })
}

test('a consent withdrawn and a purchase hold the messages back, and the record of the sending service agrees', async ({ page, request }) => {
  test.setTimeout(180_000)
  await page.setViewportSize({ width: 1440, height: 790 })
  const id = await preparedCampaign(
    request,
    "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.",
  )

  // On the step before, nothing of this is offered.
  await open(page, id, 'mesajlar')
  await expect(hook(page, 'trial-hint')).toHaveCount(0)

  // On the approval: the person stays in sight and gets nothing.
  await open(page, id, 'onay')
  await expect(hook(page, 'trial-hint')).toBeVisible()
  await pin(page, 8)
  const name = await hook(page, 'tag').innerText()
  await expect(hook(page, 'trial')).toContainText('uydurma bir örnek müşterinin kaydını')
  await bought(page).press('Enter')
  await expect(hook(page, 'trial-said')).toContainText('Artık “Son 30 günde hiç sipariş vermedi” kuralına uymuyor. Onayladığında bu kişiye mesaj gitmez')
  await expect(hook(page, 'tag')).toHaveText(name)
  await expect(hook(page, 'person')).toContainText('Mesaj almayacak.')
  await expect(bought(page)).toBeFocused()
  await hasRoom(page, 'the trial on the approval')
  expect(await violations(page)).toEqual([])

  // The two people of the sending step, by name: a dot is found by its
  // place, and the test must not take another person for them.
  let withdrawn = ''
  let purchased = ''
  const press = async (fault: string) => expect((await request.post('/ledger/faults', { form: { fault } })).ok()).toBe(true)
  await press('429')
  try {
    await approveOn(page)
    // The approval dropped them, and says why.
    await expect(hook(page, 'dropped')).toContainText('1 kişiye SMS gitmedi: artık kurallara uymuyor.')
    await expect(hook(page, 'waiting-sms')).toBeVisible({ timeout: 15_000 })
    await expect(hook(page, 'waiting-email')).toBeVisible({ timeout: 15_000 })

    await pin(page, 8)
    withdrawn = await hook(page, 'tag').innerText()
    await withdraw(page).press('Enter')
    await expect(hook(page, 'trial-said')).toHaveText(/^SMS: .+ gönderilmeyecek\. E-posta: .+ gönderilmeyecek\.\s*$/)
    await pin(page, 9)
    purchased = await hook(page, 'tag').innerText()
    await bought(page).press('Enter')
    await expect(hook(page, 'trial-said')).toContainText('Kampanya satın almayanları arıyorsa sırası gelen mesaj gitmez. SMS: ')
    await hasRoom(page, 'the trial on the sending')
    expect(await violations(page)).toEqual([])
    await keepsItsPromises(page, 'the trial')
  } finally {
    await press('normal')
  }

  await expect(stage(page)).toHaveAttribute('data-status', 'done', { timeout: 60_000 })
  // The person is still pinned: the sentence followed what became of them.
  await expect(hook(page, 'trial-said')).toContainText('SMS: Bu arada satın aldı, gönderilmedi. E-posta: Bu arada satın aldı, gönderilmedi.')
  for (const channel of ['sms', 'email']) {
    await expect(hook(page, `lane-note-${channel}`)).toHaveText('İzni geri çekildi, gönderilmedi: 1 · Bu arada satın aldı, gönderilmedi: 1')
    await expect(hook(page, `reasons-${channel}`)).toContainText('kişi iznini onaydan sonra geri çekti')
    await expect(hook(page, `reasons-${channel}`)).toContainText('onaydan sonra alışveriş yaptı')
  }
  await proofIsTheRecord(page, request, id)
  // The two of them, and nobody else, are the people with no message.
  for (const channel of ['sms', 'email']) expect(await numberOn(page, `proof-none-${channel}`)).toBe(2)
  await pin(page, 8)
  await expect(hook(page, 'tag')).toHaveText(withdrawn)
  await expect(hook(page, 'person').locator('.gets li')).toHaveText(['SMS: İzni geri çekildi, gönderilmedi', 'E-posta: İzni geri çekildi, gönderilmedi'])
  await pin(page, 9)
  await expect(hook(page, 'tag')).toHaveText(purchased)
  await expect(hook(page, 'person').locator('.gets li')).toHaveText(['SMS: Bu arada satın aldı, gönderilmedi', 'E-posta: Bu arada satın aldı, gönderilmedi'])

  // The longest state on both channels: the button that lets the person go
  // stands on none of the words, on any width of the pane.
  await pin(page, 8)
  for (const width of [390, 861, 900, 1024, 1180, 1181, 1280, 1440]) {
    await page.setViewportSize({ width, height: 790 })
    const covered = await page.evaluate(() => {
      const button = document.querySelector('.release')!.getBoundingClientRect()
      const words = document.createTreeWalker(document.querySelector('.person')!, NodeFilter.SHOW_TEXT)
      const under: string[] = []
      while (words.nextNode()) {
        if (words.currentNode.parentElement!.closest('.release, .hidden')) continue
        const range = document.createRange()
        range.selectNodeContents(words.currentNode)
        for (const line of range.getClientRects()) {
          if (line.left < button.right && line.right > button.left && line.top < button.bottom && line.bottom > button.top) under.push(words.currentNode.textContent!)
        }
      }
      return under
    })
    expect(covered, `under "Bırak" at ${width}`).toEqual([])
    const over = await hook(page, 'person').evaluate((strip) => strip.scrollHeight - strip.clientHeight)
    expect(over, `the strip at ${width} holds its lines`).toBeLessThanOrEqual(1)
  }
  await page.setViewportSize({ width: 1440, height: 790 })

  // Somebody whose messages went out: that is said, and nothing is undone.
  await pin(page, 10)
  await withdraw(page).press('Enter')
  await expect(hook(page, 'trial-said')).toHaveText(/^SMS: Bu mesaj gitmişti; sonrakiler gitmez\. E-posta: Bu mesaj gitmişti; sonrakiler gitmez\.\s*$/)
  await proofIsTheRecord(page, request, id)
})
