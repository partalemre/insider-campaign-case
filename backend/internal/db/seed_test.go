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

// The seed is pinned by a fingerprint: any change to who the people are, or
// to what they did, shows up here.
func TestThePeopleAreTheSameOnEveryInstallation(t *testing.T) {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%v", db.People())))
	const want = "1a9f50feaa6b5bc0"
	if got := hex.EncodeToString(sum[:8]); got != want {
		t.Fatalf("the seed changed: fingerprint %s, want %s", got, want)
	}
	if got := len(db.People()); got != db.PeopleCount {
		t.Fatalf("%d people, want %d", got, db.PeopleCount)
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

// A copy of the app that was installed before the second and the third
// migration has campaigns in it. The newer program must start on it: the migration runs,
// the old rows stay, and the new state can be stored.
func TestTheLaterMigrationsRunOnADatabaseThatHasCampaigns(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	// Back to the database as the first migration left it, with rows.
	if _, err := pool.Exec(ctx, `ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check;
		ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check CHECK (status IN
			('understanding', 'asking', 'writing', 'ready', 'sending', 'done', 'failed'));
		ALTER TABLE campaigns DROP COLUMN answers;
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
