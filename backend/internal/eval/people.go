package eval

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
)

// tables are the three plain tables that the expected audiences of
// cases.json are written against. $1 is today in Istanbul.
const tables = `WITH people AS (
	SELECT id, city, gender, extract(year FROM age($1::date, birth_date))::int AS age, $1::date - joined_on AS joined_days FROM customers
), events AS NOT MATERIALIZED (
	SELECT customer_id, kind, $1::date - (occurred_at AT TIME ZONE 'Europe/Istanbul')::date AS days_ago, category, amount, discounted FROM customer_events
), orders AS (SELECT * FROM events WHERE kind = 'purchase' AND days_ago >= 0
), carts AS (SELECT * FROM events WHERE kind = 'cart_add' AND days_ago >= 0
) `

type set = map[int64]bool

// contact is how one customer can be reached on one channel.
type contact struct{ address, consent string }

// people is what the judge knows about the customers. It is read by plain
// queries of its own and never leaves the program: results hold numbers only.
type people struct {
	contacts map[string]map[int64]contact // by channel
	holders  map[string][]int64           // by address
	names    map[int64]string
}

// readPeople also adds an index to the database, which is the measurement's
// own: without it the conditions of cases.json took seconds each.
func readPeople(ctx context.Context, pool *pgxpool.Pool) (people, error) {
	p := people{contacts: map[string]map[int64]contact{}, holders: map[string][]int64{}, names: map[int64]string{}}
	if _, err := pool.Exec(ctx, "CREATE INDEX IF NOT EXISTS eval_by_customer ON customer_events (customer_id); ANALYZE"); err != nil {
		return p, err
	}
	for channel, column := range map[string]string{db.SMS: "phone", db.Email: "email"} {
		p.contacts[channel] = map[int64]contact{}
		rows, err := pool.Query(ctx, `SELECT c.id, coalesce(c.first_name, ''), coalesce(c.`+column+`, ''), coalesce(k.status, '')
			FROM customers c LEFT JOIN consents k ON k.customer_id = c.id AND k.channel = $1`, channel)
		if err != nil {
			return p, err
		}
		var id int64
		var name string
		var c contact
		if _, err := pgx.ForEachRow(rows, []any{&id, &name, &c.address, &c.consent}, func() error {
			p.contacts[channel][id], p.names[id] = c, name
			if c.address != "" {
				p.holders[c.address] = append(p.holders[c.address], id)
			}
			return nil
		}); err != nil {
			return p, err
		}
	}
	return p, nil
}

// choose returns the customers a condition of cases.json means.
func choose(ctx context.Context, pool *pgxpool.Pool, condition string, now time.Time) (set, error) {
	rows, err := pool.Query(ctx, tables+"SELECT p.id FROM people p WHERE "+condition, db.DayStart(now, 0).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", condition, err)
	}
	chosen := set{}
	for _, id := range ids {
		chosen[id] = true
	}
	return chosen, nil
}

// Diff compares who should get a message on one channel with who would.
type Diff struct {
	Expected int `json:"expected"`
	Got      int `json:"got"`
	// How many are missing or too many, and the numbers of the first few.
	Missing    int     `json:"missing"`
	MissingIDs []int64 `json:"missing_ids"`
	Extra      int     `json:"extra"`
	ExtraIDs   []int64 `json:"extra_ids"`
	// Of those too many, the ones who did not say yes to the channel.
	NoConsent int `json:"no_consent"`
	// Expected people without a message of their own because somebody with
	// the same address refused or gets it. Not an error.
	Shared int `json:"shared"`
}

func (d Diff) wrong() int { return d.Missing + d.Extra }

const firstFew = 10

// compare judges the recipients of one channel. With loose set, who names
// the people who may be chosen, not those who must be.
func (p people) compare(channel string, who, got set, loose bool) Diff {
	d := Diff{Got: len(got), MissingIDs: []int64{}, ExtraIDs: []int64{}}
	for id := range who {
		c := p.contacts[channel][id]
		if c.consent != "granted" || c.address == "" {
			continue
		}
		if loose && !got[id] {
			continue
		}
		d.Expected++
		if got[id] {
			continue
		}
		if slices.ContainsFunc(p.holders[c.address], func(other int64) bool {
			return other != id && (got[other] || p.contacts[channel][other].consent == "refused")
		}) {
			d.Shared++
			continue
		}
		d.Missing++
		d.MissingIDs = append(d.MissingIDs, id)
	}
	for id := range got {
		c := p.contacts[channel][id]
		reachable := c.consent == "granted" && c.address != ""
		if c.consent != "granted" {
			d.NoConsent++
		}
		if !who[id] || !reachable {
			d.Extra++
			d.ExtraIDs = append(d.ExtraIDs, id)
		}
	}
	for _, ids := range []*[]int64{&d.MissingIDs, &d.ExtraIDs} {
		slices.Sort(*ids)
		*ids = (*ids)[:min(firstFew, len(*ids))]
	}
	return d
}
