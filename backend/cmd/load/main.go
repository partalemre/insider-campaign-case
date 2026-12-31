// Command load is the part of `make test-load` that runs beside the app: it
// starts large campaigns and checks how they ended, in the app's database
// and in the provider's ledger. The workers under test are the app's own.
// Killing, freezing and restarting is done from outside, by test-load.sh.
//
// Everything comes from DATABASE_URL, PROVIDER_URL and the arguments:
//
//	load start PEOPLE     makes that many new people, approves a campaign to
//	                      all of them on both channels and prints its number
//	load midway ID        waits until the campaign is on its way, then has the
//	                      provider take the next messages and answer late
//	load held ID          fails unless somebody holds messages and does not
//	                      let go of them: the worker that was just stopped
//	load open ID          fails unless the campaign still has messages to send
//	load outage ID SECS   watches a campaign while the provider is away:
//	                      nothing may be sent, failed or unknown
//	load check ID PEOPLE  waits until the campaign is done and compares both sides
//	load requests ID      prints how many requests the provider took so far
//	load quiet ID COUNT   waits a little and fails if it took more than those:
//	                      a campaign that is done sends nothing
//	load proof ID         prints the numbers of the proof card, from the ledger;
//	                      fails when the ledger and the app differ
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/provider"
)

const (
	// limit is what a channel may send in any one second (the Case's rule).
	limit = 100
	// flowing is what a large campaign must reach in its busiest second, so
	// that "never above the limit" is not true of a queue that stood still.
	flowing = 20
	// late is how many messages midway asks the provider to answer late.
	late = 200
	// patience is how long a campaign may take beyond half the allowed speed:
	// a hold that runs out, a provider that is away, a slow machine.
	patience = 2 * time.Minute
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("load: ")
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

type load struct {
	pool     *pgxpool.Pool
	provider string
	http     http.Client
}

func run(args []string) error {
	database, address := os.Getenv("DATABASE_URL"), os.Getenv("PROVIDER_URL")
	if database == "" || address == "" {
		return errors.New("DATABASE_URL or PROVIDER_URL is empty")
	}
	var numbers [2]int
	for i, arg := range args[min(1, len(args)):] {
		n, err := strconv.Atoi(arg)
		if err != nil || n < 0 || i >= len(numbers) {
			return fmt.Errorf("%q is not a number that is expected here", arg)
		}
		numbers[i] = n
	}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Minute)
	defer stop()
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		return err
	}
	defer pool.Close()
	l := &load{pool, address, http.Client{Timeout: 10 * time.Second}}
	id, second := int64(numbers[0]), numbers[1]
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	needs := map[string]int{"start": 1, "midway": 1, "held": 1, "open": 1, "requests": 1, "quiet": 2, "outage": 2, "check": 2, "proof": 1}[verb]
	if needs == 0 || len(args) != needs+1 {
		return fmt.Errorf("unknown request %q", args)
	}
	switch verb {
	case "start":
		return l.start(ctx, numbers[0])
	case "midway":
		return l.midway(ctx, id)
	case "held":
		return l.held(ctx, id)
	case "open":
		return l.open(ctx, id)
	case "outage":
		return l.outage(ctx, id, time.Duration(second)*time.Second)
	case "requests":
		count, err := l.requests(ctx, id)
		if err == nil {
			fmt.Println(count)
		}
		return err
	case "quiet":
		return l.quiet(ctx, id, second)
	case "proof":
		return l.proof(ctx, id)
	default:
		return l.check(ctx, id, second)
	}
}

// start makes new people, stores a ready campaign to them and approves it as
// the marketer would. Every campaign has people of its own: they are born in
// a year of their own, long before anybody of the seed, and its rules are
// that age and the city. The approval names the number of messages, so it is
// refused if the audience is not exactly these people.
func (l *load) start(ctx context.Context, people int) error {
	var id int64
	now := time.Now()
	err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		var campaigns int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM campaigns").Scan(&campaigns); err != nil {
			return err
		}
		// Three years apart and asked for with a year to spare, so the turn
		// of a year in the middle of a run changes nothing.
		born := 1945 - 3*campaigns
		age := now.In(db.Istanbul).Year() - born
		// +999 is a country code nobody has. The numbers and the addresses
		// are unique, as they are made from the person's number.
		if _, err := tx.Exec(ctx, `WITH made AS (
				INSERT INTO customers (id, first_name, city, birth_date, gender, phone, email)
				SELECT n, 'Deneme', 'Trabzon', make_date($1, 1, 1), 'unspecified', '+999' || n, 'yuk' || n || '@example.com'
				FROM (SELECT greatest(max(id), 1000000) + generate_series(1, $2) AS n FROM customers) numbers
				RETURNING id)
			INSERT INTO consents (customer_id, channel, status, changed_at)
			SELECT id, channel, 'granted', now() FROM made, unnest(ARRAY['sms', 'email']) channel`, born, people); err != nil {
			return err
		}
		plan := campaign.Plan{Rules: []campaign.Rule{
			{Kind: campaign.KindCity, Cities: []string{"Trabzon"}},
			{Kind: campaign.KindAge, MinAge: age, MaxAge: age + 1},
		}}
		if err := tx.QueryRow(ctx, "INSERT INTO campaigns (brief, status, plan) VALUES ('Yük denemesi', 'ready', $1) RETURNING id", plan).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO texts (campaign_id, channel, subject, body, status) VALUES
			($1, 'sms', '', 'Merhaba {{first_name}}, sepetin seni bekliyor.', 'ready'),
			($1, 'email', 'Sepetin seni bekliyor', 'Merhaba {{first_name}}, sepetin seni bekliyor.', 'ready')`, id)
		return err
	})
	if err != nil {
		return err
	}
	if err := campaign.Approve(ctx, l.pool, id, campaign.Approval{Version: 1, SMS: people, Email: people}, now); err != nil {
		return fmt.Errorf("the approval of %d people: %w", people, err)
	}
	fmt.Println(id)
	return nil
}

// state is a campaign as the app's database has it.
type state struct {
	status                                                                 string
	queued, retrying, unknown, sent, failed, withdrawn, purchased, stopped int
	total, sms, email                                                      int // sms and email: how many of them were sent
	seconds                                                                float64
}

func (s state) open() int { return s.queued + s.retrying }

func (s state) String() string {
	return fmt.Sprintf("%s: %d sent (%d SMS, %d e-mail), %d queued, %d retrying, %d failed, %d unknown, %d withdrawn, %d purchased, %d stopped, of %d",
		s.status, s.sent, s.sms, s.email, s.queued, s.retrying, s.failed, s.unknown, s.withdrawn, s.purchased, s.stopped, s.total)
}

func (l *load) state(ctx context.Context, id int64) (s state, err error) {
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	err = l.pool.QueryRow(ctx, `SELECT c.status, count(m.id),
			count(*) FILTER (WHERE m.status = 'queued'), count(*) FILTER (WHERE m.status = 'retrying'),
			count(*) FILTER (WHERE m.status = 'unknown'), count(*) FILTER (WHERE m.status = 'sent'),
			count(*) FILTER (WHERE m.status = 'failed'), count(*) FILTER (WHERE m.status = 'consent_withdrawn'),
			count(*) FILTER (WHERE m.status = 'purchased'),
			count(*) FILTER (WHERE m.status = 'stopped'),
			count(*) FILTER (WHERE m.status = 'sent' AND m.channel = 'sms'),
			count(*) FILTER (WHERE m.status = 'sent' AND m.channel = 'email'),
			coalesce(extract(epoch FROM max(m.sent_at) - c.approved_at), 0)::float8
		FROM campaigns c LEFT JOIN messages m ON m.campaign_id = c.id WHERE c.id = $1 GROUP BY c.id`, id).
		Scan(&s.status, &s.total, &s.queued, &s.retrying, &s.unknown, &s.sent, &s.failed, &s.withdrawn, &s.purchased, &s.stopped, &s.sms, &s.email, &s.seconds)
	return s, err
}

// until asks for the campaign until it is as wanted or the time is up. The
// database may be restarting, so an error is only remembered.
func (l *load) until(ctx context.Context, id int64, most time.Duration, wanted func(state) bool) (state, error) {
	for deadline := time.Now().Add(most); ; {
		s, err := l.state(ctx, id)
		if err == nil && wanted(s) {
			return s, nil
		}
		if time.Now().After(deadline) {
			if err == nil {
				err = fmt.Errorf("campaign %d after %s is still %s", id, most, s)
			}
			return s, err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (l *load) midway(ctx context.Context, id int64) error {
	s, err := l.until(ctx, id, time.Minute, func(s state) bool { return s.sent >= s.total/20 || s.open() == 0 })
	if err != nil {
		return err
	}
	if s.open() == 0 {
		return fmt.Errorf("campaign %d is over before anything was done to it: %s", id, s)
	}
	// Whoever is stopped now has messages on their way that the provider
	// took and did not answer: the ones that could be sent twice.
	body, _ := json.Marshal(provider.Fault{Fault: "late", Times: late})
	response, err := l.http.Post(l.provider+"/faults", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the provider answered %s when asked for faults", response.Status)
	}
	log.Printf("campaign %d is on its way: %s", id, s)
	return nil
}

// held looks at who holds which messages, and again after the late answers
// have come. What the same worker still holds then is held by the one that
// was stopped. Without any, stopping it disturbed nothing.
func (l *load) held(ctx context.Context, id int64) error {
	const holds = `SELECT coalesce(array_agg(m.id::text || ' ' || m.locked_by), '{}') FROM messages m
		WHERE m.campaign_id = $1 AND m.status IN ('queued', 'retrying') AND m.locked_by IS NOT NULL`
	var before []string
	if err := l.pool.QueryRow(ctx, holds, id).Scan(&before); err != nil {
		return err
	}
	time.Sleep(4 * time.Second)
	var still int
	if err := l.pool.QueryRow(ctx, "SELECT count(*) FROM ("+holds+") h(held), unnest(h.held) one WHERE one = ANY($2)", id, before).Scan(&still); err != nil {
		return err
	}
	if still == 0 {
		return fmt.Errorf("campaign %d: the worker that was stopped held no message", id)
	}
	log.Printf("campaign %d: %d messages are held by a worker that stopped", id, still)
	return nil
}

func (l *load) open(ctx context.Context, id int64) error {
	s, err := l.until(ctx, id, time.Minute, func(state) bool { return true })
	if err != nil {
		return err
	}
	if s.open() == 0 {
		return fmt.Errorf("campaign %d was over before the disturbance was: %s", id, s)
	}
	log.Printf("campaign %d is still on its way: %s", id, s)
	return nil
}

func (l *load) outage(ctx context.Context, id int64, length time.Duration) error {
	for end := time.Now().Add(length); ; time.Sleep(time.Second) {
		s, err := l.state(ctx, id)
		if err != nil {
			return err
		}
		if s.total == 0 || s.open() != s.total {
			return fmt.Errorf("the provider is away and campaign %d is %s", id, s)
		}
		if time.Now().After(end) {
			log.Printf("campaign %d after %s without the provider: %s", id, length, s)
			return nil
		}
	}
}

// ledger is what the provider has of a campaign.
func (l *load) ledger(ctx context.Context, id int64) (provider.TagFigures, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, l.provider+"/ledger.json", nil)
	if err != nil {
		return provider.TagFigures{}, err
	}
	response, err := l.http.Do(request)
	if err != nil {
		return provider.TagFigures{}, err
	}
	defer response.Body.Close()
	var all struct {
		Campaigns []provider.TagFigures `json:"campaigns"`
	}
	if err := json.NewDecoder(response.Body).Decode(&all); err != nil {
		return provider.TagFigures{}, err
	}
	for _, one := range all.Campaigns {
		if one.Tag == strconv.FormatInt(id, 10) {
			return one, nil
		}
	}
	return provider.TagFigures{}, nil // nothing was accepted
}

func (l *load) check(ctx context.Context, id int64, people int) error {
	total := 2 * people
	most := patience + time.Duration(people)*time.Second/(limit/2)
	s, late := l.until(ctx, id, most, func(s state) bool { return s.status == campaign.Done && s.open() == 0 })
	if late != nil {
		l.explain(ctx, id, "queued", "retrying")
	}
	// Somebody who sends after the end is caught too.
	time.Sleep(2 * time.Second)
	s, err := l.state(ctx, id)
	if err != nil {
		return errors.Join(late, err)
	}
	p, err := l.ledger(ctx, id)
	if err != nil {
		return errors.Join(late, err)
	}
	log.Printf("campaign %d, database: %s, in %.0f seconds", id, s, s.seconds)
	log.Printf("campaign %d, provider: %d accepted (%d SMS, %d e-mail), %d keys, %d second messages, %d repeats of a key; busiest second: %d SMS, %d e-mail",
		id, p.Accepted, p.SMS, p.Email, p.Keys, p.SecondMessages, p.Repeats, p.BusiestSecond.SMS.Accepted, p.BusiestSecond.Email.Accepted)

	wrong := []error{late}
	must := func(holds bool, format string, values ...any) {
		if !holds {
			wrong = append(wrong, fmt.Errorf("WRONG: "+format, values...))
		}
	}
	sum := s.open() + s.unknown + s.sent + s.failed + s.withdrawn + s.purchased + s.stopped
	must(s.status == campaign.Done, "the campaign is %q, not done", s.status)
	must(s.open() == 0, "%d messages still wait", s.open())
	must(s.total == total && sum == total, "%d messages, %d in the eight states, want %d", s.total, sum, total)
	must(s.failed == 0 && s.unknown == 0 && s.sent == total, "%d failed, %d unknown, %d sent of %d", s.failed, s.unknown, s.sent, total)
	must(s.sms == p.SMS && s.email == p.Email, "the database says %d SMS and %d e-mails were sent, the provider accepted %d and %d", s.sms, s.email, p.SMS, p.Email)
	must(p.Accepted == p.Keys, "%d accepted for %d keys: a message was accepted twice", p.Accepted, p.Keys)
	must(p.SecondMessages == 0, "%d people got a second message", p.SecondMessages)
	for channel, busiest := range map[string]int{db.SMS: p.BusiestSecond.SMS.Accepted, db.Email: p.BusiestSecond.Email.Accepted} {
		must(busiest <= limit, "%s: %d accepted within one second, the limit is %d", channel, busiest, limit)
		// Asked only of a crowd. A handful of messages that waited for the
		// provider go out one by one, each when its own wait is over.
		must(busiest >= flowing || people < 10*flowing, "%s: only %d in the busiest second: nothing put the limit to the test", channel, busiest)
	}
	if s.failed+s.unknown > 0 {
		l.explain(ctx, id, "failed", "unknown")
	}
	return errors.Join(wrong...)
}

// explain prints why messages are in these states, a line for each reason.
func (l *load) explain(ctx context.Context, id int64, states ...string) {
	rows, err := l.pool.Query(ctx, `SELECT channel || ' ' || status || CASE WHEN locked_by IS NULL THEN '' ELSE ', held' END || ': ' || left(error, 200), count(*)
		FROM messages WHERE campaign_id = $1 AND status = ANY($2) GROUP BY 1 ORDER BY 2 DESC LIMIT 10`, id, states)
	if err == nil {
		var what string
		var count int
		_, err = pgx.ForEachRow(rows, []any{&what, &count}, func() error {
			log.Printf("  %d x %s", count, what)
			return nil
		})
	}
	if err != nil {
		log.Printf("the reasons could not be read: %v", err)
	}
}

// requests is how many requests of a campaign the provider took. A key that
// comes again counts too, though the provider takes it for no second message.
func (l *load) requests(ctx context.Context, id int64) (int, error) {
	p, err := l.ledger(ctx, id)
	return p.Accepted + p.Repeats, err
}

// quiet is asked after a frozen worker was let go on, when the campaign is
// done: whatever it held was sent by another, so it must send nothing. The
// count is from before it was let go on: what it sends, it sends at once.
func (l *load) quiet(ctx context.Context, id int64, before int) error {
	time.Sleep(10 * time.Second)
	after, err := l.requests(ctx, id)
	if err != nil {
		return err
	}
	if after != before {
		return fmt.Errorf("WRONG: %d requests reached the provider after campaign %d was done", after-before, id)
	}
	log.Printf("campaign %d: nothing more reached the provider", id)
	return nil
}

// entries is everything the provider's ledger has under a campaign's tag.
func (l *load) entries(ctx context.Context, id int64) ([]provider.Entry, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, l.provider+"/ledger/entries.json?tag="+strconv.FormatInt(id, 10), nil)
	if err != nil {
		return nil, err
	}
	response, err := l.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var entries []provider.Entry
	return entries, json.NewDecoder(response.Body).Decode(&entries)
}

// proof prints the numbers of the proof card of a campaign: how many people
// got how many messages, counted from the provider's own ledger by the same
// function the screen's card is made with. It fails when the ledger and the
// app's record differ, or anybody got a second message.
func (l *load) proof(ctx context.Context, id int64) error {
	entries, err := l.entries(ctx, id)
	if err != nil {
		return err
	}
	theirs := make([]campaign.LedgerEntry, len(entries))
	for i, e := range entries {
		theirs[i] = campaign.LedgerEntry{Key: e.Key, Channel: e.Channel, To: e.To, AcceptedAt: e.AcceptedAt}
	}
	proof, err := campaign.ProofOf(ctx, l.pool, id, theirs)
	if err != nil {
		return err
	}
	fmt.Printf("Kanıt kartı, kampanya %d (sayılar gönderim servisinin kendi kayıt defterinden):\n", id)
	for _, lane := range []struct {
		name string
		n    campaign.ProofLane
	}{{"SMS", proof.SMS}, {"E-posta", proof.Email}} {
		fmt.Printf("  %-8s %d kişi: hiç mesaj almayan %d, bir mesaj alan %d, iki ya da daha çok alan %d; en yoğun saniye %d (sınır %d)\n",
			lane.name+":", lane.n.People, lane.n.None, lane.n.One, lane.n.More, lane.n.Busiest, limit)
	}
	if !proof.Agrees {
		return fmt.Errorf("the ledger and the app's record differ: %d called sent and not in the ledger, %d in the ledger and not called sent", proof.OnlyOurs, proof.OnlyTheirs)
	}
	fmt.Println("  Defter ile uygulamanın kaydı aynı.")
	if proof.SMS.More+proof.Email.More > 0 {
		return fmt.Errorf("%d people got a second message", proof.SMS.More+proof.Email.More)
	}
	return nil
}
