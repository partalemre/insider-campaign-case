package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// A sending that starts later (BON-2). No test waits for a clock: the hour
// and "now" are passed in. noon is 30 December 2026, 12:00 in Istanbul.

// later is the approval of the ten witnesses' campaign for a later hour.
func later(at string) campaign.Approval {
	approval := seen
	approval.Later, approval.At = true, at
	return approval
}

// evening is an hour of the same day as noon: who fits "the last 30 days"
// is the same then. thirdDay is not: by then other people fit, and the list
// is older than the day an approval allows.
var (
	evening  = time.Date(2026, 12, 30, 18, 0, 0, 0, db.Istanbul)
	thirdDay = time.Date(2027, 1, 2, 9, 0, 0, 0, db.Istanbul)
)

func TestAnApprovalForALaterHourWritesNothingUntilThatHour(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	// Three days on: the list will be older than the day an approval allows.
	if err := campaign.Approve(ctx, pool, id, later("2027-01-02T09:00"), noon); err != nil {
		t.Fatal(err)
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	if view.Status != campaign.Scheduled || view.SendAt == nil || !view.SendAt.Equal(thirdDay) || view.Sending != nil ||
		view.List == nil || view.List.SMS != 4 || view.List.Email != 6 || messages(t, pool, "true") != 0 {
		t.Fatalf("after the approval for later: status %q, at %v, sending %+v, list %+v, %d messages; want scheduled for 2 January 09:00 and nothing queued",
			view.Status, view.SendAt, view.Sending, view.List, messages(t, pool, "true"))
	}
	// The same click arriving again changes nothing and is no error.
	if err := campaign.Approve(ctx, pool, id, later("2027-01-02T09:00"), noon); err != nil {
		t.Errorf("the same approval again: %v", err)
	}
	// An approval for now, or for another hour, is another choice: it is not
	// answered as if it had been done. The approval is taken back first.
	for name, other := range map[string]campaign.Approval{"for now": seen, "for another hour": later("2027-01-03T09:00")} {
		if err := campaign.Approve(ctx, pool, id, other, noon); !errors.Is(err, campaign.ErrWaits) || messages(t, pool, "true") != 0 {
			t.Errorf("an approval %s while it waits: %v, %d messages; want ErrWaits and nothing queued", name, err, messages(t, pool, "true"))
		}
	}
	if view, _ = campaign.Load(ctx, pool, id, noon); view.Status != campaign.Scheduled || !view.SendAt.Equal(thirdDay) {
		t.Fatalf("after them: status %q, at %v", view.Status, view.SendAt)
	}

	// Until the hour: witness 1 withdraws the consent for the SMS; witness 3,
	// who is not on the list, gives one; one of the list moves to Ankara.
	exec(t, pool, "UPDATE consents SET status = 'refused' WHERE customer_id = 1 AND channel = 'sms'")
	exec(t, pool, "INSERT INTO consents (customer_id, channel, status, changed_at) VALUES (3, 'sms', 'granted', now())")
	moved := number(t, pool, "SELECT max(customer_id) FROM recipients WHERE campaign_id = $1 AND channel = 'email'", id)
	exec(t, pool, "UPDATE customers SET city = 'Ankara' WHERE id = $1", moved)

	// A minute before the hour nothing happens.
	if started, err := campaign.StartDue(ctx, pool, thirdDay.Add(-time.Minute)); err != nil || started != 0 || messages(t, pool, "true") != 0 {
		t.Fatalf("a minute before the hour: %d started, %d messages, %v", started, messages(t, pool, "true"), err)
	}
	// At the hour: once, to the people of the list who may still be sent a
	// message and still fit the rules, although the list is three days old.
	if started, err := campaign.StartDue(ctx, pool, thirdDay); err != nil || started != 1 {
		t.Fatalf("at the hour: %d started, %v; want 1", started, err)
	}
	// Three days on other people fit "the last 30 days", so the number is
	// not written here: it is the rows of the list that carry no mark.
	left := number(t, pool, "SELECT count(*) FROM recipients WHERE campaign_id = $1 AND dropped = ''", id)
	if n := messages(t, pool, "true"); n == 0 || n != left || n > 7 {
		t.Errorf("%d messages and %d rows of the list without a mark; want the same, and at most the 7 that are left of the 10 without the three who may not be sent one", n, left)
	}
	if n := messages(t, pool, "m.customer_id = 3"); n != 0 {
		t.Errorf("%d messages to witness 3, who was never on the list", n)
	}
	if n := messages(t, pool, "m.customer_id = 1 AND m.channel = 'sms'"); n != 0 {
		t.Errorf("%d SMS to witness 1, who withdrew the consent before the hour", n)
	}
	if n := number(t, pool, "SELECT count(*) FROM messages WHERE customer_id = $1", moved); n != 0 {
		t.Errorf("%d messages to witness %d, who lives in Ankara by the hour", n, moved)
	}
	if n := messages(t, pool, "NOT EXISTS (SELECT 1 FROM recipients r WHERE r.campaign_id = m.campaign_id AND r.customer_id = m.customer_id AND r.channel = m.channel AND r.dropped = '')"); n != 0 {
		t.Errorf("%d messages for people who are not on the list, or are marked as dropped", n)
	}
	view, _ = campaign.Load(ctx, pool, id, thirdDay)
	if view.Status != campaign.Sending || view.SendAt != nil || view.Sending == nil || len(view.List.Dropped) == 0 {
		t.Errorf("after the start: status %q, at %v, sending %+v, dropped %+v", view.Status, view.SendAt, view.Sending, view.List.Dropped)
	}
	// Asked again, a moment later: nothing more.
	if started, err := campaign.StartDue(ctx, pool, thirdDay.Add(time.Second)); err != nil || started != 0 || messages(t, pool, "true") != left {
		t.Errorf("asked again: %d started, %d messages, %v", started, messages(t, pool, "true"), err)
	}
}

func TestAnEmptyOrPastHourIsRefused(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	for name, approval := range map[string]campaign.Approval{
		"later, and no hour":             later(""),
		"this very minute":               later("2026-12-30T12:00"),
		"an hour ago":                    later("2026-12-30T11:00"),
		"yesterday":                      later("2026-12-29T18:00"),
		"words":                          later("yarın sabah"),
		"a moment in another form":       later("2026-12-31T09:00:00+03:00"),
		"a day that does not exist":      later("2026-12-32T09:00"),
		"an hour, but not said as later": {Version: 1, SMS: 4, Email: 6, At: "2026-12-31T09:00"},
	} {
		err := campaign.Approve(ctx, pool, id, approval, noon)
		view, _ := campaign.Load(ctx, pool, id, noon)
		if !errors.Is(err, campaign.ErrWhen) || view.Status != campaign.Ready || view.SendAt != nil || messages(t, pool, "true") != 0 {
			t.Errorf("%s: %v, status %q, %d messages; want ErrWhen, still ready, nothing queued", name, err, view.Status, messages(t, pool, "true"))
		}
	}
	// The next minute is later.
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T12:01"), noon); err != nil {
		t.Errorf("a minute from now: %v", err)
	}
}

// The approval for later is refused for the same reasons as one for now: it
// must not wait for an hour at which it could only fail.
func TestAnApprovalForLaterIsCheckedLikeOneForNow(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	wrong := later("2026-12-30T18:00")
	wrong.SMS = 5
	if err := campaign.Approve(ctx, pool, id, wrong, noon); !errors.Is(err, campaign.ErrChanged) {
		t.Errorf("numbers that are not the list's: %v, want ErrChanged", err)
	}
	// Nobody may be sent a message: not scheduled, and the list keeps no mark.
	exec(t, pool, "UPDATE consents SET status = 'refused'")
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); !errors.Is(err, campaign.ErrNobody) {
		t.Errorf("nobody who may be sent a message: %v, want ErrNobody", err)
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	if marked := number(t, pool, "SELECT count(*) FROM recipients WHERE campaign_id = $1 AND dropped <> ''", id); view.Status != campaign.Ready || marked != 0 {
		t.Errorf("after the refusals: status %q, %d rows of the list marked; want ready and none", view.Status, marked)
	}
}

func TestAnApprovalForLaterCanBeTakenBackAndGivenAgain(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Unschedule(ctx, pool, id, 1); !errors.Is(err, campaign.ErrChanged) {
		t.Errorf("taking back what was never approved: %v, want ErrChanged", err)
	}
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	if err := campaign.Unschedule(ctx, pool, id, 2); !errors.Is(err, campaign.ErrChanged) {
		t.Errorf("for another version: %v, want ErrChanged", err)
	}
	if err := campaign.Unschedule(ctx, pool, id, 1); err != nil {
		t.Fatal(err)
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	if view.Status != campaign.Ready || view.SendAt != nil || view.Error != "" || view.List == nil || view.List.SMS != 4 || messages(t, pool, "true") != 0 {
		t.Fatalf("taken back: status %q, at %v, error %q, list %+v", view.Status, view.SendAt, view.Error, view.List)
	}
	// Its hour comes and nothing happens.
	if started, err := campaign.StartDue(ctx, pool, evening); err != nil || started != 0 || messages(t, pool, "true") != 0 {
		t.Errorf("the hour of an approval that was taken back: %d started, %v", started, err)
	}
	// The same version is approved again, now: it is not taken for the click
	// that already was, and the messages are written.
	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil {
		t.Fatal(err)
	}
	if view, _ = campaign.Load(ctx, pool, id, noon); view.Status != campaign.Sending || messages(t, pool, "true") != 10 {
		t.Errorf("approved again: status %q, %d messages; want sending and 10", view.Status, messages(t, pool, "true"))
	}
	if err := campaign.Unschedule(ctx, pool, id, 1); !errors.Is(err, campaign.ErrSettled) {
		t.Errorf("taking back a sending that started: %v, want ErrSettled", err)
	}
}

func TestWhileACampaignWaitsForItsHourNothingAboutItChanges(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	before, _ := campaign.Load(ctx, pool, id, noon)
	for name, err := range map[string]error{
		"an answer":       campaign.Say(ctx, pool, id, campaign.Said{Version: 1, Rule: 1, Text: "Son 7 gün"}),
		"another brief":   campaign.ChangeBrief(ctx, pool, id, 1, "Herkese %10 indirim."),
		"another text":    campaign.ChangeText(ctx, pool, id, db.SMS, campaign.Edit{Version: 1, Body: "Merhaba {{first_name}}, sepetin duruyor."}),
		"an acceptance":   campaign.ChangeText(ctx, pool, id, db.Email, campaign.Edit{Version: 1, Subject: "Sepetin", Body: "Merhaba."}),
		"the texts again": campaign.StartWriting(ctx, pool, id, noon),
	} {
		if name == "the texts again" {
			if err != nil {
				t.Errorf("%s: %v, want nothing to happen", name, err)
			}
		} else if !errors.Is(err, campaign.ErrWaits) {
			t.Errorf("%s: %v, want ErrWaits", name, err)
		}
	}
	// The list is not made anew, however old it gets.
	if made, err := campaign.Refresh(ctx, pool, id, noon.Add(48*time.Hour)); err != nil || made {
		t.Errorf("a new list while it waits: made %v, %v", made, err)
	}
	// The database refuses too, whoever asks.
	for _, statement := range []string{
		"UPDATE texts SET body = 'Kazandınız!' WHERE campaign_id = $1",
		"DELETE FROM texts WHERE campaign_id = $1",
		"INSERT INTO recipients (campaign_id, customer_id, channel) VALUES ($1, 3, 'sms')",
		"DELETE FROM recipients WHERE campaign_id = $1",
		"UPDATE recipients SET customer_id = 3 WHERE campaign_id = $1 AND customer_id = 1",
		"UPDATE campaigns SET brief = 'Herkese gönder.' WHERE id = $1",
		"UPDATE campaigns SET version = version + 1 WHERE id = $1",
		"UPDATE campaigns SET status = 'done' WHERE id = $1",
		"UPDATE campaigns SET status = 'understanding' WHERE id = $1",
		"DELETE FROM campaigns WHERE id = $1",
	} {
		if _, err := pool.Exec(ctx, statement, id); err == nil || !strings.Contains(err.Error(), "waits for its hour") {
			t.Errorf("%s: %v, want the database to refuse it", statement, err)
		}
	}
	after, _ := campaign.Load(ctx, pool, id, noon)
	if after.Status != campaign.Scheduled || after.Version != before.Version || after.Brief != before.Brief || len(after.Texts) != 2 ||
		after.Texts[0].Body != before.Texts[0].Body || after.List.SMS != 4 || after.List.Email != 6 {
		t.Errorf("after all that the campaign is %+v", after)
	}
	// And it is still sent at its hour, as it was approved.
	if started, err := campaign.StartDue(ctx, pool, evening); err != nil || started != 1 || messages(t, pool, "true") != 10 {
		t.Errorf("at its hour: %d started, %d messages, %v", started, messages(t, pool, "true"), err)
	}
}

func TestAnHourMissedByMoreThanAnHourSendsNothing(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	// The app was down; it looks again an hour and a second after the hour.
	if started, err := campaign.StartDue(ctx, pool, evening.Add(campaign.Late+time.Second)); err != nil || started != 0 {
		t.Fatalf("more than an hour late: %d started, %v", started, err)
	}
	view, _ := campaign.Load(ctx, pool, id, evening.Add(2*time.Hour))
	if view.Status != campaign.Ready || view.SendAt != nil || messages(t, pool, "true") != 0 ||
		!strings.Contains(view.Error, "30.12.2026 18:00") || !strings.Contains(view.Error, "bir saatten fazla") || !strings.Contains(view.Error, "Hiçbir şey gönderilmedi") {
		t.Fatalf("after the missed hour: status %q, %d messages, error %q; want ready, nothing queued and the reason with the hour",
			view.Status, messages(t, pool, "true"), view.Error)
	}
	// The marketer approves again; the sentence goes with that.
	if err := campaign.Approve(ctx, pool, id, seen, evening.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if view, _ = campaign.Load(ctx, pool, id, evening.Add(2*time.Hour)); view.Status != campaign.Sending || view.Error != "" || messages(t, pool, "true") != 10 {
		t.Errorf("approved again: status %q, error %q, %d messages", view.Status, view.Error, messages(t, pool, "true"))
	}

	// Exactly an hour late is still in time.
	pool, id = ready(t)
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	if started, err := campaign.StartDue(ctx, pool, evening.Add(campaign.Late)); err != nil || started != 1 || messages(t, pool, "true") != 10 {
		t.Errorf("an hour late: %d started, %d messages, %v; want it sent", started, messages(t, pool, "true"), err)
	}
}

// A campaign never becomes "done" with nothing sent: when nobody of the list
// may be sent a message at the hour, it goes back to the approval, and the
// marks the attempt put on the list go with it.
func TestWhenNobodyIsLeftAtTheHourNothingIsSentAndTheCampaignSaysSo(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, "UPDATE consents SET status = 'refused'")
	if started, err := campaign.StartDue(ctx, pool, evening); err != nil || started != 0 {
		t.Fatalf("with nobody left: %d started, %v", started, err)
	}
	view, _ := campaign.Load(ctx, pool, id, evening)
	marked := number(t, pool, "SELECT count(*) FROM recipients WHERE campaign_id = $1 AND dropped <> ''", id)
	if view.Status != campaign.Ready || messages(t, pool, "true") != 0 || marked != 0 || !strings.Contains(view.Error, "kimse kalmamıştı") {
		t.Errorf("status %q, %d messages, %d rows marked, error %q; want ready, none, none and the reason", view.Status, messages(t, pool, "true"), marked, view.Error)
	}
}

// Between the approval and the hour another campaign sends the same text to
// the same people. The marketer was not asked about them, for there were
// none then: they do not get the message a second time.
func TestTheSameMessageSentMeanwhileIsNotSentAgainAtTheHour(t *testing.T) {
	ctx := context.Background()
	pool, first := ready(t)
	if err := campaign.Approve(ctx, pool, first, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	second := newCampaign(t, pool)
	view := written(t, pool, fakeWriter{plan: samplePlan()}, second)
	if view.List == nil || view.List.Repeat != (campaign.Channels{}) {
		t.Fatalf("the second campaign: %+v; a campaign that waits has sent nothing, so nobody had the text", view.List)
	}
	if err := campaign.Approve(ctx, pool, second, campaign.Approval{Version: view.Version, SMS: 4, Email: 6}, noon); err != nil {
		t.Fatal(err)
	}
	if started, err := campaign.StartDue(ctx, pool, evening); err != nil || started != 0 {
		t.Fatalf("at the hour of the first: %d started, %v", started, err)
	}
	if n := number(t, pool, "SELECT count(*) FROM messages WHERE campaign_id = $1", first); n != 0 {
		t.Errorf("%d messages of the first campaign, to people who had the same text from the second", n)
	}
	if n := number(t, pool, "SELECT count(*) FROM (SELECT 1 FROM messages GROUP BY customer_id, channel HAVING count(*) > 1) twice"); n != 0 {
		t.Errorf("%d people have the same message twice", n)
	}
	if view, _ = campaign.Load(ctx, pool, first, evening); view.Status != campaign.Ready || !strings.Contains(view.Error, "kimse kalmamıştı") {
		t.Errorf("the first campaign: status %q, error %q", view.Status, view.Error)
	}
}

// Several programs look for campaigns whose hour has come at the same
// moment (several servers, or workers one day): the campaign starts once.
func TestSeveralStartersStartACampaignOnce(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	var started atomic.Int32
	var together sync.WaitGroup
	gate := make(chan struct{})
	for range 8 {
		together.Add(1)
		go func() {
			defer together.Done()
			<-gate
			n, err := campaign.StartDue(ctx, pool, evening)
			if err != nil {
				t.Errorf("a starter: %v", err)
			}
			started.Add(int32(n))
		}()
	}
	close(gate)
	together.Wait()
	if started.Load() != 1 {
		t.Errorf("%d of the 8 say they started the campaign, want exactly one", started.Load())
	}
	if n := number(t, pool, "SELECT count(*) FROM messages WHERE campaign_id = $1", id); n != 10 {
		t.Errorf("%d messages, want the 10 of the list, once", n)
	}
	if n := number(t, pool, "SELECT count(*) FROM (SELECT 1 FROM messages GROUP BY campaign_id, customer_id, channel HAVING count(*) > 1) twice"); n != 0 {
		t.Errorf("%d people are in the queue twice", n)
	}
	// A taking back that comes in the same moment as the start loses or wins,
	// and never leaves half of either.
	pool, id = ready(t)
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	var back, start error
	var n int
	together.Add(2)
	go func() { defer together.Done(); back = campaign.Unschedule(ctx, pool, id, 1) }()
	go func() { defer together.Done(); n, start = campaign.StartDue(ctx, pool, evening) }()
	together.Wait()
	view, _ := campaign.Load(ctx, pool, id, evening)
	queued := number(t, pool, "SELECT count(*) FROM messages WHERE campaign_id = $1", id)
	switch {
	case start != nil:
		t.Errorf("the start: %v", start)
	case back == nil && (n != 0 || view.Status != campaign.Ready || queued != 0):
		t.Errorf("taken back, and yet: %d started, status %q, %d messages", n, view.Status, queued)
	case back != nil && (!errors.Is(back, campaign.ErrSettled) || n != 1 || view.Status != campaign.Sending || queued != 10):
		t.Errorf("not taken back (%v), and yet: %d started, status %q, %d messages", back, n, view.Status, queued)
	}
}

// A moment the brief names for the sending is proposed while the campaign
// waits for approval, as the approval's field would write it; it is never
// chosen: an approval that says nothing about later starts now.
func TestAMomentTheBriefNamesIsProposedAndNotChosen(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if view, _ := campaign.Load(ctx, pool, id, noon); view.Suggested != nil {
		t.Fatalf("the sample brief names no moment, and %+v is proposed", view.Suggested)
	}
	for brief, want := range map[string]*campaign.Suggested{
		sampleBrief + " Yarın sabah 10'da gönder.":           {At: "2026-12-31T10:00", Phrase: "Yarın sabah 10'da"},
		sampleBrief + " İndirim yarın akşama kadar geçerli.": nil,
		// The next 29 December is a year away: too far to propose. The brief
		// still names a moment for its sending, so the approval is told, and
		// asks when before anything goes (the words do not wait on the
		// audience step any more, so "now" must not be taken for granted).
		sampleBrief + " 29 Aralık'ta gönder.":     {At: "", Phrase: "29 Aralık'ta"},
		sampleBrief + " Bugün sabah 9'da gönder.": {At: "", Phrase: "Bugün sabah 9'da"}, // it is noon
	} {
		exec(t, pool, "UPDATE campaigns SET brief = $2 WHERE id = $1", id, brief)
		view, _ := campaign.Load(ctx, pool, id, noon)
		if (want == nil) != (view.Suggested == nil) || (want != nil && *view.Suggested != *want) {
			t.Errorf("%q: proposed %+v, want %+v", brief, view.Suggested, want)
		}
	}
	exec(t, pool, "UPDATE campaigns SET brief = $2 WHERE id = $1", id, sampleBrief+" Yarın sabah 10'da gönder.")
	// Approved for later: nothing is proposed any more.
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	if view, _ := campaign.Load(ctx, pool, id, noon); view.Suggested != nil || view.SendAt == nil || !view.SendAt.Equal(evening) {
		t.Errorf("while it waits: proposed %+v, at %v; want nothing proposed and the hour that was chosen", view.Suggested, view.SendAt)
	}
	if err := campaign.Unschedule(ctx, pool, id, 1); err != nil {
		t.Fatal(err)
	}
	// Approved without a word about later: now, whatever the brief says.
	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil {
		t.Fatal(err)
	}
	if view, _ := campaign.Load(ctx, pool, id, noon); view.Status != campaign.Sending || messages(t, pool, "true") != 10 {
		t.Errorf("approved for now: status %q, %d messages", view.Status, messages(t, pool, "true"))
	}
}

// Words that name the moment of the sending choose nobody: the campaign does
// not wait for them on the audience step, where the marketer was told "I did
// not use this" while the approval proposed that very hour. Words that hold
// anything besides the moment wait as before.
func TestTheHourOfTheSendingDoesNotHoldTheCampaignOnTheAudienceStep(t *testing.T) {
	plan := llm.Plan{Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{"Herkese"}}, {Kind: "offer", Percent: 10, Text: "%10 indirim", Phrases: []string{"%10 indirim"}}}}
	for brief, want := range map[string]struct {
		phrase string
		waits  bool
	}{
		"Herkese %10 indirim duyur. Yarın sabah 10'da gönder.":                    {"Yarın sabah 10'da", false},
		"Herkese %10 indirim duyur. Cuma günü gönderilsin.":                       {"Cuma günü", false},
		"Herkese %10 indirim duyur. Yarın sabah 10'da mağazaya gelenlere gönder.": {"Yarın sabah 10'da mağazaya gelenlere", true},
		"Herkese %10 indirim duyur. Mavi gözlülere gönder.":                       {"Mavi gözlülere", true},
	} {
		built, err := campaign.Build(brief, plan, nil, cities)
		if err != nil {
			t.Errorf("%q: %v", brief, err)
			continue
		}
		at := slices.IndexFunc(built.Unused, func(u campaign.Unused) bool { return u.Phrase == want.phrase })
		if at < 0 {
			t.Errorf("%q: the unused words are %+v, want %q among them", brief, built.Unused, want.phrase)
			continue
		}
		if got := built.Unused[at]; got.Unconfirmed != want.waits || strings.Contains(got.Why, "Onay adımında") == want.waits {
			t.Errorf("%q: %+v; want waits = %v", brief, got, want.waits)
		}
	}
	// The same when the model says it itself.
	noted := plan
	noted.Unused = []llm.Unused{{Phrase: "Yarın sabah 10'da", Why: "Gönderim zamanı ayarlanamıyor."}}
	built, err := campaign.Build("Herkese %10 indirim duyur. Yarın sabah 10'da gönder.", noted, nil, cities)
	if err != nil || len(built.Unused) != 1 || built.Unused[0].Unconfirmed || !strings.Contains(built.Unused[0].Why, "Onay adımında") {
		t.Errorf("the model's own note: %+v, %v", built.Unused, err)
	}
}

// A campaign with two texts that is sent later. Who gets which text was
// written into the list before the approval and is settled once: nothing
// about it changes while the campaign waits, and at the hour everybody gets
// the text of their half.
func TestACampaignWithTwoTextsSentLaterGivesEverybodyTheTextOfTheirHalf(t *testing.T) {
	ctx := context.Background()
	pool, view := crowded(t)
	view = ask(t, pool, seconds(), view, "write")
	put := approval(view)
	put.Later, put.At = true, "2026-12-30T18:00"
	if err := campaign.Approve(ctx, pool, view.ID, put, noon); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, fmt.Sprintf("CREATE TABLE told AS SELECT customer_id, channel, second FROM recipients WHERE campaign_id = %d", view.ID))
	for _, do := range []string{"write", "keep", "remove"} {
		if err := campaign.ChangeSecond(ctx, pool, seconds(), view.ID, campaign.AskSecond{Version: view.Version, Do: do}); !errors.Is(err, campaign.ErrWaits) {
			t.Errorf("%q for the second texts while the campaign waits: %v, want ErrWaits", do, err)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE recipients SET second = NOT second WHERE campaign_id = $1", view.ID); err == nil || !strings.Contains(err.Error(), "waits for its hour") {
		t.Errorf("the halves changed behind the approval: %v, want the database to refuse it", err)
	}
	if started, err := campaign.StartDue(ctx, pool, evening); err != nil || started != 1 {
		t.Fatalf("at the hour: %d started, %v", started, err)
	}
	listed := number(t, pool, "SELECT count(*) FROM told")
	if n := number(t, pool, "SELECT count(*) FROM messages WHERE campaign_id = $1", view.ID); n != listed || n < 100 {
		t.Errorf("%d messages for a list of %d", n, listed)
	}
	if n := number(t, pool, `SELECT count(*) FROM messages m JOIN texts t ON t.id = m.text_id
		JOIN told ON told.customer_id = m.customer_id AND told.channel = m.channel WHERE m.campaign_id = $1 AND t.second <> told.second`, view.ID); n != 0 {
		t.Errorf("%d people got the other text than the one of their half", n)
	}
	for _, half := range []bool{false, true} {
		if n := number(t, pool, "SELECT count(*) FROM messages m JOIN texts t ON t.id = m.text_id WHERE m.campaign_id = $1 AND t.second = $2", view.ID, half); n < 40 {
			t.Errorf("%d messages with the text of the half second=%v, want about half of %d", n, half, listed)
		}
	}
	if n := number(t, pool, "SELECT count(*) FROM (SELECT 1 FROM messages GROUP BY campaign_id, customer_id, channel HAVING count(*) > 1) twice"); n != 0 {
		t.Errorf("%d people are in the queue twice", n)
	}
}

// The two guards on a campaign's row, the one of a campaign that waits and
// the one of a stop, hold together. A campaign that waits for its hour is
// not being sent, so it cannot be stopped: it is taken back (Unschedule),
// and a stop changes nothing about it. Once it was started at its hour it
// can be stopped, and a campaign that was stopped is never started again,
// however often its hour is looked at.
func TestAStopAndAnHourDoNotStartACampaignASecondTime(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	// Stopped while it waits: nothing to stop, and nothing is changed.
	if err := campaign.Stop(ctx, pool, id); !errors.Is(err, campaign.ErrNotSending) {
		t.Errorf("a stop while it waits: %v, want ErrNotSending", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE campaigns SET stopped_at = now() WHERE id = $1", id); err == nil {
		t.Error("a campaign that waits was marked as stopped behind the code")
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	if stopped := number(t, pool, "SELECT count(*) FROM campaigns WHERE id = $1 AND stopped_at IS NOT NULL", id); view.Status != campaign.Scheduled || stopped != 0 || messages(t, pool, "true") != 0 {
		t.Fatalf("after the stop: status %q, stopped %d, %d messages; want it waiting as before", view.Status, stopped, messages(t, pool, "true"))
	}
	// Taken back, it does not start at its hour.
	if err := campaign.Unschedule(ctx, pool, id, 1); err != nil {
		t.Fatal(err)
	}
	if started, err := campaign.StartDue(ctx, pool, evening); err != nil || started != 0 || messages(t, pool, "true") != 0 {
		t.Fatalf("the hour of a campaign that was taken back: %d started, %d messages, %v", started, messages(t, pool, "true"), err)
	}

	// Approved for the hour again, started at it, and stopped: nothing that
	// was not handed over goes out, and the hour does not start it again.
	if err := campaign.Approve(ctx, pool, id, later("2026-12-30T18:00"), noon); err != nil {
		t.Fatal(err)
	}
	if started, err := campaign.StartDue(ctx, pool, evening); err != nil || started != 1 || messages(t, pool, "true") != 10 {
		t.Fatalf("at the hour: %d started, %d messages, %v", started, messages(t, pool, "true"), err)
	}
	if err := campaign.Stop(ctx, pool, id); err != nil {
		t.Fatalf("a stop of the sending that started at its hour: %v", err)
	}
	if started, err := campaign.StartDue(ctx, pool, evening.Add(time.Minute)); err != nil || started != 0 {
		t.Errorf("the hour looked at again after the stop: %d started, %v", started, err)
	}
	if err := campaign.Unschedule(ctx, pool, id, 1); !errors.Is(err, campaign.ErrSettled) {
		t.Errorf("taking back a sending that was stopped: %v, want ErrSettled", err)
	}
	if n, waiting := messages(t, pool, "true"), messages(t, pool, "m.status IN ('queued', 'retrying')"); n != 10 || waiting != 0 || messages(t, pool, "m.status = 'stopped'") != 10 {
		t.Errorf("after the stop: %d messages, %d still waiting; want the 10 of the list, all stopped", n, waiting)
	}
}

// The sentence real Claude was given on the last morning, with what it
// answered. Its verb ("duyurusu yap") was not one the reading of the moment
// knew, so the words went by as unused with the model's own reason, which is
// no longer true ("a time of sending cannot be chosen"), and the view told
// the approval nothing: it would not have asked, "now" would have been
// chosen, and one press would have sent at once. Words that are nothing
// but a day or an hour make the approval ask when, whatever the verb; the
// reason beside them is code's; and none of this takes a wait away.
func TestWordsThatAreOnlyAMomentMakeTheApprovalAskWhen(t *testing.T) {
	ctx := context.Background()
	const brief = "Yarın sabah 10'da İzmir'deki kadın müşterilere yeni sezon duyurusu yap, indirim yok."
	const itsReason = "Gönderim zamanı seçilemiyor, mesaj siz onayladığınızda gider."
	izmir := map[string]bool{"İzmir": true}
	answer := func(unused ...llm.Unused) llm.Plan {
		return llm.Plan{Rules: []llm.Rule{
			{Kind: "city", Cities: []string{"İzmir"}, Phrases: []string{"İzmir'deki"}},
			{Kind: "gender", Gender: "female", Phrases: []string{"kadın müşterilere"}},
			{Kind: "topic", Phrases: []string{"yeni sezon duyurusu yap"}},
			{Kind: "no_offer", Phrases: []string{"indirim yok"}},
		}, Unused: unused}
	}
	noteOf := func(plan campaign.Plan, phrase string) campaign.Unused {
		t.Helper()
		at := slices.IndexFunc(plan.Unused, func(u campaign.Unused) bool { return u.Phrase == phrase })
		if at < 0 {
			t.Fatalf("the unused words are %+v, want %q among them", plan.Unused, phrase)
		}
		return plan.Unused[at]
	}
	built, err := campaign.Build(brief, answer(llm.Unused{Phrase: "Yarın sabah 10'da", Why: itsReason}), nil, izmir)
	if err != nil {
		t.Fatal(err)
	}
	if note := noteOf(built, "Yarın sabah 10'da"); note.Unconfirmed || !strings.Contains(note.Why, "Onay adımında sen seçeceksin") || strings.Contains(note.Why, "seçilemiyor") {
		t.Errorf("the note on the audience step: %+v; want code's sentence about the approval, not waiting", note)
	}
	pool, id := ready(t)
	store := func(brief string, plan campaign.Plan) campaign.View {
		t.Helper()
		stored, err := json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, pool, "UPDATE campaigns SET brief = $2, plan = $3 WHERE id = $1", id, brief, stored)
		view, err := campaign.Load(ctx, pool, id, noon)
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	if view := store(brief, built); view.Suggested == nil || view.Suggested.Phrase != "Yarın sabah 10'da" {
		t.Errorf("the approval is told %+v; want it to ask when, for \"Yarın sabah 10'da\"", view.Suggested)
	}

	// No reason that says the time of a sending cannot be chosen gets to the
	// screen, whatever words it stands beside; and what the words wait for
	// is the same as with any other reason.
	for _, row := range []struct{ phrase, why string }{
		{"Yarın sabah 10'da", itsReason},
		{"Yarın sabah 10'da", "Gönderim saati ayarlanamaz."},
		{"Yarın", "Mesaj onaylandığında gönderilir; ileri bir tarihe planlanamaz."},
		{"sabah 10'da", "Gönderim zamanı bu araçta belirlenemiyor."},
		{"yeni sezon duyurusu yap", "Mesajın ne zaman gideceği seçilemez, onayladığında gider."},
	} {
		plain, err := campaign.Build(brief, answer(llm.Unused{Phrase: row.phrase, Why: "Bunu kullanmadım."}), nil, izmir)
		if err != nil {
			t.Fatal(err)
		}
		timed, err := campaign.Build(brief, answer(llm.Unused{Phrase: row.phrase, Why: row.why}), nil, izmir)
		if err != nil {
			t.Fatal(err)
		}
		note := noteOf(timed, row.phrase)
		if note.Why == row.why || regexp.MustCompile(`seçilem|ayarlana|planlana|belirlene|onayla`).MatchString(note.Why) {
			t.Errorf("%q beside %q reached the screen: %q", row.why, row.phrase, note.Why)
		}
		if waited := noteOf(plain, row.phrase).Unconfirmed; note.Unconfirmed != waited {
			t.Errorf("%q with the reason %q: waits = %v, and %v with any other reason", row.phrase, row.why, note.Unconfirmed, waited)
		}
	}

	// "Bugün" alone asks for now, which is what an approval does: the briefs
	// the other tests send at once are not held up.
	const today = "Bugün kadınlar günü. Kadın müşterilere %10 indirim."
	women := llm.Plan{Rules: []llm.Rule{
		{Kind: "gender", Gender: "female", Phrases: []string{"Kadın müşterilere"}},
		{Kind: "offer", Percent: 10, Text: "%10 indirim", Phrases: []string{"%10 indirim"}},
	}}
	for _, unused := range []string{"", "Bugün", "Bugün kadınlar günü"} {
		plan := women
		if unused != "" {
			plan.Unused = []llm.Unused{{Phrase: unused, Why: "Bunu kullanmadım."}}
		}
		built, err := campaign.Build(today, plan, nil, izmir)
		if err != nil {
			t.Fatal(err)
		}
		if view := store(today, built); view.Suggested != nil {
			t.Errorf("%q with %q unused: the approval asks when (%+v), and nothing names a later moment", today, unused, view.Suggested)
		}
	}
}
