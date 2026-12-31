package campaign_test

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/llm"
	"campaign/internal/mockllm"
)

// Another answers with the test's second versions, one after the other.
func (r *reviser) Another(_ context.Context, channel string, asked llm.Asked, first llm.Text) (llm.Text, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, asked)
	if r.during != nil {
		r.during()
		r.during = nil
	}
	if r.err != nil {
		return llm.Text{}, "", r.err
	}
	answers := r.seconds[channel]
	if len(answers) > 1 {
		r.seconds[channel] = answers[1:]
	}
	return answers[0], "fake-second", nil
}

const secondSMS = "Merhaba {{first_name}}, sepetin hâlâ dolu. Şimdi tamamla, %30 indirim senin."

func seconds() *reviser {
	return &reviser{seconds: map[string][]llm.Text{
		db.SMS:   {{Body: secondSMS}},
		db.Email: {{Subject: "%30 indirim sepetinde", Body: "Merhaba {{first_name}},\n\nSepetini tamamla, %30 indirim senin."}},
	}}
}

func ask(t *testing.T, pool *pgxpool.Pool, model campaign.Reviser, view campaign.View, do string) campaign.View {
	t.Helper()
	if err := campaign.ChangeSecond(context.Background(), pool, model, view.ID, campaign.AskSecond{Version: view.Version, Do: do}); err != nil {
		t.Fatalf("%s: %v", do, err)
	}
	return viewed(t, pool, view.ID)
}

// crowded is readyWithPromise over many customers instead of the ten.
func crowded(t *testing.T) (*pgxpool.Pool, campaign.View) {
	t.Helper()
	pool := dbtest.New(t)
	if err := db.SeedPeople(context.Background(), pool, noon, db.People()[:2000]); err != nil {
		t.Fatal(err)
	}
	return pool, again(t, pool)
}

// again is one more campaign with the same two texts.
func again(t *testing.T, pool *pgxpool.Pool) campaign.View {
	t.Helper()
	view := written(t, pool, fakeWriter{plan: samplePlan(), texts: func(channel string, _ llm.Asked, _ func(llm.Text)) llm.Text {
		if channel == db.Email {
			return llm.Text{Subject: "Sepetin için %30 indirim", Body: "Merhaba {{first_name}},\n\nSepetin için %30 indirim seni bekliyor."}
		}
		return llm.Text{Body: firstSMS}
	}}, newCampaign(t, pool))
	if view.Status != campaign.Ready || view.Second != nil {
		t.Fatalf("status %q (%s), a second text nobody asked for: %+v", view.Status, view.Error, view.Second)
	}
	return view
}

func approval(view campaign.View) campaign.Approval {
	return campaign.Approval{Version: view.Version, SMS: view.List.SMS, Email: view.List.Email}
}

// Half of the people of each channel get each text, the same person the same
// one on both; what the screen said before the approval is what is queued,
// person by person, also when somebody falls out between the two.
func TestWhoGetsWhichTextIsSettledBeforeTheApproval(t *testing.T) {
	ctx := context.Background()
	pool, view := crowded(t)
	old := approval(view)
	view = ask(t, pool, seconds(), view, "write")
	second := view.Second
	if second == nil || second.Kind != campaign.KindAB || len(second.Texts) != 2 || second.Texts[0].Key != "sms-b" || second.Texts[0].Body != secondSMS ||
		second.Texts[1].Key != "email-b" || second.Problem != "" || len(view.Texts) != 2 || view.Texts[0].Body != firstSMS || len(second.Notes) != 2 {
		t.Fatalf("the second texts: %+v beside %+v", second, view.Texts)
	}
	if got := restsOn(second.Notes[0].Claims); got != "%30 indirim ← %30 indirim" {
		t.Errorf("the second SMS rests on %s", got)
	}
	for channel, n := range map[string][3]int{db.SMS: {second.First.SMS, second.Other.SMS, view.List.SMS}, db.Email: {second.First.Email, second.Other.Email, view.List.Email}} {
		if apart := n[0] - n[1]; n[0]+n[1] != n[2] || n[2] < 50 || apart < -2 || apart > 2 {
			t.Errorf("%s: %d and %d of %d, want two halves", channel, n[0], n[1], n[2])
		}
	}
	if n := number(t, pool, "SELECT count(*) FROM (SELECT customer_id FROM recipients WHERE campaign_id = $1 GROUP BY customer_id HAVING count(DISTINCT second) > 1) x", view.ID); n != 0 {
		t.Errorf("%d people would get A on one channel and B on the other", n)
	}
	// A tab from before the second text approves nothing.
	if err := campaign.Approve(ctx, pool, view.ID, old, noon); !errors.Is(err, campaign.ErrChanged) {
		t.Fatalf("the old tab: %v, want ErrChanged", err)
	}

	// The person behind a dot is shown the text of their half.
	for _, half := range []bool{false, true} {
		id := number(t, pool, "SELECT min(customer_id) FROM recipients WHERE campaign_id = $1 AND channel = 'sms' AND second = $2", view.ID, half)
		theirs, err := campaign.TextsFor(ctx, pool, view.ID, int64(id), noon)
		if says := strings.Contains(theirs.SMS.Body, "hâlâ dolu"); err != nil || theirs.Second != half || says != half {
			t.Errorf("person %d, second %v: %+v, %v", id, half, theirs, err)
		}
	}

	exec(t, pool, fmt.Sprintf("CREATE TABLE told AS SELECT customer_id, channel, second FROM recipients WHERE campaign_id = %d", view.ID))
	gone := number(t, pool, "SELECT min(customer_id) FROM recipients WHERE campaign_id = $1 AND channel = 'sms'", view.ID)
	exec(t, pool, "UPDATE consents SET status = 'refused' WHERE customer_id = $1 AND channel = 'sms'", gone)
	if err := campaign.Approve(ctx, pool, view.ID, approval(view), noon); err != nil {
		t.Fatal(err)
	}
	if n := messages(t, pool, "true"); n == 0 || n >= view.List.SMS+view.List.Email {
		t.Errorf("%d messages for a list of %d and %d with somebody gone", n, view.List.SMS, view.List.Email)
	}
	if n := messages(t, pool, `NOT EXISTS (SELECT 1 FROM told JOIN texts x ON x.id = m.text_id
		WHERE told.customer_id = m.customer_id AND told.channel = m.channel AND x.channel = m.channel AND x.second = told.second)`); n != 0 {
		t.Errorf("%d messages carry another text than the list said", n)
	}
	after := viewed(t, pool, view.ID).Second
	if after.First.SMS+after.Other.SMS != messages(t, pool, "m.channel = 'sms'") || after.First.Email+after.Other.Email != messages(t, pool, "m.channel = 'email'") {
		t.Errorf("after the approval the screen says %+v and %+v", after.First, after.Other)
	}
	// And nothing about it changes any more.
	if err := campaign.ChangeSecond(ctx, pool, seconds(), view.ID, campaign.AskSecond{Version: view.Version, Do: "remove"}); !errors.Is(err, campaign.ErrSettled) {
		t.Errorf("removed after the approval: %v, want ErrSettled", err)
	}
}

// A text that changed leaves the other one behind: nothing is approved until
// the marketer has it written again, says that it still fits, or removes it.
func TestAChangedFirstTextHoldsTheApprovalUntilTheSecondIsSettled(t *testing.T) {
	ctx := context.Background()
	pool, view := readyWithPromise(t)
	view = ask(t, pool, seconds(), view, "write")
	change := func(view campaign.View, key, body string) campaign.View {
		t.Helper()
		if err := campaign.ChangeText(ctx, pool, view.ID, key, campaign.Edit{Version: view.Version, Body: body}); err != nil {
			t.Fatal(err)
		}
		return viewed(t, pool, view.ID)
	}
	held := func(view campaign.View, says string) {
		t.Helper()
		var rejected campaign.Rejected
		if err := campaign.Approve(ctx, pool, view.ID, approval(view), noon); !errors.As(err, &rejected) || !strings.Contains(view.Second.Problem, says) {
			t.Errorf("approved with %q: %v", view.Second.Problem, err)
		}
	}
	const mine = "Merhaba {{first_name}}, sepetin için %30 indirim."
	view = change(view, db.SMS, mine)
	if !view.Second.Stale || view.Second.Texts[0].Body != secondSMS {
		t.Fatalf("after a change of the first: %+v", view.Second)
	}
	held(view, "A metni değişti")
	if kept := ask(t, pool, nil, view, "keep"); kept.Second.Problem != "" || kept.Version == view.Version {
		t.Errorf("kept: %+v", kept.Second)
	} else {
		view = kept
	}
	// The two may not be one: that would be no test, and nobody would know.
	view = change(view, "sms-b", mine)
	if view.Texts[0].Body != mine || !view.Second.Texts[0].Edited || view.Second.Stale {
		t.Fatalf("a change of the second: %+v beside %+v", view.Second, view.Texts[0])
	}
	held(view, "aynı metin")
	// Only the text that is out of date is written again.
	view = change(view, "sms-b", "Merhaba {{first_name}}, sepetine dön, %30 indirim senin.")
	view = change(view, db.SMS, firstSMS)
	model := seconds()
	view = ask(t, pool, model, view, "write")
	if len(model.asked) != 1 || view.Second.Texts[0].Body != secondSMS || view.Second.Problem != "" || view.Second.Notes[0].Earlier != 1 {
		t.Errorf("written again with %d requests: %+v", len(model.asked), view.Second)
	}
	// What stood there can come back, and the first text is not touched.
	if err := campaign.GoBack(ctx, pool, view.ID, "sms-b", view.Version); err != nil {
		t.Fatal(err)
	}
	view = viewed(t, pool, view.ID)
	if view.Second.Texts[0].Body != "Merhaba {{first_name}}, sepetine dön, %30 indirim senin." || view.Texts[0].Body != firstSMS {
		t.Errorf("back: %+v beside %+v", view.Second.Texts[0], view.Texts[0])
	}
	// A wish about the second changes the second.
	if err := campaign.Revise(ctx, pool, &reviser{answers: []llm.Revision{style("Selam {{first_name}}, sepetine dön, %30 indirim senin!")}}, view.ID, "sms-b",
		campaign.Wish{Version: view.Version, Wish: "daha samimi"}); err != nil {
		t.Fatal(err)
	}
	view = viewed(t, pool, view.ID)
	if !strings.HasPrefix(view.Second.Texts[0].Body, "Selam") || view.Texts[0].Body != firstSMS || view.Second.Stale {
		t.Errorf("a wish: %+v beside %+v", view.Second.Texts[0], view.Texts[0])
	}
	// Without the second everybody gets the first, as if there never was one.
	view = ask(t, pool, nil, view, "remove")
	if view.Second != nil || number(t, pool, "SELECT count(*) FROM recipients WHERE second") != 0 {
		t.Errorf("removed: %+v", view.Second)
	}
	if err := campaign.Approve(ctx, pool, view.ID, approval(view), noon); err != nil {
		t.Error(err)
	}
}

// A finding in the second text stops the approval as one in the first does.
func TestAFindingInTheSecondTextStopsTheApproval(t *testing.T) {
	pool, view := readyWithPromise(t)
	view = ask(t, pool, seconds(), view, "write")
	exec(t, pool, "UPDATE texts SET body = 'Merhaba {{first_name}}, son gün yarın, %30 indirim senin.' WHERE second AND channel = 'sms'")
	var rejected campaign.Rejected
	if err := campaign.Approve(context.Background(), pool, view.ID, approval(view), noon); !errors.As(err, &rejected) || messages(t, pool, "true") != 0 {
		t.Errorf("approved: %v", err)
	}
	if found := viewed(t, pool, view.ID).Second.Texts[0].Findings; len(found) == 0 || !found[0].Stops {
		t.Errorf("the screen is told %+v", found)
	}
}

// A second text that does not pass, or a model that is away, adds nothing:
// not even the other channel's.
func TestASecondTextThatDoesNotPassAddsNothing(t *testing.T) {
	pool, before := readyWithPromise(t)
	for name, test := range map[string]struct{ body, why, told string }{
		"more than was promised": {"Merhaba {{first_name}}, sepetin dolu, %50 indirim senin.", "%50", "%50"},
		"a promise that is gone": {"Merhaba {{first_name}}, sepetin hâlâ dolu.", "metinden düşmüş", "no longer says"},
		"the first one again":    {firstSMS, "aynı metin", "first version again"},
		"without the name":       {"Merhaba, sepetin hâlâ dolu, %30 indirim senin.", "ad düşmüş", "placeholder"},
	} {
		model := seconds()
		model.seconds[db.SMS] = []llm.Text{{Body: test.body}}
		err := campaign.ChangeSecond(context.Background(), pool, model, before.ID, campaign.AskSecond{Version: before.Version, Do: "write"})
		var unrevised campaign.Unrevised
		if !errors.As(err, &unrevised) || !strings.Contains(unrevised.Why, "B eklenmedi") || !strings.Contains(unrevised.Why, test.why) {
			t.Errorf("%s: %v", name, err)
		}
		told := 0
		for _, asked := range model.asked {
			if asked.Draft.Body == test.body && strings.Contains(asked.Feedback, test.told) {
				told++
			}
		}
		if told != campaign.Attempts-1 {
			t.Errorf("%s: the model heard the reason %d times", name, told)
		}
	}
	var unrevised campaign.Unrevised
	if err := campaign.ChangeSecond(context.Background(), pool, &reviser{err: errors.New("away")}, before.ID, campaign.AskSecond{Version: before.Version, Do: "write"}); !errors.As(err, &unrevised) {
		t.Errorf("a model that is away: %v", err)
	}
	// Somebody changed the campaign while the model wrote.
	model := seconds()
	model.during = func() {
		if err := campaign.ChangeText(context.Background(), pool, before.ID, db.SMS, campaign.Edit{Version: before.Version, Body: "Merhaba {{first_name}}, sepetin için %30 indirim."}); err != nil {
			t.Error(err)
		}
	}
	if err := campaign.ChangeSecond(context.Background(), pool, model, before.ID, campaign.AskSecond{Version: before.Version, Do: "write"}); !errors.Is(err, campaign.ErrChanged) {
		t.Errorf("changed meanwhile: %v, want ErrChanged", err)
	}
	if after := viewed(t, pool, before.ID); after.Second != nil || after.Version != before.Version+1 {
		t.Errorf("something was stored: version %d, %+v", after.Version, after.Second)
	}
}

// "The same message" is asked for the text a person gets, against the text
// they got.
func TestTheSameMessageIsTheOneThePersonGot(t *testing.T) {
	ctx := context.Background()
	pool, one := crowded(t)
	one = ask(t, pool, seconds(), one, "write")
	if err := campaign.Approve(ctx, pool, one.ID, approval(one), noon); err != nil {
		t.Fatal(err)
	}
	// The next campaign has the first text only: those who got B did not have it.
	two := again(t, pool)
	if had := two.List.Repeat; had != one.Second.First {
		t.Errorf("%+v had the message before, want those who got the first text: %+v", had, one.Second.First)
	}
	// With a second text there too, only those count who get the same again.
	two = ask(t, pool, seconds(), two, "write")
	want := number(t, pool, `SELECT count(*) FROM recipients a JOIN recipients b USING (customer_id, channel, second) WHERE a.campaign_id = $1 AND b.campaign_id = $2`, one.ID, two.ID)
	if got := two.List.Repeat.SMS + two.List.Repeat.Email; got != want || got == 0 || got == two.List.SMS+two.List.Email {
		t.Errorf("%d had it before, want %d", got, want)
	}
	choice := approval(two)
	choice.Repeat = campaign.RepeatSkip
	if err := campaign.Approve(ctx, pool, two.ID, choice, noon.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := number(t, pool, `SELECT count(*) FROM (SELECT m.customer_id, m.channel, t.subject, t.body FROM messages m JOIN texts t ON t.id = m.text_id
		GROUP BY 1, 2, 3, 4 HAVING count(*) > 1) x`); n != 0 {
		t.Errorf("%d people got the same message twice", n)
	}
}

// Where the two rules meet: "the same message" counts the number as well as
// the customer, and of two texts only the one that number got. A number
// that had the first text does not get it again from another campaign,
// whoever holds the number now; a number that had the second text does.
func TestTheSameTextDoesNotReachANumberTwiceAlsoWhenOneCampaignHasTwoTexts(t *testing.T) {
	ctx := context.Background()
	pool, one := crowded(t)
	one = ask(t, pool, seconds(), one, "write")
	if err := campaign.Approve(ctx, pool, one.ID, approval(one), noon); err != nil {
		t.Fatal(err)
	}
	// Two people who fit the brief and got no SMS take over two numbers:
	// one that got the first text, one that got the second.
	var newcomers []int64
	rows, err := pool.Query(ctx, `SELECT customer_id FROM recipients WHERE campaign_id = $1 AND channel = 'email'
		AND customer_id NOT IN (SELECT customer_id FROM recipients WHERE campaign_id = $1 AND channel = 'sms') ORDER BY customer_id LIMIT 2`, one.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		newcomers = append(newcomers, id)
	}
	if len(newcomers) != 2 {
		t.Fatalf("%d people fit the brief without an SMS, the test wants 2", len(newcomers))
	}
	for i, second := range []bool{false, true} {
		var before int64
		var number string
		if err := pool.QueryRow(ctx, `SELECT m.customer_id, m.address FROM messages m JOIN texts t ON t.id = m.text_id
			WHERE m.campaign_id = $1 AND m.channel = 'sms' AND t.second = $2 ORDER BY m.customer_id LIMIT 1`, one.ID, second).Scan(&before, &number); err != nil {
			t.Fatal(err)
		}
		exec(t, pool, "UPDATE customers SET phone = NULL WHERE id = $1", before)
		exec(t, pool, "UPDATE customers SET phone = $1 WHERE id = $2", number, newcomers[i])
		exec(t, pool, `INSERT INTO consents (customer_id, channel, status, changed_at) VALUES ($1, 'sms', 'granted', now())
			ON CONFLICT (customer_id, channel) DO UPDATE SET status = 'granted'`, newcomers[i])
	}

	// The next campaign has the first text only.
	two := again(t, pool)
	choice := approval(two)
	choice.Repeat = campaign.RepeatSkip
	if err := campaign.Approve(ctx, pool, two.ID, choice, noon.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got := func(customer int64) int {
		return messages(t, pool, fmt.Sprintf("m.campaign_id = %d AND m.channel = 'sms' AND m.customer_id = %d", two.ID, customer))
	}
	if got(newcomers[0]) != 0 {
		t.Error("the number that had the first text got it again, for the person who holds it now")
	}
	if got(newcomers[1]) != 1 {
		t.Error("the number that had only the second text did not get the first: it never had this message")
	}
	if n := number(t, pool, `SELECT count(*) FROM (SELECT m.address, m.channel, t.subject, t.body FROM messages m JOIN texts t ON t.id = m.text_id
		GROUP BY 1, 2, 3, 4 HAVING count(*) > 1) x`); n != 0 {
		t.Errorf("%d numbers or addresses got the same message twice", n)
	}
}

// The mock writes a second version of its own texts that passes, and says
// something else.
func TestTheMockWritesASecondVersion(t *testing.T) {
	server := httptest.NewServer(mockllm.Handler{})
	defer server.Close()
	pool, view := readyWithPromise(t)
	view = ask(t, pool, llm.New(server.URL, "no-key", "mock-llm"), view, "write")
	for i, text := range view.Second.Texts {
		if text.Body == view.Texts[i].Body || !strings.Contains(text.Body, "%30 indirim") || len(text.Findings) != 0 || text.WrittenBy != "mock-llm" {
			t.Errorf("%+v", text)
		}
	}
}
