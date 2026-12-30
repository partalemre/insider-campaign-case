package campaign

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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
	// ErrUnconfirmed means that the plan sends to everyone, or promises
	// something, that the model proposed by itself and the marketer has not
	// accepted.
	ErrUnconfirmed = errors.New("a proposal of the model has not been accepted")
	// ErrSettled means that the texts have been asked for: what was answered
	// and chosen before them no longer changes.
	ErrSettled = errors.New("the texts have been asked for")
	// ErrNoSuch means that what was said is about nothing on the campaign.
	ErrNoSuch = errors.New("no such question, rule or answer")
)

// MaxAnswers is the most answers one campaign keeps, and MaxAnswerLength the
// longest one, in characters.
const (
	MaxAnswers      = 12
	MaxAnswerLength = 200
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
	view := View{ID: id, Rules: []RuleView{}, Questions: []Question{}, Unused: []Unused{}, Texts: []TextView{}}
	var plan *Plan
	err := pool.QueryRow(ctx, "SELECT brief, status, version, error, created_at, written_by, plan, answers FROM campaigns WHERE id = $1", id).
		Scan(&view.Brief, &view.Status, &view.Version, &view.Error, &view.CreatedAt, &view.WrittenBy, &plan, &view.Answers)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, ErrNotFound
	} else if err != nil {
		return View{}, err
	}
	view.CreatedAt = view.CreatedAt.UTC()
	view.Parts = []Part{{Text: view.Brief, Rules: []int{}}}

	if plan != nil {
		view.Parts, view.Questions = plan.Parts, plan.Questions
		if plan.Unused != nil {
			view.Unused = plan.Unused
		}
		for _, r := range plan.Rules {
			scope := "message"
			if r.Audience() {
				scope = "audience"
			} else if r.Kind == KindOffer || r.Kind == KindNoOffer {
				scope = "offer"
			}
			alternatives := r.Alternatives
			if alternatives == nil {
				alternatives = []string{}
			}
			view.Rules = append(view.Rules, RuleView{Scope: scope, Reading: r.Reading(), About: r.About(), Span: r.Counted(),
				Assumed: r.Assumed, Alternatives: alternatives, Answer: r.Answer, Unconfirmed: r.Unconfirmed})
		}
		// While a question about who is open nobody knows who the campaign is for.
		if !plan.Open() {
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
		// A placeholder that has only half arrived is not shown.
		t.Subject, t.Body = halfPlaceholder.ReplaceAllString(t.Subject, ""), halfPlaceholder.ReplaceAllString(t.Body, "")
		t.BodyNamed, t.BodyNameless = Render(t.Body, SampleName), Render(t.Body, "")
		t.SubjectNamed, t.SubjectNameless = Render(t.Subject, SampleName), Render(t.Subject, "")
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
// Nothing is written for an audience that is not known, or for nobody, or
// while the plan holds something the model proposed by itself and the
// marketer has not accepted: this is where "everyone" and a promise that
// nobody decided are stopped, whatever the screen does.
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
		for _, r := range plan.Rules {
			if r.Unconfirmed {
				return ErrUnconfirmed
			}
		}
		audience, err := Count(ctx, tx, plan.Rules, now)
		if err != nil {
			return err
		}
		if audience.Matching == 0 {
			return ErrNobody
		}
		// Nobody holds the campaign now: a hold left over from the reading of
		// the brief would make the texts wait until it ran out.
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET status = 'writing', locked_until = NULL WHERE id = $1", id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO texts (campaign_id, channel) VALUES ($1, $2), ($1, $3)", id, db.SMS, db.Email)
		return err
	})
}

// Say takes what the marketer says on the audience step: an answer to a
// question, another alternative for an assumption, the acceptance of a
// proposal, or a change to something said before. They are all the same
// thing: the list of answers changes, and the plan is made again from the
// brief and the list (PrepareLoop finds the campaign).
//
// The campaign's row is held and the version the marketer saw is compared:
// a second tap, or a tap in a tab that shows an older plan, changes nothing
// (ErrChanged). What the answer is about, and the ready answers beside it,
// are read from the stored plan, never taken from the request. Once the
// texts have been asked for nothing changes any more (ErrSettled).
func Say(ctx context.Context, pool *pgxpool.Pool, id int64, said Said) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var status string
		var version int
		var plan *Plan
		var answers []Answer
		err := tx.QueryRow(ctx, "SELECT status, version, plan, answers FROM campaigns WHERE id = $1 FOR UPDATE", id).
			Scan(&status, &version, &plan, &answers)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case status == Writing || status == Ready || status == Sending || status == Done:
			return ErrSettled
		case (status != Asking && status != Chosen) || plan == nil || version != said.Version:
			return ErrChanged
		}
		text := strings.Join(strings.Fields(said.Text), " ") // one line
		if utf8.RuneCountInString(text) > MaxAnswerLength {
			return ErrNoSuch
		}
		within := func(n, length int) bool { return n >= 1 && n <= length }
		switch {
		case within(said.Question, len(plan.Questions)) && text != "":
			q := plan.Questions[said.Question-1]
			answers = append(answers, Answer{Kind: "question", About: q.about(), Question: q.Text, Options: q.Answers, Answer: text})
		case within(said.Rule, len(plan.Rules)) && text == "" && plan.Rules[said.Rule-1].Unconfirmed:
			r := plan.Rules[said.Rule-1]
			accepted := "Herkese gönder"
			if r.Kind == KindOffer {
				accepted = r.Text
			}
			answers = append(answers, Answer{Kind: "accept", Question: r.Assumed, Options: []string{}, Answer: accepted})
		case within(said.Rule, len(plan.Rules)) && slices.Contains(plan.Rules[said.Rule-1].Alternatives, text):
			r := plan.Rules[said.Rule-1]
			answers = append(answers, Answer{Kind: "choice", Question: r.Assumed, Options: r.Alternatives, Answer: text})
		case within(said.Answer, len(answers)) && text == "":
			answers = slices.Delete(answers, said.Answer-1, said.Answer)
		case within(said.Answer, len(answers)) && answers[said.Answer-1].Kind != "accept" &&
			(answers[said.Answer-1].Kind == "question" || slices.Contains(answers[said.Answer-1].Options, text)):
			answers[said.Answer-1].Answer = text
		default:
			return ErrNoSuch
		}
		if len(answers) > MaxAnswers {
			return ErrNoSuch
		}
		_, err = tx.Exec(ctx, `UPDATE campaigns SET answers = $2, version = version + 1, status = 'understanding', locked_until = NULL
			WHERE id = $1`, id, answers)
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
