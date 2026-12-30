// What the API sends and receives. The server has the same types in Go
// (backend/internal/campaign/api.go). contract/api.json is one example that
// tests on both sides compare themselves with (api.test.ts here), so the two
// cannot drift apart unnoticed. No field is optional: an optional field
// would let a missing one through.

// The states of a campaign, in the order it goes through them.
export type CampaignStatus =
  | 'understanding' // the plan is being made
  | 'asking' // a question waits for the marketer
  | 'chosen' // the audience is known; the texts wait to be asked for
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
  // What the rule looks at in a customer's record; "" for a rule that
  // shapes the text.
  about: 'cart' | 'order' | 'city' | ''
}

export interface Audience {
  // Every customer on record, before any rule.
  total: number
  // The people left after each audience rule, in the order of the rules.
  steps: Step[]
  // People the rules match, whatever their consent: the last step.
  matching: number
  // The matching people by what they may be sent. The four add up to `matching`.
  groups: Groups
  // Of the matching people, those who will get a message on each channel.
  sms: number
  email: number
}

// How many people are left after one rule and the rules before it. `rule` is
// the rule's number, counted from 1.
export interface Step {
  rule: number
  left: number
}

// People by the channels a message may go to them on.
export interface Groups {
  both: number
  sms_only: number
  email_only: number
  neither: number
}

// The customers the screen draws as dots. With more customers than dots,
// `per_dot` says how many one dot stands for.
export interface People {
  total: number
  per_dot: number
  people: Person[]
}

// One customer as the screen may see them. The server sends no phone number
// and no e-mail address.
export interface Person {
  id: number
  first_name: string // "" means no name on record
  city: string
  age: number
  gender: 'female' | 'male' | 'unspecified'
  // Days since the last time; -1 when there is no record.
  cart_days: number
  orders: number
  order_days: number
  // Whether a message may go to them on the channel.
  sms: boolean
  email: boolean
}

// The state of one message; "" when the person has none on that channel.
export type MessageState = Exclude<keyof Counts, 'total'> | ''

// What one campaign makes of one person: the numbers of the audience rules
// they do not fit (none when they fit all), and their messages.
export interface Verdict {
  id: number
  failed: number[]
  sms: MessageState
  email: MessageState
}

// One text as one person would get it, with their name put in by the server.
// `blocked` says why no message can go to them on the channel; "" when one can.
export interface ChannelText {
  blocked: '' | 'refused' | 'no_consent' | 'no_address'
  subject: string
  body: string
}

export interface PersonTexts {
  id: number
  sms: ChannelText
  email: ChannelText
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
  // The body as two recipients get it: one with a name and one with no name
  // on record. The server fills them in, with the function the worker uses.
  body_named: string
  body_nameless: string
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
  // Messages the sending service has accepted so far.
  sent: number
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
export const getPeople = () => ask<People>('/api/people')
export const getPersonTexts = (id: number, person: number) => ask<PersonTexts>(`/api/campaigns/${id}/people/${person}`)
// Asks for the texts of a campaign whose audience is known. Asking again changes nothing.
export const startWriting = (id: number) => ask<Campaign>(`/api/campaigns/${id}/write`, {})
export const getVerdicts = (id: number) => ask<Verdict[]>(`/api/campaigns/${id}/people`)
export const eventsPath = (id: number) => `/api/campaigns/${id}/events`
