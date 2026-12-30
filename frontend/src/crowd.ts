// The dots: every dot is a customer. These plain functions decide which dots
// a step shows, in what order and how each is painted, where a dot stands,
// which dot is under the pointer, and what the screen says about one person.
// The component only draws what they return (decision 11).
import type { Campaign, MessageState, Person, Rule, Verdict } from './api'
import { count, sendingStateLabel } from './campaign'
import type { StepName } from './steps'

// --- Which dots, and how they look ---

// How a channel's half of a dot is filled: the message went out, it waits,
// or it did not go (or nobody knows whether it did).
export type Fill = 'full' | 'dim' | 'bad'

export type Paint =
  // A customer nothing is known about yet, or one the rules put out (faint).
  | { kind: 'plain'; alpha: number }
  // Fits the rules but may be sent nothing.
  | { kind: 'hollow' }
  // One colour per channel; null where no message goes on that channel.
  | { kind: 'channels'; sms: Fill | null; email: Fill | null }

export interface Scene {
  // Places in `people`, in the order the dots stand. Who is not here is not drawn.
  list: number[]
  // By place in `people`.
  paint: Paint[]
}

// How visible a person the rules put out is, when they are shown at all.
export const OUT = 0.2

// 0 both channels, 1 SMS only, 2 e-mail only, 3 neither: the order the
// groups stand in, and the order of the legend.
export const groupOf = (sms: boolean, email: boolean) => (sms ? (email ? 0 : 1) : email ? 2 : 3)

const fillOf = (state: MessageState): Fill | null =>
  state === '' ? null : state === 'sent' ? 'full' : state === 'queued' || state === 'retrying' ? 'dim' : 'bad'

export interface Showing {
  step: StepName
  // While the rules are being read one by one: how many of them count so
  // far. Null when nothing is being read.
  revealed: number | null
  // The numbers of the audience rules, in order.
  rules: number[]
  // Whether the people the rules put out are shown too (step "kitle").
  showOut: boolean
}

// What the dots of a step are. Without verdicts nobody has been chosen yet:
// every customer is there, all alike.
export function sceneOf(people: Person[], verdicts: Verdict[] | null, showing: Showing): Scene {
  const everyone = people.map((_person, i) => i)
  if (!verdicts || verdicts.length !== people.length || showing.step === 'istek')
    return { list: everyone, paint: people.map(() => ({ kind: 'plain', alpha: 1 })) }

  const { step, revealed, rules, showOut } = showing
  if (step === 'kitle' && revealed !== null) {
    // A person is still in while none of the rules read so far put them out.
    const read = rules.slice(0, revealed)
    return {
      list: everyone,
      paint: verdicts.map((v) => ({ kind: 'plain', alpha: read.includes(v.failed) ? OUT : 1 })),
    }
  }

  const fits = everyone.filter((i) => verdicts[i]!.failed === 0)
  if (step === 'kitle') {
    // Those the last rules put out stand first among the rest: they got furthest.
    const out = showOut ? everyone.filter((i) => verdicts[i]!.failed !== 0) : []
    out.sort((a, b) => verdicts[b]!.failed - verdicts[a]!.failed || a - b)
    return {
      list: [...fits, ...out],
      paint: verdicts.map((v) => ({ kind: 'plain', alpha: v.failed === 0 ? 1 : OUT })),
    }
  }

  // From here on a dot says what its person gets. Before the approval that
  // is what they may be sent; after it, the messages that were written.
  const sending = step === 'gonderim'
  const channels = (i: number): [Fill | null, Fill | null] =>
    sending
      ? [fillOf(verdicts[i]!.sms), fillOf(verdicts[i]!.email)]
      : [people[i]!.sms ? 'full' : null, people[i]!.email ? 'full' : null]
  const shown = sending ? everyone.filter((i) => verdicts[i]!.failed === 0 || verdicts[i]!.sms || verdicts[i]!.email) : fits
  const group = (i: number) => groupOf(channels(i)[0] !== null, channels(i)[1] !== null)
  shown.sort((a, b) => group(a) - group(b) || a - b)
  return {
    list: shown,
    paint: people.map((_person, i) => {
      const [sms, email] = channels(i)
      return sms || email ? { kind: 'channels', sms, email } : { kind: 'hollow' }
    }),
  }
}

// --- Where a dot stands ---

// A grid of square cells that holds n dots in a box. Few dots do not grow
// without limit: a cell is at most 30 wide.
export interface Grid {
  cell: number
  cols: number
}

export function gridOf(n: number, width: number, height: number): Grid {
  if (n <= 0 || width <= 0 || height <= 0) return { cell: 0, cols: 1 }
  let cell = Math.sqrt((width * height) / n)
  while (Math.floor(width / cell) * Math.floor(height / cell) < n) cell *= 0.995
  cell = Math.min(cell, 30)
  return { cell, cols: Math.max(1, Math.floor(width / cell)) }
}

// The centre and the radius of the nth dot of a grid.
export const spotOf = (nth: number, grid: Grid) => ({
  x: ((nth % grid.cols) + 0.5) * grid.cell,
  y: (Math.floor(nth / grid.cols) + 0.5) * grid.cell,
  r: grid.cell * 0.34,
})

// The dot whose cell holds a point; -1 when there is none there.
export function dotAt(x: number, y: number, n: number, grid: Grid): number {
  if (grid.cell <= 0 || x < 0 || y < 0) return -1
  const col = Math.floor(x / grid.cell)
  const nth = Math.floor(y / grid.cell) * grid.cols + col
  return col < grid.cols && nth < n ? nth : -1
}

// Where a key takes the selection, among n dots in rows of `cols`: the arrow
// keys move one dot, Home and End go to the first and the last. Null for a
// key that does not move it. The first key lands on the first dot.
export function moveTo(key: string, at: number, n: number, cols: number): number | null {
  if (n === 0) return null
  if (key === 'Home') return 0
  if (key === 'End') return n - 1
  const by = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: cols, ArrowUp: -cols }[key]
  if (by === undefined) return null
  if (at < 0) return 0
  return at + by >= 0 && at + by < n ? at + by : at
}

// --- What the screen says about one person ---

export interface Card {
  name: string
  who: string
  facts: [string, string][]
  // Why they are in or out, or what happened to their messages. Empty while
  // nobody has been chosen.
  verdict: string
}

const ago = (days: number) => (days < 0 ? 'kaydı yok' : days === 0 ? 'bugün' : `${days} gün önce`)
const genderName: Record<Person['gender'], string> = {
  female: 'kadın',
  male: 'erkek',
  unspecified: 'cinsiyeti kayıtlı değil',
}
const MAY_GET = ['SMS ve e-posta', 'yalnız SMS', 'yalnız e-posta', 'yok']
// A channel counts only with a consent and an address, so "none" is said so.
export const GETS_NOTHING = 'Mesaj almayacak: izni ya da adresi yok'

// The sentence about one person and one campaign. The reason someone is out
// is the server's own reading of the rule; there is no second wording here.
export function verdictOf(person: Person, verdict: Verdict | null, step: StepName, rules: Rule[]): string {
  if (!verdict || step === 'istek') return ''
  if (step === 'gonderim' && (verdict.sms || verdict.email)) {
    const said = [
      verdict.sms && `SMS: ${sendingStateLabel[verdict.sms]}`,
      verdict.email && `E-posta: ${sendingStateLabel[verdict.email]}`,
    ]
    return said.filter(Boolean).join('. ')
  }
  if (verdict.failed !== 0) return `Elendi. Uymadığı kural: ${rules[verdict.failed - 1]?.reading ?? ''}`
  if (step === 'kitle') {
    const n = rules.filter((rule) => rule.scope === 'audience').length
    return n === 1 ? 'Seçildi: kurala uyuyor' : `Seçildi: ${n} kuralın hepsine uyuyor`
  }
  return [
    'SMS ve e-posta alacak',
    'Yalnız SMS alacak',
    'Yalnız e-posta alacak',
    GETS_NOTHING,
  ][groupOf(person.sms, person.email)]!
}

export function cardOf(person: Person, verdict: Verdict | null, step: StepName, rules: Rule[]): Card {
  return {
    name: person.first_name || 'Adı kayıtlı değil',
    who: `${person.age} yaşında, ${genderName[person.gender]}, ${person.city}`,
    facts: [
      ['Sepete son ekleme', ago(person.cart_days)],
      ['Sipariş sayısı', count(person.orders)],
      ['Son sipariş', ago(person.order_days)],
      ['Mesaj izni', MAY_GET[groupOf(person.sms, person.email)]!],
    ],
    verdict: verdictOf(person, verdict, step, rules),
  }
}

// The card as one sentence, for a screen reader.
export const cardText = (card: Card) =>
  [card.name, card.who, ...card.facts.map(([what, value]) => `${what}: ${value}`), card.verdict].filter(Boolean).join(', ')

// --- What the pane says in words: the dots tell nothing that is not written ---

export interface Headline {
  n: number
  text: string
}

// The big number and its line. `left` is the number of people still in
// while the rules are being read one by one; null otherwise.
export function headlineOf(step: StepName, campaign: Campaign | null, total: number, left: number | null): Headline {
  const audience = campaign?.audience
  if (!campaign || step === 'istek') return { n: total, text: 'müşterin var' }
  if (step === 'kitle' || !audience) {
    if (left !== null) return { n: left, text: 'kişi kaldı' }
    if (audience) return { n: audience.matching, text: 'kişi isteğine uyuyor' }
    return {
      n: total,
      text: campaign.status === 'asking' ? 'müşterin var; soru açıkken kitle belli olmaz' : 'müşterin var, henüz kimse seçilmedi',
    }
  }
  if (step === 'mesajlar') return { n: audience.matching, text: 'kişiden kime ne gidecek' }
  if (step === 'onay' || !campaign.sending) return { n: audience.sms + audience.email, text: 'mesaj gidecek' }
  const { sms, email } = campaign.sending
  return { n: sms.sent + email.sent, text: `/ ${count(sms.total + email.total)} mesaj gönderildi` }
}

export interface Key {
  swatch: 'plain' | 'both' | 'sms' | 'email' | 'hollow' | 'bad'
  // Empty when the line is not about a number.
  n: string
  text: string
}

// The lines under the dots. With more customers than dots the first line
// says how many people one dot stands for.
export function legendOf(step: StepName, campaign: Campaign | null, perDot: number): Key[] {
  const dot: Key =
    perDot > 1
      ? { swatch: 'plain', n: '', text: `Her nokta yaklaşık ${count(perDot)} müşteri. Birini seç, o noktadaki kişilerden birini gör.` }
      : { swatch: 'plain', n: '', text: 'Her nokta bir müşteri. Birini seç, kim olduğunu gör.' }
  const audience = campaign?.audience
  if (!campaign || !audience || step === 'istek' || step === 'kitle') return [dot]
  const { both, sms_only, email_only, neither } = audience.groups
  const many = perDot > 1 ? [dot] : []
  if (step === 'gonderim' && campaign.sending) {
    const { sms, email } = campaign.sending
    const bad = [sms, email].reduce((n, c) => n + c.unknown + c.failed + c.consent_withdrawn, 0)
    return [
      ...many,
      { swatch: 'sms', n: count(sms.sent), text: 'SMS gönderildi' },
      { swatch: 'email', n: count(email.sent), text: 'e-posta gönderildi' },
      ...(bad > 0 ? [{ swatch: 'bad', n: count(bad), text: 'gönderilmedi ya da sonucu bilinmiyor' } as Key] : []),
      { swatch: 'hollow', n: count(neither), text: 'kişinin izni ya da adresi yok' },
    ]
  }
  return [
    ...many,
    { swatch: 'both', n: count(both), text: 'kişi ikisini de alacak' },
    { swatch: 'sms', n: count(sms_only), text: 'yalnız SMS' },
    { swatch: 'email', n: count(email_only), text: 'yalnız e-posta' },
    { swatch: 'hollow', n: count(neither), text: 'izni ya da adresi yok, almayacak' },
  ]
}
