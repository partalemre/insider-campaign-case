// Package send is the worker: it takes messages from the queue, hands them
// to the provider and writes down what happened.
package send

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
)

// Worker sends the queued messages. Several workers may run against the same
// database: a message is taken by one of them, and only that one may write
// its result.
type Worker struct {
	DB *pgxpool.Pool
	// Provider is the address of the sending service.
	Provider string
	// Timeout is the longest one request to the provider may take.
	Timeout time.Duration
	// Hold is how long a taken message belongs to this worker. It must be
	// longer than a whole batch can take.
	Hold time.Duration
	// Batch is how many messages are taken at once.
	Batch int

	name string // this worker's own id, written on the messages it holds
	once sync.Once
}

// New returns a worker with the settings the app runs with.
func New(pool *pgxpool.Pool, provider string) *Worker {
	return &Worker{DB: pool, Provider: provider, Timeout: 5 * time.Second, Hold: time.Minute, Batch: 40}
}

type message struct {
	id, channel, address, firstName, subject, body string
	campaign                                       int64
	// What the check needs: the campaign's brief, answers and plan, and
	// what the marketer did to the text.
	brief    string
	answers  []campaign.Answer
	plan     campaign.Plan
	edited   bool
	accepted []string
}

// Run works until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	for ctx.Err() == nil {
		taken, err := w.Once(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("worker: %v", err)
		}
		if taken == 0 {
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
}

// Once takes one batch, sends it and writes the results. It returns how many
// messages it took.
func (w *Worker) Once(ctx context.Context) (int, error) {
	w.once.Do(func() {
		id := make([]byte, 16)
		rand.Read(id)
		w.name = fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
	})

	// A message whose holder stopped: nobody knows whether the provider got
	// it. It is not sent again; it becomes "result unknown".
	if _, err := w.DB.Exec(ctx, `UPDATE messages SET status = 'unknown', error = 'the worker that held it stopped',
		locked_by = NULL, locked_until = NULL WHERE status = 'queued' AND locked_until < now()`); err != nil {
		return 0, err
	}

	rows, err := w.DB.Query(ctx, `UPDATE messages m SET locked_by = $1::uuid, locked_until = now() + $2::interval
		FROM texts t, campaigns c
		WHERE t.id = m.text_id AND c.id = m.campaign_id AND m.id IN (SELECT id FROM messages
			WHERE status = 'queued' AND locked_until IS NULL
			ORDER BY created_at, id LIMIT $3 FOR UPDATE SKIP LOCKED)
		RETURNING m.id::text, m.campaign_id, m.channel, m.address, coalesce(m.first_name, ''), t.subject, t.body,
			c.brief, c.answers, c.plan, t.edited, t.accepted`,
		w.name, w.Hold, w.Batch)
	if err != nil {
		return 0, err
	}
	batch, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m message, err error) {
		return m, row.Scan(&m.id, &m.campaign, &m.channel, &m.address, &m.firstName, &m.subject, &m.body,
			&m.brief, &m.answers, &m.plan, &m.edited, &m.accepted)
	})
	if err != nil {
		return 0, err
	}

	client := &http.Client{Timeout: w.Timeout}
	lanes := make(chan struct{}, 8) // at most eight requests at the same time
	var wait sync.WaitGroup
	for _, m := range batch {
		wait.Add(1)
		lanes <- struct{}{}
		go func() {
			defer func() { <-lanes; wait.Done() }()
			status, problem := w.deliver(ctx, client, m)
			// Only the worker that still holds the message writes its
			// result. If the hold has run out, the row no longer matches
			// and the message stays, or becomes, "result unknown".
			if _, err := w.DB.Exec(ctx, `UPDATE messages SET status = $2, error = $3, locked_by = NULL, locked_until = NULL,
				sent_at = CASE WHEN $2 = 'sent' THEN now() END
				WHERE id = $1::uuid AND locked_by = $4::uuid AND locked_until > now() AND status = 'queued'`,
				m.id, status, problem, w.name); err != nil {
				log.Printf("worker: message %s: writing the result: %v", m.id, err)
			}
		}()
	}
	wait.Wait()

	// A campaign is done when none of its messages waits any more. This runs
	// after the results are committed, as its own statement: with two
	// workers, whichever writes last sees every message finished.
	if _, err := w.DB.Exec(ctx, `UPDATE campaigns c SET status = 'done' WHERE c.status = 'sending'
		AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.campaign_id = c.id AND m.status = 'queued')`); err != nil {
		return len(batch), err
	}
	return len(batch), nil
}

// deliver hands one message to the provider. The message's id goes along as
// the idempotency key.
//
//   - the provider answered "accepted": sent
//   - the provider answered anything else: failed, it said no
//   - no answer arrived (a timeout, a dropped connection): unknown, because
//     the provider may have accepted it all the same
func (w *Worker) deliver(ctx context.Context, client *http.Client, m message) (status, problem string) {
	// The same check as at the approval, right before the message goes out,
	// on the text and on what this recipient would get. A message that does
	// not pass is not handed to the provider.
	subject, text, err := campaign.Sendable(m.plan, campaign.Theirs(m.brief, m.answers), m.channel, m.subject, m.body, m.edited, m.accepted, m.firstName)
	if err != nil {
		return "failed", err.Error()
	}
	body, _ := json.Marshal(map[string]string{
		"channel": m.channel, "to": m.address, "subject": subject, "body": text,
		"tag": fmt.Sprint(m.campaign),
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Provider+"/messages", bytes.NewReader(body))
	if err != nil {
		return "failed", err.Error()
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", m.id)
	response, err := client.Do(request)
	if err != nil {
		return "unknown", err.Error()
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, 500))
	if err != nil {
		return "unknown", err.Error()
	}
	if response.StatusCode/100 != 2 {
		return "failed", fmt.Sprintf("the provider answered %d: %s", response.StatusCode, answer)
	}
	return "sent", ""
}
