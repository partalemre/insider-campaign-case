import { expect, test } from 'vitest'
import type { Answer, Claim } from './api'
import { piecesOf, restsOn, saidWith, sameClaim } from './sources'

const claim = (words: string, after: number, from: Claim['from'] = [{ answer: 0, before: 8, words: '%30 indirim' }]): Claim => ({ in: 'body', words, after, from })
const drawn = (text: string, claims: Claim[], where: Claim['in'] = 'body') =>
  piecesOf(text, claims, where).map((sentence) => sentence.map((piece) => (piece.claim < 0 ? piece.text : `[${piece.claim}:${piece.text}]`)).join('')).join('|')

test('the words a claim is about are a piece of their own, whatever name is in the greeting', () => {
  const claims = [claim('%30 İNDİRİM', 7)]
  for (const greeting of ['Merhaba Ece, ', 'Merhaba, ', 'İĞNE 😀 Işıl, ']) {
    expect(drawn(`${greeting}İNDİRİM ZAMANI! Şimdi %30 İNDİRİM senin.`, claims)).toBe(`${greeting}İNDİRİM ZAMANI! |Şimdi [0:%30 İNDİRİM] senin.`)
  }
})

test('the pieces are the text again, also when a claim passes the end of a sentence', () => {
  const text = 'Selam! 31.12.2026 tarihine kadar.\n\nGörüşürüz.'
  const claims = [claim('31.12.2026 tarihine kadar', 13)]
  expect(piecesOf(text, claims, 'body').flat().map((piece) => piece.text).join('')).toBe(text)
  expect(piecesOf(text, claims, 'body').flat().filter((piece) => piece.claim === 0).map((piece) => piece.text).join('')).toBe('31.12.2026 tarihine kadar')
})

test('nothing is marked where other words stand, or in the other piece of the e-mail', () => {
  expect(drawn('%30 indirim yarın.', [claim('%30 indirim', 7)])).toBe('[0:%30 indirim] yarın.')
  expect(drawn('Yeni bir metin yarın.', [claim('%30 indirim', 7)])).toBe('Yeni bir metin yarın.')
  expect(drawn('Kısa.', [claim('%30 indirim', 7)])).toBe('Kısa.')
  expect(drawn('%30 indirim yarın.', [claim('%30 indirim', 7)], 'subject')).toBe('%30 indirim yarın.')
})

test('the words of the brief and of an answer are lit where they stand', () => {
  const answers = [
    { kind: 'accept', about: 'unused', question: 'hemen', options: [], answer: 'Bu söz olmadan devam et' },
    { kind: 'question', about: 'discount', question: 'Ne kadar?', options: [], answer: '%15 olsun' },
  ] as Answer[]
  const campaign = { brief: 'Herkese %30 indirim yap.', answers }
  const shown = (on: Claim | null) => saidWith(campaign, on).map((said) => `${said.answer}:${said.pieces.map((piece) => (piece.lit ? `[${piece.text}]` : piece.text)).join('')}`)
  expect(shown(null)).toEqual(['0:Herkese %30 indirim yap.', '2:%15 olsun'])
  expect(shown(claim('%30 indirim', 0))).toEqual(['0:Herkese [%30 indirim] yap.', '2:%15 olsun'])
  const both = claim('x', 0, [{ answer: 0, before: 12, words: 'indirim' }, { answer: 2, before: 0, words: '%15' }])
  expect(shown(both)).toEqual(['0:Herkese %30 [indirim] yap.', '2:[%15] olsun'])
  expect(restsOn(both)).toBe('İsteğinde: “indirim”; Cevabında: “%15”')
})

test('a claim is the same one when a newer view brings it again', () => {
  expect(sameClaim(claim('%30 indirim', 7), claim('%30 indirim', 7))).toBe(true)
  expect(sameClaim(claim('%30 indirim', 7), claim('%30 indirim', 9))).toBe(false)
  expect(sameClaim(claim('%30 indirim', 7), { ...claim('%30 indirim', 7), in: 'subject' })).toBe(false)
})
