package send_test

import (
	"context"
	"maps"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/provider"
	"campaign/internal/send"
)

// witness is the mock provider itself: its routes, its faults and its ledger
// in a file, behind a door that a test can shut, open again, and put
// something in front of. What reached a person is asked of its ledger, never
// of the app's own tables.
type witness struct {
	URL    string
	Ledger *provider.Ledger
	Faults *provider.Faults

	t       *testing.T
	address string
	real    http.Handler
	mu      sync.Mutex
	server  *http.Server
	instead func(w http.ResponseWriter, r *http.Request) bool
	posts   map[string]int // a key -> how many requests came with it, taken or not
}

func startProvider(t *testing.T) *witness {
	t.Helper()
	ledger, err := provider.Open(filepath.Join(t.TempDir(), "ledger.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ledger.Close() })
	p := &witness{t: t, Ledger: ledger, Faults: provider.NewFaults(nil), posts: map[string]int{}}
	p.real = provider.Handler(ledger, p.Faults)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p.address = listener.Addr().String()
	p.URL = "http://" + p.address
	p.serve(listener)
	t.Cleanup(p.Stop)
	return p
}

func (p *witness) serve(listener net.Listener) {
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		instead := p.instead
		if r.Method == http.MethodPost && r.URL.Path == "/messages" {
			p.posts[r.Header.Get("Idempotency-Key")]++
		}
		p.mu.Unlock()
		if instead != nil && instead(w, r) {
			return
		}
		p.real.ServeHTTP(w, r)
	})}
	p.mu.Lock()
	p.server = server
	p.mu.Unlock()
	go server.Serve(listener)
}

// Stop shuts the door: every connection is closed and no new one is taken,
// as when the provider's program is not running.
func (p *witness) Stop() {
	p.mu.Lock()
	server := p.server
	p.server = nil
	p.mu.Unlock()
	if server != nil {
		server.Close()
	}
}

// Start opens the door again, at the same address, with the same ledger.
func (p *witness) Start() {
	p.t.Helper()
	listener, err := net.Listen("tcp", p.address)
	if err != nil {
		p.t.Fatal(err)
	}
	p.serve(listener)
}

// Instead puts f in front of the provider. A request that f answers (it
// returns true) does not reach the provider.
func (p *witness) Instead(f func(w http.ResponseWriter, r *http.Request) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.instead = f
}

// Fault asks the provider for a fault on purpose.
func (p *witness) Fault(fault provider.Fault) {
	p.t.Helper()
	if err := p.Faults.Ask(fault); err != nil {
		p.t.Fatal(err)
	}
}

// Figures is what the ledger says about everything the provider took.
func (p *witness) Figures() provider.Figures {
	return provider.Look(p.Ledger.Entries())
}

// Requests says how many requests came with each key, whatever became of them.
func (p *witness) Requests() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.posts)
}

// Came says how often each key came that the provider took.
func (p *witness) Came() map[string]int {
	came := map[string]int{}
	for _, e := range p.Ledger.Entries() {
		came[e.Key] = e.Came
	}
	return came
}

// Got returns the message the provider took for a channel and an address.
func (p *witness) Got(channel, to string) provider.Message {
	for _, e := range p.Ledger.Entries() {
		if e.Channel == channel && e.To == to {
			return e.Message
		}
	}
	return provider.Message{}
}

// onceEach fails the test unless the provider took want messages, each key
// once, and no address got a second message under another key. A key that
// came again is fine: that is a try that was repeated, not a second message.
func (p *witness) onceEach(want int) {
	p.t.Helper()
	if f := p.Figures(); f.Accepted != want || f.Keys != want || f.SecondMessages != 0 {
		p.t.Errorf("the provider took %d messages under %d keys, %d of them a second message to an address; want %d, %d and 0",
			f.Accepted, f.Keys, f.SecondMessages, want, want)
	}
}

// sending is a campaign over the ten witnesses with its 14 messages queued:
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

// worker is a worker with the waits of a test: the same rules, a hundred
// times faster.
func worker(pool *pgxpool.Pool, p *witness) *send.Worker {
	w := send.New(pool, p.URL)
	w.Timeout, w.Hold = 500*time.Millisecond, 3*time.Second
	w.Backoff, w.Pause, w.LongestPause = 20*time.Millisecond, 30*time.Millisecond, 200*time.Millisecond
	w.Idle = 5 * time.Millisecond
	return w
}

func progress(t *testing.T, pool *pgxpool.Pool) (string, campaign.Progress) {
	t.Helper()
	view, err := campaign.Load(context.Background(), pool, 1, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return view.Status, *view.Sending
}

// run lets the workers work, as their programs do, until enough holds, and
// then stops them the way `docker compose stop` does. It fails the test when
// enough does not hold in time.
func run(t *testing.T, enough func() bool, workers ...*send.Worker) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	var wait sync.WaitGroup
	for _, w := range workers {
		wait.Add(1)
		go func() { defer wait.Done(); w.Run(ctx) }()
	}
	deadline := time.Now().Add(30 * time.Second)
	for !enough() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	wait.Wait()
	if !enough() {
		t.Fatal("the workers did not get there in 30 seconds")
	}
}

// finish lets the workers work until the campaign is done.
func finish(t *testing.T, pool *pgxpool.Pool, workers ...*send.Worker) {
	t.Helper()
	run(t, func() bool { return one[string](t, pool, "SELECT status FROM campaigns WHERE id = 1") == campaign.Done }, workers...)
}

// one asks the database for one value.
func one[T any](t *testing.T, pool *pgxpool.Pool, question string, args ...any) (value T) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), question, args...).Scan(&value); err != nil {
		t.Fatalf("%s: %v", question, err)
	}
	return value
}

// do changes something in the database.
func do(t *testing.T, pool *pgxpool.Pool, statement string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), statement, args...); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}
