// The dots: every dot is a customer. These plain functions decide which dots
// a step shows, in what order and how each is painted, where a dot stands,
// which dot is under the pointer, how the lens over the chosen dot bends its
// neighbourhood, and what the screen says about one person.
// The component only draws what they return (decision 11).
import type { Campaign, MessageState, Person, Rule, Verdict } from './api'
import { count, stateLabel } from './campaign'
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
  // Where each of them lives, by place in `people`: the map stands on it.
  cities: string[]
}

// The two views of the same dots: side by side, or each in its city.
export type View = 'kisiler' | 'harita'

// How visible a person the rules put out is, when they are shown at all.
export const OUT = 0.2

// 0 both channels, 1 SMS only, 2 e-mail only, 3 neither: the order the
// groups stand in, and the order of the legend.
export const groupOf = (sms: boolean, email: boolean) => (sms ? (email ? 0 : 1) : email ? 2 : 3)

const fillOf = (state: MessageState): Fill | null =>
  state === '' ? null : state === 'sent' ? 'full' : state === 'queued' || state === 'retrying' ? 'dim' : 'bad'

// The step the dots are drawn for. Right after the approval the people's
// message states have not been read yet (`known` is false): until they
// are, the dots stay as the approval showed them, what each person may be
// sent, instead of standing empty and in another order for a moment.
export const sceneStep = (step: StepName, known: boolean): StepName => (step === 'gonderim' && !known ? 'onay' : step)

export interface Showing {
  step: StepName
  // While the rules are being read one by one: how many of them count so
  // far. Null when nothing is being read.
  revealed: number | null
  // The numbers of the audience rules, in order.
  rules: number[]
  // Whether the people the rules put out are shown too (step "kitle").
  showOut: boolean
  // A person who is pinned stays on the approval step also when they no
  // longer fit a rule (a purchase on trial): the strip still speaks of them.
  keep?: number
}

// What the dots of a step are. Without verdicts nobody has been chosen yet:
// every customer is there, all alike.
export const sceneOf = (people: Person[], verdicts: Verdict[] | null, showing: Showing): Scene => ({
  ...dotsOf(people, verdicts, showing),
  cities: people.map((person) => person.city),
})

function dotsOf(people: Person[], verdicts: Verdict[] | null, showing: Showing): Pick<Scene, 'list' | 'paint'> {
  const everyone = people.map((_person, i) => i)
  if (!verdicts || verdicts.length !== people.length || showing.step === 'istek')
    return { list: everyone, paint: people.map(() => ({ kind: 'plain', alpha: 1 })) }

  const { step, revealed, rules, showOut, keep } = showing
  if (step === 'kitle' && revealed !== null) {
    // A person is still in while none of the rules read so far put them out.
    const read = rules.slice(0, revealed)
    return {
      list: everyone,
      paint: verdicts.map((v) => ({ kind: 'plain', alpha: v.failed.some((rule) => read.includes(rule)) ? OUT : 1 })),
    }
  }

  const fits = everyone.filter((i) => verdicts[i]!.failed.length === 0)
  if (step === 'kitle') {
    // The people put out follow those who fit, in the order of their numbers.
    const out = showOut ? everyone.filter((i) => verdicts[i]!.failed.length > 0) : []
    return {
      list: [...fits, ...out],
      paint: verdicts.map((v) => ({ kind: 'plain', alpha: v.failed.length === 0 ? 1 : OUT })),
    }
  }

  // From here on a dot says what its person gets. Before the approval that
  // is what they may be sent; after it, the messages that were written.
  const sending = step === 'gonderim'
  const kept = (i: number) => step === 'onay' && i === keep && verdicts[i]!.failed.length > 0
  const channels = (i: number): [Fill | null, Fill | null] =>
    sending
      ? [fillOf(verdicts[i]!.sms), fillOf(verdicts[i]!.email)]
      : kept(i)
        ? [null, null]
        : [verdicts[i]!.why_sms === '' ? 'full' : null, verdicts[i]!.why_email === '' ? 'full' : null]
  const shown = everyone.filter((i) => verdicts[i]!.failed.length === 0 || (sending ? verdicts[i]!.sms || verdicts[i]!.email : kept(i)))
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

// Whether a dot is one of the people the step is about, and not one of those
// the rules put out who are only shown beside them.
export const counts = (paint: Paint | undefined) => paint !== undefined && (paint.kind !== 'plain' || paint.alpha > OUT)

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

// --- The lens: the neighbourhood of the chosen dot, enlarged ---

// A lens over the dots. `power` 0 is no lens; with power p the dot at its
// centre is drawn p + 1 times as large.
export interface Lens {
  x: number
  y: number
  power: number
  radius: number
}

export interface Spot {
  x: number
  y: number
  r: number
}

export const LENS_RADIUS = 66
// How large the chosen dot is drawn, and the ring around it.
export const CHOSEN_RADIUS = 11
export const RING = 4
// How far the canvas reaches past the box of the dots on each side, so that
// a dot on the edge or in a corner can grow without being cut. A phone has
// less room beside the dots.
export const bleedFor = (width: number) => (width < 480 ? 16 : 30)

// The power a lens needs over a dot of radius r: the chosen dot becomes
// CHOSEN_RADIUS large, and grows by a quarter at least.
export const powerFor = (r: number) => Math.max(0.25, CHOSEN_RADIUS / r - 1)

// Where a dot is drawn under the lens. The dot at the centre stays where it
// is and grows; its neighbours move outwards and grow less the further they
// are; at the rim nothing changes, so the dots outside do not jump.
export function throughLens(dot: Spot, lens: Lens): Spot {
  const dx = dot.x - lens.x
  const dy = dot.y - lens.y
  const far = Math.hypot(dx, dy)
  if (lens.power <= 0 || far >= lens.radius) return dot
  const squeeze = (lens.power * far) / lens.radius + 1
  const push = (lens.power + 1) / squeeze
  return { x: lens.x + dx * push, y: lens.y + dy * push, r: dot.r * Math.max(1, push / squeeze) }
}

// Whether a dot lies wholly inside the canvas. A neighbour that the lens
// pushed half out of it is not drawn at all.
export const inCanvas = (dot: Spot, width: number, height: number, bleed: number) =>
  dot.x - dot.r >= -bleed && dot.x + dot.r <= width + bleed && dot.y - dot.r >= -bleed && dot.y + dot.r <= height + bleed

// Where the name of the chosen dot stands: centred above it, below when
// there is no room above, and never outside the canvas.
export function tagSpot(dot: Spot, tagWidth: number, width: number, bleed: number): { x: number; y: number } {
  const clear = Math.max(dot.r * 1.25, CHOSEN_RADIUS) + 9
  const above = dot.y - clear - 28
  return {
    x: Math.max(4 - bleed, Math.min(width + bleed - 4 - tagWidth, dot.x - tagWidth / 2)),
    y: above < -bleed - 4 ? dot.y + clear : above,
  }
}

// --- What the screen says about one person ---

// The strip under the dots. It always has the same three parts, so nothing
// jumps while the pointer walks from dot to dot.
export interface Strip {
  name: string
  who: string
  where: string
  // How much they shop: their orders, and what they spent in a year.
  shop: string
  // One line for every rule that decides who: the person's own record, and
  // whether it fits the rule. `fits` is null before there are rules: then
  // the lines are just their record.
  lines: { fits: boolean | null; text: string }[]
  // Chosen or not, in two words.
  status: string
  // What goes to them on each channel, or went.
  channels: { swatch: Key['swatch']; text: string }[]
  note: string
}

const ago = (days: number) => (days < 0 ? 'kaydı yok' : days === 0 ? 'bugün' : `${days} gün önce`)
const genderName: Record<Person['gender'], string> = {
  female: 'kadın',
  male: 'erkek',
  unspecified: 'cinsiyeti kayıtlı değil',
}
// A channel counts only with a consent and an address, so "none" is said so.
export const NO_WAY = 'izni ya da adresi yok'
// One address gets one message, and none when somebody at it said no. The strip has room for a few words; the whole reason stands beside the
// texts of the person and on the approval.
export const SHARES = 'Numarası ya da adresi ortak.'
export const GETS_NOTHING = `Mesaj almayacak: ${NO_WAY}`

const MONTHS = ['Ocak', 'Şubat', 'Mart', 'Nisan', 'Mayıs', 'Haziran', 'Temmuz', 'Ağustos', 'Eylül', 'Ekim', 'Kasım', 'Aralık']

// What a rule looks at, as this person's record has it. The server says what
// the rule is about, the number it counted for this person and whether they
// fit; this only writes the record into a sentence.
export function factOf(person: Person, rule: Pick<Rule, 'about' | 'span'>, value: number): string {
  switch (rule.about) {
    case 'everyone':
      return 'Müşterin'
    case 'cart':
      return value > 0 ? `${rule.span} sepetine ${count(value)} kez ürün ekledi` : `${rule.span} sepetine ürün eklemedi`
    case 'order':
    case 'top_orders':
      return value > 0 ? `${rule.span} ${count(value)} sipariş verdi` : `${rule.span} sipariş vermedi`
    case 'spend':
    case 'top_spend':
      return value > 0 ? `${rule.span} ${count(value)} TL harcadı` : `${rule.span} harcaması yok`
    case 'joined':
      return person.joined_days < 0 ? 'Üyelik günü kayıtlı değil' : `${count(person.joined_days)} gün önce üye oldu`
    case 'city':
      return `Şehri ${person.city}`
    case 'gender':
      return { female: 'Kadın', male: 'Erkek', unspecified: 'Cinsiyeti kayıtlı değil' }[person.gender]
    case 'age':
      return `${person.age} yaşında`
    case 'birthday':
      return `Doğum günü ${Number(person.birthday.slice(3))} ${MONTHS[Number(person.birthday.slice(0, 2)) - 1]}`
    default:
      return ''
  }
}

// `known` is whether the verdict was read after the campaign's messages were
// written. Until then the sending step claims nothing about a message: what
// the verdict has is from before the approval.
export function stripOf(person: Person, verdict: Verdict | null, step: StepName, rules: Rule[], known = true, stopping = false): Strip {
  const strip: Strip = {
    name: person.first_name || 'Adı kayıtlı değil',
    who: `${person.age} yaşında, ${genderName[person.gender]}`,
    where: person.city,
    shop: `${count(person.orders)} sipariş, son 1 yılda ${count(person.spent_year)} TL`,
    lines: [],
    status: '',
    channels: [],
    note: '',
  }
  // Whether a message of this campaign goes to them is the server's word
  // (why_sms, why_email); without a campaign, their own consent and address.
  const whys = [verdict?.why_sms ?? (person.sms ? '' : 'no_consent'), verdict?.why_email ?? (person.email ? '' : 'no_consent')]
  const names = [
    ['SMS', whys[0] === '', verdict?.sms ?? '', 'sms'],
    ['E-posta', whys[1] === '', verdict?.email ?? '', 'email'],
  ] as const

  // A channel counts only with a consent and an address of their own. The
  // lines stay short, one to a channel; why a channel is closed is said
  // once, under them. A channel the campaign does not use needs no reason.
  const closed = (of: readonly string[] = whys) => {
    const reasons = of.filter((why) => why !== '' && why !== 'off')
    if (reasons.length === 0) return ''
    return reasons.some((why) => why.startsWith('shared')) ? SHARES : `${NO_WAY[0]!.toLocaleUpperCase('tr-TR')}${NO_WAY.slice(1)}.`
  }

  // Nobody has been chosen yet: their record, and what may reach them.
  if (!verdict || step === 'istek') {
    strip.lines = [
      `Sepetine son ekleme: ${ago(person.cart_days)}`,
      `Sipariş sayısı: ${count(person.orders)}`,
      `Son 1 yılda harcadığı: ${count(person.spent_year)} TL`,
    ].map((text) => ({ fits: null, text }))
    strip.status = 'Mesaj izni'
    strip.channels = names.map(([name, may, , swatch]) =>
      may ? { swatch, text: `${name}: var` } : { swatch: 'hollow', text: `${name}: yok` },
    )
    strip.note = closed()
    return strip
  }

  // The numbers come in the order of the rules that decide who.
  let nth = 0
  strip.lines = rules.flatMap((rule, i) =>
    rule.scope === 'audience' ? [{ fits: !verdict.failed.includes(i + 1), text: factOf(person, rule, verdict.values[nth++] ?? 0) }] : [],
  )
  // After the approval the messages that were written speak for themselves,
  // each in its fixed name (decision 17).
  if (step === 'gonderim' && (verdict.sms || verdict.email)) {
    strip.status = 'Seçildi'
    strip.channels = names.map(([name, , state, swatch]) =>
      state === ''
        ? { swatch: 'hollow', text: `${name} gitmedi` }
        : {
            swatch: state === 'unknown' || state === 'failed' || state === 'consent_withdrawn' || state === 'purchased' || state === 'stopped' ? 'bad' : swatch,
            text: `${name}: ${stateLabel(state, stopping)}`,
          },
    )
    // A channel with a message has said what became of it; the reason is for
    // one that has none.
    strip.note = closed(whys.filter((_, i) => names[i]![2] === ''))
    return strip
  }
  if (verdict.failed.length > 0) {
    strip.status = 'Seçilmedi'
    strip.note = 'Mesaj almayacak.'
    return strip
  }
  strip.status = whys.includes('') ? 'Seçildi' : 'Seçildi, mesaj alamaz'
  if (step === 'gonderim') {
    // No message of this campaign was written for them, on either channel:
    // nothing went. "Gitti" is never said from a consent alone; before the
    // messages are known, nothing is said at all.
    strip.channels = names.map(([name]) => ({ swatch: 'hollow', text: known ? `${name} gitmedi` : `${name}: durumu bekleniyor` }))
    strip.note = known ? closed() : ''
    return strip
  }
  strip.channels = names.map(([name, may, , swatch]) =>
    may ? { swatch, text: `${name} alacak` } : { swatch: 'hollow', text: `${name} almayacak` },
  )
  strip.note = closed()
  return strip
}

// The strip as one sentence, for a screen reader: whether a rule fits is
// said in words there, not by a tick.
export const stripText = (strip: Strip) =>
  [
    strip.name,
    strip.who,
    strip.where,
    strip.shop,
    ...strip.lines.map((line) => (line.fits === null ? line.text : `${line.fits ? 'Uyuyor' : 'Uymuyor'}: ${line.text}`)),
    strip.status,
    ...strip.channels.map((channel) => channel.text),
    strip.note,
  ]
    .filter(Boolean)
    .join(', ')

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
    // While a proposal or unused words wait for the marketer the plan is not
    // yet what they asked for, and the number does not say that it is.
    if (audience && (campaign.rules.some((rule) => rule.unconfirmed) || campaign.unused.some((one) => one.unconfirmed)))
      return { n: audience.matching, text: 'kişi bu kurallara uyuyor; kabul etmediğin bir şey var' }
    if (audience) return { n: audience.matching, text: 'kişi isteğine uyuyor' }
    return {
      n: total,
      text: campaign.status === 'asking' ? 'müşterin var; soru açıkken kitle belli olmaz' : 'müşterin var, henüz kimse seçilmedi',
    }
  }
  if (step === 'mesajlar') return { n: audience.matching, text: 'kişiden kime ne gidecek' }
  // On the approval the number is that of the frozen list, as on the button.
  if (step === 'onay' && !campaign.sending && campaign.list) return { n: campaign.list.sms + campaign.list.email, text: 'mesaj listede' }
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
      ? { swatch: 'plain', n: '', text: `Her nokta yaklaşık ${count(perDot)} müşteri. Üzerine gel ya da seç, o noktadaki kişilerden birini gör.` }
      : { swatch: 'plain', n: '', text: 'Her nokta bir müşteri. Üzerine gel ya da seç, kim olduğunu gör.' }
  const audience = campaign?.audience
  if (!campaign || !audience || step === 'istek' || step === 'kitle') return [dot]
  const { both, sms_only, email_only, neither } = audience.groups
  const many = perDot > 1 ? [dot] : []
  if (step === 'gonderim' && campaign.sending) {
    const { sms, email } = campaign.sending
    const bad = [sms, email].reduce((n, c) => n + c.unknown + c.failed + c.consent_withdrawn + c.purchased + c.stopped, 0)
    return [
      ...many,
      { swatch: 'sms', n: count(sms.sent), text: 'SMS gönderildi' },
      { swatch: 'email', n: count(email.sent), text: 'e-posta gönderildi' },
      ...(bad > 0 ? [{ swatch: 'bad', n: count(bad), text: 'gönderilmedi ya da sonucu bilinmiyor' } as Key] : []),
      { swatch: 'hollow', n: count(neither), text: 'kişi mesaj almadı: izin, adres ya da ortak adres' },
    ]
  }
  return [
    ...many,
    { swatch: 'both', n: count(both), text: 'kişi ikisini de alacak' },
    { swatch: 'sms', n: count(sms_only), text: 'kişi yalnız SMS alacak' },
    { swatch: 'email', n: count(email_only), text: 'kişi yalnız e-posta alacak' },
    { swatch: 'hollow', n: count(neither), text: 'kişi mesaj almayacak: izni ya da adresi yok, ya da adresini başkasıyla paylaşıyor' },
  ]
}
