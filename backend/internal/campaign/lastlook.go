package campaign

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
)

// The approval sends to a frozen list, and the messages may wait in the
// queue for a while: for a slower channel, for another try, for a provider
// that is away. In that time somebody may withdraw a consent, lose or change
// an address, or buy what the message was to remind them of. So the worker
// looks once more right before a message goes out (LastLook), and anybody
// may withdraw a consent at any moment (Withdraw).
//
// The look asks from, the one place that decides who may be messaged, with
// today's records. Nobody is added by it, people are only held back.

// Look is what a last look says about one recipient on one channel.
type Look struct {
	// Why no message may go to them on the channel today; "" when one may.
	// The reasons are those of from: "refused", "no_consent", "no_address"
	// or "shared_refused" (somebody else with the same number or address
	// said no).
	Blocked string
	// Their number or address on the channel today; "" when they have none.
	// It is compared with the one that was approved.
	Address string
	// The plan asks for people who did not buy, and by today they have.
	Bought bool
}

// LastLook looks at people of a campaign once more, for one channel. Their
// consent and their address are read as from reads them, so a refusal of
// somebody else at the same number or address counts here too. Of the rules
// of the plan only those are asked again that say "did not buy": somebody
// who bought since the approval does not want to be reminded of it. No other
// rule is asked again (a birthday that is over, a place among the first
// hundred that somebody else took): the list was approved as it was.
//
// Somebody who is no longer a customer at all is missing from the answer.
func LastLook(ctx context.Context, conn querier, campaignID int64, channel string, people []int64, now time.Time) (map[int64]Look, error) {
	var plan Plan
	if err := conn.QueryRow(ctx, "SELECT plan FROM campaigns WHERE id = $1", campaignID).Scan(&plan); err != nil {
		return nil, err
	}
	var didNotBuy []Rule
	for _, r := range plan.Rules {
		if r.Kind == KindEvent && r.Negated && r.Event == db.Purchase {
			didNotBuy = append(didNotBuy, r)
		}
	}
	address := "phone"
	if channel == db.Email {
		address = "email"
	}
	q := query{args: []any{people}}
	q.conditions(didNotBuy, now)
	// fits is "fits every rule that was asked": here, has still not bought.
	// "shared" is not a reason here: whose message goes to a shared address
	// was settled at the approval, and the others on the list have none.
	rows, err := conn.Query(ctx, fmt.Sprintf(`SELECT c.id, CASE WHEN c.why_%[1]s = 'shared' THEN '' ELSE c.why_%[1]s END, coalesce(c.%[2]s, ''), NOT c.fits
		FROM %[3]s`, channel, address, q.from("(SELECT * FROM customers WHERE id = ANY($1)) c")), q.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	looks := map[int64]Look{}
	for rows.Next() {
		var id int64
		var look Look
		if err := rows.Scan(&id, &look.Blocked, &look.Address, &look.Bought); err != nil {
			return nil, err
		}
		looks[id] = look
	}
	return looks, rows.Err()
}

// Withdraw writes down that a customer no longer wants messages on a
// channel. From then on no message of any campaign is handed over for them
// on it, nor for anybody else who has the same number or address: the queue
// is looked at again before messages go out, and a look is at most a second
// old when a request leaves (Worker.Fresh). A request that is already on
// its way is not called back. It says whether the customer exists.
func Withdraw(ctx context.Context, pool *pgxpool.Pool, customerID int64, channel string, now time.Time) (bool, error) {
	tag, err := pool.Exec(ctx, `INSERT INTO consents (customer_id, channel, status, changed_at)
		SELECT id, $2, 'refused', $3 FROM customers WHERE id = $1
		ON CONFLICT (customer_id, channel) DO UPDATE SET status = 'refused', changed_at = excluded.changed_at`, customerID, channel, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
