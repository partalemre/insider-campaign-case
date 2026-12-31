package campaign

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
)

// ErrNotSending is the answer to a stop of a campaign that is not being
// sent: not approved yet, done already, or stopped before.
var ErrNotSending = errors.New("the campaign is not being sent")

// Stop ends the sending of a campaign, for good, in one statement:
//
//   - the campaign is marked as stopped. The worker's gate reads that mark
//     in the statement that lets a request leave, so none leaves after it;
//   - every message that was never handed to the provider is "stopped" at
//     once, whoever holds it: a worker that still has it finds at the gate
//     that it is no longer waiting;
//   - a message that may have reached the provider (doubt) is not called
//     anything here. It is due at once, and the worker that takes it asks
//     the provider to cancel its key: "accepted" is sent, "cancelled" is
//     stopped, and without an answer it is asked again.
//
// This is the one place besides the worker that writes the state of a
// message, and it writes only messages no request was ever made for.
func Stop(ctx context.Context, pool *pgxpool.Pool, id int64) error {
	var found, stopped bool
	err := pool.QueryRow(ctx, `WITH stop AS (
			UPDATE campaigns SET stopped_at = now() WHERE id = $1 AND status = 'sending' AND stopped_at IS NULL RETURNING id
		), unsent AS (
			UPDATE messages SET status = 'stopped', reason = 'stopped', error = 'the sending was stopped before this message was handed over',
				locked_by = NULL, locked_until = NULL, next_try_at = NULL
			WHERE campaign_id = (SELECT id FROM stop) AND status IN ('queued', 'retrying') AND NOT doubt
		), asked AS (
			UPDATE messages SET next_try_at = NULL
			WHERE campaign_id = (SELECT id FROM stop) AND status IN ('queued', 'retrying') AND doubt
		)
		SELECT EXISTS (SELECT 1 FROM campaigns WHERE id = $1), EXISTS (SELECT 1 FROM stop)`, id).Scan(&found, &stopped)
	switch {
	case err != nil:
		return err
	case !found:
		return ErrNotFound
	case !stopped:
		return ErrNotSending
	}
	return nil
}

// Bought writes down that a customer bought something just now, so that it
// can be tried what a campaign for people who "did not buy" does with them.
// The purchase is one the campaign's own rule counts: of its category, at
// its kind of price. It says whether the customer exists.
func Bought(ctx context.Context, pool *pgxpool.Pool, campaignID, customerID int64, now time.Time) (bool, error) {
	var stored []byte
	if err := pool.QueryRow(ctx, "SELECT plan FROM campaigns WHERE id = $1", campaignID).Scan(&stored); errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	} else if err != nil {
		return false, err
	}
	var plan Plan
	if len(stored) > 0 {
		if err := json.Unmarshal(stored, &plan); err != nil {
			return false, err
		}
	}
	category, discounted := "", false
	for _, rule := range plan.Rules {
		if rule.Kind == KindEvent && rule.Event == db.Purchase && rule.Negated {
			if len(rule.Categories) > 0 {
				category = rule.Categories[0]
			}
			discounted = rule.Price == "discounted_only"
			break
		}
	}
	tag, err := pool.Exec(ctx, `INSERT INTO customer_events (customer_id, kind, occurred_at, category, amount, discounted)
		SELECT id, $2, $3, $4, 100, $5 FROM customers WHERE id = $1`, customerID, db.Purchase, now, category, discounted)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ProofOf sets the sending service's own ledger beside the app's record of
// a campaign. theirs is every acceptance the ledger has under the
// campaign's tag. People are counted by the number or address the approval
// wrote down for them, so a second message to the same address shows as
// "two or more" whatever key it came with.
func ProofOf(ctx context.Context, pool *pgxpool.Pool, id int64, theirs []LedgerEntry) (Proof, error) {
	type place struct{ channel, to string }
	got, keys, times := map[place]int{}, map[string]bool{}, map[string][]time.Time{}
	for _, entry := range theirs {
		got[place{entry.Channel, entry.To}]++
		keys[entry.Key] = true
		times[entry.Channel] = append(times[entry.Channel], entry.AcceptedAt)
	}
	proof := Proof{}
	lane := func(channel string) *ProofLane {
		if channel == db.SMS {
			return &proof.SMS
		}
		return &proof.Email
	}
	rows, err := pool.Query(ctx, "SELECT id::text, channel, address, status FROM messages WHERE campaign_id = $1", id)
	if err != nil {
		return Proof{}, err
	}
	var key, channel, address, status string
	ours := 0
	_, err = pgx.ForEachRow(rows, []any{&key, &channel, &address, &status}, func() error {
		l := lane(channel)
		l.People++
		switch n := got[place{channel, address}]; {
		case n == 0:
			l.None++
		case n == 1:
			l.One++
		default:
			l.More++
		}
		if status == "sent" {
			if keys[key] {
				ours++
			} else {
				proof.OnlyOurs++
			}
		}
		return nil
	})
	if err != nil {
		return Proof{}, err
	}
	proof.OnlyTheirs = len(keys) - ours
	proof.Agrees = proof.OnlyOurs == 0 && proof.OnlyTheirs == 0
	proof.SMS.Busiest, proof.Email.Busiest = busiest(times[db.SMS]), busiest(times[db.Email])
	return proof, nil
}

// busiest is the most moments that lie within one second of each other. The
// second starts at any moment, not at a full second of the clock: fifty at
// the end of one and fifty at the start of the next are a hundred.
func busiest(times []time.Time) int {
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	most, from := 0, 0
	for to := range times {
		for times[to].Sub(times[from]) >= time.Second {
			from++
		}
		most = max(most, to-from+1)
	}
	return most
}
