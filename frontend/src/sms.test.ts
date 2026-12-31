import { expect, test } from 'vitest'
import { partsLine, partsOf } from './sms'

const a = (n: number) => 'a'.repeat(n)
const turkish = (message: string) => partsOf(message).turkish
const unicode = (message: string) => partsOf(message).unicode

// The final message of the sample campaign. The body is 91 characters, the
// line break and the way out of the list 32: 123 in all.
// Turkish table: ı, ş, ş (Alışverişini) and ç (için) take two septets, ü and
// ö take one, so 123 + 4 = 127, within 155: 1 part.
// Unicode: 123 is over 70, and 123 = 67 + 56: 2 parts.
const SAMPLE =
  "Merhaba Ece, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim senin.\nRet için RET yaz 0000'a gönder."

test('an empty message has no parts and no sentence', () => {
  expect(partsOf('')).toEqual({ turkish: 0, unicode: 0 })
  expect(partsLine('')).toBe('')
})

test('without a Turkish letter 160 fit alone and 153 into a part', () => {
  expect([160, 161, 306, 307].map((n) => turkish(a(n)))).toEqual([1, 2, 2, 3])
})

test('with a Turkish letter 155 fit alone and 149 into a part', () => {
  // The word of the specification (23.038, Annex C): six letters, seven
  // septets, since only its ç is not in the default alphabet.
  expect(partsOf('Türkçe')).toEqual({ turkish: 1, unicode: 1 })
  expect(turkish('Türkçe' + a(148))).toBe(1)
  expect(turkish('Türkçe' + a(149))).toBe(2)
  // In capitals every letter is in the default alphabet: 160 again.
  expect(turkish('TÜRKÇE' + a(154))).toBe(1)
  expect(turkish('TÜRKÇE' + a(155))).toBe(2)

  // 77 pairs are 154 septets, 78 are 156.
  expect(turkish('ş'.repeat(77))).toBe(1)
  expect(turkish('ş'.repeat(77) + 'a')).toBe(1)
  expect(turkish('ş'.repeat(78))).toBe(2)
  // 2 x 149 = 298 septets are two parts.
  expect(turkish('ş' + a(296))).toBe(2)
  expect(turkish('ş' + a(297))).toBe(3)
})

test('every character of the tables takes the septets it should', () => {
  // The septets of a character: the room it leaves beside it.
  const septets = (letter: string, alone: number) => {
    let n = 0
    while (turkish(a(n + 1) + letter) === 1) n++
    return alone - n
  }
  const one =
    '@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !"#¤%&\'()*+,-./0123456789:;<=>?' +
    '¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà'
  // 128 places, one of them the escape.
  expect(new Set(one).size).toBe(127)
  for (const letter of one) expect([letter, septets(letter, 160)]).toEqual([letter, 1])
  for (const letter of '^{}\\[~]|€') expect([letter, septets(letter, 160)]).toEqual([letter, 2])
  for (const letter of 'ŞçşĞğİı') expect([letter, septets(letter, 155)]).toEqual([letter, 2])
})

test('an escape and its character are never split between two parts', () => {
  // 306 septets would be two parts of 153, but the € would lie across them.
  expect(turkish(a(152) + '€' + a(152))).toBe(3)
  expect(turkish(a(151) + '€' + a(153))).toBe(2)
  // 74 pairs fill 148 of 149 septets and the last place stays empty.
  expect(turkish('ş'.repeat(148))).toBe(2)
  expect(turkish('ş'.repeat(149))).toBe(3)
})

test('in Unicode 70 fit alone and 67 into a part, and an emoji is never split', () => {
  expect([70, 71, 134, 135].map((n) => unicode(a(n)))).toEqual([1, 2, 2, 3])
  // An emoji is two units.
  expect(unicode('😀'.repeat(35))).toBe(1)
  expect(unicode('😀'.repeat(35) + 'a')).toBe(2)
  // 134 units again, but the emoji would lie across the first two parts.
  expect(unicode(a(66) + '😀' + a(66))).toBe(3)
  expect(unicode(a(65) + '😀' + a(67))).toBe(2)
})

test('a character in none of the tables leaves only Unicode', () => {
  for (const letter of ['’', '“', '…', '–', '😀', 'â', 'î', 'û', '\u00a0', '\t']) {
    expect([letter, partsOf(`Ece${letter}`)]).toEqual([letter, { turkish: null, unicode: 1 }])
  }
})

test('the sample message is one part with the Turkish table and two in Unicode', () => {
  expect([...SAMPLE].length).toBe(123)
  expect(partsOf(SAMPLE)).toEqual({ turkish: 1, unicode: 2 })
})

test('the sentence says both numbers, or one when they are the same, or why only Unicode', () => {
  expect(partsLine(SAMPLE)).toBe(
    "Buradaki ad ve ret satırı dahil, operatör bu SMS'i Türkçe karakter tablosuyla (ç, ğ, ı, ş iki sayılır) 1, Unicode ile 2 parça sayabilir.",
  )
  expect(partsLine('Merhaba Ece')).toBe("Buradaki ad ve ret satırı dahil, operatör bu SMS'i 1 parça sayabilir.")
  expect(partsLine(SAMPLE.replace("'", '’'))).toBe(
    "Buradaki ad ve ret satırı dahil, operatör bu SMS'i 2 parça sayabilir. " +
      'Metin yalnız Unicode ile gidebilir, çünkü bir karakteri (’) Türkçe karakter tablosunda yok.',
  )
  // An emoji is named whole, and what cannot be seen by its number.
  expect(partsLine('Merhaba 😀')).toContain('(😀)')
  expect(partsLine('Merhaba\u00a0Ece')).toContain('(görünmeyen U+00A0)')
})
