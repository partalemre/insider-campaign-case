// How many parts an operator may count an SMS as. It is information for the
// marketer only: nothing is limited or refused by it.
// The clauses named here are those of 3GPP TS 23.038 V18.0.0 (the
// characters) and TS 23.040 V18.0.0 (the parts).

// The GSM 7 bit default alphabet (23.038, 6.2.1), a column of the table on
// each line. A character of it takes one septet. Ç is in it and ç is not.
const DEFAULT = new Set(
  '@£$¥èéùìòÇ\nØø\rÅå' +
    'Δ_ΦΓΛΩΠΨΣΘΞÆæßÉ' + // Without the escape, which is no character.
    ' !"#¤%&\'()*+,-./' +
    '0123456789:;<=>?' +
    '¡ABCDEFGHIJKLMNO' +
    'PQRSTUVWXYZÄÖÑÜ§' +
    '¿abcdefghijklmno' +
    'pqrstuvwxyzäöñüà',
)
// The characters written as an escape and a character, two septets. These
// are at the same places in the default extension table (23.038, 6.2.1.1)
// and in the Turkish single shift table (A.2.1). The page break, which is in
// both too, is left out: no text of ours has one.
const EXTENSION = new Set('^{}\\[~]|€')
// These are only in the Turkish table, and a message with one of them must
// say in a header which table it uses (23.038, 6.2.1.2.2).
const TURKISH = new Set('ŞçşĞğİı')

// There is a second Turkish table, the locking one (A.3.1), in which these
// letters take one septet. It is not counted here: this is the way that
// never says fewer parts than the other, and the sentence names it.

// How much fits into a message sent alone and into each part of a longer one.
//
// A message is 140 octets: 160 septets (23.038, 6.1.2.1.1) or 70 UTF-16
// units. A header takes its room from them: 1 octet for its length, 5 for
// the number of the part, 3 for the Turkish table. Before septets it is
// filled up to a whole septet (23.040, 9.2.3.24).
// - Parts: 6 octets are 7 septets, so 153, or 67 units (23.040, 9.2.3.24.1).
// - Turkish, alone: 4 octets are 5 septets, so 155 (23.038, C.2).
// - Turkish, parts: 9 octets are 72 bits, so 11 septets, and 149. No clause
//   says this number; it is derived by the rule that gives the others.
// The number of the part is taken in its short form; an operator that uses
// the long one (9.2.3.24.8) has a character less in each part.
const PLAIN = { alone: 160, part: 153 }
const SHIFTED = { alone: 155, part: 149 }
const UNICODE = { alone: 70, part: 67 }

// The number of parts for characters of these sizes. A character of two is
// never split between two parts (23.040, 9.2.3.24.1), so a part may end with
// a place left empty and dividing the sum would count too few.
function pack(sizes: number[], room: { alone: number; part: number }): number {
  const sum = sizes.reduce((a, b) => a + b, 0)
  if (sum <= room.alone) return sum ? 1 : 0
  let parts = 1
  let used = 0
  for (const size of sizes) {
    if (used + size > room.part) {
      parts++
      used = 0
    }
    used += size
  }
  return parts
}

// The first character that is in none of the tables.
const strangerOf = (letters: string[]) =>
  letters.find((letter) => !DEFAULT.has(letter) && !EXTENSION.has(letter) && !TURKISH.has(letter))

// How many parts a message is with the Turkish table and with Unicode. The
// message is the final one, with the name and the way out of the list in it.
// `turkish` is null when a character is in none of the tables: then only
// Unicode can carry the message. An empty message has no parts.
export function partsOf(message: string): { turkish: number | null; unicode: number } {
  const letters = [...message]
  const unicode = pack(letters.map((letter) => letter.length), UNICODE)
  if (strangerOf(letters) !== undefined) return { turkish: null, unicode }
  const septets = letters.map((letter) => (DEFAULT.has(letter) ? 1 : 2))
  // A message without a Turkish letter needs no header for the table.
  return { turkish: pack(septets, letters.some((letter) => TURKISH.has(letter)) ? SHIFTED : PLAIN), unicode }
}

// A character that cannot be seen is named by its number.
const nameOf = (letter: string) =>
  /[\p{Z}\p{C}\p{M}]/u.test(letter)
    ? `görünmeyen U+${letter.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}`
    : letter

// The same, as a sentence for the screen.
export function partsLine(message: string): string {
  if (!message) return ''
  const { turkish, unicode } = partsOf(message)
  const start = "Buradaki ad ve ret satırı dahil, operatör bu SMS'i"
  if (turkish === null) {
    const stranger = nameOf(strangerOf([...message])!)
    return `${start} ${unicode} parça sayabilir. Metin yalnız Unicode ile gidebilir, çünkü bir karakteri (${stranger}) Türkçe karakter tablosunda yok.`
  }
  if (turkish === unicode) return `${start} ${unicode} parça sayabilir.`
  return `${start} Türkçe karakter tablosuyla (ç, ğ, ı, ş iki sayılır) ${turkish}, Unicode ile ${unicode} parça sayabilir.`
}
