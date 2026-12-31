// The five steps of the screen, as plain functions (decision 11): which step
// a campaign may be opened on, which one a reload shows, and what the row of
// steps at the top says.
import type { Campaign } from './api'
import { count } from './campaign'
import { waitingTitle } from './schedule'

// In the order the marketer goes through them. The names are also the last
// part of the screen's address.
export const STEPS = ['istek', 'kitle', 'mesajlar', 'onay', 'gonderim'] as const
export type StepName = (typeof STEPS)[number]

export const stepLabel: Record<StepName, string> = {
  istek: 'İstek',
  kitle: 'Kitle',
  mesajlar: 'Mesajlar',
  onay: 'Onay',
  gonderim: 'Gönderim',
}

// The hash is the address of the screen, so a reload shows the same thing
// again: empty for a new brief, #/kampanya/12/kitle for a step of campaign 12.
// Without a step the campaign opens where it is.
export const hashOf = (id: number, step?: StepName) => `#/kampanya/${id}${step ? `/${step}` : ''}`

export interface Address {
  campaign: number
  step: StepName | null
}

export function placeInHash(hash: string): Address | null {
  const found = /^#\/kampanya\/(\d+)(?:\/([a-z]+))?$/.exec(hash)
  if (!found) return null
  const step = STEPS.find((name) => name === found[2]) ?? null
  // A step that does not exist is no address at all.
  if (found[2] !== undefined && step === null) return null
  return { campaign: Number(found[1]), step }
}

type Where = Pick<Campaign, 'status' | 'audience'> & {
  texts?: Pick<Campaign['texts'][number], 'channel'>[]
  sending?: Pick<NonNullable<Campaign['sending']>, 'stopped_at'> | null
}

// The last step a campaign can be opened on. Nobody goes past "Kitle" while
// the audience is unknown or empty: there is nobody to write to.
// A campaign that waits for its hour stays on the approval, which can be
// taken back there, whatever became of its audience meanwhile.
export function furthest(campaign: Where): StepName {
  if (campaign.status === 'sending' || campaign.status === 'done') return 'gonderim'
  if (campaign.status === 'scheduled') return 'onay'
  if (!campaign.audience || campaign.audience.matching === 0) return 'kitle'
  if (campaign.status === 'ready') return 'onay'
  return campaign.status === 'writing' ? 'mesajlar' : 'kitle'
}

// Whether the brief, the answers and the texts can no longer be changed: the
// campaign is approved, and is being sent or waits for its hour.
export const isLocked = (campaign: Pick<Campaign, 'status' | 'sending'>) => campaign.sending !== null || campaign.status === 'scheduled'

// The step the screen shows: the one the address asks for when the campaign
// has got that far, otherwise the furthest one it has reached.
export function stepToShow(campaign: Where, asked: StepName | null): StepName {
  const last = furthest(campaign)
  return asked !== null && STEPS.indexOf(asked) <= STEPS.indexOf(last) ? asked : last
}

export interface StepView {
  name: StepName
  label: string
  // A few words under the label: what the step came to, or "şimdi".
  note: string
  state: 'done' | 'now' | 'ahead'
  // Whether the marketer can go there.
  open: boolean
}

// The row of steps. Without a campaign only the first step exists yet.
export function stepsOf(campaign: Where | null, current: StepName): StepView[] {
  const last = campaign ? STEPS.indexOf(furthest(campaign)) : 0
  const sent = campaign?.status === 'sending' || campaign?.status === 'done'
  const waits = campaign?.status === 'scheduled'
  const came: Record<StepName, string> = {
    istek: 'yazıldı',
    kitle: campaign?.audience ? `${count(campaign.audience.matching)} kişi` : '',
    // A campaign on one channel has one text.
    mesajlar: campaign?.texts?.length === 1 ? (campaign.texts[0]!.channel === 'sms' ? 'yalnız SMS' : 'yalnız e-posta') : 'SMS ve e-posta',
    onay: sent ? 'verildi' : waits ? 'saatini bekliyor' : '',
    // A sending the marketer stopped did not finish: it says so.
    gonderim: campaign?.sending?.stopped_at ? (campaign.status === 'done' ? 'durduruldu' : 'durduruluyor') : campaign?.status === 'done' ? 'bitti' : 'sürüyor',
  }
  return STEPS.map((name, i) => {
    const now = name === current
    const done = !now && (i < last || campaign?.status === 'done')
    return {
      name,
      label: stepLabel[name],
      note: now ? 'şimdi' : i < last || (i === last && (sent || waits)) ? came[name] : '',
      state: now ? 'now' : done ? 'done' : 'ahead',
      open: i <= last,
    }
  })
}

// The heading of a step: what the marketer is looking at, or is asked.
// `reading` says that the rules are being read one by one right now.
export function titleOf(
  step: StepName,
  campaign: Pick<Campaign, 'status' | 'audience' | 'texts' | 'send_at'> & Pick<Where, 'sending'>,
  reading: boolean,
  now = new Date(),
): string {
  const { status, audience } = campaign
  const sent = status === 'sending' || status === 'done'
  const waits = status === 'scheduled'
  switch (step) {
    case 'istek':
      return sent || waits ? 'İsteğin' : 'Kime, ne göndermek istiyorsun?'
    case 'kitle':
      if (status === 'understanding' || reading) return 'İsteğin okunuyor'
      if (status === 'asking') return 'Devam etmeden bir soru'
      // Also when the audience is known: the texts could not be written.
      if (status === 'failed') return 'Hazırlanamadı'
      if (audience?.matching === 0) return 'Bu isteğe uyan kimse yok'
      if (waits) return 'Bu kişilere gönderilecek'
      // A sending that was stopped did not reach all of them.
      if (sent && campaign.sending?.stopped_at) return 'Bu kişilere gönderilecekti'
      return sent ? 'Bu kişilere gönderildi' : 'Bu kişileri mi kastettin?'
    case 'mesajlar':
      if (sent) return 'Giden mesajlar'
      if (waits) return 'Gidecek mesajlar'
      // While a text is still being typed on the screen it is not there to be read.
      return !reading && campaign.texts.length > 0 && campaign.texts.every((text) => text.status === 'ready')
        ? 'Mesajları oku'
        : 'Mesajlar yazılıyor'
    case 'onay':
      if (sent) return 'Onay verildi'
      if (waits) return waitingTitle(campaign.send_at, now)
      return audience && audience.sms + audience.email === 0 ? 'Onaylanamıyor' : 'Son kontrol sende'
    case 'gonderim':
      return status === 'done' ? 'Gönderim bitti' : 'Mesajlar gidiyor'
  }
}
