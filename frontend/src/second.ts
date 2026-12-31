import { reactive } from 'vue'
import type { Campaign, Channel, Channels, MessageText } from './api'
import { count } from './campaign'

// A campaign may have a second text on each channel (an A/B test). What the
// screen says about the two together is worked out here; who gets which, and
// whether the two may be approved, is the server's word.

// Every text of the campaign: the first ones, then the second ones.
export const textsOf = (campaign: Pick<Campaign, 'texts' | 'second'>): MessageText[] => [...campaign.texts, ...(campaign.second?.texts ?? [])]

// How many people of the list a text goes to: "148 SMS, 139 e-posta".
export const shareLine = (n: Channels): string =>
  [n.sms > 0 ? `${count(n.sms)} SMS` : '', n.email > 0 ? `${count(n.email)} e-posta` : ''].filter(Boolean).join(', ') || 'kimseye gitmiyor'

// The two halves of one channel, on the approval step: of the list before the
// approval, of the messages that were written after it. The halves of the
// list become smaller when the marketer leaves out who had the same message.
export function halvesLine(campaign: Pick<Campaign, 'second' | 'sending' | 'list'>, channel: Channel): string {
  const { first, other } = campaign.second!
  if (campaign.sending) return `${count(first[channel])} kişiye A, ${count(other[channel])} kişiye B yazıldı.`
  const had = (campaign.list?.repeat[channel] ?? 0) > 0 ? ' Daha önce alanlara göndermezsen azalır.' : ''
  return `Listenin ${count(first[channel])} kişisi A, ${count(other[channel])} kişisi B alacak.${had}`
}

// What this test does not tell. Nothing is measured after a message was
// handed over, so no text is ever called the better one.
export const NO_WINNER = 'Hangisi daha iyi, söyleyemeyiz: mesajın açılıp açılmadığını ölçmüyoruz.'

// Which second texts were on the screen in this tab: the campaign is not
// approved with one that was never shown.
const read = reactive(new Set<string>())
const keyOf = (campaign: Pick<Campaign, 'id' | 'second'>): string =>
  JSON.stringify([campaign.id, ...(campaign.second?.texts ?? []).map((one) => [one.subject, one.body])])
export const markRead = (campaign: Pick<Campaign, 'id' | 'second'>) => void read.add(keyOf(campaign))
export const unread = (campaign: Pick<Campaign, 'id' | 'second'>): boolean => campaign.second !== null && !read.has(keyOf(campaign))

// The model is writing a second text because this tab asked for it. The
// request takes seconds and the view says nothing of it meanwhile: a
// campaign approved in those seconds would go with one text and nobody
// would say so. It is kept here, outside the step that asked, so that the
// approval step holds too, and so that it ends when the request ends also
// after the marketer left the step.
const asked = reactive(new Set<number>())
export const writingSecond = (campaign: number): boolean => asked.has(campaign)
export const setWritingSecond = (campaign: number, on: boolean) => void (on ? asked.add(campaign) : asked.delete(campaign))
