import { expect, test, type Locator, type Page } from '@playwright/test'

// The sample brief of the case.
const BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

// The widths the screen is checked at: a laptop and a phone.
const WIDE = { width: 1440, height: 790 }
const PHONE = { width: 390, height: 844 }
// A finger can be put on the screen too: the phone part of the first test taps.
test.use({ viewport: WIDE, hasTouch: true })

// The screen writes numbers the Turkish way: 4.212.
const numberOf = async (where: Locator) => Number((await where.innerText()).replace(/\./g, ''))
const numberIn = (page: Page, hook: string) => numberOf(page.locator(`[data-test="${hook}"]`))

// Nothing of the page is wider than the window, so nothing scrolls sideways.
async function fitsTheWindow(page: Page, where: string) {
  const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  expect(over, `${where}: the page is ${over}px wider than the window`).toBeLessThanOrEqual(0)
}

const writeBrief = async (page: Page, brief: string) => {
  await page.goto('/')
  await page.getByLabel('İsteğin').fill(brief)
  await page.getByRole('button', { name: 'Hazırla' }).click()
}

// Nothing here is faked: the page talks to the real server, which asks the
// mock LLM, and the messages go through the real worker to the mock provider.
test('a brief goes step by step to "done", and the provider got exactly what the screen says', async ({ page, request }) => {
  // Two waits of up to 20 seconds each: preparing, then sending.
  test.setTimeout(90_000)
  // Everything the API sends to this browser, to look for an address in at
  // the end. The stream is left out: it never ends, and it carries the same
  // view the page also asks for once.
  const sentToBrowser: string[] = []
  page.on('response', async (response) => {
    const path = new URL(response.url()).pathname
    if (path.startsWith('/api/') && !path.endsWith('/events')) sentToBrowser.push(await response.text().catch(() => ''))
  })

  const stage = page.locator('[data-step]')
  const dots = page.locator('[data-test="dots"]')
  // The strip under the dots says who the chosen person is; only their name
  // stands by the dot.
  const person = page.locator('[data-test="person"]')
  const tag = page.locator('[data-test="tag"]')
  // Walks the dots by key to the nth one: down the rows, then along the row.
  const walkTo = async (nth: number) => {
    const cols = Number(await dots.getAttribute('data-cols'))
    await dots.focus()
    await page.keyboard.press('Home')
    for (let row = 0; row < Math.floor(nth / cols); row++) await page.keyboard.press('ArrowDown')
    for (let col = 0; col < nth % cols; col++) await page.keyboard.press('ArrowRight')
  }
  const step = (name: string) => page.getByRole('list', { name: 'Adımlar' }).getByRole('button', { name })

  // Step 1, the brief. Who writes the texts is said before anything is
  // written; every customer is a dot; no later step can be opened yet.
  await page.goto('/')
  await expect(page.getByText('Claude bağlı değil.')).toBeVisible()
  await expect(stage).toHaveAttribute('data-step', 'istek')
  await expect(dots).toHaveAttribute('data-dots', '5000')
  await expect(page.locator('[data-test="headline"]')).toHaveText('5.000')
  await expect(step('Kitle')).toBeDisabled()
  await expect(page.locator('.main')).toHaveCount(1)
  await fitsTheWindow(page, 'the brief')
  await page.getByLabel('İsteğin').fill(BRIEF)
  await page.getByRole('button', { name: 'Hazırla' }).click()

  // Step 2, the audience. The rules are read one by one while the marketer
  // watches; then only the people who fit are dots.
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(page.locator('.funnel li.waits').first()).toBeVisible({ timeout: 20_000 })
  await expect(page.getByRole('heading', { name: 'Bu kişileri mi kastettin?' })).toBeVisible({ timeout: 20_000 })
  // Each rule shows the words of the brief it came from and how many people are left after it.
  await expect(page.getByText('Son 30 günde hiç sipariş vermedi')).toBeVisible()
  await expect(page.locator('.funnel q').nth(1)).toHaveText('Son 30 günde … alışveriş yapmayan')
  const left = page.locator('[data-test="left"]')
  await expect(left).toHaveCount(3)
  const matching = await numberOf(left.last())
  expect(await numberOf(left.nth(0))).toBeGreaterThan(await numberOf(left.nth(1)))
  expect(await numberOf(left.nth(1))).toBeGreaterThan(matching)
  await expect(dots).toHaveAttribute('data-dots', String(matching))
  await expect(page.locator('[data-test="headline"]')).toHaveText(matching.toLocaleString('tr-TR'))
  await expect(page.locator('.main')).toHaveCount(1)
  await fitsTheWindow(page, 'the audience')

  // The campaign waits here: no text is written until the marketer goes on.
  // A reload still opens the audience.
  await expect(stage).toHaveAttribute('data-status', 'chosen')
  await page.waitForTimeout(1500)
  const waiting = await (await request.get(page.url().replace(/#\/kampanya\/(\d+).*/, 'api/campaigns/$1'))).json()
  expect([waiting.status, waiting.texts]).toEqual(['chosen', []])
  await page.reload()
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(stage).toHaveAttribute('data-status', 'chosen')
  await expect(dots).toHaveAttribute('data-dots', String(matching))

  // A dot is a person. With the keyboard: the first dot is the first witness
  // of the seed. Every rule has a line with her own record, and she fits all.
  const foot = await page.locator('.foot').boundingBox()
  await dots.focus()
  await page.keyboard.press('ArrowRight')
  await expect(tag).toHaveText('Ece')
  await expect(person).toContainText('36 yaşında, kadın')
  await expect(person.locator('.lines li')).toHaveText([
    'Uyuyor: Sepetine en son 3 gün önce ürün ekledi',
    'Uyuyor: Hiç sipariş vermedi',
    'Uyuyor: Şehri İstanbul',
  ])
  await expect(person.locator('.lines li.fits')).toHaveCount(3)
  await expect(person).toContainText('Seçildi')
  await expect(person.locator('.gets li')).toHaveText(['SMS alacak', 'E-posta alacak'])
  // The second witness refused the SMS.
  await page.keyboard.press('ArrowRight')
  await expect(tag).toHaveText('Mert')
  await expect(person.locator('.gets li')).toHaveText(['SMS almayacak', 'E-posta alacak'])
  await expect(person).toContainText('İzni ya da adresi yok.')
  // The strip stands where the legend stood, and is as tall: nothing jumped.
  expect(await page.locator('.foot').boundingBox()).toEqual(foot)
  // A person chosen by key stays until they are let go, by Escape or by "Bırak".
  await page.keyboard.press('Escape')
  await expect(person).toHaveCount(0)
  await expect(tag).toHaveCount(0)

  // With the pointer: passing over a dot shows the person, and leaving the
  // dots lets them go; a click keeps them.
  const first = (await dots.boundingBox())!
  await page.mouse.move(first.x + 3, first.y + 3)
  await expect(tag).toHaveText('Ece')
  await expect(person.getByRole('button', { name: 'Bırak' })).toHaveCount(0)
  await page.mouse.move(first.x - 60, first.y + 3)
  await expect(person).toHaveCount(0)
  await dots.click({ position: { x: 3, y: 3 } })
  await page.mouse.move(first.x - 60, first.y + 3)
  await expect(tag).toHaveText('Ece')
  await person.getByRole('button', { name: 'Bırak' }).click()
  await expect(person).toHaveCount(0)

  // The people the rules put out can be shown. The eleventh person of the
  // seed put a product in the cart 17 days ago, bought 12 days ago and lives
  // in Ankara: both rules he does not fit are marked, and the one he fits.
  // He stands after the matching people and the three witnesses put out
  // before him (8, 9 and 10).
  await page.getByRole('button', { name: 'Elenenleri göster' }).click()
  await expect(dots).toHaveAttribute('data-dots', '5000')
  await walkTo(matching + 3)
  await expect(tag).toHaveText('Oğuz')
  await expect(person.locator('.lines li')).toHaveText([
    'Uyuyor: Sepetine en son 17 gün önce ürün ekledi',
    'Uymuyor: Son siparişini 12 gün önce verdi',
    'Uymuyor: Şehri Ankara',
  ])
  await expect(person.locator('.lines li.fails')).toHaveCount(2)
  await expect(person).toContainText('Seçilmedi')
  await page.keyboard.press('Escape')

  // Step 3, the messages: the SMS on a phone, the e-mail in an inbox. They
  // are written now, and arrive piece by piece: every length the two texts
  // have on the way is written down, from before the click.
  await page.evaluate(() => {
    const lengths = ((window as unknown as { lengths: number[] }).lengths = [] as number[])
    new MutationObserver(() => {
      const written = [...document.querySelectorAll('[data-test="sms"], [data-test="email"]')]
      const length = written.reduce((sum, text) => sum + (text.textContent ?? '').length, 0)
      if (length !== lengths.at(-1)) lengths.push(length)
    }).observe(document.body, { subtree: true, childList: true, characterData: true })
  })
  // A person who is still chosen is let go with the step: the dots are laid
  // anew there, and the texts open with the sample, not with their name.
  await dots.focus()
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('ArrowRight')
  await expect(tag).toHaveText('Mert')
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(stage).toHaveAttribute('data-step', 'mesajlar')
  await expect(person).toHaveCount(0)
  await expect(tag).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Mesajlar yazılıyor' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 20_000 })
  const lengths: number[] = await page.evaluate(() => (window as unknown as { lengths: number[] }).lengths)
  const growing = lengths.filter((length, i) => length > 0 && length < lengths.at(-1)! && length > (lengths[i - 1] ?? 0))
  expect(growing.length, `the texts grew through ${lengths.join(', ')} characters`).toBeGreaterThanOrEqual(2)
  // Going back and coming again starts nothing anew: the same texts stand there.
  await step('Kitle').click()
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible()
  await expect(page.locator('.phone [data-test="sms"]')).toHaveText(
    'Merhaba Ece, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim senin.',
  )
  await expect(page.locator('.mail [data-test="subject"]')).toHaveText('Sepetindeki ürünler için %30 indirim')
  await page.getByLabel('Adı kayıtlı olmayan biri', { exact: true }).check()
  await expect(page.locator('[data-test="sms"]')).toHaveText(/^Merhaba, sepetindeki/)
  // The dots are coloured by what each person may be sent: the four groups
  // are written under them and add up to the audience.
  const groups = await Promise.all((await page.locator('.legend b').all()).map(numberOf))
  expect(groups).toHaveLength(4)
  expect(groups.reduce((sum, n) => sum + n, 0)).toBe(matching)
  await expect(page.locator('.main')).toHaveCount(1)
  await fitsTheWindow(page, 'the messages')

  // A dot chosen here shows the two texts as that person gets them. The
  // third dot is Ali (after Ece and the witness with no name): his name is
  // in both texts, put there by the server.
  await dots.focus()
  for (let press = 0; press < 3; press++) await page.keyboard.press('ArrowRight')
  await expect(tag).toHaveText('Ali')
  await expect(page.locator('[data-test="sms"]')).toHaveText(/^Merhaba Ali, sepetindeki/)
  await expect(page.locator('[data-test="email"]')).toHaveText(/^Merhaba Ali,/)
  await expect(page.getByLabel('Ali (noktadan seçtin)')).toBeChecked()
  await expect(page.locator('.closed')).toHaveCount(0)
  // Mert refused the SMS: he is the first of those who get only the e-mail.
  // His SMS is there, faint, with the reason; his e-mail is as it will go.
  await walkTo(groups[0]! + groups[1]!)
  await expect(tag).toHaveText('Mert')
  await expect(page.locator('.phone')).toHaveClass(/closed/)
  await expect(page.locator('[data-test="blocked-sms"]')).toHaveText('Mert SMS almayacak: izin vermemiş.')
  await expect(page.locator('.mail')).not.toHaveClass(/closed/)
  await expect(page.locator('[data-test="email"]')).toHaveText(/^Merhaba Mert,/)
  // Choosing a sample again lets the dot go.
  await page.getByLabel('Adı kayıtlı biri', { exact: true }).check()
  await expect(person).toHaveCount(0)
  await expect(page.locator('[data-test="sms"]')).toHaveText(/^Merhaba Ece, sepetindeki/)
  await expect(page.locator('.closed')).toHaveCount(0)

  // Step 4, the approval: to whom, what, how many, and who gets nothing.
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  await expect(stage).toHaveAttribute('data-step', 'onay')
  const sms = await numberIn(page, 'recipients-sms')
  const email = await numberIn(page, 'recipients-email')
  expect(await numberIn(page, 'matching')).toBe(matching)
  expect(sms).toBe(groups[0]! + groups[1]!)
  expect(email).toBe(groups[0]! + groups[2]!)
  expect(await numberIn(page, 'recipients-none')).toBe(groups[3])
  expect(sms).toBeGreaterThan(0)
  expect(email).toBeGreaterThan(0)
  await expect(page.locator('.summary')).toContainText('Alışverişini tamamlarsan %30 indirim senin.')
  await expect(page.locator('.summary')).toContainText('Sepetindeki ürünler için %30 indirim')
  await expect(page.locator('.main')).toHaveCount(1)
  await fitsTheWindow(page, 'the approval')

  // The campaign lives on the server: a reload shows the step it was on.
  const id = page.url().match(/kampanya\/(\d+)/)![1]
  await page.reload()
  await expect(stage).toHaveAttribute('data-step', 'onay')
  expect(await numberIn(page, 'recipients-sms')).toBe(sms)
  // A finished step can be gone back to, and a reload stays there too.
  await step('Kitle').click()
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await page.reload()
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(dots).toHaveAttribute('data-dots', String(matching))
  // Sending has not begun, so no step past the approval opens.
  await expect(step('Gönderim')).toBeDisabled()
  await step('Onay').click()

  // Step 5, the sending.
  await page.getByRole('button', { name: `${(sms + email).toLocaleString('tr-TR')} mesajı gönder` }).click()
  await expect(stage).toHaveAttribute('data-step', 'gonderim')
  await expect(stage).toHaveAttribute('data-status', 'done', { timeout: 20_000 })
  await expect(page.getByRole('heading', { name: 'Gönderim bitti' })).toBeVisible()
  expect(await numberIn(page, 'count-sent-sms')).toBe(sms)
  expect(await numberIn(page, 'count-total-sms')).toBe(sms)
  expect(await numberIn(page, 'count-sent-email')).toBe(email)
  expect(await numberIn(page, 'count-total-email')).toBe(email)
  await expect(page.locator('[data-test="lane-note-sms"]')).toHaveText('Hepsi gönderildi.')
  await expect(page.locator('[data-test="headline"]')).toHaveText((sms + email).toLocaleString('tr-TR'))
  // The same dots, now filled: the first person's two messages went out.
  await expect(dots).toHaveAttribute('data-dots', String(matching))
  await dots.focus()
  await page.keyboard.press('Home')
  await expect(person.locator('.gets li')).toHaveText(['SMS: Gönderildi', 'E-posta: Gönderildi'])
  await page.keyboard.press('Escape')
  await expect(page.locator('.main')).toHaveCount(1)
  await fitsTheWindow(page, 'the sending')

  // The provider's own ledger, read through the server's port, agrees.
  const ledger = await (await request.get(`/ledger.json?tag=${id}`)).json()
  expect(ledger).toEqual({ accepted: sms + email, sms, email, keys: sms + email, repeated_keys: 0 })

  // Nobody without consent got a message. The first people of the seed are
  // written by hand for this: all four match the brief.
  const entries: { channel: string; to: string; body: string }[] = await (
    await request.get(`/ledger/entries.json?tag=${id}`)
  ).json()
  const got = (channel: string, to: string) => entries.find((e) => e.channel === channel && e.to === to)
  expect(got('sms', '+905550000001')!.body).toContain('Merhaba Ece,') // consented to both
  expect(got('email', 'musteri1@example.com')).toBeTruthy()
  expect(got('sms', '+905550000002')).toBeUndefined() // refused SMS
  expect(got('email', 'musteri2@example.com')).toBeTruthy() // but said yes to e-mail
  expect(got('sms', '+905550000003')).toBeUndefined() // no consent record at all
  expect(got('email', 'musteri3@example.com')).toBeUndefined()
  expect(got('sms', '+905550000004')!.body).toMatch(/^Merhaba,/) // no name on record

  // Once sending has begun the brief and the messages only show what went out.
  await step('İstek').click()
  await expect(page.getByLabel('İsteğin')).toHaveValue(BRIEF)
  await expect(page.getByLabel('İsteğin')).toHaveAttribute('readonly')
  await expect(page.getByText('Gönderim başladı; istek ve mesajlar artık değişmez.')).toBeVisible()

  // On a phone: every step fits the window, and its main button is on the screen.
  await page.setViewportSize(PHONE)
  for (const name of ['İstek', 'Kitle', 'Mesajlar', 'Onay', 'Gönderim']) {
    await step(name).click()
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await fitsTheWindow(page, `${name} on a phone`)
    await expect(page.locator('.main')).toBeInViewport()
    await expect(dots).toBeVisible()
    // A tap on the dot in the corner chooses it. Its name is whole on the
    // screen, the strip opens under the dots, and still nothing is wider
    // than the window.
    await dots.tap({ position: { x: 3, y: 3 } })
    await expect(person.getByRole('button', { name: 'Bırak' })).toBeVisible()
    const label = (await tag.boundingBox())!
    expect(label.x).toBeGreaterThanOrEqual(0)
    expect(label.x + label.width).toBeLessThanOrEqual(PHONE.width)
    await fitsTheWindow(page, `${name} with a person chosen on a phone`)
    await person.getByRole('button', { name: 'Bırak' }).tap()
    await expect(person).toHaveCount(0)
  }
  await page.locator('.new').click()
  await fitsTheWindow(page, 'the start on a phone')
  await page.setViewportSize(WIDE)

  // It is in the list of earlier campaigns, with its hour and how many
  // messages went out, and opens from there on the step it is on.
  const inList = page.getByRole('link', { name: /Son 30 günde sepetine/ }).first()
  await expect(inList).toContainText(/\d\d:\d\d/)
  await expect(inList).toContainText(`${(sms + email).toLocaleString('tr-TR')} mesaj gönderildi`)
  await inList.click()
  await expect(stage).toHaveAttribute('data-status', 'done')
  await expect(stage).toHaveAttribute('data-step', 'gonderim')

  // The API sent the people behind the dots, and no phone number or e-mail
  // address with them or with anything else.
  expect(sentToBrowser.some((body) => body.includes('"per_dot"'))).toBe(true)
  for (const body of sentToBrowser) expect(body).not.toMatch(/@|\+90/)
})

test('words that are not understood are shown and asked about, and nothing can be approved', async ({ page }) => {
  const brief = "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan sadık kullanıcılara %30 indirim hatırlatması gönder."
  await writeBrief(page, brief)

  const stage = page.locator('[data-step]')
  await expect(stage).toHaveAttribute('data-status', 'asking', { timeout: 20_000 })
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(page.getByText(/sözünü anlamadım/).first()).toBeVisible()
  // The question is asked, and the phrase it is about is marked in the brief.
  await expect(page.locator('.brief mark.ask')).toHaveText('sadık kullanıcılara')
  // Nobody is chosen while the question is open: every customer is still a dot.
  await expect(page.locator('[data-test="dots"]')).toHaveAttribute('data-dots', '5000')
  // No step past this one opens, by its button or by its address.
  await expect(page.getByRole('button', { name: 'Mesajlara geç' })).toHaveCount(0)
  await expect(page.getByRole('list', { name: 'Adımlar' }).getByRole('button', { name: 'Onay' })).toBeDisabled()
  await page.goto(page.url().replace('/kitle', '/onay'))
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(page.getByRole('button', { name: /mesajı gönder/ })).toHaveCount(0)
  await fitsTheWindow(page, 'the question')

  // The one main button leads back to the brief, which can be written again.
  await page.getByRole('button', { name: 'İsteği düzelt' }).click()
  await expect(stage).toHaveAttribute('data-step', 'istek')
  await expect(page.getByLabel('İsteğin')).toHaveValue(brief)
  await page.getByLabel('İsteğin').fill(BRIEF)
  await expect(page.getByRole('button', { name: 'Yeni kampanya olarak hazırla' })).toBeEnabled()
})

// In the seed nobody in Eskişehir did this in the last day, on any day. The
// person asked for less motion here: nothing on the screen may move.
test('a campaign that would reach nobody stops at the audience, says which phrase emptied it, and moves nothing for a person who asked for less motion', async ({ page, request }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  // The lens over a chosen dot opens at once, without gliding there: the
  // picture of the dots two frames after the key is the picture that stays.
  await page.goto('/')
  const all = page.locator('[data-test="dots"]')
  await expect(all).toHaveAttribute('data-dots', '5000')
  await all.focus()
  await page.keyboard.press('ArrowRight')
  await expect(page.locator('[data-test="tag"]')).toHaveText('Ece')
  await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))
  const atOnce = await all.screenshot()
  await page.waitForTimeout(400)
  expect(atOnce.equals(await all.screenshot()), 'the lens was still moving two frames after the key').toBe(true)

  await writeBrief(
    page,
    "Son 1 günde sepetine ürün ekleyip alışveriş yapmayan Eskişehir'deki kullanıcılara %30 indirim hatırlatması gönder.",
  )

  const stage = page.locator('[data-step]')
  const dots = page.locator('[data-test="dots"]')
  // The rules are not read one by one: the moment the numbers are there,
  // the dots are where they belong. Here that is no dot at all.
  await expect(page.locator('[data-test="left"]').first()).toBeVisible({ timeout: 20_000 })
  // Looked at once, at that moment, and not waited for: with motion the
  // other rows would still be waiting for their turn.
  expect(await page.locator('.funnel li.waits').count()).toBe(0)
  expect(await page.locator('[data-test="left"]').count()).toBe(3)
  await expect(dots).toHaveAttribute('data-dots', '0', { timeout: 1500 })
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0)

  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await expect(page.getByRole('heading', { name: 'Bu isteğe uyan kimse yok' })).toBeVisible()
  // Which phrase left nobody: said in a sentence, on its row and in the brief.
  await expect(page.locator('[data-test="emptied"]')).toContainText('sözünden sonra kimse kalmadı')
  await expect(page.locator('.funnel li.emptied')).toContainText('Bu sözden sonra kimse kalmadı.')
  await expect(page.locator('.brief mark.emptied').first()).toBeVisible()
  expect(await numberOf(page.locator('[data-test="left"]').last())).toBe(0)

  // The messages cannot be opened: not by a button, not by the row of steps,
  // not by the address. The brief can be corrected from here.
  await expect(page.getByRole('button', { name: 'Mesajlara geç' })).toHaveCount(0)
  await expect(page.getByRole('list', { name: 'Adımlar' }).getByRole('button', { name: 'Mesajlar' })).toBeDisabled()
  const id = Number(page.url().match(/kampanya\/(\d+)/)![1])
  await page.goto(`/#/kampanya/${id}/onay`)
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(page.getByRole('button', { name: 'İsteği düzelt' })).toBeVisible()
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0)

  // Asked past the screen, the server writes no text for nobody and approves
  // nothing: the campaign is not "done" with nothing sent.
  const unwritten = await request.post(`/api/campaigns/${id}/write`, { data: {} })
  expect(unwritten.status()).toBe(422)
  const refused = await request.post(`/api/campaigns/${id}/approve`, { data: { version: 1, sms: 0, email: 0 } })
  expect(refused.status()).toBe(409)
  expect((await (await request.get(`/api/campaigns/${id}`)).json()).texts).toEqual([])
  await page.reload()
  await expect(stage).toHaveAttribute('data-status', 'chosen')
  await expect(stage).toHaveAttribute('data-step', 'kitle')
})

test('the built page has its icon, and its folders are not listed', async ({ request }) => {
  expect((await request.get('/favicon.ico')).status()).toBe(200)
  expect((await request.get('/assets/')).status()).toBe(404)
})
