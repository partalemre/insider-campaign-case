package send_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/send"
)

// What a review that tried to break the sending found (31 December), each as
// the test that failed before its fix.

// One address the provider answers with an error every time must not hold
// its channel closed for everybody. It did: whenever the closed channel was
// tried, that message was the oldest one due, its try was given back, and
// no other message, of this or any other campaign, ever tried the channel.
// In the running app a second campaign waited five minutes untried.
func TestOneAddressThatAlwaysFailsDoesNotHoldTheChannelForEverybody(t *testing.T) {
	pool, p := crowd(t, 40, 0), startProvider(t)
	poison := one[string](t, pool, "SELECT id::text FROM messages WHERE channel = 'sms' ORDER BY created_at, id LIMIT 1")
	p.Instead(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/messages" && r.Header.Get("Idempotency-Key") == poison {
			http.Error(w, "always", http.StatusInternalServerError)
			return true
		}
		return false
	})
	w := worker(pool, p)
	w.Backoff, w.Pause, w.LongestPause = 20*time.Millisecond, 100*time.Millisecond, 500*time.Millisecond
	// What an outage of a few minutes leaves behind: the channel closed at
	// its longest pause, the bad message tried three times and due again
	// long before the channel is tried.
	do(t, pool, "UPDATE channels SET reason = 'down', pauses = 6, paused_until = now() + interval '500 milliseconds' WHERE channel = 'sms'")
	do(t, pool, "UPDATE messages SET status = 'retrying', reason = 'error', attempts = 3, doubt = true, next_try_at = now() WHERE id = $1", poison)
	finish(t, pool, w)

	if sent := one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'"); sent != 39 {
		t.Errorf("%d of the 39 messages the provider takes were sent", sent)
	}
	if got := one[string](t, pool, "SELECT status || ' ' || reason FROM messages WHERE id = $1", poison); got != "failed tries" {
		t.Errorf("the message the provider never takes is %q, want failed after its five tries", got)
	}
	p.onceEach(39)
}

// A message the provider never takes, alone on its channel, must end. Its
// tries of the closed channel were given back for ever, so it tried for a
// day and kept its campaign "sending" that long. After a while (Patience)
// such a try counts like any other.
func TestAMessageTheProviderNeverTakesEndsAlsoWhenItIsAloneOnItsChannel(t *testing.T) {
	pool, p := crowd(t, 1, 0), startProvider(t)
	p.Instead(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/messages" {
			http.Error(w, "always", http.StatusInternalServerError)
			return true
		}
		return false
	})
	w := worker(pool, p)
	w.Patience = 300 * time.Millisecond
	finish(t, pool, w)
	if got := one[string](t, pool, "SELECT status || ' ' || reason FROM messages"); got != "failed tries" {
		t.Errorf("the message is %q, want failed after its tries", got)
	}
	if tried := one[int](t, pool, "SELECT attempts FROM messages"); tried != w.Attempts {
		t.Errorf("%d tries were counted, want %d", tried, w.Attempts)
	}
}

// One answer that asks for a wait of a day must not let the whole queue run
// out of time untried: Retry-After: 86400, once, to one message, closed the
// channel for 24 hours, and every message ended as "failed, late". A wait
// longer than a quarter of an hour is not followed to the letter: the
// channel is tried at every pause, and opens when the provider takes a
// message.
func TestOneAnswerThatAsksForADayDoesNotFailTheQueue(t *testing.T) {
	for name, header := range map[string]string{
		"86400 seconds":       "86400",
		"an hour":             "3600",
		"a date 23h59m ahead": time.Now().Add(24*time.Hour - time.Minute).UTC().Format(http.TimeFormat),
		"a date in the past":  "Mon, 01 Jan 2024 00:00:00 GMT",
		"zero":                "0",
		"the year 9999":       "Fri, 31 Dec 9999 23:59:59 GMT",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool, p := crowd(t, 20, 0), startProvider(t)
			var mu sync.Mutex
			first := true
			p.Instead(func(w http.ResponseWriter, r *http.Request) bool {
				mu.Lock()
				defer mu.Unlock()
				if r.URL.Path == "/messages" && first {
					first = false
					w.Header().Set("Retry-After", header)
					w.WriteHeader(http.StatusTooManyRequests)
					return true
				}
				return false
			})
			finish(t, pool, worker(pool, p))
			p.onceEach(20)
		})
	}
}

// A provider whose address is not there for a moment (a deploy, a wrong
// route: 404) says nothing about the people. Every 4xx but four was final:
// 0.4 seconds of 404 failed 36 of 60 messages for good, and the channel did
// not even pause. Now it closes, is tried, and nobody is given up.
func TestAMomentOfNotFoundGivesNobodyUp(t *testing.T) {
	pool, p := crowd(t, 60, 0), startProvider(t)
	var mu sync.Mutex
	var until time.Time
	p.Instead(func(w http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		if until.IsZero() {
			until = time.Now().Add(400 * time.Millisecond)
		}
		if r.URL.Path == "/messages" && time.Now().Before(until) {
			http.Error(w, "no such page", http.StatusNotFound)
			return true
		}
		return false
	})
	finish(t, pool, worker(pool, p))
	if got := one[string](t, pool, "SELECT string_agg(s, ', ') FROM (SELECT status || ' ' || count(*) AS s FROM messages GROUP BY status) x"); got != "sent 60" {
		t.Errorf("after a moment of 404: %s, want all 60 sent", got)
	}
	p.onceEach(60)
}

// The provider took a message and its answer was lost; then the consent was
// withdrawn, and the first question to the provider got no answer. The
// message was called "result unknown" for good after that one question,
// although the ledger had it and a second question would have been
// answered. It is asked about again, until its day is over.
func TestAHeldBackMessageInDoubtIsAskedAboutAgain(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	w.Trip, w.Backoff = 100, 50*time.Millisecond
	id := key(t, pool, ece)
	var mu sync.Mutex
	questions := 0
	p.Instead(func(rw http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			mu.Lock()
			questions++
			n := questions
			mu.Unlock()
			if n == 1 {
				http.Error(rw, "busy for a moment", http.StatusServiceUnavailable)
				return true
			}
		}
		if r.URL.Path == "/messages" && r.Header.Get("Idempotency-Key") == id {
			p.real.ServeHTTP(unheard{http.Header{}}, r) // the provider takes it
			panic(http.ErrAbortHandler)                 // and the answer is lost
		}
		return false
	})
	// The consent goes as soon as the message is in doubt, before its next try.
	withdrawn := false
	run(t, func() bool {
		if !withdrawn && p.Requests()[id] >= 1 {
			if _, err := campaign.Withdraw(context.Background(), pool, 1, db.SMS, time.Now()); err != nil {
				t.Fatal(err)
			}
			withdrawn = true
		}
		return withdrawn && one[string](t, pool, "SELECT status FROM campaigns WHERE id = 1") == campaign.Done
	}, w)

	if got := one[string](t, pool, "SELECT status || '/' || reason FROM messages WHERE id = $1", id); got != "sent/" {
		t.Errorf("the ledger has the message (%q) and the app calls it %s after %d questions", p.Ledger.State(id).State, got, questions)
	}
	if questions < 2 {
		t.Errorf("the provider was asked %d times, want again after the question that got no answer", questions)
	}
	if tried := p.Requests()[id]; tried != 1 {
		t.Errorf("the message was handed over %d times, want once: only the question is repeated", tried)
	}
}

// unheard is an answer nobody reads.
type unheard struct{ h http.Header }

func (u unheard) Header() http.Header         { return u.h }
func (u unheard) Write(b []byte) (int, error) { return len(b), nil }
func (u unheard) WriteHeader(int)             {}

// The places of the requests on their way end by the clock. A clock that
// jumps ahead a minute while requests are stuck forgets them, and as many
// again leave: with six workers 104 messages arrived in one second. The
// pace and the places leave room for that now.
func TestAClockThatJumpsAheadWithRequestsOnTheirWayStaysBelowAHundred(t *testing.T) {
	pool, p := crowd(t, 500, 0), startProvider(t)
	var mu sync.Mutex
	var stuck chan struct{}
	p.Instead(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/messages" {
			return false
		}
		mu.Lock()
		way := stuck
		mu.Unlock()
		if way != nil {
			<-way
		}
		return false
	})
	var workers []*send.Worker
	for range 6 {
		w := worker(pool, p)
		w.Timeout, w.Hold = 5*time.Second, 15*time.Second
		workers = append(workers, w)
	}
	go func() {
		for len(p.Ledger.Entries()) < 100 {
			time.Sleep(2 * time.Millisecond)
		}
		mu.Lock()
		stuck = make(chan struct{})
		mu.Unlock()
		time.Sleep(500 * time.Millisecond)
		// A minute later, for every stored moment of the channel and the queue.
		pool.Exec(context.Background(), `UPDATE channels SET next_slot = next_slot - interval '1 minute',
			flying = (SELECT coalesce(jsonb_object_agg(key, value::timestamptz - interval '1 minute'), '{}') FROM jsonb_each_text(flying))`)
		pool.Exec(context.Background(), `UPDATE messages SET locked_until = locked_until - interval '1 minute'
			WHERE locked_by IS NOT NULL AND status IN ('queued', 'retrying')`)
		time.Sleep(500 * time.Millisecond)
		mu.Lock()
		close(stuck)
		stuck = nil
		mu.Unlock()
	}()
	finish(t, pool, workers...)
	if f := p.Figures(); f.BusiestSecond.SMS.Accepted > 100 || f.SecondMessages != 0 || f.Accepted != 500 {
		t.Errorf("the provider took %d SMS within one second (%d in all, %d second messages), want at most 100", f.BusiestSecond.SMS.Accepted, f.Accepted, f.SecondMessages)
	}
}
