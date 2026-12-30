// What the API sends and receives. The server has the same types in Go
// (backend/internal/campaign/api.go). contract/api.json is one example that
// tests on both sides compare themselves with (api.test.ts here), so the two
// cannot drift apart unnoticed. No field is optional: an optional field
// would let a missing one through.

// The states of a campaign, in the order it goes through them.
export type CampaignStatus =
  | 'understanding' // the plan is being made
  | 'asking' // a question waits for the marketer
  | 'writing' // the texts are being written
  | 'ready' // waits for approval
  | 'sending'
  | 'done'
  | 'failed' // could not be prepared; `error` says why

export type Channel = 'sms' | 'email'

// A piece of the brief. `rules` are numbers of the rules it is tied to,
// counted from 1; `question` is the number of the question asked about it,
// 0 when there is none.
export interface Part {
  text: string
  rules: number[]
  question: number
}

// "audience" decides who gets the message, "message" shapes the text.
export interface Rule {
  scope: 'audience' | 'message'
  reading: string
}

export interface Audience {
  // People the rules match, whatever their consent.
  matching: number
  // Of those, the people who will get a message on each channel.
  sms: number
  email: number
}

export interface MessageText {
  id: number
  channel: Channel
  language: string
  variant: string
  subject: string
  body: string
  status: 'writing' | 'ready'
  written_by: string
}

// One number for each state a message can be in. `total` is their sum.
export interface Counts {
  queued: number
  retrying: number
  unknown: number
  sent: number
  failed: number
  consent_withdrawn: number
  total: number
}

export type Progress = Record<Channel, Counts>

// Everything the screen shows about one campaign: the answer of
// GET /api/campaigns/{id} and the data of every SSE event.
export interface Campaign {
  id: number
  brief: string
  status: CampaignStatus
  version: number
  error: string
  created_at: string
  written_by: string
  parts: Part[]
  rules: Rule[]
  questions: string[]
  // Null while a question is open: the audience is not known yet.
  audience: Audience | null
  texts: MessageText[]
  // Null before the approval.
  sending: Progress | null
}

// One line of the list of earlier campaigns.
export interface Summary {
  id: number
  brief: string
  status: CampaignStatus
  created_at: string
}

export interface NewCampaign {
  brief: string
}

export interface Created {
  id: number
}

// What the marketer approves: the version and the numbers on their screen.
export interface Approval {
  version: number
  sms: number
  email: number
}

export interface AppInfo {
  // The model the texts are written by.
  writer: string
}

// The body of every answer that is not a success.
export interface Failure {
  error: string // in Turkish, for the marketer
}

export const NO_ANSWER = 'Sunucudan cevap alınamadı.'

// One request. With a body it is a POST. It either gives the answer or
// throws an Error whose message is a sentence the marketer can read: the
// server's own when it sent one.
export async function ask<T>(path: string, body?: unknown, fetcher: typeof fetch = fetch): Promise<T> {
  const post = { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }
  const response = await fetcher(path, body === undefined ? undefined : post).catch(() => null)
  const answer: unknown = await response?.json().catch(() => null)
  if (!response?.ok) throw new Error((answer as Failure | null)?.error || NO_ANSWER)
  return answer as T
}

export const getApp = () => ask<AppInfo>('/api/app')
export const listCampaigns = () => ask<Summary[]>('/api/campaigns')
export const getCampaign = (id: number) => ask<Campaign>(`/api/campaigns/${id}`)
export const createCampaign = (campaign: NewCampaign) => ask<Created>('/api/campaigns', campaign)
export const approveCampaign = (id: number, approval: Approval) =>
  ask<Campaign>(`/api/campaigns/${id}/approve`, approval)
export const eventsPath = (id: number) => `/api/campaigns/${id}/events`
