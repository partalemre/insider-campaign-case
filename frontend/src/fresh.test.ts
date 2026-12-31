import { expect, test } from 'vitest'
import type { Campaign, Counts } from './api'
import { mayReplace } from './fresh'

const counts = (sent: number, queued: number): Counts => ({
  queued,
  retrying: 0,
  unknown: 0,
  sent,
  failed: 0,
  consent_withdrawn: 0,
  purchased: 0,
  stopped: 0,
  total: sent + queued,
})
const view = (id: number, rev: number, sent: number | null = null) =>
  ({ id, rev, sending: sent === null ? null : { sms: counts(sent, 10 - sent), email: counts(0, 0) } }) as Campaign

test('an older view never takes the place of a newer one, from wherever it arrives', () => {
  // The first view, and the view of another campaign, are simply taken.
  expect(mayReplace(null, view(1, 0))).toBe(true)
  expect(mayReplace(view(1, 9), view(2, 0))).toBe(true)
  // The answer to "write" says writing (rev 5); the stream then delivers a
  // view it read before that, still "chosen" (rev 4): not shown.
  expect(mayReplace(view(1, 5), view(1, 4))).toBe(false)
  expect(mayReplace(view(1, 4), view(1, 5))).toBe(true)
  // The same view again changes nothing and is harmless.
  expect(mayReplace(view(1, 5), view(1, 5))).toBe(true)
})

test('while messages go out the count of those that reached an end orders the views', () => {
  expect(mayReplace(view(1, 8, 4), view(1, 8, 3))).toBe(false)
  expect(mayReplace(view(1, 8, 3), view(1, 8, 4))).toBe(true)
  // The approval itself raised the number: the view before it is older,
  // whatever it counts.
  expect(mayReplace(view(1, 8, 0), view(1, 7))).toBe(false)
  expect(mayReplace(view(1, 7), view(1, 8, 0))).toBe(true)
})
