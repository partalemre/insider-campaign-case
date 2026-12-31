import type { Answer, Campaign, Channel, Claim, Note } from './api'
import { sentencesOf } from './arrive'

// What the words of a text rest on, cut into pieces the screen can draw.
// The server says which words of the text rest on which of the marketer's
// (Check compares them, nobody else); here only their places are found.

// A piece of a text: `claim` is its place in the note's claims, -1 for none.
export interface Piece {
  text: string
  claim: number
}

// The sentences of a text, each cut into its pieces: put together again they
// are the text. A place is counted from the end, so it is right with any
// name in the greeting; when other words stand there (an older note beside a
// newer text) nothing is marked.
export function piecesOf(text: string, claims: Claim[], where: Claim['in']): Piece[][] {
  const letters = Array.from(text)
  const owner = letters.map(() => -1)
  claims.forEach((claim, n) => {
    const end = letters.length - claim.after
    const start = end - Array.from(claim.words).length
    if (claim.in === where && start >= 0 && letters.slice(start, end).join('') === claim.words) owner.fill(n, start, end)
  })
  let at = 0
  return sentencesOf(text).map((sentence) => {
    const pieces: Piece[] = []
    for (const letter of sentence) {
      const claim = owner[at++]!
      const last = pieces.at(-1)
      if (last?.claim === claim) last.text += letter
      else pieces.push({ text: letter, claim })
    }
    return pieces
  })
}

// Something the marketer wrote, cut so that the lit words are their own piece.
export interface Said {
  answer: number // 0 for the brief, or the number of the answer
  pieces: { text: string; lit: boolean }[]
}

// The brief and the answers, with the words lit that `claim` rests on. An
// answer that only lets unused words go says nothing for a text and is left out.
export function saidWith(campaign: Pick<Campaign, 'brief' | 'answers'>, claim: Claim | null): Said[] {
  const told = [campaign.brief, ...campaign.answers.map((one: Answer) => (one.about === 'unused' ? '' : one.answer))]
  return told.flatMap((text, answer) => {
    if (!text) return []
    const letters = Array.from(text)
    const lit = letters.map(() => false)
    for (const ground of claim?.from ?? []) {
      if (ground.answer === answer) lit.fill(true, ground.before, ground.before + Array.from(ground.words).length)
    }
    const pieces: Said['pieces'] = []
    letters.forEach((letter, i) => {
      const last = pieces.at(-1)
      if (last?.lit === lit[i]) last!.text += letter
      else pieces.push({ text: letter, lit: lit[i]! })
    })
    return [{ answer, pieces }]
  })
}

// Whether two claims are the same words at the same place. Two texts may say
// the same at the same place; both then rest on the same words.
export const sameClaim = (a: Claim, b: Claim): boolean => a.in === b.in && a.after === b.after && a.words === b.words

// The same said in words, for whoever does not see what is lit.
export const restsOn = (claim: Claim): string =>
  claim.from.map((ground) => `${ground.answer === 0 ? 'İsteğinde' : 'Cevabında'}: “${ground.words}”`).join('; ')

export const noteOf = (campaign: Pick<Campaign, 'notes'>, channel: Channel): Note | undefined =>
  campaign.notes.find((note) => note.channel === channel)
