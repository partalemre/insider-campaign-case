import { expect, test } from 'vitest'
import type { Campaign, MessageText } from './api'
import { changed, draftOf, dropDraft, follow, openDraft, overtaken, rebase, typeDraft, unsaved } from './drafts'

const text = (channel: 'sms' | 'email', subject: string, body: string) => ({ channel, subject, body }) as MessageText
const campaign = (id: number, version: number, sms: string, mail = 'Merhaba,') =>
  ({ id, version, texts: [text('sms', '', sms), text('email', 'Konu', mail)] }) as Campaign

test('a draft starts from the stored text and keeps what is typed, also when the step is left', () => {
  const stored = campaign(1, 4, 'Merhaba {{first_name}}, sepetin bekliyor.')
  expect(draftOf(1, 'sms')).toBeUndefined()
  const draft = openDraft(stored, 'sms')!
  expect(draft).toMatchObject({ body: 'Merhaba {{first_name}}, sepetin bekliyor.', version: 4 })
  expect(changed(draft)).toBe(false)
  expect(unsaved(1)).toEqual([])
  typeDraft(1, 'sms', { body: 'Merhaba {{first_name}}, sepetin seni özledi.' })
  // Another part of the screen asks for it later: it is the same draft.
  expect(draftOf(1, 'sms')!.body).toBe('Merhaba {{first_name}}, sepetin seni özledi.')
  expect(changed(draftOf(1, 'sms')!)).toBe(true)
  // With it the campaign does not go on to the approval.
  expect(unsaved(1)).toEqual(['sms'])
  expect(unsaved(2)).toEqual([])
  dropDraft(1, 'sms')
  expect(draftOf(1, 'sms')).toBeUndefined()
  expect(unsaved(1)).toEqual([])
  // A campaign with one channel has no draft for the other.
  expect(openDraft({ id: 3, version: 1, texts: [text('sms', '', 'x')] }, 'email')).toBeUndefined()
})

test('a draft is stored for the version its text was read in, unless only something else changed', () => {
  openDraft(campaign(5, 4, 'İlk metin'), 'sms')
  typeDraft(5, 'sms', { body: 'Benim metnim' })
  // The e-mail was stored in this tab, or a finding accepted: the SMS is
  // still the text the draft started from, so the draft is for the new version.
  follow(campaign(5, 5, 'İlk metin', 'Başka e-posta'))
  expect(draftOf(5, 'sms')).toMatchObject({ version: 5, body: 'Benim metnim' })
  // Another tab stored another SMS: this draft stays with the version it
  // read, the server will refuse it, and what was typed is still here.
  const theirs = campaign(5, 6, 'Öbür sekmenin metni', 'Başka e-posta')
  follow(theirs)
  expect(draftOf(5, 'sms')).toMatchObject({ version: 5, body: 'Benim metnim' })
  expect(overtaken(draftOf(5, 'sms')!, theirs, 'sms')).toBe(true)
  expect(unsaved(5)).toEqual(['sms'])
  // Having seen their text, the marketer stores theirs over it on purpose.
  rebase(theirs, 'sms')
  expect(draftOf(5, 'sms')).toMatchObject({ version: 6, body: 'Benim metnim', base: { subject: '', body: 'Öbür sekmenin metni' } })
  expect(overtaken(draftOf(5, 'sms')!, theirs, 'sms')).toBe(false)
  // The texts are being written again: the draft is not thrown away.
  follow({ id: 5, version: 7, texts: [] })
  expect(draftOf(5, 'sms')).toMatchObject({ version: 6, body: 'Benim metnim' })
  dropDraft(5, 'sms')
})
