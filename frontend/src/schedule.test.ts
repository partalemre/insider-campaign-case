import { expect, test } from 'vitest'
import { atMoment, isAhead, momentMissing, momentOf, sendLabel, startsLine, suggestLine, waitingTitle, wallOf, whenMissing } from './schedule'

// Half past midnight of 1 January in Istanbul, still 31 December in UTC.
const newYear = new Date('2026-12-31T21:30:20Z')
const now = new Date('2026-12-31T08:00:20+03:00')
const at = '2027-01-01T09:00'

test('the present minute is the one on the clock of Istanbul, wherever the browser is', () => {
  expect(wallOf(now)).toBe('2026-12-31T08:00')
  expect(wallOf(newYear)).toBe('2027-01-01T00:30')
  // Midnight is 00, not 24.
  expect(wallOf(new Date('2026-12-31T21:00:00Z'))).toBe('2027-01-01T00:00')
})

test('only a whole moment after the present minute is ahead', () => {
  expect(isAhead('2026-12-31T08:01', now)).toBe(true)
  expect(isAhead('2026-12-31T08:00', now)).toBe(false)
  expect(isAhead('2026-12-31T07:59', now)).toBe(false)
  // Ahead in UTC, past in Istanbul.
  expect(isAhead('2027-01-01T00:10', newYear)).toBe(false)
  for (const broken of ['', '2027-01-01', '12027-01-01T09:00']) expect(isAhead(broken, now)).toBe(false)
})

test('a moment is said in Turkish, with the year only when it is not the next such day', () => {
  expect(momentOf(at, now)).toBe('1 Ocak 09:00')
  expect(momentOf('2027-12-31T07:59', now)).toBe('31 Aralık 07:59')
  expect(momentOf('2028-01-01T09:00', now)).toBe('1 Ocak 2028 09:00')
})

test('the ending of a time follows the last number that is said', () => {
  const said = (time: string) => atMoment(`2027-01-01T${time}`, now).slice(-8)
  expect(['00:00', '01:00', '02:00', '03:00', '04:00', '05:00', '06:00', '07:00', '08:00', '09:00', '10:00', '20:00'].map(said)).toEqual([
    "00:00'da", "01:00'de", "02:00'de", "03:00'te", "04:00'te", "05:00'te", "06:00'da", "07:00'de", "08:00'de", "09:00'da", "10:00'da", "20:00'de",
  ])
  expect(['09:05', '09:10', '09:20', '09:30', '09:40', '09:50', '09:59'].map(said)).toEqual([
    "09:05'te", "09:10'da", "09:20'de", "09:30'da", "09:40'ta", "09:50'de", "09:59'da",
  ])
})

test('without a later moment the approval reads as it always did', () => {
  expect(sendLabel(1573, '', now)).toBe('1.573 mesajı gönder')
  expect(startsLine(false, '', now)).toBe('Bastığın anda gönderim başlar ve geri alınamaz.')
})

test('a later sending says its moment, or why it cannot be approved yet', () => {
  expect(momentMissing('', now)).toBe('Önce gönderim saatini seç.')
  expect(momentMissing('2026-12-31T08:00', now)).toBe('Bu saat ileride değil: ileri bir saat seç.')
  expect(momentMissing(at, now)).toBe('')
  expect(sendLabel(573, at, now)).toBe("573 mesajı 1 Ocak 09:00'da gönder")
  expect(sendLabel(573, '2026-12-31T07:00', now)).toBe('573 mesajı gönder')
  expect(startsLine(true, at, now)).toBe("Gönderim 1 Ocak 09:00'da başlar. O ana kadar vazgeçebilirsin.")
  expect(startsLine(true, '', now)).toBe('Gönderim seçtiğin saatte başlar. O ana kadar vazgeçebilirsin.')
})

test('the moment the brief names is proposed while it is still ahead', () => {
  expect(suggestLine(null, now)).toBe('')
  expect(suggestLine({ at, phrase: 'yarın sabah' }, now)).toBe("İstekte “yarın sabah” yazıyor: 1 Ocak 09:00'u önerebilirim.")
  expect(suggestLine({ at: '2027-01-01T18:00', phrase: 'yarın akşam' }, now)).toContain("18:00'i önerebilirim")
  expect(suggestLine({ at: '2026-12-31T07:00', phrase: 'bu sabah' }, now)).toBe('')
})

test('the heading of the wait says the instant of the server on the clock of Istanbul', () => {
  expect(waitingTitle('2027-01-01T06:00:00Z', now)).toBe("Gönderim 1 Ocak 09:00'da başlayacak")
  expect(waitingTitle('2026-12-31T21:30:00Z', now)).toBe("Gönderim 1 Ocak 00:30'da başlayacak")
  expect(waitingTitle('2027-01-01T09:00:00+03:00', now)).toBe("Gönderim 1 Ocak 09:00'da başlayacak")
})

// The brief names a moment: "now" is not taken for granted, and the approval
// waits until the marketer has chosen one of the two.
test('with a moment in the brief the approval waits for the choice of when', () => {
  expect(whenMissing(null, '', now)).toBe('Ne zaman gideceğini seç.')
  expect(whenMissing(false, '', now)).toBe('')
  expect(whenMissing(true, '', now)).toBe('Önce gönderim saatini seç.')
  expect(whenMissing(true, at, now)).toBe('')
  expect(startsLine(null, '', now)).toContain('önce onu seç')
})

