// Package send is the worker: it takes messages from the queue, hands them
// to the provider and writes down what happened.
//
// The way of one message:
//
//	take -> last look -> gate -> request -> result
//
// take gives the message to this worker for a while (the hold). The gate
// (channel.go) is asked in the database right before the request: only there
// a try is counted. The result is written by the worker that still holds the
// message, and by nobody else. A worker that dies leaves its messages held;
// when the hold runs out another worker takes them and sends them with the
// same idempotency key, which the provider takes only once.
package send

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"math"
	mathrand "math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
)

// Worker sends the queued messages. Several workers may run against the same
// database: a message is held by one of them, and the rate and the pauses of
// a channel are shared by all.
type Worker struct {
	DB *pgxpool.Pool
	// Provider is the address of the sending service.
	Provider string
	// Timeout is the longest one request to the provider may take.
	Timeout time.Duration
	// Hold is how long a taken message belongs to this worker. It starts
	// again at the gate, so it must be longer than a request and the
	// question after it, and longer than a worker waits to be stopped.
	Hold time.Duration
	// Batch is how many messages of a channel are taken at once. They wait
	// for their moment while held, so it is small.
	Batch int
	// Lanes is how many requests of a channel this worker has on their way
	// at once. How many all workers together may have is in the channel's
	// row (most_flying).
	Lanes int
	// Attempts is how many tries a message has.
	Attempts int
	// Backoff is the wait before the second try. Each later wait is twice as
	// long, and each is a quarter shorter or longer by chance.
	Backoff time.Duration
	// Trip is how many requests in a row must fail before the channel pauses.
	// It is below Attempts: a message alone on its channel must not use up
	// its tries on a provider that is down.
	Trip int
	// Pause is the first pause of a channel; each further one is twice as
	// long, up to LongestPause.
	Pause, LongestPause time.Duration
	// Deadline is how long after the approval a message may still go out.
	Deadline time.Duration
	// Idle is how long the worker waits when a channel has nothing to send.
	Idle time.Duration
	// Beat is how often the worker writes down that it is alive.
	Beat time.Duration
	// Patience is how long after its approval a message keeps the try it
	// makes of a closed channel. After that such a try counts like any
	// other: a message the provider never takes, alone on its channel, would
	// otherwise try it for a day and keep its campaign "sending" that long.
	Patience time.Duration
	// Fresh is how old the last look at a person may be when their request
	// leaves. A message that waited longer for a lane or at the gate is
	// given back and looked at again: with a provider that answers slowly,
	// or a full channel, the wait after a look has no other bound.
	Fresh time.Duration

	name   string // this worker's own id, written on the messages it holds
	client *http.Client
	once   sync.Once
}

// New returns a worker with the settings the app runs with.
func New(pool *pgxpool.Pool, provider string) *Worker {
	return &Worker{DB: pool, Provider: provider,
		Timeout: 5 * time.Second, Hold: 15 * time.Second, Batch: 8, Lanes: 4,
		Attempts: 5, Backoff: time.Second, Trip: 3, Pause: time.Second, LongestPause: 30 * time.Second,
		Deadline: 24 * time.Hour, Idle: 200 * time.Millisecond, Beat: 2 * time.Second, Patience: 15 * time.Minute, Fresh: time.Second}
}

type message struct {
	id, channel, address, firstName, subject, body string
	campaign, customer                             int64
	// What the check needs: the campaign's brief, answers and plan, and
	// what the marketer did to the text.
	brief    string
	answers  []campaign.Answer
	plan     campaign.Plan
	edited   bool
	accepted []string
	// How it stands: the tries so far, whether one of them may have reached
	// the provider, what the last one ended with, and whether its day is over.
	attempts int
	doubt    bool
	problem  string
	late     bool
	// stopped: the sending of its campaign was stopped.
	stopped bool
	// old: approved longer ago than Patience.
	old bool
}

func (w *Worker) start() {
	w.once.Do(func() {
		id := make([]byte, 16)
		rand.Read(id)
		w.name = fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
		w.client = newClient(w.Lanes)
	})
}

// Run works until ctx ends. Then it takes nothing more, finishes the
// requests that are on their way, writes their results, and returns.
func (w *Worker) Run(ctx context.Context) {
	w.start()
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		w.beat(ctx)
	}()
	for _, channel := range []string{db.SMS, db.Email} {
		wait.Add(1)
		// A channel has its own loop: a pause of one does not hold up the other.
		go func() {
			defer wait.Done()
			for ctx.Err() == nil {
				taken, err := w.pass(ctx, channel)
				if err != nil && ctx.Err() == nil {
					log.Printf("worker: %s: %v", channel, err)
				}
				if taken == 0 || err != nil {
					sleep(ctx, w.Idle)
				}
			}
		}()
	}
	wait.Wait()
}

// beat writes down every Beat that this worker is alive, for the screen: when
// the newest sign of every worker is old while messages wait, nobody is
// sending. Signs older than a day are those of workers long gone.
func (w *Worker) beat(ctx context.Context) {
	for {
		if _, err := w.DB.Exec(ctx, `WITH gone AS (DELETE FROM workers WHERE seen_at < clock_timestamp() - interval '1 day')
			INSERT INTO workers (id, seen_at) VALUES ($1::uuid, clock_timestamp())
			ON CONFLICT (id) DO UPDATE SET seen_at = excluded.seen_at`, w.name); err != nil && ctx.Err() == nil {
			log.Printf("worker: writing the sign of life: %v", err)
		}
		if !sleep(ctx, w.Beat) {
			return
		}
	}
}

// Once takes one batch of each channel, sends them and writes the results.
// It returns how many messages it worked on.
func (w *Worker) Once(ctx context.Context) (int, error) {
	var wait sync.WaitGroup
	taken, errs := make([]int, 2), make([]error, 2)
	for i, channel := range []string{db.SMS, db.Email} {
		wait.Add(1)
		go func() {
			defer wait.Done()
			taken[i], errs[i] = w.pass(ctx, channel)
		}()
	}
	wait.Wait()
	if errs[0] == nil {
		errs[0] = errs[1]
	}
	return taken[0] + taken[1], errs[0]
}

// pass takes one batch of a channel and works on it. When ctx ends in the
// middle, what was not handed over yet is given back, and what is on its way
// is finished: nothing that was started is cut off.
func (w *Worker) pass(ctx context.Context, channel string) (int, error) {
	w.start()
	if ctx.Err() != nil {
		return 0, nil
	}
	// ctx only says "take no more". Every statement and every request runs
	// to its end without it: a statement that was cut off may have happened
	// all the same, and then a message would be held, or a try counted, that
	// nobody knows of.
	started := context.WithoutCancel(ctx)

	closed, trying, err := w.peek(started, channel)
	if err != nil {
		return 0, err
	}
	limit := w.Batch
	if trying {
		limit = 1 // a channel that is being tried gets one message at a time
	}
	batch, err := w.take(started, channel, closed, trying, limit)
	if err != nil {
		return 0, err
	}

	// The one place that is asked, right before messages go out, whether
	// these people may still get them.
	held, err := w.lastLook(started, channel, batch)
	if err != nil {
		w.release(started, batch)
		return 0, err
	}
	// What the look said holds until then (Fresh), on this worker's clock.
	stale := time.Now().Add(w.Fresh)

	var wait sync.WaitGroup
	lanes := make(chan struct{}, w.Lanes)
	on := func(work func()) {
		wait.Add(1)
		go func() {
			defer func() { <-lanes; wait.Done() }()
			work()
		}()
	}
	worked := 0
	for i, m := range batch {
		lanes <- struct{}{}
		// The sending was stopped (campaign.Stop): what was never tried is
		// stopped already, so this one may have reached the provider.
		if m.stopped {
			on(func() { w.close(started, m, "stopped", "stopped", stoppedWhy) })
			worked++
			continue
		}
		// A message that used up its tries, or whose day is over, is closed.
		if m.attempts >= w.Attempts || m.late {
			on(func() { w.close(started, m, "failed", m.spentWord(), m.spent(w)) })
			worked++
			continue
		}
		if back, is := held[m.id]; is {
			on(func() { w.close(started, m, back.status, back.reason, back.why) })
			worked++
			continue
		}
		// The same check as at the approval, on the text and on what this
		// recipient would get. A message that does not pass is not handed
		// to the provider.
		subject, text, err := campaign.Sendable(m.plan, campaign.Theirs(m.brief, m.answers), m.channel, m.subject, m.body, m.edited, m.accepted, m.firstName)
		if err != nil {
			on(func() { w.close(started, m, "failed", "text", err.Error()) })
			worked++
			continue
		}
		pass, err := w.through(ctx, started, m, stale)
		if err == nil && pass.stopped && !pass.granted {
			// Stopped while it waited at the gate: no request leaves.
			on(func() { w.close(started, m, "stopped", "stopped", stoppedWhy) })
			worked++
			continue
		}
		if err != nil || !pass.granted {
			<-lanes
			if err != nil || pass.held {
				// The channel closed, the worker is stopping, the look at
				// these people is too old or the database did not answer:
				// the rest goes back for whoever is next.
				w.release(started, batch[i:])
				wait.Wait()
				return worked, err
			}
			continue // somebody else has it by now
		}
		on(func() { w.deliver(started, m, subject, text, pass) })
		worked++
	}
	wait.Wait()

	// A campaign is done when none of its messages waits any more, for its
	// first try or for another one. This runs after the results are
	// committed, as its own statement: with two workers, whichever writes
	// last sees every message finished.
	_, err = w.DB.Exec(started, `UPDATE campaigns c SET status = 'done' WHERE c.status = 'sending'
		AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.campaign_id = c.id AND m.status IN ('queued', 'retrying'))`)
	return worked, err
}

// take gives this worker the next messages of a channel that are due: never
// tried, waiting for another try whose time has come, or held by a worker
// whose hold ran out. From a closed channel it takes only those that are to
// be closed, which need no request: out of tries, out of time, or of a
// campaign whose sending was stopped.
//
// The oldest goes first. A channel that is being tried gets the message
// that was tried longest ago instead, one that was never tried before all
// others: a message the provider answers with an error every time would
// otherwise be the oldest one due at every try, its try would be given back
// each time, and no other message of any campaign would ever try the
// channel again.
func (w *Worker) take(ctx context.Context, channel string, closed, trying bool, limit int) ([]message, error) {
	rows, err := w.DB.Query(ctx, `UPDATE messages m SET locked_by = $1::uuid, locked_until = clock_timestamp() + $2::interval
		FROM texts t, campaigns c
		WHERE t.id = m.text_id AND c.id = m.campaign_id AND m.id IN (SELECT id FROM messages
			WHERE channel = $3 AND status IN ('queued', 'retrying')
				AND (locked_until IS NULL OR locked_until < clock_timestamp())
				AND (next_try_at IS NULL OR next_try_at <= clock_timestamp())
				AND (NOT $4 OR attempts >= $5 OR created_at < clock_timestamp() - $6::interval
					OR EXISTS (SELECT 1 FROM campaigns k WHERE k.id = messages.campaign_id AND k.stopped_at IS NOT NULL))
			ORDER BY (CASE WHEN $8 THEN next_try_at END) NULLS FIRST, created_at, id LIMIT $7 FOR UPDATE SKIP LOCKED)
		RETURNING m.id::text, m.campaign_id, m.customer_id, m.channel, m.address, coalesce(m.first_name, ''), t.subject, t.body,
			c.brief, c.answers, c.plan, t.edited, t.accepted,
			m.attempts, m.doubt, m.error, m.created_at < clock_timestamp() - $6::interval, m.created_at < clock_timestamp() - $9::interval,
			c.stopped_at IS NOT NULL`,
		w.name, w.Hold, channel, closed, w.Attempts, w.Deadline, limit, trying, w.Patience)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (m message, err error) {
		return m, row.Scan(&m.id, &m.campaign, &m.customer, &m.channel, &m.address, &m.firstName, &m.subject, &m.body,
			&m.brief, &m.answers, &m.plan, &m.edited, &m.accepted, &m.attempts, &m.doubt, &m.problem, &m.late, &m.old, &m.stopped)
	})
}

// stoppedWhy is what the log of a stopped message says.
const stoppedWhy = "the sending was stopped before this message went out"

// back is the state a message ends in when the last look holds it back.
type back struct{ status, reason, why string }

// lastLook is the one place that is asked, right before messages go out,
// whether their people may still get them. It asks campaign.LastLook, which
// reads the records as the approval read them, once for the batch that was
// just taken: at the pace of a channel a batch is on its way within a
// moment, and a batch that has to wait is given back and looked at again.
// It answers with the messages that are held back:
//
//   - the consent is gone, theirs or that of somebody else at the same
//     number or address: "consent_withdrawn";
//   - they bought since the approval, and the brief asked for people who
//     did not: "purchased";
//   - the number or address is not the approved one any more, or there is
//     none: "failed". It is not sent to the new one, which nobody approved.
//
// A message that is closed anyway (its tries or its day are over) is not
// looked at.
func (w *Worker) lastLook(ctx context.Context, channel string, batch []message) (map[string]back, error) {
	people := map[int64][]int64{} // campaign -> customers
	for _, m := range batch {
		if m.attempts < w.Attempts && !m.late {
			people[m.campaign] = append(people[m.campaign], m.customer)
		}
	}
	held := map[string]back{}
	for id, customers := range people {
		looks, err := campaign.LastLook(ctx, w.DB, id, channel, customers, time.Now())
		if err != nil {
			return nil, err
		}
		for _, m := range batch {
			if m.campaign != id || m.attempts >= w.Attempts || m.late {
				continue
			}
			look, known := looks[m.customer]
			switch {
			case !known:
				held[m.id] = back{"failed", "address", "they are no longer a customer"}
			case look.Blocked == "no_address", look.Blocked == "" && look.Address != m.address:
				held[m.id] = back{"failed", "address", "the number or address is not the one that was approved any more"}
			case look.Blocked != "":
				held[m.id] = back{"consent_withdrawn", look.Blocked, "no consent any more at the moment of sending: " + look.Blocked}
			case look.Bought:
				held[m.id] = back{"purchased", "bought", "they bought after the approval, and the brief asked for people who did not"}
			}
		}
	}
	return held, nil
}

// through waits at the gate until the request may go out. It comes back
// without leave when the message is no longer this worker's, and when the
// channel closed, the worker was asked to stop or the last look at its
// person became too old (stale) while it waited: the message is still held,
// and the caller gives it back to be looked at again.
func (w *Worker) through(stop, ctx context.Context, m message, stale time.Time) (leave, error) {
	for {
		if stop.Err() != nil || time.Now().After(stale) {
			return leave{held: true}, nil
		}
		pass, err := w.gate(ctx, m)
		if err != nil || pass.granted || !pass.held || pass.closed || pass.stopped {
			return pass, err
		}
		// Only its moment has not come, or too many requests are on their
		// way. Counted on this worker's own clock, which does not jump when
		// the wall clock does, and never for long: the gate is asked again,
		// whatever it said the wait would be.
		wait := max(pass.wait, time.Millisecond)
		if pass.full {
			wait = max(wait, w.Idle/10)
		}
		sleep(stop, min(wait, time.Second))
	}
}

// deliver hands one message to the provider and writes what came of it, for
// the message and for the channel.
func (w *Worker) deliver(ctx context.Context, m message, subject, text string, pass leave) {
	out := w.hand(ctx, m, subject, text)
	if err := w.report(ctx, m.channel, m.id, pass.epoch, out.event); err != nil {
		log.Printf("worker: %s: writing what the request told about the channel: %v", m.channel, err)
	}
	tries := m.attempts + 1
	switch {
	case out.accepted:
		w.record(ctx, m, "sent", "", "", 0, false, nil)
	case out.final:
		// The provider said no to this message, and will say it again. It is
		// closed; a try before this one may still have reached the provider.
		w.close(ctx, m, "failed", out.reason, out.problem)
	case !out.maybe:
		// The provider did not take it, and this message is not why: no
		// connection, a provider that asks to wait or refuses the app. The
		// try is given back, and the message is in doubt only if it was.
		wait := max(out.wait, w.backoff(tries))
		w.record(ctx, m, "retrying", out.reason, out.problem, -1, m.doubt, &wait)
	default:
		// An error of the provider, or no answer: it may have the message.
		// The next try carries the same key. A message that only tried a
		// closed channel keeps its try: the provider is what failed. Not for
		// ever: after Patience its tries count, so that it ends.
		used, wait := 0, w.backoff(tries)
		if pass.probe && !m.old {
			used = -1
		}
		if tries+used >= w.Attempts {
			wait = 0 // it is closed at once, with a question to the provider
		}
		w.record(ctx, m, "retrying", out.reason, out.problem, used, true, &wait)
	}
}

// spentWord is the reason of a message that is closed without another try,
// as the word the screen has a sentence for.
func (m message) spentWord() string {
	if m.late {
		return "late"
	}
	return "tries"
}

// spent says the same in full.
func (m message) spent(w *Worker) string {
	last := "; the last try: " + m.problem
	if m.problem == "" {
		last = "; no try was made, its channel was closed"
	}
	if m.late {
		return fmt.Sprintf("not sent within %s of the approval", w.Deadline) + last
	}
	return fmt.Sprintf("not sent in %d tries", m.attempts) + last
}

// close ends a message that gets no further try, in the state and for the
// reason the caller gives. A message in doubt is not closed on our own word:
// the provider is asked first. It took it: sent. It did not, and now never
// will: the state the caller gave. No answer: it is asked about again later,
// until its day is over, and only then is it "result unknown". Asking again
// repeats the question, never the message: whoever takes it next closes it
// for the same reason before any request. The one exception is a message
// the provider itself refused for good: taking that one again would hand it
// over again, so it is "result unknown" at once.
func (w *Worker) close(ctx context.Context, m message, status, reason, why string) {
	if m.doubt {
		switch w.ask(ctx, m) {
		case "accepted":
			status, reason, why = "sent", "", ""
		case "cancelled":
			why += "; the provider answered that it did not take the message and will not take it any more"
		default:
			if !m.late && !(status == "failed" && reason == "refused") {
				wait := w.backoff(w.Attempts)
				w.record(ctx, m, "retrying", "asking", why+"; the provider has not said yet whether it took the message", 0, true, &wait)
				return
			}
			status, reason, why = "unknown", "no_answer", why+"; the provider did not say whether it took the message"
		}
	}
	w.record(ctx, m, status, reason, why, 0, status == "unknown", nil)
}

// record writes the result of a message and lets go of it. Only the worker
// that holds the message can: when another one took it over in between, the
// row does not match, and that worker's result counts. used is added to the
// tries; wait is how long until the next one.
//
// A database that is away for a moment is waited for, as long as the hold
// lasts. After that the message is somebody else's anyway.
func (w *Worker) record(ctx context.Context, m message, status, reason, problem string, used int, doubt bool, wait *time.Duration) {
	var err error
	for until := time.Now().Add(w.Hold); ; time.Sleep(w.Idle) {
		_, err = w.DB.Exec(ctx, `UPDATE messages SET status = $3, error = $4, attempts = attempts + $5, doubt = $6,
				next_try_at = clock_timestamp() + $7::interval, locked_by = NULL, locked_until = NULL,
				sent_at = CASE WHEN $3 = 'sent' THEN clock_timestamp() END, reason = $8
			WHERE id = $1::uuid AND locked_by = $2::uuid AND status IN ('queued', 'retrying')`,
			m.id, w.name, status, problem, used, doubt, wait, reason)
		if err == nil || time.Now().After(until) {
			break
		}
	}
	if err != nil {
		log.Printf("worker: message %s: writing the result %q: %v", m.id, status, err)
	}
}

// release gives back messages that were taken and not handed over.
func (w *Worker) release(ctx context.Context, batch []message) {
	ids := make([]string, len(batch))
	for i, m := range batch {
		ids[i] = m.id
	}
	if _, err := w.DB.Exec(ctx, `UPDATE messages SET locked_by = NULL, locked_until = NULL
		WHERE id = ANY($1::uuid[]) AND locked_by = $2::uuid AND status IN ('queued', 'retrying')`, ids, w.name); err != nil {
		log.Printf("worker: giving back %d messages: %v", len(batch), err)
	}
}

// backoff is the wait after the n-th try: twice as long each time, and a
// quarter shorter or longer by chance, so that messages which failed
// together do not come back together.
func (w *Worker) backoff(n int) time.Duration {
	return time.Duration(float64(w.Backoff) * math.Pow(2, float64(n-1)) * (0.75 + mathrand.Float64()/2))
}

// sleep waits, and tells whether it waited to the end.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
