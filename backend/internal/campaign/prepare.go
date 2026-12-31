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
// Whose hold it is, is said by a value each take writes anew (job).
const (
	hold      = 20 * time.Second
	holdRenew = 5 * time.Second
	// How long the statement that takes a campaign, or gives it back, may last.
	takeWithin = 5 * time.Second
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
		var j job
		var brief string
		var plan *Plan
		var answers []Answer
		// The take is finished also when the loop is told to stop meanwhile. A
		// statement the database already has takes the campaign whether or
		// not anybody still listens, and nobody would hold it until the hold
		// ran out: a campaign created a moment after the stop waited 20
		// seconds for no reason. What such a take brought is given back.
		taking, enough := context.WithTimeout(context.WithoutCancel(ctx), takeWithin)
		err := pool.QueryRow(taking, `UPDATE campaigns SET locked_until = now() + $1::interval, locked_by = gen_random_uuid()
			WHERE id = (SELECT id FROM campaigns
				WHERE status IN ('understanding', 'writing') AND (locked_until IS NULL OR locked_until < now())
				ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING id, version, status, locked_by::text, brief, plan, answers`, hold).Scan(&j.id, &j.version, &j.status, &j.token, &brief, &plan, &answers)
		enough()
		if err == nil && ctx.Err() != nil {
			back, enough := context.WithTimeout(context.WithoutCancel(ctx), takeWithin)
			if err := j.change(back, pool, nil, "UPDATE campaigns SET locked_until = NULL WHERE "+mine); err != nil && !errors.Is(err, errLost) {
				log.Printf("prepare: giving campaign %d back: %v", j.id, err)
			}
			enough()
			<-free
			return
		}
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
			prepare(ctx, pool, writer, j, asked, answers, plan, now)
		}()
	}
}

// job is one step for one campaign, as it was taken: this version, in this
// state, under a token that no other take has. While a job waits for the
// model its hold can run out and the campaign pass to another job, for the
// same version: the version alone does not say whose the campaign is.
type job struct {
	id      int64
	version int
	status  string
	token   string
}

// mine finds the campaign of a job only while it is still that job's.
const mine = "id = $1 AND version = $2 AND status = $3 AND locked_by = $4::uuid"

// errLost means that the campaign is not this job's any more: another job
// took it over, or the marketer changed something. The job stops and leaves
// the campaign to whoever has it now.
var errLost = errors.New("the campaign is no longer this job's")

// change is the only way a job writes: it runs sql, an UPDATE of the
// campaign's row WHERE mine (its own values start at $5), and then, when
// there is more to write, does that in the same transaction. When no row was
// the job's it returns errLost and nothing is written.
func (j job) change(ctx context.Context, pool *pgxpool.Pool, then func(tx pgx.Tx) error, sql string, args ...any) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, sql, append([]any{j.id, j.version, j.status, j.token}, args...)...)
		switch {
		case err != nil:
			return err
		case tag.RowsAffected() == 0:
			return errLost
		case then == nil:
			return nil
		}
		return then(tx)
	})
}

// keep renews a hold every so often. It returns when the work is over (ctx),
// when renew says that the hold is another's, and when no renewal succeeded
// for as long as a hold lasts: the work must stop then, because somebody
// else may have it. One renewal that fails is tried again until that moment.
func keep(ctx context.Context, hold, every time.Duration, renew func(context.Context) error) {
	until := time.Now().Add(hold)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(every, time.Until(until))):
		}
		asked := time.Now()
		within, cancel := context.WithDeadline(ctx, until)
		err := renew(within)
		cancel()
		switch {
		case err == nil:
			until = asked.Add(hold)
		case ctx.Err() != nil:
			return
		case errors.Is(err, errLost) || !time.Now().Before(until):
			log.Printf("prepare: the hold is gone, the work stops: %v", err)
			return
		default:
			log.Printf("prepare: renewing the hold: %v", err)
		}
	}
}

// prepare does one step for one campaign and lets the hold go. The next step
// is found by the loop again.
func prepare(ctx context.Context, pool *pgxpool.Pool, writer Writer, j job, asked llm.Asked, answers []Answer, plan *Plan, now func() time.Time) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		defer stop()
		keep(ctx, hold, holdRenew, func(ctx context.Context) error {
			return j.change(ctx, pool, nil, "UPDATE campaigns SET locked_until = now() + $5::interval WHERE "+mine, hold)
		})
	}()

	var err error
	if j.status == Understanding {
		err = understand(ctx, pool, writer, j, asked, answers)
	} else {
		err = write(ctx, pool, writer, j, stop, asked, *plan, now)
	}
	if err == nil || ctx.Err() != nil || errors.Is(err, errLost) {
		// Done; or the server is stopping or the hold could not be renewed,
		// and the work is taken up again when it runs out; or the campaign is
		// another's by now.
		return
	}
	log.Printf("prepare: campaign %d: %v", j.id, err)
	why := whyNot(err)
	var mismatch Mismatch
	rewrite := errors.As(err, &mismatch)
	// A campaign never stays "being written", and what the marketer already
	// had is not thrown away with what did not work.
	switch j.status {
	case Writing:
		// Back to the audience: the texts can be asked for again.
		err = j.change(ctx, pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "DELETE FROM texts WHERE campaign_id = $1", j.id)
			return err
		}, "UPDATE campaigns SET status = 'chosen', error = $5, version = version + 1, locked_until = NULL WHERE "+mine,
			"Mesajlar yazılamadı. "+why+" “Mesajlara geç” ile yeniden deneyebilirsin.")
		if err == nil || errors.Is(err, errLost) {
			return
		}
	case Understanding:
		// After a tap or an answer: their last word is taken back, and the
		// proposal they had stays.
		if err := j.change(ctx, pool, nil, `UPDATE campaigns SET answers = answers_before, answers_before = NULL, error = $5,
				status = CASE WHEN jsonb_array_length(COALESCE(plan->'questions', '[]')) > 0 THEN 'asking' ELSE 'chosen' END,
				version = version + 1, locked_until = NULL
			WHERE `+mine+" AND plan IS NOT NULL AND answers_before IS NOT NULL",
			"Bu cevapla öneri yenilenemedi. "+why+" Önceki öneri duruyor."); err == nil {
			return
		}
		if rewrite {
			why += " İsteği başka sözlerle yazmayı dene."
		}
	}
	if err := j.change(ctx, pool, nil, "UPDATE campaigns SET status = 'failed', error = $5, locked_until = NULL WHERE "+mine,
		"İstek okunamadı. "+why); err != nil && !errors.Is(err, errLost) {
		log.Printf("prepare: campaign %d: %v", j.id, err)
	}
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
// and stores it, if the campaign is still this job's.
func understand(ctx context.Context, pool *pgxpool.Pool, writer Writer, j job, asked llm.Asked, answers []Answer) error {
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
	return j.change(ctx, pool, nil, `UPDATE campaigns SET plan = $5, written_by = $6, status = $7, locked_until = NULL, answers_before = NULL, error = ''
		WHERE `+mine, plan, model, next)
}

// store changes a text of a campaign that is being written, and counts the
// change on the campaign (rev) in the same transaction, so that a view with
// the new text never has the number of an older one. The campaign's row is
// taken first, as everybody who changes a campaign and its texts takes it.
func (j job) store(ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) error {
	return j.change(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	}, "UPDATE campaigns SET rev = rev + 1 WHERE "+mine)
}

// write writes the texts that are not ready yet, one after the other. What
// has arrived so far is stored as it arrives, so the screen sees it grow.
//
// When the last text is ready the campaign waits for approval, and in the
// same transaction the list of its recipients is written down (freeze). A
// piece that finds the campaign lost stops the request to the model (stop).
func write(ctx context.Context, pool *pgxpool.Pool, writer Writer, j job, stop func(), asked llm.Asked, plan Plan, now func() time.Time) error {
	rows, err := pool.Query(ctx, "SELECT id, channel FROM texts WHERE campaign_id = $1 AND status = 'writing' ORDER BY id", j.id)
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
			if err := j.store(ctx, pool, "UPDATE texts SET subject = $2, body = $3 WHERE id = $1 AND status = 'writing'", t.id, soFar.Subject, soFar.Body); errors.Is(err, errLost) {
				stop()
			}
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
			if err := j.store(ctx, pool, "UPDATE texts SET subject = $2, body = $3, checking = true WHERE id = $1 AND status = 'writing'",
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
		if err := j.store(ctx, pool, `UPDATE texts SET subject = $2, body = $3, written_by = $4, status = 'ready', checking = false, corrected = $5
			WHERE id = $1 AND status = 'writing'`, t.id, final.Subject, final.Body, model, corrected); err != nil {
			return err
		}
	}
	return j.change(ctx, pool, func(tx pgx.Tx) error {
		return freeze(ctx, tx, j.id, now())
	}, "UPDATE campaigns SET status = 'ready', locked_until = NULL WHERE "+mine)
}
