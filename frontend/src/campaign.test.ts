import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Counts, Part, Progress, Rule } from './api'
import {
  ASKED,
  campaignInHash,
  count,
  dayOf,
  hashOf,
  kindOf,
  lights,
  markOf,
  matchingTail,
  nobodyReason,
  rowsOf,
  SENDING_STATES,
  sendingStateLabel,
  sendingWarning,
  sentShare,
  statusLabel,
  stepsOf,
  whatLine,
  whoLine,
  withSampleName,
  writerLine,
  writingLead,
  type Plan,
} from './campaign'

// The plan of the contract's example: "Son 30 günde" is tied to rules 1 and 2.
const plan = contract.campaign as Plan

const part = (text: string, rules: number[] = [], question = 0): Part => ({ text, rules, question })
const asked: Plan = {
  parts: [part('Eski müşterilerimize', [], 1), part(' '), part('yeni sezonu haber ver.', [1])],
  rules: [{ scope: 'message', reading: 'Mesajın konusu' }],
  questions: ['“Eski müşteri” kim?'],
}

test('numbers are written the Turkish way', () => {
  expect(count(4212)).toBe('4.212')
  expect(count(371)).toBe('371')
  expect(count(0)).toBe('0')
  expect(count(1234567)).toBe('1.234.567')
})

test('a date is a day and a Turkish month', () => {
  expect(dayOf('2026-12-28T12:00:00Z')).toBe('28 Aralık')
})

test('every status has a label of its own', () => {
  expect(statusLabel.ready).toBe('Onayını bekliyor')
  expect(statusLabel.sending).toBe('Gönderiliyor')
  expect(new Set(Object.values(statusLabel)).size).toBe(Object.keys(statusLabel).length)
})

test('the sending table has the fixed names in the fixed order, and no "delivered"', () => {
  expect(SENDING_STATES.map((state) => sendingStateLabel[state])).toEqual([
    'Gönderildi',
    'Sırada',
    'Yeniden denenecek',
    'Sonucu bilinmiyor',
    'Gönderilemedi',
    'İzni geri çekildi, gönderilmedi',
    'Toplam',
  ])
})

test('the bar names Claude only when Claude writes', () => {
  expect(writerLine('claude-fable-5')).toBe('Metinleri Claude yazıyor (claude-fable-5).')
  expect(writerLine('mock-llm')).toBe('Claude bağlı değil. Metinler hazır kalıplardan yazılıyor.')
})

test('a campaign has an address, and only such an address names a campaign', () => {
  expect(campaignInHash(hashOf(12))).toBe(12)
  expect(campaignInHash('')).toBeNull()
  expect(campaignInHash('#')).toBeNull()
  expect(campaignInHash('#/kampanya/12x')).toBeNull()
})

test('the underline says what kind of phrase it is', () => {
  const rules: Rule[] = [
    { scope: 'audience', reading: '' },
    { scope: 'message', reading: '' },
  ]
  expect(kindOf(part('a', [1]), rules)).toBe('who')
  expect(kindOf(part('a', [2]), rules)).toBe('what')
  expect(kindOf(part('a', [2, 1]), rules)).toBe('who')
  expect(kindOf(part('a', [], 1), rules)).toBe('ask')
  expect(kindOf(part('a'), rules)).toBeNull()
})

test('a phrase carries the numbers of its rules, or a question mark', () => {
  expect(markOf(part('a', [1, 2]))).toBe('1, 2')
  expect(markOf(part('a', [4]))).toBe('4')
  expect(markOf(part('a', [], 1))).toBe('?')
})

test('a row shows every part of the brief tied to its rule', () => {
  expect(rowsOf(plan, 'audience').map((row) => [row.num, row.kind, row.words, row.reading])).toEqual([
    ['1', 'who', 'Son 30 günde … sepetine ürün ekleyip', 'Son 30 günde sepetine en az bir ürün ekledi'],
    ['2', 'who', 'Son 30 günde … alışveriş yapmayan', 'Son 30 günde hiç sipariş vermedi'],
    ['3', 'who', "İstanbul'daki kullanıcılara", 'Şehri İstanbul'],
  ])
  expect(rowsOf(plan, 'message').map((row) => [row.num, row.kind, row.words])).toEqual([
    ['4', 'what', '%30 indirim hatırlatması'],
    ['5', 'what', 'Samimi ama kısa olsun.'],
  ])
})

test('a phrase that shares words with another is whole again in its row', () => {
  const shared: Plan = {
    parts: [part('özel bir ', [1]), part('indirim', [1, 2]), part(' bir şey', [2]), part(' '), part('yapalım', [2])],
    rules: [
      { scope: 'message', reading: 'konu' },
      { scope: 'message', reading: 'ton' },
    ],
    questions: [],
  }
  expect(rowsOf(shared, 'message').map((row) => row.words)).toEqual(['özel bir indirim', 'indirim bir şey … yapalım'])
})

test('an asked phrase has a row under "who" that claims no rule', () => {
  expect(rowsOf(asked, 'audience')).toEqual([
    { place: { question: 1 }, num: '?', kind: 'ask', words: 'Eski müşterilerimize', reading: ASKED },
  ])
  expect(rowsOf(asked, 'message').map((row) => row.num)).toEqual(['1'])
})

test('a question about no phrase of the brief has no row', () => {
  const noWho: Plan = { ...asked, parts: [part('Yeni sezonu haber ver.', [1])], questions: ['Kime gitsin?'] }
  expect(rowsOf(noWho, 'audience')).toEqual([])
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

test('the sentence about the matching people fits one rule and several', () => {
  expect(matchingTail(3)).toBe('bu 3 kurala birden uyuyor.')
  expect(matchingTail(1)).toBe('bu kurala uyuyor.')
})

test('the lines under the headings follow the state and never point at a missing control', () => {
  const rules = plan.rules
  expect(whoLine({ status: 'understanding', rules: [], sending: null })).toBe('İstek okununca kurallar burada görünecek.')
  expect(whoLine({ status: 'ready', rules, sending: null })).toBe(
    'İsteğindeki her sözün yanında, o sözden çıkan kural duruyor.',
  )
  expect(whoLine({ status: 'sending', rules, sending: contract.campaign.sending })).toBe('Gönderim bu kurallarla başladı.')
  expect(whoLine({ status: 'failed', rules: [], sending: null })).toBe('')
  expect(whoLine({ status: 'asking', rules, sending: null })).toBe('Bir soru açıkken kitle belli olmaz.')
  expect(whatLine({ status: 'asking', rules })).toBe('Mesajlar, kime gideceği belli olmadan yazılmaz.')
  expect(whatLine({ status: 'ready', rules })).toBe('Mesajları isteğindeki şu sözler biçimlendirir.')
  expect(whatLine({ status: 'ready', rules: [] })).toBe('')
})

test('the sample name stands in for every place of the name', () => {
  expect(withSampleName('Merhaba {{first_name}}, {{first_name}}!')).toBe('Merhaba Ece, Ece!')
  expect(withSampleName('Merhaba {{first_na')).toBe('Merhaba {{first_na')
})

test('while writing, the dark block says which text is being written', () => {
  expect(writingLead([])).toBe('SMS yazılıyor.')
  expect(writingLead([{ channel: 'sms', status: 'writing' }])).toBe('SMS yazılıyor.')
  expect(writingLead([{ channel: 'sms', status: 'ready' }])).toBe('SMS hazır, e-posta yazılıyor.')
  expect(
    writingLead([
      { channel: 'sms', status: 'ready' },
      { channel: 'email', status: 'writing' },
    ]),
  ).toBe('SMS hazır, e-posta yazılıyor.')
  expect(
    writingLead([
      { channel: 'sms', status: 'ready' },
      { channel: 'email', status: 'ready' },
    ]),
  ).toBe('SMS ve e-posta hazır.')
})

const counts = (some: Partial<Counts>): Counts => ({
  queued: 0,
  retrying: 0,
  unknown: 0,
  sent: 0,
  failed: 0,
  consent_withdrawn: 0,
  total: 0,
  ...some,
})

test('the warning names only what failed or is unknown, and is empty otherwise', () => {
  const quiet: Progress = { sms: counts({ sent: 5, retrying: 2, total: 7 }), email: counts({}) }
  expect(sendingWarning(quiet)).toBe('')
  expect(sendingWarning({ sms: counts({ failed: 3, unknown: 2 }), email: counts({}) })).toBe(
    "3 SMS gönderilemedi, 2 SMS'in sonucu bilinmiyor.",
  )
  expect(sendingWarning({ sms: counts({}), email: counts({ failed: 1200, unknown: 1 }) })).toBe(
    '1.200 e-posta gönderilemedi, 1 e-postanın sonucu bilinmiyor.',
  )
  expect(sendingWarning(contract.campaign.sending)).toBe("1 SMS gönderilemedi, 1 SMS'in sonucu bilinmiyor.")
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

test('the four steps say where the campaign is', () => {
  const audience = { ...contract.campaign.audience, matching: 4212 }
  expect(stepsOf({ status: 'ready', audience })).toEqual([
    { name: 'Kime gidecek', state: '4.212 kişi kurala uyuyor', current: false },
    { name: 'Ne gidecek', state: 'SMS ve e-posta hazır', current: false },
    { name: 'Onay', state: 'seni bekliyor', current: true },
    { name: 'Gönderim', state: 'onaydan sonra', current: false },
  ])
  const waiting = stepsOf({ status: 'asking', audience: null })
  expect(waiting.map((step) => step.state)).toEqual([
    'bir soru var',
    'kitleden sonra',
    'mesajlardan sonra',
    'onaydan sonra',
  ])
  expect(waiting.map((step) => step.current)).toEqual([true, false, false, false])
  expect(stepsOf({ status: 'failed', audience: null }).some((step) => step.current)).toBe(false)
})
