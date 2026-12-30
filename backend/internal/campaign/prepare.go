package campaign

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
	"campaign/internal/llm"
)

// Writer is the model: it makes the plan and writes the texts.
type Writer interface {
	Plan(ctx context.Context, asked llm.Asked) (llm.Plan, string, error)
	Write(ctx context.Context, channel string, asked llm.Asked, onText func(llm.Text)) (llm.Text, string, error)
}

// A campaign that is being prepared is held for this long, and the hold is
// renewed while the work goes on. If the server stops, the hold runs out and
// whoever looks next takes the campaign over: it does not stay "writing".
const (
	hold      = 20 * time.Second
	holdRenew = 5 * time.Second
)

// AtOnce is how many campaigns are prepared at the same time. One more
// waits its turn: a burst of briefs does not become a burst of requests.
const AtOnce = 4

// Attempts is how often the model is asked for one plan or one text: once,
// and twice more when code refused the answer. After that the marketer has
// the last word: they correct the text, or write the brief another way.
const Attempts = 3

// PrepareLoop prepares campaigns until ctx ends: it makes the plan of a new
// campaign and, once the marketer has asked for them, writes its texts. The screen does not take part; it only
// watches what this loop writes to the database.
func PrepareLoop(ctx context.Context, pool *pgxpool.Pool, writer Writer, now func() time.Time) {
	free := make(chan struct{}, AtOnce)
	for ctx.Err() == nil {
		// No campaign is taken, and so none is held, before there is room for it.
		select {
		case free <- struct{}{}:
		case <-ctx.Done():
			return
		}
		var id int64
		var version int
		var brief, status string
		var plan *Plan
		var answers []Answer
		err := pool.QueryRow(ctx, `UPDATE campaigns SET locked_until = now() + $1::interval
			WHERE id = (SELECT id FROM campaigns
				WHERE status IN ('understanding', 'writing') AND (locked_until IS NULL OR locked_until < now())
				ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING id, version, brief, status, plan, answers`, hold).Scan(&id, &version, &brief, &status, &plan, &answers)
		if err != nil {
			if err != pgx.ErrNoRows && ctx.Err() == nil {
				log.Printf("prepare: looking for work: %v", err)
			}
			<-free
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		// What the model is given: the brief and what was said after it.
		asked := llm.Asked{Brief: brief, Today: db.DayStart(now(), 0)}
		for _, answer := range answers {
			asked.Answers = append(asked.Answers, llm.Answer{Question: answer.Question, Answer: answer.Answer})
		}
		if plan != nil {
			for _, r := range plan.Rules {
				if r.Kind == KindOffer {
					asked.Offer = r.Text
				}
				asked.NoDiscount = asked.NoDiscount || r.Kind == KindNoOffer
			}
		}
		// How the customer is addressed, and how long an SMS may be as the
		// model writes it: the limit less the footer and the room for a name.
		asked.Address = Address(Theirs(brief, answers))
		asked.SMSRoom = SMSLimit - utf8.RuneCountInString(Footer(db.SMS)) - NameRoom + len("{{first_name}}")
		go func() {
			defer func() { <-free }()
			prepare(ctx, pool, writer, id, version, status, asked, answers, plan, now)
		}()
	}
}

// prepare does one step for one campaign and lets the hold go. The next step
// is found by the loop again.
func prepare(ctx context.Context, pool *pgxpool.Pool, writer Writer, id int64, version int, status string, asked llm.Asked, answers []Answer, plan *Plan, now func() time.Time) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(holdRenew):
				// The marketer said something meanwhile: this work is for a
				// plan that is gone. It stops, and stores nothing.
				var current int
				if err := pool.QueryRow(ctx, "SELECT version FROM campaigns WHERE id = $1", id).Scan(&current); err == nil && current != version {
					stop()
					return
				}
				// Only while the campaign is still being prepared: a renewal that
				// comes a moment after the work is done must not hold it again.
				pool.Exec(ctx, `UPDATE campaigns SET locked_until = now() + $2::interval
					WHERE id = $1 AND status IN ('understanding', 'writing') AND locked_until IS NOT NULL AND version = $3`, id, hold, version)
			}
		}
	}()

	var err error
	if status == Understanding {
		err = understand(ctx, pool, writer, id, version, asked, answers)
	} else {
		err = write(ctx, pool, writer, id, version, asked, *plan, now)
	}
	if err == nil || ctx.Err() != nil {
		return // done; or the server is stopping, the hold runs out and the work is taken up again
	}
	log.Printf("prepare: campaign %d: %v", id, err)
	why := whyNot(err)
	var mismatch Mismatch
	rewrite := errors.As(err, &mismatch)
	// A campaign never stays "being written", and what the marketer already
	// had is not thrown away with what did not work.
	switch status {
	case Writing:
		// Back to the audience: the texts can be asked for again.
		// Only for the version this work was for: the texts of a newer plan
		// are not this failure's to throw away.
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE campaigns SET status = 'chosen', error = $2, version = version + 1, locked_until = NULL
				WHERE id = $1 AND status = 'writing' AND version = $3`, id, "Mesajlar yazılamadı. "+why+" “Mesajlara geç” ile yeniden deneyebilirsin.", version)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			_, err = tx.Exec(ctx, "DELETE FROM texts WHERE campaign_id = $1", id)
			return err
		})
		if err == nil {
			return
		}
	case Understanding:
		// After a tap or an answer: their last word is taken back, and the
		// proposal they had stays.
		kept, err := pool.Exec(ctx, `UPDATE campaigns SET answers = answers_before, answers_before = NULL, error = $2,
				status = CASE WHEN jsonb_array_length(COALESCE(plan->'questions', '[]')) > 0 THEN 'asking' ELSE 'chosen' END,
				version = version + 1, locked_until = NULL
			WHERE id = $1 AND status = 'understanding' AND plan IS NOT NULL AND answers_before IS NOT NULL`,
			id, "Bu cevapla öneri yenilenemedi. "+why+" Önceki öneri duruyor.")
		if err == nil && kept.RowsAffected() == 1 {
			return
		}
		if rewrite {
			why += " İsteği başka sözlerle yazmayı dene."
		}
	}
	pool.Exec(ctx, "UPDATE campaigns SET status = 'failed', error = $2, locked_until = NULL WHERE id = $1 AND version = $3 AND status IN ('understanding', 'writing')",
		id, "İstek okunamadı. "+why, version)
}

// whyNot is what went wrong, in a plain sentence for the marketer.
func whyNot(err error) string {
	var mismatch Mismatch
	var failure llm.Failure
	switch {
	case errors.As(err, &mismatch):
		return mismatch.Why
	case errors.Is(err, errPlan):
		return "Modelin önerisi isteğinle tutmuyor."
	case !errors.As(err, &failure):
		return "Kayıtlara ulaşılamadı."
	}
	switch failure.Kind {
	case llm.Timeout:
		return "Yazan model zamanında cevap vermedi."
	case llm.Busy:
		return "Yazan model şu an çok yoğun; birkaç dakika sonra yeniden dene."
	case llm.Key:
		return "Yazan modele bağlanılamadı: API anahtarı geçersiz ya da bu iş için yetkisi yok."
	case llm.Credit:
		return "Yazan modele bağlanılamadı: anahtarın hesabında kredi kalmamış."
	case llm.Request:
		return "Yazan model isteği kabul etmedi: kredi, anahtarın çalışma alanı ya da model adı yanlış olabilir (ayrıntısı sunucunun log'unda)."
	case llm.Refusal:
		return "Yazan model bu isteği yazmayı kabul etmedi."
	case llm.Cut:
		return "Modelin cevabı izin verilen boyu aştı ve yarıda kaldı."
	case llm.Dropped:
		return "Yazan modelle bağlantı koptu."
	case llm.Limit:
		return "Bugünkü harcama tavanı doldu; yeni istek gönderilmiyor. Yarın yeniden dene ya da tavanı yükselt (README)."
	}
	return "Modelin cevabı beklenen biçimde değil."
}

// errPlan is a plan that code refused for a reason the marketer cannot act on.
var errPlan = errors.New("the plan does not fit the brief")

// understand asks for the plan, checks it against the brief and the answers
// and stores it. The plan is stored only for the version it was made from.
func understand(ctx context.Context, pool *pgxpool.Pool, writer Writer, id int64, version int, asked llm.Asked, answers []Answer) error {
	cities, err := Cities(ctx, pool)
	if err != nil {
		return err
	}
	// The model is told which cities there are, and nothing else about the customers.
	asked.Cities = slices.Sorted(maps.Keys(cities))
	var plan Plan
	var model string
	for attempt := 1; ; attempt++ {
		var raw llm.Plan
		if raw, model, err = writer.Plan(ctx, asked); err != nil {
			return err
		}
		// A plan that does not fit the brief goes back to the model with
		// the reason. Every answer is checked the same way.
		if plan, err = Build(asked.Brief, raw, answers, cities); err == nil || attempt == Attempts {
			break
		}
		asked.Feedback = err.Error()
	}
	var mismatch Mismatch
	if errors.As(err, &mismatch) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errPlan, err)
	}
	// With the audience known the campaign waits: the texts are written when
	// the marketer asks for them (StartWriting), not before.
	next := Chosen
	if len(plan.Questions) > 0 {
		next = Asking
	}
	_, err = pool.Exec(ctx, `UPDATE campaigns SET plan = $2, written_by = $3, status = $4, locked_until = NULL, answers_before = NULL, error = ''
		WHERE id = $1 AND status = 'understanding' AND version = $5`, id, plan, model, next, version)
	return err
}

// store changes a text of a campaign that is being written, and counts the
// change on the campaign (rev) in the same transaction, so that a view with
// the new text never has the number of an older one. The campaign's row is
// taken first, as everybody who changes a campaign and its texts takes it.
func store(ctx context.Context, pool *pgxpool.Pool, campaign int64, sql string, args ...any) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET rev = rev + 1 WHERE id = $1", campaign); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
}

// write writes the texts that are not ready yet, one after the other. What
// has arrived so far is stored as it arrives, so the screen sees it grow.
//
// When the last text is ready the campaign waits for approval, and in the
// same transaction the list of its recipients is written down (freeze). Only
// for the version the texts were written for: when the marketer changed
// something meanwhile, the texts of this work are gone and nothing is marked.
func write(ctx context.Context, pool *pgxpool.Pool, writer Writer, id int64, version int, asked llm.Asked, plan Plan, now func() time.Time) error {
	rows, err := pool.Query(ctx, "SELECT id, channel FROM texts WHERE campaign_id = $1 AND status = 'writing' ORDER BY id", id)
	if err != nil {
		return err
	}
	type unwritten struct {
		id      int64
		channel string
	}
	texts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t unwritten, err error) {
		return t, row.Scan(&t.id, &t.channel)
	})
	if err != nil {
		return err
	}
	for _, t := range texts {
		var stored time.Time
		show := func(soFar llm.Text) {
			// Not on every piece: a few times a second is enough for the eye.
			if time.Since(stored) < 80*time.Millisecond {
				return
			}
			stored = time.Now()
			store(ctx, pool, id, "UPDATE texts SET subject = $2, body = $3 WHERE id = $1 AND status = 'writing'", t.id, soFar.Subject, soFar.Body)
		}
		final, model, err := writer.Write(ctx, t.channel, asked, show)
		if err != nil {
			return err
		}
		// A text that breaks a rule goes back to the model with the text
		// itself and the reasons, so that it changes only what is wrong. The
		// first text stays on the screen, whole, while that is done: a
		// correction does not flow, and the screen never starts again. A name
		// that is still in the subject then is taken out by code: the name
		// stands only at the start of the message.
		theirs := asked.Brief
		for _, answer := range asked.Answers {
			theirs += "\n" + answer.Answer
		}
		first := Check(plan, theirs, t.channel, final.Subject, final.Body)
		found := first
		for attempt := 1; len(found) > 0 && attempt < Attempts; attempt++ {
			if err := store(ctx, pool, id, "UPDATE texts SET subject = $2, body = $3, checking = true WHERE id = $1 AND status = 'writing'",
				t.id, final.Subject, final.Body); err != nil {
				return err
			}
			again := asked
			again.Draft, again.Feedback = final, forModel(found)
			if final, model, err = writer.Write(ctx, t.channel, again, nil); err != nil {
				return err
			}
			final.Subject = withoutName(final.Subject)
			found = Check(plan, theirs, t.channel, final.Subject, final.Body)
		}
		// What the first text was refused for and the last one no longer has.
		corrected := []string{}
		for _, f := range first {
			if !slices.ContainsFunc(found, func(still Finding) bool { return still.key() == f.key() }) {
				corrected = append(corrected, f.Text)
			}
		}
		if err := store(ctx, pool, id, `UPDATE texts SET subject = $2, body = $3, written_by = $4, status = 'ready', checking = false, corrected = $5
			WHERE id = $1 AND status = 'writing'`, t.id, final.Subject, final.Body, model, corrected); err != nil {
			return err
		}
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE campaigns SET status = 'ready', locked_until = NULL
			WHERE id = $1 AND status = 'writing' AND version = $2
				AND NOT EXISTS (SELECT 1 FROM texts WHERE campaign_id = $1 AND status = 'writing')`, id, version)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return freeze(ctx, tx, id, now())
	})
}
