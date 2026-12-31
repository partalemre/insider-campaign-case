import { reactive } from 'vue'
import type { Campaign, Channel } from './api'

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

type Stored = Pick<Campaign, 'id' | 'version' | 'texts'>

const KEY = 'drafts'
const WISHES = 'wishes'
const keyOf = (campaign: number, channel: Channel) => `${campaign}:${channel}`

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

const storedText = (campaign: Stored, channel: Channel) => {
  const text = campaign.texts.find((one) => one.channel === channel)
  return text ? { subject: text.subject, body: text.body } : null
}
const same = (a: { subject: string; body: string }, b: { subject: string; body: string }) => a.subject === b.subject && a.body === b.body

// The draft of a text; undefined when the marketer is not changing it.
export const draftOf = (campaign: number, channel: Channel): TextDraft | undefined => drafts[keyOf(campaign, channel)]

// Starts a draft from the text as it is stored now.
export function openDraft(campaign: Stored, channel: Channel): TextDraft | undefined {
  const base = storedText(campaign, channel)
  if (!base) return undefined
  drafts[keyOf(campaign.id, channel)] = { ...base, base, version: campaign.version }
  keep()
  return drafts[keyOf(campaign.id, channel)]
}

// What the marketer typed. Kept at every change.
export function typeDraft(campaign: number, channel: Channel, text: { subject?: string; body?: string }) {
  const draft = drafts[keyOf(campaign, channel)]
  if (!draft) return
  Object.assign(draft, text)
  keep()
}

export function dropDraft(campaign: number, channel: Channel) {
  delete drafts[keyOf(campaign, channel)]
  keep()
}

// The wish typed under a text; undefined while its box is closed.
export const wishOf = (campaign: number, channel: Channel): WishDraft | undefined => wishes[keyOf(campaign, channel)]

export function openWish(campaign: Stored, channel: Channel) {
  const base = storedText(campaign, channel)
  if (!base) return
  wishes[keyOf(campaign.id, channel)] = { wish: '', base, version: campaign.version }
  keep()
}

export function typeWish(campaign: number, channel: Channel, wish: string) {
  const draft = wishes[keyOf(campaign, channel)]
  if (!draft) return
  draft.wish = wish
  keep()
}

export function dropWish(campaign: number, channel: Channel) {
  delete wishes[keyOf(campaign, channel)]
  keep()
}

// Whether something was typed under a text and not sent: with it the
// campaign does not go on to the approval, as with a text that is not stored.
export const unsent = (campaign: number): Channel[] =>
  (['sms', 'email'] as const).filter((channel) => (wishOf(campaign, channel)?.wish.trim() ?? '') !== '')

// Whether the draft says something else than the text it started from.
export const changed = (draft: TextDraft) => !same(draft, draft.base)

// Whether a text of the campaign was changed and not stored: the campaign
// does not go on to the approval with one.
export const unsaved = (campaign: number): Channel[] =>
  (['sms', 'email'] as const).filter((channel) => {
    const draft = draftOf(campaign, channel)
    return draft !== undefined && changed(draft)
  })

// Whether the stored text is no longer the one the draft started from:
// another tab, or somebody else, stored another one meanwhile.
export function overtaken(draft: Pick<TextDraft, 'base'>, campaign: Stored, channel: Channel): boolean {
  const now = storedText(campaign, channel)
  return now === null || !same(now, draft.base)
}

// A newer view of the campaign arrived. While the stored text is still the
// one a draft started from, nothing happened to this text (the other text
// was stored, a finding was accepted), and the draft is for the new version.
// When it is another text, the draft keeps the version it was opened in: the
// server refuses it, and the screen shows both. A draft whose text is gone
// (the texts are being written again) stays as it is.
export function follow(campaign: Stored) {
  for (const channel of ['sms', 'email'] as const) {
    for (const draft of [draftOf(campaign.id, channel), wishOf(campaign.id, channel)]) {
      if (draft && !overtaken(draft, campaign, channel) && draft.version !== campaign.version) {
        draft.version = campaign.version
        keep()
      }
    }
  }
}

// The marketer has seen the text that was stored meanwhile and wants theirs
// instead: the draft now starts from that text. So does a wish.
export function rebase(campaign: Stored, channel: Channel, draft: TextDraft | WishDraft | undefined = draftOf(campaign.id, channel)) {
  const now = storedText(campaign, channel)
  if (!draft || !now) return
  draft.base = now
  draft.version = campaign.version
  keep()
}
