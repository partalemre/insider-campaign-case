import type { Campaign } from './api'

// Views of a campaign reach the screen from two sides: the live stream, and
// the answers to what the screen itself asked for. They can arrive out of
// order. A view that is older than the one on the screen is never shown:
// not its texts, not its state, not its numbers.

type Dated = Pick<Campaign, 'id' | 'rev' | 'sending'>

// The messages that have reached an end. While a campaign is being sent its
// row does not change with every message, so `rev` stands still; this count
// only ever grows, and tells two views of the same `rev` apart.
const settled = (view: Dated) =>
  view.sending === null
    ? -1
    : (['sms', 'email'] as const).reduce((sum, channel) => {
        const n = view.sending![channel]
        return sum + n.sent + n.failed + n.unknown + n.consent_withdrawn + n.purchased + n.stopped
      }, 0)

// Whether `next` may take the place of `now` on the screen: it is another
// campaign, or it is not older. A view as new as the one on the screen is
// taken: it is the same view, or one the database had no number for (who
// may be messaged today).
export function mayReplace(now: Dated | null, next: Dated): boolean {
  if (now === null || now.id !== next.id) return true
  return next.rev > now.rev || (next.rev === now.rev && settled(next) >= settled(now))
}
