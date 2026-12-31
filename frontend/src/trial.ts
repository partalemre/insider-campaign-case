// The two trials with a chosen person: they withdraw their consent, or they
// buy something. Both change the record of a made-up customer, and these
// functions say what the change means for the campaign on the screen. What
// happens is decided by the server: they only word its verdict, and once a
// message was held back or went out, the sentence follows its state.
import type { Campaign, Channel, MessageState, Verdict } from './api'
import { CHANNELS, channelName, stateLabel } from './campaign'
import { isStopping } from './live'
import type { StepName } from './steps'

export type Trial = 'withdrawn' | 'bought'

export const trialLabel: Record<Trial, string> = { withdrawn: 'İznini geri çek', bought: 'Satın almış say' }
export const TRIAL_NOTE = 'Bu bir deneme: uydurma bir örnek müşterinin kaydını kalıcı olarak değiştirir.'
export const TRIAL_HINT = 'Denemek için bir nokta seç: o örnek müşterinin iznini geri çekebilir ya da onu satın almış sayabilirsin.'
export const UNREAD = 'Kayıt değişti, ama kişinin son durumu okunamadı.'

// The steps the trials are offered on: from the approval on.
export const mayTry = (step: StepName) => step === 'onay' || step === 'gonderim'

const waits = (state: MessageState) => state === 'queued' || state === 'retrying'

// What becomes of one message.
function messageLine(trial: Trial, channel: Channel, state: MessageState, stopping: boolean): string {
  const name = channelName[channel]
  if (state === '') return `${name}: Bu kampanyada ona yazılmadı.`
  if (state === 'sent') return `${name}: Bu mesaj gitmişti; ${trial === 'bought' ? 'satın almayanlara yazılan ' : ''}sonrakiler gitmez.`
  if (!waits(state) || stopping) return `${name}: ${stateLabel(state, stopping)}.`
  // A message that was tried may have been taken without our knowing it.
  const tried = state === 'retrying' ? 'Denendi' : 'Henüz gitmedi'
  if (trial === 'bought') return `${name}: ${tried}; sırası gelince yeniden bakılacak.`
  return `${name}: ${tried}; ${state === 'retrying' ? 'gönderim servisi almadıysa' : 'sırası gelince'} gönderilmeyecek.`
}

// What a trial means for this campaign, in sentences.
export function trialLines(trial: Trial, campaign: Pick<Campaign, 'status' | 'rules' | 'sending'>, verdict: Verdict): string[] {
  const { rules, sending } = campaign
  const gone = 'Onayladığında bu kişiye mesaj gitmez; listedeyse düşer ve nedeni yazılır.'
  const lines = () => CHANNELS.map((channel) => messageLine(trial, channel, verdict[channel], isStopping(campaign)))
  if (trial === 'withdrawn') return sending ? lines() : [gone]

  // The approval asks every rule again. The last look before a message asks
  // only for "did not buy", and a view does not say which rule is one: so
  // the rule is quoted, and the condition stays in the sentence.
  const broken = verdict.failed.map((n) => rules[n - 1]!).find((rule) => !sending || rule.about === 'order')
  if (!broken) {
    return [
      rules.some((rule) => rule.scope === 'audience' && rule.about === 'order')
        ? 'Bu alışveriş kampanyanın sipariş kuralını bozmadı; mesajını etkilemez.'
        : 'Bu kampanya satın almayanları aramıyor; alışveriş mesajını etkilemez.',
    ]
  }
  const unfit = `Artık “${broken.reading}” kuralına uymuyor.`
  if (!sending) return [unfit, gone]
  const some = CHANNELS.some((channel) => waits(verdict[channel])) && !isStopping(campaign)
  return [unfit, ...(some ? ['Kampanya satın almayanları arıyorsa sırası gelen mesaj gitmez.'] : []), ...lines()]
}
