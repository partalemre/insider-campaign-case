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
	// ErrWaits means that the campaign was approved for a later hour and
	// waits for it: nothing about it changes until that approval is taken
	// back (Unschedule).
	ErrWaits = errors.New("the campaign waits for its hour")
	// ErrSettled means that the campaign was approved: nothing about it
	// changes any more.
	ErrSettled = errors.New("the campaign was approved")
	// ErrNoSuch means that what was said is about nothing on the campaign.
	ErrNoSuch = errors.New("no such question, rule or answer")
	// ErrUnreachable means that the rules match people and none of them can
	// be sent a message: no consent, no address, or a shared one.
	ErrUnreachable = errors.New("nobody in the audience can be sent a message")
)

// Rejected is a text that cannot be approved, or cannot be stored: what the
// check found is in it.
type Rejected struct{ Findings []Finding }

func (r Rejected) Error() string { return "the text did not pass the check: " + r.Findings[0].Code }

// An answer that accepts unused words (Unused.Unconfirmed) is about
// AboutUnused, names the words in Question and reads WithoutThem.
const (
	AboutUnused = "unused"
	WithoutThem = "Bu söz olmadan devam et"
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
//
// Everything is read in one snapshot of the database: the texts are those of
// the moment the campaign's row was read, so the view's Rev says how new the
// whole view is.
func Load(ctx context.Context, pool *pgxpool.Pool, id int64, now time.Time) (view View, err error) {
	err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		view, err = load(ctx, tx, id, now)
		return err
	})
	return view, err
}

func load(ctx context.Context, pool querier, id int64, now time.Time) (View, error) {
	view := View{ID: id, Rules: []RuleView{}, Questions: []Question{}, Unused: []Unused{}, Texts: []TextView{}}
	var plan *Plan
	var sendAt *time.Time
	err := pool.QueryRow(ctx, "SELECT brief, status, version, rev, error, created_at, written_by, plan, answers, send_at FROM campaigns WHERE id = $1", id).
		Scan(&view.Brief, &view.Status, &view.Version, &view.Rev, &view.Error, &view.CreatedAt, &view.WrittenBy, &plan, &view.Answers, &sendAt)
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
			} else if r.Kind == KindChannel {
				scope = "channel"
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

	rows, err := pool.Query(ctx, `SELECT id, `+keyed+`, channel, language, variant, subject, body, status, written_by, edited, accepted, checking, corrected
		FROM texts WHERE campaign_id = $1 ORDER BY id`, id)
	if err != nil {
		return View{}, err
	}
	theirs := Theirs(view.Brief, view.Answers)
	texts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t TextView, err error) {
		var accepted []string
		err = row.Scan(&t.ID, &t.Key, &t.Channel, &t.Language, &t.Variant, &t.Subject, &t.Body, &t.Status, &t.WrittenBy, &t.Edited, &accepted, &t.Checking, &t.Corrected)
		// A placeholder that has only half arrived is not shown.
		t.Subject, t.Body = halfPlaceholder.ReplaceAllString(t.Subject, ""), halfPlaceholder.ReplaceAllString(t.Body, "")
		t.BodyNamed, t.BodyNameless = Fit(t.Channel, t.Body, SampleName), Fit(t.Channel, t.Body, "")
		// A text that is still written or checked is shown as it stands: a
		// name that would not fit is left out only of a text that is final,
		// or the greeting would change under the reader's eyes.
		if t.Status != "ready" {
			t.BodyNamed = Render(t.Body, SampleName)
		}
		t.SubjectNamed, t.SubjectNameless = Render(t.Subject, SampleName), Render(t.Subject, "")
		t.Footer, t.Findings = Footer(t.Channel), []Finding{}
		if t.Corrected == nil {
			t.Corrected = []string{}
		}
		// A text is checked when it is whole.
		if t.Status == "ready" && plan != nil {
			t.Findings = judged(*plan, theirs, t.Channel, t.Subject, t.Body, t.Edited, accepted)
		}
		return t, err
	})
	if err != nil {
		return View{}, err
	}
	if err := lay(ctx, pool, plan, &view, texts); err != nil {
		return View{}, err
	}

	if view.Status == Ready || view.Status == Scheduled || view.Status == Sending || view.Status == Done {
		if view.List, err = listOf(ctx, pool, id, view.Status); err != nil {
			return View{}, err
		}
	}
	if view.Status == Scheduled {
		view.SendAt = sendAt
	}
	// The brief itself names a moment for the sending (when.go): the
	// approval is told, and asks when before anything goes, for those words
	// did not hold the campaign on the audience step. The moment is proposed,
	// never chosen. One that has passed, or is far away (more likely a
	// misreading than a plan), is not proposed: At stays empty. So it does
	// when the plan left words unused that are only a day or an hour, with a
	// verb the reading of the moment does not know ("duyurusu yap"): asking
	// costs one press, and not asking may send at once.
	if view.Status == Ready {
		named := suggest(view.Brief, anyDay)
		for _, note := range view.Unused {
			if _, only := momentIn(note.Phrase); only && named == nil {
				named = &Suggested{Phrase: note.Phrase}
			}
		}
		if named != nil {
			view.Suggested = &Suggested{Phrase: named.Phrase}
			if proposed := suggest(view.Brief, now); proposed != nil {
				if at, err := time.ParseInLocation(AtLayout, proposed.At, db.Istanbul); err == nil && at.Sub(now) <= furthestProposal {
					view.Suggested = proposed
				}
			}
		}
	}
	if view.Status == Sending || view.Status == Done {
		progress, err := progressOf(ctx, pool, id)
		if err != nil {
			return View{}, err
		}
		if view.Status == Sending {
			if progress.Flow, err = flowOf(ctx, pool, id); err != nil {
				return View{}, err
			}
		}
		view.Sending = &progress
	}
	return view, nil
}

// progressOf counts the messages by channel and state, and says for what
// reasons they are in a state that is not "sent" or "queued". Nothing is
// stored as a counter: the total is the sum of the rows, so it cannot
// disagree.
func progressOf(ctx context.Context, pool querier, id int64) (Progress, error) {
	rows, err := pool.Query(ctx, `SELECT channel, status, reason, count(*) FROM messages WHERE campaign_id = $1
		GROUP BY channel, status, reason ORDER BY channel DESC, status, reason`, id)
	if err != nil {
		return Progress{}, err
	}
	progress := Progress{Reasons: []Reason{}}
	var channel, status, reason string
	var count int
	_, err = pgx.ForEachRow(rows, []any{&channel, &status, &reason, &count}, func() error {
		counts := &progress.SMS
		if channel == db.Email {
			counts = &progress.Email
		}
		switch status {
		case "queued":
			counts.Queued += count
		case "retrying":
			counts.Retrying += count
		case "unknown":
			counts.Unknown += count
		case "sent":
			counts.Sent += count
		case "failed":
			counts.Failed += count
		case "consent_withdrawn":
			counts.ConsentWithdrawn += count
		case "purchased":
			counts.Purchased += count
		case "stopped":
			counts.Stopped += count
		}
		counts.Total += count
		if reason != "" {
			progress.Reasons = append(progress.Reasons, Reason{Channel: channel, State: status, Why: reason, N: count})
		}
		return nil
	})
	if err != nil {
		return progress, err
	}
	if err := pool.QueryRow(ctx, "SELECT stopped_at FROM campaigns WHERE id = $1", id).Scan(&progress.StoppedAt); err != nil {
		return progress, err
	}
	if progress.StoppedAt != nil {
		*progress.StoppedAt = progress.StoppedAt.UTC()
	}
	return progress, nil
}

// flowOf is how the sending of a campaign goes at this moment: the pace and
// the pauses of each channel, what went out in the last seconds, when the
// next try is due, and the newest sign of life of a worker. All of it is
// read from the database, in the snapshot of the view.
func flowOf(ctx context.Context, pool querier, id int64) (*Flow, error) {
	flow := Flow{Limit: SendLimit}
	if err := pool.QueryRow(ctx, "SELECT date_trunc('second', now()), (SELECT max(seen_at) FROM workers)").Scan(&flow.At, &flow.WorkerSeenAt); err != nil {
		return nil, err
	}
	flow.At = flow.At.UTC()
	if flow.WorkerSeenAt != nil {
		*flow.WorkerSeenAt = flow.WorkerSeenAt.UTC()
	}
	lane := func(channel string) *Lane {
		if channel == db.SMS {
			return &flow.SMS
		}
		return &flow.Email
	}
	flow.SMS.Recent, flow.Email.Recent = make([]int, RecentSeconds), make([]int, RecentSeconds)

	rows, err := pool.Query(ctx, `SELECT c.channel, c.per_second, c.reason, CASE WHEN c.paused_until > now() THEN c.paused_until END,
			(SELECT min(m.next_try_at) FROM messages m WHERE m.campaign_id = $1 AND m.channel = c.channel AND m.status = 'retrying')
		FROM channels c`, id)
	if err != nil {
		return nil, err
	}
	var channel string
	var one Lane
	if _, err := pgx.ForEachRow(rows, []any{&channel, &one.PerSecond, &one.Waiting, &one.Until, &one.NextTry}, func() error {
		l := lane(channel)
		l.PerSecond, l.Waiting, l.Until, l.NextTry = one.PerSecond, one.Waiting, utc(one.Until), utc(one.NextTry)
		return nil
	}); err != nil {
		return nil, err
	}

	rows, err = pool.Query(ctx, `SELECT channel, floor(extract(epoch FROM date_trunc('second', now()) - sent_at))::int, count(*)
		FROM messages WHERE campaign_id = $1 AND sent_at < date_trunc('second', now())
			AND sent_at >= date_trunc('second', now()) - make_interval(secs => $2)
		GROUP BY 1, 2`, id, RecentSeconds)
	if err != nil {
		return nil, err
	}
	var ago, count int
	_, err = pgx.ForEachRow(rows, []any{&channel, &ago, &count}, func() error {
		if ago >= 0 && ago < RecentSeconds {
			lane(channel).Recent[RecentSeconds-1-ago] = count
		}
		return nil
	})
	return &flow, err
}

// utc is the same moment as the API writes it.
func utc(at *time.Time) *time.Time {
	if at != nil {
		u := at.UTC()
		return &u
	}
	return nil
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
	return startWriting(ctx, pool, id, nil, now)
}

// StartWritingAs is StartWriting for somebody who looks at a screen: seen is
// the version on it. A tab that shows an older plan starts nothing
// (ErrChanged): the audience it shows is not the one the texts would be
// written for.
func StartWritingAs(ctx context.Context, pool *pgxpool.Pool, id int64, seen int, now time.Time) error {
	return startWriting(ctx, pool, id, &seen, now)
}

func startWriting(ctx context.Context, pool *pgxpool.Pool, id int64, seen *int, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var status string
		var version int
		var plan *Plan
		err := tx.QueryRow(ctx, "SELECT status, version, plan FROM campaigns WHERE id = $1 FOR UPDATE", id).Scan(&status, &version, &plan)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case status == Sending || status == Done || status == Scheduled:
			return nil // long done
		case seen != nil && version != *seen:
			return ErrChanged
		case status == Writing || status == Ready:
			return nil // asked for before, for this same plan
		case status != Chosen || plan == nil:
			return ErrNoAudience
		}
		for _, r := range plan.Rules {
			if r.Unconfirmed {
				return ErrUnconfirmed
			}
		}
		// Words that nothing in the plan covers may have been meant to narrow
		// the audience: nothing is written until the marketer has said so.
		for _, u := range plan.Unused {
			if u.Unconfirmed {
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
		// Nothing is written for people none of whom can be sent a message.
		if audience.SMS+audience.Email == 0 {
			return ErrUnreachable
		}
		// Nobody holds the campaign now: a hold left over from the reading of
		// the brief would make the texts wait until it ran out.
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET status = 'writing', error = '', locked_until = NULL WHERE id = $1", id); err != nil {
			return err
		}
		// A plan that sends on one channel gets one text: the other is not prepared.
		for _, channel := range []string{db.SMS, db.Email} {
			if only := plan.Only(); only != "" && only != channel {
				continue
			}
			if _, err := tx.Exec(ctx, "INSERT INTO texts (campaign_id, channel) VALUES ($1, $2)", id, channel); err != nil {
				return err
			}
		}
		return nil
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
// are read from the stored plan, never taken from the request. This also
// works after the texts were written, until the approval: the texts and the
// list of recipients are then thrown away with the plan they were made for.
// After the approval nothing changes any more (ErrSettled).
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
		case status == Sending || status == Done:
			return ErrSettled
		case status == Scheduled:
			return ErrWaits
		case (status != Asking && status != Chosen && status != Writing && status != Ready) || plan == nil || version != said.Version:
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
		case within(said.Unused, len(plan.Unused)) && text == "" && plan.Unused[said.Unused-1].Unconfirmed:
			answers = append(answers, Answer{Kind: "accept", About: AboutUnused, Question: plan.Unused[said.Unused-1].Phrase, Options: []string{}, Answer: WithoutThem})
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
		// The texts were written for the plan as it was, and the list was
		// made for it: both go, and the texts are written again when the
		// marketer has seen the new audience. A text that is still being
		// written is for a version that no longer exists, and is not stored
		// (prepare.go).
		for _, table := range []string{"recipients", "texts"} {
			if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE campaign_id = $1", id); err != nil {
				return err
			}
		}
		// The list as it was is kept: when the plan cannot be made again
		// with this word, it is taken back and the proposal stays.
		_, err = tx.Exec(ctx, `UPDATE campaigns SET answers_before = answers, answers = $2, version = version + 1, status = 'understanding',
			error = '', locked_until = NULL, listed_at = NULL, listed_version = NULL WHERE id = $1`, id, answers)
		return err
	})
}

// ChangeBrief writes the brief of a campaign anew, until the approval. It is
// the same campaign: what was answered, the plan, the texts and the list of
// recipients were all made for the old words and go with them, and the new
// brief is read from the start (PrepareLoop finds the campaign). seen is the
// version on the screen of whoever wrote it: a tab that shows an older
// campaign changes nothing (ErrChanged). A plan or a text that is still
// being made for the old brief is not stored: it was for another version.
func ChangeBrief(ctx context.Context, pool *pgxpool.Pool, id int64, seen int, brief string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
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
		case status == Scheduled:
			return ErrWaits
		case version != seen:
			return ErrChanged
		}
		for _, table := range []string{"recipients", "texts"} {
			if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE campaign_id = $1", id); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE campaigns SET brief = $2, plan = NULL, written_by = '', answers = '[]', answers_before = NULL,
			version = version + 1, status = 'understanding', error = '', locked_until = NULL, listed_at = NULL, listed_version = NULL
			WHERE id = $1`, id, brief)
		return err
	})
}

// checked returns Rejected when a text of the campaign has a finding that
// stops it.
func checked(ctx context.Context, tx pgx.Tx, id int64) error {
	var brief string
	var plan Plan
	var answers []Answer
	if err := tx.QueryRow(ctx, "SELECT brief, plan, answers FROM campaigns WHERE id = $1", id).Scan(&brief, &plan, &answers); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT channel, subject, body, edited, accepted FROM texts WHERE campaign_id = $1 ORDER BY id", id)
	if err != nil {
		return err
	}
	var stopped []Finding
	var channel, subject, body string
	var edited bool
	var accepted []string
	_, err = pgx.ForEachRow(rows, []any{&channel, &subject, &body, &edited, &accepted}, func() error {
		if f := stops(judged(plan, Theirs(brief, answers), channel, subject, body, edited, accepted)); f != nil {
			stopped = append(stopped, *f)
		}
		return nil
	})
	if err == nil {
		stopped, err = pairStops(ctx, tx, id, stopped)
	}
	if err == nil && len(stopped) > 0 {
		return Rejected{Findings: stopped}
	}
	return err
}

// Edit is what the marketer does to a text on the messages step: write it
// anew (Subject, Body), or accept a finding of the check (Accept, its code
// and phrase) for the text as it stands.
type Edit struct {
	// The version of the campaign the marketer is looking at.
	Version int       `json:"version"`
	Subject string    `json:"subject"`
	Body    string    `json:"body"`
	Accept  *Accepted `json:"accept"`
}

// Accepted names the finding the marketer accepts: its code and its words.
type Accepted struct {
	Code   string `json:"code"`
	Phrase string `json:"phrase"`
}

// ChangeText stores a text the marketer wrote, or their acceptance of a
// finding. A text of the marketer goes through the same check as one of the
// model: a hard finding refuses it (Rejected) and nothing is stored; any
// other finding is only shown afterwards, because the marketer may know
// what the brief did not say. Whatever was accepted for the old text is
// gone with it. Texts change only while the campaign waits for approval.
func ChangeText(ctx context.Context, pool *pgxpool.Pool, id int64, key string, edit Edit) error {
	channel := channelOf(key)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var brief, status string
		var version int
		var plan *Plan
		var answers []Answer
		err := tx.QueryRow(ctx, "SELECT brief, status, version, plan, answers FROM campaigns WHERE id = $1 FOR UPDATE", id).
			Scan(&brief, &status, &version, &plan, &answers)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case status == Sending || status == Done:
			return ErrSettled
		case status == Scheduled:
			return ErrWaits
		case status != Ready || plan == nil || version != edit.Version:
			return ErrChanged
		}
		var subject, body string
		var edited bool
		var accepted []string
		err = tx.QueryRow(ctx, "SELECT subject, body, edited, accepted FROM texts WHERE campaign_id = $1 AND "+keyed+" = $2", id, key).
			Scan(&subject, &body, &edited, &accepted)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSuch
		} else if err != nil {
			return err
		}
		theirs := Theirs(brief, answers)
		if edit.Accept != nil {
			found := judged(*plan, theirs, channel, subject, body, edited, accepted)
			at := slices.IndexFunc(found, func(f Finding) bool { return f.Code == edit.Accept.Code && f.Phrase == edit.Accept.Phrase && !f.Hard })
			if at < 0 {
				return ErrNoSuch
			}
			if !found[at].Accepted {
				accepted = append(accepted, found[at].key())
			}
		} else {
			subject, body = tidy(channel, edit.Subject, edit.Body)
			if body == "" || (channel == db.Email && subject == "") {
				return ErrNoSuch
			}
			var hard []Finding
			for _, f := range judged(*plan, theirs, channel, subject, body, true, nil) {
				if f.Hard {
					hard = append(hard, f)
				}
			}
			if len(hard) > 0 {
				return Rejected{Findings: hard}
			}
			edited, accepted = true, []string{}
		}
		if _, err := tx.Exec(ctx, "UPDATE texts SET subject = $3, body = $4, edited = $5, accepted = $6, corrected = CASE WHEN $5 THEN '[]'::jsonb ELSE corrected END WHERE campaign_id = $1 AND "+keyed+" = $2",
			id, key, subject, body, edited, accepted); err != nil {
			return err
		}
		// The people do not change with a text: the list stays, as the list
		// of the new version.
		_, err = tx.Exec(ctx, `UPDATE campaigns SET version = version + 1,
			listed_version = CASE WHEN listed_version = version THEN version + 1 END WHERE id = $1`, id)
		return err
	})
}

// tidy is a text as it is stored when the marketer wrote it: the subject on
// one line, the body with plain line ends and no space around it. An SMS
// has no subject.
func tidy(channel, subject, body string) (string, string) {
	unix := strings.NewReplacer("\r\n", "\n", "\r", "\n")
	subject, body = strings.Join(strings.Fields(subject), " "), strings.TrimSpace(unix.Replace(body))
	if channel == db.SMS {
		subject = ""
	}
	return subject, body
}

// PreviewDraft shows a text the marketer is writing as two customers would
// get it, one with a name and one without, and what the check finds in it.
// Nothing is stored. The name is put in by the function the worker sends with.
func PreviewDraft(ctx context.Context, pool *pgxpool.Pool, id int64, key string, draft Draft) (Preview, error) {
	channel := channelOf(key)
	var brief string
	var plan *Plan
	var answers []Answer
	err := pool.QueryRow(ctx, "SELECT brief, plan, answers FROM campaigns WHERE id = $1", id).Scan(&brief, &plan, &answers)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Preview{}, ErrNotFound
	case err != nil:
		return Preview{}, err
	case plan == nil || (channel != db.SMS && channel != db.Email) || (plan.Only() != "" && plan.Only() != channel):
		return Preview{}, ErrNoSuch
	}
	subject, body := tidy(channel, draft.Subject, draft.Body)
	return Preview{
		SubjectNamed: Render(subject, SampleName), SubjectNameless: Render(subject, ""),
		BodyNamed: Fit(channel, body, SampleName), BodyNameless: Fit(channel, body, ""),
		Footer:   Footer(channel),
		Findings: judged(*plan, Theirs(brief, answers), channel, subject, body, true, nil),
	}, nil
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
