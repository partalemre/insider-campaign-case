import type { Campaign, Suggested } from './api'
import { count } from './campaign'

// Scheduled sending, as plain functions: which moments may be chosen and how
// a moment is said. Every moment is on Istanbul's clock and is held here in
// one form, the one an <input type="datetime-local"> writes:
// "2027-01-01T09:00". It is never given to new Date(), which would read it
// on the clock of the browser. The present moment is always handed in.

const istanbul = new Intl.DateTimeFormat('en-CA', {
  timeZone: 'Europe/Istanbul',
  hourCycle: 'h23',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})

// The minute an instant falls in on Istanbul's clock.
export function wallOf(instant: Date): string {
  const parts = Object.fromEntries(istanbul.formatToParts(instant).map((part) => [part.type, part.value]))
  return `${parts.year}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}`
}

const WALL = /^\d{4}-\d\d-\d\dT\d\d:\d\d$/

// Whether a moment has not come yet. The present minute has: it began already.
export const isAhead = (at: string, now: Date) => WALL.test(at) && at > wallOf(now)

// "1 Ocak 09:00". The year is said too when the moment is not the next time
// that day comes, so that a wrong year is seen before the approval.
const day = new Intl.DateTimeFormat('tr-TR', { timeZone: 'UTC', day: 'numeric', month: 'long' })
export function momentOf(at: string, now: Date): string {
  const [date, time] = at.split('T') as [string, string]
  const present = wallOf(now)
  const inAYear = `${Number(present.slice(0, 4)) + 1}${present.slice(4)}`
  return `${day.format(new Date(`${date}T00:00Z`))}${at >= inAYear ? ` ${date.slice(0, 4)}` : ''} ${time}`
}

// The endings of a time follow the last number that is said: 09:00 is
// "dokuz" ('da, 'u), 09:05 is "dokuz beş" ('te, 'i).
const UNITS = [
  ['da', 'ı'], // sıfır
  ['de', 'i'],
  ['de', 'yi'],
  ['te', 'ü'],
  ['te', 'ü'],
  ['te', 'i'],
  ['da', 'yı'],
  ['de', 'yi'],
  ['de', 'i'],
  ['da', 'u'],
] as const
const TENS = [UNITS[0], ['da', 'u'], ['de', 'yi'], ['da', 'u'], ['ta', 'ı'], ['de', 'yi']] as const // on, yirmi, otuz, kırk, elli
function endingsOf(at: string): readonly [string, string] {
  const [hour, minute] = at.slice(-5).split(':').map(Number) as [number, number]
  const last = minute || hour
  return last % 10 ? UNITS[last % 10]! : TENS[last / 10]!
}
// "1 Ocak 09:00'da" and "1 Ocak 09:00'u".
export const atMoment = (at: string, now: Date) => `${momentOf(at, now)}'${endingsOf(at)[0]}`
const theMoment = (at: string, now: Date) => `${momentOf(at, now)}'${endingsOf(at)[1]}`

// --- What the approval step says ---

// Why a later sending cannot be approved yet; '' when it can. It stands
// beside the button.
export function momentMissing(at: string, now: Date): string {
  if (at === '') return 'Önce gönderim saatini seç.'
  return isAhead(at, now) ? '' : 'Bu saat ileride değil: ileri bir saat seç.'
}

// Why the approval cannot be given yet for what was chosen about when; ''
// when it can. `later` is null while the marketer has to choose and has not:
// the brief names a moment, so "now" is not taken for granted.
export function whenMissing(later: boolean | null, at: string, now: Date): string {
  if (later === null) return 'Ne zaman gideceğini seç.'
  return later ? momentMissing(at, now) : ''
}

// The main button. `at` is '' for a sending that starts at once.
export const sendLabel = (n: number, at: string, now: Date) =>
  isAhead(at, now) ? `${count(n)} mesajı ${atMoment(at, now)} gönder` : `${count(n)} mesajı gönder`

// What the approval does, under the heading.
export function startsLine(later: boolean | null, at: string, now: Date): string {
  if (later === null) return 'İsteğinde bir gönderim zamanı geçiyor: şimdi mi, ileri bir saatte mi gitsin, önce onu seç.'
  if (!later) return 'Bastığın anda gönderim başlar ve geri alınamaz.'
  return `Gönderim ${isAhead(at, now) ? atMoment(at, now) : 'seçtiğin saatte'} başlar. O ana kadar vazgeçebilirsin.`
}

// The moment the brief itself names, as a proposal; '' when there is none or
// it has passed meanwhile.
export const suggestLine = (suggested: Suggested | null, now: Date) =>
  suggested && isAhead(suggested.at, now) ? `İstekte “${suggested.phrase}” yazıyor: ${theMoment(suggested.at, now)} önerebilirim.` : ''

// The heading while the campaign waits for its hour.
export const waitingTitle = (sendAt: Campaign['send_at'], now: Date) =>
  sendAt === null ? 'Gönderim saatini bekliyor' : `Gönderim ${atMoment(wallOf(new Date(sendAt)), now)} başlayacak`
