import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Campaign, Second } from './api'
import { halvesLine, NO_WINNER, secondKey, shareLine, textsOf } from './second'

const campaign = contract.campaign as unknown as Campaign

test('the halves are said in people, and no text is called the better one', () => {
  expect(shareLine({ sms: 1482, email: 139 })).toBe('1.482 SMS, 139 e-posta')
  expect(shareLine({ sms: 0, email: 3 })).toBe('3 e-posta')
  expect(shareLine({ sms: 0, email: 0 })).toBe('kimseye gitmiyor')
  const second = { first: { sms: 148, email: 2 }, other: { sms: 147, email: 1 } } as Second
  expect(halvesLine(second, 'sms', false)).toBe('148 kişiye A, 147 kişiye B gidecek.')
  expect(halvesLine(second, 'email', true)).toBe('2 kişiye A, 1 kişiye B yazıldı.')
  expect(NO_WINNER).toContain('ölçmüyoruz')
})

test('the first texts stand before the second ones, and another second text was not read yet', () => {
  expect(textsOf(campaign).map((one) => one.key)).toEqual(['sms', 'email', 'sms-b'])
  expect(textsOf({ ...campaign, second: null })).toEqual(campaign.texts)
  const other = { ...campaign, second: { ...campaign.second!, texts: [{ ...campaign.second!.texts[0]!, body: 'Başka' }] } }
  expect(secondKey(other)).not.toBe(secondKey(campaign))
})
