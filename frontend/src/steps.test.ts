import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Audience, Campaign, CampaignStatus } from './api'
import { furthest, hashOf, placeInHash, STEPS, stepsOf, stepToShow } from './steps'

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

test('a reload opens the step of the address; without one, the step the campaign is on', () => {
  expect(stepToShow(at('ready'), null)).toBe('onay')
  expect(stepToShow(at('ready'), 'kitle')).toBe('kitle')
  expect(stepToShow(at('ready'), 'istek')).toBe('istek')
  expect(stepToShow(at('done'), null)).toBe('gonderim')
  expect(stepToShow(at('done'), 'mesajlar')).toBe('mesajlar')
  expect(stepToShow(at('understanding', null), null)).toBe('kitle')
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
  expect(stepsOf(at('done'), 'istek')[4]).toMatchObject({ state: 'done', note: 'bitti', open: true })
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
