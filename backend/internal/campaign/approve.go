package campaign

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
)

// What is read is what goes out. When the texts are ready the people who
// would get a message are written down (freeze): that list, with the version
// of the campaign it was made for, is what the marketer reads and approves.
// An approval sends to the people of the list who may still be sent a
// message, and to nobody else.

// ListAge is how old a list may be when it is approved.
const ListAge = 24 * time.Hour

var (
	// ErrStale means that the campaign has no list for the version it has
	// now, or one older than ListAge: nothing is sent, a new list is made
	// (Refresh) and the marketer looks at that one.
	ErrStale = errors.New("the list of recipients is too old, or of another version")
	// ErrChoose means that people of the list were already sent the same
	// message by another campaign and the approval does not say what to do
	// about them.
	ErrChoose = errors.New("people of the list were already sent this message: skip them or send again")
	// ErrAllHadIt means that the marketer chose not to send to those who
	// already had the message, and that is everybody.
	ErrAllHadIt = errors.New("everybody on the list was already sent this message")
)

// The choices of Approval.Repeat.
const (
	RepeatSkip = "skip"
	RepeatSend = "send"
)

// Why somebody on the list got no message at the approval after all, besides
// the reasons of from (ChannelText.Blocked).
const (
	DroppedLeft   = "left"   // they no longer fit the rules
	DroppedRepeat = "repeat" // another campaign sent them the same message, and the marketer chose not to send it again
)

// One approval at a time, whatever the campaign: two campaigns with the same
// text, approved in the same moment, must not both find that nobody had it.
const approvalLock = 7305001

// earlier is, for a row r of recipients, the messages with the same text
// that other campaigns wrote for the same person on the same channel. This
// is the one place that says what "the same message" is (decision 40): the
// same channel, the same subject and body letter for letter as they are
// stored (the name is not yet in them), to the same customer or to the
// number or address that customer has today, in a state in which it reached
// them or still may: not one that failed for good, and not one that was
// held back because the consent was withdrawn. Of the two texts of a
// campaign (second.go) only the one the person gets, or got, counts.
//
// The number counts as well as the customer because "one message to an
// address" holds inside one campaign only: two people who share a phone and
// are in the audiences of two campaigns would both get the same SMS on it.
// The two ways are asked one after the other, each by an index of its own:
// as one condition with "or" every message of the other campaign was read
// for every person of the list. In the second way the campaign and the
// channel are written so that no index can serve them ("+ 0", "|| ”"):
// only the one that begins with the address is left. A planner whose
// numbers are from before the tables filled otherwise takes the index by
// campaign for it and reads the whole earlier campaign for every person.
const earlier = `FROM texts mine
	JOIN texts other ON other.channel = mine.channel AND other.subject = mine.subject AND other.body = mine.body AND other.campaign_id <> mine.campaign_id
	JOIN customers me ON me.id = r.customer_id
	JOIN LATERAL (
		SELECT m.sent_at, m.created_at FROM messages m
		WHERE m.campaign_id = other.campaign_id AND m.channel = other.channel AND m.text_id = other.id
			AND m.customer_id = r.customer_id AND m.status IN ('queued', 'retrying', 'sent', 'unknown')
		UNION ALL
		SELECT m.sent_at, m.created_at FROM messages m
		WHERE m.address = CASE r.channel WHEN 'sms' THEN me.phone ELSE me.email END
			AND m.campaign_id + 0 = other.campaign_id AND m.channel || '' = other.channel AND m.text_id = other.id
			AND m.status IN ('queued', 'retrying', 'sent', 'unknown')
	) m ON true
	WHERE mine.campaign_id = r.campaign_id AND mine.channel = r.channel AND mine.second = r.second`

// freeze writes the list of the campaign anew: everybody who would get a
// message now, on each channel, as from says it. The caller holds the
// campaign's row.
func freeze(ctx context.Context, tx pgx.Tx, id int64, now time.Time) error {
	var plan Plan
	if err := tx.QueryRow(ctx, "SELECT plan FROM campaigns WHERE id = $1", id).Scan(&plan); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM recipients WHERE campaign_id = $1", id); err != nil {
		return err
	}
	for _, channel := range []string{db.SMS, db.Email} {
		q := query{args: []any{id, channel}}
		q.conditions(plan.Rules, now)
		if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO recipients (campaign_id, customer_id, channel)
			SELECT $1::bigint, c.id, $2::text FROM %s WHERE c.fits AND c.why_%s = ''`, q.from("customers c"), channel), q.args...); err != nil {
			return err
		}
	}
	if err := share(ctx, tx, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE campaigns SET listed_at = $2, listed_version = version WHERE id = $1", id, now)
	return err
}

// fresh says whether a list may be approved: it was made for this version
// and is not older than ListAge.
func fresh(version int, listedVersion *int, listedAt *time.Time, now time.Time) bool {
	return listedVersion != nil && *listedVersion == version && listedAt != nil && now.Sub(*listedAt) <= ListAge
}

// Refresh makes the list anew when the campaign waits for approval and its
// list may not be approved (fresh). When there was a list before, the
// version goes up with the new one: a screen that still shows the old list
// cannot approve the new one unseen. It says whether it made a list.
func Refresh(ctx context.Context, pool *pgxpool.Pool, id int64, now time.Time) (made bool, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var status string
		var version int
		var listedVersion *int
		var listedAt *time.Time
		err := tx.QueryRow(ctx, "SELECT status, version, listed_version, listed_at FROM campaigns WHERE id = $1 FOR UPDATE", id).
			Scan(&status, &version, &listedVersion, &listedAt)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case status != Ready || fresh(version, listedVersion, listedAt, now):
			return nil
		}
		if listedAt != nil {
			if _, err := tx.Exec(ctx, "UPDATE campaigns SET version = version + 1 WHERE id = $1", id); err != nil {
				return err
			}
		}
		made = true
		return freeze(ctx, tx, id, now)
	})
	return made, err
}

// Approve starts the sending. Marking the campaign approved and writing its
// messages to the queue are one transaction: both happen or neither.
//
// seen is what the marketer was looking at. Nothing is written when the
// campaign has another version by now, when the list they saw is not the
// list (its numbers differ), or when the list is too old (ErrStale). The
// messages are written for the people of the list only, and only for those
// who may be sent one at this moment, as from says it: somebody who
// withdrew a consent since, lost the address or no longer fits the rules is
// marked on the list with the reason and gets nothing, and everybody else
// gets their message. Nobody who is not on the list gets one, whoever fits
// the rules by now.
//
// When people of the list already had the same message from another
// campaign, the approval has to say what to do about them (ErrChoose). A
// campaign that would reach nobody is not approved: with no message to send
// it would be "done" at once, having done nothing. The same approval
// arriving again changes nothing and is not an error.
func Approve(ctx context.Context, pool *pgxpool.Pool, id int64, seen Approval, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(approvalLock)); err != nil {
			return err
		}
		var status string
		var version int
		var approved, listedVersion *int
		var listedAt, sendAt *time.Time
		err := tx.QueryRow(ctx, "SELECT status, version, approved_version, listed_version, listed_at, send_at FROM campaigns WHERE id = $1 FOR UPDATE", id).
			Scan(&status, &version, &approved, &listedVersion, &listedAt, &sendAt)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case status == Scheduled && approved != nil && *approved == seen.Version && !seen.asks(sendAt):
			return ErrWaits // it waits for another hour than this approval asks for: taken back first
		case approved != nil && *approved == seen.Version:
			return nil // already approved, by this same click arriving again
		case status != Ready || version != seen.Version:
			return ErrChanged
		case seen.Repeat != "" && seen.Repeat != RepeatSkip && seen.Repeat != RepeatSend:
			return ErrNoSuch
		}
		// Now, or at a later moment that has not come yet (schedule.go).
		at, err := seen.moment(now)
		if err != nil {
			return err
		}
		switch {
		case listedAt == nil:
			// A campaign that was ready before there were lists: its list is
			// made now, and the numbers the marketer saw must be the numbers
			// of this list, as the rule was until then.
			if err := freeze(ctx, tx, id, now); err != nil {
				return err
			}
		case !fresh(version, listedVersion, listedAt, now):
			return ErrStale
		}
		// The texts are checked once more, in the transaction that queues them.
		if err := checked(ctx, tx, id); err != nil {
			return err
		}
		// The list they saw is this list.
		var sms, email, had int
		if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FILTER (WHERE r.channel = 'sms'), count(*) FILTER (WHERE r.channel = 'email'),
			count(*) FILTER (WHERE EXISTS (SELECT 1 %s)) FROM recipients r WHERE r.campaign_id = $1`, earlier), id).Scan(&sms, &email, &had); err != nil {
			return err
		}
		if sms != seen.SMS || email != seen.Email {
			return ErrChanged
		}
		if had > 0 && seen.Repeat == "" {
			return ErrChoose
		}
		// For a later hour nothing is written now: the messages are written
		// at that hour, of the list as it may be sent to then (StartDue).
		// Whether there is anybody at all is asked the same way all the
		// same, and what that wrote is taken back.
		writes := tx
		if !at.IsZero() {
			if writes, err = tx.Begin(ctx); err != nil {
				return err
			}
			defer writes.Rollback(ctx)
		}
		written, err := fire(ctx, writes, id, version, seen.Repeat, now)
		if err != nil {
			return err
		}
		if written == 0 {
			if seen.Repeat == RepeatSkip && had > 0 {
				return ErrAllHadIt // rolls everything back
			}
			return ErrNobody
		}
		if !at.IsZero() {
			if err := writes.Rollback(ctx); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE campaigns SET status = 'scheduled', send_at = $2, approved_at = $3, approved_version = version, repeat = $4, error = ''
				WHERE id = $1`, id, at, now, seen.Repeat)
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE campaigns SET status = 'sending', approved_at = $2, approved_version = version, repeat = $3, error = '' WHERE id = $1",
			id, now, seen.Repeat)
		return err
	})
}

// fire writes the messages of an approved campaign, at the moment its
// sending starts: at the approval, or at the hour it was approved for. With
// repeat "skip" the people of the list who already had the same message are
// marked first and get none. It returns how many messages it wrote.
func fire(ctx context.Context, tx pgx.Tx, id int64, version int, repeat string, now time.Time) (int, error) {
	if repeat == RepeatSkip {
		if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE recipients r SET dropped = '%s' WHERE r.campaign_id = $1 AND r.dropped = '' AND EXISTS (SELECT 1 %s)`,
			DroppedRepeat, earlier), id); err != nil {
			return 0, err
		}
	}
	return enqueue(ctx, tx, id, version, now)
}

// enqueue writes the messages of a campaign to the queue: one for everybody
// on its list who may be sent a message on that channel at this moment, with
// the text, the name and the address as they are now. Who may be sent one is
// asked of from once more, with today's records; whoever is on the list and
// may not is marked with the reason. It returns how many messages it wrote.
//
// The approval calls it (through fire), and so does the start of a campaign
// that was approved for a later hour, at that hour.
func enqueue(ctx context.Context, tx pgx.Tx, id int64, version int, now time.Time) (int, error) {
	var plan Plan
	if err := tx.QueryRow(ctx, "SELECT plan FROM campaigns WHERE id = $1", id).Scan(&plan); err != nil {
		return 0, err
	}
	// The people of the list are held while they are looked at and written:
	// the two statements below each read the customers as they are at that
	// moment, and a number that became somebody else's between them would
	// get two messages, one for each.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM customers c WHERE c.id IN (SELECT customer_id FROM recipients WHERE campaign_id = $1)
		ORDER BY c.id FOR SHARE OF c`, id); err != nil {
		return 0, err
	}
	written := 0
	for _, channel := range []string{db.SMS, db.Email} {
		address := "c.phone"
		if channel == db.Email {
			address = "c.email"
		}
		q := query{args: []any{id, channel}}
		q.conditions(plan.Rules, now)
		people := q.from("customers c")
		if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE recipients r SET dropped = CASE WHEN NOT c.fits THEN '%[3]s' ELSE c.why_%[2]s END
			FROM %[1]s WHERE r.campaign_id = $1 AND r.channel = $2 AND r.customer_id = c.id AND r.dropped = ''
				AND (NOT c.fits OR c.why_%[2]s <> '')`, people, channel, DroppedLeft), q.args...); err != nil {
			return 0, err
		}
		tag, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO messages (campaign_id, campaign_version, customer_id, channel, text_id, first_name, address)
			SELECT $1::bigint, $3::int, c.id, $2::text, t.id, c.first_name, %s
			FROM recipients r JOIN customers c ON c.id = r.customer_id JOIN texts t ON t.campaign_id = $1 AND t.channel = $2 AND t.second = r.second
			WHERE r.campaign_id = $1 AND r.channel = $2 AND r.dropped = ''`, address), id, channel, version)
		if err != nil {
			return 0, err
		}
		written += int(tag.RowsAffected())
	}
	return written, nil
}

// listOf is the list of a campaign as the screen shows it; nil while there
// is none. While the campaign waits for approval it also says how many of
// the list already had the same message, counted at this moment.
func listOf(ctx context.Context, pool querier, id int64, status string) (*Recipients, error) {
	var at *time.Time
	list := Recipients{Dropped: []Drop{}}
	if err := pool.QueryRow(ctx, "SELECT listed_at, repeat FROM campaigns WHERE id = $1", id).Scan(&at, &list.Choice); err != nil || at == nil {
		return nil, err
	}
	list.At = at.UTC()
	rows, err := pool.Query(ctx, "SELECT channel, dropped, count(*) FROM recipients WHERE campaign_id = $1 GROUP BY channel, dropped ORDER BY channel DESC, dropped", id)
	if err != nil {
		return nil, err
	}
	var channel, dropped string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&channel, &dropped, &n}, func() error {
		if channel == db.SMS {
			list.SMS += n
		} else {
			list.Email += n
		}
		if dropped != "" {
			list.Dropped = append(list.Dropped, Drop{Channel: channel, Why: dropped, N: n})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	list.Fresh = Channels{SMS: list.SMS, Email: list.Email}
	if status != Ready {
		return &list, nil
	}
	rows, err = pool.Query(ctx, fmt.Sprintf(`SELECT r.channel, count(*), max(h.at) FROM recipients r
		CROSS JOIN LATERAL (SELECT max(COALESCE(m.sent_at, m.created_at)) AS at %s) h
		WHERE r.campaign_id = $1 AND h.at IS NOT NULL GROUP BY r.channel`, earlier), id)
	if err != nil {
		return nil, err
	}
	var last time.Time
	_, err = pgx.ForEachRow(rows, []any{&channel, &n, &last}, func() error {
		if channel == db.SMS {
			list.Repeat.SMS, list.Fresh.SMS = n, list.SMS-n
		} else {
			list.Repeat.Email, list.Fresh.Email = n, list.Email-n
		}
		if at := last.UTC(); list.RepeatAt == nil || at.After(*list.RepeatAt) {
			list.RepeatAt = &at
		}
		return nil
	})
	return &list, err
}
