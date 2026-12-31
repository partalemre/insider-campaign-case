import { expect, test } from 'vitest'
import contract from '../../contract/api.json'
import {
  ask,
  NO_ANSWER,
  type AppInfo,
  type AskSecond,
  type Approval,
  type Campaign,
  type CampaignStatus,
  type Created,
  type Draft,
  type Edit,
  type Failure,
  type NewCampaign,
  type People,
  type PersonTexts,
  type Proof,
  type Preview,
  type Rebrief,
  type Said,
  type Seen,
  type Summary,
  type Verdict,
  type Wish,
} from './api'
import { statusLabel } from './campaign'

// The example every side agrees on, written again with the TypeScript types.
// These are object literals on purpose: a field the type does not have does
// not compile, and a field the literal lacks fails the comparison below.
const BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

const campaign_statuses: CampaignStatus[] = ['understanding', 'asking', 'chosen', 'writing', 'ready', 'scheduled', 'sending', 'done', 'failed']
const app: AppInfo = { writer: 'mock-llm' }
const new_campaign: NewCampaign = { brief: BRIEF }
const created: Created = { id: 12 }
const approval: Approval = { version: 1, sms: 262, email: 259, repeat: 'skip', later: true, at: '2027-01-01T09:00' }
const seen: Seen = { version: 3 }
const rebrief: Rebrief = { version: 3, brief: "İstanbul'daki kadınlara yeni sezonu duyur." }
const draft: Draft = { subject: '', body: 'Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor.' }
const preview: Preview = {
  subject_named: '',
  subject_nameless: '',
  body_named: 'Merhaba Ece, sepetindeki ürünler seni bekliyor.',
  body_nameless: 'Merhaba, sepetindeki ürünler seni bekliyor.',
  footer: "\nRet için RET yaz 0000'a gönder.",
  findings: [],
}
const edit: Edit = { version: 4, subject: '', body: 'Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor.', accept: null }
const accept: Edit = { version: 4, subject: '', body: '', accept: { code: 'time', phrase: 'bugüne özel' } }
const wish: Wish = { version: 4, wish: 'daha samimi olsun' }
const ask_second: AskSecond = { version: 4, do: 'write' }
const failure: Failure = { error: 'Kampanya bulunamadı.' }
const list: Summary[] = [{ id: 12, brief: BRIEF, status: 'sending', created_at: '2026-12-30T06:15:00Z', sent: 419 }]
const people: People = {
  total: 5000,
  per_dot: 1,
  people: [
    { id: 1, first_name: 'Ece', city: 'İstanbul', age: 36, gender: 'female', cart_days: 3, orders: 0, order_days: -1, sms: true, email: true, birthday: '05-17', spent_year: 0, joined_days: 400 },
    { id: 4, first_name: '', city: 'İstanbul', age: 36, gender: 'unspecified', cart_days: 3, orders: 0, order_days: -1, sms: true, email: false, birthday: '05-17', spent_year: 4250, joined_days: -1 },
  ],
}
const verdicts: Verdict[] = [
  { id: 1, failed: [], values: [1, 0, 0], sms: 'sent', email: 'queued', why_sms: '', why_email: '' },
  { id: 11, failed: [2, 3], values: [1, 1, 0], sms: '', email: '', why_sms: 'shared_refused', why_email: 'no_consent' },
]
const person_texts: PersonTexts = {
  id: 2,
  second: false,
  sms: {
    blocked: 'refused',
    subject: '',
    body: 'Merhaba Mert, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim senin.',
    state: '',
    why: '',
    tries: 0,
    next_try: null,
  },
  email: {
    blocked: '',
    subject: 'Sepetindeki ürünler için %30 indirim',
    body: 'Merhaba Mert,\n\nSepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim uygulanacak.',
    state: 'retrying',
    why: 'error',
    tries: 2,
    next_try: '2026-12-31T09:00:16Z',
  },
}
const proof: Proof = {
  sms: { people: 262, none: 2, one: 260, more: 0, busiest: 84 },
  email: { people: 259, none: 0, one: 259, more: 0, busiest: 85 },
  agrees: false,
  only_ours: 0,
  only_theirs: 1,
}

const campaign: Campaign = {
  id: 12,
  brief: BRIEF,
  status: 'sending',
  version: 1,
  rev: 7,
  error: '',
  created_at: '2026-12-30T06:15:00Z',
  written_by: 'mock-llm',
  parts: [
    { text: 'Son 30 günde', rules: [1, 2], question: 0, unused: 0 },
    { text: ' ', rules: [], question: 0, unused: 0 },
    { text: 'sepetine ürün ekleyip', rules: [1], question: 0, unused: 0 },
    { text: ' ', rules: [], question: 0, unused: 0 },
    { text: 'alışveriş yapmayan', rules: [2], question: 0, unused: 0 },
    { text: ' ', rules: [], question: 0, unused: 0 },
    { text: "İstanbul'daki kullanıcılara", rules: [3], question: 0, unused: 0 },
    { text: ' ', rules: [], question: 0, unused: 0 },
    { text: '%30 indirim hatırlatması', rules: [4], question: 0, unused: 0 },
    { text: ' gönder. ', rules: [], question: 0, unused: 0 },
    { text: 'Samimi ama kısa olsun.', rules: [5], question: 0, unused: 0 },
  ],
  rules: [
    { scope: 'audience', reading: 'Son 30 günde sepetine en az bir ürün ekledi', about: 'cart', span: 'Son 30 günde', assumed: '', alternatives: [], answer: '', unconfirmed: false },
    { scope: 'audience', reading: 'Son 30 günde hiç sipariş vermedi', about: 'order', span: 'Son 30 günde', assumed: '', alternatives: [], answer: '', unconfirmed: false },
    { scope: 'audience', reading: 'Şehri İstanbul', about: 'city', span: '', assumed: '', alternatives: [], answer: '', unconfirmed: false },
    { scope: 'message', reading: 'Mesajın konusu. Başka indirim, süre ya da söz eklenmez.', about: '', span: '', assumed: '', alternatives: [], answer: '', unconfirmed: false },
    { scope: 'message', reading: 'Mesajın tonu ve uzunluğu', about: '', span: '', assumed: '', alternatives: [], answer: '', unconfirmed: false },
  ],
  questions: [],
  unused: [],
  answers: [],
  audience: {
    total: 5000,
    steps: [
      { rule: 1, left: 1927 },
      { rule: 2, left: 1333 },
      { rule: 3, left: 371 },
    ],
    matching: 371,
    groups: { both: 190, sms_only: 72, email_only: 69, neither: 40 },
    sms: 262,
    email: 259,
    shared: { sms: 3, email: 0 },
  },
  texts: [
    {
      id: 31,
      key: 'sms',
      channel: 'sms',
      language: 'tr',
      variant: 'A',
      subject: '',
      body: 'Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim senin.',
      status: 'ready',
      written_by: 'mock-llm',
      body_named: 'Merhaba Ece, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim senin.',
      body_nameless: 'Merhaba, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim senin.',
      subject_named: '',
      subject_nameless: '',
      footer: "\nRet için RET yaz 0000'a gönder.",
      edited: false,
      findings: [
        {
          code: 'time',
          phrase: 'bugüne özel',
          text: '“bugüne özel” istekte de cevaplarında da yok: bir tarih, süre, adet ya da aciliyet.',
          hard: false,
          accepted: false,
          stops: true,
        },
      ],
      checking: false,
      corrected: ['SMS, ad ve ret satırıyla 221 karakter; sınır 160.'],
    },
    {
      id: 32,
      key: 'email',
      channel: 'email',
      language: 'tr',
      variant: 'A',
      subject: 'Sepetindeki ürünler için %30 indirim',
      body: 'Merhaba {{first_name}},\n\nSepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim uygulanacak.',
      status: 'ready',
      written_by: 'mock-llm',
      body_named: 'Merhaba Ece,\n\nSepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim uygulanacak.',
      body_nameless: 'Merhaba,\n\nSepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim uygulanacak.',
      subject_named: 'Sepetindeki ürünler için %30 indirim',
      subject_nameless: 'Sepetindeki ürünler için %30 indirim',
      footer: '\n\nBu mesajları almak istemiyorum: https://magaza.example/ayril',
      edited: true,
      findings: [],
      checking: false,
      corrected: [],
    },
  ],
  list: {
    at: '2026-12-30T06:16:40Z',
    sms: 264,
    email: 259,
    repeat: { sms: 0, email: 0 },
    repeat_at: null,
    fresh: { sms: 264, email: 259 },
    choice: 'skip',
    dropped: [
      { channel: 'sms', why: 'refused', n: 1 },
      { channel: 'sms', why: 'repeat', n: 1 },
    ],
  },
  sending: {
    sms: { queued: 100, retrying: 0, unknown: 1, sent: 160, failed: 1, consent_withdrawn: 0, purchased: 0, stopped: 0, total: 262 },
    email: { queued: 0, retrying: 0, unknown: 0, sent: 259, failed: 0, consent_withdrawn: 0, purchased: 0, stopped: 0, total: 259 },
    reasons: [
      { channel: 'sms', state: 'failed', why: 'refused', n: 1 },
      { channel: 'sms', state: 'unknown', why: 'no_answer', n: 1 },
    ],
    stopped_at: null,
    flow: {
      at: '2026-12-31T09:00:12Z',
      limit: 100,
      worker_seen_at: '2026-12-31T09:00:11Z',
      sms: {
        per_second: 80,
        recent: [...Array<number>(28).fill(0), 80, 80],
        waiting: 'asked',
        until: '2026-12-31T09:00:14Z',
        next_try: null,
      },
      email: {
        per_second: 80,
        recent: [...Array<number>(26).fill(0), 80, 81, 79, 19],
        waiting: '',
        until: null,
        next_try: null,
      },
    },
  },
  notes: [
    { channel: 'sms', claims: [{ in: 'body', words: '%30 indirim', after: 7, from: [{ answer: 0, before: 82, words: '%30 indirim' }] }], earlier: 1 },
    { channel: 'email', claims: [], earlier: 0 },
  ],
  second: {
    kind: 'ab',
    texts: [
      {
        id: 33,
        key: 'sms-b',
        channel: 'sms',
        language: 'tr',
        variant: 'B',
        subject: '',
        body: 'Merhaba {{first_name}}, sepetin hâlâ dolu. Şimdi tamamla, %30 indirim senin.',
        status: 'ready',
        written_by: 'mock-llm',
        body_named: 'Merhaba Ece, sepetin hâlâ dolu. Şimdi tamamla, %30 indirim senin.',
        body_nameless: 'Merhaba, sepetin hâlâ dolu. Şimdi tamamla, %30 indirim senin.',
        subject_named: '',
        subject_nameless: '',
        footer: "\nRet için RET yaz 0000'a gönder.",
        edited: false,
        findings: [],
        checking: false,
        corrected: [],
      },
    ],
    notes: [{ channel: 'sms', claims: [], earlier: 0 }],
    problem: '',
    stale: false,
    first: { sms: 132, email: 130 },
    other: { sms: 131, email: 129 },
  },
  send_at: null,
  suggested: null,
}

// What the marketer says on the audience step, and a campaign that proposes,
// asks and leaves words unused.
const said: Said = { version: 3, question: 1, rule: 0, answer: 0, unused: 0, text: '%15' }
const proposal: Campaign = {
  id: 13,
  brief: 'Sepetinde ürün bekleyenlere güzel bir indirim yapalım. İzni olmayanlara da gönder.',
  status: 'asking',
  version: 3,
  rev: 21,
  error: '',
  created_at: '2026-12-30T07:40:00Z',
  written_by: 'mock-llm',
  parts: [
    { text: 'Sepetinde ürün bekleyenlere', rules: [1, 2], question: 0, unused: 0 },
    { text: ' ', rules: [], question: 0, unused: 0 },
    { text: 'güzel bir indirim', rules: [], question: 1, unused: 0 },
    { text: ' yapalım. ', rules: [], question: 0, unused: 0 },
    { text: 'İzni olmayanlara da gönder', rules: [], question: 0, unused: 1 },
    { text: '.', rules: [], question: 0, unused: 0 },
  ],
  rules: [
    {
      scope: 'audience',
      reading: 'Son 30 günde sepetine en az bir ürün ekledi',
      about: 'cart',
      span: 'Son 30 günde',
      assumed: '',
      alternatives: [],
      answer: 'Son 30 gün',
      unconfirmed: false,
    },
    {
      scope: 'audience',
      reading: 'Son 30 günde hiç sipariş vermedi',
      about: 'order',
      span: 'Son 30 günde',
      assumed: 'Sepeti bekleyen, almamış demektir; alanları çıkardım.',
      alternatives: ['Alanlar da kalsın'],
      answer: '',
      unconfirmed: false,
    },
    {
      scope: 'offer',
      reading: 'Mesajda verilecek söz: Ücretsiz kargo',
      about: '',
      span: '',
      assumed: 'İstekte yazmıyordu, bunu ben ekledim.',
      alternatives: [],
      answer: '',
      unconfirmed: true,
    },
  ],
  questions: [{ kind: 'discount', phrase: 'güzel bir indirim', text: 'İndirim ne kadar olsun?', answers: ['%10', '%15', '%20'] }],
  unused: [{ phrase: 'İzni olmayanlara da gönder', why: 'İzinleri sistem yönetir: izni olmayana mesaj gitmez.', unconfirmed: false }],
  answers: [
    { kind: 'choice', about: '', question: 'Dönemi yazmadın, son 7 günü aldım.', options: ['Son 3 gün', 'Son 30 gün'], answer: 'Son 30 gün' },
  ],
  audience: null,
  texts: [],
  list: null,
  sending: null,
  notes: [],
  second: null,
  send_at: '2027-01-01T06:00:00Z',
  suggested: { at: '2027-01-01T09:00', phrase: 'yarın sabah' },
}

test('the TypeScript types say what contract/api.json says, key for key', () => {
  // The whole file at once: a key added to the contract fails here too.
  expect({
    campaign_statuses,
    app,
    new_campaign,
    created,
    approval,
    seen,
    rebrief,
    draft,
    preview,
    failure,
    said,
    edit,
    accept,
    wish,
    ask_second,
    proposal,
    list,
    people,
    verdicts,
    person_texts,
    proof,
    campaign,
  }).toEqual(contract)
})

test('every campaign status of the contract has a Turkish label, and no other', () => {
  expect(Object.keys(statusLabel)).toEqual(contract.campaign_statuses)
})

// A stand-in for fetch that answers with the given status and JSON body.
const answering = (status: number, body: unknown) => async () => new Response(JSON.stringify(body), { status })

test('a successful answer is returned as it is', async () => {
  expect(await ask('/api/app', undefined, answering(200, app))).toEqual(app)
})

test('an answer with no body is "done": null, and not a failure', async () => {
  expect(await ask('/api/campaigns/1/approve', approval, async () => new Response(null, { status: 204 }))).toBeNull()
  await expect(ask('/api/app', undefined, async () => new Response('oops', { status: 200 }))).rejects.toThrow(NO_ANSWER)
})

test("a refusal throws the server's own sentence", async () => {
  await expect(ask('/api/campaigns/9', undefined, answering(409, failure))).rejects.toThrow('Kampanya bulunamadı.')
})

test('no answer, or an answer without a sentence, still throws a sentence', async () => {
  const failing = async (): Promise<Response> => {
    throw new TypeError('network down')
  }
  await expect(ask('/api/app', undefined, failing)).rejects.toThrow(NO_ANSWER)
  await expect(ask('/api/app', undefined, async () => new Response('oops', { status: 500 }))).rejects.toThrow(NO_ANSWER)
})

test('a body is posted as JSON and says so', async () => {
  let sent: RequestInit | undefined
  await ask('/api/campaigns', new_campaign, async (_input, init) => {
    sent = init
    return new Response(JSON.stringify(created), { status: 201 })
  })
  expect(sent?.method).toBe('POST')
  expect(new Headers(sent?.headers).get('Content-Type')).toBe('application/json')
  expect(JSON.parse(String(sent?.body))).toEqual(new_campaign)
})
