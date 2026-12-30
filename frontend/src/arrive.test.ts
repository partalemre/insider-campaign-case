import { expect, test } from 'vitest'
import { BEHIND_MS, READING_MS, SETTLE_MS, TYPING_RATE, keysOf, paceOf, rateOf, sharedStart, typedOf, typedOn } from './arrive'

test('a plan is read within three seconds, however many rows it has', () => {
  for (let rows = 0; rows <= 14; rows++) {
    const { first, each } = paceOf(rows)
    // The rows, then the questions, then the last movement.
    expect(first + rows * each + SETTLE_MS).toBeLessThanOrEqual(READING_MS)
    expect(each).toBeGreaterThan(100)
  }
  // A short plan is not hurried: its rows can be read as they come.
  expect(paceOf(2).each).toBe(650)
})

test('a row is the same row while it reads the same and came from the same words', () => {
  const before = keysOf([
    { reading: 'Cinsiyeti kadın', words: 'Kadın' },
    { reading: 'Son 1 yılda en çok sipariş veren 100 kişi', words: 'ilk 100' },
  ])
  const after = keysOf([
    { reading: 'Cinsiyeti kadın', words: 'Kadın' },
    { reading: 'Son 30 günde en çok sipariş veren 100 kişi', words: 'ilk 100' },
  ])
  expect(after[0]).toBe(before[0])
  expect(after[1]).not.toBe(before[1])
  // Two rows that read alike still have keys of their own.
  expect(new Set(keysOf([{ reading: 'a', words: 'b' }, { reading: 'a', words: 'b' }])).size).toBe(2)
})

// The text as the server sends it: at these milliseconds this many letters
// have arrived in all. Returns, for every letter, how long after its arrival
// it was typed, and the largest number of letters typed in one frame.
function type(arrivals: [at: number, letters: number][], frame = 1000 / 60) {
  const arrivedAt: number[] = []
  const late: number[] = []
  let shown = 0
  let rate = TYPING_RATE
  let most = 0
  for (let now = 0, next = 0; late.length < arrivals.at(-1)![1]; now += frame) {
    while (next < arrivals.length && arrivals[next]![0] <= now) {
      while (arrivedAt.length < arrivals[next]![1]) arrivedAt.push(arrivals[next]![0])
      next++
    }
    rate = rateOf(rate, arrivedAt.length - shown)
    const to = typedOn(shown, arrivedAt.length, rate, frame)
    most = Math.max(most, Math.floor(to) - Math.floor(shown))
    for (let letter = Math.floor(shown); letter < Math.floor(to); letter++) late.push(now + frame - arrivedAt[letter]!)
    shown = to
    if (now > 60_000) throw new Error('the text was never finished')
  }
  return { late: Math.max(...late), most }
}

test('letters are typed one after the other, and never more than two seconds behind', () => {
  // As the mock sends an SMS: a few letters every quarter of a second.
  const calm = type([[0, 12], [250, 30], [500, 44], [750, 61], [1000, 80], [1250, 96]])
  expect(calm.most).toBeLessThanOrEqual(2)
  expect(calm.late).toBeLessThanOrEqual(BEHIND_MS)
  // 140 letters at once, as the owner saw: it hurries, a few letters a
  // frame, and is done in time.
  const burst = type([[0, 140]])
  expect(burst.most).toBeLessThanOrEqual(3)
  expect(burst.late).toBeLessThanOrEqual(BEHIND_MS)
  // More arrives while it is still catching up.
  const piling = type([[0, 140], [900, 400], [1300, 900]])
  expect(piling.late).toBeLessThanOrEqual(BEHIND_MS)
  // On a machine that draws four frames a second the letters come in larger
  // steps, and the text is still not behind: a frame more at the most.
  const held = type([[0, 140], [900, 400], [1300, 900]], 250)
  expect(held.late).toBeLessThanOrEqual(BEHIND_MS + 250)
  // With nothing waiting it types calmly again.
  expect(rateOf(400, 0)).toBe(TYPING_RATE)
})

test('the typing never goes back, whatever the clock says', () => {
  // The time of a frame may lie before the moment the typing was asked for.
  for (const ms of [-900, -7.9, -0.1, 0]) {
    expect(typedOn(0, 0, TYPING_RATE, ms)).toBe(0)
    expect(typedOn(16, 16, TYPING_RATE, ms)).toBe(16)
    expect(typedOn(16, 40, TYPING_RATE, ms)).toBe(16)
  }
})

test('the caret stands in the first piece that is not finished: the subject before the body', () => {
  const letters = (text: string) => Array.from(text)
  const sms = { letters: letters('Merhaba Ece'), whole: true }
  const subject = { letters: letters('Konu'), whole: true }
  const body = { letters: letters('Merhaba'), whole: false }
  expect(typedOf([sms, subject, body], 3)).toEqual({ texts: ['Mer', '', ''], caret: 0 })
  expect(typedOf([sms, subject, body], 13.9)).toEqual({ texts: ['Merhaba Ece', 'Ko', ''], caret: 1 })
  // The body is all typed, but more of it will come: the caret waits there.
  expect(typedOf([sms, subject, body], 22)).toEqual({ texts: ['Merhaba Ece', 'Konu', 'Merhaba'], caret: 2 })
  expect(typedOf([sms, subject, { ...body, whole: true }], 22).caret).toBe(-1)
  // While the SMS is not whole, nothing of the e-mail is shown.
  expect(typedOf([{ ...sms, whole: false }, subject, body], 99)).toEqual({ texts: ['Merhaba Ece', '', ''], caret: 0 })
})

test('when a text is replaced, what is typed stays as far as the two agree', () => {
  expect(sharedStart(Array.from('Merhaba Ece, %20'), Array.from('Merhaba Ece, sepetin'))).toBe(13)
  expect(sharedStart([], Array.from('a'))).toBe(0)
})

// A text that the check had corrected: the sentences are found again, only
// the new ones are marked, and what is on the screen never goes back.
import { sentencesOf, shownAfter, swappedOf } from './arrive'

test('a corrected text changes only the sentences that changed, where they stand', () => {
  const first = 'Merhaba Ece, sana özel %20 indirim seni bekliyor. Son gün yarın, kaçırma!\n\nİyi alışverişler.'
  const second = 'Merhaba Ece, sana özel %20 indirim seni bekliyor. Seni bekliyoruz.\n\nİyi alışverişler.'
  expect(sentencesOf(first)).toEqual(['Merhaba Ece, sana özel %20 indirim seni bekliyor. ', 'Son gün yarın, kaçırma!\n\n', 'İyi alışverişler.'])
  expect(sentencesOf(first).join('')).toBe(first)
  expect(sentencesOf('')).toEqual([])
  expect(sentencesOf('Sonu noktasız bir konu')).toEqual(['Sonu noktasız bir konu'])
  expect(swappedOf(first, second)).toEqual([false, true, false])
  expect(swappedOf(first, first)).toEqual([false, false, false])

  const was = Array.from(first)
  const is = Array.from(second)
  // All of the first text is on the screen: the corrected one stands there whole, at once.
  expect(shownAfter(was.length, was, is)).toBe(is.length)
  // The typing had not reached the sentence that changed: it goes on into the new text.
  expect(shownAfter(20, was, is)).toBe(20)
  // It had reached it: the new text stands there whole; never fewer letters of what both share.
  expect(shownAfter(60, was, is)).toBe(is.length)
  // A text that only grew is typed on.
  expect(shownAfter(10, was.slice(0, 10), was)).toBe(10)
})
