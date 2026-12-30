package campaign

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
)

var (
	ErrNotFound = errors.New("no such campaign")
	// ErrChanged means that what the marketer approved is no longer what
	// would be sent.
	ErrChanged = errors.New("the campaign changed since it was seen")
	// ErrNobody means that nobody would get a message, so there is nothing
	// to approve, or nobody to write to.
	ErrNobody = errors.New("the campaign has no recipient")
	// ErrNoAudience means that the campaign's audience is not known: it is
	// still being read, a question is open, or it could not be prepared.
	ErrNoAudience = errors.New("the audience of the campaign is not known")
)

// Create stores a brief. Preparing it starts by itself: PrepareLoop finds it.
func Create(ctx context.Context, pool *pgxpool.Pool, brief string) (int64, error) {
	var id int64
	err := pool.QueryRow(ctx, "INSERT INTO campaigns (brief) VALUES ($1) RETURNING id", brief).Scan(&id)
	return id, err
}

// List returns every campaign, the newest first.
func List(ctx context.Context, pool *pgxpool.Pool) ([]Summary, error) {
	rows, err := pool.Query(ctx, `SELECT c.id, c.brief, c.status, c.created_at,
			(SELECT count(*) FROM messages m WHERE m.campaign_id = c.id AND m.status = 'sent')
		FROM campaigns c ORDER BY c.id DESC`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s Summary, err error) {
		err = row.Scan(&s.ID, &s.Brief, &s.Status, &s.CreatedAt, &s.Sent)
		s.CreatedAt = s.CreatedAt.UTC()
		return s, err
	})
	if list == nil {
		list = []Summary{}
	}
	return list, err
}

// Load builds the view of one campaign from the database alone. Whatever the
// screen shows comes from here, so a reload shows the same thing.
func Load(ctx context.Context, pool *pgxpool.Pool, id int64, now time.Time) (View, error) {
	view := View{ID: id, Rules: []RuleView{}, Questions: []string{}, Texts: []TextView{}}
	var plan *Plan
	err := pool.QueryRow(ctx, "SELECT brief, status, version, error, created_at, written_by, plan FROM campaigns WHERE id = $1", id).
		Scan(&view.Brief, &view.Status, &view.Version, &view.Error, &view.CreatedAt, &view.WrittenBy, &plan)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, ErrNotFound
	} else if err != nil {
		return View{}, err
	}
	view.CreatedAt = view.CreatedAt.UTC()
	view.Parts = []Part{{Text: view.Brief, Rules: []int{}}}

	if plan != nil {
		view.Parts, view.Questions = plan.Parts, plan.Questions
		for _, r := range plan.Rules {
			scope := "message"
			if r.Audience() {
				scope = "audience"
			}
			view.Rules = append(view.Rules, RuleView{Scope: scope, Reading: r.Reading(), About: r.About()})
		}
		// While a question is open nobody knows who the campaign is for.
		if len(plan.Questions) == 0 {
			audience, err := Count(ctx, pool, plan.Rules, now)
			if err != nil {
				return View{}, err
			}
			view.Audience = &audience
		}
	}

	rows, err := pool.Query(ctx, `SELECT id, channel, language, variant, subject, body, status, written_by
		FROM texts WHERE campaign_id = $1 ORDER BY id`, id)
	if err != nil {
		return View{}, err
	}
	texts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t TextView, err error) {
		err = row.Scan(&t.ID, &t.Channel, &t.Language, &t.Variant, &t.Subject, &t.Body, &t.Status, &t.WrittenBy)
		t.BodyNamed, t.BodyNameless = Render(t.Body, SampleName), Render(t.Body, "")
		return t, err
	})
	if err != nil {
		return View{}, err
	}
	view.Texts = append(view.Texts, texts...)

	if view.Status == Sending || view.Status == Done {
		progress, err := progressOf(ctx, pool, id)
		if err != nil {
			return View{}, err
		}
		view.Sending = &progress
	}
	return view, nil
}

// progressOf counts the messages by channel and state. Nothing is stored as
// a counter: the total is the sum of the rows, so it cannot disagree.
func progressOf(ctx context.Context, pool *pgxpool.Pool, id int64) (Progress, error) {
	rows, err := pool.Query(ctx, "SELECT channel, status, count(*) FROM messages WHERE campaign_id = $1 GROUP BY channel, status", id)
	if err != nil {
		return Progress{}, err
	}
	var progress Progress
	var channel, status string
	var count int
	_, err = pgx.ForEachRow(rows, []any{&channel, &status, &count}, func() error {
		counts := &progress.SMS
		if channel == db.Email {
			counts = &progress.Email
		}
		switch status {
		case "queued":
			counts.Queued = count
		case "retrying":
			counts.Retrying = count
		case "unknown":
			counts.Unknown = count
		case "sent":
			counts.Sent = count
		case "failed":
			counts.Failed = count
		case "consent_withdrawn":
			counts.ConsentWithdrawn = count
		}
		counts.Total += count
		return nil
	})
	return progress, err
}

// StartWriting is the marketer saying "this is the audience I meant": only
// now are the texts written. The new state and the two empty texts are one
// transaction, and the campaign's row is held while it is looked at, so two
// clicks, two tabs or coming back later write the texts once: whoever comes
// second finds the campaign past "chosen" and changes nothing.
//
// Nothing is written for an audience that is not known, or for nobody.
func StartWriting(ctx context.Context, pool *pgxpool.Pool, id int64, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var status string
		var plan *Plan
		err := tx.QueryRow(ctx, "SELECT status, plan FROM campaigns WHERE id = $1 FOR UPDATE", id).Scan(&status, &plan)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case status == Writing || status == Ready || status == Sending || status == Done:
			return nil // asked for before
		case status != Chosen || plan == nil:
			return ErrNoAudience
		}
		audience, err := Count(ctx, tx, plan.Rules, now)
		if err != nil {
			return err
		}
		if audience.Matching == 0 {
			return ErrNobody
		}
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET status = 'writing' WHERE id = $1", id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO texts (campaign_id, channel) VALUES ($1, $2), ($1, $3)", id, db.SMS, db.Email)
		return err
	})
}

// Approve starts the sending. Marking the campaign approved and writing its
// messages to the queue are one transaction: both happen or neither.
//
// seen is what the marketer was looking at. If the campaign has another
// version by now, or the number of recipients on a channel is not what they
// saw, nothing is written and ErrChanged comes back. A campaign that would
// reach nobody is not approved either: with no message to send it would be
// "done" at once, having done nothing. The same approval arriving a second
// time changes nothing and is not an error.
func Approve(ctx context.Context, pool *pgxpool.Pool, id int64, seen Approval, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE campaigns SET status = 'sending', approved_at = $3, approved_version = version
			WHERE id = $1 AND status = 'ready' AND version = $2`, id, seen.Version, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var approved *int
			err := tx.QueryRow(ctx, "SELECT approved_version FROM campaigns WHERE id = $1", id).Scan(&approved)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				return ErrNotFound
			case err != nil:
				return err
			case approved != nil && *approved == seen.Version:
				return nil // already approved, by this same click arriving twice
			}
			return ErrChanged
		}
		sms, email, err := Enqueue(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if sms+email == 0 {
			return ErrNobody // rolls the approval back too
		}
		if sms != seen.SMS || email != seen.Email {
			return ErrChanged // rolls the approval back too
		}
		return nil
	})
}

// Cities returns the cities that exist in the data.
func Cities(ctx context.Context, pool *pgxpool.Pool) (map[string]bool, error) {
	rows, err := pool.Query(ctx, "SELECT DISTINCT city FROM customers")
	if err != nil {
		return nil, err
	}
	cities := map[string]bool{}
	var city string
	_, err = pgx.ForEachRow(rows, []any{&city}, func() error { cities[city] = true; return nil })
	return cities, err
}
