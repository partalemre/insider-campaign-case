import { expect, test } from 'vitest'
import type { Campaign, Recipients } from './api'
import { canSkip, dayOf, droppedLines, droppedNote, goes, goesLine, mustChoose, repeatNote } from './approval'
import { headlineOf } from './crowd'

const list: Recipients = {
  at: '2026-12-30T09:00:00Z',
  sms: 295,
  email: 278,
  repeat: { sms: 0, email: 0 },
  repeat_at: null,
  fresh: { sms: 295, email: 278 },
  choice: '',
  dropped: [],
}
const now = new Date('2026-12-31T08:00:00+03:00')

test('beside the button stands how many SMS and how many e-mails go out, from the list', () => {
  expect(goes(null, '')).toBeNull()
  expect(goesLine(goes(list, '')!)).toBe('295 SMS ve 278 e-posta gidecek')
  expect(goesLine({ sms: 1295, email: 0 })).toBe('1.295 SMS gidecek')
  expect(goesLine({ sms: 0, email: 3 })).toBe('3 e-posta gidecek')
  expect(goesLine({ sms: 0, email: 0 })).toBe('Gönderilecek mesaj kalmıyor')
})

test('people who had the same message are named with the day, and the numbers follow the choice', () => {
  expect(repeatNote(list, now)).toBe('')
  expect(mustChoose(list, '')).toBe(false)
  const again: Recipients = { ...list, repeat: { sms: 295, email: 100 }, repeat_at: '2026-12-30T10:00:00+03:00', fresh: { sms: 0, email: 178 } }
  expect(repeatNote(again, now)).toBe("Bu listeden 295 kişi aynı SMS'i, 100 kişi aynı e-postayı başka bir kampanyayla daha önce aldı; en son dün.")
  expect(repeatNote({ ...again, repeat: { sms: 0, email: 100 } }, now)).toBe(
    'Bu listeden 100 kişi aynı e-postayı başka bir kampanyayla daha önce aldı; en son dün.',
  )
  // Nothing is chosen beforehand: the approval waits for the choice.
  expect(mustChoose(again, '')).toBe(true)
  expect(mustChoose(again, 'skip')).toBe(false)
  expect(goes(again, 'send')).toEqual({ sms: 295, email: 278 })
  expect(goes(again, 'skip')).toEqual({ sms: 0, email: 178 })
  expect(goesLine(goes(again, 'skip')!)).toBe('178 e-posta gidecek')
  // "Not to them" when that is everybody leaves nobody: the screen says so
  // and does not offer it.
  expect(canSkip(again)).toBe(true)
  expect(canSkip({ ...again, fresh: { sms: 0, email: 0 } })).toBe(false)
})

test('the big number of the approval step is the number of the list, as on the button', () => {
  // Somebody withdrew a consent since the list was frozen: today 572 would
  // get a message, the list that is approved has 573.
  const waiting = { status: 'ready', audience: { matching: 426, sms: 294, email: 278 }, list, sending: null } as unknown as Campaign
  expect(headlineOf('onay', waiting, 5000, null)).toEqual({ n: 573, text: 'mesaj listede' })
  expect(headlineOf('onay', { ...waiting, list: null }, 5000, null)).toEqual({ n: 572, text: 'mesaj gidecek' })
})

test('a day is said as people say it', () => {
  expect(dayOf('2026-12-31T00:30:00+03:00', now)).toBe('bugün')
  expect(dayOf('2026-12-30T23:59:00+03:00', now)).toBe('dün')
  expect(dayOf('2026-12-24T08:00:00+03:00', now)).toBe('7 gün önce')
})

test('everybody who fell out of the approved list is counted with the reason', () => {
  expect(droppedNote({ list })).toBe('')
  const dropped = [
    { channel: 'sms' as const, why: 'refused', n: 2 },
    { channel: 'email' as const, why: 'left', n: 1 },
    { channel: 'email' as const, why: 'repeat', n: 100 },
    { channel: 'sms' as const, why: 'no_address', n: 1 },
    { channel: 'sms' as const, why: 'something new', n: 1 },
  ]
  expect(droppedNote({ list: { ...list, dropped } })).toBe('Onayladığın listeden 105 mesaj gönderilmedi; listedeki öbür herkes etkilenmedi.')
  expect(droppedLines(dropped)).toEqual([
    '2 kişiye SMS gitmedi: iznini geri çekti.',
    '1 kişiye e-posta gitmedi: artık kurallara uymuyor.',
    '100 kişiye e-posta gitmedi: aynı mesajı daha önce almıştı; göndermemeyi seçtin.',
    '1 kişiye SMS gitmedi: telefon numarası artık kayıtlı değil.',
    '1 kişiye SMS gitmedi: şimdi gönderilemiyor.',
  ])
})
