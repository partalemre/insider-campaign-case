package send

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

// A channel (SMS or e-mail) is one row of the table channels, which every
// worker reads and writes: how fast it may send, and whether it is open.
//
// The rate. A request goes out only after the row gave it a moment
// (next_slot), and each one moves that moment one step on from the
// database's clock. Nothing is saved up while the channel is quiet, so in any
// second at most per_second + burst + 1 requests leave, also right after the
// clock jumped ahead. The provider may still see a few more in one of its
// seconds, because requests that left apart can arrive together: at most
// what is on its way at once. That is counted in the same row (flying) and
// kept at most_flying, 12, however many workers there are: 70 + 5 + 12 = 87
// of the 100 allowed. The places end by the clock, so that a dead worker
// keeps none; a clock that jumps ahead more than their ten seconds forgets
// the requests that are out, and as many again may leave. The room for
// that is kept too: 70 + 5 + 2 x 12 = 99, and the row's own check refuses
// settings that add up to more than 100.
//
// The pauses. The channel closes when the provider asks for it (429, or 503
// with Retry-After), when it refuses the app (401, 403), or when Trip
// requests in a row fail. After the pause one message at a time tries it;
// the first good answer opens it, a bad one closes it for longer.

// burst is how many steps a request may be ahead of its moment. Without it
// the time a worker needs to ask would be lost between every two requests.
const burst = 4

// The reasons a channel is closed, as the screen reads them.
const (
	asked      = "asked"       // the provider asked to wait
	down       = "down"        // it fails or cannot be reached
	refused    = "refused"     // 401 or 403
	retryAfter = "retry_after" // a Retry-After that cannot be followed
)

// leave is the answer of the gate to one message.
type leave struct {
	// granted: the request goes out now, and the try is counted.
	granted bool
	// held: the message is still this worker's.
	held bool
	// closed: the channel is paused, or another message is trying it.
	closed bool
	// wait is how long until the channel has a moment for a request.
	wait time.Duration
	// full: as many requests are on their way as may be at once.
	full bool
	// stopped: the sending of the message's campaign was stopped. No
	// request of it leaves any more.
	stopped bool
	// epoch and probe are what the result of the request is reported with.
	epoch int64
	probe bool
}

// gate is asked right before a request, in one statement: is the channel
// open, has it a moment and a place for this request, and is the message
// still this worker's, in a campaign that was not stopped? Only when all
// hold the try is counted, the message is marked as in doubt and written
// down as on its way, and it stays this worker's for another hold.
func (w *Worker) gate(ctx context.Context, m message) (l leave, err error) {
	var took bool
	err = w.DB.QueryRow(ctx, `WITH slot AS (
			UPDATE channels SET
				next_slot = greatest(next_slot, clock_timestamp()) + interval '1 second' / per_second,
				probe_until = CASE WHEN reason <> '' THEN clock_timestamp() + $5::interval END,
				flying = (SELECT coalesce(jsonb_object_agg(f.key, f.value), '{}') FROM jsonb_each_text(flying) f
					WHERE f.value::timestamptz > clock_timestamp()) || jsonb_build_object($2::text, clock_timestamp() + $5::interval)
			WHERE channel = $1
				AND (SELECT count(*) FROM jsonb_each_text(flying) f WHERE f.value::timestamptz > clock_timestamp()) < most_flying
				AND coalesce(paused_until <= clock_timestamp(), true)
				AND (reason = '' OR coalesce(probe_until <= clock_timestamp(), true))
				AND next_slot - $6::int * interval '1 second' / per_second <= clock_timestamp()
				AND EXISTS (SELECT 1 FROM messages m JOIN campaigns k ON k.id = m.campaign_id
					WHERE m.id = $2::uuid AND m.locked_by = $3::uuid AND m.status IN ('queued', 'retrying') AND k.stopped_at IS NULL)
			RETURNING epoch, reason <> '' AS probe
		), mine AS (
			UPDATE messages SET attempts = attempts + 1, doubt = true, locked_until = clock_timestamp() + $4::interval
			WHERE id = $2::uuid AND locked_by = $3::uuid AND status IN ('queued', 'retrying') AND EXISTS (SELECT 1 FROM slot)
			RETURNING 1
		)
		SELECT EXISTS (SELECT 1 FROM mine), coalesce((SELECT epoch FROM slot), 0), coalesce((SELECT probe FROM slot), false),
			EXISTS (SELECT 1 FROM messages WHERE id = $2::uuid AND locked_by = $3::uuid AND status IN ('queued', 'retrying')),
			coalesce(c.paused_until > clock_timestamp(), false) OR (c.reason <> '' AND coalesce(c.probe_until > clock_timestamp(), false)),
			greatest(c.next_slot - $6::int * interval '1 second' / c.per_second - clock_timestamp(), interval '0'),
			(SELECT count(*) FROM jsonb_each_text(c.flying) f WHERE f.value::timestamptz > clock_timestamp()) >= c.most_flying,
			EXISTS (SELECT 1 FROM messages m JOIN campaigns k ON k.id = m.campaign_id WHERE m.id = $2::uuid AND k.stopped_at IS NOT NULL),
			EXISTS (SELECT 1 FROM slot)
		FROM channels c WHERE c.channel = $1`,
		m.channel, m.id, w.name, w.Hold, 2*w.Timeout, burst).Scan(&l.granted, &l.epoch, &l.probe, &l.held, &l.closed, &l.wait, &l.full, &l.stopped, &took)
	if err == nil && took && !l.granted {
		// The channel gave a place and the message could not take it: it
		// ended, or went to somebody else, while this statement waited for
		// its row (a stop does that to many at once). The place is given
		// back, or it would count as a request on its way until it runs out.
		_, err = w.DB.Exec(ctx, "UPDATE channels SET flying = flying - $2::text WHERE channel = $1", m.channel, m.id)
	}
	return l, err
}

// peek says, before messages are taken, whether the channel is closed and
// whether it is being tried with one message at a time.
func (w *Worker) peek(ctx context.Context, channel string) (closed, trying bool, err error) {
	err = w.DB.QueryRow(ctx, `SELECT coalesce(paused_until > clock_timestamp(), false) OR (reason <> '' AND coalesce(probe_until > clock_timestamp(), false)),
		reason <> '' FROM channels WHERE channel = $1`, channel).Scan(&closed, &trying)
	return closed, trying, err
}

// event is what one request tells about its channel.
type event struct {
	// kind is "" (the provider works), asked, refused, retryAfter or down.
	kind string
	// wait is how long the provider asked to wait; only with asked.
	wait   time.Duration
	detail string
}

// health is the part of a channel's row that a result changes.
type health struct {
	epoch            int64
	failures, pauses int
	reason, detail   string
}

// after says what a result makes of a channel: its new state, for how long
// it closes (0: it does not), and whether it opens. current is false for a
// request that left before the last pause began: what it says about the
// provider is older than the pause, so it changes nothing. Only a wait that
// the provider asked for is still kept: a channel that is closed stays
// closed that much longer, and one that has opened again since is closed
// for it like for any other such answer.
func (w *Worker) after(h health, e event, current bool) (next health, pause time.Duration, opens bool) {
	if !current {
		switch {
		case e.kind != asked || e.wait <= 0:
			return h, 0, false
		case h.reason != "":
			return h, e.wait, false
		}
	}
	switch e.kind {
	case "":
		return health{epoch: h.epoch}, 0, true
	case asked:
		pause = e.wait
	case down:
		h.failures++
		// One message tried a closed channel and failed: closed again. An
		// open channel closes at the Trip-th failure in a row.
		if h.reason == "" && h.failures < w.Trip {
			return h, 0, false
		}
	}
	if pause <= 0 {
		pause = time.Duration(math.Min(float64(w.Pause)*math.Pow(2, float64(h.pauses)), float64(w.LongestPause)))
	}
	return health{epoch: h.epoch + 1, pauses: h.pauses + 1, reason: e.kind, detail: e.detail}, pause, false
}

// report writes what a request told about its channel, and that the request
// of this message is no longer on its way.
func (w *Worker) report(ctx context.Context, channel, message string, epoch int64, e event) error {
	return pgx.BeginFunc(ctx, w.DB, func(tx pgx.Tx) error {
		var h health
		var closed bool
		if err := tx.QueryRow(ctx, `SELECT epoch, failures, pauses, reason, detail, coalesce(paused_until > clock_timestamp(), false)
			FROM channels WHERE channel = $1 FOR UPDATE`, channel).
			Scan(&h.epoch, &h.failures, &h.pauses, &h.reason, &h.detail, &closed); err != nil {
			return err
		}
		next, pause, opens := w.after(h, e, h.epoch == epoch)
		if opens && closed {
			// A good answer to the message that tried the channel, and the
			// channel was closed again while it was on its way: an older
			// request was asked to wait. That wait stands.
			_, err := tx.Exec(ctx, "UPDATE channels SET flying = flying - $2::text WHERE channel = $1", channel, message)
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE channels SET epoch = $2, failures = $3, pauses = $4, reason = $5, detail = $6, flying = flying - $10::text,
				paused_until = CASE WHEN $7 THEN NULL WHEN $8::interval > interval '0'
					THEN greatest(coalesce(paused_until, '-infinity'), clock_timestamp() + $8::interval) ELSE paused_until END,
				probe_until = CASE WHEN $7 OR $9 THEN NULL ELSE probe_until END
			WHERE channel = $1`, channel, next.epoch, next.failures, next.pauses, next.reason, next.detail, opens, pause, next.epoch != h.epoch, message)
		return err
	})
}
