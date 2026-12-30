package send_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/llm"
	"campaign/internal/send"
)

// provider is a stand-in for the sending service. It records every request
// it gets, by idempotency key, and answers as told.
type provider struct {
	*httptest.Server
	mu       sync.Mutex
	accepted map[string]int    // key -> how many times it arrived
	bodies   map[string]string // recipient -> the text it got
	subjects map[string]string // recipient -> the subject it got
	answer   func(w http.ResponseWriter, to string)
}

func startProvider(t *testing.T) *provider {
	t.Helper()
	p := &provider{accepted: map[string]int{}, bodies: map[string]string{}, subjects: map[string]string{}}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var message struct{ Channel, To, Subject, Body, Tag string }
		json.NewDecoder(r.Body).Decode(&message)
		p.mu.Lock()
		p.accepted[r.Header.Get("Idempotency-Key")]++
		p.bodies[message.Channel+" "+message.To] = message.Body
		p.subjects[message.Channel+" "+message.To] = message.Subject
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
// nine of them live in İstanbul, 6 get the SMS and 8 the e-mail. (A seventh
// said yes to the SMS and shares a phone with a witness who said no.)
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
	if err := campaign.Approve(ctx, pool, 1, campaign.Approval{Version: 1, SMS: 6, Email: 8}, now); err != nil {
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
	if status != campaign.Done || got.SMS != (campaign.Counts{Sent: 6, Total: 6}) || got.Email != (campaign.Counts{Sent: 8, Total: 8}) {
		t.Errorf("status %q, %+v", status, got)
	}
	if len(p.keys()) != 14 {
		t.Errorf("the provider got %d different keys, want 14", len(p.keys()))
	}
	// The name is filled in; the witness with no name gets the bare greeting.
	// The name is put in, and the way out is added by code to every message.
	if got := p.body("sms +905550000001"); got != "Merhaba Ece, sepetin seni bekliyor.\nRet için RET yaz 0000'a gönder." {
		t.Errorf("Ece got %q", got)
	}
	if got := p.body("sms +905550000004"); got != "Merhaba, sepetin seni bekliyor.\nRet için RET yaz 0000'a gönder." {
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
	if status, got := progress(t, pool); status != campaign.Done || len(p.keys()) != 14 || got.SMS.Sent+got.Email.Sent != 14 {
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
	want := campaign.Counts{Sent: 4, Failed: 1, Unknown: 1, Total: 6}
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
	if got.SMS.Unknown+got.Email.Unknown != 1 || got.SMS.Sent+got.Email.Sent != 13 {
		t.Errorf("%+v, want one unknown and 13 sent", got)
	}
	for key, times := range p.keys() {
		if times != 1 {
			t.Errorf("the key %s reached the provider %d times", key, times)
		}
	}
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
	drain(t, send.New(pool, p.URL))
	p.mu.Lock()
	defer p.mu.Unlock()
	mails := 0
	for to, subject := range p.subjects {
		if !strings.HasPrefix(to, "email ") {
			continue
		}
		mails++
		if subject != "İyi ki bizimlesiniz" {
			t.Errorf("%s got the subject %q", to, subject)
		}
	}
	if mails != 8 {
		t.Errorf("%d e-mails reached the provider, want 8", mails)
	}
}

// The check runs once more right before a message is handed over. A text
// that would not pass any more (here: changed behind the approval, to one
// with a placeholder in the subject and a link in the SMS) is not sent to
// anybody: its messages fail, with the reason, and the provider gets none.
func TestTheWorkerChecksTheTextOnceMoreBeforeItSends(t *testing.T) {
	pool, p := sending(t), startProvider(t)
	for _, change := range []string{
		"UPDATE texts SET subject = 'Seni özledik, {{first_name}}' WHERE channel = 'email'",
		"UPDATE texts SET body = body || ' 24.co/k' WHERE channel = 'sms'",
	} {
		if _, err := pool.Exec(context.Background(), change); err != nil {
			t.Fatal(err)
		}
	}
	drain(t, send.New(pool, p.URL))
	if arrived := len(p.keys()); arrived != 0 {
		t.Errorf("%d messages reached the provider, want none", arrived)
	}
	status, got := progress(t, pool)
	if status != campaign.Done || got.SMS != (campaign.Counts{Failed: 6, Total: 6}) || got.Email != (campaign.Counts{Failed: 8, Total: 8}) {
		t.Errorf("status %q, %+v", status, got)
	}
	var problem string
	pool.QueryRow(context.Background(), "SELECT error FROM messages WHERE channel = 'sms' LIMIT 1").Scan(&problem)
	if !strings.Contains(problem, "link") {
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
