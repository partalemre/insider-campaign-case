import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Campaign, Counts, Part, Rule } from './api'
import {
  acceptLabel,
  blockedLine,
  count,
  emptiedBy,
  funnelOf,
  kindOf,
  putOutBy,
  ruleAt,
  laneNote,
  lights,
  nobodyReason,
  sharedNote,
  stopsIn,
  stopsNote,
  correctedLine,
  unreachableReason,
  rowsOf,
  SENDING_STATES,
  sendingStateLabel,
  sentShare,
  statusLabel,
  summaryLine,
  timeOf,
  saidAbout,
  unusedTitle,
  waitsForYou,
  writerLine,
  type Plan,
} from './campaign'

// The plan of the contract's example: "Son 30 günde" is tied to rules 1 and 2.
const sample = contract.campaign as Campaign
const plan: Plan = sample

const part = (text: string, rules: number[] = [], question = 0, unused = 0): Part => ({ text, rules, question, unused })
const rule = (scope: Rule['scope'], reading = '', about: Rule['about'] = '', some: Partial<Rule> = {}): Rule => ({
  scope,
  reading,
  about,
  span: '',
  assumed: '',
  alternatives: [],
  answer: '',
  unconfirmed: false,
  ...some,
})
const question = (text: string, phrase = ''): Campaign['questions'][number] => ({ kind: 'missing', phrase, text, answers: [] })
// The contract's second example: an assumption, a proposal, a question, unused words.
const proposal = contract.proposal as Campaign
const asked: Plan = {
  parts: [part('Eski müşterilerimize', [], 1), part(' '), part('yeni sezonu haber ver.', [1])],
  rules: [rule('message', 'Mesajın konusu', '')],
  questions: [question('“Eski müşteri” kim?', 'Eski müşterilerimize')],
}

test('numbers are written the Turkish way', () => {
  expect(count(4212)).toBe('4.212')
  expect(count(371)).toBe('371')
  expect(count(0)).toBe('0')
  expect(count(1234567)).toBe('1.234.567')
})

test('a campaign of today shows its hour, an older one its day too', () => {
  const now = new Date(2026, 11, 30, 15, 0)
  expect(timeOf(new Date(2026, 11, 30, 7, 58).toISOString(), now)).toBe('07:58')
  expect(timeOf(new Date(2026, 11, 28, 21, 5).toISOString(), now)).toBe('28 Ara 21:05')
})

test('the list says how many messages went out, or where the campaign waits', () => {
  expect(summaryLine({ status: 'done', sent: 2086 })).toBe('2.086 mesaj gönderildi')
  expect(summaryLine({ status: 'sending', sent: 419 })).toBe('gönderiliyor, 419 mesaj gönderildi')
  expect(summaryLine({ status: 'ready', sent: 0 })).toBe('onayını bekliyor')
  expect(summaryLine({ status: 'asking', sent: 0 })).toBe('bir soru var')
  expect(summaryLine({ status: 'chosen', sent: 0 })).toBe('kitle hazır, seni bekliyor')
  expect(summaryLine({ status: 'failed', sent: 0 })).toBe('hazırlanamadı')
})

test('every status has a label of its own', () => {
  expect(statusLabel.ready).toBe('Onayını bekliyor')
  expect(statusLabel.sending).toBe('Gönderiliyor')
  expect(new Set(Object.values(statusLabel)).size).toBe(Object.keys(statusLabel).length)
})

test('the sending states have the fixed names in the fixed order, and no "delivered"', () => {
  expect(SENDING_STATES.map((state) => sendingStateLabel[state])).toEqual([
    'Gönderildi',
    'Sırada',
    'Yeniden denenecek',
    'Sonucu bilinmiyor',
    'Gönderilemedi',
    'İzni geri çekildi, gönderilmedi',
    'Bu arada satın aldı, gönderilmedi',
    'Durduruldu, gönderilmedi',
    'Toplam',
  ])
})

test('the bar names Claude only when Claude writes', () => {
  expect(writerLine('claude-fable-5')).toBe('Metinleri Claude yazıyor (claude-fable-5).')
  expect(writerLine('mock-llm')).toBe('Claude bağlı değil. Metinler hazır kalıplardan yazılıyor.')
})

test('the underline says what kind of phrase it is', () => {
  const rules: Rule[] = [
    rule('audience', '', 'city'),
    rule('message', '', ''),
  ]
  expect(kindOf(part('a', [1]), rules)).toBe('who')
  expect(kindOf(part('a', [2]), rules)).toBe('what')
  expect(kindOf(part('a', [2, 1]), rules)).toBe('who')
  expect(kindOf(part('a', [], 1), rules)).toBe('ask')
  expect(kindOf(part('a', [], 0, 1), rules)).toBe('unused')
  // The model put the words into the topic, and code found that they chose nobody.
  expect(kindOf(part('a', [2], 0, 1), rules)).toBe('unused')
  expect(kindOf(part('a', [1], 0, 1), rules)).toBe('who')
  expect(kindOf(part('a'), rules)).toBeNull()
})

test('a row shows every part of the brief tied to its rule, and only rules that decide who', () => {
  expect(rowsOf(plan).map((row) => [row.place, row.kind, row.words, row.reading])).toEqual([
    [{ rule: 1 }, 'who', 'Son 30 günde … sepetine ürün ekleyip', 'Son 30 günde sepetine en az bir ürün ekledi'],
    [{ rule: 2 }, 'who', 'Son 30 günde … alışveriş yapmayan', 'Son 30 günde hiç sipariş vermedi'],
    [{ rule: 3 }, 'who', "İstanbul'daki kullanıcılara", 'Şehri İstanbul'],
  ])
})

test('a phrase that shares words with another is whole again in its row', () => {
  const shared: Plan = {
    parts: [part('özel bir ', [1]), part('indirim', [1, 2]), part(' bir şey', [2]), part(' '), part('yapalım', [2])],
    rules: [
      rule('audience', 'bir', 'cart'),
      rule('audience', 'iki', 'order'),
    ],
    questions: [],
  }
  expect(rowsOf(shared).map((row) => row.words)).toEqual(['özel bir indirim', 'indirim bir şey … yapalım'])
})

test('a question has no row: its box stands under the rows, and lights up with its words', () => {
  expect(rowsOf(asked)).toEqual([])
  expect(lights(asked.parts, { part: 0 }, { question: 1 })).toBe(true)
  expect(lights(asked.parts, { question: 1 }, { part: 0 })).toBe(true)
  expect(lights(asked.parts, { question: 1 }, { part: 2 })).toBe(false)
})

test('the funnel has the number left after each rule and a bar as wide as its share', () => {
  expect(funnelOf(sample).map((row) => [row.reading, row.left, Math.round(row.share), row.emptied])).toEqual([
    ['Son 30 günde sepetine en az bir ürün ekledi', 1927, 39, false],
    ['Son 30 günde hiç sipariş vermedi', 1333, 27, false],
    ['Şehri İstanbul', 371, 7, false],
  ])
  // A question narrows nothing, and before the audience is known no row has a number.
  expect(funnelOf({ ...sample, audience: null }).every((row) => row.left === null)).toBe(true)
})

test('the rule after which nobody is left is named, and only the first such rule', () => {
  const steps = [
    { rule: 1, left: 40 },
    { rule: 2, left: 0 },
    { rule: 3, left: 0 },
  ]
  expect(emptiedBy({ steps })).toBe(2)
  expect(emptiedBy(sample.audience!)).toBe(0)
  expect(emptiedBy({ steps: [] })).toBe(0)
  const empty = funnelOf({ ...sample, audience: { ...sample.audience!, steps, matching: 0 } })
  expect(empty.map((row) => row.emptied)).toEqual([false, true, false])
})

test('a part lights itself and every row it is tied to, and nothing else', () => {
  const at = { part: 0 } // "Son 30 günde", rules 1 and 2
  expect(lights(plan.parts, at, { part: 0 })).toBe(true)
  expect(lights(plan.parts, at, { rule: 1 })).toBe(true)
  expect(lights(plan.parts, at, { rule: 2 })).toBe(true)
  expect(lights(plan.parts, at, { rule: 3 })).toBe(false)
  expect(lights(plan.parts, at, { part: 2 })).toBe(false)
})

test('a row lights itself and every part tied to it', () => {
  const lit = plan.parts.flatMap((_part, i) => (lights(plan.parts, { rule: 1 }, { part: i }) ? [i] : []))
  expect(lit).toEqual([0, 2])
  expect(lights(plan.parts, { rule: 1 }, { rule: 1 })).toBe(true)
  expect(lights(plan.parts, { rule: 1 }, { rule: 2 })).toBe(false)
})

test('an asked part and the row of its question light each other', () => {
  expect(lights(asked.parts, { part: 0 }, { question: 1 })).toBe(true)
  expect(lights(asked.parts, { question: 1 }, { part: 0 })).toBe(true)
  expect(lights(asked.parts, { question: 1 }, { part: 2 })).toBe(false)
  // Rule 1 and question 1 share a number and nothing else.
  expect(lights(asked.parts, { question: 1 }, { rule: 1 })).toBe(false)
  expect(lights(asked.parts, { rule: 1 }, { question: 1 })).toBe(false)
})

test('nothing is lit when the pointer is nowhere', () => {
  expect(lights(plan.parts, null, { part: 0 })).toBe(false)
})

const counts = (some: Partial<Counts>): Counts => ({
  queued: 0,
  retrying: 0,
  unknown: 0,
  sent: 0,
  failed: 0,
  consent_withdrawn: 0,
  purchased: 0,
  stopped: 0,
  total: 0,
  ...some,
})

test("a channel's line names every state that is not empty, so the numbers add up to the total", () => {
  expect(laneNote(sample.sending!.sms)).toBe('Sırada: 100 · Sonucu bilinmiyor: 1 · Gönderilemedi: 1')
  expect(laneNote(sample.sending!.email)).toBe('Hepsi gönderildi.')
  expect(laneNote(counts({ queued: 3, retrying: 2, consent_withdrawn: 1, total: 6 }))).toBe(
    'Sırada: 3 · Yeniden denenecek: 2 · İzni geri çekildi, gönderilmedi: 1',
  )
  expect(laneNote(counts({}))).toBe('Bu kanaldan mesaj gitmiyor.')
  // After a stop whatever is still open is being asked about, in one number.
  expect(laneNote(counts({ sent: 4, queued: 3, retrying: 2, stopped: 7, total: 16 }), true)).toBe('Kontrol ediliyor: 5 · Durduruldu, gönderilmedi: 7')
  expect(laneNote(counts({ sent: 4, stopped: 7, total: 11 }), true)).toBe('Durduruldu, gönderilmedi: 7')
})

test('a campaign that would reach nobody says why it cannot be approved', () => {
  expect(nobodyReason({ matching: 426, sms: 299, email: 278 })).toBe('')
  expect(nobodyReason({ matching: 3, sms: 0, email: 1 })).toBe('')
  expect(nobodyReason({ matching: 0, sms: 0, email: 0 })).toBe(
    'Kurallara uyan kimse yok. Gönderilecek mesaj olmadığı için bu kampanya onaylanamaz.',
  )
  expect(nobodyReason({ matching: 1200, sms: 0, email: 0 })).toBe(
    'Kurallara uyan 1.200 kişiden hiçbirinin SMS ya da e-posta izni yok. Gönderilecek mesaj olmadığı için bu kampanya onaylanamaz.',
  )
})

test('the bar is full only when everything was sent', () => {
  expect(sentShare(counts({ sent: 160, total: 262 }))).toBe(61)
  expect(sentShare(counts({ sent: 999, total: 1000 }))).toBe(99)
  expect(sentShare(counts({ sent: 259, total: 259 }))).toBe(100)
  expect(sentShare(counts({}))).toBe(0)
})

test('a channel that is closed to a person says why, with the name when there is one', () => {
  expect(blockedLine('Mert', 'sms', '')).toBe('')
  expect(blockedLine('Mert', 'sms', 'refused')).toBe('Mert SMS almayacak: izin vermemiş.')
  expect(blockedLine('Zeynep', 'email', 'no_consent')).toBe('Zeynep e-posta almayacak: izin kaydı yok.')
  expect(blockedLine('Ali', 'sms', 'no_address')).toBe('Ali SMS almayacak: telefon numarası kayıtlı değil.')
  expect(blockedLine('', 'email', 'no_address')).toBe('Bu kişi e-posta almayacak: e-posta adresi kayıtlı değil.')
  // One address gets one message, and none when somebody at it said no.
  expect(blockedLine('Ece', 'sms', 'shared_refused')).toBe('Ece SMS almayacak: aynı numarayı kullanan biri istemiyor.')
  expect(blockedLine('Ece', 'email', 'shared')).toBe(
    'Ece e-posta almayacak: aynı adresi kullanan başka bir müşteriye gidiyor, bir adrese tek mesaj gider.',
  )
  expect(blockedLine('Ece', 'email', 'off')).toBe('Ece e-posta almayacak: bu kampanya bu kanaldan gitmiyor.')
})

// --- What was proposed, and what the pointer is on ---

test('a row carries what was chosen for the marketer, and a promise has a row too', () => {
  expect(rowsOf(proposal).map((row) => [row.kind, row.words, row.assumed, row.alternatives, row.unconfirmed])).toEqual([
    // No word of the brief gave the period: the row shows the answer it came from.
    ['who', 'Sepetinde ürün bekleyenlere', '', [], false],
    ['who', 'Sepetinde ürün bekleyenlere', 'Sepeti bekleyen, almamış demektir; alanları çıkardım.', ['Alanlar da kalsın'], false],
    ['what', '', 'İstekte yazmıyordu, bunu ben ekledim.', [], true],
  ])
  const fromAnAnswer: Plan = { parts: [part('Hafta sonu indirimi')], rules: [rule('audience', 'Bütün müşteriler', 'everyone', { answer: 'Herkese' })], questions: [] }
  expect(rowsOf(fromAnAnswer)[0]!.words).toBe('Herkese')
  // A promise narrows nobody: its row has no number.
  expect(funnelOf({ ...proposal, audience: { ...sample.audience!, steps: sample.audience!.steps.slice(0, 2) } }).map((row) => row.left)).toEqual([
    1927,
    1333,
    null,
  ])
})

test('a proposal that is not accepted stands in the way, and is said so', () => {
  expect(waitsForYou(sample.rules, [])).toBe('')
  expect(waitsForYou(proposal.rules, [])).toBe('İstekte yazmayan bir öneri var: kabul et ya da değiştir.')
  expect(waitsForYou([...proposal.rules, rule('audience', 'Bütün müşteriler', 'everyone', { unconfirmed: true })], [])).toBe(
    'İstekte yazmayan 2 öneri var: kabul et ya da değiştir.',
  )
  expect([acceptLabel(rule('audience')), acceptLabel(rule('offer'))]).toEqual(['Herkese gönder', 'Bu sözü ver'])
})

test('words that nothing used stand in the way until the marketer goes on without them', () => {
  const lost = { phrase: 'sadece 1 ürün almış', why: 'Neden.', unconfirmed: true }
  const known = { phrase: 'Yarın', why: 'Neden.', unconfirmed: false }
  expect(waitsForYou(sample.rules, [known])).toBe('')
  expect(waitsForYou(sample.rules, [known, lost])).toBe('Kullanmadığım bir söz var: böyle devam et ya da isteği düzelt.')
  expect(waitsForYou(sample.rules, [lost, lost])).toBe('Kullanmadığım 2 söz var: böyle devam et ya da isteği düzelt.')
  // A proposal comes first: it is the longer way to a wrong message.
  expect(waitsForYou(proposal.rules, [lost])).toContain('öneri var')
  expect([lost, known, { ...known, phrase: '' }].map(unusedTitle)).toEqual(['Bunu kullanmadım: “sadece 1 ürün almış”', 'Kullanılmadı: “Yarın”', 'Kullanılmadı'])
  const answer = { kind: 'accept' as const, about: 'unused', question: 'Yarın', options: [], answer: 'Bu söz olmadan devam et' }
  expect([answer, { ...answer, about: '' }, { ...answer, kind: 'choice' as const }, { ...answer, kind: 'question' as const }].map(saidAbout)).toEqual([
    '“Yarın”:', 'Kabul ettin:', 'Senin seçimin:', 'Yarın',
  ])
})

test('the pane says how many people the phrase under the pointer put out', () => {
  // "Son 30 günde" belongs to two rules: the first one that decides who counts.
  expect([ruleAt(sample, { part: 0 }), ruleAt(sample, { part: 4 }), ruleAt(sample, { rule: 3 })]).toEqual([1, 2, 3])
  // Plain words, words that shape the message, a question and nothing: no rule.
  expect([ruleAt(sample, { part: 1 }), ruleAt(sample, { part: 8 }), ruleAt(sample, { question: 1 }), ruleAt(sample, null)]).toEqual([0, 0, 0, 0])
  const audience = sample.audience!
  expect([1, 2, 3].map((n) => putOutBy(audience, n))).toEqual([5000 - 1927, 1927 - 1333, 1333 - 371])
  expect([putOutBy(audience, 4), putOutBy(audience, 0), putOutBy(null, 1)]).toEqual([null, null, null])
})

test('an audience none of whom can be sent a message is said so, with the reason', () => {
  expect(unreachableReason(null)).toBe('')
  expect(unreachableReason({ matching: 0, sms: 0, email: 0 })).toBe('')
  expect(unreachableReason({ matching: 426, sms: 0, email: 3 })).toBe('')
  expect(unreachableReason({ matching: 1200, sms: 0, email: 0 })).toBe(
    'Kurallara uyan 1.200 kişi var, ama hiçbirine mesaj gidemiyor: izinleri ya da adresleri yok, ya da adreslerini kullanan biri istemiyor. Yazılacak mesaj olmadığı için devam edilemez.',
  )
})

test('who gets no message of their own because they share an address is counted in a sentence', () => {
  expect(sharedNote({ shared: { sms: 0, email: 0 } })).toBe('')
  expect(sharedNote({ shared: { sms: 4, email: 0 } })).toBe(
    '4 kişiye SMS ayrıca gitmeyecek: numarasını ya da adresini başka bir müşteriyle paylaşıyor. Bir adrese tek mesaj gider; adresi kullananlardan biri istemiyorsa hiç gitmez.',
  )
  expect(sharedNote({ shared: { sms: 1200, email: 2 } })).toMatch(/^1\.200 kişiye SMS, 2 kişiye e-posta ayrıca gitmeyecek/)
})

test('what the check found stands in the way only while the server says it stops', () => {
  const finding = (stops: boolean, hard = false) => ({ code: 'time', phrase: 'son gün', text: '', hard, accepted: !stops, stops })
  expect(stopsNote([{ findings: [] }, { findings: [finding(false)] }])).toBe('')
  expect(stopsNote([{ findings: [finding(true), finding(false)] }, { findings: [finding(true)] }])).toBe(
    '2 bulgu bekliyor: kabul et ya da düzelt.',
  )
  expect(stopsNote([{ findings: [finding(true), finding(true, true)] }])).toBe('1 bulgu düzeltilmeli; böyle gönderilemez.')
  // The button of the step leads to the first text that has one.
  expect(stopsIn([{ channel: 'sms', findings: [finding(false)] }, { channel: 'email', findings: [finding(true)] }])).toBe('email')
  expect(stopsIn([{ channel: 'sms', findings: [] }])).toBeNull()
  // What the check changed before the marketer saw the text.
  expect(correctedLine({ corrected: [] })).toBe('')
  expect(correctedLine({ corrected: ['SMS, ad ve ret satırıyla 221 karakter; sınır 160.'] })).toBe(
    'İlk yazılan metin kontrolde düzeltildi. SMS, ad ve ret satırıyla 221 karakter; sınır 160.',
  )
})
