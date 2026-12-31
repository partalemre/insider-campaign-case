package web

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"

	"github.com/jackc/pgx/v5"

	"campaign/internal/campaign"
	"campaign/internal/db"
)

// The closed lists the labels come from. Every value has a line, also when
// its number is 0, so that a line never comes and goes. Nothing else is ever
// a label: no name, address, id or text gets out this way.
var (
	metricChannels = []string{db.SMS, db.Email}
	metricStates   = []string{"queued", "retrying", "unknown", "sent", "failed", "consent_withdrawn", "purchased", "stopped"}
	metricStatuses = []string{campaign.Understanding, campaign.Asking, campaign.Chosen, campaign.Writing,
		campaign.Ready, campaign.Sending, campaign.Done, campaign.Failed}
	metricWaits = []string{"asked", "down", "refused", "retry_after"}
)

// metrics is the sending in numbers, in the text format of Prometheus. All
// of it is counted in the database at the moment of the question; the
// program keeps no counter of its own.
func (app App) metrics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()
	var out bytes.Buffer
	// One snapshot, so that the numbers of one answer fit together.
	err := pgx.BeginTxFunc(ctx, app.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return writeMetrics(ctx, tx, &out)
	})
	if err != nil {
		log.Printf("metrics: %v", err)
		http.Error(w, "the database did not answer", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(out.Bytes())
}

func writeMetrics(ctx context.Context, tx pgx.Tx, out *bytes.Buffer) error {
	head := func(name, help string) {
		fmt.Fprintf(out, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
	}

	messages := map[[2]string]int64{}
	var channel, state string
	var n int64
	rows, _ := tx.Query(ctx, "SELECT channel, status, count(*) FROM messages GROUP BY channel, status")
	if _, err := pgx.ForEachRow(rows, []any{&channel, &state, &n}, func() error {
		messages[[2]string{channel, state}] = n
		return nil
	}); err != nil {
		return err
	}
	head("campaign_messages", "Messages of all campaigns by channel and state.")
	for _, channel := range metricChannels {
		for _, state := range metricStates {
			fmt.Fprintf(out, "campaign_messages{channel=%q,state=%q} %d\n", channel, state, messages[[2]string{channel, state}])
		}
	}

	campaigns := map[string]int64{}
	rows, _ = tx.Query(ctx, "SELECT status, count(*) FROM campaigns GROUP BY status")
	if _, err := pgx.ForEachRow(rows, []any{&state, &n}, func() error {
		campaigns[state] = n
		return nil
	}); err != nil {
		return err
	}
	head("campaign_campaigns", "Campaigns by status.")
	for _, status := range metricStatuses {
		fmt.Fprintf(out, "campaign_campaigns{status=%q} %d\n", status, campaigns[status])
	}

	waits, pace := map[string]string{}, map[string]int64{}
	rows, _ = tx.Query(ctx, "SELECT channel, reason, per_second FROM channels")
	if _, err := pgx.ForEachRow(rows, []any{&channel, &state, &n}, func() error {
		waits[channel], pace[channel] = state, n
		return nil
	}); err != nil {
		return err
	}
	head("campaign_channel_waiting", "1 for the reason a channel waits for the sending service, 0 for the others; all 0 when it does not wait.")
	for _, channel := range metricChannels {
		for _, reason := range metricWaits {
			on := 0
			if waits[channel] == reason {
				on = 1
			}
			fmt.Fprintf(out, "campaign_channel_waiting{channel=%q,reason=%q} %d\n", channel, reason, on)
		}
	}
	head("campaign_channel_pace_per_second", "The most requests a second that the workers together start on a channel.")
	for _, channel := range metricChannels {
		fmt.Fprintf(out, "campaign_channel_pace_per_second{channel=%q} %d\n", channel, pace[channel])
	}

	// By the clock of the database, which also wrote the sign. Without a line
	// no worker ever gave one: 0 would say that one is there right now.
	var silent *float64
	if err := tx.QueryRow(ctx, "SELECT extract(epoch FROM now() - max(seen_at))::float8 FROM workers").Scan(&silent); err != nil {
		return err
	}
	head("campaign_worker_last_seen_seconds", "Seconds since the newest sign of life of a worker; no line when none ever gave one.")
	if silent != nil {
		fmt.Fprintf(out, "campaign_worker_last_seen_seconds %.1f\n", max(0, *silent))
	}
	return nil
}
