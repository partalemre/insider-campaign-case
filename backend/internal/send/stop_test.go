package send_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"campaign/internal/campaign"
	"campaign/internal/provider"
)

// ledgerOf is the provider's ledger as the proof reads it.
func ledgerOf(p *witness) []campaign.LedgerEntry {
	var theirs []campaign.LedgerEntry
	for _, e := range p.Ledger.Entries() {
		theirs = append(theirs, campaign.LedgerEntry{Key: e.Key, Channel: e.Channel, To: e.To, AcceptedAt: e.AcceptedAt})
	}
	return theirs
}

// The marketer stops a sending in the middle. What had not gone out does not
// go out, nothing is left waiting, the campaign is done, and the provider's
// own ledger has exactly the messages the app calls sent.
func TestAStoppedSendingSendsNothingMoreAndTheLedgerAgrees(t *testing.T) {
	ctx := context.Background()
	pool, p := crowd(t, 300, 0), startProvider(t)
	stopped := false
	run(t, func() bool {
		if !stopped && p.Figures().Accepted >= 40 {
			if err := campaign.Stop(ctx, pool, 1); err != nil {
				t.Fatal(err)
			}
			stopped = true
		}
		return stopped && one[string](t, pool, "SELECT status FROM campaigns WHERE id = 1") == campaign.Done
	}, worker(pool, p), worker(pool, p))

	status, sent := progress(t, pool)
	if status != campaign.Done || sent.StoppedAt == nil {
		t.Fatalf("the campaign is %q, stopped at %v; want done and stopped", status, sent.StoppedAt)
	}
	lane := sent.SMS
	if lane.Sent+lane.Stopped != 300 || lane.Total != 300 || lane.Stopped < 150 || lane.Sent < 40 {
		t.Errorf("%d sent and %d stopped of %d: want all 300 to be one of the two, most of them stopped", lane.Sent, lane.Stopped, lane.Total)
	}
	p.onceEach(lane.Sent)
	proof, err := campaign.ProofOf(ctx, pool, 1, ledgerOf(p))
	if err != nil {
		t.Fatal(err)
	}
	if !proof.Agrees || proof.SMS.One != lane.Sent || proof.SMS.None != lane.Stopped || proof.SMS.More != 0 || proof.SMS.People != 300 {
		t.Errorf("the proof: %+v; want the ledger to agree, %d people with one message and %d with none", proof, lane.Sent, lane.Stopped)
	}
	if left := one[string](t, pool, "SELECT flying::text FROM channels WHERE channel = 'sms'"); left != "{}" {
		t.Errorf("the channel still counts requests on their way: %s", left)
	}

	// And it stays so: a worker that goes on finds nothing to send.
	before := p.Figures().Accepted
	ctx2, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	worker(pool, p).Run(ctx2)
	if after := p.Figures().Accepted; after != before {
		t.Errorf("after the stop the provider took %d more messages", after-before)
	}
}

// Two messages may have reached the provider when the sending stops: one it
// took without answering, one it answered with an error. Neither is called
// anything on the app's own word. The provider is asked to cancel their
// keys: the first it has, so it is "sent"; the second it never took and now
// never will, so it is "stopped", and its key is refused from then on.
func TestAMessageOnItsWayWhenTheSendingStopsIsAskedAboutAtTheProvider(t *testing.T) {
	ctx := context.Background()
	pool, p := sending(t), startProvider(t)
	taken, refused := key(t, pool, ece), key(t, pool, nameless)
	p.Fault(provider.Fault{Fault: "drop", Times: 50, To: ece})
	p.Fault(provider.Fault{Fault: "500", Times: 50, To: nameless})
	w := worker(pool, p)
	w.Backoff = 2 * time.Second // the next try of the two would come long after the stop
	stopped := false
	run(t, func() bool {
		tried := p.Requests()
		if !stopped && tried[taken] >= 1 && tried[refused] >= 1 &&
			one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'retrying' AND doubt AND locked_by IS NULL") == 2 &&
			one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'") == 12 {
			if err := campaign.Stop(ctx, pool, 1); err != nil {
				t.Fatal(err)
			}
			stopped = true
		}
		return stopped && one[string](t, pool, "SELECT status FROM campaigns WHERE id = 1") == campaign.Done
	}, w)

	if got := one[string](t, pool, "SELECT status FROM messages WHERE id = $1", taken); got != "sent" {
		t.Errorf("the message the provider took without answering is %q, want sent", got)
	}
	if got := one[string](t, pool, "SELECT status || ' ' || reason FROM messages WHERE id = $1", refused); got != "stopped stopped" {
		t.Errorf("the message the provider never took is %q, want stopped", got)
	}
	if state := p.Ledger.State(refused).State; state != "cancelled" {
		t.Errorf("the provider calls the key of the stopped message %q, want cancelled", state)
	}
	if tried := p.Requests(); tried[taken] != 1 || tried[refused] != 1 {
		t.Errorf("the two messages were handed over %d and %d times, want once each: nothing is tried after a stop", tried[taken], tried[refused])
	}
	_, sent := progress(t, pool)
	if sent.SMS.Sent+sent.Email.Sent != 13 || sent.SMS.Stopped != 1 || sent.SMS.Unknown+sent.SMS.Failed != 0 {
		t.Errorf("the campaign: %+v and %+v; want 13 sent and 1 stopped", sent.SMS, sent.Email)
	}
	p.onceEach(13)
}

// A worker that took a message before the stop finds at its gate that
// nothing of this campaign leaves any more, and keeps no place in the
// channel for it.
func TestAMessageTakenBeforeTheStopDoesNotLeaveAfterIt(t *testing.T) {
	ctx := context.Background()
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	held, err := w.Take(ctx, "sms", 3)
	if err != nil || len(held) != 3 {
		t.Fatalf("took %d messages, %v", len(held), err)
	}
	// One of them was tried before and may have reached the provider.
	do(t, pool, "UPDATE messages SET doubt = true, attempts = 1 WHERE id = $1", held[0].ID())
	if err := campaign.Stop(ctx, pool, 1); err != nil {
		t.Fatal(err)
	}
	for _, m := range held {
		if granted, err := w.Gate(ctx, m); err != nil || granted {
			t.Errorf("after the stop the gate let a request leave (%v, %v)", granted, err)
		}
	}
	if left := one[string](t, pool, "SELECT flying::text FROM channels WHERE channel = 'sms'"); left != "{}" {
		t.Errorf("the channel counts requests on their way that never left: %s", left)
	}
	if got := one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'stopped' AND reason = 'stopped'"); got != 13 {
		t.Errorf("%d messages are stopped at once, want the 13 that were never tried", got)
	}
	if got := one[string](t, pool, "SELECT status FROM messages WHERE id = $1", held[0].ID()); got != "queued" {
		t.Errorf("the message that may have reached the provider is %q before anybody asked, want still waiting", got)
	}
	if status, _ := progress(t, pool); status != campaign.Sending {
		t.Errorf("the campaign is %q while one message is being asked about, want sending", status)
	}

	// The worker asks the provider, which never saw it: stopped too.
	do(t, pool, "UPDATE messages SET locked_by = NULL, locked_until = NULL")
	finish(t, pool, w)
	if got := one[int](t, pool, "SELECT count(*) FROM messages WHERE status = 'stopped'"); got != 14 {
		t.Errorf("%d messages are stopped in the end, want all 14", got)
	}
	if len(p.Requests()) != 0 {
		t.Errorf("the provider was handed %d messages after the stop", len(p.Requests()))
	}
}

// A stop that lands while a worker's gate waits for the message's row: the
// channel has given the place, and the message cannot take it any more. The
// place must not stay behind as a request on its way. (On a slow machine one
// did, in the test above.)
func TestAPlaceTheGateGaveToAMessageThatWasStoppedMeanwhileIsGivenBack(t *testing.T) {
	ctx := context.Background()
	pool, p := sending(t), startProvider(t)
	w := worker(pool, p)
	held, err := w.Take(ctx, "sms", 1)
	if err != nil || len(held) != 1 {
		t.Fatalf("took %d messages, %v", len(held), err)
	}
	// The stop holds the message's row while the gate comes.
	stop, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stop.Rollback(ctx)
	if _, err := stop.Exec(ctx, "UPDATE messages SET status = 'stopped', reason = 'stopped' WHERE id = $1", held[0].ID()); err != nil {
		t.Fatal(err)
	}
	granted := make(chan bool, 1)
	go func() {
		ok, err := w.Gate(ctx, held[0])
		if err != nil {
			t.Error(err)
		}
		granted <- ok
	}()
	time.Sleep(200 * time.Millisecond) // the gate has its place and waits for the row
	if err := stop.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if <-granted {
		t.Error("the gate let a stopped message leave")
	}
	if left := one[string](t, pool, "SELECT flying::text FROM channels WHERE channel = 'sms'"); left != "{}" {
		t.Errorf("the channel counts a request on its way that never left: %s", left)
	}
	if len(p.Requests()) != 0 {
		t.Error("the provider was handed a stopped message")
	}
}

// A stopped campaign does not start again, whoever asks: not through the
// app, and not behind its back.
func TestAStoppedCampaignNeverStartsAgain(t *testing.T) {
	ctx := context.Background()
	pool := sending(t)
	if err := campaign.Stop(ctx, pool, 1); err != nil {
		t.Fatal(err)
	}
	if err := campaign.Stop(ctx, pool, 1); !errors.Is(err, campaign.ErrNotSending) {
		t.Errorf("a second stop: %v, want ErrNotSending", err)
	}
	if err := campaign.Stop(ctx, pool, 99); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("a stop of no campaign: %v, want ErrNotFound", err)
	}
	for _, statement := range []string{
		"UPDATE campaigns SET stopped_at = NULL WHERE id = 1",
		"UPDATE campaigns SET stopped_at = now() + interval '1 hour' WHERE id = 1",
	} {
		if _, err := pool.Exec(ctx, statement); err == nil {
			t.Errorf("the database took %q", statement)
		}
	}
	// A campaign that is not being sent cannot be stopped behind the app's back either.
	do(t, pool, "INSERT INTO campaigns (brief, status) VALUES ('başka', 'ready')")
	if _, err := pool.Exec(ctx, "UPDATE campaigns SET stopped_at = now() WHERE id = 2"); err == nil {
		t.Error("the database let a campaign that is not being sent be stopped")
	}
	if err := campaign.Stop(ctx, pool, 2); !errors.Is(err, campaign.ErrNotSending) {
		t.Errorf("a stop of a campaign that waits for approval: %v, want ErrNotSending", err)
	}
}
