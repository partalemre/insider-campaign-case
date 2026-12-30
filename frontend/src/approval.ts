import type { Campaign, Channel, Drop, Recipients, Repeat } from './api'
import { count } from './campaign'

// The sentences of the approval step. The numbers are the server's: they are
// those of the frozen list, never worked out here.

// How many messages go out on each channel: everybody on the list, or, when
// the marketer chose not to send the same message twice, those who did not
// have it. Null while the campaign has no list.
export function goes(list: Recipients | null, choice: Repeat): { sms: number; email: number } | null {
  if (!list) return null
  return choice === 'skip' ? list.fresh : { sms: list.sms, email: list.email }
}

// What stands beside the approval button.
export function goesLine(n: { sms: number; email: number }): string {
  if (n.sms > 0 && n.email > 0) return `${count(n.sms)} SMS ve ${count(n.email)} e-posta gidecek`
  if (n.sms > 0) return `${count(n.sms)} SMS gidecek`
  if (n.email > 0) return `${count(n.email)} e-posta gidecek`
  return 'Gönderilecek mesaj kalmıyor'
}

// How long ago a day was, in days of Istanbul's calendar, as the server
// counts days.
const istanbul = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }) // 2026-12-31
export function dayOf(iso: string, now: Date): string {
  const day = (date: Date) => Date.parse(istanbul.format(date))
  const ago = Math.round((day(now) - day(new Date(iso))) / 86_400_000)
  return ago <= 0 ? 'bugün' : ago === 1 ? 'dün' : `${count(ago)} gün önce`
}

// The warning about people who already had the same message from another
// campaign; '' when nobody on the list did.
export function repeatNote(list: Recipients | null, now: Date): string {
  if (!list || list.repeat_at === null || list.repeat.sms + list.repeat.email === 0) return ''
  const had = [
    list.repeat.sms > 0 ? `${count(list.repeat.sms)} kişi aynı SMS'i` : '',
    list.repeat.email > 0 ? `${count(list.repeat.email)} kişi aynı e-postayı` : '',
  ].filter(Boolean)
  return `Bu listeden ${had.join(', ')} başka bir kampanyayla daha önce aldı; en son ${dayOf(list.repeat_at, now)}.`
}

// Whether "not to them" leaves anybody to send to.
export const canSkip = (list: Recipients) => list.fresh.sms + list.fresh.email > 0

// Whether the marketer still has to choose before the approval.
export const mustChoose = (list: Recipients | null, choice: Repeat) =>
  list !== null && list.repeat.sms + list.repeat.email > 0 && choice === ''

// Why somebody of the list got no message at the approval, as the end of a sentence.
const WHY: Record<string, (channel: Channel) => string> = {
  refused: () => 'iznini geri çekti',
  no_consent: () => 'izin kaydı artık yok',
  no_address: (channel) => (channel === 'sms' ? 'telefon numarası artık kayıtlı değil' : 'e-posta adresi artık kayıtlı değil'),
  shared_refused: (channel) => `aynı ${channel === 'sms' ? 'numarayı' : 'adresi'} kullanan biri istemiyor`,
  shared: (channel) => `aynı ${channel === 'sms' ? 'numara' : 'adres'} artık başka bir müşteriye gidiyor`,
  off: () => 'kampanya bu kanaldan gitmiyor',
  left: () => 'artık kurallara uymuyor',
  repeat: () => 'aynı mesajı daha önce almıştı; göndermemeyi seçtin',
}

// One line for every reason somebody of the approved list got no message.
export function droppedLines(dropped: Drop[]): string[] {
  return dropped.map(
    (drop) =>
      `${count(drop.n)} kişiye ${drop.channel === 'sms' ? 'SMS' : 'e-posta'} gitmedi: ${(WHY[drop.why] ?? (() => 'şimdi gönderilemiyor'))(drop.channel)}.`,
  )
}

// What the approval step says under its heading once the campaign was
// approved with people who fell out of the list; '' when everybody got theirs.
export function droppedNote(campaign: Pick<Campaign, 'list'>): string {
  const n = campaign.list?.dropped.reduce((sum, drop) => sum + drop.n, 0) ?? 0
  return n === 0 ? '' : `Onayladığın listeden ${count(n)} mesaj gönderilmedi; listedeki öbür herkes etkilenmedi.`
}
