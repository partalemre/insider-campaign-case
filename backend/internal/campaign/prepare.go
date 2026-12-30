package campaign

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
	"campaign/internal/llm"
)

// Writer is the model: it makes the plan and writes the texts.
type Writer interface {
	Plan(ctx context.Context, brief string) (llm.Plan, string, error)
	Write(ctx context.Context, channel, brief string, onText func(llm.Text)) (llm.Text, string, error)
}

// A campaign that is being prepared is held for this long, and the hold is
// renewed while the work goes on. If the server stops, the hold runs out and
// whoever looks next takes the campaign over: it does not stay "writing".
const (
	hold      = 20 * time.Second
	holdRenew = 5 * time.Second
)

// PrepareLoop prepares campaigns until ctx ends: it makes the plan of a new
// campaign, then writes its texts. The screen does not take part; it only
// watches what this loop writes to the database.
func PrepareLoop(ctx context.Context, pool *pgxpool.Pool, writer Writer) {
	for ctx.Err() == nil {
		var id int64
		var brief, status string
		err := pool.QueryRow(ctx, `UPDATE campaigns SET locked_until = now() + $1::interval
			WHERE id = (SELECT id FROM campaigns
				WHERE status IN ('understanding', 'writing') AND (locked_until IS NULL OR locked_until < now())
				ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING id, brief, status`, hold).Scan(&id, &brief, &status)
		if err != nil {
			if err != pgx.ErrNoRows && ctx.Err() == nil {
				log.Printf("prepare: looking for work: %v", err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		go prepare(ctx, pool, writer, id, brief, status)
	}
}

// prepare does one step for one campaign and lets the hold go. The next step
// is found by the loop again.
func prepare(ctx context.Context, pool *pgxpool.Pool, writer Writer, id int64, brief, status string) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(holdRenew):
				pool.Exec(ctx, "UPDATE campaigns SET locked_until = now() + $2::interval WHERE id = $1", id, hold)
			}
		}
	}()

	var reason string
	var err error
	if status == Understanding {
		reason, err = understand(ctx, pool, writer, id, brief)
	} else {
		reason, err = write(ctx, pool, writer, id, brief)
	}
	if err != nil {
		if ctx.Err() != nil {
			return // the server is stopping; the hold runs out and the work is taken up again
		}
		log.Printf("prepare: campaign %d: %v", id, err)
		pool.Exec(ctx, "UPDATE campaigns SET status = 'failed', error = $2, locked_until = NULL WHERE id = $1", id, reason)
	}
}

// understand asks for the plan, checks it against the brief and stores it.
// On failure it returns the sentence the marketer reads and the error for the log.
func understand(ctx context.Context, pool *pgxpool.Pool, writer Writer, id int64, brief string) (string, error) {
	raw, model, err := writer.Plan(ctx, brief)
	if err != nil {
		return "İstek okunamadı: metni yazan modelden cevap alınamadı.", err
	}
	cities, err := Cities(ctx, pool)
	if err != nil {
		return "İstek okunamadı: kayıtlara ulaşılamadı.", err
	}
	plan, err := Build(brief, raw, cities)
	if err != nil {
		return "İstek okunamadı: modelin cevabı istekle tutmuyor.", err
	}
	next := Writing
	if len(plan.Questions) > 0 {
		next = Asking
	}
	return "İstek okunamadı: kayıt yazılamadı.", pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE campaigns SET plan = $2, written_by = $3, status = $4, locked_until = NULL
			WHERE id = $1 AND status = 'understanding'`, id, plan, model, next)
		if err != nil || tag.RowsAffected() == 0 || next == Asking {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO texts (campaign_id, channel) VALUES ($1, $2), ($1, $3)", id, db.SMS, db.Email)
		return err
	})
}

// write writes the texts that are not ready yet, one after the other. What
// has arrived so far is stored as it arrives, so the screen sees it grow.
func write(ctx context.Context, pool *pgxpool.Pool, writer Writer, id int64, brief string) (string, error) {
	const failed = "Mesajlar yazılamadı: modelin cevabı beklenen biçimde değil."
	rows, err := pool.Query(ctx, "SELECT id, channel FROM texts WHERE campaign_id = $1 AND status = 'writing' ORDER BY id", id)
	if err != nil {
		return failed, err
	}
	type unwritten struct {
		id      int64
		channel string
	}
	texts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t unwritten, err error) {
		return t, row.Scan(&t.id, &t.channel)
	})
	if err != nil {
		return failed, err
	}
	for _, t := range texts {
		var stored time.Time
		final, model, err := writer.Write(ctx, t.channel, brief, func(soFar llm.Text) {
			// Not on every piece: a few times a second is enough for the eye.
			if time.Since(stored) < 80*time.Millisecond {
				return
			}
			stored = time.Now()
			pool.Exec(ctx, "UPDATE texts SET subject = $2, body = $3 WHERE id = $1 AND status = 'writing'", t.id, soFar.Subject, soFar.Body)
		})
		if err != nil {
			return failed, err
		}
		if _, err := pool.Exec(ctx, `UPDATE texts SET subject = $2, body = $3, written_by = $4, status = 'ready'
			WHERE id = $1 AND status = 'writing'`, t.id, final.Subject, final.Body, model); err != nil {
			return failed, err
		}
	}
	_, err = pool.Exec(ctx, "UPDATE campaigns SET status = 'ready', locked_until = NULL WHERE id = $1 AND status = 'writing'", id)
	return failed, err
}
