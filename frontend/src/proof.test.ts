import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Proof } from './api'
import { agreeLine, PROOF_SOURCE, proofRows, twiceLine } from './proof'

const sample = contract.proof as Proof

test('each channel has a row with the numbers of the service, and the busiest second beside the limit', () => {
  expect(proofRows(sample)).toEqual([
    { channel: 'sms', people: '262 kişi', none: '2', one: '260', more: '0', busiest: '84 (sınır 100)' },
    { channel: 'email', people: '259 kişi', none: '0', one: '259', more: '0', busiest: '85 (sınır 100)' },
  ])
  // A campaign on one channel has one row.
  const none = { people: 0, none: 0, one: 0, more: 0, busiest: 0 }
  expect(proofRows({ ...sample, email: none }).map((row) => row.channel)).toEqual(['sms'])
  expect(proofRows({ ...sample, sms: { ...sample.sms, busiest: 100 } })[0]!.busiest).toBe('100 (sınır 100)')
  expect(proofRows({ ...sample, sms: { ...sample.sms, busiest: 101 } })[0]!.busiest).toBe('101 (sınır 100, aşıldı)')
})

test('two messages for anybody are said in words, on each channel', () => {
  expect(twiceLine(sample)).toBe('Kimse aynı kanaldan iki mesaj almadı.')
  const twice = { ...sample, sms: { ...sample.sms, more: 3 }, email: { ...sample.email, more: 1200 } }
  expect(twiceLine(twice)).toBe('Dikkat: 3 kişi birden çok SMS, 1.200 kişi birden çok e-posta aldı. Bu olmamalıydı.')
})

test('two records that differ are said to differ, with both numbers', () => {
  expect(agreeLine({ ...sample, agrees: true, only_theirs: 0 })).toBe('Uygulamanın kaydı da aynısını söylüyor.')
  expect(agreeLine({ ...sample, only_ours: 2 })).toBe(
    'İki kayıt tutmuyor. Bizim “Gönderildi” dediğimiz 2 mesaj servisin defterinde yok; defterde olan 1 mesaja biz “Gönderildi” demiyoruz.',
  )
  for (const line of [PROOF_SOURCE, agreeLine(sample), twiceLine(sample)]) expect(line).not.toMatch(/provider|email|şablon|ledger/i)
})
