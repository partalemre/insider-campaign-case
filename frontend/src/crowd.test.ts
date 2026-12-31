import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Campaign, Person, Rule, Verdict } from './api'
import {
  bleedFor,
  CHOSEN_RADIUS,
  dotAt,
  factOf,
  gridOf,
  groupOf,
  headlineOf,
  inCanvas,
  legendOf,
  LENS_RADIUS,
  moveTo,
  OUT,
  powerFor,
  RING,
  sceneOf,
  SHARES,
  spotOf,
  stripOf,
  stripText,
  tagSpot,
  throughLens,
  type Showing,
  sceneStep,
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
  birthday: '05-17',
  spent_year: 0,
  joined_days: 400,
  ...some,
})
// Six people: the first four fit the rules, the fifth fails rule 1 and the
// sixth rule 3. Of those who fit, one may get nothing, one both, one only
// the e-mail and one only the SMS.
const people = [person(1, false, false), person(2, true, true), person(3, false, true), person(4, true, false), person(5, true, true), person(6, true, true)]
const verdict = (id: number, failed: number, sms: Verdict['sms'] = '', email: Verdict['email'] = ''): Verdict => ({
  id,
  failed: failed ? [failed] : [],
  values: [1, 0, 0],
  sms,
  email,
  // What the campaign sends them is the server's word; here it follows the person.
  why_sms: people[id - 1]!.sms ? '' : 'no_consent',
  why_email: people[id - 1]!.email ? '' : 'no_address',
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

// --- The lens ---

const lensOver = (spot: { x: number; y: number; r: number }) => ({ x: spot.x, y: spot.y, power: powerFor(spot.r), radius: LENS_RADIUS })

test('under the lens the chosen dot stays where it is and grows; the rim and beyond do not move', () => {
  const grid = gridOf(5000, 700, 500)
  const chosen = spotOf(2000, grid)
  const lens = lensOver(chosen)
  const seen = throughLens(chosen, lens)
  expect([seen.x, seen.y]).toEqual([chosen.x, chosen.y])
  expect(seen.r).toBeCloseTo(CHOSEN_RADIUS)
  // A dot that is already large grows by a quarter, not to a fixed size.
  expect(throughLens({ x: 0, y: 0, r: 10 }, lensOver({ x: 0, y: 0, r: 10 })).r).toBeCloseTo(12.5)

  const onRim = { x: chosen.x + LENS_RADIUS, y: chosen.y, r: chosen.r }
  expect(throughLens(onRim, lens)).toBe(onRim)
  const justInside = throughLens({ ...onRim, x: onRim.x - 0.01 }, lens)
  expect(justInside.x).toBeCloseTo(onRim.x, 0)
  expect(justInside.r).toBeCloseTo(chosen.r)
  // No lens, no change.
  expect(throughLens(onRim, { ...lens, power: 0 })).toBe(onRim)
})

test('the neighbours open outwards in their order, stay inside the lens and never shrink', () => {
  const grid = gridOf(5000, 700, 500)
  const chosen = spotOf(2000, grid)
  const lens = lensOver(chosen)
  let before = 0
  for (let step = 1; step * grid.cell < LENS_RADIUS; step++) {
    const neighbour = { x: chosen.x + step * grid.cell, y: chosen.y, r: chosen.r }
    const seen = throughLens(neighbour, lens)
    const far = seen.x - chosen.x
    expect(far).toBeGreaterThan(step * grid.cell)
    expect(far).toBeGreaterThan(before)
    expect(far).toBeLessThan(LENS_RADIUS)
    expect(seen.r).toBeGreaterThanOrEqual(neighbour.r)
    before = far
  }
})

test('a dot in the corner grows whole: the canvas reaches far enough past the dots', () => {
  // On a phone and on a wide screen, with all 5,000 dots and with a few.
  for (const [n, width, height, window] of [
    [5000, 354, 200, 390],
    [426, 354, 200, 390],
    [5000, 620, 480, 1440],
    [7, 620, 480, 1440],
  ] as const) {
    const grid = gridOf(n, width, height)
    const bleed = bleedFor(window)
    for (const nth of [0, grid.cols - 1, n - 1]) {
      const corner = spotOf(nth, grid)
      const seen = throughLens(corner, lensOver(corner))
      expect(inCanvas({ ...seen, r: seen.r + RING }, width, height, bleed), `dot ${nth} of ${n} at ${width}`).toBe(true)
    }
  }
  // A neighbour pushed half out of the canvas is not in it.
  expect(inCanvas({ x: -20, y: 50, r: 8 }, 354, 200, 16)).toBe(false)
  expect(inCanvas({ x: 5, y: 50, r: 8 }, 354, 200, 16)).toBe(true)
})

test('the name stands above the chosen dot, below it at the top edge, and inside the canvas', () => {
  const dot = { x: 300, y: 200, r: 3 }
  expect(tagSpot(dot, 60, 620, 30)).toEqual({ x: 270, y: 200 - 20 - 28 })
  // At the top there is no room above.
  expect(tagSpot({ ...dot, y: 2 }, 60, 620, 30).y).toBe(22)
  // At the sides the name is kept in.
  expect(tagSpot({ ...dot, x: 1 }, 60, 620, 30).x).toBe(-26)
  expect(tagSpot({ ...dot, x: 619 }, 60, 620, 30).x).toBe(620 + 30 - 4 - 60)
})

// --- The strip under the dots ---

const ece = contract.people.people[0] as Person
const nameless = contract.people.people[1] as Person
// Oğuz has a cart in the last 30 days, bought 12 days ago and lives in Ankara.
const oguz: Person = { ...ece, id: 11, first_name: 'Oğuz', city: 'Ankara', age: 34, gender: 'male', cart_days: 17, orders: 12, order_days: 12, email: false, spent_year: 18450 }
// The numbers the three rules of the sample count: carts and orders in the last 30 days.
const fails = (
  id: number,
  failed: number[],
  sms: Verdict['sms'] = '',
  email: Verdict['email'] = '',
  values = [1, 0, 0],
  whys: [Verdict['why_sms'], Verdict['why_email']] = ['', ''],
): Verdict => ({ id, failed, values, sms, email, why_sms: whys[0], why_email: whys[1] })

test("a rule's line is the person's own record, with the number the server counted", () => {
  const about = (what: Rule['about'], span = '') => ({ about: what, span })
  expect(factOf(ece, about('cart', 'Son 30 günde'), 2)).toBe('Son 30 günde sepetine 2 kez ürün ekledi')
  expect(factOf(ece, about('cart', 'Dün'), 0)).toBe('Dün sepetine ürün eklemedi')
  expect(factOf(ece, about('order', 'Bugüne kadar'), 0)).toBe('Bugüne kadar sipariş vermedi')
  expect(factOf(oguz, about('order', 'Son 90 günde'), 3)).toBe('Son 90 günde 3 sipariş verdi')
  expect(factOf(oguz, about('city'), 0)).toBe('Şehri Ankara')
  expect([factOf(ece, about('gender'), 0), factOf(oguz, about('gender'), 0), factOf(nameless, about('gender'), 0)]).toEqual([
    'Kadın',
    'Erkek',
    'Cinsiyeti kayıtlı değil',
  ])
  expect(factOf(ece, about('age'), 0)).toBe('36 yaşında')
  expect(factOf(ece, about('birthday'), 0)).toBe('Doğum günü 17 Mayıs')
  expect(factOf({ ...ece, birthday: '12-03' }, about('birthday'), 0)).toBe('Doğum günü 3 Aralık')
  expect(factOf(ece, about('everyone'), 0)).toBe('Müşterin')
  // What the history made possible: what they spent, their place by orders or by spending, the day they joined.
  expect(factOf(oguz, about('spend', 'Son 1 yılda'), 18450)).toBe('Son 1 yılda 18.450 TL harcadı')
  expect(factOf(ece, about('spend', 'Son 1 yılda'), 0)).toBe('Son 1 yılda harcaması yok')
  expect(factOf(oguz, about('top_orders', 'Son 1 yılda'), 12)).toBe('Son 1 yılda 12 sipariş verdi')
  expect(factOf(oguz, about('top_spend', 'Son 30 günde'), 2150)).toBe('Son 30 günde 2.150 TL harcadı')
  expect(factOf(ece, about('joined'), 0)).toBe('400 gün önce üye oldu')
  expect(factOf(nameless, about('joined'), 0)).toBe('Üyelik günü kayıtlı değil')
  expect(factOf(oguz, about(''), 0)).toBe('')
})

test('before anybody is chosen the strip is the record of the person, and never guesses a name', () => {
  expect(stripOf(ece, null, 'istek', [])).toEqual({
    name: 'Ece',
    who: '36 yaşında, kadın',
    where: 'İstanbul',
    shop: '0 sipariş, son 1 yılda 0 TL',
    lines: [
      { fits: null, text: 'Sepetine son ekleme: 3 gün önce' },
      { fits: null, text: 'Sipariş sayısı: 0' },
      { fits: null, text: 'Son 1 yılda harcadığı: 0 TL' },
    ],
    status: 'Mesaj izni',
    channels: [
      { swatch: 'sms', text: 'SMS: var' },
      { swatch: 'email', text: 'E-posta: var' },
    ],
    note: '',
  })
  const other = stripOf(nameless, null, 'kitle', sample.rules)
  expect([other.name, other.who]).toEqual(['Adı kayıtlı değil', '36 yaşında, cinsiyeti kayıtlı değil'])
  // A channel is closed without a consent or without an address; which, is said once.
  expect([other.channels[1], other.note]).toEqual([{ swatch: 'hollow', text: 'E-posta: yok' }, 'İzni ya da adresi yok.'])
  // The rules are known but this view was opened on the first step: still the record.
  expect(stripOf(ece, fails(1, []), 'istek', sample.rules).lines.every((line) => line.fits === null)).toBe(true)
})

test('every rule has its line with the record, and whether the person fits it as the server said', () => {
  const chosen = stripOf(ece, fails(1, []), 'kitle', sample.rules)
  expect(chosen.lines).toEqual([
    { fits: true, text: 'Son 30 günde sepetine 1 kez ürün ekledi' },
    { fits: true, text: 'Son 30 günde sipariş vermedi' },
    { fits: true, text: 'Şehri İstanbul' },
  ])
  expect([chosen.status, chosen.note]).toEqual(['Seçildi', ''])
  expect(chosen.channels.map((channel) => channel.text)).toEqual(['SMS alacak', 'E-posta alacak'])

  // Not only the first rule a person does not fit: all of them.
  const out = stripOf(oguz, fails(11, [2, 3], '', '', [1, 1, 0]), 'kitle', sample.rules)
  expect(out.lines).toEqual([
    { fits: true, text: 'Son 30 günde sepetine 1 kez ürün ekledi' },
    { fits: false, text: 'Son 30 günde 1 sipariş verdi' },
    { fits: false, text: 'Şehri Ankara' },
  ])
  expect([out.status, out.note, out.channels]).toEqual(['Seçilmedi', 'Mesaj almayacak.', []])
  // What the server says decides, not the record: the screen works out nothing.
  expect(stripOf(ece, fails(1, [1]), 'kitle', sample.rules).lines[0]).toEqual({
    fits: false,
    text: 'Son 30 günde sepetine 1 kez ürün ekledi',
  })
})

test('beside the rules the strip says what the person gets on each channel', () => {
  const gets = (who: Person, v: Verdict, step: Showing['step'], known = true) => {
    const strip = stripOf(who, v, step, sample.rules, known)
    return [strip.status, ...strip.channels.map((channel) => `${channel.swatch} ${channel.text}`), strip.note]
  }
  const why = 'İzni ya da adresi yok.'
  expect(gets(ece, fails(1, []), 'mesajlar')).toEqual(['Seçildi', 'sms SMS alacak', 'email E-posta alacak', ''])
  expect(gets(oguz, fails(11, [], '', '', [1, 0, 0], ['', 'no_consent']), 'mesajlar')).toEqual([
    'Seçildi',
    'sms SMS alacak',
    'hollow E-posta almayacak',
    why,
  ])
  // What the campaign sends is the server's word, not the person's consent:
  // somebody who said yes and shares a number gets nothing on it, and the
  // strip says why. A channel the campaign does not use needs no reason.
  expect(gets(ece, fails(1, [], '', '', [1, 0, 0], ['shared', '']), 'mesajlar')).toEqual(['Seçildi', 'hollow SMS almayacak', 'email E-posta alacak', SHARES])
  expect(gets(ece, fails(1, [], '', '', [1, 0, 0], ['shared_refused', 'refused']), 'onay')[3]).toBe(SHARES)
  expect(gets(ece, fails(1, [], '', '', [1, 0, 0], ['', 'off']), 'mesajlar')).toEqual(['Seçildi', 'sms SMS alacak', 'hollow E-posta almayacak', ''])
  expect(gets(ece, fails(1, [], '', '', [1, 0, 0], ['refused', 'no_address']), 'onay')).toEqual([
    'Seçildi, mesaj alamaz',
    'hollow SMS almayacak',
    'hollow E-posta almayacak',
    why,
  ])
  // After the approval: the state of each message, in the fixed names.
  expect(gets(ece, fails(1, [], 'sent', 'queued'), 'gonderim')).toEqual(['Seçildi', 'sms SMS: Gönderildi', 'email E-posta: Sırada', ''])
  expect(gets(ece, fails(1, [], '', 'unknown', [1, 0, 0], ['refused', '']), 'gonderim')).toEqual([
    'Seçildi',
    'hollow SMS gitmedi',
    'bad E-posta: Sonucu bilinmiyor',
    why,
  ])
  // Withdrawn after the approval: the state says it, and no second line does.
  expect(gets(ece, fails(1, [], 'consent_withdrawn', 'consent_withdrawn', [1, 0, 0], ['refused', 'refused']), 'gonderim')).toEqual([
    'Seçildi',
    'bad SMS: İzni geri çekildi, gönderilmedi',
    'bad E-posta: İzni geri çekildi, gönderilmedi',
    '',
  ])
  expect(gets(ece, fails(1, [], 'consent_withdrawn', 'failed'), 'gonderim')).toEqual([
    'Seçildi',
    'bad SMS: İzni geri çekildi, gönderilmedi',
    'bad E-posta: Gönderilemedi',
    '',
  ])
  expect(gets(ece, fails(1, [], '', '', [1, 0, 0], ['no_consent', 'no_consent']), 'gonderim').slice(1)).toEqual([
    'hollow SMS gitmedi',
    'hollow E-posta gitmedi',
    why,
  ])
  // Somebody with a consent and no message: nothing was written for them
  // (the approval dropped them), so nothing went. "Gitti" is never said from
  // a consent alone: a browser test read "SMS gitti" for five seconds.
  expect(gets(ece, fails(1, []), 'gonderim')).toEqual(['Seçildi', 'hollow SMS gitmedi', 'hollow E-posta gitmedi', ''])
  // And while what the screen has is still from before the approval, it
  // says so instead of claiming either.
  expect(gets(ece, fails(1, []), 'gonderim', false)).toEqual(['Seçildi', 'hollow SMS: durumu bekleniyor', 'hollow E-posta: durumu bekleniyor', ''])
  // A message state is the server's word and is shown as it is.
  expect(gets(ece, fails(1, [], 'sent', 'queued'), 'gonderim', false)).toEqual(['Seçildi', 'sms SMS: Gönderildi', 'email E-posta: Sırada', ''])
})

test('until the message states are read the dots stay as the approval showed them', () => {
  // A browser test chose "the ninth dot" in that moment and found another
  // person there once the states had come: the order had changed under it.
  expect(sceneStep('gonderim', false)).toBe('onay')
  expect(sceneStep('gonderim', true)).toBe('gonderim')
  expect(sceneStep('onay', false)).toBe('onay')
  expect(sceneStep('kitle', false)).toBe('kitle')
})

test('a screen reader hears the whole strip, and hears in words whether a rule fits', () => {
  expect(stripText(stripOf(oguz, fails(11, [2, 3], '', '', [1, 1, 0]), 'kitle', sample.rules))).toBe(
    'Oğuz, 34 yaşında, erkek, Ankara, 12 sipariş, son 1 yılda 18.450 TL, Uyuyor: Son 30 günde sepetine 1 kez ürün ekledi, Uymuyor: Son 30 günde 1 sipariş verdi, Uymuyor: Şehri Ankara, Seçilmedi, Mesaj almayacak.',
  )
  expect(stripText(stripOf(ece, null, 'istek', []))).toBe(
    'Ece, 36 yaşında, kadın, İstanbul, 0 sipariş, son 1 yılda 0 TL, Sepetine son ekleme: 3 gün önce, Sipariş sayısı: 0, Son 1 yılda harcadığı: 0 TL, Mesaj izni, SMS: var, E-posta: var',
  )
})

test('while a sending is being stopped a message still open is said to be asked about', () => {
  const texts = (stopping: boolean) => stripOf(ece, fails(1, [], 'retrying', 'queued'), 'gonderim', sample.rules, true, stopping).channels.map((one) => one.text)
  expect(texts(false)).toEqual(['SMS: Yeniden denenecek', 'E-posta: Sırada'])
  expect(texts(true)).toEqual(['SMS: Kontrol ediliyor', 'E-posta: Kontrol ediliyor'])
})

test('a pinned person who no longer fits stays on the approval, as somebody who gets nothing', () => {
  // The fifth person fails a rule.
  const scene = sceneOf(people, verdicts, showing('onay', { keep: 4 }))
  expect(scene.list).toHaveLength(5)
  expect(scene.list).toContain(4)
  expect(scene.paint[4]).toEqual({ kind: 'hollow' })
  expect(sceneOf(people, verdicts, showing('mesajlar', { keep: 4 })).list).not.toContain(4)
  // Somebody who fits is there anyway, once.
  expect(sceneOf(people, verdicts, showing('onay', { keep: 1 })).list).toEqual(sceneOf(people, verdicts, showing('onay')).list)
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
  // With something the marketer has not accepted the number does not claim to be what they asked for.
  const waiting = { ...ready, unused: [{ phrase: 'mavi gözlü', why: '', unconfirmed: true }] }
  expect(headlineOf('kitle', waiting, 5000, null).text).toBe('kişi bu kurallara uyuyor; kabul etmediğin bir şey var')
  expect(headlineOf('mesajlar', ready, 5000, null)).toEqual({ n: 371, text: 'kişiden kime ne gidecek' })
  // On the approval it is the frozen list's number, the one on the button.
  expect(headlineOf('onay', ready, 5000, null)).toEqual({ n: 523, text: 'mesaj listede' })
  expect(headlineOf('onay', { ...ready, list: null }, 5000, null)).toEqual({ n: 521, text: 'mesaj gidecek' })
  expect(headlineOf('gonderim', sample, 5000, null)).toEqual({ n: 419, text: '/ 521 mesaj gönderildi' })
})

test('the legend writes what the colours say, and its groups are the audience', () => {
  expect(legendOf('kitle', ready, 1)).toEqual([
    { swatch: 'plain', n: '', text: 'Her nokta bir müşteri. Üzerine gel ya da seç, kim olduğunu gör.' },
  ])
  expect(legendOf('onay', ready, 1).map((key) => [key.swatch, key.n, key.text])).toEqual([
    ['both', '190', 'kişi ikisini de alacak'],
    ['sms', '72', 'kişi yalnız SMS alacak'],
    ['email', '69', 'kişi yalnız e-posta alacak'],
    ['hollow', '40', 'kişi mesaj almayacak: izni ya da adresi yok, ya da adresini başkasıyla paylaşıyor'],
  ])
  expect(legendOf('gonderim', sample, 1).map((key) => [key.swatch, key.n, key.text])).toEqual([
    ['sms', '160', 'SMS gönderildi'],
    ['email', '259', 'e-posta gönderildi'],
    ['bad', '2', 'gönderilmedi ya da sonucu bilinmiyor'],
    ['hollow', '40', 'kişi mesaj almadı: izin, adres ya da ortak adres'],
  ])
})

test('with more customers than dots the screen says how many people a dot stands for', () => {
  expect(legendOf('istek', null, 3)[0]!.text).toBe(
    'Her nokta yaklaşık 3 müşteri. Üzerine gel ya da seç, o noktadaki kişilerden birini gör.',
  )
  expect(legendOf('onay', ready, 3)).toHaveLength(5)
  expect(legendOf('onay', ready, 3)[0]!.text).toContain('yaklaşık 3 müşteri')
})
