// What the sending step says while messages go out: what waits, why it
// waits, how fast it goes and how long it will take. Plain functions, as in
// campaign.ts. Every moment comes from the server and is compared with
// `flow.at`, never with the clock of the browser; the one exception is
// isStale, which measures how long this screen has heard nothing.
import type { Campaign, Channel, Counts, Flow, Lane, Reason, Why } from './api'
import { ASKING_LABEL, CHANNELS, channelName, count, sendingStateLabel } from './campaign'
import { titleOf } from './steps'

// While a campaign is being sent a new view comes about once a second.
export const STALE_AFTER_MS = 5000
// A worker gives a sign of life every two seconds.
export const SILENT_AFTER_S = 10

type Sending = Pick<Campaign, 'status' | 'sending'>

const seconds = (from: string, to: string) => (Date.parse(to) - Date.parse(from)) / 1000

// Whether the numbers on the screen may be old: the campaign was still being
// sent when the last view came, and that was too long ago. Both moments are
// of one clock that only goes forward (performance.now).
export const isStale = (status: Campaign['status'], heardAt: number, now: number) =>
  status === 'sending' && now - heardAt > STALE_AFTER_MS

// The messages of a channel that have not reached an end yet.
export const stillWaiting = (counts: Counts) => counts.queued + counts.retrying

const open = (sending: NonNullable<Campaign['sending']>) => CHANNELS.reduce((sum, channel) => sum + stillWaiting(sending[channel]), 0)

// Whether the marketer may still stop the sending: once, and only while it runs.
export const canStop = ({ status, sending }: Sending) => status === 'sending' && sending !== null && sending.stopped_at === null

// Whether the sending was stopped and the sending service is still being
// asked about the messages that were on their way.
export const isStopping = ({ status, sending }: Sending) => status === 'sending' && sending !== null && sending.stopped_at !== null

// Whether messages wait and nobody is there to send them.
export function nobodySends({ sending }: Sending): boolean {
  if (!sending?.flow || !CHANNELS.some((channel) => stillWaiting(sending[channel]) > 0)) return false
  const { at, worker_seen_at } = sending.flow
  return worker_seen_at === null || seconds(worker_seen_at, at) > SILENT_AFTER_S
}

// A length of time in words, rounded up: it is a guess, so it is never more
// exact than five seconds once it is longer than ten.
export function lengthOf(s: number): string {
  const whole = Math.max(1, Math.ceil(s))
  if (whole <= 10) return `${whole} saniye`
  if (whole <= 90) return `${Math.ceil(whole / 5) * 5} saniye`
  const minutes = Math.ceil(whole / 60)
  return minutes <= 90 ? `${minutes} dakika` : `${count(Math.ceil(minutes / 60))} saat`
}

// The pace that was really kept, in messages a second: what went out since
// the first message of the last 30 seconds, pauses included. 0 when nothing
// went out in them.
export function paceKept(recent: number[]): number {
  const first = recent.findIndex((n) => n > 0)
  if (first < 0) return 0
  const since = recent.slice(first)
  return since.reduce((sum, n) => sum + n, 0) / since.length
}

// How long a channel still needs, in a sentence, or why that cannot be said.
// '' when nothing of it waits.
export function timeLeft(counts: Counts, lane: Lane, at: string, nobody: boolean): string {
  const left = stillWaiting(counts)
  if (left === 0) return ''
  if (nobody || lane.waiting !== '') return 'Kalan süre şu an söylenemiyor.'
  // The last messages may all wait for their next try.
  const nextTry = lane.next_try === null ? 0 : Math.max(0, seconds(at, lane.next_try))
  if (counts.queued === 0 && nextTry > 0) return `Yeniden deneme yaklaşık ${lengthOf(nextTry)} sonra.`
  const pace = paceKept(lane.recent)
  if (pace === 0) return 'Kalan süre, mesajlar gitmeye başlayınca belli olur.'
  return `Yaklaşık ${lengthOf(Math.max(left / pace, nextTry))} kaldı.`
}

// Why a channel waits and until when, in a sentence; '' when it does not, or
// when nothing of this campaign waits on it.
export function waitingLine(counts: Counts, lane: Lane, at: string): string {
  if (lane.waiting === '' || stillWaiting(counts) === 0) return ''
  const why = {
    asked: 'Gönderim servisi biraz beklememizi istedi.',
    down: 'Gönderim servisi hata veriyor ya da ona ulaşılamıyor.',
    refused: 'Gönderim servisi bu uygulamayı kabul etmiyor. Birinin bağlantı ayarlarına bakması gerekiyor.',
    retry_after: 'Gönderim servisi beklememizi istedi, ama ne kadar bekleneceği anlaşılmıyor.',
  }[lane.waiting]
  const wait = lane.until === null ? 0 : seconds(at, lane.until)
  return `${why} ${wait > 0 ? `Yaklaşık ${lengthOf(wait)} sonra yeniden denenecek.` : 'Şimdi tek mesajla yeniden deneniyor.'} Mesajlar sırada duruyor.`
}

// The speed of a channel in words. The chart beside it draws the same.
export const speedLine = (lane: Lane, limit: number) =>
  `Son saniyede ${count(lane.recent.at(-1) ?? 0)} mesaj gitti. Sınır saniyede ${count(limit)}.`

// The chart of a channel for somebody who does not see it.
export function chartText(channel: Channel, lane: Lane, limit: number): string {
  const most = Math.max(0, ...lane.recent)
  const name = channelName[channel]
  if (most === 0) return `${name}: son ${lane.recent.length} saniyede mesaj gitmedi. Sınır saniyede ${count(limit)}.`
  return `${name}: son ${lane.recent.length} saniyede ${count(lane.recent.reduce((sum, n) => sum + n, 0))} mesaj gitti, bir saniyede en çok ${count(most)}. Sınır saniyede ${count(limit)}.`
}

export interface Chart {
  bars: { x: number; y: number; height: number }[]
  // Where the line of the limit is.
  limit: number
}

// The bars of the last seconds, in units of a drawing that is `height` high
// and one wide for each second. The limit is a line near the top; were it
// ever broken, the bars would be seen above it.
export function chartOf(lane: Pick<Lane, 'recent'>, limit: number, height: number): Chart {
  const top = Math.max(limit, ...lane.recent) * 1.1
  const y = (n: number) => height - (height * n) / top
  return { bars: lane.recent.map((n, x) => ({ x, y: y(n), height: height - y(n) })), limit: y(limit) }
}

// --- Why messages did not go, or go later ---

// The reasons each state can have, as api.go lists them.
interface Whys {
  retrying: 'error' | 'silent' | 'unreachable' | 'asked' | 'app_refused' | 'asking'
  failed: 'refused' | 'tries' | 'late' | 'text' | 'address'
  consent_withdrawn: 'refused' | 'no_consent' | 'shared_refused'
  unknown: 'no_answer'
  purchased: 'bought'
  stopped: 'stopped'
}
type Told = (channel: Channel) => string

// A state or a reason without a sentence does not compile.
export const whyTold: { [State in keyof Whys]: Record<Whys[State], Told> } = {
  retrying: {
    error: () => 'gönderim servisi hata verdi',
    silent: () => 'gönderim servisi cevap vermedi',
    unreachable: () => 'gönderim servisine ulaşılamadı',
    asked: () => 'gönderim servisi beklememizi istedi',
    app_refused: () => 'gönderim servisi bu uygulamayı kabul etmedi',
    asking: () => 'denemeler bitti; mesajı alıp almadığı gönderim servisine soruluyor',
  },
  failed: {
    refused: () => 'gönderim servisi bu mesajı kabul etmedi',
    tries: () => 'beş denemede de gönderim servisine verilemedi',
    late: () => 'onayın üstünden bir gün geçti, artık gönderilmiyor',
    text: () => 'metin gönderimden önceki son kontrolden geçmedi',
    address: (channel) => (channel === 'sms' ? 'telefon numarası onaydan sonra değişti' : 'e-posta adresi onaydan sonra değişti'),
  },
  consent_withdrawn: {
    refused: () => 'kişi iznini onaydan sonra geri çekti',
    no_consent: () => 'izin kaydı artık yok',
    shared_refused: (channel) => `aynı ${channel === 'sms' ? 'numarayı' : 'adresi'} kullanan biri istemiyor`,
  },
  unknown: { no_answer: () => 'gitmiş olabilir, gönderim servisi bunu söylemedi' },
  purchased: { bought: () => 'onaydan sonra alışveriş yaptı' },
  stopped: { stopped: () => 'gönderimi durdurdun' },
}

// Why messages of a channel did not go, or go later: one line for each state
// and reason. How many are in a state stands in the line above (laneNote);
// it is said again only when a state has more than one reason, to tell them
// apart. That the marketer stopped the sending is said by the heading alone.
// While a sending is being stopped nothing is tried again, so why a message
// waited for its next try is not said any more.
export function reasonLines(channel: Channel, reasons: Reason[], stopping = false): string[] {
  const mine = reasons.filter(
    (reason) => reason.channel === channel && reason.n > 0 && reason.state !== 'stopped' && !(stopping && reason.state === 'retrying'),
  )
  return mine.map(({ state, why, n }) => {
    const told = (whyTold as Partial<Record<Reason['state'], Partial<Record<Why, Told>>>>)[state]?.[why]
    const several = mine.filter((other) => other.state === state).length > 1
    return `${sendingStateLabel[state]}${several ? ` (${count(n)})` : ''}: ${told ? told(channel) : 'nedeni bilinmiyor'}.`
  })
}

// --- What the whole step says ---

const waits = (flow: Flow, sending: NonNullable<Campaign['sending']>, channel: Channel) =>
  flow[channel].waiting !== '' && stillWaiting(sending[channel]) > 0

// The heading. It does not say that messages go out while none does.
export function sendingTitle(campaign: Campaign): string {
  const { sending } = campaign
  if (sending?.stopped_at) return isStopping(campaign) ? 'Gönderim durduruluyor' : 'Gönderim durduruldu'
  if (campaign.status === 'sending' && sending?.flow) {
    if (nobodySends(campaign)) return 'Gönderim durdu'
    const waiting = CHANNELS.filter((channel) => stillWaiting(sending[channel]) > 0)
    if (waiting.length > 0 && waiting.every((channel) => waits(sending.flow!, sending, channel))) return 'Gönderim bekliyor'
  }
  return titleOf('gonderim', campaign, false)
}

export const STALE_NOTE =
  'Bu sayılar eski olabilir: sunucudan bir süredir yeni bilgi gelmiyor. Sayfa yeniden bağlanmayı deniyor; düzelmezse sayfayı yenile.'
export const NOBODY_NOTE =
  'Şu an mesajları gönderen yok. Bekleyen mesajlar silinmedi; gönderim yeniden başlayınca kendiliğinden giderler.'

const NOBODY_ASKS =
  'Şu an gönderim servisine soran yok. Yolda olan mesajlara ne olduğu, gönderici yeniden çalışınca belli olur; başka mesaj çıkmaz.'
export const nobodyNote = (campaign: Sending) => (isStopping(campaign) ? NOBODY_ASKS : NOBODY_NOTE)

// The line under the heading.
export function sendingNote(campaign: Sending): string {
  if (isStopping(campaign)) {
    return 'Yeni mesaj çıkmıyor. Yolda olan mesajlar gönderim servisine soruluyor: aldıysa “Gönderildi”, almadıysa “Durduruldu” yazacak. Durdurulan gönderim yeniden başlamaz.'
  }
  if (campaign.status !== 'done') return 'Bu sayfayı kapatman gönderimi durdurmaz.'
  const accepted = '“Gönderildi”, gönderim servisi mesajı kabul etti demek. Telefona ya da gelen kutusuna ulaşıp ulaşmadığını bilemeyiz.'
  return campaign.sending?.stopped_at ? `Gönderimi sen durdurdun; bu kampanya yeniden başlamaz. ${accepted}` : accepted
}

// What a stop will do, said before it is confirmed. How many messages have
// not gone out changes while it is read: the number is the one of this moment.
export const STOP_QUESTION = 'Gönderim durdurulsun mu?'
export function stopLines({ sending }: Pick<Campaign, 'sending'>): string[] {
  return [
    `Şu an ${count(sending ? open(sending) : 0)} mesaj gitmedi. Durdurursan henüz çıkmamış olanlar gitmez.`,
    'O anda yolda olanlar gönderim servisine sorulur: servis aldıysa gitmiştir, almadıysa o da durdurulur.',
    'Durdurulan gönderim yeniden başlatılamaz.',
  ]
}

// What a screen reader is told while the step is open: only what changed the
// situation, with no number in it, so that a tick of the clock says nothing.
export function announcement(campaign: Sending, stale: boolean): string {
  const { sending } = campaign
  if (campaign.status === 'done') return sending?.stopped_at ? 'Gönderim durduruldu.' : 'Gönderim bitti.'
  if (stale) return STALE_NOTE
  if (!sending?.flow) return ''
  if (nobodySends(campaign)) return nobodyNote(campaign)
  if (isStopping(campaign)) return `Gönderim durduruluyor. ${ASKING_LABEL}: yolda olan mesajlar gönderim servisine soruluyor.`
  const why = { asked: 'gönderim servisi istedi', down: 'gönderim servisi çalışmıyor', refused: 'gönderim servisi uygulamayı kabul etmiyor', retry_after: 'gönderim servisi istedi' }
  return CHANNELS.flatMap((channel) => {
    const { waiting } = sending.flow![channel]
    return waiting !== '' && waits(sending.flow!, sending, channel) ? [`${channelName[channel]} bekliyor: ${why[waiting]}.`] : []
  }).join(' ')
}
