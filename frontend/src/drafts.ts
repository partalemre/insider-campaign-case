import { reactive } from 'vue'
import type { Campaign, TextKey } from './api'
import { textsOf } from './second'

// A text the marketer is changing and has not stored yet. It belongs to the
// tab, not to the campaign: it is kept here, outside the step that shows it,
// and in the tab's session storage, so going to another step, a refusal of
// the server or a reload does not lose what was typed.
export interface TextDraft {
  subject: string
  body: string
  // The stored text the draft started from, and the version of the campaign
  // in which that text was read. The draft is stored for this version: when
  // the text was changed elsewhere since, the server refuses, and nothing
  // is overwritten unseen.
  base: { subject: string; body: string }
  version: number
}

// How the marketer wants a text to sound, typed and not sent yet. The same
// rules hold for it as for a text they are changing: it stays in the tab,
// and it is sent for the text it was typed under.
export interface WishDraft {
  wish: string
  base: { subject: string; body: string }
  version: number
}

type Stored = Pick<Campaign, 'id' | 'version' | 'texts' | 'second'>

const KEYS: TextKey[] = ['sms', 'email', 'sms-b', 'email-b']
const KEY = 'drafts'
const WISHES = 'wishes'
const keyOf = (campaign: number, key: TextKey) => `${campaign}:${key}`

function read<Kept>(key: string): Record<string, Kept> {
  try {
    return JSON.parse(globalThis.sessionStorage?.getItem(key) ?? '{}')
  } catch {
    return {}
  }
}
const drafts = reactive<Record<string, TextDraft>>(read<TextDraft>(KEY))
const wishes = reactive<Record<string, WishDraft>>(read<WishDraft>(WISHES))
function keep() {
  try {
    globalThis.sessionStorage?.setItem(KEY, JSON.stringify(drafts))
    globalThis.sessionStorage?.setItem(WISHES, JSON.stringify(wishes))
  } catch {
    // A full or closed storage loses the draft on a reload only.
  }
}

const storedText = (campaign: Stored, key: TextKey) => {
  const text = textsOf(campaign).find((one) => one.key === key)
  return text ? { subject: text.subject, body: text.body } : null
}
const same = (a: { subject: string; body: string }, b: { subject: string; body: string }) => a.subject === b.subject && a.body === b.body

// The draft of a text; undefined when the marketer is not changing it.
export const draftOf = (campaign: number, key: TextKey): TextDraft | undefined => drafts[keyOf(campaign, key)]

// Starts a draft from the text as it is stored now.
export function openDraft(campaign: Stored, key: TextKey): TextDraft | undefined {
  const base = storedText(campaign, key)
  if (!base) return undefined
  drafts[keyOf(campaign.id, key)] = { ...base, base, version: campaign.version }
  keep()
  return drafts[keyOf(campaign.id, key)]
}

// What the marketer typed. Kept at every change.
export function typeDraft(campaign: number, key: TextKey, text: { subject?: string; body?: string }) {
  const draft = drafts[keyOf(campaign, key)]
  if (!draft) return
  Object.assign(draft, text)
  keep()
}

export function dropDraft(campaign: number, key: TextKey) {
  delete drafts[keyOf(campaign, key)]
  keep()
}

// The wish typed under a text; undefined while its box is closed.
export const wishOf = (campaign: number, key: TextKey): WishDraft | undefined => wishes[keyOf(campaign, key)]

export function openWish(campaign: Stored, key: TextKey) {
  const base = storedText(campaign, key)
  if (!base) return
  wishes[keyOf(campaign.id, key)] = { wish: '', base, version: campaign.version }
  keep()
}

export function typeWish(campaign: number, key: TextKey, wish: string) {
  const draft = wishes[keyOf(campaign, key)]
  if (!draft) return
  draft.wish = wish
  keep()
}

export function dropWish(campaign: number, key: TextKey) {
  delete wishes[keyOf(campaign, key)]
  keep()
}

// Whether something was typed under a text and not sent: with it the
// campaign does not go on to the approval, as with a text that is not stored.
export const unsent = (campaign: number): TextKey[] =>
  KEYS.filter((key) => (wishOf(campaign, key)?.wish.trim() ?? '') !== '')

// Whether the draft says something else than the text it started from.
export const changed = (draft: TextDraft) => !same(draft, draft.base)

// Whether a text of the campaign was changed and not stored: the campaign
// does not go on to the approval with one.
export const unsaved = (campaign: number): TextKey[] =>
  KEYS.filter((key) => {
    const draft = draftOf(campaign, key)
    return draft !== undefined && changed(draft)
  })

// Whether the stored text is no longer the one the draft started from:
// another tab, or somebody else, stored another one meanwhile.
export function overtaken(draft: Pick<TextDraft, 'base'>, campaign: Stored, key: TextKey): boolean {
  const now = storedText(campaign, key)
  return now === null || !same(now, draft.base)
}

// A newer view of the campaign arrived. While the stored text is still the
// one a draft started from, nothing happened to this text (the other text
// was stored, a finding was accepted), and the draft is for the new version.
// When it is another text, the draft keeps the version it was opened in: the
// server refuses it, and the screen shows both. A draft whose text is gone
// (the texts are being written again) stays as it is.
export function follow(campaign: Stored & Partial<Pick<Campaign, 'status'>>) {
  // Whether the texts stand as they are. While they are being written, or
  // after one of them failed, a text is missing and its draft waits for it:
  // only a campaign whose texts are all ready says which channels it has.
  const settled = campaign.status === 'ready'
  for (const key of KEYS) {
    // So does a text of a channel the campaign no longer writes on (the
    // brief was changed to "only e-mail" with an SMS half typed).
    if (settled && storedText(campaign, key) === null && (draftOf(campaign.id, key) || wishOf(campaign.id, key))) {
      dropDraft(campaign.id, key)
      dropWish(campaign.id, key)
      continue
    }
    // A second text that was removed takes what was typed under it along:
    // there is no box left to show it in, and it would hold the campaign.
    if (key.endsWith('-b') && !campaign.second && (draftOf(campaign.id, key) || wishOf(campaign.id, key))) {
      dropDraft(campaign.id, key)
      dropWish(campaign.id, key)
      continue
    }
    for (const draft of [draftOf(campaign.id, key), wishOf(campaign.id, key)]) {
      if (draft && !overtaken(draft, campaign, key) && draft.version !== campaign.version) {
        draft.version = campaign.version
        keep()
      }
    }
  }
}

// The marketer has seen the text that was stored meanwhile and wants theirs
// instead: the draft now starts from that text. So does a wish.
export function rebase(campaign: Stored, key: TextKey, draft: TextDraft | WishDraft | undefined = draftOf(campaign.id, key)) {
  const now = storedText(campaign, key)
  if (!draft || !now) return
  draft.base = now
  draft.version = campaign.version
  keep()
}
