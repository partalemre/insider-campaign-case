import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Campaign, Person, Verdict } from './api'
import {
  cardOf,
  cardText,
  dotAt,
  GETS_NOTHING,
  gridOf,
  groupOf,
  headlineOf,
  legendOf,
  moveTo,
  OUT,
  sceneOf,
  spotOf,
  type Showing,
} from './crowd'

const sample = contract.campaign as Campaign

const person = (id: number, sms: boolean, email: boolean, some: Partial<Person> = {}): Person => ({
  id,
  first_name: `Kişi ${id}`,
  city: 'İstanbul',
  age: 30,
  gender: 'female',
  cart_days: 3,
  orders: 0,
  order_days: -1,
  sms,
  email,
  ...some,
})
// Six people: the first four fit the rules, the fifth fails rule 1 and the
// sixth rule 3. Of those who fit, one may get nothing, one both, one only
// the e-mail and one only the SMS.
const people = [person(1, false, false), person(2, true, true), person(3, false, true), person(4, true, false), person(5, true, true), person(6, true, true)]
const verdict = (id: number, failed: number, sms: Verdict['sms'] = '', email: Verdict['email'] = ''): Verdict => ({
  id,
  failed: failed ? [failed] : [],
  sms,
  email,
})
const verdicts = [verdict(1, 0), verdict(2, 0), verdict(3, 0), verdict(4, 0), verdict(5, 1), verdict(6, 3)]
const showing = (step: Showing['step'], some: Partial<Showing> = {}): Showing => ({
  step,
  revealed: null,
  rules: [1, 2, 3],
  showOut: false,
  ...some,
})

test('before anybody is chosen every customer is a dot, all alike', () => {
  for (const scene of [sceneOf(people, null, showing('kitle')), sceneOf(people, verdicts, showing('istek'))]) {
    expect(scene.list).toEqual([0, 1, 2, 3, 4, 5])
    expect(scene.paint.every((paint) => paint.kind === 'plain' && paint.alpha === 1)).toBe(true)
  }
  // Verdicts about other dots than these are not used.
  expect(sceneOf(people, verdicts.slice(0, 3), showing('onay')).list).toHaveLength(6)
})

test('while the rules are read, a person fades when a rule read so far puts them out', () => {
  const alphas = (revealed: number) =>
    sceneOf(people, verdicts, showing('kitle', { revealed })).paint.map((paint) => (paint.kind === 'plain' ? paint.alpha : null))
  expect(alphas(0)).toEqual([1, 1, 1, 1, 1, 1])
  expect(alphas(1)).toEqual([1, 1, 1, 1, OUT, 1])
  expect(alphas(2)).toEqual([1, 1, 1, 1, OUT, 1])
  expect(alphas(3)).toEqual([1, 1, 1, 1, OUT, OUT])
  expect(sceneOf(people, verdicts, showing('kitle', { revealed: 1 })).list).toHaveLength(6)
})

test('once the rules are read only the people who fit are dots, in the order of their numbers', () => {
  expect(sceneOf(people, verdicts, showing('kitle')).list).toEqual([0, 1, 2, 3])
})

test('"show the others" adds the people put out, faint, after those who fit', () => {
  const scene = sceneOf(people, verdicts, showing('kitle', { showOut: true }))
  expect(scene.list).toEqual([0, 1, 2, 3, 4, 5])
  expect(scene.paint[4]).toEqual({ kind: 'plain', alpha: OUT })
  expect(scene.paint[0]).toEqual({ kind: 'plain', alpha: 1 })
})

test('before the approval a dot is coloured by what its person may be sent, group by group', () => {
  expect(groupOf(true, true)).toBe(0)
  expect(groupOf(true, false)).toBe(1)
  expect(groupOf(false, true)).toBe(2)
  expect(groupOf(false, false)).toBe(3)
  for (const step of ['mesajlar', 'onay'] as const) {
    const scene = sceneOf(people, verdicts, showing(step))
    // Both, then SMS only, then e-mail only, then nothing.
    expect(scene.list).toEqual([1, 3, 2, 0])
    expect(scene.paint.slice(0, 4)).toEqual([
      { kind: 'hollow' },
      { kind: 'channels', sms: 'full', email: 'full' },
      { kind: 'channels', sms: null, email: 'full' },
      { kind: 'channels', sms: 'full', email: null },
    ])
  }
})

test('while sending, each half of a dot is the state of that message', () => {
  const sent = [
    verdict(1, 0),
    verdict(2, 0, 'sent', 'queued'),
    verdict(3, 0, '', 'unknown'),
    verdict(4, 0, 'retrying'),
    // Out by today's data, but a message was written at the approval: still a dot.
    verdict(5, 1, 'failed', 'consent_withdrawn'),
    verdict(6, 3),
  ]
  const scene = sceneOf(people, sent, showing('gonderim'))
  expect(scene.list).toEqual([1, 4, 3, 2, 0])
  expect(scene.paint).toEqual([
    { kind: 'hollow' },
    { kind: 'channels', sms: 'full', email: 'dim' },
    { kind: 'channels', sms: null, email: 'bad' },
    { kind: 'channels', sms: 'dim', email: null },
    { kind: 'channels', sms: 'bad', email: 'bad' },
    { kind: 'hollow' },
  ])
})

test('the grid holds every dot inside the box, and a few dots stay small', () => {
  for (const [n, width, height] of [
    [5000, 700, 600],
    [5000, 354, 220],
    [426, 700, 600],
    [7, 354, 220],
  ] as const) {
    const grid = gridOf(n, width, height)
    const last = spotOf(n - 1, grid)
    expect(grid.cell).toBeLessThanOrEqual(30)
    expect(last.x + last.r).toBeLessThanOrEqual(width)
    expect(last.y + last.r).toBeLessThanOrEqual(height)
  }
  expect(gridOf(7, 354, 220).cell).toBe(30)
  expect(gridOf(0, 354, 220)).toEqual({ cell: 0, cols: 1 })
})

test('the dot under the pointer is the one whose cell holds the point', () => {
  const grid = { cell: 10, cols: 4 }
  expect(dotAt(5, 5, 10, grid)).toBe(0)
  expect(dotAt(39, 5, 10, grid)).toBe(3)
  expect(dotAt(15, 25, 10, grid)).toBe(9)
  // Past the last column, past the last dot, outside the box.
  expect(dotAt(45, 5, 10, grid)).toBe(-1)
  expect(dotAt(25, 25, 10, grid)).toBe(-1)
  expect(dotAt(-1, 5, 10, grid)).toBe(-1)
  const spot = spotOf(9, grid)
  expect(dotAt(spot.x, spot.y, 10, grid)).toBe(9)
})

test('the arrow keys walk the dots, Home and End jump, and nothing leaves the list', () => {
  expect(moveTo('ArrowRight', -1, 10, 4)).toBe(0)
  expect(moveTo('ArrowRight', 0, 10, 4)).toBe(1)
  expect(moveTo('ArrowLeft', 0, 10, 4)).toBe(0)
  expect(moveTo('ArrowDown', 1, 10, 4)).toBe(5)
  expect(moveTo('ArrowDown', 7, 10, 4)).toBe(7)
  expect(moveTo('ArrowUp', 5, 10, 4)).toBe(1)
  expect(moveTo('ArrowUp', 1, 10, 4)).toBe(1)
  expect(moveTo('Home', 7, 10, 4)).toBe(0)
  expect(moveTo('End', 2, 10, 4)).toBe(9)
  expect(moveTo('a', 2, 10, 4)).toBeNull()
  expect(moveTo('End', -1, 0, 4)).toBeNull()
})

const ece = contract.people.people[0] as Person
const nameless = contract.people.people[1] as Person

test('the card says who a person is, and never guesses a name', () => {
  expect(cardOf(ece, null, 'istek', [])).toEqual({
    name: 'Ece',
    who: '36 yaşında, kadın, İstanbul',
    facts: [
      ['Sepete son ekleme', '3 gün önce'],
      ['Sipariş sayısı', '0'],
      ['Son sipariş', 'kaydı yok'],
      ['Mesaj izni', 'SMS ve e-posta'],
    ],
    verdict: '',
  })
  const other = cardOf({ ...nameless, cart_days: 0, orders: 2, order_days: 12 }, null, 'istek', [])
  expect(other.name).toBe('Adı kayıtlı değil')
  expect(other.who).toBe('36 yaşında, cinsiyeti kayıtlı değil, İstanbul')
  expect(other.facts.map(([, value]) => value)).toEqual(['bugün', '2', '12 gün önce', 'yalnız SMS'])
})

test('the card says why a person is in or out, in the words of the rule itself', () => {
  const says = (who: Person, v: Verdict, step: Showing['step']) => cardOf(who, v, step, sample.rules).verdict
  expect(says(ece, verdict(1, 0), 'kitle')).toBe('Seçildi: 3 kuralın hepsine uyuyor')
  expect(says(ece, verdict(1, 2), 'kitle')).toBe('Elendi. Uymadığı kural: Son 30 günde hiç sipariş vermedi')
  expect(says(ece, verdict(1, 3), 'onay')).toBe('Elendi. Uymadığı kural: Şehri İstanbul')
  expect(cardOf(ece, verdict(1, 0), 'kitle', sample.rules.slice(2, 3)).verdict).toBe('Seçildi: kurala uyuyor')
  expect(says(ece, verdict(1, 0), 'mesajlar')).toBe('SMS ve e-posta alacak')
  expect(says(nameless, verdict(4, 0), 'onay')).toBe('Yalnız SMS alacak')
  expect(says({ ...ece, sms: false }, verdict(1, 0), 'onay')).toBe('Yalnız e-posta alacak')
  expect(says({ ...ece, sms: false, email: false }, verdict(1, 0), 'onay')).toBe(GETS_NOTHING)
})

test('while sending the card names the state of each message with the fixed names', () => {
  const says = (v: Verdict) => cardOf(ece, v, 'gonderim', sample.rules).verdict
  expect(says(verdict(1, 0, 'sent', 'queued'))).toBe('SMS: Gönderildi. E-posta: Sırada')
  expect(says(verdict(1, 0, '', 'unknown'))).toBe('E-posta: Sonucu bilinmiyor')
  expect(says(verdict(1, 0, 'consent_withdrawn'))).toBe('SMS: İzni geri çekildi, gönderilmedi')
  expect(cardOf({ ...ece, sms: false, email: false }, verdict(1, 0), 'gonderim', sample.rules).verdict).toBe(GETS_NOTHING)
})

test('a screen reader hears the whole card as one sentence', () => {
  expect(cardText(cardOf(ece, verdict(1, 0), 'kitle', sample.rules))).toBe(
    'Ece, 36 yaşında, kadın, İstanbul, Sepete son ekleme: 3 gün önce, Sipariş sayısı: 0, Son sipariş: kaydı yok, Mesaj izni: SMS ve e-posta, Seçildi: 3 kuralın hepsine uyuyor',
  )
})

const ready: Campaign = { ...sample, status: 'ready', sending: null }

test('the big number is the number of the step, with a line that says what it counts', () => {
  expect(headlineOf('istek', null, 5000, null)).toEqual({ n: 5000, text: 'müşterin var' })
  expect(headlineOf('istek', ready, 5000, null)).toEqual({ n: 5000, text: 'müşterin var' })
  expect(headlineOf('kitle', { ...ready, status: 'understanding', audience: null }, 5000, null)).toEqual({
    n: 5000,
    text: 'müşterin var, henüz kimse seçilmedi',
  })
  expect(headlineOf('kitle', { ...ready, status: 'asking', audience: null }, 5000, null).text).toContain('soru açıkken')
  expect(headlineOf('kitle', ready, 5000, 1927)).toEqual({ n: 1927, text: 'kişi kaldı' })
  expect(headlineOf('kitle', ready, 5000, null)).toEqual({ n: 371, text: 'kişi isteğine uyuyor' })
  expect(headlineOf('mesajlar', ready, 5000, null)).toEqual({ n: 371, text: 'kişiden kime ne gidecek' })
  expect(headlineOf('onay', ready, 5000, null)).toEqual({ n: 521, text: 'mesaj gidecek' })
  expect(headlineOf('gonderim', sample, 5000, null)).toEqual({ n: 419, text: '/ 521 mesaj gönderildi' })
})

test('the legend writes what the colours say, and its groups are the audience', () => {
  expect(legendOf('kitle', ready, 1)).toEqual([
    { swatch: 'plain', n: '', text: 'Her nokta bir müşteri. Birini seç, kim olduğunu gör.' },
  ])
  expect(legendOf('onay', ready, 1).map((key) => [key.swatch, key.n, key.text])).toEqual([
    ['both', '190', 'kişi ikisini de alacak'],
    ['sms', '72', 'yalnız SMS'],
    ['email', '69', 'yalnız e-posta'],
    ['hollow', '40', 'izni ya da adresi yok, almayacak'],
  ])
  expect(legendOf('gonderim', sample, 1).map((key) => [key.swatch, key.n, key.text])).toEqual([
    ['sms', '160', 'SMS gönderildi'],
    ['email', '259', 'e-posta gönderildi'],
    ['bad', '2', 'gönderilmedi ya da sonucu bilinmiyor'],
    ['hollow', '40', 'kişinin izni ya da adresi yok'],
  ])
})

test('with more customers than dots the screen says how many people a dot stands for', () => {
  expect(legendOf('istek', null, 3)[0]!.text).toBe(
    'Her nokta yaklaşık 3 müşteri. Birini seç, o noktadaki kişilerden birini gör.',
  )
  expect(legendOf('onay', ready, 3)).toHaveLength(5)
  expect(legendOf('onay', ready, 3)[0]!.text).toContain('yaklaşık 3 müşteri')
})
