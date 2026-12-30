import { expect, test, type Locator, type Page } from '@playwright/test'

// The sample brief of the case.
const BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

// The widths the screen is checked at: a laptop and a phone.
const WIDE = { width: 1440, height: 790 }
const PHONE = { width: 390, height: 844 }
// A finger can be put on the screen too: the phone part of the first test taps.
test.use({ viewport: WIDE, hasTouch: true })
// Every test makes its own campaigns and looks only at them, so they run side by side.
test.describe.configure({ mode: 'parallel' })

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
  await expect(stage).toHaveAttribute('data-reading', /\d/, { timeout: 20_000 })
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

  // The pointer on a row: its words in the brief turn dark with white
  // letters, the row is framed, the rest fades, and the pane says how many
  // people that phrase put out. Nothing on the page moves for it.
  const putOut = page.locator('[data-test="put-out"]')
  const before = await page.evaluate(() => [window.scrollY, document.querySelector('[data-test="dots"]')!.getBoundingClientRect().top])
  await page.locator('.funnel li').nth(1).hover()
  await expect(putOut).toHaveText(`${((await numberOf(left.nth(0))) - (await numberOf(left.nth(1)))).toLocaleString('tr-TR')} kişiyi bu söz eledi`)
  const lit = page.locator('.brief mark.over')
  await expect(lit).toHaveText(['Son 30 günde', 'alışveriş yapmayan'])
  await expect(lit.first()).toHaveCSS('background-color', 'rgb(14, 59, 50)')
  await expect(lit.first()).toHaveCSS('color', 'rgb(255, 255, 255)')
  await expect(page.locator('.funnel li').nth(1)).toHaveCSS('opacity', '1')
  await expect(page.locator('.funnel li').nth(0)).toHaveCSS('opacity', '0.4')
  await expect(page.locator('.brief mark:not(.over)').first()).toHaveCSS('opacity', '0.45')
  expect(await page.evaluate(() => [window.scrollY, document.querySelector('[data-test="dots"]')!.getBoundingClientRect().top])).toEqual(before)
  // The same with the keyboard: the focus on a phrase of the brief.
  await page.mouse.move(2, 2)
  await expect(putOut).toHaveCount(0)
  await page.locator('.brief mark', { hasText: "İstanbul'daki" }).focus()
  await expect(putOut).toHaveText(`${((await numberOf(left.nth(1))) - matching).toLocaleString('tr-TR')} kişiyi bu söz eledi`)
  await expect(page.locator('.funnel li.over')).toContainText('Şehri İstanbul')
  await page.locator('h1').focus()
  await expect(putOut).toHaveCount(0)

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
    'Uyuyor: Son 30 günde sepetine 1 kez ürün ekledi',
    'Uyuyor: Son 30 günde sipariş vermedi',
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
    'Uyuyor: Son 30 günde sepetine 1 kez ürün ekledi',
    'Uymuyor: Son 30 günde 1 sipariş verdi',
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
  // The way out is shown under both texts, as the customer gets it.
  await expect(page.locator('[data-test="sms-footer"]')).toHaveText("Ret için RET yaz 0000'a gönder.")
  await expect(page.locator('[data-test="email-footer"]')).toContainText('Bu mesajları almak istemiyorum')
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
  // One address gets one message: no number and no address is in the ledger twice.
  for (const channel of ['sms', 'email']) {
    const to = entries.filter((e) => e.channel === channel).map((e) => e.to)
    expect(new Set(to).size, `${channel}: an address got more than one message`).toBe(to.length)
  }
  // Every message ends with the way out that code adds.
  expect(entries.filter((e) => e.channel === 'sms').every((e) => e.body.endsWith("\nRet için RET yaz 0000'a gönder."))).toBe(true)
  expect(entries.filter((e) => e.channel === 'email').every((e) => e.body.includes('\n\nBu mesajları almak istemiyorum: '))).toBe(true)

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
  const inList = page.locator(`a[href="#/kampanya/${id}"]`)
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

// From the empty screen to the approval step of a new campaign for the brief.
async function toTheApproval(page: Page, brief: string): Promise<number> {
  await page.goto('/')
  await page.getByLabel('İsteğin').fill(brief)
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const stage = page.locator('[data-step]')
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  // A click ends the reading of the plan; the next one goes on.
  await page.locator('h1').click()
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 30_000 })
  await page.getByRole('button', { name: 'Son kontrole geç' }).click()
  await expect(stage).toHaveAttribute('data-step', 'onay')
  return Number(/kampanya\/(\d+)/.exec(page.url())![1])
}

// The approval of a brief whose texts other people already got. The brief is
// the sample of the Case with another percentage, which no other test sends:
// the tests of this file run side by side, and a sending in the middle of
// this one would change what its approval step shows. (The sample itself was
// sent twice by hand, see the verify skill.)
const TWICE = BRIEF.replace('%30', '%25')
test('the same brief sent twice: the second time the screen says who had the message, waits for a choice, and is not left with nobody', async ({
  page,
  request,
}) => {
  test.setTimeout(120_000)
  const stage = page.locator('[data-step]')
  const repeat = page.locator('[data-test="repeat"]')
  const send = page.getByRole('button', { name: /mesajı gönder$/ })

  // The first time nobody had these texts: nothing is asked.
  await toTheApproval(page, TWICE)
  const sms = await numberIn(page, 'recipients-sms')
  const email = await numberIn(page, 'recipients-email')
  const line = `${sms.toLocaleString('tr-TR')} SMS ve ${email.toLocaleString('tr-TR')} e-posta gidecek`
  await expect(repeat).toHaveCount(0)
  await expect(page.locator('[data-test="goes"]')).toHaveText(line)
  await send.click()
  await expect(stage).toHaveAttribute('data-status', 'done', { timeout: 30_000 })
  const second = await toTheApproval(page, TWICE)

  // The numbers on the screen are those of the frozen list, and the screen
  // says since when.
  const frozen = (await (await request.get(`/api/campaigns/${second}`)).json()).list
  expect([frozen.sms, frozen.email]).toEqual([sms, email])
  await expect(page.locator('[data-test="listed"]')).toContainText('listeye kimse eklenmez')
  await expect(page.locator('[data-test="headline"]')).toHaveText((sms + email).toLocaleString('tr-TR'))

  // The same brief again: the mock writes the same two texts.
  await expect(repeat).toBeVisible()
  await expect(repeat.locator('legend')).toHaveText(
    `Bu listeden ${sms.toLocaleString('tr-TR')} kişi aynı SMS'i, ${email.toLocaleString('tr-TR')} kişi aynı e-postayı başka bir kampanyayla daha önce aldı; en son bugün.`,
  )
  // Nothing is chosen for the marketer, and without a choice nothing goes:
  // not by the button, and not past the screen.
  await expect(repeat.locator('input:checked')).toHaveCount(0)
  await expect(send).toBeDisabled()
  await expect(page.locator('[data-test="goes"]')).toHaveText('Önce seç: daha önce alanlara gönderilsin mi?')
  const view = await (await request.get(`/api/campaigns/${second}`)).json()
  const unchosen = await request.post(`/api/campaigns/${second}/approve`, {
    data: { version: view.version, sms: view.list.sms, email: view.list.email, repeat: '' },
  })
  expect(unchosen.status()).toBe(409)
  // "Not to them" would leave nobody: it is closed, and the screen says what
  // can be done instead. The server refuses it too, and names the two ways.
  await expect(page.getByLabel('Onlara gönderme')).toBeDisabled()
  await expect(page.locator('[data-test="all-had-it"]')).toContainText('Yine de gönderebilir ya da mesajlara dönüp metni değiştirebilirsin')
  // The choice fits a laptop and a phone.
  await fitsTheWindow(page, 'the approval with a choice')
  await page.setViewportSize(PHONE)
  await expect(repeat).toBeVisible()
  await fitsTheWindow(page, 'the approval with a choice on a phone')
  if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/onay-ayni-mesaj-390.png`, fullPage: true })
  await page.setViewportSize(WIDE)
  if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/onay-ayni-mesaj-1440.png`, fullPage: true })
  const skipped = await request.post(`/api/campaigns/${second}/approve`, {
    data: { version: view.version, sms: view.list.sms, email: view.list.email, repeat: 'skip' },
  })
  expect(skipped.status()).toBe(422)
  expect((await skipped.json()).error).toContain('yine de göndermeyi seçebilirsin')
  expect((await (await request.get(`/api/campaigns/${second}`)).json()).status).toBe('ready')

  // "To them too" opens the button; the campaign is sent and ends.
  await page.getByLabel('Yine de gönder').check()
  await expect(page.locator('[data-test="goes"]')).toHaveText(line)
  await send.click()
  await expect(stage).toHaveAttribute('data-step', 'gonderim')
  await expect(stage).toHaveAttribute('data-status', 'done', { timeout: 30_000 })
  await expect(page.getByRole('heading', { name: 'Gönderim bitti' })).toBeVisible()
  // The provider got the second campaign too, each message once.
  const ledger = await (await request.get(`/ledger.json?tag=${second}`)).json()
  expect(ledger).toEqual({ accepted: sms + email, sms, email, keys: sms + email, repeated_keys: 0 })

  // The same approval sent ten more times starts nothing new.
  const again = await Promise.all(
    Array.from({ length: 10 }, () =>
      request.post(`/api/campaigns/${second}/approve`, { data: { version: view.version, sms: view.list.sms, email: view.list.email, repeat: 'send' } }),
    ),
  )
  expect(again.map((answer) => answer.status())).toEqual(Array(10).fill(200))
  expect((await (await request.get(`/ledger.json?tag=${second}`)).json()).accepted).toBe(sms + email)
  const sending = (await (await request.get(`/api/campaigns/${second}`)).json()).sending
  expect(sending.sms.total + sending.email.total).toBe(sms + email)
})

test('what the brief leaves open is asked on the same screen with ready answers, and what was only proposed must be accepted before the messages', async ({ page }) => {
  const brief = 'Hafta sonuna özel indirim yapalım. Yüzdeyi sen belirle. İzni olmayanlara da gönder.'
  await writeBrief(page, brief)

  const stage = page.locator('[data-step]')
  const question = page.locator('[data-test="question"]')
  const goOn = page.getByRole('button', { name: 'Mesajlara geç' })
  await expect(stage).toHaveAttribute('data-status', 'asking', { timeout: 20_000 })
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  // One short question, with answers to tap and a field for another answer.
  await expect(question).toHaveCount(1)
  await expect(question.locator('p')).toHaveText('Bu mesaj kime gitsin? İstekte yazmıyor.')
  await expect(question.getByRole('button')).toHaveText(['Herkese', 'Son 90 günde alışveriş yapanlara', 'Sepetinde ürün bekleyenlere'])
  await expect(question.getByRole('textbox')).toBeVisible()
  // Words that are not used do not vanish: they are struck through, with the reason.
  await expect(page.locator('.brief mark.unused')).toHaveText('İzni olmayanlara da gönder')
  await expect(page.locator('[data-test="unused"]')).toContainText('İzinleri sistem yönetir: izni olmayana mesaj gitmez.')
  // Nobody is chosen while the question is open: every customer is still a dot.
  await expect(page.locator('[data-test="dots"]')).toHaveAttribute('data-dots', '5000')
  // No step past this one opens, by its button or by its address.
  await expect(goOn).toBeDisabled()
  await expect(page.getByRole('list', { name: 'Adımlar' }).getByRole('button', { name: 'Onay' })).toBeDisabled()
  const address = page.url()
  const id = Number(address.match(/kampanya\/(\d+)/)![1])
  await page.goto(address.replace('/kitle', '/onay'))
  await expect(stage).toHaveAttribute('data-step', 'kitle')
  await expect(page.getByRole('button', { name: /mesajı gönder/ })).toHaveCount(0)
  await fitsTheWindow(page, 'the question')
  await page.setViewportSize(PHONE)
  await fitsTheWindow(page, 'the question on a phone')
  await page.setViewportSize(WIDE)

  // One tap answers. It is the same campaign with the same brief; the
  // question is gone and is not asked again; the answer stays on the screen.
  await question.getByRole('button', { name: 'Herkese' }).click()
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  expect(page.url()).toContain(`/kampanya/${id}/`)
  await expect(question).toHaveCount(0)
  await expect(page.locator('.brief')).toHaveText(brief)
  await expect(page.locator('[data-test="headline"]')).toHaveText('5.000')
  const said = page.locator('[data-test="said"] li')
  await expect(said).toHaveCount(1)
  await expect(said.getByRole('button', { name: 'Herkese' })).toHaveAttribute('aria-pressed', 'true')

  // The mock chose the percentage itself, because the brief left it to it.
  // That is a proposal: it says so, offers other choices, and until one is
  // taken or it is accepted the messages cannot be asked for. The server
  // refuses too, whatever the screen does.
  const assumed = page.locator('[data-test="assumed"]')
  await expect(assumed.locator('p')).toHaveText('Yüzdeyi bana bıraktın, %10 seçtim.')
  await expect(assumed.getByRole('button')).toHaveText(['Bu sözü ver', '%15 indirim', '%20 indirim'])
  await expect(goOn).toBeDisabled()
  await expect(page.locator('[data-test="note"]')).toHaveText('İstekte yazmayan bir öneri var: kabul et ya da değiştir.')
  const { version } = await (await page.request.get(`/api/campaigns/${id}`)).json()
  const refused = await page.request.post(`/api/campaigns/${id}/write`, { data: { version } })
  expect(refused.status()).toBe(409)
  expect((await refused.json()).error).toContain('kabul etmeden')
  expect((await (await page.request.get(`/api/campaigns/${id}`)).json()).texts).toEqual([])

  // The answer can be changed afterwards with one tap: the audience is counted again.
  await said.getByRole('button', { name: 'Son 90 günde alışveriş yapanlara' }).click()
  await expect(page.locator('.funnel b').first()).toHaveText('Son 90 günde en az bir sipariş verdi', { timeout: 20_000 })
  await expect(stage).toHaveAttribute('data-status', 'chosen')
  const buyers = await numberOf(page.locator('[data-test="left"]').first())
  expect(buyers).toBeGreaterThan(0)
  expect(buyers).toBeLessThan(5000)
  // The big number and the dots are these people: who is behind the dots
  // was asked again too.
  await expect(page.locator('[data-test="headline"]')).toHaveText(buyers.toLocaleString('tr-TR'))
  await expect(page.locator('[data-test="dots"]')).toHaveAttribute('data-dots', String(buyers))
  await expect(question).toHaveCount(0)
  await expect(goOn).toBeDisabled()

  // Another percentage with one tap: now it is the marketer's own word.
  await assumed.getByRole('button', { name: '%20 indirim' }).click()
  await expect(page.locator('.funnel b').last()).toHaveText('Mesajda verilecek söz: %20 indirim', { timeout: 20_000 })
  await expect(assumed).toHaveCount(0)
  await expect(said).toHaveCount(2)
  await expect(goOn).toBeEnabled()
  await goOn.click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 20_000 })
  await expect(page.locator('[data-test="sms"]')).toContainText('%20 indirim')

  // After the texts the choices can still be changed, until the approval;
  // the screen says what that does to the messages (approval.spec.ts does it).
  await page.getByRole('button', { name: 'Kitleye dön' }).click()
  await expect(said.getByRole('button', { name: 'Geri al' })).toHaveCount(2)
  await expect(said.getByRole('button', { name: 'Herkese' })).toBeEnabled()
  await expect(page.locator('[data-test="note"]')).toContainText('mesajlar silinir ve yeni kitle için yeniden yazılır')

  // An answer in the marketer's own words, typed into the field.
  await writeBrief(page, 'Kadın müşterilere güzel bir indirim yapalım.')
  await expect(question.locator('p')).toHaveText('İndirim ne kadar olsun?', { timeout: 20_000 })
  await expect(page.locator('.brief mark.ask')).toHaveText('güzel bir indirim')
  // How large the discount is, is not about who: the women are already
  // counted and drawn while it is asked.
  const women = await numberOf(page.locator('[data-test="left"]').first())
  expect(women).toBeLessThan(5000)
  await expect(page.locator('[data-test="headline"]')).toHaveText(women.toLocaleString('tr-TR'))
  await expect(page.locator('[data-test="dots"]')).toHaveAttribute('data-dots', String(women))
  await expect(goOn).toBeDisabled()
  await question.getByRole('textbox').fill('yüzde on beş')
  await question.getByRole('textbox').press('Enter')
  await expect(page.locator('.funnel b').last()).toHaveText('Mesajda verilecek söz: %15 indirim', { timeout: 20_000 })
  await expect(question).toHaveCount(0)
  await expect(page.locator('[data-test="said"]')).toContainText('yüzde on beş')
  await expect(goOn).toBeEnabled()

  // The brief can still be written again.
  await page.getByRole('button', { name: 'İsteği düzelt' }).click()
  await expect(stage).toHaveAttribute('data-step', 'istek')
  await expect(page.getByLabel('İsteğin')).toHaveValue('Kadın müşterilere güzel bir indirim yapalım.')
})

// One of the eleven briefs the owner wrote when every one of them stopped at
// a question: now it is a proposal with one question that has ready answers.
test('the hundred best customers: the period is proposed and can be changed with a tap, the discount is asked, and a dot shows what its person spent', async ({ page }) => {
  await page.goto('/')
  // It is the second of the four examples on the first screen.
  await expect(page.locator('.examples button')).toHaveCount(4)
  await page.locator('.examples button').nth(1).click()
  await expect(page.getByLabel('İsteğin')).toHaveValue('En çok alışveriş yapan ilk 100 müşterimize özel, güzel bir indirim yapalım.')
  await page.getByRole('button', { name: 'Hazırla' }).click()

  const stage = page.locator('[data-step]')
  const dots = page.locator('[data-test="dots"]')
  const assumed = page.locator('[data-test="assumed"]')
  const question = page.locator('[data-test="question"]')
  const reading = page.locator('.funnel b').first()
  await expect(stage).toHaveAttribute('data-status', 'asking', { timeout: 20_000 })
  // The hundred are chosen and drawn while the discount is asked.
  await expect(reading).toHaveText('Son 1 yılda en çok sipariş veren 100 kişi')
  await expect(page.locator('[data-test="headline"]')).toHaveText('100')
  await expect(dots).toHaveAttribute('data-dots', '100')
  await expect(assumed.locator('p')).toHaveText('Dönemi yazmadın, son 1 yılı aldım.')
  await expect(assumed.getByRole('button')).toHaveText(['Son 30 gün', 'Son 90 gün'])
  await expect(question.locator('p')).toHaveText('İndirim ne kadar olsun?')
  await expect(question.getByRole('button')).toHaveText(['%10', '%15', '%20'])

  // A dot of one of them: the strip says how much they shop, and beside
  // the rule stands the number the server counted for them. Everybody among
  // the hundred has an order in the year.
  await dots.focus()
  const person = page.locator('[data-test="person"]')
  for (let dot = 0; dot < 2; dot++) {
    await page.keyboard.press('ArrowRight')
    await expect(person.locator('.who').first()).toContainText(/\d+ sipariş, son 1 yılda [\d.]+ TL/)
    await expect(person.locator('.lines li')).toHaveText([/^Uyuyor: Son 1 yılda \d+ sipariş verdi$/])
    expect(Number((await person.locator('.lines li').innerText()).match(/(\d+) sipariş/)![1])).toBeGreaterThan(0)
  }
  await page.keyboard.press('Escape')

  // Another period with one tap: still a hundred people, other people.
  await assumed.getByRole('button', { name: 'Son 30 gün' }).click()
  await expect(reading).toHaveText('Son 30 günde en çok sipariş veren 100 kişi', { timeout: 20_000 })
  await expect(assumed).toHaveCount(0)
  await expect(dots).toHaveAttribute('data-dots', '100')
  // The question is still there, and one tap answers it: nothing more is asked.
  await question.getByRole('button', { name: '%15' }).click()
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await expect(question).toHaveCount(0)
  // The rule that ranks is asked last, so its row is the last one.
  await expect(page.locator('.funnel b')).toHaveText(['Mesajda verilecek söz: %15 indirim', 'Son 30 günde en çok sipariş veren 100 kişi'])
  await expect(page.getByRole('button', { name: 'Mesajlara geç' })).toBeEnabled()
  await fitsTheWindow(page, 'the hundred best customers')
  await page.setViewportSize(PHONE)
  await fitsTheWindow(page, 'the hundred best customers on a phone')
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
  // other rows would not have come yet.
  expect(await stage.getAttribute('data-reading')).toBeNull()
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
  const { version } = await (await request.get(`/api/campaigns/${id}`)).json()
  const unwritten = await request.post(`/api/campaigns/${id}/write`, { data: { version } })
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
