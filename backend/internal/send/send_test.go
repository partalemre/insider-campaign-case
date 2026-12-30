package send_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/send"
)

// provider is a stand-in for the sending service. It records every request
// it gets, by idempotency key, and answers as told.
type provider struct {
	*httptest.Server
	mu       sync.Mutex
	accepted map[string]int    // key -> how many times it arrived
	bodies   map[string]string // recipient -> the text it got
	answer   func(w http.ResponseWriter, to string)
}

func startProvider(t *testing.T) *provider {
	t.Helper()
	p := &provider{accepted: map[string]int{}, bodies: map[string]string{}}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var message struct{ Channel, To, Subject, Body, Tag string }
		json.NewDecoder(r.Body).Decode(&message)
		p.mu.Lock()
		p.accepted[r.Header.Get("Idempotency-Key")]++
		p.bodies[message.Channel+" "+message.To] = message.Body
		answer := p.answer
		p.mu.Unlock()
		if answer != nil {
			answer(w, message.To)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(p.Close)
	return p
}

// keys and body say what arrived so far. They take the lock: the handler of
// a request whose client gave up waiting has no order with the test otherwise.
func (p *provider) keys() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.accepted)
}

func (p *provider) body(to string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bodies[to]
}

// sending is a campaign over the ten witnesses with its 15 messages queued:
// nine of them live in İstanbul, 7 may get the SMS and 8 the e-mail.
func sending(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	now := time.Now()
	if err := db.SeedPeople(ctx, pool, now, db.People()[:10]); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO campaigns (brief, status, plan) VALUES ('İstanbul', 'ready', '{"parts":[],"questions":[],"rules":[{"kind":"city","city":"İstanbul"}]}')`,
		`INSERT INTO texts (campaign_id, channel, subject, body, status) VALUES
			(1, 'sms', '', 'Merhaba {{first_name}}, sepetin seni bekliyor.', 'ready'), (1, 'email', 'Konu', 'Merhaba {{first_name}},', 'ready')`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := campaign.Approve(ctx, pool, 1, campaign.Approval{Version: 1, SMS: 7, Email: 8}, now); err != nil {
		t.Fatal(err)
	}
	return pool
}

func progress(t *testing.T, pool *pgxpool.Pool) (string, campaign.Progress) {
	t.Helper()
	view, err := campaign.Load(context.Background(), pool, 1, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return view.Status, *view.Sending
}

// drain lets a worker work until the queue is empty.
func drain(t *testing.T, w *send.Worker) {
	t.Helper()
	for {
		taken, err := w.Once(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if taken == 0 {
			return
		}
	}
}

func TestEveryQueuedMessageIsSentOnceAndTheCampaignIsDone(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	drain(t, send.New(pool, p.URL))

	status, got := progress(t, pool)
	if status != campaign.Done || got.SMS != (campaign.Counts{Sent: 7, Total: 7}) || got.Email != (campaign.Counts{Sent: 8, Total: 8}) {
		t.Errorf("status %q, %+v", status, got)
	}
	if len(p.keys()) != 15 {
		t.Errorf("the provider got %d different keys, want 15", len(p.keys()))
	}
	// The name is filled in; the witness with no name gets the bare greeting.
	if got := p.body("sms +905550000001"); got != "Merhaba Ece, sepetin seni bekliyor." {
		t.Errorf("Ece got %q", got)
	}
	if got := p.body("sms +905550000004"); got != "Merhaba, sepetin seni bekliyor." {
		t.Errorf("the witness with no name got %q", got)
	}
}

func TestTwoWorkersAtOnceSendEachMessageOnceAndFinishTheCampaign(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	var wait sync.WaitGroup
	for range 2 {
		w := send.New(pool, p.URL)
		w.Batch = 2 // small batches, so the two really interleave
		wait.Add(1)
		go func() { defer wait.Done(); drain(t, w) }()
	}
	wait.Wait()

	for key, times := range p.keys() {
		if times != 1 {
			t.Errorf("the key %s reached the provider %d times", key, times)
		}
	}
	if status, got := progress(t, pool); status != campaign.Done || len(p.keys()) != 15 || got.SMS.Sent+got.Email.Sent != 15 {
		t.Errorf("status %q, %d keys at the provider, %+v", status, len(p.keys()), got)
	}
}

func TestWhatTheProviderSaysDecidesTheState(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	p.answer = func(w http.ResponseWriter, to string) {
		switch to {
		case "+905550000001": // the provider says no
			http.Error(w, `{"error":"no such number"}`, http.StatusBadRequest)
		case "+905550000004": // the provider does not answer in time
			time.Sleep(300 * time.Millisecond)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}
	w := send.New(pool, p.URL)
	w.Timeout = 100 * time.Millisecond
	drain(t, w)

	status, got := progress(t, pool)
	want := campaign.Counts{Sent: 5, Failed: 1, Unknown: 1, Total: 7}
	if status != campaign.Done || got.SMS != want {
		t.Errorf("status %q, SMS %+v, want done with %+v", status, got.SMS, want)
	}
	// A message with an unknown result is not sent a second time.
	drain(t, w)
	for key, times := range p.keys() {
		if times != 1 {
			t.Errorf("the key %s reached the provider %d times", key, times)
		}
	}
}

// A worker took messages and stopped. Nobody knows whether they went out.
func TestAMessageWhoseWorkerStoppedBecomesUnknownAndOnlyItsHolderMayWrite(t *testing.T) {
	ctx := context.Background()
	pool, p := sending(t), startProvider(t)

	// The first worker is slow: its hold runs out before the provider answers.
	slow := send.New(pool, p.URL)
	slow.Batch, slow.Hold = 1, 50*time.Millisecond
	p.answer = func(w http.ResponseWriter, to string) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusAccepted)
	}
	if taken, err := slow.Once(ctx); err != nil || taken != 1 {
		t.Fatalf("the slow worker took %d: %v", taken, err)
	}
	// The provider accepted it, but the result came after the hold ran out,
	// so the slow worker could not write "sent".
	var status string
	pool.QueryRow(ctx, "SELECT status FROM messages WHERE locked_by IS NOT NULL").Scan(&status)
	if status != "queued" {
		t.Fatalf("after the late answer the message is %q; want still queued, held by nobody able to write", status)
	}

	p.answer = nil
	drain(t, send.New(pool, p.URL))
	_, got := progress(t, pool)
	if got.SMS.Unknown+got.Email.Unknown != 1 || got.SMS.Sent+got.Email.Sent != 14 {
		t.Errorf("%+v, want one unknown and 14 sent", got)
	}
	for key, times := range p.keys() {
		if times != 1 {
			t.Errorf("the key %s reached the provider %d times", key, times)
		}
	}
}

func TestRender(t *testing.T) {
	for _, c := range []struct{ text, name, want string }{
		{"Merhaba {{first_name}}, sepetin bekliyor.", "Ece", "Merhaba Ece, sepetin bekliyor."},
		{"Merhaba {{first_name}}, sepetin bekliyor.", "", "Merhaba, sepetin bekliyor."},
		{"{{first_name}}, sepetin bekliyor.", "Nur Banu", "Nur Banu, sepetin bekliyor."},
	} {
		if got := campaign.Render(c.text, c.name); got != c.want {
			t.Errorf("Render(%q, %q) = %q, want %q", c.text, c.name, got, c.want)
		}
	}
}
