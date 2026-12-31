import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Campaign, Counts, Flow, Lane, Reason, Waiting, Why } from './api'
import {
  announcement,
  canStop,
  chartOf,
  chartText,
  isStale,
  isStopping,
  lengthOf,
  nobodyNote,
  nobodySends,
  NOBODY_NOTE,
  paceKept,
  reasonLines,
  sendingNote,
  sendingTitle,
  speedLine,
  STALE_NOTE,
  stopLines,
  timeLeft,
  waitingLine,
  whyTold,
} from './live'

const sample = contract.campaign as Campaign
const AT = '2026-12-31T09:00:12Z'
const after = (s: number) => new Date(Date.parse(AT) + s * 1000).toISOString()

const counts = (some: Partial<Counts>): Counts => ({
  queued: 0, retrying: 0, unknown: 0, sent: 0, failed: 0, consent_withdrawn: 0, purchased: 0, stopped: 0, total: 0, ...some,
})
// The last seconds as given, with nothing before them.
const recent = (...last: number[]) => [...Array<number>(30 - last.length).fill(0), ...last]
const lane = (some: Partial<Lane> = {}): Lane => ({ per_second: 80, recent: recent(), waiting: '', until: null, next_try: null, ...some })
const flow = (some: Partial<Flow> = {}): Flow => ({ at: AT, limit: 100, worker_seen_at: after(-1), sms: lane(), email: lane(), ...some })
const live = (some: Partial<Flow> = {}, sms = counts({ queued: 5, total: 5 }), email = counts({ queued: 5, total: 5 })): Campaign => ({
  ...sample,
  status: 'sending',
  sending: { sms, email, reasons: [], flow: flow(some), stopped_at: null },
})
const done: Campaign = { ...sample, status: 'done', sending: { sms: counts({ sent: 5, total: 5 }), email: counts({}), reasons: [], flow: null, stopped_at: null } }

test('numbers are old when nothing was heard for five seconds, and only while messages go out', () => {
  expect(isStale('sending', 1000, 6000)).toBe(false)
  expect(isStale('sending', 1000, 6001)).toBe(true)
  expect(isStale('done', 1000, 60_000)).toBe(false)
})

test('nobody sends when the last sign of life is older than ten seconds and messages wait', () => {
  expect(nobodySends(live({ worker_seen_at: after(-10) }))).toBe(false)
  expect(nobodySends(live({ worker_seen_at: after(-11) }))).toBe(true)
  expect(nobodySends(live({ worker_seen_at: null }))).toBe(true)
  // One message that waits for another try is enough; none is not.
  expect(nobodySends(live({ worker_seen_at: null }, counts({ retrying: 1, total: 1 }), counts({})))).toBe(true)
  expect(nobodySends(live({ worker_seen_at: null }, counts({ sent: 1, total: 1 }), counts({})))).toBe(false)
  expect(nobodySends(done)).toBe(false)
})

test('a length of time is rounded up and never more exact than it is known', () => {
  expect([0, 0.2, 3.1, 10, 11, 42, 90, 91, 3600, 5400, 5401].map(lengthOf)).toEqual([
    '1 saniye', '1 saniye', '4 saniye', '10 saniye', '15 saniye', '45 saniye', '90 saniye', '2 dakika', '60 dakika', '90 dakika', '2 saat',
  ])
})

test('the pace is what was kept since the first message, with the pauses in it', () => {
  expect(paceKept(recent())).toBe(0)
  expect(paceKept(recent(80, 80))).toBe(80)
  expect(paceKept(recent(80, 0, 0, 40))).toBe(30)
})

test('the time left follows what waits and the pace that was kept', () => {
  const queued = counts({ queued: 400, sent: 160, total: 560 })
  expect(timeLeft(queued, lane({ recent: recent(80, 80) }), AT, false)).toBe('Yaklaşık 5 saniye kaldı.')
  // At half the pace it takes twice as long: the pace set for the channel is not what counts.
  expect(timeLeft(queued, lane({ recent: recent(40, 40) }), AT, false)).toBe('Yaklaşık 10 saniye kaldı.')
  // A message that is tried again later keeps the channel open until then.
  expect(timeLeft(queued, lane({ recent: recent(80), next_try: after(30) }), AT, false)).toBe('Yaklaşık 30 saniye kaldı.')
  expect(timeLeft(counts({ retrying: 2, total: 9 }), lane({ next_try: after(4) }), AT, false)).toBe('Yeniden deneme yaklaşık 4 saniye sonra.')
})

test('when the time left cannot be known it is said, without a number', () => {
  const queued = counts({ queued: 400, total: 400 })
  expect(timeLeft(queued, lane(), AT, false)).toBe('Kalan süre, mesajlar gitmeye başlayınca belli olur.')
  expect(timeLeft(queued, lane({ recent: recent(80), waiting: 'asked', until: after(2) }), AT, false)).toBe('Kalan süre şu an söylenemiyor.')
  expect(timeLeft(queued, lane({ recent: recent(80) }), AT, true)).toBe('Kalan süre şu an söylenemiyor.')
  expect(timeLeft(counts({ sent: 5, total: 5 }), lane({ recent: recent(5) }), AT, false)).toBe('')
})

test('a channel that waits says why and until when', () => {
  const queued = counts({ queued: 1, total: 1 })
  const said = (waiting: Waiting, until: string | null = null) => waitingLine(queued, lane({ waiting, until }), AT)
  expect(said('')).toBe('')
  expect(said('asked', after(2))).toBe('Gönderim servisi biraz beklememizi istedi. Yaklaşık 2 saniye sonra yeniden denenecek. Mesajlar sırada duruyor.')
  expect(said('down')).toBe('Gönderim servisi hata veriyor ya da ona ulaşılamıyor. Şimdi tek mesajla yeniden deneniyor. Mesajlar sırada duruyor.')
  expect(said('refused', after(30))).toContain('ayarlarına bakması gerekiyor. Yaklaşık 30 saniye sonra')
  expect(said('retry_after')).toContain('ne kadar bekleneceği anlaşılmıyor')
  // The channel is closed for everybody, but this campaign has nothing left on it.
  expect(waitingLine(counts({ sent: 1, total: 1 }), lane({ waiting: 'down' }), AT)).toBe('')
})

test('the speed and the chart say the same in words', () => {
  const fast = lane({ recent: recent(12, 81, 79) })
  expect(speedLine(fast, 100)).toBe('Son saniyede 79 mesaj gitti. Sınır saniyede 100.')
  expect(chartText('sms', fast, 100)).toBe('SMS: son 30 saniyede 172 mesaj gitti, bir saniyede en çok 81. Sınır saniyede 100.')
  expect(chartText('email', lane(), 100)).toBe('E-posta: son 30 saniyede mesaj gitmedi. Sınır saniyede 100.')
})

test('the bars stay under the line of the limit, and one that broke it would stand above it', () => {
  const { bars, limit } = chartOf(lane({ recent: recent(0, 50, 100) }), 100, 110)
  expect(bars).toHaveLength(30)
  expect(limit).toBeCloseTo(10)
  expect(bars.slice(-3).map((bar) => Math.round(bar.y))).toEqual([110, 60, 10])
  expect(bars.slice(-3).map((bar) => Math.round(bar.height))).toEqual([0, 50, 100])
  const broken = chartOf(lane({ recent: recent(200) }), 100, 110)
  expect(broken.bars.at(-1)!.y).toBeLessThan(broken.limit)
  expect(broken.bars.at(-1)!.y).toBeGreaterThanOrEqual(0)
})

test('every reason of the closed list has a sentence', () => {
  // Every word of Why, or this does not compile.
  const words: Record<Why, true> = {
    error: true, silent: true, unreachable: true, asked: true, app_refused: true, asking: true, refused: true, tries: true,
    late: true, text: true, address: true, no_consent: true, shared_refused: true, no_answer: true, bought: true, stopped: true,
  }
  const told = Object.entries(whyTold).flatMap(([state, whys]) => Object.keys(whys).map((why) => [state, why] as [Reason['state'], Why]))
  expect(new Set(told.map(([, why]) => why))).toEqual(new Set(Object.keys(words)))
  for (const channel of ['sms', 'email'] as const) {
    const lines = told.map(([state, why]) => reasonLines(channel, [{ channel, state, why, n: 1 }])[0])
    // That the marketer stopped the sending is in the heading; it is not said here again.
    expect(told.filter((_, i) => lines[i] === undefined)).toEqual([['stopped', 'stopped']])
    const said = lines.filter((line) => line !== undefined)
    expect(said).toHaveLength(16)
    expect(new Set(said).size).toBe(said.length)
    for (const line of said) expect(line).toMatch(/^[^:]+: .+\.$/)
    for (const line of said) expect(line).not.toMatch(/bilinmiyor\.$|provider|email|şablon/i)
  }
})

test('a line names the state and the reason of its own channel, and no number that the line above it has', () => {
  expect(reasonLines('sms', sample.sending!.reasons)).toEqual([
    'Gönderilemedi: gönderim servisi bu mesajı kabul etmedi.',
    'Sonucu bilinmiyor: gitmiş olabilir, gönderim servisi bunu söylemedi.',
  ])
  expect(reasonLines('email', sample.sending!.reasons)).toEqual([])
  // The same word means another thing in another state.
  expect(reasonLines('email', [{ channel: 'email', state: 'consent_withdrawn', why: 'refused', n: 1200 }])).toEqual([
    'İzni geri çekildi, gönderilmedi: kişi iznini onaydan sonra geri çekti.',
  ])
  // Two reasons of one state are told apart by their numbers.
  expect(
    reasonLines('sms', [
      { channel: 'sms', state: 'failed', why: 'refused', n: 1200 },
      { channel: 'sms', state: 'failed', why: 'tries', n: 3 },
    ]),
  ).toEqual(['Gönderilemedi (1.200): gönderim servisi bu mesajı kabul etmedi.', 'Gönderilemedi (3): beş denemede de gönderim servisine verilemedi.'])
})

test('the heading does not say that messages go out while none does', () => {
  const closed = lane({ waiting: 'asked' })
  expect(sendingTitle(live())).toBe('Mesajlar gidiyor')
  expect(sendingTitle(live({ sms: closed }))).toBe('Mesajlar gidiyor')
  expect(sendingTitle(live({ sms: closed, email: closed }))).toBe('Gönderim bekliyor')
  // The other channel is finished: nothing goes out any more.
  expect(sendingTitle(live({ sms: closed }, undefined, counts({ sent: 5, total: 5 })))).toBe('Gönderim bekliyor')
  expect(sendingTitle(live({ worker_seen_at: null }))).toBe('Gönderim durdu')
  expect(sendingTitle(done)).toBe('Gönderim bitti')
})

test('a screen reader hears what changed the situation and not every tick', () => {
  const asked = (until: string) => lane({ waiting: 'asked', until })
  expect(announcement(live(), false)).toBe('')
  expect(announcement(live({ sms: asked(after(9)) }), false)).toBe('SMS bekliyor: gönderim servisi istedi.')
  // A second later, with other numbers: the same words, so nothing is read out.
  expect(announcement(live({ at: after(1), sms: asked(after(20)) }, counts({ queued: 3, sent: 2, total: 5 })), false)).toBe(
    announcement(live({ sms: asked(after(9)) }), false),
  )
  expect(announcement(live({ worker_seen_at: null }), false)).toBe(NOBODY_NOTE)
  expect(announcement(live(), true)).toBe(STALE_NOTE)
  expect(announcement(done, false)).toBe('Gönderim bitti.')
})

// Stopped, with two messages the sending service is being asked about.
const stopped = (some: Partial<Flow> = {}, sms = counts({ sent: 3, stopped: 5, queued: 1, retrying: 1, total: 10 })): Campaign => {
  const view = live(some, sms, counts({ sent: 5, total: 5 }))
  return { ...view, sending: { ...view.sending!, stopped_at: AT } }
}
const over: Campaign = { ...stopped({}, counts({ sent: 4, stopped: 6, total: 10 })), status: 'done' }

test('a sending can be stopped once, and only while it runs', () => {
  expect([live(), stopped(), over, done, { ...sample, status: 'ready' as const, sending: null }].map(canStop)).toEqual([true, false, false, false, false])
  expect([live(), stopped(), over, done].map(isStopping)).toEqual([false, true, false, false])
})

test('what a stop does is said before it is confirmed, with the messages of this moment', () => {
  const lines = stopLines(live({}, counts({ queued: 1200, retrying: 30, sent: 70, total: 1300 }), counts({ queued: 4, sent: 1, total: 5 })))
  expect(lines[0]).toBe('Şu an 1.234 mesaj gitmedi. Durdurursan henüz çıkmamış olanlar gitmez.')
  expect(lines[1]).toContain('gönderim servisine sorulur')
  expect(lines[2]).toBe('Durdurulan gönderim yeniden başlatılamaz.')
})

test('a stopped sending is first being asked about, then stopped, and promises no other start', () => {
  expect([sendingTitle(stopped()), sendingTitle(over)]).toEqual(['Gönderim durduruluyor', 'Gönderim durduruldu'])
  expect(sendingNote(stopped())).toContain('Yeni mesaj çıkmıyor. Yolda olan mesajlar gönderim servisine soruluyor')
  expect(sendingNote(over)).toContain('Gönderimi sen durdurdun; bu kampanya yeniden başlamaz.')
  expect(sendingNote(done)).not.toContain('durdurdun')
  expect(sendingNote(live())).toBe('Bu sayfayı kapatman gönderimi durdurmaz.')
  expect(announcement(stopped(), false)).toBe('Gönderim durduruluyor. Kontrol ediliyor: yolda olan mesajlar gönderim servisine soruluyor.')
  expect(announcement(over, false)).toBe('Gönderim durduruldu.')
  // With no worker nobody asks; the messages do not go when one comes back.
  const alone = stopped({ worker_seen_at: null })
  expect(sendingTitle(alone)).toBe('Gönderim durduruluyor')
  expect(announcement(alone, false)).toBe(nobodyNote(alone))
  expect(nobodyNote(alone)).toContain('başka mesaj çıkmaz')
  expect(nobodyNote(live())).toBe(NOBODY_NOTE)
})

test('while a sending is being stopped no reason speaks of another try', () => {
  const reasons: Reason[] = [
    { channel: 'sms', state: 'retrying', why: 'silent', n: 2 },
    { channel: 'sms', state: 'stopped', why: 'stopped', n: 5 },
  ]
  expect(reasonLines('sms', reasons, true)).toEqual([])
  expect(reasonLines('sms', reasons)).toHaveLength(1)
})
