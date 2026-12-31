import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import type { Campaign } from './api'
import { setWritingSecond, writingSecond, halvesLine, markRead, NO_WINNER, shareLine, textsOf, unread } from './second'

const campaign = contract.campaign as unknown as Campaign

test('the halves are said in people, and no text is called the better one', () => {
  expect(shareLine({ sms: 1482, email: 139 })).toBe('1.482 SMS, 139 e-posta')
  expect(shareLine({ sms: 0, email: 3 })).toBe('3 e-posta')
  expect(shareLine({ sms: 0, email: 0 })).toBe('kimseye gitmiyor')
  const second = { ...campaign.second!, first: { sms: 148, email: 2 }, other: { sms: 147, email: 1 } }
  const waits = { second, sending: null, list: { ...campaign.list!, repeat: { sms: 148, email: 0 } } }
  // Half of the list had this SMS before: the marketer may still leave them out.
  expect(halvesLine(waits, 'sms')).toBe('Listenin 148 kişisi A, 147 kişisi B alacak. Daha önce alanlara göndermezsen azalır.')
  expect(halvesLine(waits, 'email')).toBe('Listenin 2 kişisi A, 1 kişisi B alacak.')
  expect(halvesLine({ ...waits, sending: campaign.sending }, 'sms')).toBe('148 kişiye A, 147 kişiye B yazıldı.')
  expect(NO_WINNER).toContain('ölçmüyoruz')
})

test('the first texts stand before the second ones, and another second text was not read yet', () => {
  expect(textsOf(campaign).map((one) => one.key)).toEqual(['sms', 'email', 'sms-b'])
  expect(textsOf({ ...campaign, second: null })).toEqual(campaign.texts)
  const other = { ...campaign, second: { ...campaign.second!, texts: [{ ...campaign.second!.texts[0]!, body: 'Başka' }] } }
  expect(unread({ ...campaign, second: null })).toBe(false)
  expect(unread(campaign)).toBe(true)
  markRead(campaign)
  expect(unread(campaign)).toBe(false)
  expect(unread(other)).toBe(true)
})

test('while a second text is being written the campaign says so, in every step, until the request ends', () => {
  expect(writingSecond(7)).toBe(false)
  setWritingSecond(7, true)
  expect(writingSecond(7)).toBe(true)
  // Another campaign is not held by it.
  expect(writingSecond(8)).toBe(false)
  setWritingSecond(7, false)
  expect(writingSecond(7)).toBe(false)
})
