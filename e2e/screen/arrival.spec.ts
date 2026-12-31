import { expect, test, type Page } from '@playwright/test'

// How things come onto the screen: the plan a phrase at a time, the texts a
// letter at a time. Everything is measured in the page itself, at every
// change of the document, from before the click: nothing is waited for and
// then looked at, because what is looked at later says nothing about the
// order things came in. The server, the mock LLM and the stream are real.

// Each test here makes its own campaign and looks only at its own page.
test.describe.configure({ mode: 'parallel' })

const WIDE = { width: 1440, height: 790 }
const PHONE = { width: 390, height: 844 }
// Two rules that narrow the crowd, and a question: "how much" is not written.
const BRIEF = "İstanbul'daki kadın müşterilere güzel bir indirim yapalım."

interface Sample {
  at: number
  // The audience step.
  reading: string | null
  rows: number
  marked: number
  question: boolean
  // The messages step.
  sms: string
  subject: string
  email: string
  caret: string
  canGoOn: boolean
  heading: string
  // Where the boxes stand: nothing above a text that is being typed, and
  // nothing beside it, moves.
  tops: string
}

// Writes down what the screen shows at every change of the document.
const watch = (page: Page) =>
  page.evaluate(() => {
    const samples = ((window as unknown as { samples: Sample[] }).samples = [] as Sample[])
    const text = (hook: string) => document.querySelector(`[data-test="${hook}"]`)?.textContent ?? ''
    const top = (selector: string) => Math.round(document.querySelector(selector)?.getBoundingClientRect().top ?? -1)
    const look = () => {
      const caret = document.querySelector('.caret')?.parentElement?.getAttribute('data-test') ?? ''
      const sample = {
        at: performance.now(),
        reading: document.querySelector('[data-step]')?.getAttribute('data-reading') ?? null,
        rows: document.querySelectorAll('.funnel li').length,
        marked: document.querySelectorAll('.brief mark.read').length,
        question: document.querySelector('[data-test="question"]') !== null,
        sms: text('sms'),
        subject: text('subject'),
        email: text('email'),
        caret,
        canGoOn: [...document.querySelectorAll<HTMLButtonElement>('.actions .main')].some((button) => !button.disabled),
        heading: document.querySelector('h1')?.textContent ?? '',
        tops: [top('h1'), top('.phone'), top('.texts'), Math.round(window.scrollY)].join(' '),
      }
      const last = samples.at(-1)
      if (!last || JSON.stringify({ ...last, at: 0 }) !== JSON.stringify({ ...sample, at: 0 })) samples.push(sample)
    }
    new MutationObserver(look).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true })
  })
const samplesOf = (page: Page): Promise<Sample[]> => page.evaluate(() => (window as unknown as { samples: Sample[] }).samples)

// The letters of a text as they came. Every text on the way is the start of
// the text that stood there in the end, and it never came as one block. How
// many letters a frame brings depends on the machine: on the runner of CI a
// frame came late and brought six, and another one twenty-six. So the size
// of a step is held loosely (never half of the text at once), and what is
// measured strictly does not depend on the machine: the server's view
// changes at most four times a second, and a text that is typed changes
// more often than that. Returns how many times a second the text grew.
function typedAt(looks: { at: number; text: string }[], what: string) {
  const whole = looks.at(-1)!.text
  const grew: number[] = []
  let length = 0
  for (const { at, text } of looks) {
    expect(whole.startsWith(text), `${what}: "${text}" is not the start of "${whole}"`).toBe(true)
    if (text.length === length) continue
    expect(text.length - length, `${what} grew by a block of ${text.length - length} of its ${whole.length} letters`).toBeLessThanOrEqual(Math.max(12, whole.length / 2))
    grew.push(at)
    length = text.length
  }
  return (grew.length - 1) / ((grew.at(-1)! - grew[0]!) / 1000)
}

for (const [name, viewport] of [
  ['a laptop', WIDE],
  ['a phone', PHONE],
] as const) {
  test(`on ${name}: the plan comes a phrase at a time and the texts a letter at a time, in order, and nothing jumps`, async ({ page }) => {
    await page.setViewportSize(viewport)
    await page.goto('/')
    await page.getByLabel('İsteğin').fill(BRIEF)
    await watch(page)
    // On the phone the marketer does not wait: the brief is touched the
    // moment the reading of the plan begins. The touch is made in the page
    // itself, at that very change of the document, so that a machine that
    // is held up cannot make it come late.
    if (viewport === PHONE) {
      await page.evaluate(() => {
        const touch = new MutationObserver(() => {
          if (!document.querySelector('[data-reading]')) return
          touch.disconnect()
          document.querySelector('.brief')!.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }))
        })
        touch.observe(document.body, { subtree: true, attributes: true, childList: true })
      })
    }
    await page.getByRole('button', { name: 'Hazırla' }).click()
    const stage = page.locator('[data-step]')
    const question = page.locator('[data-test="question"]')
    await expect(question).toBeVisible({ timeout: 20_000 })
    await expect(stage).not.toHaveAttribute('data-reading')
    if (viewport === PHONE) {
      // The touch ended the reading at once: no row was ever alone on the
      // screen, and the rows, the phrases and the question came together.
      const hurried = (await samplesOf(page)).filter((sample) => sample.heading !== '' && sample.sms === '')
      expect(hurried.filter((sample) => sample.reading !== null && sample.reading !== '0')).toEqual([])
      expect(hurried.find((sample) => sample.rows > 0)).toMatchObject({ rows: 2, marked: 2, question: true, reading: null })
    }

    // --- The plan ---
    const plan = (await samplesOf(page)).filter((sample) => sample.heading !== '' && sample.sms === '')
    const during = plan.filter((sample) => sample.reading !== null)
    if (viewport === WIDE) {
      // The rows came one after the other: none, one, two. A row whose turn
      // had not come was not on the screen, faint or otherwise.
      expect([...new Set(during.map((sample) => sample.rows))]).toEqual([0, 1, 2])
      for (const sample of during) {
        // A phrase of the brief is filled in with its row, not before.
        expect(sample.marked, `with ${sample.rows} rows, ${sample.marked} phrases were marked`).toBe(sample.rows)
        // The question comes last: not while the rows are still coming.
        expect(sample.question, `the question was there with ${sample.rows} rows, while the plan was being read`).toBe(false)
      }
      // From the first look at the plan to the last thing that moves: three
      // seconds at most. That the schedule keeps to it for any number of rows
      // is shown in arrive.test.ts; here a browser that is held up by the
      // machine gets a tenth more.
      const began = during[0]!.at
      const ended = plan.find((sample) => sample.at > began && sample.reading === null)!.at
      expect(ended - began + 600, `reading the plan took ${Math.round(ended - began)} ms and the last movement 600 more`).toBeLessThanOrEqual(3300)
      expect(ended - began).toBeGreaterThan(600)
    }
    const ended = (await samplesOf(page)).findLast((sample) => sample.reading !== null)!.at

    // A tap on a ready answer: only what changed moves. The two rows that
    // stay are the same elements as before, and no row is read again.
    await page.evaluate(() => document.querySelectorAll('.funnel li').forEach((row) => row.setAttribute('data-was-here', '')))
    await question.getByRole('button', { name: '%10' }).click()
    await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
    await expect(page.locator('.funnel li')).toHaveCount(3)
    await expect(page.locator('.funnel li[data-was-here]')).toHaveCount(2)
    expect((await samplesOf(page)).filter((sample) => sample.at > ended && sample.reading !== null)).toEqual([])

    // --- The texts ---
    await page.getByRole('button', { name: 'Mesajlara geç' }).click()
    await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 20_000 })
    const typing = (await samplesOf(page)).filter((sample) => sample.heading.startsWith('Mesajlar'))
    const last = typing.at(-1)!
    // Never a block, and far more often than the server sends: typed.
    const looks = (piece: 'sms' | 'subject' | 'email') => typing.map((sample) => ({ at: sample.at, text: sample[piece] }))
    for (const piece of ['sms', 'subject', 'email'] as const) {
      expect(typedAt(looks(piece), `the ${piece}`), `the ${piece} grew this many times a second`).toBeGreaterThan(6)
    }
    expect(last.sms).toMatch(/^Merhaba Ece, .*%10 indirim/)
    for (const sample of typing) {
      // In order: the SMS, then the subject, then the body; the caret is
      // where the letters come.
      if (sample.subject !== '') expect(sample.sms, 'the subject began before the SMS was whole').toBe(last.sms)
      if (sample.email !== '') expect(sample.subject, 'the body began before the subject was whole').toBe(last.subject)
      if (sample.sms !== '' && sample.sms !== last.sms) expect(sample.caret).toBe('sms')
      if (sample.subject !== '' && sample.subject !== last.subject) expect(sample.caret).toBe('subject')
      if (sample.email !== '' && sample.email !== last.email) expect(sample.caret).toBe('email')
      // The way on opens when the last letter is on the screen.
      if (sample.email !== last.email) expect(sample.canGoOn, `"Son kontrole geç" was open at "${sample.email}"`).toBe(false)
      if (sample.email !== last.email) expect(sample.heading).toBe('Mesajlar yazılıyor')
    }
    expect(last.canGoOn).toBe(true)
    expect(last.caret).toBe('')
    // While the boxes filled, nothing stood elsewhere than before.
    expect([...new Set(typing.map((sample) => sample.tops))], 'the heading, the boxes or the page moved').toHaveLength(1)

    // Another choice of recipient, and coming back to the step, type nothing again.
    await watch(page)
    await page.getByLabel('Adı kayıtlı olmayan biri', { exact: true }).check()
    await expect(page.locator('[data-test="sms"]')).toHaveText(/^Merhaba, /)
    await page.getByRole('button', { name: 'Kitleye dön' }).click()
    await page.getByRole('button', { name: 'Mesajlara geç' }).click()
    await expect(page.locator('[data-test="sms"]')).toHaveText(last.sms)
    for (const sample of await samplesOf(page)) {
      expect(sample.caret, 'a text that was written was typed again').toBe('')
      // Whole at every look, with or without the name: it ends as it ended.
      if (sample.heading.startsWith('Mesajlar')) expect(sample.email.slice(-30)).toBe(last.email.slice(-30))
    }
  })
}

test('for a person who asked for less motion the plan and the texts are simply there', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/')
  await page.getByLabel('İsteğin').fill(BRIEF)
  await watch(page)
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const question = page.locator('[data-test="question"]')
  await expect(question).toBeVisible({ timeout: 20_000 })
  // Nothing was read row by row: the first look that had a row had both, and the question.
  const plan = await samplesOf(page)
  expect(plan.filter((sample) => sample.reading !== null)).toEqual([])
  expect(plan.find((sample) => sample.rows > 0)).toMatchObject({ rows: 2, marked: 2, question: true })
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0)

  await question.getByRole('button', { name: '%10' }).click()
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 20_000 })
  // The texts came as the server sent them, a few times a second, and were
  // not typed.
  const texts = (await samplesOf(page)).filter((sample) => sample.heading.startsWith('Mesajlar'))
  const grew = texts.filter((sample, i) => i > 0 && sample.sms + sample.subject + sample.email !== texts[i - 1]!.sms + texts[i - 1]!.subject + texts[i - 1]!.email)
  const whole = texts.at(-1)!
  // n growths are n - 1 steps: at the server's four a second, five growths in
  // one second are four a second, not five.
  expect((grew.length - 1) / ((grew.at(-1)!.at - grew[0]!.at) / 1000), 'the texts grew this many times a second').toBeLessThan(5)
  expect(whole.sms).toMatch(/^Merhaba Ece, /)
  expect(await page.evaluate(() => document.getAnimations().length)).toBe(0)
})

// The answer to a tap is the view as it was right after the tap: "being read
// again". The stream may already have brought the new plan when that answer
// arrives. An older view must not be put over a newer one: the screen would
// stay at "being read" with nothing more to come.
test('an answer to a tap that arrives after the new plan does not put the older view back', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('İsteğin').fill('Kadın müşterilere güzel bir indirim yapalım.')
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const question = page.locator('[data-test="question"]')
  await expect(question).toBeVisible({ timeout: 20_000 })
  // The real answer of the server, held back for a second and a half.
  await page.route('**/api/campaigns/*/say', async (route) => {
    const response = await route.fetch()
    await new Promise((done) => setTimeout(done, 1500))
    await route.fulfill({ response })
  })
  const answered = page.waitForResponse((response) => response.url().endsWith('/say'))
  await question.getByRole('button', { name: '%10' }).click()
  // The stream brings the new plan while the answer is still on its way.
  await expect(page.locator('.funnel b').last()).toHaveText('Mesajda verilecek söz: %10 indirim')
  await answered
  await expect(page.locator('[data-step]')).toHaveAttribute('data-status', 'chosen')
  await expect(page.getByRole('button', { name: 'Mesajlara geç' })).toBeEnabled()
  await page.waitForTimeout(300)
  await expect(page.locator('[data-step]')).toHaveAttribute('data-status', 'chosen')
})

// The texts are written from the moment the server is asked for them, and
// the step opens when its answer arrives. When the answer is late the stream
// has already brought letters: the step opens with them, and from its first
// look on every state of the SMS continues the one before it.
test('an answer to "write" that arrives after the first letters opens the step with them, and none is taken back', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('İsteğin').fill('Kadın müşterilere %20 indirimi duyur.')
  await page.getByRole('button', { name: 'Hazırla' }).click()
  const stage = page.locator('[data-step]')
  await expect(stage).toHaveAttribute('data-status', 'chosen', { timeout: 20_000 })
  await expect(stage).not.toHaveAttribute('data-reading')
  // The real answer of the server, held back until it has letters of the SMS
  // and the stream, which looks four times a second, has brought them.
  await page.route('**/api/campaigns/*/write', async (route) => {
    const response = await route.fetch()
    const { id } = await response.json()
    await expect
      .poll(async () => {
        const now = await (await page.request.get(`/api/campaigns/${id}`)).json()
        return now.texts.find((one: { channel: string }) => one.channel === 'sms').body.length
      }, { intervals: [100] })
      .toBeGreaterThan(0)
    await new Promise((done) => setTimeout(done, 600))
    await route.fulfill({ response })
  })
  // Every state of the SMS from the moment its box is there.
  await page.evaluate(() => {
    const seen = ((window as unknown as { seen: string[] }).seen = [] as string[])
    new MutationObserver(() => {
      const now = document.querySelector('[data-test="sms"]')?.textContent
      if (now != null && now !== seen.at(-1)) seen.push(now)
    }).observe(document.body, { subtree: true, childList: true, characterData: true })
  })
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.getByRole('heading', { name: 'Mesajları oku' })).toBeVisible({ timeout: 20_000 })
  const seen = await page.evaluate(() => (window as unknown as { seen: string[] }).seen)
  expect(seen[0], 'the step opened with the letters that had arrived').toMatch(/^Merhaba/)
  seen.forEach((now, i) => {
    if (i > 0) expect(now.startsWith(seen[i - 1]!), `the screen went back from “${seen[i - 1]}” to “${now}”`).toBe(true)
  })
})
