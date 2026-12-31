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
  | 'scheduled' // approved; waits for its hour (`send_at`)
  | 'sending'
  | 'done'
  | 'failed' // could not be prepared; `error` says why

export type Channel = 'sms' | 'email'

// A piece of the brief. `rules` are numbers of the rules it is tied to,
// counted from 1; `question` is the number of the question asked about it,
// 0 when there is none; `unused` is the number of the note that says why
// these words were not used, 0 when they were.
export interface Part {
  text: string
  rules: number[]
  question: number
  unused: number
}

// "audience" decides who gets the message, "offer" is what the message
// promises, "message" shapes the text.
export interface Rule {
  scope: 'audience' | 'offer' | 'channel' | 'message'
  reading: string
  // What the rule looks at in a customer's record; "" for a rule that
  // shapes the text.
  about: 'everyone' | 'cart' | 'order' | 'city' | 'gender' | 'age' | 'birthday' | 'spend' | 'top_orders' | 'top_spend' | 'joined' | ''
  // What a rule counts, as a sentence about one person begins with it: the
  // period ("Son 30 günde"), with the categories and the price when the
  // rule has them; "" for a rule that counts nothing.
  span: string
  // What the model chose because the brief did not say, and what may be
  // chosen instead with one tap. "" and none when the brief said it.
  assumed: string
  alternatives: string[]
  // The marketer's answer the rule came from, when no word of the brief says it.
  answer: string
  // "Everyone", or a promise, that neither the brief nor an answer says.
  // The server writes no text until the marketer accepts it.
  unconfirmed: boolean
}

// A question to the marketer, with ready answers to tap.
export interface Question {
  kind: 'who' | 'discount' | 'missing'
  phrase: string
  text: string
  answers: string[]
}

// Words of the brief that no rule uses, and why. `phrase` is "" when the
// note is about no words of the brief.
export interface Unused {
  phrase: string
  why: string
  // Code found these words itself; the texts wait until the marketer has
  // said "go on without them".
  unconfirmed: boolean
}

// One thing the marketer said after the brief: an answer to a question,
// another choice than the proposed one, or the acceptance of a proposal.
export interface Answer {
  kind: 'question' | 'choice' | 'accept'
  about: string
  question: string
  options: string[]
  answer: string
}

// What the marketer says on the audience step. One of `question`, `rule`
// and `answer` names what it is about, counted from 1; the others are 0.
// `rule` with an empty text accepts a proposal; `answer` with an empty text
// takes an answer back.
export interface Said {
  version: number
  question: number
  rule: number
  answer: number
  // Goes on without these unused words (Unused.unconfirmed), counted from 1.
  unused: number
  text: string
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
  // Of the matching people who said yes to a channel, those who get no
  // message of their own on it because they share the number or address.
  shared: Channels
}

// A number for each channel.
export interface Channels {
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
  // The month and the day they were born, "05-17".
  birthday: string
  // What they spent in the last 365 days, in TL.
  spent_year: number
  // Days since they became a member; -1 when the day is not on record.
  joined_days: number
}

// The state of one message; "" when the person has none on that channel.
export type MessageState = Exclude<keyof Counts, 'total'> | ''

// What one campaign makes of one person: the numbers of the audience rules
// they do not fit (none when they fit all), for each audience rule in their
// order the number it counts in this person's record, and their messages.
export interface Verdict {
  id: number
  failed: number[]
  values: number[]
  sms: MessageState
  email: MessageState
  // Why no message of this campaign goes to them on each channel, were they
  // to fit its rules; "" when one does.
  why_sms: Blocked
  why_email: Blocked
}

// Why no message goes to a person on a channel, as the server says it:
// their own refusal, no consent record, no address, somebody else with the
// same number or address who refused, somebody else in the audience who
// gets the one message that goes to it, or a campaign that does not send on
// this channel.
export type Blocked = '' | 'refused' | 'no_consent' | 'no_address' | 'shared_refused' | 'shared' | 'off'

// One text as one person would get it, with their name put in by the server.
// `blocked` says why no message can go to them on the channel; "" when one can.
// Once the campaign is approved it also says how their message stands: its
// state ('' when they have none), why, how many tries were made, and when
// the next one is due.
export interface ChannelText {
  blocked: Blocked
  subject: string
  body: string
  state: MessageState
  why: Why | ''
  tries: number
  next_try: string | null
}

export interface PersonTexts {
  id: number
  // They get the second text of the campaign.
  second: boolean
  sms: ChannelText
  email: ChannelText
}

// What a text is called in a request: its channel, and "-b" for the second
// text of the channel.
export type TextKey = Channel | `${Channel}-b`

export interface MessageText {
  id: number
  key: TextKey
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
  // The subject the same way; a name in it is filled in by the server too.
  subject_named: string
  subject_nameless: string
  // The way out that the server adds to the end of every message of this
  // channel. It is not in the body, and nobody writes it.
  footer: string
  // The marketer wrote this text, or changed it.
  edited: boolean
  // What the server's check found in the text.
  findings: Finding[]
  // The first text was refused and is being corrected; it stays as it is.
  checking: boolean
  // What the first text was refused for and this one no longer has.
  corrected: string[]
}

// One thing the check found in a text. A hard one never passes; another one
// stops the approval of a text the model wrote until it is accepted, and is
// only shown under a text the marketer wrote. Whether it stops is said by
// the server.
export interface Finding {
  code: string
  // The words of the text it is about; "" for the whole text.
  phrase: string
  text: string // in Turkish, for the marketer
  hard: boolean
  accepted: boolean
  stops: boolean
}

// What the marketer does to a text: write it anew, or accept a finding.
export interface Edit {
  version: number
  subject: string
  body: string
  accept: { code: string; phrase: string } | null
}

// One number for each state a message can be in. `total` is their sum.
export interface Counts {
  queued: number
  retrying: number
  unknown: number
  sent: number
  failed: number
  consent_withdrawn: number
  // The brief asked for people who did not buy, and they bought between the
  // approval and the moment their message was due: not sent.
  purchased: number
  // The marketer stopped the sending before this message went out.
  stopped: number
  total: number
}

// What the sending service's own ledger says about a campaign, beside the
// app's record: how many people got how many messages. `none`, `one` and
// `more` add up to `people`. When `agrees` is false, `only_ours` messages
// are called sent by the app and missing in the ledger, and `only_theirs`
// are in the ledger without being called sent by the app.
export interface ProofLane {
  people: number
  none: number
  one: number
  more: number
  // The most messages of this campaign accepted within any one second.
  busiest: number
}
export interface Proof extends Record<Channel, ProofLane> {
  agrees: boolean
  only_ours: number
  only_theirs: number
}

// Why messages wait for another try or ended without being sent. The words
// are a closed list, written out beside Reason in api.go.
export type Why =
  | 'error'
  | 'silent'
  | 'unreachable'
  | 'asked'
  | 'app_refused'
  | 'asking'
  | 'refused'
  | 'tries'
  | 'late'
  | 'text'
  | 'address'
  | 'no_consent'
  | 'shared_refused'
  | 'no_answer'
  | 'bought'
  | 'stopped'

export interface Reason {
  channel: Channel
  state: Exclude<MessageState, ''>
  why: Why
  n: number
}

// Why a channel waits; '' when it does not.
export type Waiting = '' | 'asked' | 'down' | 'refused' | 'retry_after'

// How one channel sends: its pace, what went out in each of the last 30
// seconds (the oldest first), why and until when it waits (`until` is null
// when it is being tried again right now), and when the next try of a
// message is due.
export interface Lane {
  per_second: number
  recent: number[]
  waiting: Waiting
  until: string | null
  next_try: string | null
}

// How a sending goes at one moment. Every moment in it is one of the
// server's clock: compare them with `at`, never with the clock of the screen.
export interface Flow {
  at: string
  // The most the sending service takes of one channel in one second.
  limit: number
  // The newest sign of life of a worker; null when none ever gave one.
  worker_seen_at: string | null
  sms: Lane
  email: Lane
}

export interface Progress extends Record<Channel, Counts> {
  reasons: Reason[]
  // null once the campaign is done.
  flow: Flow | null
  // When the marketer stopped the sending; null when nobody did. A stopped
  // campaign stays "sending" until the sending service has said what became
  // of the messages that were on their way, and never starts again.
  stopped_at: string | null
}

// Everything the screen shows about one campaign: the answer of
// GET /api/campaigns/{id} and the data of every SSE event.
export interface Campaign {
  id: number
  brief: string
  status: CampaignStatus
  version: number
  // Goes up with every change to the campaign and its texts: of two views
  // the one with the higher number is the newer.
  rev: number
  error: string
  created_at: string
  written_by: string
  parts: Part[]
  rules: Rule[]
  questions: Question[]
  unused: Unused[]
  answers: Answer[]
  // Null while a question is open: the audience is not known yet.
  audience: Audience | null
  texts: MessageText[]
  // The people the messages are for, written down when the texts were
  // ready. Null until then.
  list: Recipients | null
  // Null before the approval.
  sending: Progress | null
  // One for each text that is ready.
  notes: Note[]
  // The second text of each channel; null for a campaign with one.
  second: Second | null
  // When the sending starts, while the campaign waits for its hour
  // ('scheduled'); null otherwise.
  send_at: string | null
  // A moment the brief itself speaks of, while the campaign waits for
  // approval: the approval proposes it, the marketer chooses.
  suggested: Suggested | null
}

// The second texts of a campaign, for an A/B test. Who gets which is written
// into the list of recipients before the approval.
export interface Second {
  kind: 'ab'
  texts: MessageText[]
  notes: Note[]
  // Why the two cannot be approved together; '' when they can.
  problem: string
  // A first text was changed since the second was written for it.
  stale: boolean
  // How many of the list get the first text, and how many the second.
  first: Channels
  other: Channels
}

// What the marketer does about the second texts, for the version on their screen.
export interface AskSecond {
  version: number
  do: 'write' | 'keep' | 'remove'
}

// What stands beside a text that is ready: what its words rest on, and how
// many earlier texts "Eskiye dön" can take back.
export interface Note {
  channel: Channel
  claims: Claim[]
  earlier: number
}

// Something a text says that has to come from the marketer (a discount, a
// date, a condition), and the marketer's words it rests on. The server finds
// both; the screen only finds the place: `after` letters of the text follow
// the words, whatever name is in the greeting.
export interface Claim {
  in: 'subject' | 'body'
  words: string
  after: number
  from: Ground[]
}

// Words of the brief (answer 0) or of an answer, counted from 1; `before`
// letters of it stand before them.
export interface Ground {
  answer: number
  before: number
  words: string
}

// How the marketer wants a text to sound, for the version on their screen.
export interface Wish {
  version: number
  wish: string
}

// A moment for the sending that the server read in the brief.
export interface Suggested {
  // As `Approval.at`: "2027-01-01T09:00" on Istanbul's clock. '' when the
  // moment has passed or is too far away to propose: the approval still
  // asks when, and proposes nothing.
  at: string
  // The words of the brief it was read from.
  phrase: string
}

// The frozen list of recipients: what the marketer reads on the approval
// step and approves. Nobody who is not on it gets a message.
export interface Recipients {
  // When it was written down. A list older than a day is not approved.
  at: string
  sms: number
  email: number
  // Of them, the people another campaign already sent the same message to,
  // and when the last of those messages was written; zeros and null when
  // there are none, and after the approval.
  repeat: Channels
  repeat_at: string | null
  // The people of the list who did not have the same message before.
  fresh: Channels
  // What the marketer chose about them at the approval.
  choice: Repeat
  // After the approval: the people of the list who got no message after
  // all, by channel and reason.
  dropped: Drop[]
}

// What to do about people who already had the same message: not to them,
// or to them too; '' when there are none, or nothing is chosen yet.
export type Repeat = '' | 'skip' | 'send'

// How many people of the list got no message on a channel for one reason:
// one of ChannelText.blocked, 'left' (they no longer fit the rules) or
// 'repeat' (they had the same message before and it was not sent again).
export interface Drop {
  channel: Channel
  why: string
  n: number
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

// What the marketer approves: the version and the numbers of the list on
// their screen, and what to do about the people who already had the message.
export interface Approval {
  version: number
  sms: number
  email: number
  repeat: Repeat
  // `later` says the sending starts at `at` and not now. `at` is a moment
  // on Istanbul's clock, as an <input type="datetime-local"> writes it
  // ("2027-01-01T09:00"), that has not come yet; '' without `later`.
  later: boolean
  at: string
}

// The brief of a campaign written anew, for the version on the screen.
export interface Rebrief {
  version: number
  brief: string
}

// The version of the campaign on the screen of whoever asks.
export interface Seen {
  version: number
}

// A text the marketer is writing, not stored yet.
export interface Draft {
  subject: string
  body: string
}

// How two customers would get a draft, one with a name and one without,
// and what the check would say of it. The server puts the name in.
export interface Preview {
  subject_named: string
  subject_nameless: string
  body_named: string
  body_nameless: string
  footer: string
  findings: Finding[]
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
  // 204: done, with nothing to show for it. Any other answer without JSON is none.
  if (answer === null && response.status !== 204) throw new Error(NO_ANSWER)
  return answer as T
}

export const getApp = () => ask<AppInfo>('/api/app')
export const listCampaigns = () => ask<Summary[]>('/api/campaigns')
export const getCampaign = (id: number) => ask<Campaign>(`/api/campaigns/${id}`)
export const createCampaign = (campaign: NewCampaign) => ask<Created>('/api/campaigns', campaign)
// A request that changes a campaign answers with its new view; or with
// nothing (null) when the change was made and only the reading of the new
// view failed on the server. That is not a failure: the live view brings it.
export const approveCampaign = (id: number, approval: Approval) =>
  ask<Campaign | null>(`/api/campaigns/${id}/approve`, approval)
// Takes back the approval of a campaign that waits for its hour: it waits
// for approval again, with nothing sent.
export const unschedule = (id: number, version: number) =>
  ask<Campaign | null>(`/api/campaigns/${id}/unschedule`, { version } satisfies Seen)
// Writes the brief of a campaign anew: the same campaign is read from the start.
export const changeBrief = (id: number, rebrief: Rebrief) => ask<Campaign | null>(`/api/campaigns/${id}/brief`, rebrief)
export const say = (id: number, said: Said) => ask<Campaign | null>(`/api/campaigns/${id}/say`, said)
// Stores a text the marketer wrote, or their acceptance of a finding.
export const changeText = (id: number, key: TextKey, edit: Edit) =>
  ask<Campaign | null>(`/api/campaigns/${id}/texts/${key}`, edit)
// A draft as two customers would get it. Nothing is stored.
export const previewText = (id: number, key: TextKey, draft: Draft) =>
  ask<Preview>(`/api/campaigns/${id}/texts/${key}/preview`, draft)
// Changes one text at a wish; answers when the model has. A wish that
// changed nothing throws the reason, and the text is as it was.
export const reviseText = (id: number, key: TextKey, wish: Wish) =>
  ask<Campaign | null>(`/api/campaigns/${id}/texts/${key}/revise`, wish)
// Puts back the text that stood before the last revision.
export const backText = (id: number, key: TextKey, version: number) =>
  ask<Campaign | null>(`/api/campaigns/${id}/texts/${key}/back`, { version } satisfies Seen)
// Writes the second texts, keeps them beside a changed first one, or removes them.
export const askSecond = (id: number, ask_: AskSecond) => ask<Campaign | null>(`/api/campaigns/${id}/second`, ask_)
export const getPeople = () => ask<People>('/api/people')
export const getPersonTexts = (id: number, person: number) => ask<PersonTexts>(`/api/campaigns/${id}/people/${person}`)
// Asks for the texts of a campaign whose audience is known, for the version
// on the screen. Asking again changes nothing.
export const startWriting = (id: number, version: number) => ask<Campaign | null>(`/api/campaigns/${id}/write`, { version } satisfies Seen)
export const getVerdicts = (id: number) => ask<Verdict[]>(`/api/campaigns/${id}/people`)
export const eventsPath = (id: number) => `/api/campaigns/${id}/events`
// Stops the sending for good; the answer is the new view.
export const stopCampaign = (id: number) => ask<Campaign | null>(`/api/campaigns/${id}/stop`, {})
// Asks the sending service's own ledger; fails with a sentence when it does not answer.
export const getProof = (id: number) => ask<Proof>(`/api/campaigns/${id}/proof`)
// Two trials with a made-up customer of the seed: they change that customer's record.
export const withdrawConsent = (person: number, channel: Channel) => ask<null>(`/api/people/${person}/consents/${channel}/withdraw`, {})
export const markBought = (id: number, person: number) => ask<null>(`/api/campaigns/${id}/people/${person}/bought`, {})
