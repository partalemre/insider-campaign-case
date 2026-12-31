package send_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db/dbtest"
	"campaign/internal/provider"
	"campaign/internal/send"
)

// crowd is a campaign whose sms and email messages are queued. Its people are
// made up: +999 is a country code nobody has.
func crowd(t *testing.T, sms, email int) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	do(t, pool, `INSERT INTO customers (id, first_name, city, birth_date, gender, phone, email)
		SELECT n, 'Deneme', 'Trabzon', '1990-01-01', 'unspecified', '+999' || 1000000 + n, 'deneme' || n || '@example.com'
		FROM generate_series(1, $1::int) n`, max(sms, email))
	do(t, pool, `INSERT INTO consents (customer_id, channel, status, changed_at)
		SELECT id, 'sms', 'granted', now() FROM customers WHERE id <= $1
		UNION ALL SELECT id, 'email', 'granted', now() FROM customers WHERE id <= $2`, sms, email)
	do(t, pool, "INSERT INTO campaigns (brief, status, plan) VALUES ('Trabzon', 'ready', $1)",
		campaign.Plan{Rules: []campaign.Rule{{Kind: campaign.KindCity, Cities: []string{"Trabzon"}}}})
	do(t, pool, `INSERT INTO texts (campaign_id, channel, subject, body, status) VALUES
		(1, 'sms', '', 'Merhaba {{first_name}}, sepetin seni bekliyor.', 'ready'), (1, 'email', 'Konu', 'Merhaba {{first_name}},', 'ready')`)
	if err := campaign.Approve(context.Background(), pool, 1, campaign.Approval{Version: 1, SMS: sms, Email: email}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return pool
}

// threeWorkers are three workers with one lane each, so at most three
// requests of a channel are on their way at once.
func threeWorkers(pool *pgxpool.Pool, p *witness) []*send.Worker {
	var workers []*send.Worker
	for range 3 {
		w := worker(pool, p)
		w.Lanes = 1
		workers = append(workers, w)
	}
	return workers
}

// door notes when the requests of each channel came to the provider.
type door struct {
	mu   sync.Mutex
	came map[string][]time.Time
}

func (d *door) times(channel string) []time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.came[channel])
}

// watch notes every request, and lets answer have the SMS first: n counts
// them from 1, and what it returns true for does not reach the provider.
func watch(t *testing.T, pool *pgxpool.Pool, p *witness, answer func(n int, w http.ResponseWriter, r *http.Request) bool) *door {
	t.Helper()
	isSMS := map[string]bool{}
	for _, id := range one[[]string](t, pool, "SELECT array_agg(id::text) FROM messages WHERE channel = 'sms'") {
		isSMS[id] = true
	}
	d := &door{came: map[string][]time.Time{}}
	p.Instead(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/messages" {
			return false
		}
		channel := "email"
		if isSMS[r.Header.Get("Idempotency-Key")] {
			channel = "sms"
		}
		d.mu.Lock()
		d.came[channel] = append(d.came[channel], time.Now())
		n := len(d.came[channel])
		d.mu.Unlock()
		return channel == "sms" && answer(n, w, r)
	})
	return d
}

// refuse answers with a status and, unless it is empty, a Retry-After.
func refuse(w http.ResponseWriter, status int, retryAfter string) bool {
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	http.Error(w, "not now", status)
	return true
}

// atThePace fails the test unless the requests kept to a pace. In any second
// at most perSecond + Burst + 1 leave; those on their way at once may arrive
// in it as well. jumps is how often the clock jumped, and each jump may let
// another Burst + 1 out.
func atThePace(t *testing.T, what string, times []time.Time, perSecond, onTheirWay, jumps int) {
	t.Helper()
	entries := make([]provider.Entry, len(times))
	for i, at := range times {
		entries[i] = provider.Entry{Message: provider.Message{Channel: "sms"}, AcceptedAt: at}
	}
	early := send.Burst + 1
	// Two jumps are never within one second.
	most := perSecond + early + min(jumps, 1)*early + onTheirWay
	busiest := provider.Look(entries).BusiestSecond.SMS.Accepted
	if busiest > most {
		t.Errorf("%s: %d in the busiest second, want at most %d", what, busiest, most)
	}
	// It is the pace that held, not a slow machine or an early end: the whole
	// takes as long as the pace says, and not many times that.
	took := slices.MaxFunc(times, time.Time.Compare).Sub(slices.MinFunc(times, time.Time.Compare))
	least := time.Duration(len(times)-(1+jumps)*early-onTheirWay) * time.Second / time.Duration(perSecond)
	if took < least || took > 3*least {
		t.Errorf("%s: %d took %v, want at least %v and not three times that", what, len(times), took, least)
	}
	t.Logf("%s: %d in %v, %d in the busiest second (at most %d)", what, len(times), took, busiest, most)
}

// The rate is one rate, however many workers send: three workers that each
// kept to it alone would send all sixty within a second.
func TestThreeWorkersTogetherKeepToTheOneRateOfAChannel(t *testing.T) {
	t.Parallel()
	pool, p := crowd(t, 60, 60), startProvider(t)
	do(t, pool, "UPDATE channels SET per_second = 30")
	finish(t, pool, threeWorkers(pool, p)...)

	accepted := map[string][]time.Time{}
	for _, e := range p.Ledger.Entries() {
		accepted[e.Channel] = append(accepted[e.Channel], e.AcceptedAt)
	}
	atThePace(t, "SMS", accepted["sms"], 30, 3, 0)
	atThePace(t, "e-mail", accepted["email"], 30, 3, 0)
	p.onceEach(120)
}

// The settings the app runs with leave room, with any number of workers: the
// pace, the few requests that may leave ahead of their moment, and twice
// those that may be on their way at once (a clock that jumps ahead forgets
// the ones that are out, and as many again leave) add up to no more than
// the hundred a second the provider allows. The database itself refuses
// settings that do not.
func TestTheRateTheAppRunsWithStaysBelowAHundredASecond(t *testing.T) {
	pool := dbtest.New(t)
	if most := one[int](t, pool, "SELECT max(per_second + 2 * most_flying) FROM channels") + send.Burst + 1; most > 100 {
		t.Errorf("up to %d may arrive in a second, want at most 100", most)
	}
	for _, setting := range []string{"per_second = 90", "most_flying = 16", "per_second = 80, most_flying = 10"} {
		if _, err := pool.Exec(context.Background(), "UPDATE channels SET "+setting); err == nil {
			t.Errorf("the database took %s, with which more than 100 could arrive in a second", setting)
		}
	}
}

// Requests that left one after the other can arrive together, when the
// provider was slow for a moment. So only a few may be on their way at once,
// and that few is counted in the channel's row, not in a worker: six workers
// with four lanes each would otherwise have twenty-four out at a time.
func TestHoweverManyWorkersSendOnlyAFewRequestsOfAChannelAreOnTheirWayAtOnce(t *testing.T) {
	// The second row is the proof that the number in the channel's row is
	// what holds them back: with four places, four are out and no more.
	for name, c := range map[string]struct {
		setting       string
		least, atMost int
	}{
		"as the app runs":  {"", 9, 12},
		"with four places": {"most_flying = 4", 3, 4},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool, p := crowd(t, 80, 0), startProvider(t)
			if c.setting != "" {
				do(t, pool, "UPDATE channels SET "+c.setting)
			}
			var mu sync.Mutex
			out, highest := 0, 0
			watch(t, pool, p, func(int, http.ResponseWriter, *http.Request) bool {
				mu.Lock()
				out++
				highest = max(highest, out)
				mu.Unlock()
				time.Sleep(300 * time.Millisecond) // a slow provider: every request is on its way for a while
				mu.Lock()
				out--
				mu.Unlock()
				return false
			})
			var workers []*send.Worker
			for range 6 {
				w := worker(pool, p)
				w.Timeout = 5 * time.Second
				workers = append(workers, w)
			}
			finish(t, pool, workers...)

			if highest > c.atMost || highest < c.least {
				t.Errorf("%d requests were on their way at once, want from %d to %d", highest, c.least, c.atMost)
			}
			if left := one[string](t, pool, "SELECT flying::text FROM channels WHERE channel = 'sms'"); left != "{}" {
				t.Errorf("after the campaign the channel still counts requests on their way: %s", left)
			}
			p.onceEach(80)
		})
	}
}

// Every message fails once at the provider, and then all are due again at the
// same moment. They wait for their turn like messages that were never tried.
func TestTriesThatAreRepeatedKeepToTheSameRate(t *testing.T) {
	t.Parallel()
	pool, p := crowd(t, 20, 0), startProvider(t)
	do(t, pool, "UPDATE channels SET per_second = 10")
	d := watch(t, pool, p, func(n int, w http.ResponseWriter, _ *http.Request) bool { return n <= 20 && refuse(w, 500, "") })
	workers := threeWorkers(pool, p)
	for _, w := range workers {
		w.Trip = 100          // the rate is looked at here, not the pause
		w.Backoff = time.Hour // nobody comes again before all have failed
	}
	due := false
	run(t, func() bool {
		if !due && one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'retrying'") == 20 {
			do(t, pool, "UPDATE messages SET next_try_at = clock_timestamp()")
			due = true
		}
		return len(p.Ledger.Entries()) == 20
	}, workers...)

	came := d.times("sms")
	if len(came) != 40 {
		t.Fatalf("%d requests came, want two for each of the 20", len(came))
	}
	atThePace(t, "second tries", came[20:], 10, 3, 0)
	p.onceEach(20)
}

// The limiter runs on the database's clock. Its stored moment set back by an
// hour is the same as that clock jumping an hour ahead. A limiter that saves
// up unused time would now let everything out at once.
func TestAClockThatJumpsAheadGivesNoBurst(t *testing.T) {
	t.Parallel()
	pool, p := crowd(t, 60, 0), startProvider(t)
	do(t, pool, "UPDATE channels SET per_second = 20")
	jumps, last := 0, time.Time{}
	run(t, func() bool {
		taken := len(p.Ledger.Entries())
		// The first jump comes with 48 messages left, more than the bound.
		if jumps < 2 && taken >= 12 && taken < 60 && time.Since(last) > 1100*time.Millisecond {
			do(t, pool, "UPDATE channels SET next_slot = next_slot - interval '1 hour'")
			jumps, last = jumps+1, time.Now()
		}
		return taken == 60
	}, threeWorkers(pool, p)...)

	if jumps != 2 {
		t.Errorf("the clock jumped %d times before all was sent, want 2", jumps)
	}
	var accepted []time.Time
	for _, e := range p.Ledger.Entries() {
		accepted = append(accepted, e.AcceptedAt)
	}
	atThePace(t, "SMS", accepted, 20, 3, 2)
	p.onceEach(60)
}

// The provider asks one channel to wait. That channel waits as long as it was
// asked, the other goes on, and the message has lost no try.
func TestAChannelThatIsAskedToWaitWaitsThatLongAndTheOtherGoesOn(t *testing.T) {
	theirs := time.Now().Add(-365 * 24 * time.Hour) // the provider's clock is a year behind
	for _, c := range []struct {
		name, date, after string
		status            int
	}{
		{"429 with seconds", "", "1", 429},
		{"429 with a date", theirs.UTC().Format(http.TimeFormat), theirs.Add(time.Second).UTC().Format(http.TimeFormat), 429},
		{"503 with seconds", "", "1", 503},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pool, p := sending(t), startProvider(t)
			d := watch(t, pool, p, func(n int, w http.ResponseWriter, _ *http.Request) bool {
				if n > 1 {
					return false
				}
				if c.date != "" {
					w.Header().Set("Date", c.date)
				}
				return refuse(w, c.status, c.after)
			})
			w := worker(pool, p)
			w.Lanes = 1 // nothing else is on its way when the answer comes
			finish(t, pool, w)

			sms, email := d.times("sms"), d.times("email")
			if len(sms) != 7 || len(email) != 8 {
				t.Fatalf("%d SMS and %d e-mail requests, want 7 (one was refused) and 8", len(sms), len(email))
			}
			// Three seconds is room for a slow machine, not a measure.
			if waited := sms[1].Sub(sms[0]); waited < time.Second || waited > 3*time.Second {
				t.Errorf("the next SMS came after %v, want the second that was asked for", waited)
			}
			if !email[7].Before(sms[1]) {
				t.Error("the e-mails did not go on while the SMS waited")
			}
			if tried := one[int](t, pool, "SELECT count(*) FROM messages WHERE attempts = 1 AND status = 'sent'"); tried != 14 {
				t.Errorf("%d messages were sent with one try counted, want all 14", tried)
			}
			if one[string](t, pool, "SELECT reason FROM channels WHERE channel = 'sms'") != "" {
				t.Error("the channel is not open again")
			}
			p.onceEach(14)
		})
	}
}

// Only a 429 and a 503 are listened to. An hour asked for by any other error
// is not waited, and neither they nor a 503 that asks for nothing close the
// channel: they are failures, and each costs a try.
func TestARetryAfterOnAnotherErrorIsNotFollowed(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	watch(t, pool, p, func(n int, w http.ResponseWriter, _ *http.Request) bool {
		switch n {
		case 1:
			return refuse(w, 500, "3600")
		case 2:
			return refuse(w, 502, "3600")
		case 3:
			return refuse(w, 503, "")
		}
		return false
	})
	w := worker(pool, p)
	w.Trip = 100
	finish(t, pool, w)

	// The epoch grows with every pause.
	if pauses := one[int](t, pool, "SELECT epoch FROM channels WHERE channel = 'sms'"); pauses != 0 {
		t.Errorf("the channel paused %d times, want none", pauses)
	}
	if tries := one[int](t, pool, "SELECT sum(attempts) FROM messages WHERE channel = 'sms'"); tries != 9 {
		t.Errorf("%d tries were counted, want 6 and the 3 that failed", tries)
	}
	p.onceEach(14)
}

// A provider that refuses the app, or asks for a wait that cannot be
// followed, stops the channel with the reason written down. Nobody is failed
// and no try is used, however often it is tried; the pauses grow; the other
// channel is not touched; and the first good answer opens it.
func TestAChannelThatIsStoppedSaysWhyAndCostsNobodyATry(t *testing.T) {
	inTwoDays := time.Now().Add(48 * time.Hour).UTC().Format(http.TimeFormat)
	for _, c := range []struct {
		name, after, reason, detail string
		status                      int
	}{
		{"401", "", "refused", "401", 401},
		{"403, and its Retry-After is not followed", "3600", "refused", "403", 403},
		{"429 with a word", "soon", "retry_after", "soon", 429},
		{"429 with two days", inTwoDays, "retry_after", inTwoDays, 429},
		{"503 with a second more than a day", "86401", "retry_after", "86401", 503},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pool, p := sending(t), startProvider(t)
			d := watch(t, pool, p, func(_ int, w http.ResponseWriter, _ *http.Request) bool {
				return refuse(w, c.status, c.after)
			})
			w := worker(pool, p)
			w.Lanes = 1 // the first answer closes the channel, every later one is a single try
			run(t, func() bool {
				return one[int](t, pool, "SELECT pauses FROM channels WHERE channel = 'sms'") >= 5 &&
					one[int](t, pool, "SELECT count(*) FROM messages WHERE channel = 'email' AND status = 'sent'") == 8
			}, w)

			var reason, detail string
			if err := pool.QueryRow(context.Background(), "SELECT reason, detail FROM channels WHERE channel = 'sms'").Scan(&reason, &detail); err != nil {
				t.Fatal(err)
			}
			if reason != c.reason || !strings.Contains(detail, c.detail) {
				t.Errorf("the channel is closed as %q, %q; want %q with %q in it", reason, detail, c.reason, c.detail)
			}
			if touched := one[int](t, pool, "SELECT count(*) FROM messages WHERE channel = 'sms' AND (status NOT IN ('queued', 'retrying') OR attempts <> 0 OR doubt)"); touched != 0 {
				t.Errorf("%d SMS were closed, lost a try or are in doubt", touched)
			}
			if epoch := one[int](t, pool, "SELECT epoch FROM channels WHERE channel = 'email'"); epoch != 0 {
				t.Errorf("the e-mails paused %d times", epoch)
			}
			// The pauses are 30, 60, 120, 200 and 200 ms (worker's settings).
			came := d.times("sms")
			for i, least := range []time.Duration{30, 60, 120, 200} {
				if gap := came[i+1].Sub(came[i]); gap < least*time.Millisecond {
					t.Errorf("after refusal %d it was tried again in %v, want at least %d ms", i+1, gap, least)
				}
			}

			p.Instead(nil)
			finish(t, pool, w)
			if sent := one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent' AND attempts = 1"); sent != 14 {
				t.Errorf("%d messages were sent with one try counted, want all 14", sent)
			}
			if one[string](t, pool, "SELECT reason || detail FROM channels WHERE channel = 'sms'") != "" {
				t.Error("the channel is not open again")
			}
			p.onceEach(14)
		})
	}
}

// One message is alone on its channel, and the provider fails ten times, twice
// as often as a message has tries. The third failure closes the channel; from
// then on it is the channel that is tried, and the message pays nothing.
func TestAnOutageLongerThanFiveTriesFailsNobody(t *testing.T) {
	for name, fail := range map[string]func(w http.ResponseWriter) bool{
		"it answers 500": func(w http.ResponseWriter) bool { return refuse(w, 500, "") },
		"it breaks the connection": func(http.ResponseWriter) bool {
			panic(http.ErrAbortHandler)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool, p := crowd(t, 1, 0), startProvider(t)
			d := watch(t, pool, p, func(n int, w http.ResponseWriter, _ *http.Request) bool { return n <= 10 && fail(w) })
			w := worker(pool, p)
			w.Backoff, w.LongestPause = 5*time.Millisecond, 50*time.Millisecond
			finish(t, pool, w)

			var status, problem string
			var tries int
			if err := pool.QueryRow(context.Background(), "SELECT status, error, attempts FROM messages").Scan(&status, &problem, &tries); err != nil {
				t.Fatal(err)
			}
			if status != "sent" || tries != 4 || len(d.times("sms")) != 11 {
				t.Errorf("%q after %d tries and %d requests (%s); want sent after 4 (three failures and the good one) and 11",
					status, tries, len(d.times("sms")), problem)
			}
			// Three failures are counted as one pause, the seven after them as one each.
			if pauses := one[int](t, pool, "SELECT epoch FROM channels WHERE channel = 'sms'"); pauses != 8 {
				t.Errorf("the channel closed %d times, want 8", pauses)
			}
			p.onceEach(1)
		})
	}
}

// Three workers wait for a closed channel to open. Each time one message
// tries it, and the others wait for its answer.
func TestOneMessageAtATimeTriesAClosedChannelHoweverManyWorkersThereAre(t *testing.T) {
	pool, p := crowd(t, 12, 0), startProvider(t)
	do(t, pool, "UPDATE channels SET reason = 'down', paused_until = now(), pauses = 1, epoch = 1 WHERE channel = 'sms'")
	var mu sync.Mutex
	trying, open, together := false, false, 0
	d := watch(t, pool, p, func(n int, w http.ResponseWriter, _ *http.Request) bool {
		mu.Lock()
		if open {
			mu.Unlock()
			return false
		}
		if trying {
			together++
		}
		trying = true
		mu.Unlock()
		time.Sleep(50 * time.Millisecond) // time for the others to come, if they may
		mu.Lock()
		defer mu.Unlock()
		trying, open = false, n > 5
		return !open && refuse(w, 401, "")
	})
	workers := threeWorkers(pool, p)
	for _, w := range workers {
		w.Timeout = 2 * time.Second // a try that a slow machine holds up is not given up
	}
	finish(t, pool, workers...)

	if together != 0 {
		t.Errorf("%d requests came while another one was trying the channel", together)
	}
	if came := len(d.times("sms")); came != 17 {
		t.Errorf("%d requests, want 5 that were refused and one for each of the 12", came)
	}
	p.onceEach(12)
}

// Two requests are on their way. The answer to one closes the channel; then
// the other is answered. What it says is older than the pause: it neither
// opens the channel nor counts as one more failure. Only a wait it asks for
// is kept.
func TestAnAnswerToARequestFromBeforeThePauseDoesNotChangeThePause(t *testing.T) {
	for _, c := range []struct {
		name   string
		answer func(w http.ResponseWriter) bool
		status string
		tries  int
		longer bool
	}{
		{"taken", func(http.ResponseWriter) bool { return false }, "sent", 1, false},
		{"500", func(w http.ResponseWriter) bool { return refuse(w, 500, "") }, "retrying", 1, false},
		{"429 with four minutes", func(w http.ResponseWriter) bool { return refuse(w, 429, "240") }, "retrying", 0, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			pool, p := crowd(t, 2, 0), startProvider(t)
			closed := make(chan struct{})
			first := make(chan string, 1)
			watch(t, pool, p, func(n int, w http.ResponseWriter, r *http.Request) bool {
				if n > 1 {
					return refuse(w, 401, "")
				}
				first <- r.Header.Get("Idempotency-Key")
				<-closed
				return c.answer(w)
			})
			w := worker(pool, p)
			w.Timeout, w.Hold = 10*time.Second, 25*time.Second
			w.Pause, w.LongestPause = time.Minute, time.Minute // it is not tried again in this test

			const row = "SELECT concat_ws(' ', reason, epoch, pauses, failures, detail) FROM channels WHERE channel = 'sms'"
			const left = "SELECT extract(epoch FROM paused_until - clock_timestamp())::float8 FROM channels WHERE channel = 'sms'"
			var before string
			run(t, func() bool {
				if before == "" {
					if one[string](t, pool, "SELECT reason FROM channels WHERE channel = 'sms'") != "refused" {
						return false
					}
					before = one[string](t, pool, row)
					close(closed)
				}
				return one[int](t, pool, "SELECT count(*) FROM messages WHERE locked_by IS NOT NULL") == 0
			}, w)

			if after := one[string](t, pool, row); after != before {
				t.Errorf("the channel was %q and is %q, want no change", before, after)
			}
			pause := one[float64](t, pool, left)
			if c.longer && (pause < 230 || pause > 240) || !c.longer && (pause <= 0 || pause > 60) {
				t.Errorf("the channel is closed for another %.0f seconds", pause)
			}
			var status string
			var tries int
			if err := pool.QueryRow(context.Background(), "SELECT status, attempts FROM messages WHERE id = $1", <-first).Scan(&status, &tries); err != nil {
				t.Fatal(err)
			}
			if status != c.status || tries != c.tries {
				t.Errorf("the message is %q with %d tries, want %q with %d", status, tries, c.status, c.tries)
			}
		})
	}
}

// lateAnswer is a channel with one request that is still on its way when the
// channel closes. The first SMS waits until answer is closed and is then asked
// to wait four minutes; the second is refused, which closes the channel for a
// moment; later says what the others get. Two workers send, one message at a
// time, so that one goes on while the other waits.
func lateAnswer(t *testing.T, pool *pgxpool.Pool, p *witness, answer chan struct{}, later func(n int)) []*send.Worker {
	watch(t, pool, p, func(n int, w http.ResponseWriter, _ *http.Request) bool {
		switch n {
		case 1:
			<-answer
			return refuse(w, 429, "240")
		case 2:
			return refuse(w, 401, "")
		}
		later(n)
		return false
	})
	workers := threeWorkers(pool, p)[:2]
	for _, w := range workers {
		w.Batch = 1
		w.Timeout, w.Hold = 10*time.Second, 25*time.Second
	}
	return workers
}

const secondsClosed = "SELECT coalesce(extract(epoch FROM paused_until - clock_timestamp()), 0)::float8 FROM channels WHERE channel = 'sms'"

// The channel closed and opened again while a request was on its way, and the
// answer to that one asks to wait. The channel closes for it like for any
// other 429: it says why, and one message tries it afterwards. Both hang on
// the reason in its row.
func TestAChannelThatAnOldAnswerClosesAgainSaysWhy(t *testing.T) {
	pool, p := crowd(t, 3, 0), startProvider(t)
	answer, answered := make(chan struct{}), false
	run(t, func() bool {
		if !answered && one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'") == 2 {
			close(answer) // the other two are sent: the channel is open
			answered = true
		}
		return one[float64](t, pool, secondsClosed) > 200
	}, lateAnswer(t, pool, p, answer, func(int) {})...)

	if reason := one[string](t, pool, "SELECT reason FROM channels WHERE channel = 'sms'"); reason != "asked" {
		t.Errorf("the channel is closed for four minutes with the reason %q, want \"asked\"", reason)
	}
}

// A message is trying the closed channel when an older request is asked to
// wait four minutes. The good answer to the try, which left before that, does
// not take the wait away.
func TestAWaitThatWasAskedForIsKeptWhenAMessageIsAlreadyTryingTheChannel(t *testing.T) {
	pool, p := crowd(t, 3, 0), startProvider(t)
	answer, try, trying := make(chan struct{}), make(chan struct{}), make(chan struct{})
	step := 0
	run(t, func() bool {
		switch step {
		case 0:
			select {
			case <-trying:
				close(answer)
				step++
			default:
			}
		case 1:
			if one[float64](t, pool, secondsClosed) > 200 {
				close(try)
				step++
			}
		}
		return step == 2 && one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'") > 0
	}, lateAnswer(t, pool, p, answer, func(n int) {
		if n == 3 {
			close(trying)
			<-try
		}
	})...)

	if left := one[float64](t, pool, secondsClosed); left < 200 {
		t.Errorf("the channel is closed for another %.0f seconds, want the four minutes the provider asked for", left)
	}
}
