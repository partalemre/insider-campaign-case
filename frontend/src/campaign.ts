// What the screens say and show, as plain functions: the components only
// place these on the page, so a test can read every sentence without a
// browser (decision 11).
import type { Answer, Audience, Campaign, CampaignStatus, Channel, ChannelText, Counts, MessageText, Part, Rule, Summary, Unused } from './api'

// One label per status. A status without a label does not compile, and
// api.test.ts compares the keys with the contract.
export const statusLabel: Record<CampaignStatus, string> = {
  understanding: 'İstek okunuyor',
  asking: 'Bir soru var',
  chosen: 'Kitle hazır, seni bekliyor',
  writing: 'Mesajlar yazılıyor',
  ready: 'Onayını bekliyor',
  scheduled: 'Saatini bekliyor',
  sending: 'Gönderiliyor',
  done: 'Tamamlandı',
  failed: 'Hazırlanamadı',
}

export const channelName: Record<Channel, string> = { sms: 'SMS', email: 'E-posta' }
export const CHANNELS: Channel[] = ['sms', 'email']

// The rows of the sending table, in the order they are shown. The names are
// a fixed list (decision 17); there is no "delivered".
export const sendingStateLabel: Record<keyof Counts, string> = {
  sent: 'Gönderildi',
  queued: 'Sırada',
  retrying: 'Yeniden denenecek',
  unknown: 'Sonucu bilinmiyor',
  failed: 'Gönderilemedi',
  consent_withdrawn: 'İzni geri çekildi, gönderilmedi',
  purchased: 'Bu arada satın aldı, gönderilmedi',
  stopped: 'Durduruldu, gönderilmedi',
  total: 'Toplam',
}
// Once the sending was stopped, a message that has not reached an end may be
// at the sending service already, and the service is being asked.
export const ASKING_LABEL = 'Kontrol ediliyor'
export const stateLabel = (state: keyof Counts, stopping: boolean) =>
  stopping && (state === 'queued' || state === 'retrying') ? ASKING_LABEL : sendingStateLabel[state]
export const SENDING_STATES = Object.keys(sendingStateLabel) as (keyof Counts)[]

const numbers = new Intl.NumberFormat('tr-TR')
export const count = (n: number) => numbers.format(n)

// When a campaign was written: the hour, and the day too when it was not today.
const hours = new Intl.DateTimeFormat('tr-TR', { hour: '2-digit', minute: '2-digit' })
const days = new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'short' })
export function timeOf(iso: string, now: Date): string {
  const then = new Date(iso)
  return then.toDateString() === now.toDateString() ? hours.format(then) : `${days.format(then)} ${hours.format(then)}`
}

// What the list says about an earlier campaign: how many messages went out
// once sending has begun, its state before that. Two campaigns that open
// with the same sentence differ by this and by their time.
export function summaryLine(summary: Pick<Summary, 'status' | 'sent'>): string {
  if (summary.status === 'done') return `${count(summary.sent)} mesaj gönderildi`
  if (summary.status === 'sending') return `gönderiliyor, ${count(summary.sent)} mesaj gönderildi`
  return statusLabel[summary.status].toLocaleLowerCase('tr-TR')
}

// Who writes the texts. Without a key it must not look like Claude's work.
export const writerLine = (writer: string) =>
  writer.startsWith('claude')
    ? `Metinleri Claude yazıyor (${writer}).`
    : 'Claude bağlı değil. Metinler hazır kalıplardan yazılıyor.'

// --- The bond between a phrase of the brief and its rule (decision 14) ---

// What the screen needs to draw the bond. A campaign has it; so does the
// example on the start screen.
export type Plan = Pick<Campaign, 'parts' | 'rules' | 'questions'>

// The underlines: a phrase that decides who, one that shapes what, one that
// was asked about, and one that was not used.
export type Kind = 'who' | 'what' | 'ask' | 'unused'

// The underline of a part; null for plain text. Words that were not used are
// struck through also when the model put them into the topic: they chose nobody.
export function kindOf(part: Part, rules: Rule[]): Kind | null {
  if (part.question > 0) return 'ask'
  if (part.rules.some((n) => rules[n - 1]?.scope === 'audience')) return 'who'
  if (part.unused > 0) return 'unused'
  return part.rules.length > 0 ? 'what' : null
}

// Something the pointer or the keyboard can be on: a part of the brief, the
// row of a rule or the row of a question. Numbers count as the API counts
// them: parts from 0, rules and questions from 1.
export type Place = { part: number } | { rule: number } | { question: number }

export interface Row {
  place: Place
  kind: Kind
  // The words this row came from: of the brief, or of an answer.
  words: string
  reading: string
  // What was chosen because the brief did not say, and what may be chosen
  // instead; "" and none for a row the marketer's own words gave.
  assumed: string
  alternatives: string[]
  // The model's own idea, which the marketer has to accept first.
  unconfirmed: boolean
}

// The rows under the brief: the rules that decide who gets the message, and
// what the message promises. A question has no row: it has no rule yet, and
// its box, with the answers to tap, stands under the rows and lights up with
// its words in the brief.
export function rowsOf(plan: Plan): Row[] {
  // The pieces of one rule, with "…" where the brief has other words between
  // them. Two neighbours are one phrase, cut because another rule shares
  // some of its words; they are joined as they stand in the brief.
  const words = (tied: (part: Part) => boolean) => {
    let said = ''
    plan.parts.forEach((part, i) => {
      if (!tied(part)) return
      const before = plan.parts[i - 1]
      said += (said && !(before && tied(before)) ? ' … ' : '') + part.text
    })
    return said
  }
  const rows: Row[] = []
  plan.rules.forEach((rule, i) => {
    if (rule.scope === 'message') return
    rows.push({
      place: { rule: i + 1 },
      kind: rule.scope === 'audience' ? 'who' : 'what',
      words: words((part) => part.rules.includes(i + 1)) || rule.answer,
      reading: rule.reading,
      assumed: rule.assumed,
      alternatives: rule.alternatives,
      unconfirmed: rule.unconfirmed,
    })
  })
  return rows
}

// Whether being on `at` lights `place`. A place lights itself, a part lights
// the rows it is tied to, and a row lights the parts tied to it.
export function lights(parts: Part[], at: Place | null, place: Place): boolean {
  if (!at) return false
  if ('part' in at && 'part' in place) return at.part === place.part
  if ('part' in place) return lights(parts, place, at)
  if ('part' in at) {
    const part = parts[at.part]
    if (!part) return false
    return 'rule' in place ? part.rules.includes(place.rule) : part.question === place.question
  }
  if ('rule' in at) return 'rule' in place && at.rule === place.rule
  return 'question' in place && at.question === place.question
}

// The rule the pointer or the keyboard is on: a row's own, or the first one
// that decides who among those a phrase is tied to. 0 for none.
export function ruleAt(plan: Plan, at: Place | null): number {
  if (!at || 'question' in at) return 0
  if ('rule' in at) return at.rule
  return plan.parts[at.part]?.rules.find((n) => plan.rules[n - 1]?.scope === 'audience') ?? 0
}

// --- The audience and the texts ---

// How many people a rule put out: those left before it less those left after
// it. Null for a rule that decides nothing about who.
export function putOutBy(audience: Pick<Audience, 'total' | 'steps'> | null, rule: number): number | null {
  const nth = audience?.steps.findIndex((step) => step.rule === rule) ?? -1
  if (!audience || nth < 0) return null
  return (nth === 0 ? audience.total : audience.steps[nth - 1]!.left) - audience.steps[nth]!.left
}

// What stands between the marketer and the messages, in a sentence: a
// proposal of the model they have not accepted, or words of the brief that
// nothing used and that they have not let go. "" when nothing does.
export function waitsForYou(rules: Rule[], unused: Unused[]): string {
  const open = rules.filter((rule) => rule.unconfirmed).length
  if (open === 1) return 'İstekte yazmayan bir öneri var: kabul et ya da değiştir.'
  if (open > 1) return `İstekte yazmayan ${open} öneri var: kabul et ya da değiştir.`
  const lost = unused.filter((one) => one.unconfirmed).length
  if (lost === 0) return ''
  return lost === 1 ? 'Kullanmadığım bir söz var: böyle devam et ya da isteği düzelt.' : `Kullanmadığım ${lost} söz var: böyle devam et ya da isteği düzelt.`
}

// How a note about unused words begins. The words that code found itself wait
// for the marketer, and it says so in the first person.
export function unusedTitle(one: Unused): string {
  const title = one.unconfirmed ? 'Bunu kullanmadım' : 'Kullanılmadı'
  return one.phrase ? `${title}: “${one.phrase}”` : title
}

// What an answer in the list was about, in front of the answer itself.
export function saidAbout(one: Answer): string {
  if (one.kind === 'choice') return 'Senin seçimin:'
  if (one.kind === 'question') return one.question
  return one.about === 'unused' ? `“${one.question}”:` : 'Kabul ettin:'
}

// The words on the button that accepts a proposal.
export const acceptLabel = (rule: Pick<Rule, 'scope'>) => (rule.scope === 'audience' ? 'Herkese gönder' : 'Bu sözü ver')

// The number of the rule after which nobody is left; 0 when somebody is, or
// when there is no rule. The funnel follows the order of the rules, so this
// says "nobody was left after this phrase", not "this phrase alone is wrong".
export const emptiedBy = (audience: Pick<Audience, 'steps'>) => audience.steps.find((step) => step.left === 0)?.rule ?? 0

// A row of the funnel: a rule, how many people are left after it and how
// wide its bar is. `left` is null for a question, which narrows nothing yet.
export interface FunnelRow extends Row {
  left: number | null
  share: number
  emptied: boolean
}

export function funnelOf(campaign: Pick<Campaign, 'parts' | 'rules' | 'questions' | 'audience'>): FunnelRow[] {
  const audience = campaign.audience
  return rowsOf(campaign).map((row) => {
    const step = 'rule' in row.place ? audience?.steps.find((s) => 'rule' in row.place && s.rule === row.place.rule) : undefined
    return {
      ...row,
      left: step ? step.left : null,
      share: step && audience && audience.total > 0 ? (100 * step.left) / audience.total : 0,
      emptied: step !== undefined && audience !== null && step.rule === emptiedBy(audience),
    }
  })
}

// Why the campaign cannot be approved; empty when it can. A campaign that
// would reach nobody has nothing to send, and the server refuses it too.
export function nobodyReason(audience: Pick<Audience, 'matching' | 'sms' | 'email'>): string {
  if (audience.sms + audience.email > 0) return ''
  return audience.matching === 0
    ? 'Kurallara uyan kimse yok. Gönderilecek mesaj olmadığı için bu kampanya onaylanamaz.'
    : `Kurallara uyan ${count(audience.matching)} kişiden hiçbirinin SMS ya da e-posta izni yok. Gönderilecek mesaj olmadığı için bu kampanya onaylanamaz.`
}

// Why no text can be written for an audience that has people in it; empty
// when one can. Nobody of them can be sent a message on a channel the
// campaign uses, and the server refuses to write for nobody.
export function unreachableReason(audience: Pick<Audience, 'matching' | 'sms' | 'email'> | null): string {
  if (!audience || audience.matching === 0 || audience.sms + audience.email > 0) return ''
  return `Kurallara uyan ${count(audience.matching)} kişi var, ama hiçbirine mesaj gidemiyor: izinleri ya da adresleri yok, ya da adreslerini kullanan biri istemiyor. Yazılacak mesaj olmadığı için devam edilemez.`
}

// How many people get no message of their own because they share a number
// or an address, in a sentence for the approval; empty when nobody does.
export function sharedNote(audience: Pick<Audience, 'shared'>): string {
  const { sms, email } = audience.shared
  const parts = [sms > 0 ? `${count(sms)} kişiye SMS` : '', email > 0 ? `${count(email)} kişiye e-posta` : ''].filter(Boolean)
  if (parts.length === 0) return ''
  return `${parts.join(', ')} ayrıca gitmeyecek: numarasını ya da adresini başka bir müşteriyle paylaşıyor. Bir adrese tek mesaj gider; adresi kullananlardan biri istemiyorsa hiç gitmez.`
}

// What the check found in the texts that still stands in the way of the
// approval, in a sentence; empty when nothing does. Whether a finding stops
// is the server's word.
export function stopsNote(texts: Pick<MessageText, 'findings'>[]): string {
  const open = texts.flatMap((text) => text.findings.filter((finding) => finding.stops))
  if (open.length === 0) return ''
  const hard = open.filter((finding) => finding.hard).length
  // Short: it stands beside the button of the step.
  if (hard > 0) return `${count(hard)} bulgu düzeltilmeli; böyle gönderilemez.`
  return `${count(open.length)} bulgu bekliyor: kabul et ya da düzelt.`
}

// The text whose finding stands in the way first; null when none does. The
// button of the messages step leads there instead of on.
export const stopsIn = (texts: Pick<MessageText, 'channel' | 'findings'>[]): Channel | null =>
  texts.find((text) => text.findings.some((finding) => finding.stops))?.channel ?? null

// What the check changed in a text before the marketer saw it, and why, in
// one line; empty when the first text passed.
export const correctedLine = (text: Pick<MessageText, 'corrected'>): string =>
  text.corrected.length > 0 ? `İlk yazılan metin kontrolde düzeltildi. ${text.corrected.join(' ')}` : ''

// --- Sending ---

// How much of a channel has been sent, in whole per cent, for the thin bar.
// Rounded down: the bar is full only when everything was sent.
export const sentShare = (counts: Counts) => (counts.total > 0 ? Math.floor((100 * counts.sent) / counts.total) : 0)

// What a channel's line says under its bar. Every message is in one state,
// and every state that is not empty is named with the fixed names, so the
// numbers of a channel add up to its total. While a sending is being stopped
// all that is still open is one number: what is being asked about.
export function laneNote(given: Counts, stopping = false): string {
  const counts = stopping ? { ...given, queued: 0, retrying: given.queued + given.retrying } : given
  if (counts.total === 0) return 'Bu kanaldan mesaj gitmiyor.'
  if (counts.sent === counts.total) return 'Hepsi gönderildi.'
  const rest = SENDING_STATES.filter((state) => state !== 'sent' && state !== 'total' && counts[state] > 0)
  return rest.map((state) => `${stateLabel(state, stopping)}: ${count(counts[state])}`).join(' · ')
}

// --- The texts as one person gets them ---

// Why a person gets nothing on a channel, in a sentence; empty when they do.
// The reason is the server's; this only words it.
export function blockedLine(firstName: string, channel: Channel, blocked: ChannelText['blocked']): string {
  if (blocked === '') return ''
  const what = channel === 'sms' ? 'SMS' : 'e-posta'
  const shares = channel === 'sms' ? 'numarayı' : 'adresi'
  const why = {
    refused: 'izin vermemiş',
    no_consent: 'izin kaydı yok',
    no_address: channel === 'sms' ? 'telefon numarası kayıtlı değil' : 'e-posta adresi kayıtlı değil',
    // One address gets one message, and none when somebody at it said no.
    shared_refused: `aynı ${shares} kullanan biri istemiyor`,
    shared: `aynı ${shares} kullanan başka bir müşteriye gidiyor, bir adrese tek mesaj gider`,
    off: 'bu kampanya bu kanaldan gitmiyor',
  }[blocked]
  return `${firstName || 'Bu kişi'} ${what} almayacak: ${why}.`
}
