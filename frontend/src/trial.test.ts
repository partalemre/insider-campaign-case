import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Campaign, MessageState, Verdict } from './api'
import { mayTry, TRIAL_HINT, TRIAL_NOTE, trialLines, UNREAD } from './trial'

const sample = contract.campaign as Campaign // its second rule: no order in 30 days
const ready: Campaign = { ...sample, status: 'ready', sending: null }
const sending: Campaign = { ...sample, status: 'sending', sending: { ...sample.sending!, stopped_at: null } }
const stopping: Campaign = { ...sending, sending: { ...sending.sending!, stopped_at: '2026-12-31T09:00:00Z' } }
const verdict = (sms: MessageState, email: MessageState, failed: number[] = []): Verdict => ({
  id: 1, failed, values: [1, 0, 0], sms, email, why_sms: '', why_email: '',
})
const UNFIT = 'Artık “Son 30 günde hiç sipariş vermedi” kuralına uymuyor.'

test('the trials begin at the approval', () => {
  expect((['istek', 'kitle', 'mesajlar', 'onay', 'gonderim'] as const).filter(mayTry)).toEqual(['onay', 'gonderim'])
})

test('before the approval both trials say that the person gets nothing', () => {
  const gone = 'Onayladığında bu kişiye mesaj gitmez; listedeyse düşer ve nedeni yazılır.'
  expect(trialLines('withdrawn', ready, verdict('', ''))).toEqual([gone])
  expect(trialLines('bought', ready, verdict('', '', [2]))).toEqual([UNFIT, gone])
})

test('a withdrawn consent: what waits will not go, what went is said to have gone', () => {
  expect(trialLines('withdrawn', sending, verdict('queued', 'sent'))).toEqual([
    'SMS: Henüz gitmedi; sırası gelince gönderilmeyecek.',
    'E-posta: Bu mesaj gitmişti; sonrakiler gitmez.',
  ])
  // It may have arrived: no promise.
  expect(trialLines('withdrawn', sending, verdict('retrying', ''))).toEqual([
    'SMS: Denendi; gönderim servisi almadıysa gönderilmeyecek.',
    'E-posta: Bu kampanyada ona yazılmadı.',
  ])
  // Once the worker held it back, the fixed name of the state.
  expect(trialLines('withdrawn', sending, verdict('consent_withdrawn', 'stopped'))).toEqual([
    'SMS: İzni geri çekildi, gönderilmedi.',
    'E-posta: Durduruldu, gönderilmedi.',
  ])
  expect(trialLines('withdrawn', stopping, verdict('retrying', 'queued'))).toEqual(['SMS: Kontrol ediliyor.', 'E-posta: Kontrol ediliyor.'])
})

test('a purchase names the rule it broke, and promises nothing the view does not say', () => {
  const lines = trialLines('bought', sending, verdict('queued', 'sent', [2]))
  expect(lines).toEqual([
    UNFIT,
    'Kampanya satın almayanları arıyorsa sırası gelen mesaj gitmez.',
    'SMS: Henüz gitmedi; sırası gelince yeniden bakılacak.',
    'E-posta: Bu mesaj gitmişti; satın almayanlara yazılan sonrakiler gitmez.',
  ])
  expect(trialLines('bought', sending, verdict('purchased', 'purchased', [2]))).toEqual([
    UNFIT,
    'SMS: Bu arada satın aldı, gönderilmedi.',
    'E-posta: Bu arada satın aldı, gönderilmedi.',
  ])
})

test('a purchase that breaks no rule of orders holds nothing back', () => {
  const kept = 'Bu alışveriş kampanyanın sipariş kuralını bozmadı; mesajını etkilemez.'
  expect(trialLines('bought', sending, verdict('queued', 'queued'))).toEqual([kept])
  // Another rule they no longer fit is not asked again before a message.
  expect(trialLines('bought', sending, verdict('queued', 'queued', [3]))).toEqual([kept])
  const anybody = { ...sending, rules: sending.rules.filter((rule) => rule.about !== 'order') }
  expect(trialLines('bought', anybody, verdict('queued', 'queued'))).toEqual([
    'Bu kampanya satın almayanları aramıyor; alışveriş mesajını etkilemez.',
  ])
})

test('the sentences are in the language of the marketer', () => {
  for (const line of [TRIAL_HINT, TRIAL_NOTE, UNREAD]) expect(line).not.toMatch(/provider|email|şablon|ledger/i)
})
