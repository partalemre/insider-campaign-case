package campaign_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"campaign/internal/campaign"
)

// After the approval the database refuses a change to what was approved,
// also for somebody who writes SQL. Before this the changed text was sent.
func TestTheDatabaseRefusesAChangeToWhatWasApproved(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	// Until the approval the texts are the marketer's to change.
	exec(t, pool, "UPDATE texts SET body = body WHERE campaign_id = $1", id)
	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{
		"UPDATE texts SET body = 'Bambaşka bir metin' WHERE channel = 'sms'",
		"UPDATE texts SET subject = 'Başka konu' WHERE channel = 'email'",
		"DELETE FROM texts WHERE channel = 'email'",
		"INSERT INTO texts (campaign_id, channel, language) VALUES (1, 'sms', 'en')",
		"UPDATE recipients SET dropped = 'x'",
		"INSERT INTO recipients (campaign_id, customer_id, channel) VALUES (1, 3, 'sms')",
		"DELETE FROM recipients",
		"UPDATE campaigns SET status = 'ready'",
		"UPDATE campaigns SET brief = 'Herkese gönder'",
		"UPDATE campaigns SET plan = '{}'",
		"UPDATE campaigns SET answers = '[]'::jsonb || '{\"kind\":\"accept\"}'::jsonb",
		"UPDATE campaigns SET version = version + 1",
		"UPDATE campaigns SET approved_version = NULL",
		"UPDATE campaigns SET listed_at = now()",
		"UPDATE campaigns SET repeat = 'send'",
	} {
		if _, err := pool.Exec(ctx, change); err == nil || !strings.Contains(err.Error(), "was approved") {
			t.Errorf("%s: %v, want the database to refuse it", change, err)
		}
	}
	// The sending itself goes on: the worker ends it.
	exec(t, pool, "UPDATE campaigns SET status = 'done', locked_until = NULL WHERE id = $1", id)
	if _, err := pool.Exec(ctx, "UPDATE campaigns SET status = 'sending'"); err == nil {
		t.Error("a campaign that is done went back to sending")
	}
	if _, err := pool.Exec(ctx, "UPDATE texts SET body = 'x'"); err == nil {
		t.Error("the text of a campaign that is done was changed")
	}
}

// A text that somebody changes by SQL while the approval is still open must
// not slip in under it. Before this the guard read the campaign's status
// without holding its row, saw "ready", and the changed text went out. Now
// the change waits for the approval and is then refused.
func TestAChangeDuringAnApprovalWaitsForItAndIsRefused(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	// An approval that is open: it holds the campaign's row, as Approve does.
	approval, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer approval.Rollback(ctx)
	if _, err := approval.Exec(ctx, "SELECT 1 FROM campaigns WHERE id = $1 FOR UPDATE", id); err != nil {
		t.Fatal(err)
	}
	changed := make(chan error, 1)
	go func() {
		_, err := pool.Exec(ctx, "UPDATE texts SET body = 'Bu metni kimse onaylamadı.' WHERE campaign_id = $1 AND channel = 'sms'", id)
		changed <- err
	}()
	select {
	case err := <-changed:
		t.Fatalf("the change did not wait for the open approval (%v): it would be sent under it", err)
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := approval.Exec(ctx, "UPDATE campaigns SET status = 'sending' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if err := approval.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-changed; err == nil || !strings.Contains(err.Error(), "was approved") {
		t.Errorf("after the approval the change: %v, want the database to refuse it", err)
	}
}
