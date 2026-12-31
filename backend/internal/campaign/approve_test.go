package campaign_test

import (
	"campaign/internal/db/dbtest"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// What is read is what goes out, and an approval passes once (APR-1 to
// APR-8). Every test here was red before approve.go.

// number asks the database for one number.
func number(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) (n int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// The hole of 94e52d1: one person left the audience and another came in,
// the totals stayed the same, the approval passed, and somebody the marketer
// never saw got a message.
func TestOnlyPeopleOfTheFrozenListGetAMessageAndTheOthersAreNotHeldBack(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	view, _ := campaign.Load(ctx, pool, id, noon)
	if view.List == nil || view.List.SMS != 4 || view.List.Email != 6 || !view.List.At.Equal(noon) || len(view.List.Dropped) != 0 {
		t.Fatalf("the list of a campaign that waits for approval: %+v, want 4 SMS and 6 e-mails, frozen at noon", view.List)
	}

	// Witness 1 withdraws the consent for the SMS, and witness 3, who had no
	// consent on record and so is not on the list, gives one.
	exec(t, pool, "UPDATE consents SET status = 'refused' WHERE customer_id = 1 AND channel = 'sms'")
	exec(t, pool, "INSERT INTO consents (customer_id, channel, status, changed_at) VALUES (3, 'sms', 'granted', now())")
	view, _ = campaign.Load(ctx, pool, id, noon)
	if view.Audience.SMS != 4 || view.List.SMS != 4 {
		t.Fatalf("after one left and one came: %d would get the SMS today and the list has %d; the test wants 4 and 4, the same total", view.Audience.SMS, view.List.SMS)
	}
	if on := number(t, pool, "SELECT count(*) FROM recipients WHERE campaign_id = $1 AND customer_id = 3", id); on != 0 {
		t.Fatalf("witness 3 is on the list %d times, want never: the list is frozen", on)
	}

	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil {
		t.Fatalf("one withdrawn consent held everybody back: %v", err)
	}
	if n := messages(t, pool, "m.customer_id = 3"); n != 0 {
		t.Errorf("%d messages to witness 3, whom the marketer never saw on the list", n)
	}
	if n := messages(t, pool, "m.customer_id = 1 AND m.channel = 'sms'"); n != 0 {
		t.Errorf("%d SMS to witness 1, who withdrew the consent before the click", n)
	}
	if n := messages(t, pool, "NOT EXISTS (SELECT 1 FROM recipients r WHERE r.campaign_id = m.campaign_id AND r.customer_id = m.customer_id AND r.channel = m.channel AND r.dropped = '')"); n != 0 {
		t.Errorf("%d messages for people who are not on the list, or are marked as dropped", n)
	}
	if sms, email := messages(t, pool, "m.channel = 'sms'"), messages(t, pool, "m.channel = 'email'"); sms != 3 || email != 6 {
		t.Errorf("%d SMS and %d e-mails were queued, want 3 and 6: everybody else of the list", sms, email)
	}
	// The screen says how many fell out and why; the list itself did not shrink.
	view, _ = campaign.Load(ctx, pool, id, noon)
	want := []campaign.Drop{{Channel: db.SMS, Why: "refused", N: 1}}
	if view.Status != campaign.Sending || view.List.SMS != 4 || len(view.List.Dropped) != 1 || view.List.Dropped[0] != want[0] {
		t.Errorf("after the approval: status %q, list %+v; want sending and %+v dropped", view.Status, view.List, want)
	}
	if view.Sending.SMS.Total != 3 || view.Sending.Email.Total != 6 {
		t.Errorf("sending %+v, want 3 and 6", view.Sending)
	}
}

// Somebody of the list who no longer fits the rules gets nothing either,
// and is counted with that reason.
func TestSomebodyWhoLeftTheAudienceSinceTheListGetsNothing(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	left := number(t, pool, "SELECT min(customer_id) FROM recipients WHERE campaign_id = $1 AND channel = 'email'", id)
	exec(t, pool, "UPDATE customers SET city = 'Ankara' WHERE id = $1", left)
	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil {
		t.Fatal(err)
	}
	if n := number(t, pool, "SELECT count(*) FROM messages WHERE customer_id = $1", left); n != 0 {
		t.Errorf("%d messages to witness %d, who lives in Ankara now", n, left)
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	dropped := 0
	for _, drop := range view.List.Dropped {
		if drop.Why != campaign.DroppedLeft {
			t.Errorf("dropped %+v, want only people who left the audience", drop)
		}
		dropped += drop.N
	}
	if total := view.Sending.SMS.Total + view.Sending.Email.Total; dropped == 0 || total+dropped != 10 {
		t.Errorf("%d messages and %d dropped, want them to add up to the 10 of the list", total, dropped)
	}
}

func TestAListOlderThanADayOrOfAnotherVersionIsNotApproved(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	tomorrow := noon.Add(campaign.ListAge + time.Minute)

	if err := campaign.Approve(ctx, pool, id, seen, tomorrow); !errors.Is(err, campaign.ErrStale) || messages(t, pool, "true") != 0 {
		t.Fatalf("a list of yesterday: %v and %d messages, want ErrStale and none", err, messages(t, pool, "true"))
	}
	// Exactly a day old still passes; a list that is fresh is left alone.
	if made, err := campaign.Refresh(ctx, pool, id, noon.Add(campaign.ListAge)); made || err != nil {
		t.Fatalf("a list that is a day old was made anew (%v, %v)", made, err)
	}
	// The new list comes with a new version: the screen that shows the old
	// one cannot approve the new one unseen.
	if made, err := campaign.Refresh(ctx, pool, id, tomorrow); !made || err != nil {
		t.Fatalf("the list of yesterday was not made anew (%v, %v)", made, err)
	}
	view, _ := campaign.Load(ctx, pool, id, tomorrow)
	if view.Version != 2 || view.List == nil || !view.List.At.Equal(tomorrow) || view.Status != campaign.Ready {
		t.Fatalf("after the new list: version %d, list %+v", view.Version, view.List)
	}
	if err := campaign.Approve(ctx, pool, id, seen, tomorrow); !errors.Is(err, campaign.ErrChanged) || messages(t, pool, "true") != 0 {
		t.Errorf("the old screen approving the new list: %v, want ErrChanged and no message", err)
	}
	now := campaign.Approval{Version: view.Version, SMS: view.List.SMS, Email: view.List.Email}
	if err := campaign.Approve(ctx, pool, id, now, tomorrow); err != nil || messages(t, pool, "true") != now.SMS+now.Email {
		t.Errorf("the new list, seen and approved: %v, %d messages, want %d", err, messages(t, pool, "true"), now.SMS+now.Email)
	}

	// A text the marketer changes keeps the people: the list stays, as the
	// list of the new version, and its day goes on counting.
	pool, id = ready(t)
	if err := campaign.ChangeText(ctx, pool, id, db.SMS, campaign.Edit{Version: 1, Body: "Merhaba {{first_name}}, sepetin duruyor."}); err != nil {
		t.Fatal(err)
	}
	view, _ = campaign.Load(ctx, pool, id, noon)
	if view.Version != 2 || view.List == nil || !view.List.At.Equal(noon) || view.List.SMS != 4 {
		t.Fatalf("after a changed text: version %d, list %+v; want the same list", view.Version, view.List)
	}
	if err := campaign.Approve(ctx, pool, id, seen, noon); !errors.Is(err, campaign.ErrChanged) {
		t.Errorf("the version before the changed text: %v, want ErrChanged", err)
	}
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: 2, SMS: 4, Email: 6}, noon); err != nil {
		t.Errorf("the version with the changed text: %v", err)
	}

	// A version that moved on without its list is not approved either.
	pool, id = ready(t)
	exec(t, pool, "UPDATE campaigns SET version = version + 1 WHERE id = $1", id)
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: 2, SMS: 4, Email: 6}, noon); !errors.Is(err, campaign.ErrStale) {
		t.Errorf("a list of another version: %v, want ErrStale", err)
	}
}

// A campaign that was ready before there were lists (an older installation)
// gets its list at the approval, and the numbers that were seen must be its
// numbers, as the rule was before.
func TestACampaignFromBeforeTheListsIsApprovedByItsNumbers(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	exec(t, pool, "DELETE FROM recipients")
	exec(t, pool, "UPDATE campaigns SET listed_at = NULL, listed_version = NULL")
	if view, _ := campaign.Load(ctx, pool, id, noon); view.List != nil {
		t.Fatalf("list %+v, want none", view.List)
	}
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: 1, SMS: 5, Email: 6}, noon); !errors.Is(err, campaign.ErrChanged) || messages(t, pool, "true") != 0 {
		t.Fatalf("numbers that are not the list's: %v, want ErrChanged and no message", err)
	}
	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil || messages(t, pool, "true") != 10 {
		t.Fatalf("the numbers of the list: %v, %d messages", err, messages(t, pool, "true"))
	}
}

// "The same message never reaches the same person twice" also across
// campaigns: the marketer is told, and chooses. Before this the sample
// brief sent twice reached everybody twice without a word.
func TestTheSameTextFromAnotherCampaignIsSaidAndTheMarketerChooses(t *testing.T) {
	ctx := context.Background()
	pool, first := ready(t)
	if view, _ := campaign.Load(ctx, pool, first, noon); view.List.Repeat != (campaign.Channels{}) || view.List.RepeatAt != nil ||
		view.List.Fresh != (campaign.Channels{SMS: 4, Email: 6}) {
		t.Fatalf("the first campaign: %+v, want nobody who had the text", view.List)
	}
	if err := campaign.Approve(ctx, pool, first, seen, noon); err != nil {
		t.Fatal(err)
	}

	// The same brief again: the fake model writes the same two texts.
	second := newCampaign(t, pool)
	view := written(t, pool, fakeWriter{plan: samplePlan()}, second)
	if view.List == nil || view.List.Repeat != (campaign.Channels{SMS: 4, Email: 6}) || view.List.RepeatAt == nil ||
		view.List.Fresh != (campaign.Channels{}) || view.List.Choice != "" {
		t.Fatalf("the second campaign: %+v, want all 4 and 6 as people who had the text, and nothing chosen", view.List)
	}
	approval := campaign.Approval{Version: view.Version, SMS: 4, Email: 6}
	// No choice: nothing goes.
	if err := campaign.Approve(ctx, pool, second, approval, noon); !errors.Is(err, campaign.ErrChoose) || messages(t, pool, "m.campaign_id = 2") != 0 {
		t.Fatalf("an approval that does not choose: %v, want ErrChoose and no message", err)
	}
	// "Not to them" when that is everybody: nothing goes and nothing is
	// marked, the campaign still waits, and the other choice is still open.
	approval.Repeat = campaign.RepeatSkip
	if err := campaign.Approve(ctx, pool, second, approval, noon); !errors.Is(err, campaign.ErrAllHadIt) {
		t.Fatalf("not to anybody who had it, which is everybody: %v, want ErrAllHadIt", err)
	}
	if view, _ = campaign.Load(ctx, pool, second, noon); view.Status != campaign.Ready || len(view.List.Dropped) != 0 || messages(t, pool, "m.campaign_id = 2") != 0 {
		t.Fatalf("after the refusal: status %q, dropped %+v", view.Status, view.List.Dropped)
	}
	approval.Repeat = "maybe"
	if err := campaign.Approve(ctx, pool, second, approval, noon); !errors.Is(err, campaign.ErrNoSuch) {
		t.Errorf("a choice there is not: %v, want ErrNoSuch", err)
	}
	approval.Repeat = campaign.RepeatSend
	if err := campaign.Approve(ctx, pool, second, approval, noon); err != nil || messages(t, pool, "m.campaign_id = 2") != 10 {
		t.Fatalf("to them too: %v, %d messages, want 10", err, messages(t, pool, "m.campaign_id = 2"))
	}
	if view, _ = campaign.Load(ctx, pool, second, noon); view.List.Choice != campaign.RepeatSend || len(view.List.Dropped) != 0 {
		t.Errorf("after the approval: %+v, want the choice kept", view.List)
	}

	// A third time, with another SMS: only the e-mail is the same message.
	// "Not to them" sends the SMS to everybody and the e-mail to nobody.
	third := newCampaign(t, pool)
	view = written(t, pool, fakeWriter{plan: samplePlan()}, third)
	if err := campaign.ChangeText(ctx, pool, third, db.SMS, campaign.Edit{Version: view.Version, Body: "Merhaba {{first_name}}, sepetin hâlâ duruyor."}); err != nil {
		t.Fatal(err)
	}
	view, _ = campaign.Load(ctx, pool, third, noon)
	if view.List.Repeat != (campaign.Channels{Email: 6}) || view.List.Fresh != (campaign.Channels{SMS: 4}) {
		t.Fatalf("the third campaign: %+v, want the e-mail as the same message and the SMS as a new one", view.List)
	}
	if err := campaign.Approve(ctx, pool, third, campaign.Approval{Version: view.Version, SMS: 4, Email: 6, Repeat: campaign.RepeatSkip}, noon); err != nil {
		t.Fatal(err)
	}
	if sms, email := messages(t, pool, "m.campaign_id = 3 AND m.channel = 'sms'"), messages(t, pool, "m.campaign_id = 3 AND m.channel = 'email'"); sms != 4 || email != 0 {
		t.Errorf("%d SMS and %d e-mails, want 4 and 0", sms, email)
	}
	view, _ = campaign.Load(ctx, pool, third, noon)
	if len(view.List.Dropped) != 1 || view.List.Dropped[0] != (campaign.Drop{Channel: db.Email, Why: campaign.DroppedRepeat, N: 6}) {
		t.Errorf("dropped %+v, want the 6 e-mails as repeats", view.List.Dropped)
	}

	// A message that failed for good, or was held back, reached nobody: it
	// does not make the next one a repeat.
	pool, first = ready(t)
	if err := campaign.Approve(ctx, pool, first, seen, noon); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, "UPDATE messages SET status = 'failed' WHERE channel = 'sms'")
	exec(t, pool, "UPDATE messages SET status = 'sent', sent_at = $1 WHERE channel = 'email'", noon.Add(-26*time.Hour))
	second = newCampaign(t, pool)
	view = written(t, pool, fakeWriter{plan: samplePlan()}, second)
	if view.List.Repeat != (campaign.Channels{Email: 6}) || view.List.RepeatAt == nil || !view.List.RepeatAt.Equal(noon.Add(-26*time.Hour)) {
		t.Errorf("after failed SMS and sent e-mails: %+v, want only the e-mails as repeats, sent 26 hours ago", view.List)
	}
}

// The same text to the same number is the same message, whoever holds the
// number: two people who share a phone and are in the audiences of two
// campaigns, or a number that went from one customer to another. A reviewer
// sent the same SMS twice to 13 numbers this way, with "not to those who had
// it" chosen, and the marketer was not told.
func TestTheSameTextToTheSameNumberIsTheSameMessageWhoeverHoldsIt(t *testing.T) {
	ctx := context.Background()
	pool, first := ready(t)
	if err := campaign.Approve(ctx, pool, first, seen, noon); err != nil {
		t.Fatal(err)
	}
	// The number the first campaign sent its SMS to for witness 1 is witness
	// 3's now, who was on no list and says yes to the SMS.
	exec(t, pool, "UPDATE customers SET phone = (SELECT phone FROM customers WHERE id = 1) WHERE id = 3")
	exec(t, pool, "UPDATE customers SET phone = NULL WHERE id = 1")
	exec(t, pool, "INSERT INTO consents (customer_id, channel, status, changed_at) VALUES (3, 'sms', 'granted', now())")

	second := newCampaign(t, pool)
	view := written(t, pool, fakeWriter{plan: samplePlan()}, second)
	if on := number(t, pool, "SELECT count(*) FROM recipients WHERE campaign_id = $1 AND customer_id = 3 AND channel = 'sms'", second); on != 1 {
		t.Fatalf("witness 3 is on the second list %d times, the test wants once", on)
	}
	if view.List.Repeat != (campaign.Channels{SMS: 4, Email: 6}) || view.List.Fresh != (campaign.Channels{}) {
		t.Fatalf("the second campaign: %+v had it and %+v did not; want all 4 numbers and 6 addresses as having had it",
			view.List.Repeat, view.List.Fresh)
	}
	approval := campaign.Approval{Version: view.Version, SMS: 4, Email: 6, Repeat: campaign.RepeatSkip}
	if err := campaign.Approve(ctx, pool, second, approval, noon); !errors.Is(err, campaign.ErrAllHadIt) || messages(t, pool, "m.campaign_id = 2") != 0 {
		t.Errorf("not to those who had it: %v and %d messages, want ErrAllHadIt and none: the number had this SMS", err, messages(t, pool, "m.campaign_id = 2"))
	}
}

// A number that becomes somebody else's while an approval runs must not get
// two messages. The approval drops people and writes messages in two
// statements, each reading the customers as they are at that moment; it
// holds the people of its list for both. (A second reviewer read this in
// the code; nothing in the app changes a number, an import from outside
// could.)
func TestANumberThatChangesHandsDuringAnApprovalGetsOneMessage(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	var shared string
	if err := pool.QueryRow(ctx, "SELECT phone FROM customers WHERE id = 1").Scan(&shared); err != nil {
		t.Fatal(err)
	}
	var other int64
	if err := pool.QueryRow(ctx, "SELECT customer_id FROM recipients WHERE campaign_id = $1 AND channel = 'sms' AND customer_id <> 1 ORDER BY customer_id LIMIT 1", id).Scan(&other); err != nil {
		t.Fatal(err)
	}
	// Somebody else on the list is given witness 1's number, and that
	// change is still open when the approval comes.
	change, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer change.Rollback(ctx)
	if _, err := change.Exec(ctx, "UPDATE customers SET phone = $1 WHERE id = $2", shared, other); err != nil {
		t.Fatal(err)
	}
	approved := make(chan error, 1)
	go func() { approved <- campaign.Approve(ctx, pool, id, seen, noon) }()
	select {
	case err := <-approved:
		t.Fatalf("the approval did not wait for the open change of a number on its list (%v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := change.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-approved; err != nil {
		t.Fatal(err)
	}
	if n := messages(t, pool, "m.channel = 'sms' AND m.address = '"+shared+"'"); n != 1 {
		t.Errorf("%d SMS were written for the number two people have now, want one", n)
	}
}

// "Who had the same message before" is asked for every person of the list at
// every view of a campaign that waits, so each of its two ways (by customer,
// by number or address) must be one index lookup. With an index that began
// with the campaign, and numbers of the planner from before the tables
// filled, the question by customer read every message of the earlier
// campaign for every person: a second for one view, measured by the owner's
// preparation session. The plan is asked, not the time.
func TestTheSameMessageIsAskedByAnIndexOfItsOwnEachWay(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	// The planner's numbers are those of empty tables, as on a new installation.
	exec(t, pool, "ANALYZE messages, recipients, texts, customers")
	if err := db.SeedPeople(ctx, pool, noon, db.People()[:2000]); err != nil {
		t.Fatal(err)
	}
	var waiting campaign.View
	for range 3 {
		waiting = again(t, pool)
		if waiting.List.Repeat == (campaign.Channels{}) {
			if err := campaign.Approve(ctx, pool, waiting.ID, approval(waiting), noon); err != nil {
				t.Fatal(err)
			}
			continue
		}
		choice := approval(waiting)
		choice.Repeat = campaign.RepeatSend
		if waiting.ID < 3 {
			if err := campaign.Approve(ctx, pool, waiting.ID, choice, noon); err != nil {
				t.Fatal(err)
			}
		}
	}
	rows, err := pool.Query(ctx, "EXPLAIN SELECT count(*) FILTER (WHERE EXISTS (SELECT 1 "+campaign.Earlier+")) FROM recipients r WHERE r.campaign_id = $1", waiting.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan := ""
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan += line + "\n"
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	for _, index := range []string{"messages_campaign_id_customer_id_channel_key", "messages_by_address"} {
		if !strings.Contains(plan, index) {
			t.Errorf("the plan does not use %s:\n%s", index, plan)
		}
	}
	if strings.Contains(plan, "Seq Scan on messages") {
		t.Errorf("the plan reads all messages:\n%s", plan)
	}
	// Each lookup of messages is by the customer, or by the address: never
	// by the campaign and the channel alone.
	lines := strings.Split(plan, "\n")
	for i, line := range lines {
		if strings.Contains(line, "on messages") && i+1 < len(lines) && strings.Contains(lines[i+1], "Index Cond") &&
			!strings.Contains(lines[i+1], "customer_id") && !strings.Contains(lines[i+1], "address") {
			t.Errorf("messages are looked up by %s:\n%s", strings.TrimSpace(lines[i+1]), plan)
		}
	}
}

// assuming is a model that proposes something the brief does not say and
// offers another choice, until the marketer has said which.
func assuming(asked llm.Asked) llm.Plan {
	plan := samplePlan()
	if len(asked.Answers) == 0 {
		plan.Rules[0].Assumed, plan.Rules[0].Alternatives = "Dönemi ben seçtim.", []string{"Son 7 gün"}
	}
	return plan
}

// Back on the audience step after the texts, a choice can still be changed:
// the texts and the list go with the plan they were made for, and a text
// that is still being written for the old plan is not stored.
func TestAnAnswerAfterTheTextsThrowsThemAwayAndTheyAreWrittenAgain(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	id := newCampaign(t, pool)
	wrote := 0
	writer := fakeWriter{plans: assuming, sees: func(llm.Asked) { wrote++ }}
	view := written(t, pool, writer, id)
	if view.Status != campaign.Ready || view.List == nil || len(view.Texts) != 2 {
		t.Fatalf("status %q, list %+v", view.Status, view.List)
	}

	// A tab with another version cannot say anything.
	if err := campaign.Say(ctx, pool, id, campaign.Said{Version: view.Version + 1, Rule: 1, Text: "Son 7 gün"}); !errors.Is(err, campaign.ErrChanged) {
		t.Errorf("a tap from an older version: %v, want ErrChanged", err)
	}
	if err := campaign.Say(ctx, pool, id, campaign.Said{Version: view.Version, Rule: 1, Text: "Son 7 gün"}); err != nil {
		t.Fatalf("a choice after the texts were written: %v", err)
	}
	after, _ := campaign.Load(ctx, pool, id, noon)
	if after.Status != campaign.Understanding || after.Version != view.Version+1 || len(after.Texts) != 0 || after.List != nil ||
		number(t, pool, "SELECT count(*) FROM recipients") != 0 {
		t.Fatalf("after the choice: status %q, version %d, %d texts, list %+v; want the plan being made again and nothing of the old one", after.Status, after.Version, len(after.Texts), after.List)
	}
	// The tab that still shows the old plan can start no writing.
	after = prepared(t, pool, writer, id)
	if after.Status != campaign.Chosen {
		t.Fatalf("status %q (%s), want chosen", after.Status, after.Error)
	}
	if err := campaign.StartWritingAs(ctx, pool, id, view.Version, noon); !errors.Is(err, campaign.ErrChanged) {
		t.Errorf("writing asked for by a tab with the old version: %v, want ErrChanged", err)
	}
	before := wrote
	if err := campaign.StartWritingAs(ctx, pool, id, after.Version, noon); err != nil {
		t.Fatal(err)
	}
	again := prepared(t, pool, writer, id)
	if again.Status != campaign.Ready || again.List == nil || len(again.Texts) != 2 || wrote != before+2 {
		t.Fatalf("written again: status %q, list %+v, %d texts, the model wrote %d times", again.Status, again.List, len(again.Texts), wrote-before)
	}
	if again.Texts[0].ID == view.Texts[0].ID {
		t.Error("the text of the old plan is still there")
	}
	// After the approval nothing can be said any more.
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: again.Version, SMS: again.List.SMS, Email: again.List.Email}, noon); err != nil {
		t.Fatal(err)
	}
	if err := campaign.Say(ctx, pool, id, campaign.Said{Version: again.Version, Answer: 1}); !errors.Is(err, campaign.ErrSettled) {
		t.Errorf("an answer after the approval: %v, want ErrSettled", err)
	}
}

// A writer that is in the middle of a text when the marketer changes a
// choice works for a plan that is gone: what it writes afterwards is not
// stored, and it does not mark the campaign ready.
func TestATextStillBeingWrittenForAnOlderPlanIsNotStored(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	id := newCampaign(t, pool)
	if view := prepared(t, pool, fakeWriter{plans: assuming}, id); view.Status != campaign.Chosen {
		t.Fatalf("status %q", view.Status)
	}
	if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
		t.Fatal(err)
	}
	inside, release := make(chan struct{}, 4), make(chan struct{})
	loop, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		campaign.PrepareLoop(loop, pool, fakeWriter{plans: assuming, pause: func() { inside <- struct{}{}; <-release }}, clock)
		close(done)
	}()
	defer func() { stop(); <-done }()
	<-inside // the SMS is half written
	if err := campaign.Say(ctx, pool, id, campaign.Said{Version: 1, Rule: 1, Text: "Son 7 gün"}); err != nil {
		t.Fatalf("a choice while the texts are being written: %v", err)
	}
	close(release) // the old writer finishes its texts now
	deadline := time.Now().Add(10 * time.Second)
	for {
		view, _ := campaign.Load(ctx, pool, id, noon)
		if view.Status == campaign.Ready || view.Status == campaign.Writing || len(view.Texts) != 0 {
			t.Fatalf("the writer of the old plan left status %q and %d texts", view.Status, len(view.Texts))
		}
		if view.Status == campaign.Chosen {
			if view.Version != 2 || view.Error != "" {
				t.Errorf("version %d, error %q; want the new plan and no failure", view.Version, view.Error)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still %q after 10 seconds", view.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A draft is shown as two customers would get it before it is stored.
func TestADraftIsShownForACustomerWithANameAndOneWithout(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	preview, err := campaign.PreviewDraft(ctx, pool, id, db.SMS, campaign.Draft{Subject: "yok sayılır", Body: "  Merhaba {{first_name}}, sepetin duruyor.\r\n"})
	if err != nil {
		t.Fatal(err)
	}
	if preview.BodyNamed != "Merhaba Ece, sepetin duruyor." || preview.BodyNameless != "Merhaba, sepetin duruyor." ||
		preview.SubjectNamed != "" || preview.Footer != campaign.Footer(db.SMS) || len(preview.Findings) != 0 {
		t.Errorf("preview %+v", preview)
	}
	// What would refuse the text is said before it is stored.
	preview, err = campaign.PreviewDraft(ctx, pool, id, db.Email, campaign.Draft{Subject: "Sepetin", Body: "Merhaba {{first_name}}, bak: https://ornek.example"})
	if err != nil || len(preview.Findings) == 0 || !preview.Findings[0].Hard {
		t.Errorf("a draft with a link: %+v, %v; want a hard finding", preview.Findings, err)
	}
	// Nothing was stored.
	if view, _ := campaign.Load(ctx, pool, id, noon); view.Version != 1 || view.Texts[0].Edited {
		t.Errorf("the preview changed the campaign: version %d", view.Version)
	}
	if _, err := campaign.PreviewDraft(ctx, pool, id, "fax", campaign.Draft{Body: "x"}); !errors.Is(err, campaign.ErrNoSuch) {
		t.Errorf("a channel there is not: %v", err)
	}
	if _, err := campaign.PreviewDraft(ctx, pool, 99, db.SMS, campaign.Draft{Body: "x"}); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("a campaign there is not: %v", err)
	}
}

// The screen gets views from the stream and as answers to its own requests,
// out of order at times. Every change it shows raises the number of the
// view, so the older of two views can be told and dropped.
func TestEveryChangeTheScreenShowsRaisesTheNumberOfTheView(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	id := newCampaign(t, pool)
	last := int64(-1)
	newer := func(what string) campaign.View {
		t.Helper()
		view, err := campaign.Load(ctx, pool, id, noon)
		if err != nil {
			t.Fatal(err)
		}
		if view.Rev <= last {
			t.Errorf("%s: the view has number %d, the one before it had %d", what, view.Rev, last)
		}
		last = view.Rev
		return view
	}
	newer("a new campaign")
	prepared(t, pool, fakeWriter{plan: samplePlan()}, id)
	newer("the plan")
	if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
		t.Fatal(err)
	}
	newer("the texts were asked for")
	// A text that grows: the writer is stopped after its first piece.
	inside, release := make(chan struct{}, 4), make(chan struct{})
	loop, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		campaign.PrepareLoop(loop, pool, fakeWriter{plan: samplePlan(), pause: func() { inside <- struct{}{}; <-release }}, clock)
		close(done)
	}()
	<-inside
	if view := newer("the first piece of a text"); view.Status != campaign.Writing || view.Texts[0].Body == "" {
		t.Fatalf("status %q, SMS %q; want the first piece on the way", view.Status, view.Texts[0].Body)
	}
	close(release)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if view, _ := campaign.Load(ctx, pool, id, noon); view.Status == campaign.Ready {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("still %q", view.Status)
		}
	}
	stop()
	<-done
	view := newer("the texts are ready")
	if err := campaign.ChangeText(ctx, pool, id, db.SMS, campaign.Edit{Version: view.Version, Body: "Merhaba {{first_name}}, sepetin duruyor."}); err != nil {
		t.Fatal(err)
	}
	view = newer("a text of the marketer")
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: view.Version, SMS: 4, Email: 6}, noon); err != nil {
		t.Fatal(err)
	}
	newer("the approval")
	exec(t, pool, "UPDATE campaigns SET status = 'done' WHERE id = $1", id)
	newer("the end of the sending")
}

// The brief itself can be written anew until the approval, on the same
// campaign: everything that was made for the old words goes with them.
func TestTheBriefIsWrittenAnewOnTheSameCampaign(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	before, _ := campaign.Load(ctx, pool, id, noon)
	anew := "İstanbul'daki kullanıcılara haber ver."
	if err := campaign.ChangeBrief(ctx, pool, id, before.Version+1, anew); !errors.Is(err, campaign.ErrChanged) {
		t.Fatalf("a brief from a tab with another version: %v, want ErrChanged", err)
	}
	if err := campaign.ChangeBrief(ctx, pool, id, before.Version, anew); err != nil {
		t.Fatal(err)
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	if view.Brief != anew || view.Status != campaign.Understanding || view.Version != before.Version+1 || len(view.Texts) != 0 ||
		view.List != nil || len(view.Rules) != 0 || len(view.Answers) != 0 || len(view.Parts) != 1 || view.Parts[0].Text != anew {
		t.Fatalf("after the new brief: %+v", view)
	}
	if n := number(t, pool, "SELECT count(*) FROM recipients") + number(t, pool, "SELECT count(*) FROM campaigns"); n != 1 {
		t.Errorf("%d recipients and campaigns, want no list and the one campaign", n)
	}
	// It is read from the start, and goes its way again.
	plan := llm.Plan{Rules: []llm.Rule{{Kind: "city", Cities: []string{"İstanbul"}, Phrases: []string{"İstanbul'daki kullanıcılara"}}}}
	if view = written(t, pool, fakeWriter{plan: plan}, id); view.Status != campaign.Ready || view.List == nil || view.Audience.Matching != 9 {
		t.Fatalf("the new brief prepared: status %q (%s), list %+v, audience %+v", view.Status, view.Error, view.List, view.Audience)
	}
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: view.Version, SMS: view.List.SMS, Email: view.List.Email}, noon); err != nil {
		t.Fatal(err)
	}
	if err := campaign.ChangeBrief(ctx, pool, id, view.Version, "Herkese haber ver."); !errors.Is(err, campaign.ErrSettled) {
		t.Errorf("a new brief after the approval: %v, want ErrSettled", err)
	}
	if err := campaign.ChangeBrief(ctx, pool, 99, 1, "x"); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("a campaign there is not: %v", err)
	}
}
