// What the screens say and show, as plain functions: the components only
// place these on the page, so a test can read every sentence without a
// browser (decision 11).
import type { Audience, Campaign, CampaignStatus, Channel, Counts, MessageText, Part, Progress, Rule } from './api'

// One label per status. A status without a label does not compile, and
// api.test.ts compares the keys with the contract.
export const statusLabel: Record<CampaignStatus, string> = {
  understanding: 'İstek okunuyor',
  asking: 'Bir soru var',
  writing: 'Mesajlar yazılıyor',
  ready: 'Onayını bekliyor',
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
  total: 'Toplam',
}
export const SENDING_STATES = Object.keys(sendingStateLabel) as (keyof Counts)[]

const numbers = new Intl.NumberFormat('tr-TR')
export const count = (n: number) => numbers.format(n)

const days = new Intl.DateTimeFormat('tr-TR', { day: 'numeric', month: 'long' })
export const dayOf = (iso: string) => days.format(new Date(iso))

// Who writes the texts. Without a key it must not look like Claude's work.
export const writerLine = (writer: string) =>
  writer.startsWith('claude')
    ? `Metinleri Claude yazıyor (${writer}).`
    : 'Claude bağlı değil. Metinler hazır kalıplardan yazılıyor.'

// The address of a campaign's screen. An empty hash is the start screen.
export const hashOf = (id: number) => `#/kampanya/${id}`
export function campaignInHash(hash: string): number | null {
  const found = /^#\/kampanya\/(\d+)$/.exec(hash)
  return found ? Number(found[1]) : null
}

// --- The bond between a phrase of the brief and its rule (decision 14) ---

// What the screen needs to draw the bond. A campaign has it; so does the
// example on the start screen.
export type Plan = Pick<Campaign, 'parts' | 'rules' | 'questions'>

// The three underlines: a phrase that decides who, one that shapes what, and
// one that was asked about.
export type Kind = 'who' | 'what' | 'ask'

// The underline of a part; null for plain text.
export function kindOf(part: Part, rules: Rule[]): Kind | null {
  if (part.question > 0) return 'ask'
  if (part.rules.length === 0) return null
  return part.rules.some((n) => rules[n - 1]?.scope === 'audience') ? 'who' : 'what'
}

// The small number after a phrase: its rules, or "?" when it was asked about.
export const markOf = (part: Part) => (part.question > 0 ? '?' : part.rules.join(', '))

// Something the pointer or the keyboard can be on: a part of the brief, the
// row of a rule or the row of a question. Numbers count as the API counts
// them: parts from 0, rules and questions from 1.
export type Place = { part: number } | { rule: number } | { question: number }

export interface Row {
  place: Place
  num: string
  kind: Kind
  // The words of the brief this row came from.
  words: string
  reading: string
}

// A question has no rule yet. Its row says so and promises nothing.
export const ASKED = 'Tahmin edilmedi, soruldu.'

// The rows of one section: its rules and, under "who", the questions asked
// about a phrase, because an open question is about the audience. A question
// about no phrase ("the brief does not say who") has no row; the dark block
// asks it.
export function rowsOf(plan: Plan, scope: Rule['scope']): Row[] {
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
    if (rule.scope !== scope) return
    rows.push({
      place: { rule: i + 1 },
      num: String(i + 1),
      kind: scope === 'audience' ? 'who' : 'what',
      words: words((part) => part.rules.includes(i + 1)),
      reading: rule.reading,
    })
  })
  if (scope === 'message') return rows
  plan.questions.forEach((_question, i) => {
    const asked = words((part) => part.question === i + 1)
    if (asked) rows.push({ place: { question: i + 1 }, num: '?', kind: 'ask', words: asked, reading: ASKED })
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

// --- The audience and the texts ---

// How the sentence about the matching people ends, after "<n> kişi". There is
// always at least one such rule: without one the server asks who.
export const matchingTail = (audienceRules: number) =>
  audienceRules === 1 ? 'bu kurala uyuyor.' : `bu ${audienceRules} kurala birden uyuyor.`

// Why the campaign cannot be approved; empty when it can. A campaign that
// would reach nobody has nothing to send, and the server refuses it too.
export function nobodyReason(audience: Pick<Audience, 'matching' | 'sms' | 'email'>): string {
  if (audience.sms + audience.email > 0) return ''
  return audience.matching === 0
    ? 'Kurallara uyan kimse yok. Gönderilecek mesaj olmadığı için bu kampanya onaylanamaz.'
    : `Kurallara uyan ${count(audience.matching)} kişiden hiçbirinin SMS ya da e-posta izni yok. Gönderilecek mesaj olmadığı için bu kampanya onaylanamaz.`
}

// The line under each heading on the right. It promises nothing the screen
// cannot do: there is no editing and no answering in this step. Empty when
// there is nothing to say.
export function whoLine(campaign: Pick<Campaign, 'status' | 'rules' | 'sending'>): string {
  if (campaign.status === 'understanding') return 'İstek okununca kurallar burada görünecek.'
  if (campaign.status === 'asking') return 'Bir soru açıkken kitle belli olmaz.'
  if (campaign.sending) return 'Gönderim bu kurallarla başladı.'
  return campaign.rules.length > 0 ? 'İsteğindeki her sözün yanında, o sözden çıkan kural duruyor.' : ''
}
export function whatLine(campaign: Pick<Campaign, 'status' | 'rules'>): string {
  if (campaign.status === 'understanding' || campaign.status === 'asking')
    return 'Mesajlar, kime gideceği belli olmadan yazılmaz.'
  return campaign.rules.some((rule) => rule.scope === 'message') ? 'Mesajları isteğindeki şu sözler biçimlendirir.' : ''
}

// The texts carry this in place of the customer's name; the screen shows a
// sample name instead, unless the marketer asks to see the place itself.
export const NAME_PLACE = '{{first_name}}'
export const SAMPLE_NAME = 'Ece'
export const withSampleName = (text: string) => text.split(NAME_PLACE).join(SAMPLE_NAME)

// What the dark block says while the texts are being written. A channel is
// ready when it has a text and none of its texts is still being written.
export function writingLead(texts: Pick<MessageText, 'channel' | 'status'>[]): string {
  const ready = (channel: Channel) => {
    const own = texts.filter((text) => text.channel === channel)
    return own.length > 0 && own.every((text) => text.status === 'ready')
  }
  if (!ready('sms')) return 'SMS yazılıyor.'
  if (!ready('email')) return 'SMS hazır, e-posta yazılıyor.'
  return 'SMS ve e-posta hazır.'
}

// --- Sending ---

// How much of a channel has been sent, in whole per cent, for the thin bar.
// Rounded down: the bar is full only when everything was sent.
export const sentShare = (counts: Counts) => (counts.total > 0 ? Math.floor((100 * counts.sent) / counts.total) : 0)

// The one line that must not be missed while sending: messages that could
// not be sent and messages whose result nobody knows. Empty when there are
// none.
export function sendingWarning(sending: Progress): string {
  const found: [number, string][] = [
    [sending.sms.failed, 'SMS gönderilemedi'],
    [sending.sms.unknown, "SMS'in sonucu bilinmiyor"],
    [sending.email.failed, 'e-posta gönderilemedi'],
    [sending.email.unknown, 'e-postanın sonucu bilinmiyor'],
  ]
  const said = found.filter(([n]) => n > 0).map(([n, what]) => `${count(n)} ${what}`)
  return said.length > 0 ? `${said.join(', ')}.` : ''
}

// --- The four steps under the dark block ---

export interface Step {
  name: string
  state: string
  current: boolean
}

const STEP_NAMES = ['Kime gidecek', 'Ne gidecek', 'Onay', 'Gönderim']

// For every status: which step the campaign is on (-1: none) and what each
// step says. The first is replaced by the number of people once it is known.
const stepStates: Record<CampaignStatus, { current: number; states: string[] }> = {
  understanding: { current: 0, states: ['istek okunuyor', 'kitleden sonra', 'mesajlardan sonra', 'onaydan sonra'] },
  asking: { current: 0, states: ['bir soru var', 'kitleden sonra', 'mesajlardan sonra', 'onaydan sonra'] },
  writing: { current: 1, states: ['', 'yazılıyor', 'mesajlardan sonra', 'onaydan sonra'] },
  ready: { current: 2, states: ['', 'SMS ve e-posta hazır', 'seni bekliyor', 'onaydan sonra'] },
  sending: { current: 3, states: ['', 'SMS ve e-posta', 'onayladın', 'sürüyor'] },
  done: { current: 3, states: ['', 'SMS ve e-posta', 'onayladın', 'tamamlandı'] },
  failed: { current: -1, states: ['belirlenemedi', 'yazılmadı', 'istenmedi', 'başlamadı'] },
}

export function stepsOf(campaign: Pick<Campaign, 'status' | 'audience'>): Step[] {
  const { current, states } = stepStates[campaign.status]
  return STEP_NAMES.map((name, i) => ({
    name,
    current: i === current,
    state:
      i === 0 && campaign.audience
        ? `${count(campaign.audience.matching)} kişi kurala uyuyor`
        : (states[i] ?? ''),
  }))
}
