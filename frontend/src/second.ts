import type { Campaign, Channels, MessageText, Second } from './api'
import { count } from './campaign'

// A campaign may have a second text on each channel (an A/B test). What the
// screen says about the two together is worked out here; who gets which, and
// whether the two may be approved, is the server's word.

// Every text of the campaign: the first ones, then the second ones.
export const textsOf = (campaign: Pick<Campaign, 'texts' | 'second'>): MessageText[] => [...campaign.texts, ...(campaign.second?.texts ?? [])]

// How many people of the list a text goes to: "148 SMS, 139 e-posta".
export const shareLine = (n: Channels): string =>
  [n.sms > 0 ? `${count(n.sms)} SMS` : '', n.email > 0 ? `${count(n.email)} e-posta` : ''].filter(Boolean).join(', ') || 'kimseye gitmiyor'

// The two halves of one channel, on the approval step. After the approval
// they are the messages that were written, not the people of the list.
export const halvesLine = (second: Second, channel: 'sms' | 'email', sent: boolean): string =>
  sent
    ? `${count(second.first[channel])} kişiye A, ${count(second.other[channel])} kişiye B yazıldı.`
    : `${count(second.first[channel])} kişiye A, ${count(second.other[channel])} kişiye B gidecek.`

// What this test does not tell. Nothing is measured after a message was
// handed over, so no text is ever called the better one.
export const NO_WINNER = 'Hangisinin daha iyi olduğunu söyleyemeyiz: mesajın açılıp açılmadığını ölçmüyoruz.'

// Which second texts were on the screen in this tab: the campaign does not
// go on to the approval with one that was never shown.
export const secondKey = (campaign: Pick<Campaign, 'id' | 'second'>): string =>
  JSON.stringify([campaign.id, ...(campaign.second?.texts ?? []).map((one) => [one.subject, one.body])])
