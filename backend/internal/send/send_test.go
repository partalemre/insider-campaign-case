package send_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/llm"
	"campaign/internal/provider"
	"campaign/internal/send"
)

// The two witnesses the tests pick out: Ece, and the one with no name on record.
const ece, nameless = "+905550000001", "+905550000004"

// key is the id of the SMS to a phone, which is its idempotency key.
func key(t *testing.T, pool *pgxpool.Pool, phone string) string {
	t.Helper()
	return one[string](t, pool, "SELECT id::text FROM messages WHERE channel = 'sms' AND address = $1", phone)
}

// eachTryIsOneRequest fails the test unless every message came to the
// provider exactly as often as the database counted a try for it. A request
// that somebody repeated without counting it shows here.
func eachTryIsOneRequest(t *testing.T, pool *pgxpool.Pool, p *witness) {
	t.Helper()
	rows, err := pool.Query(context.Background(), "SELECT id::text, attempts FROM messages")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	requests := p.Requests()
	for rows.Next() {
		var id string
		var attempts int
		if err := rows.Scan(&id, &attempts); err != nil {
			t.Fatal(err)
		}
		if requests[id] != attempts {
			t.Errorf("the message %s was tried %d times and came to the provider %d times", id, attempts, requests[id])
		}
	}
}

func TestEveryQueuedMessageIsSentOnceAndTheCampaignIsDone(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	finish(t, pool, worker(pool, p))

	status, got := progress(t, pool)
	if status != campaign.Done || got.SMS != (campaign.Counts{Sent: 6, Total: 6}) || got.Email != (campaign.Counts{Sent: 8, Total: 8}) {
		t.Errorf("status %q, %+v", status, got)
	}
	p.onceEach(14)
	if f := p.Figures(); f.Repeats != 0 || f.SMS != 6 || f.Email != 8 {
		t.Errorf("the ledger has %d SMS and %d e-mails, and %d keys came again though nothing failed", f.SMS, f.Email, f.Repeats)
	}
	eachTryIsOneRequest(t, pool, p)
	// The name is put in, and the way out is added by code to every message.
	// The witness with no name gets the bare greeting.
	if got := p.Got("sms", ece).Body; got != "Merhaba Ece, sepetin seni bekliyor.\nRet için RET yaz 0000'a gönder." {
		t.Errorf("Ece got %q", got)
	}
	if got := p.Got("sms", nameless).Body; got != "Merhaba, sepetin seni bekliyor.\nRet için RET yaz 0000'a gönder." {
		t.Errorf("the witness with no name got %q", got)
	}
}

func TestThreeWorkersAtOnceSendEachMessageOnceAndFinishTheCampaign(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	var workers []*send.Worker
	for range 3 {
		w := worker(pool, p)
		w.Batch = 2 // small batches, so the three really interleave
		workers = append(workers, w)
	}
	finish(t, pool, workers...)

	p.onceEach(14)
	if status, got := progress(t, pool); status != campaign.Done || got.SMS.Sent+got.Email.Sent != 14 || p.Figures().Repeats != 0 {
		t.Errorf("status %q, %+v, %d keys came again", status, got, p.Figures().Repeats)
	}
	eachTryIsOneRequest(t, pool, p)
}

// The owner's own trial: the provider took a message and closed the
// connection without an answer, and the same message went out several times.
// Go's client repeats a request by itself when it carries an Idempotency-Key
// and went over a connection that was used before. Here every request is a
// try that was counted, and the provider took every message once.
func TestAConnectionThatBreaksAfterTheProviderTookTheMessageIsATryAndNotASecondMessage(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	w.Batch = 2
	// The first four go out, so that the connections have been used.
	if worked, err := w.Once(context.Background()); err != nil || worked != 4 {
		t.Fatalf("the first pass worked on %d messages: %v", worked, err)
	}
	p.Fault(provider.Fault{Fault: "drop", Times: 4})
	finish(t, pool, w)

	if _, got := progress(t, pool); got.SMS.Sent+got.Email.Sent != 14 {
		t.Errorf("%+v, want all 14 sent", got)
	}
	p.onceEach(14)
	if p.Figures().Repeats != 4 {
		t.Errorf("%d keys came again, want the 4 whose connection broke", p.Figures().Repeats)
	}
	eachTryIsOneRequest(t, pool, p)
}

// The owner's own trial: with the provider switched off every message became
// "result unknown", though none had left. A request that got no connection
// did not go anywhere: the message waits, its tries are untouched, and the
// channel says why it is closed.
func TestWhileTheProviderCannotBeReachedNothingIsFailedOrUnknownAndNoTryIsUsed(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	p.Stop()
	run(t, func() bool {
		return one[int](t, pool, "SELECT count(*) FROM channels WHERE reason = 'down' AND detail LIKE '%could not be reached%'") == 2
	}, w)

	status, got := progress(t, pool)
	if status != campaign.Sending || got.SMS.Failed+got.SMS.Unknown+got.Email.Failed+got.Email.Unknown != 0 ||
		got.SMS.Queued+got.SMS.Retrying != 6 || got.Email.Queued+got.Email.Retrying != 8 {
		t.Errorf("with the provider away: status %q, %+v; want still sending, all 14 waiting", status, got)
	}
	if used := one[int](t, pool, "SELECT count(*) FROM messages WHERE attempts <> 0 OR doubt OR locked_by IS NOT NULL"); used != 0 {
		t.Errorf("%d messages lost a try, are in doubt or are still held, though none ever left", used)
	}

	p.Start()
	finish(t, pool, w)
	if _, got := progress(t, pool); got.SMS.Sent != 6 || got.Email.Sent != 8 {
		t.Errorf("after the provider came back: %+v, want all sent", got)
	}
	p.onceEach(14)
	if open := one[int](t, pool, "SELECT count(*) FROM channels WHERE reason = '' AND paused_until IS NULL"); open != 2 {
		t.Errorf("%d channels are open again, want both", open)
	}
}

func TestAnErrorOfTheProviderIsTriedAgainAndFiveTriesAreTheMost(t *testing.T) {
	t.Run("two errors, then it goes", func(t *testing.T) {
		pool, p := sending(t), startProvider(t)
		w := worker(pool, p)
		w.Trip = 100 // the message's own tries are looked at here, not the channel's pause
		p.Fault(provider.Fault{Fault: "500", Times: 2, To: ece})
		finish(t, pool, w)
		if tries := one[int](t, pool, "SELECT attempts FROM messages WHERE id = $1 AND status = 'sent'", key(t, pool, ece)); tries != 3 {
			t.Errorf("Ece's SMS was sent at try %d, want the third", tries)
		}
		p.onceEach(14)
		eachTryIsOneRequest(t, pool, p)
	})
	t.Run("always an error", func(t *testing.T) {
		pool, p := sending(t), startProvider(t)
		w := worker(pool, p)
		w.Trip = 100
		p.Fault(provider.Fault{Fault: "500", Times: 50, To: ece})
		finish(t, pool, w)

		id := key(t, pool, ece)
		var status, problem string
		var tries int
		pool.QueryRow(context.Background(), "SELECT status, error, attempts FROM messages WHERE id = $1", id).Scan(&status, &problem, &tries)
		if status != "failed" || tries != 5 || p.Requests()[id] != 5 {
			t.Errorf("Ece's SMS is %q after %d tries and %d requests; want failed after 5 and 5", status, tries, p.Requests()[id])
		}
		// It was not called "failed" on the app's own word: a 500 does not
		// say that the message was not taken. The provider was asked, and
		// the key is closed there for good.
		if !strings.Contains(problem, "500") || !strings.Contains(problem, "will not take it any more") || p.Ledger.State(id).State != "cancelled" {
			t.Errorf("the reason is %q and the provider says %q about the key", problem, p.Ledger.State(id).State)
		}
		if status, got := progress(t, pool); status != campaign.Done || got.SMS != (campaign.Counts{Sent: 5, Failed: 1, Total: 6}) {
			t.Errorf("status %q, SMS %+v", status, got.SMS)
		}
		p.onceEach(13)
	})
}

// The wait before the next try grows, and is not the same for two messages.
func TestTheWaitBeforeTheNextTryDoublesAndIsALittleRandom(t *testing.T) {
	w := send.New(nil, "")
	for n, middle := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second} {
		seen := map[time.Duration]bool{}
		for range 200 {
			wait := w.BackoffAfter(n + 1)
			if wait < middle*3/4 || wait >= middle*5/4 {
				t.Fatalf("after try %d the wait is %v, want %v give or take a quarter", n+1, wait, middle)
			}
			seen[wait] = true
		}
		if len(seen) < 100 {
			t.Errorf("after try %d only %d different waits in 200", n+1, len(seen))
		}
	}
}

// A campaign with a message that waits for another try is not done.
func TestACampaignIsNotDoneWhileAMessageWaitsForAnotherTry(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	w.Trip, w.Backoff = 100, time.Hour
	p.Fault(provider.Fault{Fault: "503", To: ece})
	run(t, func() bool { return one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'") == 13 }, w)
	if _, err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	status, got := progress(t, pool)
	if status != campaign.Sending || got.SMS != (campaign.Counts{Sent: 5, Retrying: 1, Total: 6}) {
		t.Errorf("status %q, SMS %+v; want still sending with one message that will be tried again", status, got.SMS)
	}
	do(t, pool, "UPDATE messages SET next_try_at = now() WHERE status = 'retrying'")
	finish(t, pool, w)
	p.onceEach(14)
}

// The provider took the message and its answer came too late. The next try
// carries the same key, the provider answers with the first acceptance, and
// one message went out.
func TestAnAnswerThatComesTooLateIsTriedAgainWithTheSameKey(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	w.Timeout = 100 * time.Millisecond
	p.Fault(provider.Fault{Fault: "late", DelayMS: 400, To: nameless})
	finish(t, pool, w)

	id := key(t, pool, nameless)
	if tries := one[int](t, pool, "SELECT attempts FROM messages WHERE id = $1 AND status = 'sent'", id); tries != 2 || p.Came()[id] != 2 {
		t.Errorf("the SMS was sent at try %d and its key came %d times, want 2 and 2", tries, p.Came()[id])
	}
	p.onceEach(14)
	eachTryIsOneRequest(t, pool, p)
}

// A message that could not go out within a day of the approval is closed,
// with the reason. None of these ever left, so nobody needs to be asked:
// they are "failed", and the campaign is done.
func TestAMessageThatCouldNotGoWithinADayIsClosedWithTheReason(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	p.Stop()
	run(t, func() bool { return one[int](t, pool, "SELECT count(*) FROM channels WHERE reason = 'down'") == 2 }, w)
	do(t, pool, "UPDATE messages SET created_at = created_at - interval '25 hours'")
	finish(t, pool, w)

	status, got := progress(t, pool)
	if status != campaign.Done || got.SMS != (campaign.Counts{Failed: 6, Total: 6}) || got.Email != (campaign.Counts{Failed: 8, Total: 8}) {
		t.Errorf("status %q, %+v; want done with all 14 failed", status, got)
	}
	// Those that were tried say what the try came to; the others waited
	// behind a closed channel and were never tried.
	if told := one[int](t, pool, `SELECT count(*) FROM messages WHERE error LIKE 'not sent within 24h0m0s of the approval; %'
		AND (error LIKE '%could not be reached%' OR error LIKE '%no try was made%')`); told != 14 {
		t.Errorf("%d messages say that their day is over and why, want all 14", told)
	}
	p.Start()
	if _, err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.onceEach(0)
}

// silent puts a provider in front of the real one that takes the message
// with this key and never answers, and that does not answer the question
// about it either unless it may.
func silent(p *witness, id string, answersQuestions bool) {
	p.Instead(func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/messages" && r.Header.Get("Idempotency-Key") == id:
			p.real.ServeHTTP(httptest.NewRecorder(), r) // it is in the ledger
			panic(http.ErrAbortHandler)                 // and nobody hears of it
		case strings.Contains(r.URL.Path, id) && !answersQuestions:
			http.Error(w, "busy", http.StatusInternalServerError)
			return true
		}
		return false
	})
}

// A message whose tries are spent and that may have gone out is not called
// "failed": the provider is asked.
func TestWhenTheTriesAreSpentTheProviderIsAskedWhetherItTookTheMessage(t *testing.T) {
	t.Run("it did: sent", func(t *testing.T) {
		pool, p := sending(t), startProvider(t)
		w := worker(pool, p)
		w.Trip = 100
		id := key(t, pool, ece)
		silent(p, id, true)
		finish(t, pool, w)
		if status, got := progress(t, pool); status != campaign.Done || got.SMS != (campaign.Counts{Sent: 6, Total: 6}) {
			t.Errorf("status %q, SMS %+v, want all six sent", status, got.SMS)
		}
		if tries := one[int](t, pool, "SELECT attempts FROM messages WHERE id = $1", id); tries != 5 || p.Requests()[id] != 5 {
			t.Errorf("%d tries and %d requests, want 5 and 5", tries, p.Requests()[id])
		}
		p.onceEach(14)
	})
	t.Run("no answer: asked again, and unknown when its day is over", func(t *testing.T) {
		pool, p := sending(t), startProvider(t)
		w := worker(pool, p)
		w.Trip = 100
		id := key(t, pool, ece)
		silent(p, id, false)
		run(t, func() bool {
			return one[int](t, pool, "SELECT count(*) FROM messages WHERE id = $1 AND status = 'retrying' AND error LIKE '%has not said yet%'", id) == 1 &&
				one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'") == 13
		}, w)
		// Nobody knows yet, so nothing is claimed: not sent, not failed, and
		// the campaign is not done.
		if status, got := progress(t, pool); status != campaign.Sending || got.SMS != (campaign.Counts{Sent: 5, Retrying: 1, Total: 6}) {
			t.Errorf("status %q, SMS %+v", status, got.SMS)
		}

		// A day later there is still no answer.
		do(t, pool, "UPDATE messages SET created_at = created_at - interval '25 hours', next_try_at = now()")
		finish(t, pool, w)
		status, got := progress(t, pool)
		if status != campaign.Done || got.SMS != (campaign.Counts{Sent: 5, Unknown: 1, Total: 6}) {
			t.Errorf("status %q, SMS %+v; want done with one unknown", status, got.SMS)
		}
		if problem := one[string](t, pool, "SELECT error FROM messages WHERE id = $1", id); !strings.Contains(problem, "did not say whether it took the message") {
			t.Errorf("the reason is %q", problem)
		}
		// It went out, in fact, and exactly once. An unknown message is not sent again.
		requests := p.Requests()[id]
		p.Instead(nil)
		if _, err := w.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		if p.Requests()[id] != requests || requests != 5 {
			t.Errorf("%d requests, then %d, want 5 and no more", requests, p.Requests()[id])
		}
		p.onceEach(14)
	})
}

// An answer that says "taken" is enough. What else is in it (nothing, no
// JSON, an id as long as a book) is not read beyond a limit and is never a
// reason to send again.
func TestAnAcceptanceWithABrokenBodyIsSentAndNotSentAgain(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	bodies := map[string]string{
		key(t, pool, ece):             "",
		key(t, pool, nameless):        "<html>accepted</html>",
		key(t, pool, "+905550000007"): `{"id":"` + strings.Repeat("9", 1<<20) + `"}`,
	}
	p.Instead(func(w http.ResponseWriter, r *http.Request) bool {
		body, ok := bodies[r.Header.Get("Idempotency-Key")]
		if !ok || r.URL.Path != "/messages" {
			return false
		}
		p.real.ServeHTTP(httptest.NewRecorder(), r)
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(body))
		return true
	})
	finish(t, pool, worker(pool, p))
	if _, got := progress(t, pool); got.SMS != (campaign.Counts{Sent: 6, Total: 6}) {
		t.Errorf("SMS %+v, want all six sent", got.SMS)
	}
	p.onceEach(14)
	eachTryIsOneRequest(t, pool, p)
	if p.Figures().Repeats != 0 {
		t.Errorf("%d keys came again", p.Figures().Repeats)
	}
}

// A worker took three messages, was at the gate with the first, and died.
// When its hold runs out another worker takes them and sends them; the try
// that was begun counts.
func TestTheMessagesOfAWorkerThatDiedAreTakenOverAndItsHalfTryCounts(t *testing.T) {
	ctx := context.Background()
	pool, p := sending(t), startProvider(t)
	dead, alive := worker(pool, p), worker(pool, p)
	dead.Hold = 500 * time.Millisecond
	held, err := dead.Take(ctx, db.SMS, 3)
	if err != nil || len(held) != 3 {
		t.Fatalf("the worker took %d messages: %v", len(held), err)
	}
	if ok, err := dead.Gate(ctx, held[0]); err != nil || !ok {
		t.Fatalf("the gate did not let the first one through: %v", err)
	}

	// While the hold lasts they are its own: the other worker sends the rest.
	if _, err := alive.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if left := one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'queued' AND locked_by IS NOT NULL"); left != 3 {
		t.Fatalf("%d messages are still held and queued, want the 3 of the dead worker", left)
	}
	finish(t, pool, alive)

	if status, got := progress(t, pool); status != campaign.Done || got.SMS.Sent != 6 || got.Email.Sent != 8 {
		t.Errorf("status %q, %+v, want all sent", status, got)
	}
	if tries := one[int](t, pool, "SELECT attempts FROM messages WHERE id = $1", held[0].ID()); tries != 2 {
		t.Errorf("the message whose try was begun has %d tries, want 2", tries)
	}
	if tries := one[int](t, pool, "SELECT attempts FROM messages WHERE id = $1", held[1].ID()); tries != 1 {
		t.Errorf("a message that was only held has %d tries, want 1", tries)
	}
	p.onceEach(14)
}

// The owner's own trial: a worker that was frozen woke up after the campaign
// was done and went on sending. A worker asks right before each request
// whether the message is still its own.
func TestAWorkerThatWasFrozenSendsNothingThatWasTakenOverMeanwhile(t *testing.T) {
	ctx := context.Background()
	pool, p := sending(t), startProvider(t)
	frozen, other := worker(pool, p), worker(pool, p)
	frozen.Hold = 100 * time.Millisecond
	held, err := frozen.Take(ctx, db.SMS, 3)
	if err != nil || len(held) != 3 {
		t.Fatalf("the worker took %d messages: %v", len(held), err)
	}
	finish(t, pool, other)

	// It wakes up and goes on where it was.
	for _, m := range held {
		if ok, err := frozen.Gate(ctx, m); err != nil || ok {
			t.Errorf("the gate let a message through that somebody else has sent (%v)", err)
		}
	}
	if _, err := frozen.Once(ctx); err != nil {
		t.Fatal(err)
	}
	p.onceEach(14)
	if p.Figures().Repeats != 0 {
		t.Errorf("%d keys came to the provider again", p.Figures().Repeats)
	}
	eachTryIsOneRequest(t, pool, p)
}

// A worker is slower than its hold: the answer to its request comes after
// another worker took the message over and sent it too. Both requests carry
// the same key, so one message went out, and only the worker that holds the
// message wrote its result.
func TestAResultThatComesAfterTheMessageWasTakenOverChangesNothing(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	first, second := worker(pool, p), worker(pool, p)
	first.Hold, second.Hold = 100*time.Millisecond, 100*time.Millisecond
	p.Fault(provider.Fault{Fault: "late", DelayMS: 400, To: ece})
	finish(t, pool, first, second)

	id := key(t, pool, ece)
	if tries := one[int](t, pool, "SELECT attempts FROM messages WHERE id = $1 AND status = 'sent'", id); tries < 2 || p.Came()[id] != tries {
		t.Errorf("Ece's SMS has %d tries and its key came %d times; want the same number, 2 or more", tries, p.Came()[id])
	}
	if _, got := progress(t, pool); got.SMS.Sent != 6 || got.Email.Sent != 8 {
		t.Errorf("%+v, want all sent", got)
	}
	p.onceEach(14)
}

// The owner's own trial: `docker compose stop` cut off messages that were on
// their way. A worker that is asked to stop takes nothing more, finishes the
// requests it has begun, writes their results, and gives back the rest.
func TestAWorkerThatIsStoppedFinishesWhatIsOnItsWay(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	w.Timeout = 5 * time.Second
	p.Fault(provider.Fault{Fault: "late", DelayMS: 300, Times: 14})
	// It is stopped while the first requests wait for their answer.
	run(t, func() bool { return p.Figures().Accepted > 0 }, w)

	took := p.Figures().Accepted
	if sent := one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'"); sent != took || took == 14 {
		t.Errorf("the provider took %d messages and %d are written as sent; want the same number, and fewer than all 14", took, sent)
	}
	if odd := one[int](t, pool, "SELECT count(*) FROM messages WHERE locked_by IS NOT NULL OR (status <> 'sent' AND (status <> 'queued' OR attempts <> 0 OR doubt))"); odd != 0 {
		t.Errorf("%d messages are still held, or neither sent nor untouched", odd)
	}
	p.onceEach(took)
	finish(t, pool, w)
	p.onceEach(14)
}

// A copy of the app from before the sending's two migrations has a campaign
// in the middle of its sending. The new program starts on it: the old rows
// stay what they were, and what was still queued, also what a worker of the
// old program held when it stopped, is sent.
func TestAnOlderCopyWithACampaignInItIsOpenedAndItsQueueIsSent(t *testing.T) {
	ctx := context.Background()
	pool, p := sending(t), startProvider(t)
	// Back to the database as the old program left it, with rows.
	do(t, pool, "DROP TABLE channels, workers")
	do(t, pool, "DROP INDEX messages_waiting, messages_open, messages_sent")
	do(t, pool, "ALTER TABLE messages DROP COLUMN attempts, DROP COLUMN doubt, DROP COLUMN next_try_at, DROP COLUMN reason")
	do(t, pool, `ALTER TABLE messages DROP CONSTRAINT messages_status_check, ADD CONSTRAINT messages_status_check
		CHECK (status IN ('queued', 'retrying', 'unknown', 'sent', 'failed', 'consent_withdrawn'))`)
	// Migration 0013 came after the sending: the token of a preparation job.
	do(t, pool, "ALTER TABLE campaigns DROP COLUMN locked_by")
	// And 0014: the texts that stood before a revision.
	do(t, pool, "ALTER TABLE texts DROP COLUMN earlier")
	// And 0015: the second text of a campaign, and who gets it.
	do(t, pool, "ALTER TABLE texts DROP COLUMN second, DROP COLUMN made_for")
	do(t, pool, "ALTER TABLE recipients DROP COLUMN second")
	// And the migration after it: a campaign may wait for its hour.
	do(t, pool, `DROP TRIGGER texts_keep_what_waits ON texts; DROP TRIGGER recipients_keep_what_waits ON recipients;
		DROP TRIGGER campaigns_keep_what_waits ON campaigns; DROP FUNCTION keep_the_texts_that_wait();
		DROP FUNCTION keep_the_list_that_waits(); DROP FUNCTION keep_the_waiting_campaign();
		ALTER TABLE campaigns DROP COLUMN send_at`)
	do(t, pool, `ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check, ADD CONSTRAINT campaigns_status_check CHECK (status IN
		('understanding', 'asking', 'chosen', 'writing', 'ready', 'sending', 'done', 'failed'))`)
	do(t, pool, "DELETE FROM schema_migrations WHERE version >= 11")
	do(t, pool, "UPDATE messages SET status = 'unknown', error = 'the worker that held it stopped' WHERE address = $1 AND channel = 'sms'", ece)
	do(t, pool, "UPDATE messages SET status = 'sent', sent_at = now() WHERE address = $1 AND channel = 'sms'", nameless)
	do(t, pool, "UPDATE messages SET locked_by = gen_random_uuid(), locked_until = now() - interval '1 hour' WHERE address = '+905550000007'")

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("a second start: %v", err)
	}
	finish(t, pool, worker(pool, p))
	status, got := progress(t, pool)
	if status != campaign.Done || got.SMS != (campaign.Counts{Sent: 5, Unknown: 1, Total: 6}) || got.Email != (campaign.Counts{Sent: 8, Total: 8}) {
		t.Errorf("status %q, %+v", status, got)
	}
	// The two that the old program had finished were not touched.
	p.onceEach(12)
}

// A model that puts the name into the subject of the e-mail, however often
// it is asked.
type nameInSubject struct{ asked chan llm.Asked }

func (nameInSubject) Plan(context.Context, llm.Asked) (llm.Plan, string, error) {
	return llm.Plan{Rules: []llm.Rule{{Kind: "city", Cities: []string{"İstanbul"}, Phrases: []string{"İstanbul"}}}}, "fake-model", nil
}

func (w nameInSubject) Write(_ context.Context, channel string, asked llm.Asked, _ func(llm.Text)) (llm.Text, string, error) {
	if channel == db.Email {
		w.asked <- asked
		return llm.Text{Subject: "İyi ki bizimlesiniz, {{first_name}}", Body: "Merhaba {{first_name}},\n\nİyi ki varsın."}, "fake-model", nil
	}
	return llm.Text{Body: "Merhaba {{first_name}}, iyi ki varsın."}, "fake-model", nil
}

// The owner's own trial: the subject of the e-mail was "İyi ki bizimlesiniz,
// {{first_name}}", and the worker filled the name in only in the body. The
// whole way is gone here, from the brief to what the provider is handed.
func TestNoPlaceholderReachesTheProviderInASubject(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	now := time.Now()
	if err := db.SeedPeople(ctx, pool, now, db.People()[:10]); err != nil {
		t.Fatal(err)
	}
	id, err := campaign.Create(ctx, pool, "İstanbul'daki müşterilere teşekkür et.")
	if err != nil {
		t.Fatal(err)
	}
	writer := nameInSubject{asked: make(chan llm.Asked, 4)}
	looping, stop := context.WithCancel(ctx)
	defer stop()
	go campaign.PrepareLoop(looping, pool, writer, time.Now)
	until := func(status string) campaign.View {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			view, err := campaign.Load(ctx, pool, id, now)
			if err != nil {
				t.Fatal(err)
			}
			if view.Status == status {
				return view
			}
			if time.Now().After(deadline) {
				t.Fatalf("the campaign is %q (%s), want %q", view.Status, view.Error, status)
			}
		}
	}
	until(campaign.Chosen)
	if err := campaign.StartWriting(ctx, pool, id, now); err != nil {
		t.Fatal(err)
	}
	view := until(campaign.Ready)

	// The text went back to the model once, with the reason; the name that
	// was still there was taken out by code.
	if first, second := <-writer.asked, <-writer.asked; first.Feedback != "" || !strings.Contains(second.Feedback, "subject") || len(writer.asked) != 0 {
		t.Errorf("the model was told %q and then %q, and asked %d more times", first.Feedback, second.Feedback, len(writer.asked))
	}
	for _, text := range view.Texts {
		if strings.Contains(text.Subject+text.SubjectNamed+text.SubjectNameless, "{{") || (text.Channel == db.Email && text.Subject != "İyi ki bizimlesiniz") {
			t.Errorf("the stored subject is %q (%q, %q)", text.Subject, text.SubjectNamed, text.SubjectNameless)
		}
	}

	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: view.Version, SMS: 6, Email: 8}, now); err != nil {
		t.Fatal(err)
	}
	p := startProvider(t)
	finish(t, pool, worker(pool, p))
	mails := 0
	for _, e := range p.Ledger.Entries() {
		if e.Channel != db.Email {
			continue
		}
		mails++
		if e.Subject != "İyi ki bizimlesiniz" {
			t.Errorf("%s got the subject %q", e.To, e.Subject)
		}
	}
	if mails != 8 {
		t.Errorf("%d e-mails reached the provider, want 8", mails)
	}
}

// The check runs once more right before a message is handed over. No
// approval of today lets a text with a link or with a name in its subject
// through, and the database lets nobody change a text after the approval. So
// this queue is written by hand, as a program with an older check would have
// left it: none of its messages is sent to anybody, they fail with the
// reason, and the provider gets none.
func TestTheWorkerChecksTheTextOnceMoreBeforeItSends(t *testing.T) {
	ctx := context.Background()
	pool, p := dbtest.New(t), startProvider(t)
	if err := db.SeedPeople(ctx, pool, time.Now(), db.People()[:10]); err != nil {
		t.Fatal(err)
	}
	do(t, pool, `INSERT INTO campaigns (brief, status, plan) VALUES ('İstanbul', 'ready', '{"parts":[],"questions":[],"rules":[{"kind":"city","city":"İstanbul"}]}')`)
	do(t, pool, `INSERT INTO texts (campaign_id, channel, subject, body, status) VALUES
		(1, 'sms', '', 'Merhaba {{first_name}}, sepetin seni bekliyor. 24.co/k', 'ready'), (1, 'email', 'Seni özledik, {{first_name}}', 'Merhaba {{first_name}},', 'ready')`)
	do(t, pool, `INSERT INTO messages (campaign_id, campaign_version, customer_id, channel, text_id, first_name, address)
		SELECT 1, 1, c.id, t.channel, t.id, c.first_name, CASE t.channel WHEN 'sms' THEN c.phone ELSE c.email END
		FROM customers c, texts t WHERE c.id IN (1, 4, 7)`)
	do(t, pool, "UPDATE campaigns SET status = 'sending', approved_at = now(), approved_version = 1")

	finish(t, pool, worker(pool, p))
	if arrived := len(p.Requests()); arrived != 0 {
		t.Errorf("%d messages reached the provider, want none", arrived)
	}
	status, got := progress(t, pool)
	if status != campaign.Done || got.SMS != (campaign.Counts{Failed: 3, Total: 3}) || got.Email != (campaign.Counts{Failed: 3, Total: 3}) {
		t.Errorf("status %q, %+v", status, got)
	}
	if problem := one[string](t, pool, "SELECT error FROM messages WHERE channel = 'sms' LIMIT 1"); !strings.Contains(problem, "link") {
		t.Errorf("the reason written on a message is %q", problem)
	}
}

func TestRender(t *testing.T) {
	for _, c := range []struct{ text, name, want string }{
		{"Merhaba {{first_name}}, sepetin bekliyor.", "Ece", "Merhaba Ece, sepetin bekliyor."},
		{"Merhaba {{first_name}}, sepetin bekliyor.", "", "Merhaba, sepetin bekliyor."},
		{"{{first_name}}, sepetin bekliyor.", "Nur Banu", "Nur Banu, sepetin bekliyor."},
		// A name at the end leaves no comma behind when there is none.
		{"Seni özledik, {{first_name}}", "", "Seni özledik"},
		{"Seni özledik, {{first_name}}!", "", "Seni özledik!"},
		{"Seni özledik, {{first_name}}!", "Ece", "Seni özledik, Ece!"},
	} {
		if got := campaign.Render(c.text, c.name); got != c.want {
			t.Errorf("Render(%q, %q) = %q, want %q", c.text, c.name, got, c.want)
		}
	}
}

// --- The last look, right before a message goes out ---

// shop is a campaign like sending, whose brief also asks for people who did
// not buy in the last 30 days. Nobody of the ten witnesses bought in them
// but Deniz, so 5 SMS and 7 e-mails are queued.
func shop(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	now := time.Now()
	if err := db.SeedPeople(ctx, pool, now, db.People()[:10]); err != nil {
		t.Fatal(err)
	}
	do(t, pool, `INSERT INTO campaigns (brief, status, plan) VALUES ('İstanbul, alışveriş yapmayan', 'ready', '{"parts":[],"questions":[],"rules":[
		{"kind":"city","city":"İstanbul"},
		{"kind":"event","event":"purchase","negated":true,"period":{"from_days_ago":30,"to_days_ago":0}}]}')`)
	do(t, pool, `INSERT INTO texts (campaign_id, channel, subject, body, status) VALUES
		(1, 'sms', '', 'Merhaba {{first_name}}, sepetin seni bekliyor.', 'ready'), (1, 'email', 'Konu', 'Merhaba {{first_name}},', 'ready')`)
	if err := campaign.Approve(ctx, pool, 1, campaign.Approval{Version: 1, SMS: 5, Email: 7}, now); err != nil {
		t.Fatal(err)
	}
	return pool
}

// states says in which state and for which reason the messages of one
// customer are, the SMS first.
func states(t *testing.T, pool *pgxpool.Pool, customer int) string {
	t.Helper()
	return one[string](t, pool, `SELECT coalesce(string_agg(channel || ' ' || status || ' ' || reason, ', ' ORDER BY channel DESC), '')
		FROM messages WHERE customer_id = $1`, customer)
}

// The approval was a while ago. A consent that was withdrawn since holds the
// message back, also when it is the consent of somebody else who has the
// same number: whoever answers that phone has said no. Nothing is asked of
// the provider for them, and everybody else gets their message.
func TestAConsentWithdrawnAfterTheApprovalHoldsTheMessageBack(t *testing.T) {
	ctx := context.Background()
	pool, p := sending(t), startProvider(t)
	// Ece (1) herself says no to the SMS. Ayşe (6), who has no message of
	// her own on the SMS, shares the phone of Ali (5), who has one.
	for customer, channel := range map[int64]string{1: db.SMS, 6: db.SMS} {
		if found, err := campaign.Withdraw(ctx, pool, customer, channel, time.Now()); err != nil || !found {
			t.Fatalf("withdrawing the consent of %d: %v, %v", customer, found, err)
		}
	}
	finish(t, pool, worker(pool, p))

	if got := states(t, pool, 1); got != "sms consent_withdrawn refused, email sent " {
		t.Errorf("Ece's messages: %q", got)
	}
	if got := states(t, pool, 5); got != "sms consent_withdrawn shared_refused, email sent " {
		t.Errorf("Ali's messages: %q", got)
	}
	status, got := progress(t, pool)
	if status != campaign.Done || got.SMS != (campaign.Counts{Sent: 4, ConsentWithdrawn: 2, Total: 6}) || got.Email.Sent != 8 {
		t.Errorf("status %q, %+v", status, got)
	}
	if p.Got("sms", ece).Body != "" || p.Got("sms", "+905550000005").Body != "" {
		t.Error("the provider was handed a message for a number whose consent was withdrawn")
	}
	p.onceEach(12)
}

// The brief asked for people who did not buy. Ece bought after the approval,
// before her messages were due: they are not sent, and they are counted
// apart, not among those that failed. Nobody is added either: Deniz, who
// was left out for an order that is now older than the rule's days, stays out.
func TestSomebodyWhoBoughtAfterTheApprovalIsNotRemindedOfIt(t *testing.T) {
	pool, p := shop(t), startProvider(t)
	do(t, pool, "INSERT INTO customer_events (customer_id, kind, occurred_at) VALUES (1, 'purchase', now())")
	do(t, pool, "DELETE FROM customer_events WHERE customer_id = 9 AND kind = 'purchase'")
	finish(t, pool, worker(pool, p))

	if got := states(t, pool, 1); got != "sms purchased bought, email purchased bought" {
		t.Errorf("Ece's messages: %q", got)
	}
	status, got := progress(t, pool)
	if status != campaign.Done || got.SMS != (campaign.Counts{Sent: 4, Purchased: 1, Total: 5}) || got.Email != (campaign.Counts{Sent: 6, Purchased: 1, Total: 7}) {
		t.Errorf("status %q, %+v", status, got)
	}
	if p.Got("sms", ece).Body != "" || p.Got("email", "musteri1@example.com").Body != "" {
		t.Error("the provider was handed a message for somebody who bought")
	}
	if states(t, pool, 9) != "" {
		t.Error("somebody who was not on the approved list got a message")
	}
	p.onceEach(10)
}

// Only a rule that says "did not buy" is asked again. A campaign whose brief
// says nothing of the kind goes to somebody who bought a minute ago too.
func TestAPurchaseHoldsNothingBackWhenTheBriefDidNotAskForPeopleWhoDidNotBuy(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	do(t, pool, "INSERT INTO customer_events (customer_id, kind, occurred_at) VALUES (1, 'purchase', now())")
	finish(t, pool, worker(pool, p))
	if _, got := progress(t, pool); got.SMS.Sent != 6 || got.Email.Sent != 8 {
		t.Errorf("%+v, want all sent", got)
	}
	p.onceEach(14)
}

// A number that was changed or removed after the approval gets no message:
// not the old one, which may be somebody else's by now, and not the new one,
// which nobody approved.
func TestAnAddressThatIsNoLongerTheApprovedOneGetsNoMessage(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	do(t, pool, "UPDATE customers SET phone = '+905550009999' WHERE id = 1")
	do(t, pool, "UPDATE customers SET email = NULL WHERE id = 4")
	finish(t, pool, worker(pool, p))

	if got := states(t, pool, 1); got != "sms failed address, email sent " {
		t.Errorf("Ece's messages: %q", got)
	}
	if got := states(t, pool, 4); got != "sms sent , email failed address" {
		t.Errorf("the nameless witness's messages: %q", got)
	}
	if p.Got("sms", ece).Body != "" || p.Got("sms", "+905550009999").Body != "" {
		t.Error("the provider was handed a message for the old or for the new number")
	}
	p.onceEach(12)
}

// A message went to the provider and no answer came; then its consent was
// withdrawn. It gets no further try. Whether it went out is the provider's
// to say: it took it, "sent"; it did not and now will not, "consent
// withdrawn, not sent"; no answer, "result unknown", and never "not sent".
func TestAMessageInDoubtWhoseConsentIsThenWithdrawnIsNotCalledUnsent(t *testing.T) {
	for name, c := range map[string]struct {
		answers bool
		took    bool
		want    string
	}{
		"the provider took it":       {true, true, "sms sent , email sent "},
		"the provider never took it": {true, false, "sms consent_withdrawn refused, email sent "},
		// Asked again until its day is over, and only then "unknown".
		"the provider does not answer": {false, true, "sms unknown no_answer, email sent "},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			pool, p := sending(t), startProvider(t)
			w := worker(pool, p)
			w.Trip, w.Backoff = 100, time.Hour // one try, and the next one far away
			id := key(t, pool, ece)
			p.Instead(func(rw http.ResponseWriter, r *http.Request) bool {
				switch {
				case r.URL.Path == "/messages" && r.Header.Get("Idempotency-Key") == id:
					if c.took {
						p.real.ServeHTTP(httptest.NewRecorder(), r)
					}
					panic(http.ErrAbortHandler) // no answer either way
				case strings.Contains(r.URL.Path, id) && !c.answers:
					http.Error(rw, "busy", http.StatusInternalServerError)
					return true
				}
				return false
			})
			run(t, func() bool {
				return one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'") == 13 &&
					one[int](t, pool, "SELECT count(*) FROM messages WHERE id = $1 AND status = 'retrying' AND doubt AND locked_by IS NULL", id) == 1
			}, w)

			if _, err := campaign.Withdraw(ctx, pool, 1, db.SMS, time.Now()); err != nil {
				t.Fatal(err)
			}
			do(t, pool, "UPDATE messages SET next_try_at = now() WHERE id = $1", id)
			if !c.answers {
				// No answer: the message waits to be asked about again and is
				// not called anything. A day after the approval it is.
				run(t, func() bool {
					return one[int](t, pool, "SELECT count(*) FROM messages WHERE id = $1 AND status = 'retrying' AND reason = 'asking' AND locked_by IS NULL", id) == 1
				}, w)
				do(t, pool, "UPDATE messages SET created_at = created_at - interval '25 hours', next_try_at = now() WHERE id = $1", id)
			}
			finish(t, pool, w)
			if got := states(t, pool, 1); got != c.want {
				t.Errorf("Ece's messages: %q, want %q", got, c.want)
			}
			if requests := p.Requests()[id]; requests != 1 {
				t.Errorf("%d requests carried the message, want the one from before the consent was withdrawn", requests)
			}
		})
	}
}
