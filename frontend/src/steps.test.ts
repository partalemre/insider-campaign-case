import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Audience, Campaign, CampaignStatus } from './api'
import { furthest, hashOf, isLocked, placeInHash, STEPS, stepsOf, stepToShow, titleOf } from './steps'

const audience = contract.campaign.audience as Audience
const nobody: Audience = { ...audience, matching: 0, sms: 0, email: 0 }
const at = (status: CampaignStatus, known: Audience | null = audience): Pick<Campaign, 'status' | 'audience'> => ({
  status,
  audience: known,
})

test('the address names a campaign and a step, and nothing else is an address', () => {
  expect(placeInHash(hashOf(12))).toEqual({ campaign: 12, step: null })
  expect(placeInHash(hashOf(12, 'onay'))).toEqual({ campaign: 12, step: 'onay' })
  for (const step of STEPS) expect(placeInHash(hashOf(7, step))?.step).toBe(step)
  for (const hash of ['', '#', '#/kampanya/12x', '#/kampanya/12/harita', '#/kampanya/12/kitle/x'])
    expect(placeInHash(hash)).toBeNull()
})

test('a campaign opens no further than it has got', () => {
  expect(furthest(at('understanding', null))).toBe('kitle')
  expect(furthest(at('asking', null))).toBe('kitle')
  expect(furthest(at('failed', null))).toBe('kitle')
  // The audience is known, but the texts are not asked for yet.
  expect(furthest(at('chosen'))).toBe('kitle')
  expect(furthest(at('writing'))).toBe('mesajlar')
  expect(furthest(at('ready'))).toBe('onay')
  expect(furthest(at('sending'))).toBe('gonderim')
  expect(furthest(at('done'))).toBe('gonderim')
})

test('with nobody in the audience the messages cannot be opened', () => {
  expect(furthest(at('writing', nobody))).toBe('kitle')
  expect(furthest(at('ready', nobody))).toBe('kitle')
  expect(stepToShow(at('ready', nobody), 'mesajlar')).toBe('kitle')
  expect(stepsOf(at('ready', nobody), 'kitle').map((step) => step.open)).toEqual([true, true, false, false, false])
})

test('a text that is still being typed is not there to be read yet', () => {
  const written = { status: 'ready' as const, send_at: null, audience: null, texts: [{ status: 'ready' }, { status: 'ready' }] as Campaign['texts'] }
  expect(titleOf('mesajlar', written, false)).toBe('Mesajları oku')
  expect(titleOf('mesajlar', written, true)).toBe('Mesajlar yazılıyor')
})

test('a reload opens the step of the address; without one, the step the campaign is on', () => {
  expect(stepToShow(at('ready'), null)).toBe('onay')
  expect(stepToShow(at('ready'), 'kitle')).toBe('kitle')
  expect(stepToShow(at('ready'), 'istek')).toBe('istek')
  expect(stepToShow(at('done'), null)).toBe('gonderim')
  expect(stepToShow(at('done'), 'mesajlar')).toBe('mesajlar')
  expect(stepToShow(at('understanding', null), null)).toBe('kitle')
  // A campaign that waits for the marketer opens on the audience, whatever the address says.
  expect(stepToShow(at('chosen'), null)).toBe('kitle')
  expect(stepToShow(at('chosen'), 'mesajlar')).toBe('kitle')
  // A step the campaign has not reached is not shown, whatever the address says.
  expect(stepToShow(at('writing'), 'gonderim')).toBe('mesajlar')
  expect(stepToShow(at('ready'), 'gonderim')).toBe('onay')
})

test('the row of steps says what is done, where the marketer is and what can be opened', () => {
  expect(stepsOf(at('ready'), 'mesajlar').map((step) => [step.label, step.state, step.note, step.open])).toEqual([
    ['İstek', 'done', 'yazıldı', true],
    ['Kitle', 'done', '371 kişi', true],
    ['Mesajlar', 'now', 'şimdi', true],
    ['Onay', 'ahead', '', true],
    ['Gönderim', 'ahead', '', false],
  ])
  expect(stepsOf(at('sending'), 'kitle').map((step) => [step.state, step.note])).toEqual([
    ['done', 'yazıldı'],
    ['now', 'şimdi'],
    ['done', 'SMS ve e-posta'],
    ['done', 'verildi'],
    ['ahead', 'sürüyor'],
  ])
  expect(stepsOf(at('done'), 'gonderim').map((step) => step.state)).toEqual(['done', 'done', 'done', 'done', 'now'])
  // A campaign on one channel says which.
  expect(stepsOf({ ...at('ready'), texts: [{ channel: 'sms' }] }, 'onay')[2]!.note).toBe('yalnız SMS')
  expect(stepsOf(at('done'), 'istek')[4]).toMatchObject({ state: 'done', note: 'bitti', open: true })
  // A stopped sending is not called finished.
  const stopped = { stopped_at: '2026-12-31T09:00:00Z' }
  expect(stepsOf({ ...at('sending'), sending: stopped }, 'istek')[4]).toMatchObject({ note: 'durduruluyor' })
  expect(stepsOf({ ...at('done'), sending: stopped }, 'istek')[4]).toMatchObject({ state: 'done', note: 'durduruldu' })
})

test('a campaign that waits for its hour stays on the approval, and nothing of it can be changed', () => {
  expect(furthest(at('scheduled'))).toBe('onay')
  // Also when nobody fits any more: the approval can still be taken back.
  expect(furthest(at('scheduled', nobody))).toBe('onay')
  expect(stepToShow(at('scheduled'), null)).toBe('onay')
  expect(stepToShow(at('scheduled'), 'gonderim')).toBe('onay')
  expect(stepsOf(at('scheduled'), 'onay').map((step) => [step.state, step.note, step.open])).toEqual([
    ['done', 'yazıldı', true],
    ['done', '371 kişi', true],
    ['done', 'SMS ve e-posta', true],
    ['now', 'şimdi', true],
    ['ahead', '', false],
  ])
  expect(stepsOf(at('scheduled'), 'kitle')[3]).toMatchObject({ state: 'ahead', note: 'saatini bekliyor', open: true })

  const sending = contract.campaign.sending as Campaign['sending']
  expect(isLocked({ status: 'ready', sending: null })).toBe(false)
  expect(isLocked({ status: 'scheduled', sending: null })).toBe(true)
  expect(isLocked({ status: 'sending', sending })).toBe(true)

  const waiting = { ...at('scheduled'), send_at: '2027-01-01T06:00:00Z', texts: contract.campaign.texts as Campaign['texts'] }
  const now = new Date('2026-12-31T05:00:00Z')
  expect(titleOf('onay', waiting, false, now)).toBe("Gönderim 1 Ocak 09:00'da başlayacak")
  expect(titleOf('istek', waiting, false, now)).toBe('İsteğin')
  expect(titleOf('kitle', waiting, false, now)).toBe('Bu kişilere gönderilecek')
  expect(titleOf('mesajlar', waiting, false, now)).toBe('Gidecek mesajlar')
})

test('before there is a campaign only the first step exists', () => {
  expect(stepsOf(null, 'istek').map((step) => [step.state, step.open])).toEqual([
    ['now', true],
    ['ahead', false],
    ['ahead', false],
    ['ahead', false],
    ['ahead', false],
  ])
})

test('the heading of a step says what the campaign is doing there, in every state', () => {
  const texts = contract.campaign.texts as Campaign['texts']
  const writing = [texts[0]!, { ...texts[1]!, status: 'writing' as const }]
  const of = (status: CampaignStatus, known: Audience | null = audience, own = texts) => ({ ...at(status, known), send_at: null, texts: own })

  expect(titleOf('istek', of('ready'), false)).toBe('Kime, ne göndermek istiyorsun?')
  expect(titleOf('istek', of('done'), false)).toBe('İsteğin')

  expect(titleOf('kitle', of('understanding', null, []), false)).toBe('İsteğin okunuyor')
  expect(titleOf('kitle', of('ready'), true)).toBe('İsteğin okunuyor')
  expect(titleOf('kitle', of('asking', null, []), false)).toBe('Devam etmeden bir soru')
  expect(titleOf('kitle', of('chosen', audience, []), false)).toBe('Bu kişileri mi kastettin?')
  expect(titleOf('kitle', of('chosen', nobody, []), false)).toBe('Bu isteğe uyan kimse yok')
  expect(titleOf('kitle', of('writing', audience, writing), false)).toBe('Bu kişileri mi kastettin?')
  expect(titleOf('kitle', of('ready'), false)).toBe('Bu kişileri mi kastettin?')
  expect(titleOf('kitle', of('ready', nobody), false)).toBe('Bu isteğe uyan kimse yok')
  expect(titleOf('kitle', of('sending'), false)).toBe('Bu kişilere gönderildi')
  // A sending that was stopped did not reach everybody: the heading does not say it did.
  for (const status of ['sending', 'done'] as const)
    expect(titleOf('kitle', { ...of(status), sending: { stopped_at: '2026-12-31T08:00:00Z' } }, false)).toBe('Bu kişilere gönderilecekti')
  // Could not be prepared: with no plan at all, and with an audience but no texts.
  expect(titleOf('kitle', of('failed', null, []), false)).toBe('Hazırlanamadı')
  expect(titleOf('kitle', of('failed', audience, writing), false)).toBe('Hazırlanamadı')

  expect(titleOf('mesajlar', of('writing', audience, []), false)).toBe('Mesajlar yazılıyor')
  expect(titleOf('mesajlar', of('writing', audience, writing), false)).toBe('Mesajlar yazılıyor')
  expect(titleOf('mesajlar', of('ready'), false)).toBe('Mesajları oku')
  expect(titleOf('mesajlar', of('done'), false)).toBe('Giden mesajlar')

  expect(titleOf('onay', of('ready'), false)).toBe('Son kontrol sende')
  expect(titleOf('onay', of('ready', { ...audience, sms: 0, email: 0 }), false)).toBe('Onaylanamıyor')
  expect(titleOf('onay', of('sending'), false)).toBe('Onay verildi')

  expect(titleOf('gonderim', of('sending'), false)).toBe('Mesajlar gidiyor')
  expect(titleOf('gonderim', of('done'), false)).toBe('Gönderim bitti')
})
