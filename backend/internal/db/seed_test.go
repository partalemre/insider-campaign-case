package db_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
	"campaign/internal/db/dbtest"
)

func istanbul(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, db.Istanbul)
}

func fingerprint(value any) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%v", value)))
	return hex.EncodeToString(sum[:8])
}

// The seed is pinned by two fingerprints: any change to who the people are,
// or to what they did, shows up here.
//
// The first is the fingerprint of the first version of the seed, taken
// before the history was added, and it is compared with the people as that
// version had them: who they are, and what they did in the last 90 days.
// So the history changed nobody and nothing that was there: whoever a rule
// about those days chose before, it chooses now.
func TestThePeopleAreTheSameOnEveryInstallation(t *testing.T) {
	type event struct {
		Kind    string
		DaysAgo int
		Minute  int
	}
	type person struct {
		ID        int64
		FirstName string
		City      string
		BirthDate time.Time
		Gender    string
		Phone     string
		Email     string
		Consents  map[string]string
		Events    []event
	}
	var first []person
	for _, p := range db.People() {
		was := person{p.ID, p.FirstName, p.City, p.BirthDate, p.Gender, p.Phone, p.Email, p.Consents, nil}
		for _, e := range p.Events {
			if e.DaysAgo <= 90 {
				was.Events = append(was.Events, event{e.Kind, e.DaysAgo, e.Minute})
			}
		}
		first = append(first, was)
	}
	if got, want := fingerprint(first), "1a9f50feaa6b5bc0"; got != want {
		t.Errorf("the people of the first seed changed: fingerprint %s, want %s", got, want)
	}
	if got, want := fingerprint(db.People()), "c47c7a39f179bce9"; got != want {
		t.Errorf("the seed changed: fingerprint %s, want %s", got, want)
	}
	if got := len(db.People()); got != db.PeopleCount {
		t.Fatalf("%d people, want %d", got, db.PeopleCount)
	}
}

// The history is that of a shop: most people bought little and a few a lot,
// nobody did anything before they joined, and nothing that was added is
// from the last 90 days.
func TestTheHistoryIsThatOfAShop(t *testing.T) {
	var none, few, many, most, loyal, newMembers, discounted, orders int
	categories := map[string]int{}
	for _, p := range db.People() {
		bought, lastYear := 0, 0
		for _, e := range p.Events {
			if e.DaysAgo >= p.JoinedDaysAgo || e.DaysAgo > 730 || e.Category == "" {
				t.Fatalf("person %d, who joined %d days ago: the event %+v", p.ID, p.JoinedDaysAgo, e)
			}
			if e.Kind != db.Purchase {
				if e.Amount != 0 || e.Discounted {
					t.Fatalf("person %d: a cart with an amount or a discount: %+v", p.ID, e)
				}
				continue
			}
			if e.Amount < 100 || e.Amount%10 != 0 {
				t.Fatalf("person %d: an order of %d TL", p.ID, e.Amount)
			}
			bought++
			orders++
			categories[e.Category]++
			if e.Discounted {
				discounted++
			}
			if e.DaysAgo <= 365 {
				lastYear++
			}
		}
		switch {
		case bought == 0:
			none++
		case bought <= 3:
			few++
		case bought >= 10:
			many++
		}
		most = max(most, bought)
		if lastYear >= 3 {
			loyal++
		}
		if p.JoinedDaysAgo <= 75 {
			newMembers++
		}
		if p.JoinedDaysAgo < 1 || p.JoinedDaysAgo > 1500 {
			t.Fatalf("person %d joined %d days ago", p.ID, p.JoinedDaysAgo)
		}
	}
	t.Logf("%d orders; %d people with none, %d with one to three, %d with ten or more, the most %d; %d bought three times in the last year; %d new members; %d orders at a discount; by category %v",
		orders, none, few, many, most, loyal, newMembers, discounted, categories)
	if few < 4*many || many < 100 || most < 20 || none < 500 || loyal < 300 || newMembers < 50 || len(categories) != len(db.Categories) ||
		discounted < orders/5 || discounted > orders*3/5 {
		t.Errorf("the history is not that of a shop")
	}
}

func TestThePeopleIncludeTheAwkwardCases(t *testing.T) {
	var nameless, noRecord, refused int
	phones := map[string]int{}
	for _, p := range db.People() {
		if p.FirstName == "" {
			nameless++
		}
		if _, ok := p.Consents[db.SMS]; !ok {
			noRecord++
		}
		if p.Consents[db.SMS] == "refused" {
			refused++
		}
		if p.Phone != "" {
			phones[p.Phone]++
		}
	}
	var shared int
	for _, owners := range phones {
		if owners > 1 {
			shared++
		}
	}
	for name, count := range map[string]int{"people with no name": nameless, "people with no SMS consent record": noRecord,
		"people who refused SMS": refused, "phones shared by two people": shared} {
		if count < 10 {
			t.Errorf("%s: %d, want at least 10", name, count)
		}
	}
}

// eventsSince counts, in the database, the events on or after a moment.
func eventsSince(t *testing.T, pool *pgxpool.Pool, since time.Time) (count int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM customer_events WHERE occurred_at >= $1", since).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// Whoever installs early in the morning, late at night or a week later sees
// the same numbers for "the last 30 days".
func TestTheNumbersDoNotDependOnTheHourOrTheDayOfInstallation(t *testing.T) {
	var want int
	for _, p := range db.People() {
		for _, e := range p.Events {
			if e.DaysAgo <= 30 {
				want++
			}
		}
	}
	for name, now := range map[string]time.Time{
		"five past midnight":   istanbul(2026, 12, 30, 0, 5),
		"five to midnight":     istanbul(2026, 12, 30, 23, 55),
		"a week later at noon": istanbul(2027, 1, 6, 12, 0),
	} {
		pool := dbtest.New(t)
		if err := db.Seed(context.Background(), pool, now); err != nil {
			t.Fatal(err)
		}
		if got := eventsSince(t, pool, db.DayStart(now, 30)); got != want {
			t.Errorf("installed at %s: %d events in the last 30 days, want %d", name, got, want)
		}
		if future := eventsSince(t, pool, db.DayStart(now, 0)); future != 0 {
			t.Errorf("installed at %s: %d events on or after the day of installation, want none", name, future)
		}
	}
}

func TestASecondStartChangesNothing(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	first := istanbul(2026, 12, 30, 9, 0)
	if err := db.Seed(ctx, pool, first); err != nil {
		t.Fatal(err)
	}
	before := eventsSince(t, pool, db.DayStart(first, 30))

	// Started again eight days later.
	if err := db.Seed(ctx, pool, first.AddDate(0, 0, 8)); err != nil {
		t.Fatal(err)
	}
	if after := eventsSince(t, pool, db.DayStart(first, 30)); after != before {
		t.Errorf("the events moved: %d before, %d after the second start", before, after)
	}
	var installedOn time.Time
	var people int
	if err := pool.QueryRow(ctx, "SELECT (SELECT installed_on FROM installation), (SELECT count(*) FROM customers)").Scan(&installedOn, &people); err != nil {
		t.Fatal(err)
	}
	if got := installedOn.Format(time.DateOnly); got != "2026-12-30" || people != db.PeopleCount {
		t.Errorf("after the second start: installed on %s with %d people, want 2026-12-30 with %d", got, people, db.PeopleCount)
	}
}

func TestReadyOnlyAfterMigrationsAndSeed(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t) // has the schema, no seed
	if ready, err := db.Ready(ctx, pool); err != nil || ready {
		t.Fatalf("before the seed: ready=%v err=%v, want not ready", ready, err)
	}
	if err := db.Seed(ctx, pool, time.Now()); err != nil {
		t.Fatal(err)
	}
	if ready, err := db.Ready(ctx, pool); err != nil || !ready {
		t.Fatalf("after the seed: ready=%v err=%v, want ready", ready, err)
	}
}

// A copy of the app that was installed before the later migrations has
// campaigns in it. The newer program must start on it: the migration runs,
// the old rows stay, and the new state can be stored.
func TestTheLaterMigrationsRunOnADatabaseThatHasCampaigns(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	// Back to the database as the first migration left it, with rows.
	if _, err := pool.Exec(ctx, `ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check;
		ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check CHECK (status IN
			('understanding', 'asking', 'writing', 'ready', 'sending', 'done', 'failed'));
		ALTER TABLE campaigns DROP COLUMN answers, DROP COLUMN answers_before;
		DROP TABLE spend;
		ALTER TABLE customers DROP COLUMN joined_on;
		ALTER TABLE customer_events DROP COLUMN category, DROP COLUMN amount, DROP COLUMN discounted;
		ALTER TABLE installation DROP COLUMN seed_version;
		ALTER TABLE texts DROP COLUMN edited, DROP COLUMN accepted, DROP COLUMN checking, DROP COLUMN corrected;
		DROP TRIGGER campaigns_count_the_change ON campaigns;
		DROP FUNCTION count_the_change();
		ALTER TABLE campaigns DROP COLUMN rev;
		DROP TRIGGER campaigns_keep_a_stop ON campaigns;
		DROP FUNCTION keep_a_stop();
		ALTER TABLE campaigns DROP COLUMN stopped_at;
		DROP TABLE workers;
		DROP INDEX messages_sent, messages_waiting, messages_open, messages_by_address;
		ALTER TABLE messages DROP CONSTRAINT messages_status_check;
		ALTER TABLE messages ADD CONSTRAINT messages_status_check CHECK (status IN
			('queued', 'retrying', 'unknown', 'sent', 'failed', 'consent_withdrawn'));
		ALTER TABLE messages DROP COLUMN reason, DROP COLUMN attempts, DROP COLUMN doubt, DROP COLUMN next_try_at;
		DROP TABLE channels;
		DROP TRIGGER texts_keep_what_waits ON texts;
		DROP TRIGGER campaigns_keep_what_waits ON campaigns;
		DROP FUNCTION keep_the_texts_that_wait();
		DROP FUNCTION keep_the_list_that_waits() CASCADE;
		DROP FUNCTION keep_the_waiting_campaign();
		ALTER TABLE campaigns DROP COLUMN send_at;
		DROP TRIGGER texts_keep_what_was_approved ON texts;
		DROP TRIGGER campaigns_keep_the_approved ON campaigns;
		DROP TABLE recipients;
		DROP FUNCTION keep_what_was_approved();
		DROP FUNCTION keep_the_approved_campaign();
		ALTER TABLE campaigns DROP COLUMN listed_at, DROP COLUMN listed_version, DROP COLUMN repeat;
		ALTER TABLE texts DROP COLUMN earlier, DROP COLUMN second, DROP COLUMN made_for;
		ALTER TABLE campaigns DROP COLUMN locked_by;
		DELETE FROM schema_migrations WHERE version > 1;
		INSERT INTO campaigns (brief, status) VALUES ('eski bir istek', 'ready'), ('bir başkası', 'done')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO campaigns (brief, status) VALUES ('yeni', 'chosen')"); err == nil {
		t.Fatal("the old schema took the new state; this test would prove nothing")
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	// The old campaigns have no answers, which is an empty list and not nothing.
	var version, old int
	pool.QueryRow(ctx, `SELECT (SELECT max(version) FROM schema_migrations),
		(SELECT count(*) FROM campaigns WHERE status IN ('ready', 'done') AND answers = '[]')`).Scan(&version, &old)
	if version != db.Latest() || old != 2 {
		t.Errorf("at migration %d with %d of the old campaigns; want %d and 2", version, old, db.Latest())
	}
	if _, err := pool.Exec(ctx, "INSERT INTO campaigns (brief, status) VALUES ('yeni', 'chosen')"); err != nil {
		t.Errorf("the new state after the migration: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO campaigns (brief, status) VALUES ('yeni', 'bitti')"); err == nil {
		t.Error("a state that does not exist was stored")
	}
}

// An installation that has the first version of the seed is brought up to
// date at its next start: the same people, now with their joining day and
// their whole history, dated from the day it was installed, and its
// campaigns are still there. After that it is the installation a fresh
// start gives.
func TestAnOlderSeedIsBroughtUpToDate(t *testing.T) {
	ctx := context.Background()
	installed := istanbul(2026, 12, 20, 9, 0)
	people := db.People()[:400]
	state := func(pool *pgxpool.Pool) (got string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT md5(
			(SELECT string_agg(id || ' ' || coalesce(joined_on::text, 'none'), ',' ORDER BY id) FROM customers) ||
			(SELECT string_agg(customer_id || ' ' || kind || ' ' || occurred_at || ' ' || category || ' ' || amount || ' ' || discounted, ','
				ORDER BY customer_id, kind, occurred_at, category, amount) FROM customer_events) ||
			(SELECT installed_on::text || ' ' || seed_version FROM installation))`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	fresh := dbtest.New(t)
	if err := db.SeedPeople(ctx, fresh, installed, people); err != nil {
		t.Fatal(err)
	}

	// The same installation as the first seed left it, with a campaign.
	old := dbtest.New(t)
	if err := db.SeedPeople(ctx, old, installed, people); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(ctx, `UPDATE installation SET seed_version = 1;
		UPDATE customers SET joined_on = NULL;
		DELETE FROM customer_events WHERE occurred_at < (SELECT installed_on - 90 FROM installation);
		UPDATE customer_events SET category = '', amount = 0, discounted = false;
		INSERT INTO campaigns (brief, status) VALUES ('eski bir istek', 'done')`); err != nil {
		t.Fatal(err)
	}
	if ready, err := db.Ready(ctx, old); err != nil || ready {
		t.Fatalf("with the older seed: ready %v, %v; want not ready", ready, err)
	}
	if state(old) == state(fresh) {
		t.Fatal("the older installation is the fresh one already; this test would prove nothing")
	}
	// Ten days later the newer program starts on it, and then once more.
	for range 2 {
		if err := db.SeedPeople(ctx, old, installed.AddDate(0, 0, 10), people); err != nil {
			t.Fatal(err)
		}
	}
	var campaigns int
	old.QueryRow(ctx, "SELECT count(*) FROM campaigns").Scan(&campaigns)
	if ready, err := db.Ready(ctx, old); state(old) != state(fresh) || campaigns != 1 || err != nil || !ready {
		t.Errorf("after the start: the same as a fresh installation %v, %d campaigns, ready %v (%v)", state(old) == state(fresh), campaigns, ready, err)
	}
}
