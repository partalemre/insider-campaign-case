import { expect, test } from 'vitest'
import { briefOf, followed } from './brief'

test('the field follows the campaign until something is typed in it', () => {
  const read = briefOf({ brief: 'Eski istek', version: 3 })
  expect(followed(read, { brief: 'Yeni istek', version: 5 })).toEqual({ text: 'Yeni istek', base: 'Yeni istek', version: 5 })
  expect(briefOf(null).text).toBe('')
})

test('what was typed stays, and is sent for the brief it was typed over', () => {
  const typed = { ...briefOf({ brief: 'Eski istek', version: 3 }), text: 'Benim isteğim ' }
  // Only something else changed (an answer, the texts): it is for the new version.
  expect(followed(typed, { brief: 'Eski istek', version: 4 })).toEqual({ ...typed, version: 4 })
  // Another brief was stored meanwhile: the old version stays, so the server refuses.
  expect(followed(typed, { brief: 'Başka istek', version: 5 })).toEqual(typed)
  // It was stored itself: the next change is for the new version.
  expect(followed(typed, { brief: 'Benim isteğim', version: 6 })).toEqual({ text: 'Benim isteğim ', base: 'Benim isteğim', version: 6 })
})
