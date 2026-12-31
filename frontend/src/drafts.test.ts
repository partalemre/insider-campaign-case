import { expect, test } from 'vitest'
import type { Campaign, MessageText } from './api'
import { changed, draftOf, dropDraft, dropWish, follow, openDraft, openWish, overtaken, rebase, typeDraft, typeWish, unsaved, unsent, wishOf } from './drafts'

const text = (channel: 'sms' | 'email', subject: string, body: string) => ({ key: channel, channel, subject, body }) as MessageText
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
  expect(openDraft({ id: 3, version: 1, second: null, texts: [text('sms', '', 'x')] }, 'email')).toBeUndefined()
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
  follow({ id: 5, version: 7, texts: [], second: null })
  expect(draftOf(5, 'sms')).toMatchObject({ version: 6, body: 'Benim metnim' })
  dropDraft(5, 'sms')
})

test('a wish under a text is kept by the same rules: in the tab, for the text it was typed under', () => {
  openWish(campaign(9, 4, 'İlk metin'), 'sms')
  // An open box with nothing in it holds nothing back.
  expect(unsent(9)).toEqual([])
  typeWish(9, 'sms', 'daha kısa')
  expect(unsent(9)).toEqual(['sms'])
  expect(unsaved(9)).toEqual([])
  // Only the other text changed: the wish is for the new version.
  follow(campaign(9, 5, 'İlk metin', 'Başka e-posta'))
  expect(wishOf(9, 'sms')).toMatchObject({ version: 5, wish: 'daha kısa' })
  // Its own text changed in another tab: the wish stays with the version it
  // was typed for, and what was typed is still here.
  const theirs = campaign(9, 6, 'Öbür sekmenin metni')
  follow(theirs)
  expect(wishOf(9, 'sms')!.version).toBe(5)
  expect(overtaken(wishOf(9, 'sms')!, theirs, 'sms')).toBe(true)
  rebase(theirs, 'sms', wishOf(9, 'sms'))
  expect(wishOf(9, 'sms')).toMatchObject({ version: 6, wish: 'daha kısa', base: { subject: '', body: 'Öbür sekmenin metni' } })
  dropWish(9, 'sms')
  expect(wishOf(9, 'sms')).toBeUndefined()
  expect(unsent(9)).toEqual([])
})

test('a draft of a second text is its own, and goes with the text when that is removed', () => {
  const second = { texts: [{ ...text('sms', '', 'B metni'), key: 'sms-b' }] } as unknown as Campaign['second']
  const both = { ...campaign(9, 1, 'A metni'), second }
  openDraft(both, 'sms-b')
  typeDraft(9, 'sms-b', { body: 'Benim B metnim' })
  expect(unsaved(9)).toEqual(['sms-b'])
  expect(draftOf(9, 'sms')).toBeUndefined()
  follow({ ...both, version: 2 })
  expect(draftOf(9, 'sms-b')).toMatchObject({ version: 2, body: 'Benim B metnim' })
  // Nothing is left that could show it, so it does not hold the approval.
  follow({ ...both, version: 3, second: null })
  expect(unsaved(9)).toEqual([])
})

test('a draft of a channel the campaign no longer writes on does not hold the approval', () => {
  const ready = (channel: 'sms' | 'email', body: string) => ({ ...text(channel, '', body), status: 'ready' }) as MessageText
  const both = { id: 41, version: 1, status: 'ready', second: null, texts: [ready('sms', 'Merhaba'), ready('email', 'Merhaba,')] } as Campaign
  openDraft(both, 'sms')
  typeDraft(41, 'sms', { body: 'Merhaba, yarım kaldı' })
  openWish(both, 'sms')
  typeWish(41, 'sms', 'daha kısa')
  expect(unsaved(41)).toEqual(['sms'])
  // The brief was changed: while the texts are written again the draft waits.
  follow({ ...both, status: 'writing', version: 2, texts: [] })
  follow({ ...both, status: 'writing', version: 2, texts: [{ ...ready('email', ''), status: 'writing' } as MessageText] })
  // So it does when a text failed and only the other one is left.
  follow({ ...both, status: 'chosen', version: 2, texts: [ready('email', 'Merhaba,')] })
  expect(unsaved(41)).toEqual(['sms'])
  // The new texts are there and none is an SMS: nothing is left to show the
  // draft in, and it goes, with what was typed under it.
  follow({ ...both, version: 2, texts: [ready('email', 'Merhaba, yalnız e-posta')] })
  expect(unsaved(41)).toEqual([])
  expect(unsent(41)).toEqual([])
  expect(draftOf(41, 'sms')).toBeUndefined()
  expect(wishOf(41, 'sms')).toBeUndefined()
})
