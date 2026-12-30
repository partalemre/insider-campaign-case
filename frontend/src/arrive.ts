// How a plan and a text come onto the screen: a row at a time, a letter at a
// time. The components only keep the clock; when the next row or letter is
// due is decided here.

// --- The plan, one phrase at a time ---

// Reading a plan takes at most this long, however many rows it has.
export const READING_MS = 3000
// The last thing that arrives still moves for this long: a row opens, the
// big number counts down.
export const SETTLE_MS = 600

// When the rows of a plan arrive: the first after `first` milliseconds, then
// one every `each`, and after the last row, once more `each` later, whatever
// is not a row (the questions, the unused words).
export function paceOf(rows: number): { first: number; each: number } {
  const first = 150
  return { first, each: Math.min(650, Math.floor((READING_MS - first - SETTLE_MS) / (rows + 1))) }
}

// The keys of rows, for telling which rows of a new plan were there before:
// a row is the same row while it reads the same and came from the same
// words. Two rows that read alike are told apart by their order.
export function keysOf(rows: { reading: string; words: string }[]): string[] {
  const seen = new Map<string, number>()
  return rows.map((row) => {
    const key = `${row.reading}|${row.words}`
    const nth = seen.get(key) ?? 0
    seen.set(key, nth + 1)
    return nth ? `${key}|${nth}` : key
  })
}

// --- A text, one letter at a time ---

// Letters a second while nothing has piled up: a person typing fast.
export const TYPING_RATE = 45
// The screen is never further behind what has arrived than this.
export const BEHIND_MS = 2000

// How fast to type now, given how fast it was typing and how many letters
// have arrived and are not on the screen. It only gets faster while letters
// wait, so a letter is typed at the latest BEHIND_MS after it arrived; with
// nothing waiting it is back to the calm rate.
export function rateOf(rate: number, waiting: number): number {
  if (waiting <= 0) return TYPING_RATE
  // A tenth of the time is kept back for the frames of the browser.
  return Math.max(rate, TYPING_RATE, waiting / ((BEHIND_MS * 0.9) / 1000))
}

// How many letters are on the screen after `ms` more milliseconds. It may be
// a fraction: the letters shown are its whole part. The typing never goes
// back: a clock that did counts as no time at all.
export const typedOn = (shown: number, arrived: number, rate: number, ms: number) =>
  Math.min(arrived, shown + (rate * Math.max(0, ms)) / 1000)

// How many letters two texts share from the start.
export function sharedStart(a: string[], b: string[]): number {
  let n = 0
  while (n < a.length && n < b.length && a[n] === b[n]) n++
  return n
}

// The sentences of a text, each with the space or the line break after it:
// put together again they are the text.
export const sentencesOf = (text: string): string[] => text.match(/[^.!?\n]*[.!?\n]+\s*|[^.!?\n]+$/g) ?? []

// Which sentences of a corrected text are new: those the text before it did
// not have. Only they change on the screen; the others stay where they are.
export function swappedOf(before: string, after: string): boolean[] {
  const had = new Set(sentencesOf(before).map((sentence) => sentence.trim()))
  return sentencesOf(after).map((sentence) => !had.has(sentence.trim()))
}

// What a text that the server replaced does to the typing. `shown` letters
// of the old text are on the screen. When the new text agrees with all of
// them, the typing goes on into it and nothing on the screen changes. When
// it does not, the new text stands there whole at once: the typing never
// goes back to an earlier letter.
export function shownAfter(shown: number, before: string[], now: string[]): number {
  return sharedStart(before, now) >= Math.min(shown, before.length) ? Math.min(shown, now.length) : now.length
}

// What is on the screen when `shown` letters of the pieces, one after the
// other, have been typed, and in which piece the caret stands: the first
// piece that is not finished. A piece is finished when all of it is typed
// and no more of it will arrive. -1 when everything is.
export function typedOf(pieces: { letters: string[]; whole: boolean }[], shown: number): { texts: string[]; caret: number } {
  let left = Math.floor(shown)
  let caret = -1
  const texts = pieces.map((piece, i) => {
    const take = Math.min(left, piece.letters.length)
    left -= take
    if (caret < 0 && (take < piece.letters.length || !piece.whole)) caret = i
    // Nothing of a later piece is shown before the caret has left this one.
    if (caret === i) left = 0
    return piece.letters.slice(0, take).join('')
  })
  return { texts, caret }
}
