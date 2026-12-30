package campaign

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"campaign/internal/db"
)

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// query collects the values of a statement, so that every value travels as a
// parameter and none is ever pasted into the SQL text.
type query struct{ args []any }

func (q *query) arg(value any) string {
	q.args = append(q.args, value)
	return fmt.Sprintf("$%d", len(q.args))
}

// matches is the condition the audience rules put on a customer c. It is
// built from the closed list of rule kinds; nothing the model wrote becomes
// SQL. "The last N days" starts at midnight in Istanbul, N days ago.
func (q *query) matches(rules []Rule, now time.Time) string {
	conditions := []string{"true"}
	for _, r := range rules {
		switch r.Kind {
		case KindEvent:
			not := ""
			if r.Negated {
				not = "NOT "
			}
			conditions = append(conditions, fmt.Sprintf(
				"%sEXISTS (SELECT 1 FROM customer_events e WHERE e.customer_id = c.id AND e.kind = %s AND e.occurred_at >= %s)",
				not, q.arg(r.Event), q.arg(db.DayStart(now, r.Days))))
		case KindCity:
			conditions = append(conditions, "c.city = "+q.arg(r.City))
		}
	}
	return strings.Join(conditions, " AND ")
}

// reachable is the condition that a customer c may be sent a message on a
// channel: they said yes to it and have an address for it. A refusal and a
// missing consent record both fail it. This is added by code to every
// channel, whatever the plan says.
func reachable(channel string) string {
	address := "c.phone"
	if channel == db.Email {
		address = "c.email"
	}
	return fmt.Sprintf(`(%s IS NOT NULL AND EXISTS (SELECT 1 FROM consents k
		WHERE k.customer_id = c.id AND k.channel = '%s' AND k.status = 'granted'))`, address, channel)
}

// Count says how many people the rules match, and how many of them will get
// a message on each channel.
func Count(ctx context.Context, conn querier, rules []Rule, now time.Time) (Audience, error) {
	var q query
	where := q.matches(rules, now)
	var a Audience
	err := conn.QueryRow(ctx, fmt.Sprintf(`SELECT count(*), count(*) FILTER (WHERE %s), count(*) FILTER (WHERE %s)
		FROM customers c WHERE %s`, reachable(db.SMS), reachable(db.Email), where), q.args...).Scan(&a.Matching, &a.SMS, &a.Email)
	return a, err
}

// Enqueue writes the messages of a campaign to the queue: one for every
// person the rules match who can be reached on a channel, with the text, the
// name and the address as they are at this moment. It returns how many it
// wrote for each channel.
//
// The approval calls it today. Scheduled sending will call the same function
// later, at the scheduled moment.
func Enqueue(ctx context.Context, tx pgx.Tx, campaignID int64, now time.Time) (sms, email int, err error) {
	var plan Plan
	var version int
	if err := tx.QueryRow(ctx, "SELECT plan, version FROM campaigns WHERE id = $1", campaignID).Scan(&plan, &version); err != nil {
		return 0, 0, err
	}
	written := map[string]int{}
	for _, channel := range []string{db.SMS, db.Email} {
		address := "c.phone"
		if channel == db.Email {
			address = "c.email"
		}
		q := query{args: []any{campaignID, version, channel}}
		tag, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO messages (campaign_id, campaign_version, customer_id, channel, text_id, first_name, address)
			SELECT $1, $2, c.id, $3, t.id, c.first_name, %s
			FROM customers c, texts t
			WHERE t.campaign_id = $1 AND t.channel = $3 AND %s AND %s`, address, reachable(channel), q.matches(plan.Rules, now)), q.args...)
		if err != nil {
			return 0, 0, err
		}
		written[channel] = int(tag.RowsAffected())
	}
	return written[db.SMS], written[db.Email], nil
}
