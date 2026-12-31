package campaign

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
)

// A sending that starts later (BON-2). An approval for a later hour writes
// no message: the campaign waits as Scheduled, and until its hour that
// approval can be taken back (Unschedule). At the hour StartDue does what
// an approval does at once, with the same function (fire): the people of
// the frozen list who may still be sent a message, as from reads them at
// that moment, get one; nobody is added. The age of the list is not asked
// then: it was the list of the approval.

// Late is how long after its hour a campaign is still started. An app that
// was down for longer does not send, hours late, what was meant for a
// moment: the campaign waits for approval again and says why.
const Late = time.Hour

// furthestProposal is how far ahead a moment read in the brief is still
// proposed on the approval.
const furthestProposal = 60 * 24 * time.Hour

// ErrWhen means that an approval asks for a later hour and names none, one
// that cannot be read, or one that is not after now.
var ErrWhen = errors.New("the hour of the sending is empty or has passed")

// moment is when the sending of an approval starts: the zero time for now.
func (a Approval) moment(now time.Time) (time.Time, error) {
	if !a.Later {
		if a.At != "" {
			return time.Time{}, ErrWhen // an hour, and nothing that says it is meant
		}
		return time.Time{}, nil
	}
	at, err := time.ParseInLocation(AtLayout, a.At, db.Istanbul)
	if err != nil || !at.After(now) {
		return time.Time{}, ErrWhen
	}
	return at, nil
}

// asks says whether the approval asks for the hour a campaign waits for: the
// same click arriving again does, an approval for now or for another hour
// does not.
func (a Approval) asks(sendAt *time.Time) bool {
	at, err := time.ParseInLocation(AtLayout, a.At, db.Istanbul)
	return a.Later && err == nil && sendAt != nil && at.Equal(*sendAt)
}

// back takes a campaign that waits for its hour to the approval again, with
// nothing sent. why is what the marketer reads there; "" when they took the
// approval back themselves. The approval is forgotten with it: the same
// version can be approved again.
func back(ctx context.Context, tx pgx.Tx, id int64, why string) error {
	_, err := tx.Exec(ctx, `UPDATE campaigns SET status = 'ready', send_at = NULL, approved_at = NULL, approved_version = NULL, repeat = '', error = $2
		WHERE id = $1 AND status = 'scheduled'`, id, why)
	return err
}

// Unschedule takes back the approval of a campaign that waits for its hour,
// for the version the marketer sees. Once the sending has started it is too
// late (ErrSettled).
func Unschedule(ctx context.Context, pool *pgxpool.Pool, id int64, seen int) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// The same lock as the approval and the start: of a taking back and
		// a start in the same moment, one comes first and the other sees it.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(approvalLock)); err != nil {
			return err
		}
		var status string
		var version int
		err := tx.QueryRow(ctx, "SELECT status, version FROM campaigns WHERE id = $1 FOR UPDATE", id).Scan(&status, &version)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case status == Sending || status == Done:
			return ErrSettled
		case status != Scheduled || version != seen:
			return ErrChanged
		}
		return back(ctx, tx, id, "")
	})
}

// StartDue starts the sending of every campaign whose hour has come, and
// returns how many it started. It may be called by any number of programs
// at the same moment: a campaign is started once.
func StartDue(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int, error) {
	rows, err := pool.Query(ctx, "SELECT id FROM campaigns WHERE status = 'scheduled' AND send_at <= $1 ORDER BY send_at, id", now)
	if err != nil {
		return 0, err
	}
	due, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	started := 0
	var failed error
	for _, id := range due {
		// One campaign that cannot be started does not hold up the others.
		if ok, err := start(ctx, pool, id, now); err != nil {
			failed = errors.Join(failed, fmt.Errorf("campaign %d: %w", id, err))
		} else if ok {
			started++
		}
	}
	return started, failed
}

// start writes the messages of one campaign whose hour has come, in one
// transaction with the change of its state, under the lock of the approval.
// Whoever comes second finds the campaign no longer waiting and does
// nothing. A campaign that cannot be sent as it was approved goes back to
// the approval with the reason: its hour was missed by more than Late, a
// text no longer passes the check, or nobody of the list may be sent a
// message any more (a campaign never becomes "done" with nothing sent).
func start(ctx context.Context, pool *pgxpool.Pool, id int64, now time.Time) (started bool, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(approvalLock)); err != nil {
			return err
		}
		var status, repeat string
		var version int
		var at *time.Time
		err := tx.QueryRow(ctx, "SELECT status, version, send_at, repeat FROM campaigns WHERE id = $1 FOR UPDATE", id).Scan(&status, &version, &at, &repeat)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return err
		case status != Scheduled || at == nil || at.After(now):
			return nil // started by another, or taken back
		}
		hour := at.In(db.Istanbul).Format("02.01.2006 15:04")
		if now.Sub(*at) > Late {
			return back(ctx, tx, id, fmt.Sprintf("Gönderim saati (%s) geldiğinde uygulama çalışmıyordu ve üzerinden bir saatten fazla geçti. Hiçbir şey gönderilmedi; göndermek için yeniden onayla.", hour))
		}
		// The texts are checked once more, as at an approval.
		var rejected Rejected
		if err := checked(ctx, tx, id); errors.As(err, &rejected) {
			return back(ctx, tx, id, fmt.Sprintf("Gönderim saati (%s) geldiğinde mesajlarda düzeltilmesi gereken bir şey bulundu. Hiçbir şey gönderilmedi.", hour))
		} else if err != nil {
			return err
		}
		// Somebody may have had the same message from another campaign since
		// the approval. Without a choice of the marketer they get none: the
		// safer of the two.
		if repeat == "" {
			repeat = RepeatSkip
		}
		// In a transaction of its own inside this one: when nobody is left,
		// the marks it put on the list are taken back with it.
		writes, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		defer writes.Rollback(ctx)
		written, err := fire(ctx, writes, id, version, repeat, now)
		if err != nil {
			return err
		}
		if written == 0 {
			if err := writes.Rollback(ctx); err != nil {
				return err
			}
			return back(ctx, tx, id, fmt.Sprintf("Gönderim saati (%s) geldiğinde listede mesaj gönderilebilecek kimse kalmamıştı. Hiçbir şey gönderilmedi.", hour))
		}
		if err := writes.Commit(ctx); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE campaigns SET status = 'sending' WHERE id = $1 AND status = 'scheduled'", id)
		started = err == nil && tag.RowsAffected() == 1
		return err
	})
	return started && err == nil, err
}

// ScheduleLoop starts the campaigns whose hour has come, until ctx ends. It
// keeps nothing in memory: after a restart the next look finds what is due.
func ScheduleLoop(ctx context.Context, pool *pgxpool.Pool, now func() time.Time) {
	for {
		if started, err := StartDue(ctx, pool, now()); err != nil && ctx.Err() == nil {
			log.Printf("schedule: %v", err)
		} else if started > 0 {
			log.Printf("schedule: the sending of %d campaigns started at their hour", started)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
