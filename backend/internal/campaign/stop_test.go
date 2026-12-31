package campaign_test

import (
	"context"
	"testing"
	"time"

	"campaign/internal/campaign"
)

// The proof counts people by what the sending service's ledger has for
// their number or address: nobody is "one message" on the app's own word.
func TestTheProofCountsPeopleByWhatTheLedgerHasForThem(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil {
		t.Fatal(err)
	}
	type row struct{ key, channel, address string }
	var ours []row
	rows, err := pool.Query(ctx, "SELECT id::text, channel, address FROM messages WHERE campaign_id = $1 ORDER BY channel DESC, customer_id", id)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.key, &r.channel, &r.address); err != nil {
			t.Fatal(err)
		}
		ours = append(ours, r)
	}
	if rows.Err() != nil || len(ours) < 6 {
		t.Fatalf("%d messages, %v", len(ours), rows.Err())
	}
	sms := 0
	for _, r := range ours {
		if r.channel == "sms" {
			sms++
		}
	}

	// The ledger took every message but the first SMS, all in one second,
	// and the second SMS twice: once more under a key the app never wrote.
	at := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	var theirs []campaign.LedgerEntry
	for i, r := range ours[1:] {
		theirs = append(theirs, campaign.LedgerEntry{Key: r.key, Channel: r.channel, To: r.address, AcceptedAt: at.Add(time.Duration(i) * time.Millisecond)})
	}
	theirs = append(theirs, campaign.LedgerEntry{Key: "a-key-of-nobody", Channel: "sms", To: ours[1].address, AcceptedAt: at.Add(3 * time.Second)})
	// The app calls all of them sent, also the one the ledger does not have.
	if _, err := pool.Exec(ctx, "UPDATE messages SET status = 'sent', sent_at = now() WHERE campaign_id = $1", id); err != nil {
		t.Fatal(err)
	}

	proof, err := campaign.ProofOf(ctx, pool, id, theirs)
	if err != nil {
		t.Fatal(err)
	}
	want := campaign.Proof{
		SMS:        campaign.ProofLane{People: sms, None: 1, One: sms - 2, More: 1, Busiest: sms - 1},
		Email:      campaign.ProofLane{People: len(ours) - sms, None: 0, One: len(ours) - sms, More: 0, Busiest: len(ours) - sms},
		Agrees:     false,
		OnlyOurs:   1,
		OnlyTheirs: 1,
	}
	if proof != want {
		t.Errorf("the proof is %+v, want %+v", proof, want)
	}

	// With exactly the app's sent messages in the ledger the two agree.
	if _, err := pool.Exec(ctx, "UPDATE messages SET status = 'failed' WHERE id = $1", ours[0].key); err == nil {
		proof, err = campaign.ProofOf(ctx, pool, id, theirs[:len(theirs)-1])
		if err != nil {
			t.Fatal(err)
		}
		if !proof.Agrees || proof.OnlyOurs != 0 || proof.OnlyTheirs != 0 || proof.SMS.None != 1 || proof.SMS.More != 0 {
			t.Errorf("with the same messages on both sides the proof is %+v, want it to agree", proof)
		}
	}
}

// "Count them as having bought" writes a purchase the campaign's own rule
// counts, so the last look before sending holds that person back, and only
// in a campaign that asked for people who did not buy.
func TestAPurchaseOnTrialIsOneTheCampaignsRuleCounts(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	if _, err := pool.Exec(ctx, `INSERT INTO campaigns (brief, status, plan) VALUES ('ayakkabı almayanlar', 'ready',
		'{"parts":[],"questions":[],"rules":[{"kind":"event","event":"purchase","negated":true,"categories":["ayakkabı"],"price":"discounted_only","period":{"from_days_ago":30,"to_days_ago":0}}]}')`); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := pool.QueryRow(ctx, "SELECT max(id) FROM campaigns").Scan(&id); err != nil {
		t.Fatal(err)
	}
	found, err := campaign.Bought(ctx, pool, id, 1, noon)
	if err != nil || !found {
		t.Fatalf("a purchase of customer 1: %v, %v", found, err)
	}
	var category string
	var discounted bool
	if err := pool.QueryRow(ctx, "SELECT category, discounted FROM customer_events WHERE customer_id = 1 AND kind = 'purchase' AND occurred_at = $1", noon).
		Scan(&category, &discounted); err != nil || category != "ayakkabı" || !discounted {
		t.Errorf("the purchase is of %q, discounted %v (%v); want one the rule counts: ayakkabı, discounted", category, discounted, err)
	}
	looks, err := campaign.LastLook(ctx, pool, id, "sms", []int64{1, 4}, noon)
	if err != nil {
		t.Fatal(err)
	}
	if !looks[1].Bought || looks[4].Bought {
		t.Errorf("after the purchase the last look says bought: %v for customer 1 and %v for customer 4; want true and false", looks[1].Bought, looks[4].Bought)
	}
	if found, err := campaign.Bought(ctx, pool, id, 999999, noon); err != nil || found {
		t.Errorf("a purchase of nobody: %v, %v", found, err)
	}
	if _, err := campaign.Bought(ctx, pool, 999999, 1, noon); err != campaign.ErrNotFound {
		t.Errorf("a purchase in no campaign: %v, want ErrNotFound", err)
	}
}
