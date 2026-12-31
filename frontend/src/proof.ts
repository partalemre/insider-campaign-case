// The proof card: how many people got how many messages, as the sending
// service's own record has it. Every number here comes from that record; the
// app's own record is only set beside it.
import type { Channel, Proof } from './api'
import { CHANNELS, count } from './campaign'

// The most messages the sending service takes of one channel in one second.
// While a campaign is being sent the server says it (Flow.limit); a finished
// campaign has no flow.
export const LIMIT = 100

export const PROOF_SOURCE =
  'Bu sayılar bu uygulamanın değil, gönderim servisinin kendi kayıt defterinden. Kişiler, onayladığında mesaj yazılanlardır.'

export interface ProofRow {
  channel: Channel
  people: string
  none: string
  one: string
  more: string
  busiest: string
}

// One row for each channel a message was written for.
export const proofRows = (proof: Proof): ProofRow[] =>
  CHANNELS.filter((channel) => proof[channel].people > 0).map((channel) => {
    const { people, none, one, more, busiest } = proof[channel]
    return {
      channel,
      people: `${count(people)} kişi`,
      none: count(none),
      one: count(one),
      more: count(more),
      busiest: `${count(busiest)} (sınır ${count(LIMIT)}${busiest > LIMIT ? ', aşıldı' : ''})`,
    }
  })

// Whether anybody got a message twice, in a sentence.
export function twiceLine(proof: Proof): string {
  const twice = CHANNELS.filter((channel) => proof[channel].more > 0).map(
    (channel) => `${count(proof[channel].more)} kişi ${channel === 'sms' ? 'birden çok SMS' : 'birden çok e-posta'}`,
  )
  return twice.length === 0 ? 'Kimse aynı kanaldan iki mesaj almadı.' : `Dikkat: ${twice.join(', ')} aldı. Bu olmamalıydı.`
}

// Whether the two records say the same, and where they do not.
export function agreeLine(proof: Proof): string {
  if (proof.agrees) return 'Uygulamanın kaydı da aynısını söylüyor.'
  return (
    'İki kayıt tutmuyor. ' +
    `Bizim “Gönderildi” dediğimiz ${count(proof.only_ours)} mesaj servisin defterinde yok; ` +
    `defterde olan ${count(proof.only_theirs)} mesaja biz “Gönderildi” demiyoruz.`
  )
}
